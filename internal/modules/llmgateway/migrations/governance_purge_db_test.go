package migrations_test

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
)

// T-1547 (the gateway's half) is the end of the ceilings: the erasure of a tenant removes the ceilings of its
// organization that name it and nothing else, and governance_purge removes the grants, ceilings and settings of
// deleted organizations only, by the worker in platform scope.
func TestGovernanceEndOfLife(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.d
	d.SeedProvider(t, "t1547")
	model := d.SeedSelectedModel(t, "t1547", "m")
	d.GrantToOrganization(t, w.org, model)
	d.GrantToOrganization(t, w.other, model)
	d.SeedOrganizationCeiling(t, &w.org, "requests_per_day", 10)
	d.SeedOrganizationCeiling(t, &w.other, "requests_per_day", 10)
	d.SetOrganizationLimitTimeZone(t, w.org, "Europe/Rome")
	d.SetOrganizationLimitTimeZone(t, w.other, "Asia/Tokyo")
	d.SeedOrganizationLimit(t, w.org, nil, "requests_per_day", 10)
	d.SeedOrganizationLimit(t, w.org, &w.a, "tokens_per_day", 10)
	d.SeedOrganizationLimit(t, w.org, &w.b, "tokens_per_day", 10)
	d.SeedOrganizationLimit(t, w.other, &w.c, "tokens_per_day", 10)

	t.Run("a tenant's erasure removes the ceilings that name it", func(t *testing.T) {
		// The gateway alone: the test is of its own migrations.
		erase := llmgateway.New(llmgateway.Options{}).Lifecycle().Erase
		if erase == nil {
			t.Fatal("the gateway has no eraser for the ceilings of an organization")
		}
		err := w.inTenant(w.worker, w.a, func(c context.Context, tx store.Tx) error {
			left, err := erase(c, tx, 100)
			if left != 0 {
				t.Errorf("%d rows left", left)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_limit_rule WHERE tenant_id = $1::uuid`, w.a.String()); n != 0 {
			t.Errorf("%d ceilings on the erased tenant remain", n)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_limit_rule`); n != 3 {
			t.Errorf("%d ceilings remain, want the default, the sibling's and the other organization's", n)
		}
	})
	t.Run("the purge removes the rows of deleted organizations and only theirs", func(t *testing.T) {
		purge := func(db *store.DB) (int64, error) {
			var n int64
			err := w.inPlatform(db, func(c context.Context, tx store.Tx) error {
				return tx.QueryRow(c, `SELECT pandokos.governance_purge()`).Scan(&n)
			})
			return n, err
		}
		if n, err := purge(w.worker); err != nil || n != 0 {
			t.Fatalf("the purge with no deleted organization: %d %v, want 0", n, err)
		}
		d.SuperExecReplica(t, "delete the other organization", `UPDATE pandokos.organization SET state = 'deleted' WHERE id = $1::uuid`, w.other.String())
		n, err := purge(w.worker)
		if err != nil || n != 4 {
			t.Fatalf("the purge: %d %v, want 4 (grant, ceiling, rule, setting)", n, err)
		}
		for _, tbl := range []string{"model_organization_grant", "platform_organization_limit", "organization_limit_rule", "organization_limit_setting"} {
			if got := d.Count(t, `SELECT count(*)::int FROM pandokos.`+tbl+` WHERE organization_id = $1::uuid`, w.other.String()); got != 0 {
				t.Errorf("%d rows of %s of the deleted organization remain", got, tbl)
			}
			if got := d.Count(t, `SELECT count(*)::int FROM pandokos.`+tbl+` WHERE organization_id = $1::uuid`, w.org.String()); got == 0 {
				t.Errorf("the purge removed the rows of %s of a live organization", tbl)
			}
		}
		if n, err := purge(w.worker); err != nil || n != 0 {
			t.Errorf("a second purge: %d %v, want 0", n, err)
		}
		_, err = purge(w.admin)
		wantState(t, "the admin role", err, "42501", "")
		err = w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
			var n int64
			return tx.QueryRow(c, `SELECT pandokos.governance_purge()`).Scan(&n)
		})
		wantState(t, "an organization session", err, "42501", "")
	})
}
