package gateway_test

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/ledger"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestSlowCallsOfOneTenant: with the calls of one tenant holding all the slots of the ledger that one tenant can take, its
// next call is refused, a call of another tenant is served and the instance stays ready. When they end, the tenant is
// served again.
func TestSlowCallsOfOneTenant(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	slow, other := d.SeedTenant(t, "slow-calls"), d.SeedTenant(t, "other-calls")
	logs := &testutil.LogBuffer{}
	w, err := ledger.New(ledger.Options{DB: d.Open(t, store.RoleGateway), Logger: telemetry.NewLogger(logs, "debug"), BufferSize: 10, BatchSize: 5, FlushInterval: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { w.Run(context.Background()); close(done) }()
	t.Cleanup(func() {
		c, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		w.Close(c)
		<-done
	})
	slowKey, otherKey := newTestKey(), newTestKey()
	principals := map[string]authz.Principal{}
	for key, tid := range map[string][16]byte{slowKey: slow, otherKey: other} {
		p := testPrincipal
		p.TenantID = tid
		principals[key] = p
	}
	h := newHarness(t, func(o *gateway.Options) {
		o.Authenticator = testutil.StaticAuthenticator(principals)
		o.Recorder = catalogueFree{w}
		o.MaxRequestDuration = time.Minute
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ask := func(key, model string, stream bool) *http.Response {
		t.Helper()
		resp, err := h.request(ctx, t, http.MethodPost, route, chat(model, stream), http.Header{"Authorization": {"Bearer " + key}, "Content-Type": {"application/json"}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}

	var open []*http.Response
	for range 9 {
		resp := ask(slowKey, fakeprovider.ModelGatedStream, true) // its headers are back, its end is held
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("a slow call: %d", resp.StatusCode)
		}
		open = append(open, resp)
	}
	resp := ask(slowKey, fakeprovider.ModelBasic, false)
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("X-Pandokos-Error") != "rate_limited" {
		t.Errorf("the tenth call of the tenant: %d %s, want 429 rate_limited", resp.StatusCode, resp.Header.Get("X-Pandokos-Error"))
	}
	if resp := ask(otherKey, fakeprovider.ModelBasic, false); resp.StatusCode != http.StatusOK {
		t.Errorf("a call of another tenant: %d %s", resp.StatusCode, resp.Header.Get("X-Pandokos-Error"))
	}
	if err := w.Ready(ctx); err != nil {
		t.Errorf("the instance is not ready: %v", err)
	}

	h.up.Release()
	for _, resp := range open {
		_, _ = io.ReadAll(resp.Body)
	}
	testutil.Eventually(t, 20*time.Second, "every record is written", func() bool { return w.Stats().InUse == 0 })
	if resp := ask(slowKey, fakeprovider.ModelBasic, false); resp.StatusCode != http.StatusOK {
		t.Errorf("a call of the tenant when its slow ones have ended: %d", resp.StatusCode)
	}
	testutil.Eventually(t, 20*time.Second, "the last record is written", func() bool { return w.Stats().InUse == 0 })
	for tid, want := range map[string]int{slow.String(): 10, other.String(): 1} {
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, tid); n != want {
			t.Errorf("%d records of a tenant, want %d", n, want)
		}
	}
}
