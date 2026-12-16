package tenantmove

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Release removes a moved tenant's rows at the source (section 5.6). It is guarded exactly: the bundle's
// receipt names this manifest, the tenant is still suspended, the confirmation is the tenant's name, and
// every record file still equals the cell's rows (the audit log as a prefix). Then, in one transaction with
// the triggers off for it alone, it deletes the tenant's rows table by table, in the reverse of the
// inventory's order, each by a constant statement filtered by the tenant; counts every table that has a
// tenant_id column for that tenant, which must be zero or the transaction rolls back; and, with the
// triggers on again, writes tenant.move_out in the platform's log. The tenant's link to its organization goes with
// its rows. Dependencies and other tenants are never touched.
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
	id, err := tenant.ParseID(m.TenantID)
	if err != nil {
		return nil, errors.New("the manifest names no tenant")
	}
	receipt, err := ReadReceipt(o.BundleDir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, &Refusal{Reasons: []string{"the bundle has no receipt: the tenant was not imported from it (run tenant-move import first)"}}
	case err != nil:
		return nil, &Refusal{Reasons: []string{"the receipt of the bundle is not valid"}}
	case receipt.ManifestSHA256 != sum:
		return nil, &Refusal{Reasons: []string{"the receipt names another manifest: the tenant was imported from another bundle"}}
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
	if err := settle(ctx, tx, id); err != nil {
		return nil, err
	}

	// The tenant row is locked first: a writer of any table that points at it waits until this transaction
	// ends, and fails when it has. Every statement after this one sees what was committed before it.
	var locked int
	switch err := tx.QueryRow(ctx, sqlLockTenant).Scan(&locked); {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, &Refusal{Reasons: []string{"the tenant does not exist in this cell: it was released already, or never was here"}}
	case err != nil:
		return nil, fmt.Errorf("cannot lock the tenant: %w", err)
	}
	reasons, err = releasePreflight(ctx, tx, o, m, id)
	if err != nil {
		return nil, err
	}
	var cmp *comparison
	if len(reasons) == 0 {
		if cmp, err = compareBundle(ctx, tx, o.BundleDir, m, compareMode{}, o.Parts); err != nil {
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
	// The tail of the audit log: the rows after the head of the manifest are the source's last words about
	// the tenant, saved before they go.
	var tail bytes.Buffer
	if rep.TailRows, err = copyOut(ctx, tx, &tail, sqlAuditTail); err != nil {
		return nil, fmt.Errorf("audit tail: %w", err)
	}
	if rep.TailRows > 0 {
		if err := os.MkdirAll(filepath.Join(o.BundleDir, tailDir), 0o700); err != nil {
			return nil, fmt.Errorf("cannot save the audit tail: %w", err)
		}
		path := filepath.Join(o.BundleDir, tailDir, "audit_event.copy")
		if err := writeFileAtomic(path, tail.Bytes()); err != nil {
			return nil, err
		}
		rep.TailSaved = path
	}

	// The platform's events that name the tenant are removed with it (their foreign key forces it, and an
	// append-only log has a hole where they were); the operator accepted that with the flag, and the rows are
	// saved first.
	var events bytes.Buffer
	if rep.PlatformEvents, err = copyOut(ctx, tx, &events, sqlPlatformEventsTail); err != nil {
		return nil, fmt.Errorf("platform events: %w", err)
	}
	if rep.PlatformEvents > 0 {
		if err := os.MkdirAll(filepath.Join(o.BundleDir, tailDir), 0o700); err != nil {
			return nil, fmt.Errorf("cannot save the platform's events: %w", err)
		}
		if err := writeFileAtomic(filepath.Join(o.BundleDir, tailDir, "platform_outbox_event.copy"), events.Bytes()); err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(ctx, sqlSetReplica); err != nil {
		return nil, fmt.Errorf("cannot turn the triggers off for the transaction: %w", err)
	}
	// The link of the tenant to its organization goes first (sprint 13.1, D-21): the tenant leaves its organization
	// with its rows, the destination adopts it into one of its own. The organization stays, with its other
	// tenants, or with none: the platform deletes it. Its log keeps what it recorded.
	if tag, err := tx.Exec(ctx, sqlDeleteOrganizationLink); err != nil {
		return nil, fmt.Errorf("organization_tenant: %w", err)
	} else if tag.RowsAffected() > 0 {
		rep.Removed = append(rep.Removed, TableCount{Table: "organization_tenant", Rows: tag.RowsAffected()})
	}
	for _, p := range o.Parts {
		for _, t := range p.Released {
			tag, err := tx.Exec(ctx, t.Delete)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", t.Name, err)
			}
			if tag.RowsAffected() > 0 {
				rep.Removed = append(rep.Removed, TableCount{Table: t.Name, Rows: tag.RowsAffected()})
			}
		}
	}
	// The identities of the organization's issuers that name the tenant's accounts go with the tenant's accounts.
	if tag, err := tx.Exec(ctx, sqlDeleteIdentityMapping); err != nil {
		return nil, fmt.Errorf("identity_mapping: %w", err)
	} else if tag.RowsAffected() > 0 {
		rep.Removed = append(rep.Removed, TableCount{Table: "identity_mapping", Rows: tag.RowsAffected()})
	}
	if tag, err := tx.Exec(ctx, sqlDeleteMirroredIssuers); err != nil {
		return nil, fmt.Errorf("organization_issuer: %w", err)
	} else if tag.RowsAffected() > 0 {
		rep.Removed = append(rep.Removed, TableCount{Table: "organization_issuer", Rows: tag.RowsAffected()})
	}
	inventory := Inventory(o.Parts)
	for i := len(inventory) - 1; i >= 0; i-- {
		t := inventory[i]
		if t.Delete == "" {
			continue
		}
		tag, err := tx.Exec(ctx, t.Delete)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Name, err)
		}
		rep.Removed = append(rep.Removed, TableCount{Table: t.Name, Rows: tag.RowsAffected()})
	}
	if err := zeroCount(ctx, tx, o.Parts); err != nil {
		return nil, err
	}

	// The triggers back on: the platform's row is sealed into its chain.
	if _, err := tx.Exec(ctx, sqlSetOrigin); err != nil {
		return nil, fmt.Errorf("cannot turn the triggers back on: %w", err)
	}
	removed := map[string]int64{}
	for _, c := range rep.Removed {
		removed[c.Table] = c.Rows
	}
	detail, err := jsonText(map[string]any{"manifest_sha256": sum, "source_manifest_sha256": m.sourceDigest(sum), "source_cell": o.CellName, "destination_cell": receipt.Destination.CellName,
		"removed": removed, "tail_rows": rep.TailRows, "platform_events_discarded": rep.PlatformEvents})
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, sqlPlatformAudit, "tenant.move_out", id.String(), detail); err != nil {
		return nil, fmt.Errorf("cannot write the row in the platform's log: %w", err)
	}
	if _, err := tx.Exec(ctx, sqlNotifyTenant, id.String()); err != nil {
		return nil, fmt.Errorf("cannot tell the cell's processes: %w", err)
	}
	if _, err := tx.Exec(ctx, sqlNotifyIssuers); err != nil {
		return nil, fmt.Errorf("cannot tell the cell's processes: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("the release was not committed: %w", err)
	}
	return rep, nil
}

