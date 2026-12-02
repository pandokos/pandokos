package topology

import (
	"math/rand/v2"
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestLimitsAsOneInstanceSplit is T-1247: two gateways, one admin and two workers give the four assertions of
// 8.1's "as one instance would" (request rate, concurrency, tokens, quota), every request has one usage
// record, and, after the workers reconciled, the counters equal the ledger. It is the only test of the package
// that waits for the reconciliation horizon.
func TestLimitsAsOneInstanceSplit(t *testing.T) {
	t.Parallel()
	env := []string{"PANDOKOS_LIMITS_REQUEST_BODY_READ_TIMEOUT=1s", "PANDOKOS_LIMITS_MAX_REQUEST_DURATION=2s", "PANDOKOS_LIMITS_RECONCILE_INTERVAL=10s"}
	w := New(t)
	w.Start("admin", env...)
	w.Catalogue()
	w.Start("worker", env...)
	w.Start("worker", env...)
	w.Start("gateway", env...)
	w.Start("gateway", env...)
	gws := w.Gateways()
	rng := rand.New(rand.NewPCG(1247, 1))
	pick := func() int { return rng.IntN(len(gws)) }

	rate, conc, tokens, quota := w.AddTenant("rate"), w.AddTenant("conc"), w.AddTenant("tokens"), w.AddTenant("quota")
	const R, K = 30, 90
	w.SetLimit(rate, "requests_per_minute", R)
	w.SetLimit(conc, "concurrent_requests", 4)
	w.SetLimit(tokens, "tokens_per_minute", 10_000)
	w.SetLimit(quota, "requests_per_day", 50)
	w.Provider.ReportTokens(100)
	sent := map[*Tenant]int{}

	t.Run("request rate", func(t *testing.T) {
		ok, refused := 0, 0
		for range K {
			r := mustDo(t, gws[pick()], rate, fakeprovider.ModelBasic)
			sent[rate]++
			switch r.Status {
			case http.StatusOK:
				ok++
			case http.StatusTooManyRequests:
				refused++
			default:
				t.Fatalf("status %d: %s", r.Status, r.Body)
			}
		}
		if ok != R || refused != K-R {
			t.Errorf("%d admitted and %d refused of %d, want exactly %d and %d across two gateways", ok, refused, K, R, K-R)
		}
	})

	t.Run("concurrency", func(t *testing.T) {
		var held [4]*http.Response
		for i := range held {
			held[i] = stream(t, gws[i%len(gws)], conc.Key, fakeprovider.ModelGatedStream)
			if held[i].StatusCode != http.StatusOK {
				t.Fatalf("stream %d: status %d", i, held[i].StatusCode)
			}
			sent[conc]++
		}
		for i, g := range gws {
			if r := mustDo(t, g, conc, fakeprovider.ModelBasic); r.Status != http.StatusTooManyRequests {
				t.Errorf("with 4 streams held, a request to gateway %d got %d, want 429", i, r.Status)
			}
			sent[conc]++
		}
		w.Provider.Release()
		for _, h := range held {
			drain(h)
		}
	})

	t.Run("tokens", func(t *testing.T) {
		ok := 0
		for range 160 {
			if mustDo(t, gws[pick()], tokens, fakeprovider.ModelBasic).Status == http.StatusOK {
				ok++
			}
			sent[tokens]++
		}
		if ok*100 > 10_000 || ok < 95 {
			t.Errorf("%d requests of 100 tokens admitted against a limit of 10 000 a minute: between 95 and 100 expected", ok)
		}
	})

	t.Run("quota", func(t *testing.T) {
		ok, refused := 0, 0
		for range 120 {
			switch mustDo(t, gws[pick()], quota, fakeprovider.ModelBasic).Status {
			case http.StatusOK:
				ok++
			case http.StatusTooManyRequests:
				refused++
			}
			sent[quota]++
		}
		if ok != 50 || refused != 70 {
			t.Errorf("a quota of 50 admitted %d and refused %d of 120, want 50 and 70", ok, refused)
		}
	})

	t.Run("every request has exactly one usage record", func(t *testing.T) {
		for tn, n := range sent {
			testutil.Eventually(t, 30*time.Second, "the ledger to hold every request of "+tn.Name, func() bool { return w.Requests(tn) == n })
		}
	})

	t.Run("after the workers reconciled the counters equal the ledger", func(t *testing.T) {
		testutil.Eventually(t, 4*time.Minute, "the quota counter to equal the ledger", func() bool {
			return CountersEqualLedger(t, w, quota, 50)
		})
		if n := w.okRequests(quota); n != 50 {
			t.Errorf("the ledger holds %d successful requests of the quota tenant, want 50", n)
		}
	})
}
