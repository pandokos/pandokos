package move

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The columns a move changes on purpose, which the comparison leaves out: the keys are wrapped under the destination's
// key.
var (
	maskDataKey = []string{"kek_version", "wrapped_key", "updated_at"}
	maskOrgKey  = []string{"kek_version", "wrapped_key"}
)

// maskOf returns the columns of a table the comparison leaves out, or nil.
func maskOf(table string) []string {
	switch table {
	case "tenant_data_key":
		return maskDataKey
	case "organization_kek":
		return maskOrgKey
	}
	return nil
}

// The tables whose rows name a user, of which a row is dropped at the import when the user is not in the
// destination (a user the platform manages, whose ID does not exist there).
var userTables = map[string]bool{"membership": true, "membership_role": true}

// userColumn is the column that names the user in those tables.
const userColumn = "user_id"

// compareMode says what is compared.
type compareMode struct {
	atImport bool // the state tables and the audit chains too, exactly: the import's own proof
}

// comparison is what a comparison found.
type comparison struct {
	counts []TableCount
	diffs  []string
}

// userKnown says whether a user ID is among the users of the bundle or exists in the cell.
type userKnown func(ctx context.Context, tx pgx.Tx, id string) (bool, error)

// bundleUsers returns the IDs of the users the bundle's app_user files hold: the organization's and its tenants'.
func bundleUsers(dir string, m *Manifest) (map[string]bool, error) {
	paths := []string{OrganizationTablePath("app_user")}
	for _, t := range m.Tenants {
		paths = append(paths, TenantTablePath(t.TenantID, "app_user"))
	}
	out := map[string]bool{}
	for _, path := range paths {
		rs, err := m.readRows(dir, path)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			if r.Len() == 0 {
				return nil, errCopyText
			}
			v, err := r.Field(0)
			if err != nil || v.Null {
				return nil, errCopyText
			}
			out[string(v.Text)] = true
		}
	}
	return out, nil
}

// outboxHead returns the sequence number of the last event of a tenant's outbox_event file (0 for none): the file is in
// the order of the sequence.
func outboxHead(dir, tenantID string) (int64, error) {
	rs, err := ReadRows(dir, TenantTablePath(tenantID, "outbox_event"))
	if err != nil {
		return 0, err
	}
	var head int64
	for _, r := range rs {
		if r.Len() < 2 {
			return 0, errCopyText
		}
		v, err := r.Field(1)
		if err != nil || v.Null {
			return 0, errCopyText
		}
		n, err := strconv.ParseInt(string(v.Text), 10, 64)
		if err != nil {
			return 0, errCopyText
		}
		head = max(head, n)
	}
	return head, nil
}

// knownUsers builds the test of userKnown for a bundle.
func knownUsers(dir string, m *Manifest) (userKnown, error) {
	mine, err := bundleUsers(dir, m)
	if err != nil {
		return nil, err
	}
	cache := map[string]bool{}
	return func(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
		if mine[id] {
			return true, nil
		}
		if v, ok := cache[id]; ok {
			return v, nil
		}
		var n int
		if err := tx.QueryRow(ctx, sqlUserByID, id).Scan(&n); err != nil {
			return false, fmt.Errorf("cannot look for a user: %w", err)
		}
		cache[id] = n > 0
		return n > 0, nil
	}, nil
}

