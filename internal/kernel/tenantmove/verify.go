package tenantmove

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// maskDataKey is what the comparison leaves out of the data keys: they are wrapped under the destination's
// key by a move, on purpose. The parts leave out what they change on purpose (Part.Masked): a credential
// imported without its secret is revoked.
var maskDataKey = []string{"kek_version", "wrapped_key", "updated_at"}

// maskOf returns the columns of a table the comparison leaves out, or nil.
func maskOf(parts []Part, table string, withoutSecrets bool) []string {
	if table == "tenant_data_key" {
		return maskDataKey
	}
	for _, p := range parts {
		if p.Masked == nil {
			continue
		}
		if mask := p.Masked(table, withoutSecrets); mask != nil {
			return mask
		}
	}
	return nil
}

// withoutSecretsSkips are the tables --without-secrets does not import: they hold the secrets, or are sealed
// under the data keys.
var withoutSecretsSkips = map[string]bool{"tenant_data_key": true, "event_destination": true, "outbox_dead_letter": true}

// The tables whose rows name a user, of which a row is dropped at the import when the user is not in the
// destination (a user the platform manages, whose ID does not exist there).
var userTables = map[string]bool{"membership": true, "membership_role": true}

// userColumn is the column that names the user in those tables.
const userColumn = "user_id"

// compareMode says what is compared.
type compareMode struct {
	atImport       bool // the state tables and audit_chain too, exactly: the import's own proof
	withoutSecrets bool // the bundle was imported without its secrets
}

// comparison is what a comparison found.
type comparison struct {
	counts []TableCount
	diffs  []string
}

// userKnown says whether a user ID is among the users of the bundle or exists in the cell.
type userKnown func(ctx context.Context, tx pgx.Tx, id string) (bool, error)

// bundleUsers returns the IDs of the users the bundle's app_user file holds.
func bundleUsers(dir string) (map[string]bool, error) {
	text, err := readTable(dir, "app_user")
	if err != nil {
		return nil, err
	}
	lines, err := rows(text)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, l := range lines {
		f := splitRow(l)
		if len(f) == 0 {
			return nil, errCopyText
		}
		v, null, err := decodeField(f[0])
		if err != nil || null {
			return nil, errCopyText
		}
		out[string(v)] = true
	}
	return out, nil
}

// outboxHead returns the sequence number of the last event of the bundle's outbox_event file (0 for none): the
// file is in the order of the sequence.
func outboxHead(dir string) (int64, error) {
	text, err := readTable(dir, "outbox_event")
	if err != nil {
		return 0, err
	}
	lines, err := rows(text)
	if err != nil {
		return 0, err
	}
	var head int64
	for _, l := range lines {
		f := splitRow(l)
		if len(f) < 2 {
			return 0, errCopyText
		}
		v, null, err := decodeField(f[1])
		if err != nil || null {
			return 0, errCopyText
		}
		n, err := strconv.ParseInt(string(v), 10, 64)
		if err != nil {
			return 0, errCopyText
		}
		head = max(head, n)
	}
	return head, nil
}