// releasePreflight returns the reasons a release is refused: the tenant is suspended, has no deletion row and
// is not closed, its name is the one confirmed and the one of the manifest.
func releasePreflight(ctx context.Context, tx pgx.Tx, o ReleaseOptions, m *Manifest, id tenant.ID) ([]string, error) {
	var reasons []string
	var name, state string
	if err := tx.QueryRow(ctx, sqlTenantRow, id.String()).Scan(&name, &state); err != nil {
		return nil, fmt.Errorf("cannot read the tenant: %w", err)
	}
	if state != "suspended" {
		reasons = append(reasons, "the tenant is not suspended (its state is "+state+"): it was resumed, or it serves; a tenant that serves is not released")
	}
	if name != m.TenantName {
		reasons = append(reasons, "the tenant of this cell does not have the name the manifest records")
	}
	if o.Confirm != name {
		reasons = append(reasons, "--confirm must be the tenant's name")
	}
	if !o.DiscardPlatformEvents {
		var n, first, last int64
		if err := tx.QueryRow(ctx, sqlPlatformEvents).Scan(&n, &first, &last); err != nil {
			return nil, fmt.Errorf("cannot read the platform's events: %w", err)
		}
		if n > 0 {
			reasons = append(reasons, fmt.Sprintf("%d platform events name the tenant (sequence %d to %d): the platform's events are pulled and this tool cannot "+
				"know that every consumer has read them, and a release removes them from this cell; read them (exportEvents) and run the release "+
				"again with --discard-platform-events", n, first, last))
		}
	}
	for _, c := range []struct{ sql, what string }{{sqlTenantDeletion, "the tenant is being deleted"}, {sqlTenantClosed, "the tenant is closed"}} {
		var n int
		if err := tx.QueryRow(ctx, c.sql, id.String()).Scan(&n); err != nil {
			return nil, fmt.Errorf("cannot read the tenant: %w", err)
		}
		if n > 0 {
			reasons = append(reasons, c.what)
		}
	}
	return reasons, nil
}

