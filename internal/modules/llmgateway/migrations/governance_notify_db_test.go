package migrations_test

import (
	"context"
	"testing"
	"time"
)

// T-1555 is the notifications: each insert, update and delete of the three tables of the ceilings is announced on the channel
// that the gateways' caches listen to, so that a change reaches them before the cache's TTL ends.
func TestCeilingChangesAreNotified(t *testing.T) {
	w := newWorld(t)
	d := w.d
	listener := d.Connect(t, "owner")
	if _, err := listener.Exec(gctx(t), `LISTEN pandokos_cache`); err != nil {
		t.Fatal(err)
	}
	drain := func() {
		for {
			ctx, cancel := context.WithTimeout(gctx(t), 200*time.Millisecond)
			_, err := listener.WaitForNotification(ctx)
			cancel()
			if err != nil {
				return
			}
		}
	}
	notified := func(what string, change func()) {
		t.Helper()
		drain()
		change()
		ctx, cancel := context.WithTimeout(gctx(t), 5*time.Second)
		defer cancel()
		if _, err := listener.WaitForNotification(ctx); err != nil {
			t.Errorf("%s: no notification: %v", what, err)
		}
	}
	super := d.Super(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := super.Exec(gctx(t), sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	var ceiling string
	notified("a ceiling of the platform on the organization, inserted", func() {
		ceiling = d.SeedOrganizationCeiling(t, &w.org, "requests_per_day", 100)
	})
	notified("a ceiling of the platform, updated", func() {
		exec(`UPDATE pandokos.platform_organization_limit SET limit_value = 200 WHERE id = $1::uuid`, ceiling)
	})
	notified("a ceiling of the platform, deleted", func() {
		exec(`DELETE FROM pandokos.platform_organization_limit WHERE id = $1::uuid`, ceiling)
	})

	notified("a time zone, set", func() { d.SetOrganizationLimitTimeZone(t, w.org, "Europe/Rome") })
	notified("a time zone, changed", func() {
		exec(`UPDATE pandokos.organization_limit_setting SET time_zone = 'Asia/Tokyo' WHERE organization_id = $1::uuid`, w.org.String())
	})
	notified("a time zone, removed", func() {
		exec(`DELETE FROM pandokos.organization_limit_setting WHERE organization_id = $1::uuid`, w.org.String())
	})

	var rule string
	notified("a rule of the organization on a tenant, inserted", func() {
		rule = d.SeedOrganizationLimit(t, w.org, &w.a, "requests_per_day", 50)
	})
	notified("a rule of the organization, updated", func() {
		exec(`UPDATE pandokos.organization_limit_rule SET limit_value = 60 WHERE id = $1::uuid`, rule)
	})
	notified("a rule of the organization, deleted", func() {
		exec(`DELETE FROM pandokos.organization_limit_rule WHERE id = $1::uuid`, rule)
	})
}