// filterUsers keeps the rows of a file whose user is known and counts the ones it drops. The column is the
// position of user_id in the table, from the catalogue.
func filterUsers(ctx context.Context, tx pgx.Tx, table string, text []byte, known userKnown) (kept []byte, dropped int, err error) {
	cols, err := columns(ctx, tx, table)
	if err != nil {
		return nil, 0, err
	}
	at := indexOf(cols, userColumn)
	if at < 0 {
		return nil, 0, fmt.Errorf("move: %s has no %s column", table, userColumn)
	}
	lines, err := rows(text)
	if err != nil {
		return nil, 0, err
	}
	var out [][]byte
	for _, l := range lines {
		f := splitRow(l)
		if at >= len(f) {
			return nil, 0, errCopyText
		}
		id, null, err := decodeField(f[at])
		if err != nil || null {
			return nil, 0, errCopyText
		}
		ok, err := known(ctx, tx, string(id))
		if err != nil {
			return nil, 0, err
		}
		if ok {
			out = append(out, l)
		} else {
			dropped++
		}
	}
	return joinRows(out), dropped, nil
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

// masked returns the rows of text with the named columns replaced by NULL.
func masked(ctx context.Context, tx pgx.Tx, table string, text []byte, mask []string) ([]byte, error) {
	cols, err := columns(ctx, tx, table)
	if err != nil {
		return nil, err
	}
	lines, err := rows(text)
	if err != nil {
		return nil, err
	}
	out := make([][]byte, 0, len(lines))
	for _, l := range lines {
		f := splitRow(l)
		for _, c := range mask {
			i := indexOf(cols, c)
			if i < 0 || i >= len(f) {
				return nil, fmt.Errorf("move: %s has no column %s", table, c)
			}
			f[i] = []byte(`\N`)
		}
		out = append(out, joinRow(f))
	}
	return joinRows(out), nil
}

// compareBundle compares the cell's rows of the organization and of each tenant with the bundle's record files (and,
// at the import, the state files and the audit chains), through the same statements the export used. A record file
// equals the live rows byte for byte; an audit log and an outbox are compared up to the head of the manifest; the keys
// are compared without the columns a move changes; the rows of users that do not exist at the destination are left out
// of the expectation, as the import left them out.
func compareBundle(ctx context.Context, tx pgx.Tx, dir string, m *Manifest, org organization.ID, mode compareMode, parts []Part) (*comparison, error) {
	known, err := knownUsers(dir, m)
	if err != nil {
		return nil, err
	}
	out := &comparison{}
	c := &comparer{ctx: ctx, tx: tx, dir: dir, mode: mode, known: known, out: out}
	if err := setOrganization(ctx, tx, org); err != nil {
		return nil, err
	}
	if err := c.setHeads(m.Organization.AuditHead.Seq, 0); err != nil {
		return nil, err
	}
	err = c.inventory(OrganizationInventory(parts), m.Organization.Files, map[string]string{"organization_audit_event": sqlOrganizationAuditPrefix}, "organization_audit_chain")
	if err != nil {
		return nil, err
	}
	for _, t := range m.Tenants {
		id, err := tenant.ParseID(t.TenantID)
		if err != nil {
			return nil, errors.New("the manifest names a tenant that is not one")
		}
		if err := setTenant(ctx, tx, id); err != nil {
			return nil, err
		}
		head, err := outboxHead(dir, t.TenantID)
		if err != nil {
			return nil, err
		}
		if err := c.setHeads(t.AuditHead.Seq, head); err != nil {
			return nil, err
		}
		err = c.inventory(Inventory(parts), t.Files, map[string]string{"audit_event": sqlAuditPrefix, "outbox_event": sqlOutboxPrefix}, "audit_chain")
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// comparer compares the files of one inventory, in one transaction.
type comparer struct {
	ctx   context.Context
	tx    pgx.Tx
	dir   string
	mode  compareMode
	known userKnown
	out   *comparison
}

// setHeads fixes the heads the prefix statements read.
func (c *comparer) setHeads(audit, outbox int64) error {
	if _, err := c.tx.Exec(c.ctx, sqlSetConfig, "pandokos_move.head", strconv.FormatInt(audit, 10)); err != nil {
		return fmt.Errorf("cannot set the head: %w", err)
	}
	if _, err := c.tx.Exec(c.ctx, sqlSetConfig, "pandokos_move.outbox_head", strconv.FormatInt(outbox, 10)); err != nil {
		return fmt.Errorf("cannot set the head of the outbox: %w", err)
	}
	return nil
}

// retained are the event logs that the retention of the outbox trims from the oldest end at any time, also for a
// suspended organization and a tenant being moved: a comparison of them is of the window that still exists.
var retained = map[string]bool{"outbox_event": true, "organization_outbox_event": true}

// window compares an event log that retention may have trimmed since the export: the live rows (up to the head of the
// manifest) must be the last rows of the bundle's file, in its order (the order of the sequence, or of the identifier
// for an event that has no number yet), byte for byte. A log that retention emptied has nothing left to compare and
// passes. Retention removes by age, which is the order of both keys up to events written in the same instant.
func (c *comparer) window(table, statement string, f File) (live int64, same bool, err error) {
	var buf bytes.Buffer
	if live, err = copyOut(c.ctx, c.tx, &buf, statement); err != nil {
		return 0, false, fmt.Errorf("%s: %w", table, err)
	}
	have, err := rows(buf.Bytes())
	if err != nil {
		return 0, false, err
	}
	text, err := readFile(c.dir, f)
	if err != nil {
		return 0, false, err
	}
	want, err := rows(text)
	if err != nil {
		return 0, false, err
	}
	if len(have) > len(want) {
		return live, false, nil
	}
	return live, slices.EqualFunc(have, want[len(want)-len(have):], bytes.Equal), nil
}

// inventory compares the files of the tables of an inventory. prefix names the statements that stand for the full
// export of a table, and chain the table that only the import compares: the chain moves with the rows the move writes.
func (c *comparer) inventory(inv []Table, files []File, prefix map[string]string, chain string) error {
	for _, t := range inv {
		if t.Class != ClassRecord && (!c.mode.atImport || t.Class != ClassState) {
			continue
		}
		if t.Name == chain && !c.mode.atImport {
			continue
		}
		f, ok := fileOf(files, t.Name)
		if !ok {
			return fmt.Errorf("the manifest has no file for %s", t.Name)
		}
		statement := t.Export
		if s, ok := prefix[t.Name]; ok {
			statement = s
		}
		mask := maskOf(t.Name)
		var live int64
		var same bool
		var err error
		if retained[t.Name] {
			if live, same, err = c.window(t.Name, statement, f); err != nil {
				return err
			}
		} else if mask != nil || userTables[t.Name] {
			var buf bytes.Buffer
			if live, err = copyOut(c.ctx, c.tx, &buf, statement); err != nil {
				return fmt.Errorf("%s: %w", t.Name, err)
			}
			want, err := readFile(c.dir, f)
			if err != nil {
				return err
			}
			have := buf.Bytes()
			if userTables[t.Name] {
				if want, _, err = filterUsers(c.ctx, c.tx, t.Name, want, c.known); err != nil {
					return err
				}
			}
			if mask != nil {
				if want, err = masked(c.ctx, c.tx, t.Name, want, mask); err != nil {
					return err
				}
				if have, err = masked(c.ctx, c.tx, t.Name, have, mask); err != nil {
					return err
				}
			}
			same = bytes.Equal(want, have)
		} else {
			hw := newHashWriter(io.Discard)
			if live, err = copyOut(c.ctx, c.tx, hw, statement); err != nil {
				return fmt.Errorf("%s: %w", t.Name, err)
			}
			same = hw.sum() == f.SHA256
		}
		c.out.counts = append(c.out.counts, TableCount{Table: t.Name, Rows: live})
		if !same {
			c.out.diffs = append(c.out.diffs, fmt.Sprintf("%s: the cell's rows (%d) are not the bundle's (%d)", t.Name, live, f.Rows))
		}
	}
	return nil
}

// Verify compares a cell's copy of the organization with the bundle (section 5.3): the comparison of the import,
// alone, in one REPEATABLE READ READ ONLY transaction. It is true at the destination until the organization is
// resumed and at the source until it is released.
func Verify(ctx context.Context, o VerifyOptions) (*VerifyReport, error) {
	m, sum, err := ReadManifest(o.BundleDir)
	if err != nil {
		return nil, err
	}
	if err := m.checkInventory(o.Parts); err != nil {
		return nil, err
	}
	if err := checkFiles(o.BundleDir, m); err != nil {
		return nil, err
	}
	org, err := organization.ParseID(m.OrganizationID)
	if err != nil {
		return nil, errors.New("the manifest names no organization")
	}
	conn, closeConn, err := connect(ctx, o.Target)
	if err != nil {
		return nil, err
	}
	defer closeConn()
	reasons, err := checkRights(ctx, conn)
	if err != nil {
		return nil, err
	}
	if len(reasons) > 0 {
		return nil, &Refusal{Reasons: reasons}
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("cannot begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := settle(ctx, tx, org); err != nil {
		return nil, err
	}
	// A bundle with no receipt: when the platform's log of this cell holds the organization.move_in row of this manifest
	// the import committed and its receipt was lost, and the comparison passing is the proof that it can be written
	// again.
	var lost *Receipt
	if _, err := ReadReceipt(o.BundleDir); errors.Is(err, os.ErrNotExist) {
		if lost, err = lostReceipt(ctx, tx, o, m, org, sum); err != nil {
			return nil, err
		}
	}
	c, err := compareBundle(ctx, tx, o.BundleDir, m, org, compareMode{}, o.Parts)
	if err != nil {
		return nil, err
	}
	rep := &VerifyReport{Tables: c.counts, Differences: c.diffs}
	if lost != nil && len(c.diffs) == 0 {
		if rep.ReceiptSHA256, err = writeReceipt(o.BundleDir, lost); err != nil {
			return nil, fmt.Errorf("the receipt could not be written again: %w", err)
		}
		rep.ReceiptWritten = true
	}
	return rep, nil
}

// lostReceipt rebuilds the receipt of an import from the destination's own rows: the organization.move_in row of the
// platform's log that names the manifest, the head of the organization's chain at the row of its own log and the
// manifest's row counts. It returns nil when the platform's log holds no such row (the bundle was not imported here).
func lostReceipt(ctx context.Context, tx pgx.Tx, o VerifyOptions, m *Manifest, org organization.ID, sum string) (*Receipt, error) {
	r := &Receipt{ManifestSHA256: sum, Rows: map[string]int64{}, Recreated: true}
	var cell string
	err := tx.QueryRow(ctx, sqlMoveInPlatform, org.String(), sum).Scan(&r.ImportedAt, &cell)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("cannot read the move_in row: %w", err)
	}
	var hash string
	var anchor *int64
	switch err := tx.QueryRow(ctx, sqlMoveInOrganization, sum).Scan(&r.AuditHead.Seq, &hash, &anchor); {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("cannot read the move_in row: %w", err)
	}
	r.AuditHead.Hash = hash
	if anchor != nil {
		r.AuditHead.AnchorSeq = *anchor
	}
	r.ImportedAt = r.ImportedAt.UTC().Truncate(time.Second)
	r.Destination = ReceiptCell{CellName: cell, PandokosVersion: o.Version, TransitKey: receiptTransitKey(o.Config, org)}
	counts := &tableCounts{}
	for _, t := range OrganizationInventory(o.Parts) {
		if f, ok := fileOf(m.Organization.Files, t.Name); ok && (t.Class == ClassRecord || t.Class == ClassState) {
			counts.add(t.Name, f.Rows)
		}
	}
	for _, tn := range m.Tenants {
		for _, t := range Inventory(o.Parts) {
			if f, ok := fileOf(tn.Files, t.Name); ok && (t.Class == ClassRecord || t.Class == ClassState) {
				counts.add(t.Name, f.Rows)
			}
		}
	}
	r.Rows = counts.byTable
	return r, nil
}
