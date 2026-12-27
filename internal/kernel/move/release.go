package move

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Release removes a moved organization and its tenants at the source (section 5.3). It is guarded exactly: the bundle's
// receipt has the digest that the import printed and names this manifest, the organization is still suspended, the
// confirmation is its name, the tenants it
// links are those of the manifest and every record file still equals the cell's rows (the logs as prefixes). Then,
// in one transaction with the triggers off for it alone, it saves the tail of every chain, deletes the rows of each
// tenant and then the organization's, table by table in the reverse of the inventories' order, each by a constant
// statement; counts every table that has a tenant_id or an organization_id column, which must be zero or the
// transaction rolls back; and, with the triggers on again, writes organization.move_out in the platform's log. The
// organization's key in the key service is destroyed after the commit when the operator asked for it, which is refused
// unless the receipt says that the destination names the key otherwise.
func Release(ctx context.Context, o ReleaseOptions) (*ReleaseReport, error) {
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
	tenants := make([]tenant.ID, len(m.Tenants))
	for i, t := range m.Tenants {
		if tenants[i], err = tenant.ParseID(t.TenantID); err != nil {
			return nil, errors.New("the manifest names a tenant that is not one")
		}
	}
	receipt, err := givenReceipt(o.BundleDir, o.ReceiptSHA256)
	switch {
	case err != nil:
		return nil, err
	case receipt.ManifestSHA256 != sum:
		return nil, &Refusal{Reasons: []string{"the receipt names another manifest: the organization was imported from another bundle"}}
	}
	var keys *keyService
	if o.Config != nil {
		var closeKeys func()
		if keys, closeKeys, err = providersOf(ctx, o.Config); err != nil {
			return nil, fmt.Errorf("the source configuration: %w", err)
		}
		defer closeKeys()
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

	tx, err := conn.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := settle(ctx, tx, org); err != nil {
		return nil, err
	}

	// The organization row is locked first: a writer of any table that points at it waits until this transaction
	// ends, and fails when it has. Every statement after this one sees what was committed before it.
	var locked int
	switch err := tx.QueryRow(ctx, sqlLockOrganization).Scan(&locked); {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, &Refusal{Reasons: []string{"the organization does not exist in this cell: it was released already, or never was here"}}
	case err != nil:
		return nil, fmt.Errorf("cannot lock the organization: %w", err)
	}
	// Then the row of each tenant, for the tables that point at the tenant alone: the ledger, its audit log, its events.
	// The head of its audit chain goes first, in the order of a writer of the log, so that neither waits for the other.
	// A tenant that is not here is a reason of the preflight.
	for _, id := range tenants {
		if err := setTenant(ctx, tx, id); err != nil {
			return nil, err
		}
		for _, sql := range []string{sqlLockTenantChain, sqlLockTenant} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return nil, fmt.Errorf("cannot lock a tenant: %w", err)
			}
		}
	}
	reasons, err = releasePreflight(ctx, tx, o, m, tenants)
	if err != nil {
		return nil, err
	}
	// The key the organization has in the key service is the one the database records, whatever the configuration says.
	keyName := ""
	switch err := tx.QueryRow(ctx, sqlTransitKeyName).Scan(&keyName); {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return nil, fmt.Errorf("cannot read the organization's key: %w", err)
	case o.DestroyTransitKey && (keys == nil || keys.orgKeys == nil):
		reasons = append(reasons, "--destroy-transit-key was asked and the configuration of the source cannot reach the organization's key in the key service (give --config with organization_keys on)")
	}
	// A destination that names the key as the source does may have taken it over: destroying it would lose the
	// organization there.
	if o.DestroyTransitKey {
		switch d := receipt.Destination.TransitKey; {
		case d == nil:
			reasons = append(reasons, "the receipt does not say which key the destination uses: release without --destroy-transit-key")
		case d.Name == keyName:
			reasons = append(reasons, "the destination names the organization's key the same, so it may be using it; nothing was changed. Release without --destroy-transit-key, and delete the key in the source's key service by hand only after checking that the destination does not use it")
		}
	}
	if len(reasons) == 0 {
		cmp, err := compareBundle(ctx, tx, o.BundleDir, m, org, compareMode{}, o.Parts)
		if err != nil {
			return nil, err
		}
		for _, d := range cmp.diffs {
			reasons = append(reasons, "the cell's copy is not the bundle's, export again: "+d)
		}
	}
	if len(reasons) > 0 {
		return nil, &Refusal{Reasons: reasons}
	}

	rep := &ReleaseReport{}
	if err := saveTails(ctx, tx, o, m, org, tenants, rep); err != nil {
		return nil, err
	}
	if keyName != "" {
		rep.TransitKey = &TransitKeyReport{Name: keyName}
	}

	if _, err := tx.Exec(ctx, sqlSetReplica); err != nil {
		return nil, fmt.Errorf("cannot turn the triggers off for the transaction: %w", err)
	}
	removed := map[string]int64{}
	remove := func(name, sql string) error {
		if sql == "" {
			return nil
		}
		tag, err := tx.Exec(ctx, sql)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		removed[name] += tag.RowsAffected()
		return nil
	}
	for _, id := range tenants {
		if err := setTenant(ctx, tx, id); err != nil {
			return nil, err
		}
		for _, p := range o.Parts {
			for _, t := range p.Released {
				if err := remove(t.Name, t.Delete); err != nil {
					return nil, err
				}
			}
		}
		inventory := Inventory(o.Parts)
		for i := len(inventory) - 1; i >= 0; i-- {
			if err := remove(inventory[i].Name, inventory[i].Delete); err != nil {
				return nil, err
			}
		}
	}
	for _, e := range organizationExtras {
		if err := remove(e.name, e.delete); err != nil {
			return nil, err
		}
	}
	inventory := OrganizationInventory(o.Parts)
	for i := len(inventory) - 1; i >= 0; i-- {
		if err := remove(inventory[i].Name, inventory[i].Delete); err != nil {
			return nil, err
		}
	}
	if err := zeroCount(ctx, tx, o.Parts, org, tenants); err != nil {
		return nil, err
	}
	for name, n := range removed {
		if n > 0 {
			rep.Removed = append(rep.Removed, TableCount{Table: name, Rows: n})
		}
	}
	slices.SortFunc(rep.Removed, func(a, b TableCount) int { return strings.Compare(a.Table, b.Table) })

	// The triggers back on: the platform's row is sealed into its chain.
	if _, err := tx.Exec(ctx, sqlSetOrigin); err != nil {
		return nil, fmt.Errorf("cannot turn the triggers back on: %w", err)
	}
	detail, err := jsonText(map[string]any{"manifest_sha256": sum, "source_manifest_sha256": m.sourceDigest(sum), "source_cell": o.CellName,
		"destination_cell": receipt.Destination.CellName, "organization_name": m.OrganizationName, "tenants": len(tenants),
		"removed": removed, "tail_rows": rep.TailRows, "platform_events_discarded": rep.PlatformEvents})
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, sqlPlatformAudit, "organization.move_out", org.String(), detail); err != nil {
		return nil, fmt.Errorf("cannot write the row in the platform's log: %w", err)
	}
	for _, id := range tenants {
		if _, err := tx.Exec(ctx, sqlNotifyTenant, id.String()); err != nil {
			return nil, fmt.Errorf("cannot tell the cell's processes: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, sqlNotifyOrganization, org.String()); err != nil {
		return nil, fmt.Errorf("cannot tell the cell's processes: %w", err)
	}
	if _, err := tx.Exec(ctx, sqlNotifyIssuers); err != nil {
		return nil, fmt.Errorf("cannot tell the cell's processes: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("the release was not committed: %w", err)
	}

	if rep.TransitKey != nil && o.DestroyTransitKey && keys != nil && keys.orgKeys != nil {
		if err := keys.orgKeys.DestroyKey(ctx, keyName); err != nil {
			return rep, fmt.Errorf("the organization was released, but its key %s in the key service was not destroyed: %w", keyName, err)
		}
		rep.TransitKey.Destroyed = true
	}
	return rep, nil
}

// releasePreflight returns the reasons a release is refused: the organization is suspended and has the name of the
// manifest and the one confirmed, links the tenants of the manifest and no others, and no platform event names its
// tenants unless the operator accepted their removal.
func releasePreflight(ctx context.Context, tx pgx.Tx, o ReleaseOptions, m *Manifest, tenants []tenant.ID) ([]string, error) {
	var reasons []string
	var name, state string
	if err := tx.QueryRow(ctx, sqlOrganizationRow, m.OrganizationID).Scan(&name, &state); err != nil {
		return nil, fmt.Errorf("cannot read the organization: %w", err)
	}
	if state != "suspended" {
		reasons = append(reasons, "the organization is not suspended (its state is "+state+"): it was resumed, or it serves; an organization that serves is not released")
	}
	if name != m.OrganizationName {
		reasons = append(reasons, "the organization of this cell does not have the name the manifest records")
	}
	if o.Confirm != name {
		reasons = append(reasons, "--confirm must be the organization's name")
	}
	rs, err := tx.Query(ctx, sqlOrganizationTenants)
	if err != nil {
		return nil, fmt.Errorf("cannot read the tenants of the organization: %w", err)
	}
	var linked []string
	for rs.Next() {
		var id, tname, tstate string
		var deleting bool
		if err := rs.Scan(&id, &tname, &tstate, &deleting); err != nil {
			rs.Close()
			return nil, err
		}
		linked = append(linked, id)
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return nil, err
	}
	var bundled []string
	for _, id := range tenants {
		bundled = append(bundled, id.String())
	}
	slices.Sort(linked)
	slices.Sort(bundled)
	if !slices.Equal(linked, bundled) {
		reasons = append(reasons, "the tenants of the organization are not those of the manifest: a tenant was added or taken away since the export")
	}
	if !o.DiscardPlatformEvents {
		var total, first, last int64
		for _, id := range tenants {
			if err := setTenant(ctx, tx, id); err != nil {
				return nil, err
			}
			var n, lo, hi int64
			if err := tx.QueryRow(ctx, sqlPlatformEvents).Scan(&n, &lo, &hi); err != nil {
				return nil, fmt.Errorf("cannot read the platform's events: %w", err)
			}
			if n > 0 && total == 0 {
				first = lo
			}
			total += n
			last = max(last, hi)
		}
		if total > 0 {
			reasons = append(reasons, fmt.Sprintf("%d platform events name the organization's tenants (sequence %d to %d): the platform's events are pulled and this tool cannot "+
				"know that every consumer has read them, and a release removes them from this cell; read them (exportEvents) and run the release "+
				"again with --discard-platform-events", total, first, last))
		}
	}
	return reasons, nil
}

// saveTails writes, before anything goes, the rows the source wrote after the export: the audit rows of the
// organization and of each tenant after the heads of the manifest, and the platform's events about the tenants.
func saveTails(ctx context.Context, tx pgx.Tx, o ReleaseOptions, m *Manifest, org organization.ID, tenants []tenant.ID, rep *ReleaseReport) error {
	dir := filepath.Join(o.BundleDir, tailDir)
	save := func(sql, path string) (int64, error) {
		var buf bytes.Buffer
		n, err := copyOut(ctx, tx, &buf, sql)
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return 0, nil
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return 0, fmt.Errorf("cannot save the tail: %w", err)
		}
		return n, writeFileAtomic(path, buf.Bytes())
	}
	head := func(seq int64) error {
		if _, err := tx.Exec(ctx, sqlSetConfig, "pandokos_move.head", strconv.FormatInt(seq, 10)); err != nil {
			return fmt.Errorf("cannot set the head: %w", err)
		}
		return nil
	}
	if err := setOrganization(ctx, tx, org); err != nil {
		return err
	}
	if err := head(m.Organization.AuditHead.Seq); err != nil {
		return err
	}
	n, err := save(sqlOrganizationAuditTail, filepath.Join(dir, "organization_audit_event.copy"))
	if err != nil {
		return fmt.Errorf("audit tail of the organization: %w", err)
	}
	rep.TailRows += n
	var events bytes.Buffer
	for i, id := range tenants {
		if err := setTenant(ctx, tx, id); err != nil {
			return err
		}
		if err := head(m.Tenants[i].AuditHead.Seq); err != nil {
			return err
		}
		n, err := save(sqlAuditTail, filepath.Join(dir, tenantsDir, id.String(), "audit_event.copy"))
		if err != nil {
			return fmt.Errorf("audit tail of tenant %s: %w", id, err)
		}
		rep.TailRows += n
		// The platform's events that name a tenant are removed with it (their foreign key forces it, and an
		// append-only log has a hole where they were); the operator accepted that with the flag, and the rows
		// are saved first.
		k, err := copyOut(ctx, tx, &events, sqlPlatformEventsTail)
		if err != nil {
			return fmt.Errorf("platform events: %w", err)
		}
		rep.PlatformEvents += k
	}
	if rep.TailRows > 0 {
		rep.TailSaved = dir
	}
	if rep.PlatformEvents > 0 {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("cannot save the platform's events: %w", err)
		}
		return writeFileAtomic(filepath.Join(dir, "platform_outbox_event.copy"), events.Bytes())
	}
	return nil
}