// knownUsers builds the test of userKnown for a bundle.
func knownUsers(dir string) (userKnown, error) {
	mine, err := bundleUsers(dir)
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

// keeps returns the functions of the parts that filter the rows of a table (Part.Keep).
func keeps(parts []Part, table string) []func(context.Context, pgx.Tx, Row) (string, error) {
	var out []func(context.Context, pgx.Tx, Row) (string, error)
	for _, p := range parts {
		if k := p.Keep[table]; k != nil {
			out = append(out, k)
		}
	}
	return out
}

// keptRows returns the rows of the file of a table that the parts keep (Part.Keep), how many it dropped, and one
// line for each reason rows were dropped, with their count.
func keptRows(ctx context.Context, tx pgx.Tx, parts []Part, table string, text []byte) (kept []byte, dropped int, notes []string, err error) {
	ks := keeps(parts, table)
	if len(ks) == 0 {
		return text, 0, nil, nil
	}
	lines, err := rows(text)
	if err != nil {
		return nil, 0, nil, err
	}
	var out [][]byte
	byReason := map[string]int{}
	var reasons []string
next:
	for _, l := range lines {
		for _, keep := range ks {
			drop, err := keep(ctx, tx, splitRow(l))
			if err != nil {
				return nil, 0, nil, err
			}
			if drop != "" {
				if byReason[drop] == 0 {
					reasons = append(reasons, drop)
				}
				byReason[drop]++
				dropped++
				continue next
			}
		}
		out = append(out, l)
	}
	if dropped == 0 {
		return text, 0, nil, nil
	}
	for _, r := range reasons {
		notes = append(notes, fmt.Sprintf("%s: %d rows dropped: %s", table, byReason[r], r))
	}
	return joinRows(out), dropped, notes, nil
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
		return nil, 0, fmt.Errorf("tenantmove: %s has no %s column", table, userColumn)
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
				return nil, fmt.Errorf("tenantmove: %s has no column %s", table, c)
			}
			f[i] = []byte(`\N`)
		}
		out = append(out, joinRow(f))
	}
	return joinRows(out), nil
}

// compareBundle compares the cell's rows of the tenant with the bundle's record files (and, at the import,
// the state files and audit_chain), through the same statements the export used. A record file equals the
// live rows byte for byte; the audit log is compared up to the head of the manifest; the data keys and, for
// a bundle imported without its secrets, the credentials are compared without the columns a move changes;
// the rows of users that do not exist at the destination, and the rows a part does not keep, are left out of the
// expectation, as the import left them out.
func compareBundle(ctx context.Context, tx pgx.Tx, dir string, m *Manifest, mode compareMode, parts []Part) (*comparison, error) {
	if _, err := tx.Exec(ctx, sqlSetConfig, "pandokos_move.head", strconv.FormatInt(m.AuditHead.Seq, 10)); err != nil {
		return nil, fmt.Errorf("cannot set the head: %w", err)
	}
	head, err := outboxHead(dir)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, sqlSetConfig, "pandokos_move.outbox_head", strconv.FormatInt(head, 10)); err != nil {
		return nil, fmt.Errorf("cannot set the head of the outbox: %w", err)
	}
	known, err := knownUsers(dir)
	if err != nil {
		return nil, err
	}
	out := &comparison{}
	for _, t := range Inventory(parts) {
		if t.Class != ClassRecord && (!mode.atImport || t.Class != ClassState) {
			continue
		}
		if t.Name == "audit_chain" && !mode.atImport {
			continue
		}
		if mode.withoutSecrets && withoutSecretsSkips[t.Name] {
			continue
		}
		f, ok := m.file(t.Name)
		if !ok {
			return nil, fmt.Errorf("the manifest has no file for %s", t.Name)
		}
		statement := t.Export
		if t.Name == "audit_event" {
			statement = sqlAuditPrefix
		}
		if t.Name == "outbox_event" {
			statement = sqlOutboxPrefix
		}
		mask := maskOf(parts, t.Name, mode.withoutSecrets)
		var live int64
		var same bool
		switch {
		case mask != nil || userTables[t.Name] || len(keeps(parts, t.Name)) > 0:
			var buf bytes.Buffer
			if live, err = copyOut(ctx, tx, &buf, statement); err != nil {
				return nil, fmt.Errorf("%s: %w", t.Name, err)
			}
			want, err := readTable(dir, t.Name)
			if err != nil {
				return nil, err
			}
			if want, _, _, err = keptRows(ctx, tx, parts, t.Name, want); err != nil {
				return nil, err
			}
			have := buf.Bytes()
			if userTables[t.Name] {
				if want, _, err = filterUsers(ctx, tx, t.Name, want, known); err != nil {
					return nil, err
				}
			}
			if mask != nil {
				if want, err = masked(ctx, tx, t.Name, want, mask); err != nil {
					return nil, err
				}
				if have, err = masked(ctx, tx, t.Name, have, mask); err != nil {
					return nil, err
				}
			}
			same = bytes.Equal(want, have)
		default:
			hw := newHashWriter(io.Discard)
			if live, err = copyOut(ctx, tx, hw, statement); err != nil {
				return nil, fmt.Errorf("%s: %w", t.Name, err)
			}
			same = hw.sum() == f.SHA256
		}
		out.counts = append(out.counts, TableCount{Table: t.Name, Rows: live})
		if !same {
			out.diffs = append(out.diffs, fmt.Sprintf("%s: the cell's rows (%d) are not the bundle's (%d)", t.Name, live, f.Rows))
		}
	}
	return out, nil
}

