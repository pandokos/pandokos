package migrations_test

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
)

// T-1537 is the grants in cascade: organization_grant_set (held, not held, a tenant of another organization, twice),
// platform_grant_revoke (the cascade, NULL when the organization held nothing) and organization_tenant_grants (the
// organization's own tenants only).
func TestOrganizationGrants(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.d
	d.SeedProvider(t, "t1537")
	held := d.SeedSelectedModel(t, "t1537", "held")
	notHeld := d.SeedSelectedModel(t, "t1537", "not-held")
	d.GrantToOrganization(t, w.org, held)
	d.GrantToOrganization(t, w.other, held)

	set := func(org interface{ String() string }, model, tn string, granted bool) (bool, error) {
		var changed bool
		var err error
		switch org.String() {
		case w.org.String():
			err = w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
				return tx.QueryRow(c, `SELECT pandokos.organization_grant_set($1::uuid, $2::uuid, $3)`, model, tn, granted).Scan(&changed)
			})
		default:
			err = w.inOrg(w.other, func(c context.Context, tx store.Tx) error {
				return tx.QueryRow(c, `SELECT pandokos.organization_grant_set($1::uuid, $2::uuid, $3)`, model, tn, granted).Scan(&changed)
			})
		}
		return changed, err
	}

	t.Run("a model the organization holds is given to its tenant, once", func(t *testing.T) {
		if ch, err := set(w.org, held, w.a.String(), true); err != nil || !ch {
			t.Errorf("first grant: %v %v, want a change", ch, err)
		}
		if ch, err := set(w.org, held, w.a.String(), true); err != nil || ch {
			t.Errorf("second grant: %v %v, want no change", ch, err)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.model_tenant_grant WHERE model_id = $1::uuid AND tenant_id = $2::uuid`, held, w.a.String()); n != 1 {
			t.Errorf("%d rows of model_tenant_grant, want 1", n)
		}
	})
	t.Run("a model the organization does not hold is refused", func(t *testing.T) {
		_, err := set(w.org, notHeld, w.a.String(), true)
		wantState(t, "grant of a model not held", err, "P0002", "model_organization_grant_missing")
	})
	t.Run("a tenant of another organization is one that does not exist", func(t *testing.T) {
		_, err := set(w.org, held, w.c.String(), true)
		wantState(t, "grant to a foreign tenant", err, "P0002", "organization_tenant_unknown")
		_, err = set(w.org, held, w.c.String(), false)
		wantState(t, "revoke from a foreign tenant", err, "P0002", "organization_tenant_unknown")
	})
	t.Run("the grants of the organization's tenants are listed, and only them", func(t *testing.T) {
		if _, err := set(w.org, held, w.b.String(), true); err != nil {
			t.Fatal(err)
		}
		if _, err := set(w.other, held, w.c.String(), true); err != nil {
			t.Fatal(err)
		}
		var got []string
		err := w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
			rows, err := tx.Query(c, `SELECT model_id::text || ':' || tenant_id::text FROM pandokos.organization_tenant_grants()`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var s string
				if err := rows.Scan(&s); err != nil {
					return err
				}
				got = append(got, s)
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{held + ":" + w.a.String(): true, held + ":" + w.b.String(): true}
		if len(got) != 2 || !want[got[0]] || !want[got[1]] {
			t.Errorf("organization_tenant_grants: %v, want %v", got, want)
		}
		err = w.inPlatform(w.admin, func(c context.Context, tx store.Tx) error {
			var n int
			return tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.organization_tenant_grants()`).Scan(&n)
		})
		wantState(t, "organization_tenant_grants in platform scope", err, "42501", "")
	})
	t.Run("a tenant's grant is taken back", func(t *testing.T) {
		if ch, err := set(w.org, held, w.b.String(), false); err != nil || !ch {
			t.Errorf("revoke: %v %v, want a change", ch, err)
		}
		if ch, err := set(w.org, held, w.b.String(), false); err != nil || ch {
			t.Errorf("second revoke: %v %v, want no change", ch, err)
		}
	})
	t.Run("the platform takes the model back from the organization and from its tenants", func(t *testing.T) {
		if _, err := set(w.org, held, w.b.String(), true); err != nil {
			t.Fatal(err)
		}
		var n *int
		err := w.inPlatform(w.admin, func(c context.Context, tx store.Tx) error {
			return tx.QueryRow(c, `SELECT pandokos.platform_grant_revoke($1::uuid, $2::uuid)`, held, w.org.String()).Scan(&n)
		})
		if err != nil || n == nil || *n != 2 {
			t.Fatalf("platform_grant_revoke: %v %v, want 2 grants of tenants removed", n, err)
		}
		if got := d.Count(t, `SELECT count(*)::int FROM pandokos.model_organization_grant WHERE organization_id = $1::uuid`, w.org.String()); got != 0 {
			t.Errorf("the organization still holds the model")
		}
		if got := d.Count(t, `SELECT count(*)::int FROM pandokos.model_tenant_grant WHERE tenant_id IN ($1::uuid, $2::uuid)`, w.a.String(), w.b.String()); got != 0 {
			t.Errorf("%d grants of tenants remain", got)
		}
		if got := d.Count(t, `SELECT count(*)::int FROM pandokos.model_tenant_grant WHERE tenant_id = $1::uuid`, w.c.String()); got != 1 {
			t.Errorf("the revoke touched the other organization: %d grants of its tenant, want 1", got)
		}
		err = w.inPlatform(w.admin, func(c context.Context, tx store.Tx) error {
			return tx.QueryRow(c, `SELECT pandokos.platform_grant_revoke($1::uuid, $2::uuid)`, held, w.org.String()).Scan(&n)
		})
		if err != nil || n != nil {
			t.Errorf("a second revoke: %v %v, want NULL", n, err)
		}
		_, err = set(w.org, held, w.a.String(), true)
		wantState(t, "grant after the platform took the model back", err, "P0002", "model_organization_grant_missing")
	})
	t.Run("the functions need their scope and their role", func(t *testing.T) {
		err := w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
			var n *int
			return tx.QueryRow(c, `SELECT pandokos.platform_grant_revoke($1::uuid, $2::uuid)`, held, w.org.String()).Scan(&n)
		})
		wantState(t, "platform_grant_revoke in an organization session", err, "42501", "")
		err = w.inPlatform(w.admin, func(c context.Context, tx store.Tx) error {
			var b bool
			return tx.QueryRow(c, `SELECT pandokos.organization_grant_set($1::uuid, $2::uuid, true)`, held, w.a.String()).Scan(&b)
		})
		wantState(t, "organization_grant_set in platform scope", err, "42501", "")
		err = w.inTenant(w.gateway, w.a, func(c context.Context, tx store.Tx) error {
			var b bool
			return tx.QueryRow(c, `SELECT pandokos.organization_grant_set($1::uuid, $2::uuid, true)`, held, w.a.String()).Scan(&b)
		})
		wantState(t, "organization_grant_set for the gateway role", err, "42501", "")
	})
}
