package replicas

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestWorkerJobsWithThreeReplicas is T-1193: every replica runs every job of the worker (section 5.15); with
// three running, the usage rollup equals the ledger, an event reaches a destination once, a tenant deletion
// completes, and both audit chains verify.
func TestWorkerJobsWithThreeReplicas(t *testing.T) {
	t.Parallel()
	w := New(t)
	w.Boot("PANDOKOS_REPORTS_ROLLUP_INTERVAL=10s", "PANDOKOS_TENANT_DELETION_INTERVAL=10s", "PANDOKOS_EVENTS_RETENTION_INTERVAL=10s")
	tn, doomed := w.AddTenant("jobs"), w.AddTenant("doomed")

	t.Run("the rollup equals the ledger", func(t *testing.T) {
		const n = 40
		for i := range n {
			if r := w.MustDo(i%Count, tn, fakeprovider.ModelBasic); r.Status != http.StatusOK {
				t.Fatalf("call %d: %d", i, r.Status)
			}
		}
		testutil.Eventually(t, 60*time.Second, "the report to hold every request", func() bool { return w.Requests(tn) == n })
		time.Sleep(25 * time.Second) // two passes of the rollup of every replica
		if got := w.Requests(tn); got != n {
			t.Errorf("the report holds %d requests after the rollup of three replicas, the ledger %d", got, n)
		}
	})

	t.Run("an event reaches a destination once", func(t *testing.T) {
		var mu sync.Mutex
		bodies := map[string]int{}
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			bodies[r.Header.Get("Webhook-Id")+string(b)]++
			mu.Unlock()
			rw.WriteHeader(http.StatusNoContent)
		}))
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		srv.Listener = ln
		srv.Start()
		t.Cleanup(srv.Close)
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		w.CLI(0, tn.Admin, "event-destination", "create", "--tenant", tn.ID, "--url", "http://localhost:"+port+"/hook", "jobs-destination")
		// An event: a key of the tenant is made and revoked.
		w.CLI(0, tn.Admin, "service-account", "create", "--tenant", tn.ID, "--role", "inference", "evented")
		testutil.Eventually(t, 90*time.Second, "a delivery", func() bool { mu.Lock(); defer mu.Unlock(); return len(bodies) > 0 })
		time.Sleep(30 * time.Second) // three relays, several passes
		mu.Lock()
		defer mu.Unlock()
		for k, n := range bodies {
			if n != 1 {
				t.Errorf("an event was delivered %d times: %.80s", n, k)
			}
		}
	})

	t.Run("a tenant deletion completes", func(t *testing.T) {
		w.CLI(0, w.Inst.PlatformKey, "tenant", "delete", doomed.ID, "--reason", "closing", "--confirm-name", doomed.Name)
		testutil.Eventually(t, 3*time.Minute, "the deletion to complete", func() bool {
			var d map[string]any
			out := w.CLI(1, w.Inst.PlatformKey, "tenant", "deletion", "get", doomed.ID, "-o", "json")
			return json.Unmarshal([]byte(out), &d) == nil && d["state"] == "completed"
		})
		for i := range Count {
			if code, out, errs := w.Replica(i).CLI(t, w.Inst.PlatformKey, "tenant", "deletion", "verify", doomed.ID); code != 0 {
				t.Errorf("replica %d: tenant deletion verify: exit %d\n%s%s", i, code, out, errs)
			}
		}
	})

	t.Run("both audit chains verify", func(t *testing.T) {
		for i := range Count {
			if code, out, errs := w.Replica(i).CLI(t, w.Inst.PlatformKey, "platform-audit", "verify"); code != 0 {
				t.Errorf("replica %d: platform audit verify: exit %d\n%s%s", i, code, out, errs)
			}
			if code, out, errs := w.Replica(i).CLI(t, tn.Admin, "audit", "verify", "--tenant", tn.ID); code != 0 {
				t.Errorf("replica %d: tenant audit verify: exit %d\n%s%s", i, code, out, errs)
			}
		}
		if strings.Contains(w.Replica(0).Stderr.String(), "panic") {
			t.Error("a replica panicked")
		}
	})
}
