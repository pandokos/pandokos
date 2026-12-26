//go:build failures

package failures

import (
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// TestNoWorkerWithOrganizationCeilings: with the worker stopped and the counters in the store, calls are served
// and both ceilings above a tenant hold: the one of the organization on the tenant, and the one of the platform
// on the organization, which counts the calls of all its tenants.
func TestNoWorkerWithOrganizationCeilings(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	sibling := w.tenants.AddIn(w.first, "a-sibling")
	w.cli(w.inst.PlatformKey, "platform-limit", "create", "--organization", w.first.Organization, "--metric", "requests_per_day", "--limit", "10")
	w.cli(w.first.OrgKey, "organization", "limits", "create", "--organization", w.first.Organization, "--tenant", sibling.ID,
		"--metric", "requests_per_day", "--limit", "3")
	w.admin.Stop(t)
	w.admin = nil
	store := valkeytest.New(t)
	env := store.Env(store.Addr())
	worker := w.startRole(t, "worker", env...)
	gateway := w.startRole(t, "gateway", env...)
	defer gateway.Stop(t)
	client := newClient()
	before := len(w.provider.Requests())
	var served []string
	one := func(key string) answer {
		a := call(client, gateway, "tenant", key)
		if a.status == http.StatusOK {
			served = append(served, a.requestID)
		}
		return a
	}
	// until makes calls of the key until one is refused, and returns how many were served.
	until := func(what, key, level string) (n int) {
		t.Helper()
		for range 20 {
			a := one(key)
			if a.status != http.StatusOK {
				expect(t, what, a, http.StatusTooManyRequests, "quota_exceeded", "", 3*time.Second)
				if got := a.header.Get("X-Pandokos-Limit-Level"); got != level {
					t.Errorf("%s: refused by the level %q, want %q", what, got, level)
				}
				return n
			}
			n++
		}
		t.Errorf("%s: no call was refused", what)
		return n
	}
	// The counters are loaded while the worker runs: four calls of one tenant and one of the other.
	for range 4 {
		expect(t, "with the worker", one(w.first.Key), http.StatusOK, "", "", 5*time.Second)
	}
	expect(t, "with the worker, the sibling", one(sibling.Key), http.StatusOK, "", "", 5*time.Second)

	worker.Stop(t)
	testutil.Eventually(t, 60*time.Second, "the gauge of workers to read 0", func() bool { return w.counter(gateway, "pandokos_limits_workers") == 0 })
	if n := until("the ceiling of the organization on the tenant", sibling.Key, "organization"); n != 2 {
		t.Errorf("the sibling was served %d times more, want 2 (3 in all)", n)
	}
	if n := until("the ceiling of the platform on the organization", w.first.Key, "platform"); n != 3 {
		t.Errorf("the first tenant was served %d times more, want 3 (10 in the organization)", n)
	}
	expect(t, "a tenant of another organization", one(w.second.Key), http.StatusOK, "", "", 5*time.Second)
	w.forwardedAsServed(t, before, served)
}
