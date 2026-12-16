package migrations_test

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// T-1534 is what a tenant session reads of the ceilings: the platform's defaults and the ceilings of its own
// organization, the organization's defaults and the rows that name the tenant; nothing of a sibling, of another
// organization, and nothing without a session.
func TestTenantSessionReadsItsCeilings(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.d
	a, b, c := w.a, w.b, w.c
	d.SeedOrganizationCeiling(t, nil, "requests_per_day", 1000)                         // the platform's default
	ownCeiling := d.SeedOrganizationCeiling(t, &w.org, "tokens_per_day", 2000)          // on org
	otherCeiling := d.SeedOrganizationCeiling(t, &w.other, "tokens_per_day", 3000)      // on other
	orgDefault := d.SeedOrganizationLimit(t, w.org, nil, "requests_per_minute", 10)     // org's default
	onA := d.SeedOrganizationLimit(t, w.org, &a, "requests_per_minute", 20)             // on a
	onB := d.SeedOrganizationLimit(t, w.org, &b, "requests_per_minute", 30)             // on the sibling
	otherDefault := d.SeedOrganizationLimit(t, w.other, nil, "requests_per_minute", 40) // other org's default
	onC := d.SeedOrganizationLimit(t, w.other, &c, "requests_per_minute", 50)
	d.SetOrganizationLimitTimeZone(t, w.org, "Europe/Rome")
	d.SetOrganizationLimitTimeZone(t, w.other, "Asia/Tokyo")

	ids := func(tx store.Tx, sql string) map[string]bool {
		t.Helper()
		rows, err := tx.Query(gctx(t), sql)
		if err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
		defer rows.Close()
		out := map[string]bool{}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out[s] = true
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	same := func(what string, got map[string]bool, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: %v, want %v", what, got, want)
			return
		}
		for _, id := range want {
			if !got[id] {
				t.Errorf("%s: %v, want %v", what, got, want)
			}
		}
	}
	defaultCeiling := ""
	d.SuperQueryRow(t, `SELECT id::text FROM pandokos.platform_organization_limit WHERE organization_id IS NULL`, &defaultCeiling)

	for _, role := range []struct {
		name string
		db   *store.DB
	}{{"gateway", w.gateway}, {"admin", w.admin}, {"worker", w.worker}} {
		t.Run("tenant a as "+role.name, func(t *testing.T) {
			err := role.db.WithTenant(gctx(t), a, func(_ context.Context, tx store.Tx) error {
				same("ceilings of the platform", ids(tx, `SELECT id::text FROM pandokos.platform_organization_limit`), defaultCeiling, ownCeiling)
				same("ceilings of the organization", ids(tx, `SELECT id::text FROM pandokos.organization_limit_rule`), orgDefault, onA)
				same("time zone", ids(tx, `SELECT time_zone FROM pandokos.organization_limit_setting`), "Europe/Rome")
				if n := count(t, tx, `SELECT count(*)::int FROM pandokos.governance_state WHERE id = 1`); n != 1 {
					t.Errorf("governance_state is not readable: %d rows", n)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("tenant c reads its own organization", func(t *testing.T) {
		err := w.gateway.WithTenant(gctx(t), c, func(_ context.Context, tx store.Tx) error {
			same("ceilings of the platform", ids(tx, `SELECT id::text FROM pandokos.platform_organization_limit`), defaultCeiling, otherCeiling)
			same("ceilings of the organization", ids(tx, `SELECT id::text FROM pandokos.organization_limit_rule`), otherDefault, onC)
			same("time zone", ids(tx, `SELECT time_zone FROM pandokos.organization_limit_setting`), "Asia/Tokyo")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		_ = onB
	})
	t.Run("without a session nothing is read", func(t *testing.T) {
		for _, tbl := range []string{"platform_organization_limit", "organization_limit_rule", "organization_limit_setting"} {
			for _, db := range []*store.DB{w.gateway, w.worker} {
				err := db.Unscoped(gctx(t), func(_ context.Context, tx store.Tx) error {
					if n := count(t, tx, `SELECT count(*)::int FROM pandokos.`+tbl); n != 0 {
						t.Errorf("%s: %d rows without a session on the %s pool", tbl, n, db.Role())
					}
					return nil
				})
				if err != nil {
					t.Fatalf("%s: %v", tbl, err)
				}
			}
		}
	})
	t.Run("a tenant session never reads the grant of its organization", func(t *testing.T) {
		d.GrantToOrganization(t, w.org, d.SeedSelectedModel(t, "openai", "t1534-model"))
		for _, db := range []*store.DB{w.gateway, w.worker, w.admin} {
			err := db.WithTenant(gctx(t), a, func(c context.Context, tx store.Tx) error {
				var n int
				return tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.model_organization_grant`).Scan(&n)
			})
			if db.Role() == store.RoleAdmin {
				if err != nil {
					t.Errorf("admin: %v", err)
				}
				continue
			}
			wantState(t, string(db.Role())+" reads the grants of organizations", err, "42501", "")
		}
	})
}

// T-1535 is organization_limit_rule: a tenant of another organization is refused, the tenant of a rule never changes,
// an organization has at most 200 rules, and organization B neither reads nor changes the rows of organization A.
func TestOrganizationLimitRule(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.d
	insert := func(tx store.Tx, org, tn any, metric string, value int64, currency string) error {
		_, err := tx.Exec(gctx(t), `INSERT INTO pandokos.organization_limit_rule (organization_id, tenant_id, metric, limit_value, currency)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, org, tn, metric, value, currency)
		return err
	}
	rule := d.SeedOrganizationLimit(t, w.org, &w.a, "requests_per_day", 100)

	t.Run("a tenant of another organization is refused", func(t *testing.T) {
		err := w.inOrg(w.org, func(_ context.Context, tx store.Tx) error {
			return insert(tx, w.org.String(), w.c.String(), "requests_per_day", 5, "")
		})
		wantState(t, "foreign tenant", err, "23503", "organization_limit_rule_tenant_owned")
		err = w.inOrg(w.org, func(_ context.Context, tx store.Tx) error {
			return insert(tx, w.org.String(), tenant.ID{}.String(), "requests_per_day", 5, "")
		})
		wantState(t, "a tenant that does not exist", err, "23503", "organization_limit_rule_tenant_owned")
	})
	t.Run("a closed tenant of another organization answers as an unknown one", func(t *testing.T) {
		d.WithSuper(t, func(c context.Context, conn *dbtest.SuperConn) {
			if _, err := conn.Exec(c, `INSERT INTO pandokos.tenant_closed (tenant_id) VALUES ($1::uuid)`, w.c.String()); err != nil {
				t.Fatal(err)
			}
		})
		var closed bool
		err := w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
			return tx.QueryRow(c, `SELECT pandokos.tenant_is_closed($1::uuid)`, w.c.String()).Scan(&closed)
		})
		if err != nil || closed {
			t.Errorf("tenant_is_closed of a foreign closed tenant: %v %v, want false", closed, err)
		}
		err = w.inOrg(w.org, func(_ context.Context, tx store.Tx) error {
			return insert(tx, w.org.String(), w.c.String(), "requests_per_month", 5, "")
		})
		wantState(t, "a closed foreign tenant", err, "23503", "organization_limit_rule_tenant_owned")
	})
	t.Run("the rows of another organization cannot be written", func(t *testing.T) {
		err := w.inOrg(w.org, func(_ context.Context, tx store.Tx) error {
			return insert(tx, w.other.String(), nil, "requests_per_day", 5, "")
		})
		wantState(t, "a row of another organization", err, "42501", "")
	})
	t.Run("the tenant of a rule is immutable", func(t *testing.T) {
		d.WithSuper(t, func(c context.Context, conn *dbtest.SuperConn) {
			_, err := conn.Exec(c, `UPDATE pandokos.organization_limit_rule SET tenant_id = $2::uuid WHERE id = $1::uuid`, rule, w.b.String())
			wantState(t, "changing the tenant", err, "23514", "")
		})
		err := w.inOrg(w.org, func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, `UPDATE pandokos.organization_limit_rule SET tenant_id = $2::uuid WHERE id = $1::uuid`, rule, w.b.String())
			return err
		})
		if err == nil {
			t.Error("the admin role changed the tenant of a ceiling")
		}
	})
	t.Run("organization B neither reads nor changes the rows of A", func(t *testing.T) {
		err := w.inOrg(w.other, func(c context.Context, tx store.Tx) error {
			if n := count(t, tx, `SELECT count(*)::int FROM pandokos.organization_limit_rule`); n != 0 {
				t.Errorf("B reads %d rows of A", n)
			}
			for _, sql := range []string{
				`UPDATE pandokos.organization_limit_rule SET limit_value = 1 WHERE id = $1::uuid`,
				`DELETE FROM pandokos.organization_limit_rule WHERE id = $1::uuid`,
			} {
				tag, err := tx.Exec(c, sql, rule)
				if err != nil || tag.RowsAffected() != 0 {
					t.Errorf("%s: %d rows, %v, want none", sql, tag.RowsAffected(), err)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_limit_rule WHERE id = $1::uuid AND limit_value = 100`, rule); n != 1 {
			t.Error("the row of A changed")
		}
	})
	t.Run("at most 200 rules", func(t *testing.T) {
		d.WithSuper(t, func(c context.Context, conn *dbtest.SuperConn) {
			if _, err := conn.Exec(c, `INSERT INTO pandokos.organization_limit_rule (organization_id, metric, limit_value, currency)
				SELECT $1::uuid, 'cost_per_day', 1, chr(65 + g / 26) || chr(65 + g % 26) || 'X' FROM generate_series(0, 198) g`, w.org.String()); err != nil {
				t.Fatalf("filling up to 200: %v", err)
			}
		})
		err := w.inOrg(w.org, func(_ context.Context, tx store.Tx) error {
			return insert(tx, w.org.String(), nil, "cost_per_month", 1, "EUR")
		})
		wantState(t, "the 201st rule", err, "23514", "organization_limit_rule_limit")
		if err := w.inOrg(w.other, func(_ context.Context, tx store.Tx) error {
			return insert(tx, w.other.String(), nil, "requests_per_day", 1, "")
		}); err != nil {
			t.Errorf("the cap of one organization counts the rows of another: %v", err)
		}
	})
}

// T-1536 is the platform scope: it reads no ceiling an organization sets, no event of an organization and no webhook.
func TestPlatformScopeReadsNothingOfOrganizations(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.d
	d.SeedOrganizationLimit(t, w.org, &w.a, "requests_per_day", 100)
	d.SeedOrganizationLimit(t, w.org, nil, "requests_per_day", 100)
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_outbox_event`); n == 0 {
		t.Fatal("the seeds wrote no event of an organization: the test would prove nothing")
	}
	d.WithSuper(t, func(c context.Context, conn *dbtest.SuperConn) {
		if _, err := conn.Exec(c, `INSERT INTO pandokos.organization_event_webhook (organization_id, url, secret, secret_key_version)
			VALUES ($1::uuid, 'https://hooks.example.test/x', decode(repeat('ab', 40), 'hex'), 1)`, w.org.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(c, `INSERT INTO pandokos.organization_outbox_stream (organization_id, last_seq) VALUES ($1::uuid, 3)`, w.org.String()); err != nil {
			t.Fatal(err)
		}
	})
	for _, db := range []*store.DB{w.admin, w.worker} {
		err := db.Platform(gctx(t), func(_ context.Context, tx store.Tx) error {
			for _, tbl := range []string{"organization_limit_rule", "organization_outbox_event", "organization_outbox_stream", "organization_event_webhook"} {
				if n := count(t, tx, `SELECT count(*)::int FROM pandokos.`+tbl); n != 0 {
					t.Errorf("the platform scope on the %s pool reads %d rows of %s", db.Role(), n, tbl)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	err := w.admin.Platform(gctx(t), func(c context.Context, tx store.Tx) error {
		_, err := tx.Exec(c, `INSERT INTO pandokos.organization_limit_rule (organization_id, metric, limit_value) VALUES ($1::uuid, 'requests_per_day', 5)`, w.org.String())
		return err
	})
	wantState(t, "the platform writes an organization's ceiling", err, "42501", "")
}
