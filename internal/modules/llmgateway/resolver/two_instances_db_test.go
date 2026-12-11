package resolver_test

import (
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestUnlimitedAuditorTwoInstances is T-1203: two recorders on one database, noting the same tenants and days
// at the same time, leave one row per tenant and day in the tenant's log and in the platform's.
func TestUnlimitedAuditorTwoInstances(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	clk := &stepClock{t: time.Now().UTC().Truncate(time.Second)}
	const tenants, days = 30, 3
	ids := d.SeedTenants(t, "aud2", tenants)
	first, second := startAuditor(t, d, clk), startAuditor(t, d, clk)
	var wg sync.WaitGroup
	for _, aud := range []*auditor{first, second} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for day := range days {
				date := clk.now().AddDate(0, 0, day).Format("2006-01-02")
				for i, id := range ids {
					aud.Note(id, date, "UTC", "openai", "gpt-4o", reqID(day*1000+i+1))
				}
			}
		}()
	}
	wg.Wait()
	testutil.Eventually(t, 30*time.Second, "a row per tenant and day", func() bool {
		return d.Count(t, `SELECT count(*) FROM pandokos.audit_event WHERE action = 'limit.unlimited_traffic'`) >= tenants*days
	})
	time.Sleep(time.Second)
	for _, id := range ids {
		if n, p := rowsOf(t, d, id); n != days || p != days {
			t.Errorf("tenant %s: %d rows in its log and %d in the platform's, want %d each (one per day)", id, n, p, days)
		}
	}
	if n := d.Count(t, `SELECT count(*) FROM (SELECT tenant_id, detail ->> 'day' FROM pandokos.audit_event WHERE action = 'limit.unlimited_traffic' GROUP BY 1, 2 HAVING count(*) > 1) x`); n != 0 {
		t.Errorf("%d tenant-days have more than one row", n)
	}
	if f := first.Stats().Failed + second.Stats().Failed; f != 0 {
		t.Errorf("%d writes failed: %s %s", f, first.logs.String(), second.logs.String())
	}
}
