package tenantmove

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// importPlan is what the preflight learned that the transaction needs: for each dependency table, the rows
// of the bundle's file the cell lacks (the others are equal and are left alone).
type importPlan struct {
	missing   map[string][]byte // table -> COPY text of the rows to insert
	issuerIDs []string          // the platform issuers of the bundle, for their directory rows
}

// Import writes a bundle into the destination cell (section 5.6): a preflight whose every refusal is a
// line, nothing written; then one transaction with the triggers off for it alone, which copies the files
// as they are, rebuilds the four directories, exports the tenant again and compares every digest with the
// manifest, and, with the triggers back on, writes tenant.move_in in the tenant's log and in the
// platform's. A difference rolls everything back.
func Import(ctx context.Context, o ImportOptions) (*ImportReport, error) {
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

	plan, reasons, err := importPreflight(ctx, conn, o, m, id)
	if err != nil {
		return nil, err
	}
	if len(reasons) > 0 {
		return nil, &Refusal{Reasons: reasons}
	}

	// What the parts prepare before the transaction (the monthly partitions of the usage, in a transaction of
	// their own: the function takes a lock for a moment and is made for it).
	for _, p := range o.Parts {
		if p.BeforeImport == nil {
			continue
		}
		if err := p.BeforeImport(ctx, conn, m); err != nil {
			return nil, err
		}
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := settle(ctx, tx, id); err != nil {
		return nil, err
	}
	if err := checkColumns(ctx, tx, o.Parts); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, sqlSetReplica); err != nil {
		return nil, fmt.Errorf("cannot turn the triggers off for the transaction: %w", err)
	}
	hook := func(table string) error {
		if o.Hooks != nil && o.Hooks.AfterTable != nil {
			if err := o.Hooks.AfterTable(table); err != nil {
				return fmt.Errorf("after %s: %w", table, err)
			}
		}
		return nil
	}
	rep := &ImportReport{Dropped: map[string]int{}}

	// Dependencies: the rows the cell lacks, with their identifiers.
	inventory := Inventory(o.Parts)
	for _, t := range inventory {
		if t.Class != ClassDependency {
			continue
		}
		var n int64
		if text := plan.missing[t.Name]; len(text) > 0 {
			if n, err = copyIn(ctx, tx, bytes.NewReader(text), t.Import); err != nil {
				return nil, fmt.Errorf("%s: %w", t.Name, err)
			}
		}
		rep.Tables = append(rep.Tables, TableCount{Table: t.Name, Rows: n})
		if err := hook(t.Name); err != nil {
			return nil, err
		}
	}

	known, err := knownUsers(o.BundleDir)
	if err != nil {
		return nil, err
	}
	for _, t := range inventory {
		if t.Class != ClassRecord && t.Class != ClassState {
			continue
		}
		if o.WithoutSecrets && withoutSecretsSkips[t.Name] {
			rep.LeftBehind = append(rep.LeftBehind, leftBehind(t.Name, m))
			continue
		}
		f, _ := m.file(t.Name)
		text, err := readTable(o.BundleDir, t.Name)
		if err != nil {
			return nil, err
		}
		want := f.Rows
		text, dropped, notes, err := keptRows(ctx, tx, o.Parts, t.Name, text)
		if err != nil {
			return nil, err
		}
		want -= int64(dropped)
		rep.LeftBehind = append(rep.LeftBehind, notes...)
		if userTables[t.Name] {
			var dropped int
			if text, dropped, err = filterUsers(ctx, tx, t.Name, text, known); err != nil {
				return nil, err
			}
			if dropped > 0 {
				rep.Dropped[droppedKey(t.Name)] = dropped
			}
			want -= int64(dropped)
		}
		n, err := copyIn(ctx, tx, bytes.NewReader(text), t.Import)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Name, err)
		}
		if n != want {
			return nil, fmt.Errorf("%s: %d rows were copied, the manifest says %d", t.Name, n, want)
		}
		rep.Tables = append(rep.Tables, TableCount{Table: t.Name, Rows: n})
		if err := hook(t.Name); err != nil {
			return nil, err
		}
	}

	// The four directories, from the rows just imported.
	for _, s := range []string{sqlRebuildVirtualKeys, sqlRebuildIssuers, sqlRebuildMemberships, sqlRebuildDestinations} {
		if _, err := tx.Exec(ctx, s); err != nil {
			return nil, fmt.Errorf("cannot rebuild a directory: %w", err)
		}
	}
	for _, issuer := range plan.issuerIDs {
		if _, err := tx.Exec(ctx, sqlRebuildPlatformIssuer, issuer); err != nil {
			return nil, fmt.Errorf("cannot rebuild a directory: %w", err)
		}
	}

	// What the parts write after the rows are copied (the gateway revokes the credentials of an import without
	// secrets), before the proof, as v0.4 did: the comparison leaves out the columns that changes, by Part.Masked.
	for _, p := range o.Parts {
		if p.AfterImport == nil {
			continue
		}
		if err := p.AfterImport(ctx, tx, o, rep); err != nil {
			return nil, err
		}
	}

	if o.Hooks != nil && o.Hooks.BeforeVerify != nil {
		if err := o.Hooks.BeforeVerify(); err != nil {
			return nil, fmt.Errorf("before the comparison: %w", err)
		}
	}
	// The proof: export the tenant again and compare it with the manifest, still in this transaction.
	cmp, err := compareBundle(ctx, tx, o.BundleDir, m, compareMode{atImport: true, withoutSecrets: o.WithoutSecrets}, o.Parts)
	if err != nil {
		return nil, err
	}
	if len(cmp.diffs) > 0 {
		return nil, fmt.Errorf("the imported rows are not the bundle's: %s", cmp.diffs[0])
	}
	// What the parts read once the rows are proved (the gateway's dependencies), then the kernel's own check.
	for _, p := range o.Parts {
		if p.CheckImported == nil {
			continue
		}
		if err := p.CheckImported(ctx, tx, o); err != nil {
			return nil, err
		}
	}
	if err := CheckThere(ctx, tx, o.BundleDir, "platform_issuer", sqlIssuerThere,
		"id", "name", "require_certificate_binding", "client_certificate_authorities"); err != nil {
		return nil, err
	}

	// The triggers back on: the move is a link of the chain (section 5.7).
	if _, err := tx.Exec(ctx, sqlSetOrigin); err != nil {
		return nil, fmt.Errorf("cannot turn the triggers back on: %w", err)
	}
	detail := map[string]any{"manifest_sha256": sum, "source_manifest_sha256": m.sourceDigest(sum), "source_cell": m.Source.CellName,
		"destination_cell": o.CellName, "without_secrets": o.WithoutSecrets}
	b, err := jsonText(detail)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, sqlTenantAudit, id.String(), "tenant.move_in", id.String(), b); err != nil {
		return nil, fmt.Errorf("cannot write the row in the tenant's log: %w", err)
	}
	counts := map[string]int64{}
	for _, c := range rep.Tables {
		counts[c.Table] = c.Rows
	}
	platform := map[string]any{"manifest_sha256": sum, "source_manifest_sha256": m.sourceDigest(sum), "source_cell": m.Source.CellName, "destination_cell": o.CellName,
		"without_secrets": o.WithoutSecrets, "rows": counts, "dropped": rep.Dropped}
	pb, err := jsonText(platform)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, sqlPlatformAudit, "tenant.move_in", id.String(), pb); err != nil {
		return nil, fmt.Errorf("cannot write the row in the platform's log: %w", err)
	}
	if _, err := tx.Exec(ctx, sqlNotifyTenant, id.String()); err != nil {
		return nil, fmt.Errorf("cannot tell the cell's processes: %w", err)
	}
	if _, err := tx.Exec(ctx, sqlNotifyIssuers); err != nil {
		return nil, fmt.Errorf("cannot tell the cell's processes: %w", err)
	}
	var hash []byte
	if err := tx.QueryRow(ctx, sqlAuditHead).Scan(&rep.AuditHead.Seq, &hash, &rep.AuditHead.AnchorSeq); err != nil {
		return nil, fmt.Errorf("cannot read the head of the chain: %w", err)
	}
	rep.AuditHead.Hash = hex.EncodeToString(hash)
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("the import was not committed: %w", err)
	}

	rep.ManifestSHA256 = sum
	if len(rep.Dropped) == 0 {
		rep.Dropped = nil
	}
	rows := map[string]int64{}
	for _, c := range rep.Tables {
		rows[c.Table] = c.Rows
	}
	if err := writeReceipt(o.BundleDir, &Receipt{ManifestSHA256: sum, Destination: ReceiptCell{CellName: o.CellName, PandokosVersion: o.Version},
		ImportedAt: time.Now().UTC().Truncate(time.Second), Rows: rows, AuditHead: rep.AuditHead, Dropped: rep.Dropped, WithoutSecrets: o.WithoutSecrets}); err != nil {
		return rep, fmt.Errorf("the tenant was imported, but the receipt was not written (run tenant-move verify with this bundle before the tenant is resumed: it writes the receipt again): %w", err)
	}
	return rep, nil
}

