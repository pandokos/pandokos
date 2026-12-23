package topology

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestJobsRunInTheirProcess is T-1249 (section 5.5): the rollup, an event delivery and a tenant deletion each
// leave their evidence with the jobs in the worker process; the lines of the worker's jobs appear in no other
// process; with the worker stopped an event waits, and it is delivered when a worker returns.
func TestJobsRunInTheirProcess(t *testing.T) {
	t.Parallel()
	w := New(t)
	adm := w.Start("admin", jobEnv...)
	w.Catalogue()
	wk := w.Start("worker", jobEnv...)
	gw := w.Start("gateway", jobEnv...)
	tn, doomed := w.AddTenant("jobs"), w.AddTenant("doomed")
	hook, received := webhook(t)
	w.CLI(tn.Admin, "event-destination", "create", "--tenant", tn.ID, "--url", hook, "jobs-destination")

	t.Run("the rollup equals the ledger", func(t *testing.T) {
		const n = 12
		for range n {
			if r := mustDo(t, gw, tn, fakeprovider.ModelBasic); r.Status != http.StatusOK {
				t.Fatalf("status %d", r.Status)
			}
		}
		testutil.Eventually(t, 60*time.Second, "the report to hold every request", func() bool { return w.Requests(tn) == n })
	})

	t.Run("an event is delivered", func(t *testing.T) {
		testutil.Eventually(t, 90*time.Second, "a delivery", func() bool { return received() > 0 })
	})

	t.Run("a tenant deletion completes", func(t *testing.T) {
		w.CLI(w.Inst.PlatformKey, "tenant", "delete", doomed.ID, "--reason", "closing", "--confirm-name", doomed.Name)
		testutil.Eventually(t, 3*time.Minute, "the deletion to complete", func() bool {
			var d map[string]any
			out := w.CLI(w.Inst.PlatformKey, "tenant", "deletion", "get", doomed.ID, "-o", "json")
			return json.Unmarshal([]byte(out), &d) == nil && d["state"] == "completed"
		})
	})

	t.Run("the lines of a job are in the process of its role", func(t *testing.T) {
		for _, msg := range []string{"event relay ready", "tenant deletion ready"} {
			if len(fixture.CompleteLines(wk.Stdout.String(), msg)) == 0 {
				t.Errorf("the worker did not log %q", msg)
			}
			for name, p := range map[string]string{"gateway": gw.Stdout.String(), "admin": adm.Stdout.String()} {
				if n := len(fixture.CompleteLines(p, msg)); n != 0 {
					t.Errorf("the %s process logged %q %d times: the job is the worker's", name, msg, n)
				}
			}
		}
		if len(fixture.CompleteLines(gw.Stdout.String(), "ledger flushed")) != 0 {
			t.Error("the gateway has not stopped yet and logged ledger flushed")
		}
	})

	t.Run("with the worker stopped an event waits", func(t *testing.T) {
		w.Stop(wk)
		before := received()
		mustDo(t, gw, tn, fakeprovider.ModelBasic)
		time.Sleep(25 * time.Second) // two intervals of the relay
		if got := received(); got != before {
			t.Errorf("%d events were delivered with no worker running", got-before)
		}
		// The retention of the records of calls writes a line only when it removes, and passes when the worker starts.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := w.DB.Super(t).Exec(ctx, `INSERT INTO pandokos.connection_call (tenant_id, started_at, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method)
			VALUES ($1::uuid, now() - interval '91 days', repeat('0', 32), pandokos.uuid_v7(), 'old', 'account', 'caller', 'key', 'GET')`, tn.ID); err != nil {
			t.Fatal(err)
		}
		returned := w.Start("worker", jobEnv...)
		testutil.Eventually(t, 90*time.Second, "the event to be delivered by the returned worker", func() bool { return received() > before })
		const applied = "connection call retention applied"
		testutil.Eventually(t, 60*time.Second, "the returned worker to remove the old record", func() bool {
			return len(fixture.CompleteLines(returned.Stdout.String(), applied)) > 0
		})
		for name, p := range map[string]string{"gateway": gw.Stdout.String(), "admin": adm.Stdout.String()} {
			if n := len(fixture.CompleteLines(p, applied)); n != 0 {
				t.Errorf("the %s process logged %q %d times: the job is the worker's", name, applied, n)
			}
		}
	})
}
