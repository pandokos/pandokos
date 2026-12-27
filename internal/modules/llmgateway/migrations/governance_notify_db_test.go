package migrations_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// T-1555 is the notifications: each insert, update and delete of the three tables of the ceilings is announced on the channel
// that the gateways' caches listen to, so that a change reaches them before the cache's TTL ends. It names the tenants
// that it is about: one, those of the organization, or nobody for what holds for the whole installation.
func TestCeilingChangesAreNotified(t *testing.T) {
	w := newWorld(t)
	d := w.d
	listener := d.Connect(t, "owner")
	if _, err := listener.Exec(gctx(t), `LISTEN pandokos_cache`); err != nil {
		t.Fatal(err)
	}
	super := d.Super(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := super.Exec(gctx(t), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	of := func(tenants ...tenant.ID) (payloads []string) {
		for _, id := range tenants {
			payloads = append(payloads, "limits:"+id.String())
		}
		slices.Sort(payloads)
		return payloads
	}
	heard := func() (payloads []string) {
		t.Helper()
		exec(`SELECT pg_notify('pandokos_cache', 'probe:end')`)
		for {
			n, err := listener.WaitForNotification(gctx(t))
			if err != nil {
				t.Fatal(err)
			}
			if n.Payload == "probe:end" {
				slices.Sort(payloads)
				return payloads
			}
			payloads = append(payloads, n.Payload)
		}
	}
	notified := func(what string, want []string, change func()) {
		t.Helper()
		heard()
		change()
		if got := heard(); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	all, everybody := of(w.a, w.b), []string{"limits"}

	var ceiling string
	notified("a ceiling of the platform on the organization, inserted", all, func() {
		ceiling = d.SeedOrganizationCeiling(t, &w.org, "requests_per_day", 100)
	})
	notified("a ceiling of the platform, updated", all, func() {
		exec(`UPDATE pandokos.platform_organization_limit SET limit_value = 200 WHERE id = $1::uuid`, ceiling)
	})
	notified("a ceiling of the platform, deleted", all, func() {
		exec(`DELETE FROM pandokos.platform_organization_limit WHERE id = $1::uuid`, ceiling)
	})
	notified("a ceiling of the platform on every organization, inserted", everybody, func() {
		ceiling = d.SeedOrganizationCeiling(t, nil, "requests_per_day", 100)
	})
	notified("a ceiling of the platform on every organization, deleted", everybody, func() {
		exec(`DELETE FROM pandokos.platform_organization_limit WHERE id = $1::uuid`, ceiling)
	})

	notified("a time zone, set", all, func() { d.SetOrganizationLimitTimeZone(t, w.org, "Europe/Rome") })
	notified("a time zone, changed", all, func() {
		exec(`UPDATE pandokos.organization_limit_setting SET time_zone = 'Asia/Tokyo' WHERE organization_id = $1::uuid`, w.org.String())
	})
	notified("a time zone, removed", all, func() {
		exec(`DELETE FROM pandokos.organization_limit_setting WHERE organization_id = $1::uuid`, w.org.String())
	})

	var rule string
	notified("a rule of the organization on a tenant, inserted", of(w.a), func() {
		rule = d.SeedOrganizationLimit(t, w.org, &w.a, "requests_per_day", 50)
	})
	notified("a rule of the organization, updated", of(w.a), func() {
		exec(`UPDATE pandokos.organization_limit_rule SET limit_value = 60 WHERE id = $1::uuid`, rule)
	})
	notified("a rule of the organization, deleted", of(w.a), func() {
		exec(`DELETE FROM pandokos.organization_limit_rule WHERE id = $1::uuid`, rule)
	})
	notified("a rule of the organization on all its tenants, inserted", all, func() {
		rule = d.SeedOrganizationLimit(t, w.org, nil, "requests_per_day", 50)
	})
	notified("a rule of the organization on all its tenants, deleted", all, func() {
		exec(`DELETE FROM pandokos.organization_limit_rule WHERE id = $1::uuid`, rule)
	})
	notified("a rule of a tenant, inserted", of(w.c), func() {
		exec(`INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, metric, limit_value) VALUES ($1::uuid, 'tenant', 'requests_per_day', 5)`, w.c.String())
	})

	// The role that changes a ceiling, in the session it does it in.
	admin := d.Connect(t, "admin")
	notified("a ceiling by the administration of the organization", all, func() {
		tx, err := admin.Begin(gctx(t))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(gctx(t)) }()
		for _, q := range []string{`SELECT set_config('app.scope', 'organization', true), set_config('app.organization_id', $1, true)`,
			`INSERT INTO pandokos.organization_limit_rule (organization_id, metric, limit_value) VALUES ($1::uuid, 'requests_per_month', 9)`} {
			if _, err := tx.Exec(gctx(t), q, w.org.String()); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(gctx(t)); err != nil {
			t.Fatal(err)
		}
	})
}
