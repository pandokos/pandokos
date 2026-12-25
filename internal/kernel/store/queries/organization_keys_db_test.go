package queries_test

import (
	"context"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// organizationKeyStatements exercises the statements of the rewrap with organization keys (sprint 13.1): the
// lists of organizations, of their tenants and of the tenants that have none, the count of the data keys in the
// installation form and the lock of the data keys of a tenant.
func organizationKeyStatements(c context.Context, t *testing.T, d *dbtest.Database, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	worker := d.Open(t, store.RoleWorker)
	org := d.NewOrganization(t)
	linked := d.SeedOrganizationTenant(t, org, "rewrap-linked")
	loose := d.SeedTenantBare(t, "rewrap-loose")
	d.SuperExecReplica(t, "the tenant has no link", `DELETE FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, loose.String())
	for _, tid := range []string{linked.String(), loose.String()} {
		d.SeedDataKey(t, tid)
	}
	err := worker.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("ListOrganizationStates")
		states, err := q.ListOrganizationStates(c)
		if err != nil {
			return err
		}
		found := false
		for _, s := range states {
			found = found || s.ID == org.String()
		}
		if !found {
			t.Errorf("ListOrganizationStates: %d rows, the organization is not among them", len(states))
		}
		mark("ListOrganizationTenantsForRewrap")
		if ids, err := q.ListOrganizationTenantsForRewrap(c, org.String()); err != nil || len(ids) != 1 || ids[0] != linked.String() {
			t.Errorf("ListOrganizationTenantsForRewrap: %v %v", ids, err)
		}
		mark("OrganizationKEKStale")
		if n, err := q.OrganizationKEKStale(c, queries.OrganizationKEKStaleParams{Organization: org.String(), Version: 1, KekVersion: "none"}); err != nil || n != 1 {
			t.Errorf("OrganizationKEKStale: %d %v", n, err)
		}
		mark("ListUnlinkedTenantsForRewrap")
		if ids, err := q.ListUnlinkedTenantsForRewrap(c); err != nil || !slices.Contains(ids, loose.String()) || slices.Contains(ids, linked.String()) {
			t.Errorf("ListUnlinkedTenantsForRewrap: %v %v", ids, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the statements of the rewrap: %v", err)
	}
	err = worker.WithTenant(c, linked, func(c context.Context, tx store.Tx) error {
		mark("CountInstallationDataKeys")
		if n, err := queries.New(tx).CountInstallationDataKeys(c); err != nil || n != 1 {
			t.Errorf("CountInstallationDataKeys: %d %v", n, err)
		}
		mark("LockDataKeys")
		rows, err := queries.New(tx).LockDataKeys(c)
		if err != nil || len(rows) != 1 || rows[0].Version != 1 {
			t.Errorf("LockDataKeys: %+v %v", rows, err)
		}
		mark("LockDataKeysToMove")
		moved, err := queries.New(tx).LockDataKeysToMove(c, queries.LockDataKeysToMoveParams{OrganizationVersion: 1, KekVersion: "none"})
		if err != nil || len(moved) != 1 || moved[0].Version != 1 {
			t.Errorf("LockDataKeysToMove: %+v %v", moved, err)
		}
		mark("ActiveKEKVersionID")
		if id, err := queries.New(tx).ActiveKEKVersionID(c); err != nil || id == "" {
			t.Errorf("ActiveKEKVersionID: %q %v", id, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("LockDataKeys: %v", err)
	}
}
