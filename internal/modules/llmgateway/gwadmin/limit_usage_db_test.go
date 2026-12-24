package gwadmin_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestLedgerOnAdminPool is T-1226: limit usage and the capability check answer with the admin role's grants
// alone. The worker role's access to the ledger is taken away in this database, as it is for a process that has
// no worker pool (sprint 8.2, section 5.1).
func TestLedgerOnAdminPool(t *testing.T) {
	t.Parallel()
	w := newPW(t)
	d := w.api.DB
	d.SeedModel(t, "openai", "ap-m1")
	sa := w.saA.ID
	key := decodeInto[adminapi.VirtualKeyCreated](t, w.do(t, w.ka, "POST", "/v1/tenants/"+w.a.ID+"/virtual-keys", map[string]any{"service_account_id": sa}), 201).Key.ID
	// The usage counted is the one of the current day (UTC): the rows and both readings must be of one day.
	for time.Now().UTC().Add(-3*time.Second).Day() != time.Now().UTC().Add(20*time.Second).Day() {
		time.Sleep(100 * time.Millisecond)
	}
	now := time.Now().UTC()
	d.SeedUsage(t, w.idA,
		dbtest.UsageRow{StartedAt: now.Add(-2 * time.Second), PrincipalID: sa, KeyID: key, Provider: "openai", Model: "ap-m1", InputTokens: 10, OutputTokens: 5},
		dbtest.UsageRow{StartedAt: now.Add(-1 * time.Second), PrincipalID: sa, KeyID: key, Provider: "openai", Model: "ap-m1", InputTokens: 20, OutputTokens: 5},
	)
	base := "/v1/tenants/" + w.a.ID + "/limits"
	rule := decodeInto[adminapi.LimitRule](t, w.do(t, w.ka, "POST", base, map[string]any{"metric": "requests_per_day", "limit": 1000, "enforce": true}), 201)
	before := decodeInto[adminapi.LimitUsage](t, w.do(t, w.ka, "GET", base+"/"+rule.ID+"/usage", nil), 200)

	if _, err := d.Super(t).Exec(context.Background(), `REVOKE ALL ON ALL TABLES IN SCHEMA pandokos FROM pandokos_worker`); err != nil {
		t.Fatal(err)
	}

	after := decodeInto[adminapi.LimitUsage](t, w.do(t, w.ka, "GET", base+"/"+rule.ID+"/usage", nil), 200)
	if after.Used != before.Used || after.Used < 2 {
		t.Errorf("limit usage with the worker role's grants removed: %+v, before %+v", after, before)
	}
	if r := w.do(t, w.ka, "GET", "/v1/tenants/"+w.a.ID+"/capability?provider=openai&model=ap-m1", nil); r.Status != 200 {
		t.Errorf("the capability check with the worker role's grants removed: %d %s", r.Status, r.Body)
	}
}
