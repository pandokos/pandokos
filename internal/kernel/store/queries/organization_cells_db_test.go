package queries_test

import (
	"context"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// organizationCellStatements exercises the statements of sprint 13.4 for cells and keys: the three questions of a cell
// pinned to an organization, the record of the key an organization has in the key service and the count of the key
// versions by form.
func organizationCellStatements(c context.Context, t *testing.T, d *dbtest.Database, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	gateway := d.Open(t, store.RoleGateway)
	admin := d.Open(t, store.RoleAdmin)
	worker := d.Open(t, store.RoleWorker)
	org := d.NewOrganization(t)
	other := d.NewOrganization(t)
	linked := d.SeedOrganizationTenant(t, org, "cell-linked")
	loose := d.SeedTenantBare(t, "cell-loose")
	d.SuperExecReplica(t, "the tenant has no link", `DELETE FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, loose.String())

	if err := gateway.Unscoped(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("CellOrganizationOf")
		if got, err := q.CellOrganizationOf(c, linked.String()); err != nil || got != org.String() {
			t.Errorf("CellOrganizationOf: %q %v, want %s", got, err, org)
		}
		if got, err := q.CellOrganizationOf(c, loose.String()); err != nil || got != "" {
			t.Errorf("CellOrganizationOf of a tenant without organization: %q %v, want an empty string", got, err)
		}
		mark("CellOrganizationHolds")
		if got, err := q.CellOrganizationHolds(c, queries.CellOrganizationHoldsParams{Organization: org.String(), Tenant: linked.String()}); err != nil || !got {
			t.Errorf("CellOrganizationHolds: %v %v, want true", got, err)
		}
		if got, err := q.CellOrganizationHolds(c, queries.CellOrganizationHoldsParams{Organization: other.String(), Tenant: linked.String()}); err != nil || got {
			t.Errorf("CellOrganizationHolds of another organization: %v %v, want false", got, err)
		}
		mark("CellOutsideOrganization")
		before, err := q.CellOutsideOrganization(c, org.String())
		if err != nil || before < 2 {
			t.Errorf("CellOutsideOrganization: %d %v, want at least the other organization and the loose tenant", before, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("the questions of a pinned cell: %v", err)
	}

	d.SeedOrganizationKEK(t, org)
	err := admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("CreateOrganizationTransitKey")
		if err := q.CreateOrganizationTransitKey(c, queries.CreateOrganizationTransitKeyParams{Organization: org.String(), Name: "org-key-" + org.String()}); err != nil {
			return err
		}
		if err := q.CreateOrganizationTransitKey(c, queries.CreateOrganizationTransitKeyParams{Organization: org.String(), Name: "org-key-again"}); err != nil {
			t.Errorf("CreateOrganizationTransitKey twice: %v", err)
		}
		mark("GetOrganizationTransitKey")
		k, err := q.GetOrganizationTransitKey(c, org.String())
		if err != nil || k.Name != "org-key-"+org.String() || k.DestroyedAt != nil {
			t.Errorf("GetOrganizationTransitKey: %+v %v", k, err)
		}
		mark("OrganizationTransitKeyState")
		st, err := q.OrganizationTransitKeyState(c, org.String())
		if err != nil || st.Name != k.Name || st.Destroyed || st.InUse {
			t.Errorf("OrganizationTransitKeyState: %+v %v", st, err)
		}
		mark("ListOrganizationTransitKeys")
		all, err := q.ListOrganizationTransitKeys(c)
		if err != nil || len(all) != 1 || all[0].OrganizationID != org.String() {
			t.Errorf("ListOrganizationTransitKeys: %+v %v", all, err)
		}
		mark("CountOrganizationKEKsByForm")
		forms, err := q.CountOrganizationKEKsByForm(c)
		if err != nil || len(forms) == 0 || !slices.ContainsFunc(forms, func(r queries.CountOrganizationKEKsByFormRow) bool { return r.Versions >= 1 }) {
			t.Errorf("CountOrganizationKEKsByForm: %+v %v", forms, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the statements of the transit key: %v", err)
	}

	d.SuperExecReplica(t, "the organization is deleted", `UPDATE pandokos.organization SET state = 'deleted' WHERE id = $1::uuid`, org.String())
	err = worker.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("ListOrganizationTransitKeysToDestroy")
		due, err := q.ListOrganizationTransitKeysToDestroy(c, 10)
		if err != nil || len(due) != 1 || due[0].OrganizationID != org.String() {
			t.Errorf("ListOrganizationTransitKeysToDestroy: %+v %v", due, err)
		}
		mark("MarkOrganizationTransitKeyDestroyed")
		if n, err := q.MarkOrganizationTransitKeyDestroyed(c, org.String()); err != nil || n != 1 {
			t.Errorf("MarkOrganizationTransitKeyDestroyed: %d %v", n, err)
		}
		if n, err := q.MarkOrganizationTransitKeyDestroyed(c, org.String()); err != nil || n != 0 {
			t.Errorf("MarkOrganizationTransitKeyDestroyed twice: %d %v", n, err)
		}
		if due, err := q.ListOrganizationTransitKeysToDestroy(c, 10); err != nil || len(due) != 0 {
			t.Errorf("ListOrganizationTransitKeysToDestroy after: %+v %v", due, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the statements of the destruction: %v", err)
	}
}