// zeroCount counts, for the tenant of the transaction, every table of the catalogue that has a tenant_id
// column, and the tenant's own row. A table the catalogue has and the inventory has no count for, or a table
// that still holds a row, fails: the transaction rolls back.
func zeroCount(ctx context.Context, tx pgx.Tx, parts []Part) error {
	counts := map[string]string{}
	for _, t := range Inventory(parts) {
		if t.Count != "" {
			counts[t.Name] = t.Count
		}
	}
	// The link of the tenant to its organization (sprint 13.1) is no table of the inventory, which is the one of
	// v0.4: the release deleted it, and a link that is still there fails the count as any row left.
	counts["organization_tenant"] = "SELECT count(*) FROM pandokos.organization_tenant WHERE " + ByTenant
	for _, p := range parts {
		for _, t := range p.Released {
			counts[t.Name] = t.Count
		}
	}
	// The log of an organization keeps what it recorded about the tenant: nothing to count.
	counts["organization_outbox_event"] = "SELECT 0::bigint"
	counts["identity_mapping"] = "SELECT count(*) FROM pandokos.identity_mapping WHERE " + ByTenant
	counts["organization_issuer"] = "SELECT count(*) FROM pandokos.organization_issuer WHERE legacy_tenant_id = (SELECT pandokos.current_tenant_id())"
	rs, err := tx.Query(ctx, sqlTenantIDTables)
	if err != nil {
		return fmt.Errorf("cannot list the tables of the schema: %w", err)
	}
	var names []string
	for rs.Next() {
		var n string
		if err := rs.Scan(&n); err != nil {
			rs.Close()
			return err
		}
		names = append(names, n)
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return err
	}
	names = append(names, "tenant")
	var left []string
	for _, n := range names {
		stmt, ok := counts[n]
		if !ok {
			return fmt.Errorf("table %s has a tenant_id column this version of the tool does not know: nothing was released", n)
		}
		var c int64
		if err := tx.QueryRow(ctx, stmt).Scan(&c); err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		if c != 0 {
			left = append(left, fmt.Sprintf("%s (%d)", n, c))
		}
	}
	if len(left) > 0 {
		return fmt.Errorf("rows of the tenant remain after the deletes, nothing was released: %s", strings.Join(left, ", "))
	}
	return nil
}
