package migrations_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
)

type conversion struct {
	Complete  bool `json:"complete"`
	Grants    int  `json:"grants"`
	Limits    int  `json:"limits"`
	TimeZones int  `json:"time_zones"`
}

func (w *world) convert(db *store.DB) conversion {
	w.t.Helper()
	var raw string
	err := w.inPlatform(db, func(c context.Context, tx store.Tx) error {
		return tx.QueryRow(c, `SELECT pandokos.governance_convert()::text`).Scan(&raw)
	})
	if err != nil {
		w.t.Fatalf("governance_convert: %v", err)
	}
	var r conversion
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		w.t.Fatal(err)
	}
	return r
}

// T-1538 is the conversion of v0.4: the mirror of a seeded v0.4 database; a second run that rewrites and notifies
// nothing; the inserts, updates and deletes of the old tables followed until completion (a revoke of a grant too); the lowest rule of several
// tenants; the final state after completion, when later changes are ignored; and the refusals of scope and role.
func TestGovernanceConvert(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.d
	d.SeedProvider(t, "t1538")
	m1 := d.SeedSelectedModel(t, "t1538", "m1")
	d.SetTenantZone(t, w.a, "Europe/Rome", "UTC", time.Now().Add(-time.Hour))
	d.SetTenantZone(t, w.b, "Asia/Tokyo", "UTC", time.Now().Add(-time.Hour))
	d.SetTenantZone(t, w.c, "America/Lima", "UTC", time.Now().Add(-time.Hour))
	// What a v0.4.1 binary wrote: a grant to a tenant, a rule on each tenant, a default, and the time zones of tenants.
	d.WithSuper(t, func(c context.Context, conn *dbtest.SuperConn) {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO pandokos.model_tenant_grant (model_id, tenant_id) VALUES ($1::uuid, $2::uuid)`, []any{m1, w.a.String()}},
		} {
			if _, err := conn.Exec(c, q.sql, q.args...); err != nil {
				t.Fatalf("%s: %v", q.sql, err)
			}
		}
	})
	rule := func(tn *string, metric string, value int64) string {
		t.Helper()
		var id string
		d.WithSuper(t, func(c context.Context, conn *dbtest.SuperConn) {
			if err := conn.QueryRow(c, `INSERT INTO pandokos.platform_limit_rule (tenant_id, metric, limit_value) VALUES ($1::uuid, $2, $3) RETURNING id::text`, tn, metric, value).Scan(&id); err != nil {
				t.Fatal(err)
			}
		})
		return id
	}
	a, b, c := w.a.String(), w.b.String(), w.c.String()
	ruleA, ruleB := rule(&a, "requests_per_day", 500), rule(&b, "requests_per_day", 300)
	ruleC := rule(&c, "tokens_per_day", 900)
	ruleDefault := rule(nil, "requests_per_minute", 60)

	ceilings := func() map[string]string { // id -> organization:metric:value
		t.Helper()
		out := map[string]string{}
		d.WithSuper(t, func(ctx context.Context, conn *dbtest.SuperConn) {
			rows, err := conn.Query(ctx, `SELECT id::text, COALESCE(organization_id::text, 'default') || ':' || metric || ':' || limit_value FROM pandokos.platform_organization_limit`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			for rows.Next() {
				var id, v string
				if err := rows.Scan(&id, &v); err != nil {
					t.Fatal(err)
				}
				out[id] = v
			}
		})
		return out
	}
	sameCeilings := func(what string, want map[string]string) {
		t.Helper()
		got := ceilings()
		if len(got) != len(want) {
			t.Errorf("%s: %v, want %v", what, got, want)
			return
		}
		for id, v := range want {
			if got[id] != v {
				t.Errorf("%s: %v, want %v", what, got, want)
				return
			}
		}
	}
	listener := d.Connect(t, "owner")
	if _, err := listener.Exec(gctx(t), `LISTEN pandokos_cache`); err != nil {
		t.Fatal(err)
	}
	notified := func() bool {
		ctx, cancel := context.WithTimeout(gctx(t), 300*time.Millisecond)
		defer cancel()
		_, err := listener.WaitForNotification(ctx)
		return err == nil
	}
	notified()

	t.Run("the mirror of what v0.4.1 wrote", func(t *testing.T) {
		r := w.convert(w.worker)
		if r.Complete || r.Grants != 1 || r.Limits != 3 || r.TimeZones != 1+1 {
			// 3 ceilings: the default, the organization's lowest rule, the other organization's rule; 2 time zones.
			t.Errorf("the first run: %+v", r)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.model_organization_grant WHERE model_id = $1::uuid AND organization_id = $2::uuid`, m1, w.org.String()); n != 1 {
			t.Errorf("the organization does not hold the model its tenant held")
		}
		sameCeilings("ceilings", map[string]string{
			ruleB:       w.org.String() + ":requests_per_day:300",
			ruleC:       w.other.String() + ":tokens_per_day:900",
			ruleDefault: "default:requests_per_minute:60",
		})
		_ = ruleA
		wantZone := "Europe/Rome"
		if w.b.String() < w.a.String() {
			wantZone = "Asia/Tokyo"
		}
		var zone string
		d.SuperQueryRow(t, `SELECT time_zone FROM pandokos.organization_limit_setting WHERE organization_id = $1::uuid`, &zone, w.org.String())
		if zone != wantZone {
			t.Errorf("the time zone of the organization is %q, the zone of its first tenant is %q", zone, wantZone)
		}
		if !notified() {
			t.Error("the conversion changed the ceilings and notified nobody")
		}
	})

	t.Run("a second run rewrites nothing and notifies nobody", func(t *testing.T) {
		before := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_organization_limit`)
		var xmin1, xmin2 string
		d.SuperQueryRow(t, `SELECT string_agg(xmin::text, ',' ORDER BY id) FROM pandokos.platform_organization_limit`, &xmin1)
		notified()
		if r := w.convert(w.worker); r.Complete || r.Grants != 0 || r.Limits != 0 || r.TimeZones != 0 {
			t.Errorf("the second run: %+v, want nothing", r)
		}
		d.SuperQueryRow(t, `SELECT string_agg(xmin::text, ',' ORDER BY id) FROM pandokos.platform_organization_limit`, &xmin2)
		if xmin1 != xmin2 || before != d.Count(t, `SELECT count(*)::int FROM pandokos.platform_organization_limit`) {
			t.Errorf("the rows were rewritten: %s then %s", xmin1, xmin2)
		}
		if notified() {
			t.Error("a run that changed nothing notified the gateways")
		}
	})

	t.Run("inserts, updates and deletes of the old tables are followed", func(t *testing.T) {
		d.WithSuper(t, func(ctx context.Context, conn *dbtest.SuperConn) {
			for _, q := range []string{
				`UPDATE pandokos.platform_limit_rule SET limit_value = 700 WHERE id = '` + ruleB + `'`, // the lowest is now a's
				`DELETE FROM pandokos.platform_limit_rule WHERE id = '` + ruleC + `'`,
				`UPDATE pandokos.platform_limit_rule SET limit_value = 90 WHERE id = '` + ruleDefault + `'`,
			} {
				if _, err := conn.Exec(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
		})
		var added string
		d.WithSuper(t, func(ctx context.Context, conn *dbtest.SuperConn) {
			if err := conn.QueryRow(ctx, `INSERT INTO pandokos.platform_limit_rule (tenant_id, metric, limit_value) VALUES ($1::uuid, 'tokens_per_month', 77) RETURNING id::text`, w.c.String()).Scan(&added); err != nil {
				t.Fatal(err)
			}
		})
		if r := w.convert(w.worker); r.Complete || r.Limits == 0 {
			t.Errorf("a pass after the changes: %+v", r)
		}
		sameCeilings("ceilings", map[string]string{
			ruleA:       w.org.String() + ":requests_per_day:500",
			added:       w.other.String() + ":tokens_per_month:77",
			ruleDefault: "default:requests_per_minute:90",
		})
		d.WithSuper(t, func(ctx context.Context, conn *dbtest.SuperConn) {
			if _, err := conn.Exec(ctx, `INSERT INTO pandokos.model_tenant_grant (model_id, tenant_id) VALUES ($1::uuid, $2::uuid)`, m1, w.c.String()); err != nil {
				t.Fatal(err)
			}
		})
		if r := w.convert(w.worker); r.Grants != 1 {
			t.Errorf("the grant of a tenant of the other organization: %+v, want 1 grant", r)
		}
		// A revoke of v0.4.1: the organization no tenant of which holds the model any more loses its grant; the other
		// organization, whose tenant still holds it, keeps its own.
		d.WithSuper(t, func(ctx context.Context, conn *dbtest.SuperConn) {
			if _, err := conn.Exec(ctx, `DELETE FROM pandokos.model_tenant_grant WHERE model_id = $1::uuid AND tenant_id = $2::uuid`, m1, w.a.String()); err != nil {
				t.Fatal(err)
			}
		})
		if r := w.convert(w.worker); r.Grants != 1 {
			t.Errorf("the revoke of the grant of the organization's only holder: %+v, want 1 grant", r)
		}
		held := func(org string) int {
			return d.Count(t, `SELECT count(*)::int FROM pandokos.model_organization_grant WHERE model_id = $1::uuid AND organization_id = $2::uuid`, m1, org)
		}
		if held(w.org.String()) != 0 {
			t.Error("the organization still holds a model none of its tenants holds after a revoke of v0.4.1")
		}
		if held(w.other.String()) != 1 {
			t.Error("the organization whose tenant holds the model lost its grant")
		}
		if r := w.convert(w.worker); r.Grants != 0 {
			t.Errorf("a pass after the revoke: %+v, want nothing", r)
		}
	})

	t.Run("after completion the conversion is final", func(t *testing.T) {
		d.CompleteUpgrade(t)
		r := w.convert(w.worker)
		if !r.Complete {
			t.Fatalf("the pass after completion: %+v, want complete", r)
		}
		var set bool
		d.SuperQueryRow(t, `SELECT converted_at IS NOT NULL FROM pandokos.governance_state`, &set)
		if !set {
			t.Error("converted_at is not set")
		}
		before := ceilings()
		d.WithSuper(t, func(ctx context.Context, conn *dbtest.SuperConn) {
			if _, err := conn.Exec(ctx, `INSERT INTO pandokos.platform_limit_rule (tenant_id, metric, limit_value) VALUES ($1::uuid, 'requests_per_month', 1)`, w.a.String()); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Exec(ctx, `DELETE FROM pandokos.platform_limit_rule WHERE id = '`+ruleDefault+`'`); err != nil {
				t.Fatal(err)
			}
		})
		if r := w.convert(w.worker); !r.Complete || r.Grants != 0 || r.Limits != 0 || r.TimeZones != 0 {
			t.Errorf("a pass after the final one: %+v", r)
		}
		if got := ceilings(); len(got) != len(before) {
			t.Errorf("a change of the old table after completion reached the new one: %v, was %v", got, before)
		}
	})

	t.Run("scope and role", func(t *testing.T) {
		attempt := func(what string, run func(fn func(c context.Context, tx store.Tx) error) error, code string) {
			t.Helper()
			err := run(func(c context.Context, tx store.Tx) error {
				var s string
				return tx.QueryRow(c, `SELECT pandokos.governance_convert()::text`).Scan(&s)
			})
			wantState(t, what, err, code, "")
		}
		attempt("an organization session", func(fn func(c context.Context, tx store.Tx) error) error { return w.inOrg(w.org, fn) }, "42501")
		attempt("a tenant session of the admin role", func(fn func(c context.Context, tx store.Tx) error) error { return w.inTenant(w.admin, w.a, fn) }, "42501")
		attempt("the gateway role", func(fn func(c context.Context, tx store.Tx) error) error { return w.inTenant(w.gateway, w.a, fn) }, "42501")
		attempt("the gateway role without a scope", func(fn func(c context.Context, tx store.Tx) error) error { return w.inNoScope(w.gateway, fn) }, "42501")
	})
}

// T-1538b: the conversion is not final while a ceiling or a grant names a tenant that has no organization: the
// adoption of the tenant comes first, and then the ceiling and the grant convert.
func TestGovernanceConvertWaitsForAdoption(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.d
	d.SeedProvider(t, "t1538b")
	m1 := d.SeedSelectedModel(t, "t1538b", "m1")
	loose := d.SeedTenantBare(t, "gov-loose")
	d.WithSuper(t, func(c context.Context, conn *dbtest.SuperConn) {
		if _, err := conn.Exec(c, `INSERT INTO pandokos.model_tenant_grant (model_id, tenant_id) VALUES ($1::uuid, $2::uuid)`, m1, loose.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(c, `INSERT INTO pandokos.platform_limit_rule (tenant_id, metric, limit_value) VALUES ($1::uuid, 'requests_per_day', 42)`, loose.String()); err != nil {
			t.Fatal(err)
		}
	})
	d.CompleteUpgrade(t)
	converted := func() bool {
		var set bool
		d.SuperQueryRow(t, `SELECT converted_at IS NOT NULL FROM pandokos.governance_state`, &set)
		return set
	}
	if r := w.convert(w.worker); r.Complete || converted() {
		t.Fatalf("a tenant without an organization holds a ceiling: %+v, converted %v, want incomplete", r, converted())
	}
	if n := d.AdoptTenants(t); n < 1 {
		t.Fatalf("adopted %d organizations, want the loose tenant's", n)
	}
	r := w.convert(w.worker)
	if r.Grants != 1 || r.Limits == 0 {
		t.Errorf("the pass after the adoption: %+v, want the grant and the ceiling converted", r)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_organization_limit WHERE limit_value = 42 AND organization_id = pandokos.organization_of_tenant($1::uuid)`, loose.String()); n != 1 {
		t.Errorf("the ceiling of the adopted tenant is not on its organization")
	}
	if r := w.convert(w.worker); !r.Complete || !converted() {
		t.Errorf("the pass after the conversion: %+v, converted %v, want complete", r, converted())
	}
}