// zeroCount counts, for the organization and for each tenant of the transaction, every table of the catalogue that
// has an organization_id or a tenant_id column, and the rows of the organization and of the tenants themselves. A
// table the catalogue has and no count of this version of the tool covers, or a table that still holds a row, fails:
// the transaction rolls back and nothing is released.
func zeroCount(ctx context.Context, tx pgx.Tx, parts []Part, org organization.ID, tenants []tenant.ID) error {
	byTenant, byOrganization := map[string]string{}, map[string]string{}
	for _, t := range Inventory(parts) {
		if t.Count != "" {
			byTenant[t.Name] = t.Count
		}
	}
	for _, p := range parts {
		for _, t := range p.Released {
			byTenant[t.Name] = t.Count
		}
	}
	for _, t := range OrganizationInventory(parts) {
		if t.Count != "" {
			byOrganization[t.Name] = t.Count
		}
	}
	for _, e := range organizationExtras {
		if e.count != "" {
			byOrganization[e.name] = e.count
		}
	}
	// app_user is counted for the tenants' users by the tenant, and for the organization's by the organization.
	byOrganization["app_user"] = "SELECT count(*) FROM pandokos.app_user WHERE id IN " + usersOfOrganization

	rs, err := tx.Query(ctx, sqlScopedTables)
	if err != nil {
		return fmt.Errorf("cannot list the tables of the schema: %w", err)
	}
	var unknown []string
	for rs.Next() {
		var name string
		var hasOrg, hasTenant bool
		if err := rs.Scan(&name, &hasOrg, &hasTenant); err != nil {
			rs.Close()
			return err
		}
		if _, ok := byOrganization[name]; hasOrg && !ok {
			unknown = append(unknown, name)
		}
		// A table of both columns that the organization's inventory counts by its own holds the rows of the tenants
		// of the organization: a row names the organization of its tenant.
		if _, ok := byTenant[name]; hasTenant && !ok && (!hasOrg || byOrganization[name] == "") {
			unknown = append(unknown, name)
		}
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return err
	}
	if len(unknown) > 0 {
		return fmt.Errorf("tables have an organization_id or a tenant_id column this version of the tool does not know: nothing was released: %s", strings.Join(unknown, ", "))
	}

	var left []string
	count := func(scope, name, sql string) error {
		var c int64
		if err := tx.QueryRow(ctx, sql).Scan(&c); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if c != 0 {
			left = append(left, fmt.Sprintf("%s of %s (%d)", name, scope, c))
		}
		return nil
	}
	if err := setOrganization(ctx, tx, org); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(byOrganization)) {
		if err := count("the organization", name, byOrganization[name]); err != nil {
			return err
		}
	}
	for _, id := range tenants {
		if err := setTenant(ctx, tx, id); err != nil {
			return err
		}
		for _, name := range slices.Sorted(maps.Keys(byTenant)) {
			if err := count("tenant "+id.String(), name, byTenant[name]); err != nil {
				return err
			}
		}
	}
	if len(left) > 0 {
		return fmt.Errorf("rows of the organization remain after the deletes, nothing was released: %s", strings.Join(left, ", "))
	}
	return nil
}