// Verify compares a cell's copy of the tenant with the bundle (section 5.6): the comparison of the import,
// alone, in one REPEATABLE READ READ ONLY transaction. It is true at the destination until the tenant is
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
	id, err := tenant.ParseID(m.TenantID)
	if err != nil {
		return nil, errors.New("the manifest names no tenant")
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
	if err := settle(ctx, tx, id); err != nil {
		return nil, err
	}
	mode := compareMode{withoutSecrets: importedWithoutSecrets(o.BundleDir)}
	// A bundle with no receipt: when this cell holds the tenant.move_in row of this manifest the import
	// committed and its receipt was lost, and the comparison passing is the proof that it can be written again.
	var lost *Receipt
	if _, err := ReadReceipt(o.BundleDir); errors.Is(err, os.ErrNotExist) {
		if lost, err = lostReceipt(ctx, tx, o, m, sum); err != nil {
			return nil, err
		}
		if lost != nil {
			mode.withoutSecrets = lost.WithoutSecrets
		}
	}
	c, err := compareBundle(ctx, tx, o.BundleDir, m, mode, o.Parts)
	if err != nil {
		return nil, err
	}
	rep := &VerifyReport{Tables: c.counts, Differences: c.diffs}
	if lost != nil && len(c.diffs) == 0 {
		if err := writeReceipt(o.BundleDir, lost); err != nil {
			return nil, fmt.Errorf("the receipt could not be written again: %w", err)
		}
		rep.ReceiptWritten = true
	}
	return rep, nil
}

// lostReceipt rebuilds the receipt of an import from the destination's own rows: the tenant.move_in row of the
// tenant's log that names the manifest, the head of the chain at that row and the manifest's row counts. It
// returns nil when the cell holds no such row (the bundle was not imported here).
func lostReceipt(ctx context.Context, tx pgx.Tx, o VerifyOptions, m *Manifest, sum string) (*Receipt, error) {
	var (
		r                  = &Receipt{ManifestSHA256: sum, Rows: map[string]int64{}, Recreated: true}
		hash, cell, secret string
		anchor             *int64
	)
	err := tx.QueryRow(ctx, sqlMoveIn, sum).Scan(&r.AuditHead.Seq, &hash, &r.ImportedAt, &cell, &secret, &anchor)
	switch {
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
	r.Destination = ReceiptCell{CellName: cell, PandokosVersion: o.Version}
	r.WithoutSecrets = secret == "true"
	for _, t := range Inventory(o.Parts) {
		if t.Class != ClassRecord && t.Class != ClassState {
			continue
		}
		if r.WithoutSecrets && withoutSecretsSkips[t.Name] {
			continue
		}
		if f, ok := m.file(t.Name); ok {
			r.Rows[t.Name] = f.Rows
		}
	}
	return r, nil
}

// importedWithoutSecrets says whether the bundle's receipt records an import without secrets.
func importedWithoutSecrets(dir string) bool {
	r, err := ReadReceipt(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false
		}
		return false
	}
	return r.WithoutSecrets
}
