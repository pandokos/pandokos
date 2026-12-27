package move_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// zeroOf is, for every table of the schema that has an organization_id or a tenant_id column, the rows that name the
// organization or one of its tenants, and those of the tables of their own rows.
func zeroOf(t *testing.T, c *cell, org *orgSet) map[string]int {
	t.Helper()
	ctx := context.Background()
	rows, err := c.w.DB.Super(t).Query(ctx, `SELECT c.relname,
			EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'organization_id' AND a.attnum > 0 AND NOT a.attisdropped),
			EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'tenant_id' AND a.attnum > 0 AND NOT a.attisdropped)
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'pandokos' AND c.relkind IN ('r','p') AND NOT c.relispartition ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	type tab struct {
		name        string
		byOrg, byTn bool
	}
	var tabs []tab
	for rows.Next() {
		var x tab
		if err := rows.Scan(&x.name, &x.byOrg, &x.byTn); err != nil {
			t.Fatal(err)
		}
		tabs = append(tabs, x)
	}
	rows.Close()
	ids := []string{}
	for _, tn := range org.Tenants {
		ids = append(ids, tn.ID)
	}
	out := map[string]int{}
	for _, x := range tabs {
		var n int
		var err error
		switch {
		case x.name == "organization":
			err = c.w.DB.Super(t).QueryRow(ctx, `SELECT count(*) FROM pandokos.organization WHERE id = $1::uuid`, org.ID.String()).Scan(&n)
		case x.name == "tenant":
			err = c.w.DB.Super(t).QueryRow(ctx, `SELECT count(*) FROM pandokos.tenant WHERE id = ANY($1::uuid[])`, ids).Scan(&n)
		case x.name == "app_user":
			err = c.w.DB.Super(t).QueryRow(ctx, `SELECT count(*) FROM pandokos.app_user WHERE tenant_id = ANY($1::uuid[]) OR id IN (SELECT user_id FROM pandokos.organization_user WHERE organization_id = $2::uuid)`, ids, org.ID.String()).Scan(&n)
		case x.byOrg && x.byTn:
			err = c.w.DB.Super(t).QueryRow(ctx, `SELECT count(*) FROM pandokos.`+x.name+` WHERE organization_id = $1::uuid OR tenant_id = ANY($2::uuid[])`, org.ID.String(), ids).Scan(&n)
		case x.byOrg:
			err = c.w.DB.Super(t).QueryRow(ctx, `SELECT count(*) FROM pandokos.`+x.name+` WHERE organization_id = $1::uuid`, org.ID.String()).Scan(&n)
		case x.byTn:
			err = c.w.DB.Super(t).QueryRow(ctx, `SELECT count(*) FROM pandokos.`+x.name+` WHERE tenant_id = ANY($1::uuid[])`, ids).Scan(&n)
		default:
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", x.name, err)
		}
		out[x.name] = n
	}
	return out
}

// TestOrganizationReleaseGuards is T-1605: no receipt, the receipt of another manifest, a record that changed, an
// organization that is not suspended and a wrong name are each refused, and nothing is deleted.
func TestOrganizationReleaseGuards(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "rg-a", "rg-b")
	dst.w.DB.CompleteUpgrade(t)
	dir := movedOrganization(t, src, dst, org)

	refused := func(t *testing.T, what, bundle, confirm string) {
		t.Helper()
		before := src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())
		if _, err := src.releaseOrganization(t, bundle, confirm, true); err == nil {
			t.Fatalf("%s: release succeeded", what)
		}
		if !equalDigests(before, src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())) {
			t.Errorf("%s: a refused release changed the source", what)
		}
	}
	t.Run("without a receipt", func(t *testing.T) {
		bare := copyDir(t, dir)
		if err := os.Remove(filepath.Join(bare, "receipt.json")); err != nil {
			t.Fatal(err)
		}
		refused(t, "no receipt", bare, org.Name)
	})
	t.Run("with the receipt of another manifest", func(t *testing.T) {
		other := copyDir(t, dir)
		b := readFile(t, filepath.Join(other, "receipt.json"))
		forged := strings.Replace(strings.Replace(b, `"manifest_sha256": "`, `"manifest_sha256": "0`, 1), `"manifest_sha256":"`, `"manifest_sha256":"0`, 1)
		if forged == b {
			t.Fatal("the receipt has no manifest_sha256")
		}
		if err := os.WriteFile(filepath.Join(other, "receipt.json"), []byte(forged), 0o600); err != nil {
			t.Fatal(err)
		}
		refused(t, "another manifest's receipt", other, org.Name)
	})
	t.Run("with a wrong name", func(t *testing.T) { refused(t, "a wrong name", dir, org.Name+"x") })
	t.Run("with the name of a tenant", func(t *testing.T) { refused(t, "the name of a tenant", dir, org.Tenants[0].Name) })
	t.Run("a record changed since the export", func(t *testing.T) {
		src.w.DB.SuperExecReplica(t, "a change", `UPDATE pandokos.organization_service_account SET name = name || '-x' WHERE organization_id = $1::uuid`, org.ID.String())
		refused(t, "a record of the organization changed", dir, org.Name)
		src.w.DB.SuperExecReplica(t, "undo", `UPDATE pandokos.organization_service_account SET name = left(name, length(name) - 2) WHERE organization_id = $1::uuid`, org.ID.String())
	})
	t.Run("a tenant's record changed since the export", func(t *testing.T) {
		src.w.DB.SeedUsageRecords(t, org.Tenants[1].UUID, 1)
		refused(t, "a usage record written after the export", dir, org.Name)
		src.w.DB.SuperExecReplica(t, "undo", `DELETE FROM pandokos.usage_record WHERE id = (SELECT id FROM pandokos.usage_record WHERE tenant_id = $1::uuid ORDER BY recorded_at DESC LIMIT 1)`, org.Tenants[1].ID)
	})
	t.Run("an organization that is not suspended", func(t *testing.T) {
		src.w.DB.SuperExecReplica(t, "activate", `UPDATE pandokos.organization SET state = 'active' WHERE id = $1::uuid`, org.ID.String())
		refused(t, "an active organization", dir, org.Name)
		src.w.DB.SuperExecReplica(t, "suspend", `UPDATE pandokos.organization SET state = 'suspended' WHERE id = $1::uuid`, org.ID.String())
	})
	t.Run("the key of the organization that the configuration cannot reach", func(t *testing.T) {
		src.w.DB.SuperExecReplica(t, "a key in the service", `INSERT INTO pandokos.organization_transit_key (organization_id, name) VALUES ($1::uuid, $2)`, org.ID.String(), "pandokos-org-"+org.ID.String())
		defer src.w.DB.SuperExecReplica(t, "undo", `DELETE FROM pandokos.organization_transit_key WHERE organization_id = $1::uuid`, org.ID.String())
		before := src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())
		_, err := move.Release(context.Background(), move.ReleaseOptions{Parts: moveParts(), Target: src.target("source", tenant.Pin{}),
			BundleDir: dir, ReceiptSHA256: receiptDigest(t, dir), Confirm: org.Name, DiscardPlatformEvents: true, DestroyTransitKey: true})
		if got := joined(refusal(t, err)); !strings.Contains(got, "--destroy-transit-key") || !strings.Contains(got, "cannot reach") {
			t.Errorf("the refusal does not say that the key cannot be reached: %s", got)
		}
		if !equalDigests(before, src.w.DB.OrganizationDigests(t, org.ID, org.tenantIDs())) {
			t.Error("a refused release changed the source")
		}
	})
	t.Run("a platform event a consumer may not have read", func(t *testing.T) {
		if _, err := src.w.DB.Super(t).Exec(context.Background(), `SELECT pandokos.platform_outbox_append('io.pandokos.tenant.deletion_cancelled.v1', $1::uuid, $1::text, '{}'::jsonb)`, org.Tenants[0].ID); err != nil {
			t.Fatal(err)
		}
		_, err := src.releaseOrganization(t, dir, org.Name, false)
		r := refusal(t, err)
		if got := joined(r); !strings.Contains(got, "platform event") || !strings.Contains(got, "--discard-platform-events") {
			t.Errorf("the refusal does not name the platform events and the flag: %s", got)
		}
	})
}

// TestOrganizationRelease is T-1606: after the release every table with an organization or a tenant column counts zero
// for them, the tail is saved, the platform events as the flag says, the platform's log holds organization.move_out,
// and another organization of the cell is byte for byte unchanged.
func TestOrganizationRelease(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	bystander := src.organization(t, "rl-other")
	org := src.organization(t, "rl-a", "rl-b")
	dst.w.DB.CompleteUpgrade(t)
	if _, err := src.w.DB.Super(t).Exec(context.Background(), `SELECT pandokos.platform_outbox_append('io.pandokos.tenant.deletion_cancelled.v1', $1::uuid, $1::text, '{}'::jsonb)`, org.Tenants[0].ID); err != nil {
		t.Fatal(err)
	}
	dir := movedOrganization(t, src, dst, org)
	if before := zeroOf(t, src, org); before["organization"] != 1 || before["tenant"] != 2 {
		t.Fatalf("the source holds %v before the release", before)
	}
	bystanderBefore := src.w.DB.OrganizationDigests(t, bystander.ID, bystander.tenantIDs())
	otherRows := zeroOf(t, src, bystander)

	// A refused credential of the suspended organization still writes a row after the head.
	src.w.DB.SealedOrganizationRow(t, org.ID, time.Now().UTC(), "auth.failure")
	src.w.DB.SealedRow(t, org.Tenants[0].UUID, time.Now().UTC(), "auth.failure")
	src.w.DB.SuperExecReplica(t, "a key in the service", `INSERT INTO pandokos.organization_transit_key (organization_id, name) VALUES ($1::uuid, $2)`, org.ID.String(), "pandokos-org-"+org.ID.String())
	rep, err := src.releaseOrganization(t, dir, org.Name, true)
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if rep.TransitKey == nil || rep.TransitKey.Name != "pandokos-org-"+org.ID.String() || rep.TransitKey.Destroyed {
		t.Errorf("the report of the key, from the database and without a configuration: %+v", rep.TransitKey)
	}
	if rep.PlatformEvents != 1 {
		t.Errorf("the release reports %d platform events removed, want 1", rep.PlatformEvents)
	}
	if b := readFile(t, filepath.Join(dir, "tail", "platform_outbox_event.copy")); !strings.Contains(b, "deletion_cancelled") {
		t.Error("the platform events were not saved before they were removed")
	}
	if rep.TailRows < 2 || rep.TailSaved == "" {
		t.Errorf("the tail: %d rows saved in %q, want the two written after the heads", rep.TailRows, rep.TailSaved)
	}
	if b := readFile(t, filepath.Join(dir, "tail", "organization_audit_event.copy")); !strings.Contains(b, "auth.failure") {
		t.Error("the tail of the organization's log was not saved")
	}
	if b := readFile(t, filepath.Join(dir, "tail", "tenants", org.Tenants[0].ID, "audit_event.copy")); !strings.Contains(b, "auth.failure") {
		t.Error("the tail of the tenant's log was not saved")
	}
	for table, n := range zeroOf(t, src, org) {
		if n != 0 {
			t.Errorf("%s still holds %d rows of the organization or of its tenants", table, n)
		}
	}
	if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.issuer_directory d WHERE d.scope = 'organization'
		AND NOT EXISTS (SELECT 1 FROM pandokos.organization_issuer i WHERE i.id = d.issuer_id)`); n != 0 {
		t.Errorf("the issuer directory holds %d rows of issuers that are gone", n)
	}
	var out, outDetail int
	src.w.DB.QueryRow(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'organization.move_out' AND resource_id = $1`, &out, org.ID.String())
	src.w.DB.QueryRow(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action IN ('organization.export_for_move', 'organization.move_out') AND resource_id = $1`, &outDetail, org.ID.String())
	if out != 1 || outDetail != 2 {
		t.Errorf("the platform's log holds %d rows organization.move_out and %d rows of the move: want 1 and 2", out, outDetail)
	}
	if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization WHERE id = $1::uuid`, org.ID.String()); n != 0 {
		t.Error("an organization row remains at the source: the organization exists elsewhere, no row in state deleted stays")
	}
	if res, _ := src.w.DB.VerifyAuditChain(t, "platform"); len(res.Breaks) != 0 {
		t.Errorf("the platform's chain breaks at the source: %+v", res.Breaks)
	}

	bystanderAfter := src.w.DB.OrganizationDigests(t, bystander.ID, bystander.tenantIDs())
	for table, was := range bystanderBefore {
		if _, filtered := otherRows[table]; !filtered {
			continue // a table of the whole platform: it holds the released organization's rows too
		}
		if bystanderAfter[table] != was {
			t.Errorf("release changed %s of another organization of the cell", table)
		}
	}
	if src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.provider`) == 0 || src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.model`) == 0 {
		t.Error("release removed dependencies")
	}
	// Moved, not deleted: it can come back.
	back := dst.exportOrganization(t, org)
	src.rewrapTo(t, dst, back)
	if _, err := src.importOrganization(t, back, tenant.Pin{}); err != nil {
		t.Fatalf("importing the organization again at the source: %v", err)
	}
}

// TestMoveSurvivesEventRetention: the retention of the outbox runs every hour for every organization, suspended or not.
// One pass between the export and the verification at the destination, and another at the source before the release,
// trims the oldest events; the comparison is of the window that still exists, so the verification and the release go on.
func TestMoveSurvivesEventRetention(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "rt-a", "rt-b")
	dst.w.DB.CompleteUpgrade(t)
	ctx := context.Background()
	dir := src.exportOrganization(t, org)

	// retain ages every event but the newest of the organization and of its tenants by two hours, as time would, and runs
	// the retention of one hour of the cell as its worker does.
	retain := func(c *cell) {
		t.Helper()
		sup := c.w.DB.Super(t)
		for _, q := range []string{
			`ALTER TABLE pandokos.organization_outbox_event DISABLE TRIGGER organization_outbox_event_guard`,
			`UPDATE pandokos.organization_outbox_event e SET recorded_at = recorded_at - interval '2 hours'
				WHERE organization_id = '` + org.ID.String() + `' AND id::text < (SELECT max(id::text) FROM pandokos.organization_outbox_event WHERE organization_id = e.organization_id)`,
			`ALTER TABLE pandokos.organization_outbox_event ENABLE TRIGGER organization_outbox_event_guard`,
		} {
			if _, err := sup.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		for _, tn := range org.Tenants {
			var head int64
			c.w.DB.QueryRow(t, `SELECT COALESCE(max(seq), 0) FROM pandokos.outbox_event WHERE tenant_id = $1::uuid`, &head, tn.ID)
			c.w.DB.AgeOutboxUpTo(t, tn.UUID, 2*time.Hour, head-1)
		}
		db := c.w.DB.Open(t, store.RoleWorker)
		if err := db.Platform(ctx, func(c context.Context, tx store.Tx) error {
			_, err := queries.New(tx).RetainOrganizationEvents(c, time.Now().Add(-time.Hour))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, tn := range org.Tenants {
			if err := db.WithTenant(ctx, tn.UUID, func(c context.Context, tx store.Tx) error {
				_, err := queries.New(tx).TenantOutboxRetention(c, queries.TenantOutboxRetentionParams{EventHours: 1, Batch: 1000})
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	countOf := func(c *cell) (orgEvents, tenantEvents int) {
		ids := []string{org.Tenants[0].ID, org.Tenants[1].ID}
		c.w.DB.QueryRow(t, `SELECT count(*)::int FROM pandokos.organization_outbox_event WHERE organization_id = $1::uuid`, &orgEvents, org.ID.String())
		c.w.DB.QueryRow(t, `SELECT count(*)::int FROM pandokos.outbox_event WHERE tenant_id = ANY($1::uuid[])`, &tenantEvents, ids)
		return orgEvents, tenantEvents
	}
	o0, t0 := countOf(src)
	if o0 < 2 || t0 < 2 {
		t.Fatalf("the fixture has %d organization events and %d tenant events, want at least two of each to leave a window", o0, t0)
	}

	dst.rewrapTo(t, src, dir)
	if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	retain(dst)
	if rep, err := move.Verify(ctx, move.VerifyOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}), BundleDir: dir, Version: "test"}); err != nil || len(rep.Differences) != 0 {
		t.Fatalf("verify at the destination after a retention pass: %+v %v", rep, err)
	}
	retain(src)
	if o1, t1 := countOf(src); o1 >= o0 || t1 >= t0 {
		t.Fatalf("the retention removed nothing at the source (%d to %d organization events, %d to %d tenant events)", o0, o1, t0, t1)
	}
	if _, err := src.releaseOrganization(t, dir, org.Name, true); err != nil {
		t.Fatalf("release after a retention pass: %v", err)
	}
}

// receiptDigest is the digest of the receipt as it is in the bundle, or one that no receipt has when there is none.
func receiptDigest(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "receipt.json"))
	if err != nil {
		return strings.Repeat("0", 64)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// releaseOrganization releases the organization at the cell, as the last step of a move.
func (c *cell) releaseOrganization(t *testing.T, dir, confirm string, discard bool) (*move.ReleaseReport, error) {
	t.Helper()
	return move.Release(context.Background(), move.ReleaseOptions{Parts: moveParts(), Target: c.target("source", tenant.Pin{}),
		BundleDir: dir, ReceiptSHA256: receiptDigest(t, dir), Confirm: confirm, DiscardPlatformEvents: discard})
}

// movedOrganization exports, re-wraps and imports: the whole way to a destination cell, and returns the bundle.
func movedOrganization(t *testing.T, src, dst *cell, org *orgSet) string {
	t.Helper()
	dir := src.exportOrganization(t, org)
	dst.rewrapTo(t, src, dir)
	if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	return dir
}
