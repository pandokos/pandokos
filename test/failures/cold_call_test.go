//go:build failures

package failures

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
)

// coldCallTrips is the round trips to the database that a call waits for when nothing of its tenant is cached and an
// account with no policy makes it: 1 for each read of one statement (the tenant of the key, the principal, the applied
// policy, the credential, the data key, the key of the organization that wraps it) and 8 for each of the two reads
// of five statements (the access of the tenant, the rules of its limits).
const coldCallTrips = 6 + 2*8

// besideTheCall is what the process sends while the call is served and that the call does not wait for: the row that
// says that a tenant without limits made calls on this day.
const besideTheCall = 1

// TestColdCallRoundTrips counts, between a process and the database, the round trips of the first call of a tenant.
// The process does other work on its own (the listener of the caches, the worker, the ledger after each call), which can only
// add to a count: the smallest of several calls, each of another tenant, is the call's own.
func TestColdCallRoundTrips(t *testing.T) {
	w := newWorld(t)
	tenants := make([]*fixture.Tenant, 8)
	for i := range tenants {
		tenants[i] = w.tenants.Add(fmt.Sprintf("cold-%d", i))
	}
	p := w.serve()
	defer p.Stop(t)
	client := newClient()
	if a := call(client, p, "warm", w.second.Key); a.status != http.StatusOK { // the catalogue, and the connections
		t.Fatalf("the first call: %+v", a)
	}
	least := 0
	var counts []int
	for _, tenant := range tenants {
		time.Sleep(300 * time.Millisecond) // the record of the call before is written
		before := w.postgres.Bursts()
		a := call(client, p, tenant.Name, tenant.Key)
		n := w.postgres.Bursts() - before
		if a.status != http.StatusOK {
			t.Fatalf("the call of %s: %+v", tenant.Name, a)
		}
		if counts = append(counts, n); least == 0 || n < least {
			least = n
		}
	}
	t.Logf("round trips of the cold calls: %v", counts)
	if least < coldCallTrips || least > coldCallTrips+besideTheCall {
		t.Errorf("a cold call makes %d round trips, want %d, and %d beside it (all: %v)", least, coldCallTrips, besideTheCall, counts)
	}
}
