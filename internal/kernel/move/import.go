package move

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// Import writes a bundle into the destination cell (section 5.3): a preflight whose every refusal is a line, nothing
// written; then one transaction with the triggers off for it alone, which copies the files of the organization and of
// each tenant as they are, rebuilds the directories, exports everything again and compares every digest with the
// manifest, and, with the triggers back on, writes organization.move_in in the organization's log, tenant.move_in in
// each tenant's and organization.move_in in the platform's. A difference rolls everything back. A manifest that does not
// have the digest given is refused before the database is opened, and every file that is copied has, in the bytes copied,
// the digest the manifest gives it.
func Import(ctx context.Context, o ImportOptions) (*ImportReport, error) {
	m, sum, err := readGivenManifest(o.BundleDir, o.ManifestSHA256)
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

	plan, reasons, err := importPreflight(ctx, conn, o, m, org)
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
	if err := settle(ctx, tx, org); err != nil {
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
	counts := &tableCounts{}

	// Dependencies: the rows the cell lacks, with their identifiers.
	for _, t := range append(OrganizationInventory(o.Parts), Inventory(o.Parts)...) {
		if t.Class != ClassDependency {
			continue
		}
		var n int64
		if text := plan.missing[t.Name]; len(text) > 0 {
			if n, err = copyIn(ctx, tx, bytes.NewReader(text), t.Import); err != nil {
				return nil, fmt.Errorf("%s: %w", t.Name, err)
			}
		}
		counts.add(t.Name, n)
		if err := hook(t.Name); err != nil {
			return nil, err
		}
	}

	known, err := knownUsers(o.BundleDir, m)
	if err != nil {
		return nil, err
	}
	copyFiles := func(inventory []Table, files []File) error {
		for _, t := range inventory {
			if t.Class != ClassRecord && t.Class != ClassState {
				continue
			}
			f, _ := fileOf(files, t.Name)
			text, err := readFile(o.BundleDir, f)
			if err != nil {
				return err
			}
			want := f.Rows
			if userTables[t.Name] {
				var dropped int
				if text, dropped, err = filterUsers(ctx, tx, t.Name, text, known); err != nil {
					return err
				}
				if dropped > 0 {
					rep.Dropped[droppedKey(t.Name)] += dropped
				}
				want -= int64(dropped)
			}
			n, err := copyIn(ctx, tx, bytes.NewReader(text), t.Import)
			if err != nil {
				return fmt.Errorf("%s: %w", t.Name, err)
			}
			if n != want {
				return fmt.Errorf("%s: %d rows were copied, the manifest says %d", t.Name, n, want)
			}
			counts.add(t.Name, n)
			if err := hook(t.Name); err != nil {
				return err
			}
		}
		return nil
	}
	if err := copyFiles(OrganizationInventory(o.Parts), m.Organization.Files); err != nil {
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
		if err := copyFiles(Inventory(o.Parts), t.Files); err != nil {
			return nil, err
		}
		// The directories of the tenant, from the rows just imported.
		for _, s := range []string{sqlRebuildVirtualKeys, sqlRebuildIssuers, sqlRebuildMemberships, sqlRebuildDestinations} {
			if _, err := tx.Exec(ctx, s); err != nil {
				return nil, fmt.Errorf("cannot rebuild a directory: %w", err)
			}
		}
	}
	// The directory of the issuers of the organization, and of the platform issuers inserted with the dependencies.
	if _, err := tx.Exec(ctx, sqlRebuildOrganizationIssuers); err != nil {
		return nil, fmt.Errorf("cannot rebuild a directory: %w", err)
	}
	for _, issuer := range plan.issuerIDs {
		if _, err := tx.Exec(ctx, sqlRebuildPlatformIssuer, issuer); err != nil {
			return nil, fmt.Errorf("cannot rebuild a directory: %w", err)
		}
	}

	// What the parts write after the rows are copied, before the proof: the comparison covers it.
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
	// The proof: export the organization and its tenants again and compare them with the manifest, still in this
	// transaction.
	cmp, err := compareBundle(ctx, tx, o.BundleDir, m, org, compareMode{atImport: true}, o.Parts)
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
	for _, t := range m.Tenants {
		if err := checkThereAt(ctx, tx, o.BundleDir, TenantTablePath(t.TenantID, "platform_issuer"), "platform_issuer", sqlIssuerThere,
			[]string{"id", "name", "require_certificate_binding", "client_certificate_authorities"}); err != nil {
			return nil, err
		}
	}

	// The triggers back on: the move is a link of every chain (section 5.3).
	if _, err := tx.Exec(ctx, sqlSetOrigin); err != nil {
		return nil, fmt.Errorf("cannot turn the triggers back on: %w", err)
	}
	detail := map[string]any{"manifest_sha256": sum, "source_manifest_sha256": m.sourceDigest(sum), "source_cell": m.Source.CellName,
		"destination_cell": o.CellName, "tenants": len(m.Tenants)}
	b, err := jsonText(detail)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, sqlOrganizationAudit, org.String(), "organization.move_in", org.String(), b); err != nil {
		return nil, fmt.Errorf("cannot write the row in the organization's log: %w", err)
	}
	for _, t := range m.Tenants {
		if t.State == "deleted" {
			continue
		}
		id, _ := tenant.ParseID(t.TenantID)
		if err := setTenant(ctx, tx, id); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, sqlTenantAudit, t.TenantID, "tenant.move_in", t.TenantID, b); err != nil {
			return nil, fmt.Errorf("cannot write the row in the tenant's log: %w", err)
		}
	}
	rep.Tables = counts.list()
	platform := map[string]any{"manifest_sha256": sum, "source_manifest_sha256": m.sourceDigest(sum), "source_cell": m.Source.CellName, "destination_cell": o.CellName,
		"tenants": len(m.Tenants), "rows": counts.byTable, "dropped": rep.Dropped}
	pb, err := jsonText(platform)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, sqlPlatformAudit, "organization.move_in", org.String(), pb); err != nil {
		return nil, fmt.Errorf("cannot write the row in the platform's log: %w", err)
	}
	if _, err := tx.Exec(ctx, sqlNotifyOrganization, org.String()); err != nil {
		return nil, fmt.Errorf("cannot tell the cell's processes: %w", err)
	}
	for _, t := range m.Tenants {
		if t.State == "deleted" {
			continue
		}
		if _, err := tx.Exec(ctx, sqlNotifyTenant, t.TenantID); err != nil {
			return nil, fmt.Errorf("cannot tell the cell's processes: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, sqlNotifyIssuers); err != nil {
		return nil, fmt.Errorf("cannot tell the cell's processes: %w", err)
	}
	var hash []byte
	if err := tx.QueryRow(ctx, sqlOrganizationAuditHead).Scan(&rep.AuditHead.Seq, &hash, &rep.AuditHead.AnchorSeq); err != nil {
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
	if err := writeReceipt(o.BundleDir, &Receipt{ManifestSHA256: sum, Destination: ReceiptCell{CellName: o.CellName, PandokosVersion: o.Version},
		ImportedAt: time.Now().UTC().Truncate(time.Second), Rows: counts.byTable, AuditHead: rep.AuditHead, Dropped: rep.Dropped}); err != nil {
		return rep, fmt.Errorf("the organization was imported, but the receipt was not written (run organization-move verify with this bundle before the organization is resumed: it writes the receipt again): %w", err)
	}
	return rep, nil
}

// tableCounts counts the rows copied, by table, over the organization and its tenants, in the order the tables were
// first seen.
type tableCounts struct {
	order   []string
	byTable map[string]int64
}

func (c *tableCounts) add(table string, n int64) {
	if c.byTable == nil {
		c.byTable = map[string]int64{}
	}
	if _, ok := c.byTable[table]; !ok {
		c.order = append(c.order, table)
	}
	c.byTable[table] += n
}

func (c *tableCounts) list() []TableCount {
	out := make([]TableCount, 0, len(c.order))
	for _, t := range c.order {
		out = append(out, TableCount{Table: t, Rows: c.byTable[t]})
	}
	return out
}

func droppedKey(table string) string {
	if table == "membership_role" {
		return "membership_roles"
	}
	return "memberships"
}

// importPreflight collects every refusal of the table of section 5.3, and the rows of the dependencies the cell
// lacks. It writes nothing.
func importPreflight(ctx context.Context, conn *pgx.Conn, o ImportOptions, m *Manifest, org organization.ID) (*importPlan, []string, error) {
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, nil, fmt.Errorf("cannot begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	p := &Preflight{ctx: ctx, tx: tx, dir: o.BundleDir, m: m, org: org,
		plan: &importPlan{missing: map[string][]byte{}}, cols: map[string][]string{}}

	// The ledger, the destination, the pin, the organization and its tenants.
	for _, step := range []func() error{p.ledger, p.cell, func() error { p.pin(o.Pin); return nil }, p.organization, p.tenants} {
		if err := step(); err != nil {
			return nil, nil, err
		}
	}
	// The parts' refusals come first, in the order of the parts.
	for _, part := range o.Parts {
		if part.Preflight == nil {
			continue
		}
		if err := part.Preflight(ctx, p); err != nil {
			return nil, nil, err
		}
	}
	for _, step := range []func() error{p.platformIssuers, p.organizationRows, p.tenantRows} {
		if err := step(); err != nil {
			return nil, nil, err
		}
	}
	if err := p.keys(o); err != nil {
		return nil, nil, err
	}
	return p.plan, p.reasons, nil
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

// cell refuses a destination whose upgrade is not complete.
func (p *Preflight) cell() error {
	n, err := p.count(sqlUpgradeComplete)
	if err != nil {
		return err
	}
	if n == 0 {
		p.refuse("the upgrade is not complete in this cell: an organization is moved into a cell whose upgrade is complete")
	}
	return nil
}

// pin refuses a cell pinned to another organization, or to a tenant that is not one of the bundle's.
func (p *Preflight) pin(pin tenant.Pin) {
	switch pin.Kind() {
	case tenant.PinOrganization:
		if pin.Organization() != p.org {
			p.refuse("the cell is pinned to another organization")
		}
	case tenant.PinTenant:
		for _, t := range p.m.Tenants {
			if t.TenantID == pin.ID().String() {
				return
			}
		}
		p.refuse("the cell is pinned to a tenant that is not one of the organization's")
	}
}

// organization refuses an organization whose identifier or name the cell holds, in any state.
func (p *Preflight) organization() error {
	n, err := p.count(sqlOrganizationByID, p.org.String())
	if err != nil {
		return err
	}
	if n > 0 {
		p.refuse("the organization exists here (in a state): an organization is imported into a cell that has never held it")
	}
	if n, err = p.count(sqlOrganizationByName, p.m.OrganizationName); err != nil {
		return err
	}
	if n > 0 {
		p.refuse("the organization's name is taken: this cell holds an organization with the name %s", p.m.OrganizationName)
	}
	return nil
}

// tenants refuses a tenant whose identifier the cell holds (in a state, or closed), and a tenant that is not deleted whose
// name another tenant of the cell has.
func (p *Preflight) tenants() error {
	for _, t := range p.m.Tenants {
		exists := false
		for _, sql := range []string{sqlTenantRowCount, sqlTenantClosed, sqlTenantDeletion} {
			n, err := p.count(sql, t.TenantID)
			if err != nil {
				return err
			}
			exists = exists || n > 0
		}
		if exists {
			p.refuse("tenant %s (%s) exists here (in a state, or closed): a tenant is imported into a cell that has never held it", t.TenantName, t.TenantID)
		}
		if t.State == "deleted" {
			continue
		}
		n, err := p.count(sqlNameTaken, t.TenantName, t.TenantID)
		if err != nil {
			return err
		}
		if n > 0 {
			p.refuse("tenant %s (%s): the name is taken: another tenant of this cell has it", t.TenantName, t.TenantID)
		}
	}
	return nil
}

func (p *Preflight) count(sql string, args ...any) (int, error) {
	var n int
	if err := p.tx.QueryRow(p.ctx, sql, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("cannot read the cell: %w", err)
	}
	return n, nil
}

// platformIssuers checks the platform issuers of the bundle, which each tenant's file lists as a dependency and a
// tenant may share with another: a registration of the cell is the bundle's only when its identifier, its name and what
// decides how a token is bound to a client certificate agree: an import that left the cell with a registration that
// binds tokens differently from the source's would change who is let in. The rows of the other dependency files are
// the parts'.
func (p *Preflight) platformIssuers() error {
	var lines [][]byte
	var rs []BundleRow
	seen := map[string]bool{}
	for _, t := range p.m.Tenants {
		ls, rows, err := p.tenantTable(t.TenantID, "platform_issuer")
		if err != nil {
			return err
		}
		for i, r := range rows {
			if !seen[r["id"]] {
				seen[r["id"]] = true
				lines, rs = append(lines, ls[i]), append(rs, r)
			}
		}
	}
	return p.checkRows(Dependency{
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
	}, lines, rs)
}

// organizationRows refuses what of the organization's own rows the cell already holds: an issuer and audience pair, a key
// identifier, a service account identifier and a user identifier. A username that exists is no clash: the names of
// the people of an organization are its own.
func (p *Preflight) organizationRows() error {
	_, is, err := p.Table("organization_issuer")
	if err != nil {
		return err
	}
	for _, r := range is {
		n, err := p.count(sqlOrgIssuerClash, r["id"], r["issuer"], r["audience"])
		if err != nil {
			return err
		}
		d, err := p.count(sqlDirectoryCount, r["issuer"], r["audience"])
		if err != nil {
			return err
		}
		if n > 0 || d > 0 {
			p.refuse("issuer %s (audience %s): this issuer and audience are already in the cell", r["issuer"], r["audience"])
		}
	}
	_, ks, err := p.Table("organization_key")
	if err != nil {
		return err
	}
	for _, r := range ks {
		n, err := p.count(sqlOrgKeyClash, r["key_id"])
		if err != nil {
			return err
		}
		if n > 0 {
			p.refuse("organization key %s: a key with this public identifier exists here", r["key_id"])
		}
	}
	_, sas, err := p.Table("organization_service_account")
	if err != nil {
		return err
	}
	for _, r := range sas {
		n, err := p.count(sqlOrgServiceAccount, r["id"])
		if err != nil {
			return err
		}
		if n > 0 {
			p.refuse("service account %s: a service account of an organization with this identifier exists here", r["id"])
		}
	}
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
	return nil
}

// tenantRows refuses, for each tenant, a user whose identifier, user name or identity exists in the cell, an
// (issuer, audience) of the tenant that is already in the cell's directory, a claim value of a platform issuer that
// another tenant holds, and a virtual key or an event destination whose identifier exists in the cell.
func (p *Preflight) tenantRows() error {
	for _, t := range p.m.Tenants {
		for _, c := range []struct {
			table, sql, what string
			args             func(r BundleRow) []any
			label            func(r BundleRow) string
		}{
			{"app_user", sqlUserByID, "a user with this identifier exists here", func(r BundleRow) []any { return []any{r["id"]} }, func(r BundleRow) string { return "user " + r["id"] }},
			{"local_account", sqlUserByName, "a user with this name exists here", func(r BundleRow) []any { return []any{r["username"]} }, func(r BundleRow) string { return "user " + r["username"] }},
			{"user_identity", sqlIdentityClash, "an identity of this user exists here", func(r BundleRow) []any { return []any{r["issuer"], r["subject"]} }, func(r BundleRow) string { return "user " + r["user_id"] }},
			{"trusted_issuer", sqlDirectoryCount, "this issuer and audience are already in the cell's issuer directory", func(r BundleRow) []any { return []any{r["issuer"], r["audience"]} }, func(r BundleRow) string { return "token issuer " + r["issuer"] }},
			{"platform_issuer_tenant", sqlIssuerClaimClash, "another tenant of this cell holds the claim value", func(r BundleRow) []any { return []any{r["issuer_id"], r["claim_value"], t.TenantID} }, func(r BundleRow) string { return "platform issuer " + r["issuer_id"] }},
			{"virtual_key", sqlKeyIDClash, "a key with this public identifier exists here", func(r BundleRow) []any { return []any{r["key_id"]} }, func(r BundleRow) string { return "virtual key " + r["key_id"] }},
			{"event_destination", sqlDestinationID, "a destination with this identifier exists here", func(r BundleRow) []any { return []any{r["id"]} }, func(r BundleRow) string { return "event destination " + r["id"] }},
		} {
			_, rs, err := p.tenantTable(t.TenantID, c.table)
			if err != nil {
				return err
			}
			for _, r := range rs {
				n, err := p.count(c.sql, c.args(r)...)
				if err != nil {
					return err
				}
				if n > 0 {
					p.refuse("tenant %s: %s: %s", t.TenantName, c.label(r), c.what)
				}
			}
		}
	}
	return nil
}

// keys refuses a bundle whose keys are not wrapped for this cell: it was not re-wrapped for the cell's active key
// version, or a key it holds does not open with the cell's provider (every live version of the organization's key, one
// data key of each tenant, every sealed secret of the organization).
func (p *Preflight) keys(o ImportOptions) error {
	var active string
	if err := p.tx.QueryRow(p.ctx, sqlActiveKEK).Scan(&active); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			p.refuse("this cell has no active key-encryption key version: start it once with its key, then import")
			return nil
		}
		return fmt.Errorf("cannot read the key versions: %w", err)
	}
	orgKeys, err := readKeyRows(p.dir, p.m, p.org)
	if err != nil {
		return err
	}
	datas, err := readDataKeys(p.dir, p.m)
	if err != nil {
		return err
	}
	const notRewrapped = "the keys of the bundle are not wrapped by the key this cell holds: run organization-move rewrap for this cell's configuration"
	if rf := p.m.Keys.RewrappedFor; rf == nil || rf.KEKVersion != active {
		p.refuse("%s", notRewrapped)
		return nil
	}
	for _, k := range orgKeys {
		if k.live && k.kek != active {
			p.refuse("%s", notRewrapped)
			return nil
		}
	}
	for _, ks := range datas {
		for _, d := range ks {
			if d.kek != active {
				p.refuse("%s", notRewrapped)
				return nil
			}
		}
	}
	if o.Provider == nil {
		return nil
	}
	const wrongKey = "a key of the bundle does not open with this cell's key provider: the bundle was re-wrapped for another key"
	keys := vault.NewMoveKeys(p.org)
	defer keys.Close()
	for _, k := range orgKeys {
		if !k.live {
			continue
		}
		if err := keys.Open(p.ctx, o.Provider, k.archived(p.org)); err != nil {
			p.refuse("%s", wrongKey)
			return nil //nolint:nilerr // a key that does not open is a refusal of the import, not a failure of the command
		}
	}
	for _, t := range p.m.Tenants {
		id, err := tenant.ParseID(t.TenantID)
		if err != nil {
			return errors.New("the manifest names a tenant that is not one")
		}
		opener := newDataKeyOpener(keys, id, datas[t.TenantID])
		for version := range opener.wraps { // one data key is enough: the others are wrapped by the same keys
			if _, err := opener.open(webhookDomain, strconv.Itoa(int(version))); err != nil {
				p.refuse("%s", wrongKey)
				return nil //nolint:nilerr // see above
			}
			break
		}
	}
	for _, s := range organizationSecrets {
		if _, err := checkOrganizationSecrets(p.dir, s.table, s.positions, s.purpose, keys); err != nil {
			p.refuse("%s", wrongKey)
			return nil //nolint:nilerr // see above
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