func droppedKey(table string) string {
	if table == "membership_role" {
		return "membership_roles"
	}
	return "memberships"
}

// leftBehind says what a table not imported without secrets leaves for the tenant to create again.
func leftBehind(table string, m *Manifest) string {
	f, _ := m.file(table)
	switch table {
	case "tenant_data_key":
		return fmt.Sprintf("tenant_data_key: %d data keys not imported: the cell makes a new one", f.Rows)
	case "event_destination":
		return fmt.Sprintf("event_destination: %d destinations not imported: create them again (new secrets for the receivers)", f.Rows)
	}
	return fmt.Sprintf("%s: %d rows not imported", table, f.Rows)
}

// importPreflight collects every refusal of the table of section 5.6, and the rows of the dependencies the
// cell lacks. It writes nothing.
func importPreflight(ctx context.Context, conn *pgx.Conn, o ImportOptions, m *Manifest, id tenant.ID) (*importPlan, []string, error) {
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, nil, fmt.Errorf("cannot begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	p := &Preflight{ctx: ctx, tx: tx, dir: o.BundleDir, m: m, id: id, plan: &importPlan{missing: map[string][]byte{}}, cols: map[string][]string{}}

	// The ledger.
	if err := p.ledger(); err != nil {
		return nil, nil, err
	}
	// The pin.
	if o.Pin.Pinned() && o.Pin.ID() != id {
		p.refuse("the cell is pinned to another tenant")
	}
	// The tenant, its name.
	var n int
	if err := tx.QueryRow(ctx, sqlTenantClosed, id.String()).Scan(&n); err != nil {
		return nil, nil, fmt.Errorf("cannot read the cell: %w", err)
	}
	exists := n > 0
	var name, state string
	switch err := tx.QueryRow(ctx, sqlTenantRow, id.String()).Scan(&name, &state); {
	case err == nil:
		exists = true
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, nil, fmt.Errorf("cannot read the cell: %w", err)
	}
	if exists {
		p.refuse("the tenant exists here (in a state, or closed): a tenant is imported into a cell that has never held it")
	}
	if err := tx.QueryRow(ctx, sqlNameTaken, m.TenantName, id.String()).Scan(&n); err != nil {
		return nil, nil, fmt.Errorf("cannot read the cell: %w", err)
	}
	if n > 0 {
		p.refuse("the name is taken: another tenant of this cell has the name %s", m.TenantName)
	}
	// The parts' refusals come first, in the order of the parts: the gateway's dependencies are before the
	// platform issuers in the order of the inventory.
	for _, part := range o.Parts {
		if part.Preflight == nil {
			continue
		}
		if err := part.Preflight(ctx, p); err != nil {
			return nil, nil, err
		}
	}
	for _, step := range []func() error{p.dependencies, p.users, p.issuers, p.keysAndDestinations} {
		if err := step(); err != nil {
			return nil, nil, err
		}
	}
	if !o.WithoutSecrets {
		if err := p.dataKeys(ctx, o); err != nil {
			return nil, nil, err
		}
	}
	return p.plan, p.reasons, nil
}

// Preflight accumulates the refusals of an import. A part's Preflight reads the bundle and the cell through it
// and adds its refusals and the rows its dependencies lack.
type Preflight struct {
	ctx     context.Context
	tx      pgx.Tx
	dir     string
	m       *Manifest
	id      tenant.ID
	plan    *importPlan
	cols    map[string][]string
	reasons []string
}

// Refuse adds a refusal: a line of what the import would not do, and why.
func (p *Preflight) Refuse(format string, a ...any) { p.refuse(format, a...) }

func (p *Preflight) refuse(format string, a ...any) {
	p.reasons = append(p.reasons, fmt.Sprintf(format, a...))
}

// BundleRow is a row of a bundle file with its fields by column name; a NULL has no entry.
type BundleRow map[string]string

// Table returns the lines of a bundle file, each with its fields by column name.
func (p *Preflight) Table(name string) (lines [][]byte, out []BundleRow, err error) {
	cols, ok := p.cols[name]
	if !ok {
		if cols, err = columns(p.ctx, p.tx, name); err != nil {
			return nil, nil, err
		}
		p.cols[name] = cols
	}
	return bundleRows(p.dir, name, cols)
}

// bundleRows reads the file of a table and decodes each row with the columns of the cell's table.
func bundleRows(dir, name string, cols []string) (lines [][]byte, out []BundleRow, err error) {
	text, err := readTable(dir, name)
	if err != nil {
		return nil, nil, err
	}
	if lines, err = rows(text); err != nil {
		return nil, nil, err
	}
	for _, l := range lines {
		f := splitRow(l)
		if len(f) != len(cols) {
			return nil, nil, fmt.Errorf("a row of %s.copy has %d fields, the cell's table has %d columns", name, len(f), len(cols))
		}
		r := BundleRow{}
		for i, c := range cols {
			v, null, err := decodeField(f[i])
			if err != nil {
				return nil, nil, err
			}
			if !null {
				r[c] = string(v)
			}
		}
		out = append(out, r)
	}
	return lines, out, nil
}

// Missing records the rows of a dependency file the cell lacks: the import inserts them.
func (p *Preflight) Missing(table string, lines [][]byte) { p.plan.missing[table] = joinRows(lines) }

// Dependency says how a dependency table of the bundle is checked against the cell: each row is looked up
// with Clash (a constant statement, with the arguments Args gives it), and is missing when the cell has no row,
// equal when it has one for which Equal holds, and a refusal otherwise.
type Dependency struct {
	Table string
	Clash string
	Args  func(r BundleRow) []any
	Equal func(got []string, r BundleRow) bool
	Label func(r BundleRow) string
	// Each, when set, is called for every row of the file after its lookup.
	Each func(p *Preflight, r BundleRow) error
}

// Dependency checks a dependency table of the bundle: the rows the cell lacks are kept for the import.
func (p *Preflight) Dependency(d Dependency) error {
	lines, rs, err := p.Table(d.Table)
	if err != nil {
		return err
	}
	var missing [][]byte
	for i, r := range rs {
		got, err := p.Clash(d.Clash, d.Args(r))
		if err != nil {
			return err
		}
		switch {
		case len(got) == 0:
			missing = append(missing, lines[i])
		case len(got) == 1 && d.Equal(got[0], r):
		default:
			p.refuse("%s %s: the cell has a %s with the same identifier or the same name that is not this one", d.Table, d.Label(r), d.Table)
		}
		if d.Each != nil {
			if err := d.Each(p, r); err != nil {
				return err
			}
		}
	}
	p.Missing(d.Table, missing)
	return nil
}

func (p *Preflight) ledger() error {
	rs, err := p.tx.Query(p.ctx, sqlLedger)
	if err != nil {
		return fmt.Errorf("cannot read the migration ledger: %w", err)
	}
	var have []LedgerRow
	for rs.Next() {
		var r LedgerRow
		if err := rs.Scan(&r.Version, &r.Name, &r.Checksum); err != nil {
			rs.Close()
			return err
		}
		have = append(have, r)
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return err
	}
	if !reflect.DeepEqual(append([]LedgerRow(nil), p.m.Source.Schema...), have) {
		p.refuse("schema differs: upgrade both cells to the same version (the bundle has %d migrations, this cell %d)", len(p.m.Source.Schema), len(have))
	}
	return nil
}

// dependencies checks the platform issuers of the bundle: the rows of the other dependency files are the
// parts'. A registration of the cell is the bundle's only when its identifier, its name and what decides how a
// token is bound to a client certificate agree: an import that left the cell with a registration that binds
// tokens differently from the source's would change who is let in.
func (p *Preflight) dependencies() error {
	return p.Dependency(Dependency{
		Table: "platform_issuer", Clash: sqlIssuerClash,
		Args: func(r BundleRow) []any { return []any{r["id"], r["name"]} },
		Equal: func(g []string, r BundleRow) bool {
			return g[0] == r["id"] && g[1] == r["name"] && g[2] == r["require_certificate_binding"] && g[3] == r["client_certificate_authorities"]
		},
		Label: func(r BundleRow) string { return r["name"] },
		Each: func(p *Preflight, r BundleRow) error {
			p.plan.issuerIDs = append(p.plan.issuerIDs, r["id"])
			var dir []string
			dr, err := p.tx.Query(p.ctx, sqlDirectoryClash, r["issuer"], r["audience"])
			if err != nil {
				return fmt.Errorf("cannot read the cell: %w", err)
			}
			for dr.Next() {
				var a, b string
				if err := dr.Scan(&a, &b); err != nil {
					dr.Close()
					return err
				}
				dir = append(dir, a)
			}
			dr.Close()
			for _, d := range dir {
				if d != r["id"] {
					p.refuse("platform_issuer %s: its issuer and audience are already in this cell's issuer directory", r["name"])
				}
			}
			return nil
		},
	})
}

// Clash runs a lookup of the cell (a constant statement) and returns the text of each row's columns.
func (p *Preflight) Clash(sql string, args []any) ([][]string, error) {
	rs, err := p.tx.Query(p.ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot read the cell: %w", err)
	}
	defer rs.Close()
	var out [][]string
	for rs.Next() {
		vals, err := rs.Values()
		if err != nil {
			return nil, err
		}
		row := make([]string, len(vals))
		for i, v := range vals {
			s, _ := v.(string)
			row[i] = s
		}
		out = append(out, row)
	}
	return out, rs.Err()
}

func (p *Preflight) count(sql string, args ...any) (int, error) {
	var n int
	if err := p.tx.QueryRow(p.ctx, sql, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("cannot read the cell: %w", err)
	}
	return n, nil
}

// users refuses a user of the bundle whose identifier, user name or identity exists in the cell.
func (p *Preflight) users() error {
	_, us, err := p.Table("app_user")
	if err != nil {
		return err
	}
	for _, r := range us {
		n, err := p.count(sqlUserByID, r["id"])
		if err != nil {
			return err
		}
		if n > 0 {
			p.refuse("user %s: a user with this identifier exists here", r["id"])
		}
	}
	_, as, err := p.Table("local_account")
	if err != nil {
		return err
	}
	for _, r := range as {
		n, err := p.count(sqlUserByName, r["username"])
		if err != nil {
			return err
		}
		if n > 0 {
			p.refuse("user %s: a user with this name exists here", r["username"])
		}
	}
	_, ids, err := p.Table("user_identity")
	if err != nil {
		return err
	}
	for _, r := range ids {
		n, err := p.count(sqlIdentityClash, r["issuer"], r["subject"])
		if err != nil {
			return err
		}
		if n > 0 {
			p.refuse("user %s: an identity of this user (issuer %s) exists here", r["user_id"], r["issuer"])
		}
	}
	return nil
}

// issuers refuses an (issuer, audience) of the tenant that is already in the cell's directory, and a claim
// value of a platform issuer that another tenant holds.
func (p *Preflight) issuers() error {
	_, is, err := p.Table("trusted_issuer")
	if err != nil {
		return err
	}
	for _, r := range is {
		n, err := p.count(sqlDirectoryCount, r["issuer"], r["audience"])
		if err != nil {
			return err
		}
		if n > 0 {
			p.refuse("token issuer %s (audience %s): this issuer and audience are already in the cell's issuer directory", r["issuer"], r["audience"])
		}
	}
	_, ts, err := p.Table("platform_issuer_tenant")
	if err != nil {
		return err
	}
	for _, r := range ts {
		n, err := p.count(sqlIssuerClaimClash, r["issuer_id"], r["claim_value"], p.id.String())
		if err != nil {
			return err
		}
		if n > 0 {
			p.refuse("platform issuer %s: another tenant of this cell holds the claim value %s", r["issuer_id"], r["claim_value"])
		}
	}
	return nil
}

// keysAndDestinations refuses a virtual key or an event destination whose identifier exists in the cell.
func (p *Preflight) keysAndDestinations() error {
	_, ks, err := p.Table("virtual_key")
	if err != nil {
		return err
	}
	for _, r := range ks {
		n, err := p.count(sqlKeyIDClash, r["key_id"])
		if err != nil {
			return err
		}
		if n > 0 {
			p.refuse("virtual key %s: a key with this public identifier exists here", r["key_id"])
		}
	}
	_, ds, err := p.Table("event_destination")
	if err != nil {
		return err
	}
	for _, r := range ds {
		n, err := p.count(sqlDestinationID, r["id"])
		if err != nil {
			return err
		}
		if n > 0 {
			p.refuse("event destination %s: a destination with this identifier exists here", r["id"])
		}
	}
	return nil
}

// dataKeys refuses a bundle whose data keys are not wrapped by the key this cell holds (the active version),
// or that the cell's provider cannot unwrap.
func (p *Preflight) dataKeys(ctx context.Context, o ImportOptions) error {
	var active string
	if err := p.tx.QueryRow(ctx, sqlActiveKEK).Scan(&active); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			p.refuse("this cell has no active key-encryption key version: start it once with its key, then import")
			return nil
		}
		return fmt.Errorf("cannot read the key versions: %w", err)
	}
	text, err := readTable(p.dir, "tenant_data_key")
	if err != nil {
		return err
	}
	lines, err := rows(text)
	if err != nil {
		return err
	}
	const wrongKey = "the data keys are wrapped by a key this cell does not hold: run tenant-move rewrap, or import --without-secrets"
	for _, l := range lines {
		k, err := parseDataKey(l, p.id)
		if err != nil {
			return err
		}
		if vault.IsOrganizationForm(k.wrapped) {
			p.refuse("a data key is wrapped by the key of an organization of the source, which no other cell holds: run tenant-move rewrap, which writes the data keys in the form of the destination's key")
			return nil
		}
		if k.kekVersion != active {
			p.refuse("%s", wrongKey)
			return nil
		}
		if o.Provider != nil {
			if _, err := vault.UnwrapDataKey(ctx, o.Provider, webhookDomain, p.id, k.version, k.kekVersion, k.wrapped); err != nil {
				p.refuse("%s", wrongKey) // the reason is the refusal; the error says nothing more that is safe to show
				return nil               //nolint:nilerr // a key that does not unwrap is a refusal of the import, not a failure of the command
			}
		}
	}
	return nil
}

// CheckThere checks, after the dependencies were inserted, that every row of the bundle's file of a table is
// in the cell by identifier: sql is a constant statement that counts the rows that agree with the values of
// the columns named, in that order.
func CheckThere(ctx context.Context, tx pgx.Tx, dir, table, sql string, cols ...string) error {
	cs, err := columns(ctx, tx, table)
	if err != nil {
		return err
	}
	_, rs, err := bundleRows(dir, table, cs)
	if err != nil {
		return err
	}
	for _, r := range rs {
		args := make([]any, len(cols))
		for i, c := range cols {
			args[i] = r[c]
		}
		var n int
		if err := tx.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			return fmt.Errorf("cannot read the cell: %w", err)
		}
		if n != 1 {
			return fmt.Errorf("a %s of the bundle is not in the cell after the import", table)
		}
	}
	return nil
}

// jsonText encodes the detail of an audit row.
func jsonText(detail map[string]any) (string, error) {
	b, err := json.Marshal(detail)
	if err != nil {
		return "", errors.New("the audit detail cannot be encoded")
	}
	return string(b), nil
}
