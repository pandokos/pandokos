package replicas

import (
	"context"
	"math/rand/v2"
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestLimitsAsOneInstance is T-1184, the exit test for the limits of sprint 8.1: the four rows of "as one
// instance would" on three processes (request rate, concurrency, tokens, quota), every request has exactly
// one usage record, a second tenant is untouched, and, after the cut, the counters read from the store by
// the test equal the ledger.
func TestLimitsAsOneInstance(t *testing.T) {
	t.Parallel()
	w := New(t)
	w.Boot("PANDOKOS_LIMITS_REQUEST_BODY_READ_TIMEOUT=1s", "PANDOKOS_LIMITS_MAX_REQUEST_DURATION=2s", "PANDOKOS_LIMITS_RECONCILE_INTERVAL=10s")
	rng := rand.New(rand.NewPCG(1184, 1))
	pick := func() int { return rng.IntN(Count) }

	rate, conc, tokens, quota, other := w.AddTenant("rate"), w.AddTenant("conc"), w.AddTenant("tokens"), w.AddTenant("quota"), w.AddTenant("untouched")
	const R, K = 30, 90
	w.SetLimit(rate, "requests_per_minute", R)
	w.SetLimit(conc, "concurrent_requests", 4)
	w.SetLimit(tokens, "tokens_per_minute", 10_000)
	w.SetLimit(quota, "requests_per_day", 50)
	w.SetLimit(other, "requests_per_minute", 1000)
	w.Provider.ReportTokens(100)

	sent := map[*Tenant]int{}
	var last time.Time

	t.Run("request rate", func(t *testing.T) {
		ok, refused := 0, 0
		for range K {
			r := w.MustDo(pick(), rate, fakeprovider.ModelBasic)
			sent[rate]++
			switch r.Status {
			case http.StatusOK:
				ok++
			case http.StatusTooManyRequests:
				refused++
				if r.Header.Get("X-Pandokos-Limit-Metric") != "requests_per_minute" {
					t.Fatalf("a refusal without the metric's header: %v", r.Header)
				}
			default:
				t.Fatalf("status %d: %s", r.Status, r.Body)
			}
		}
		if ok != R || refused != K-R {
			t.Errorf("%d admitted and %d refused of %d, want exactly %d and %d: one window across three replicas", ok, refused, K, R, K-R)
		}
		// One instance gives the same count: the single-instance reference of the limit is the window itself.
	})

	t.Run("concurrency", func(t *testing.T) {
		var held [4]*http.Response
		for i := range held {
			held[i] = w.Stream(i%Count, conc.Key, fakeprovider.ModelGatedStream)
			if held[i].StatusCode != http.StatusOK {
				t.Fatalf("stream %d: status %d", i, held[i].StatusCode)
			}
			sent[conc]++
		}
		for i := range Count {
			r := w.MustDo(i, conc, fakeprovider.ModelBasic)
			sent[conc]++
			if r.Status != http.StatusTooManyRequests {
				t.Errorf("with 4 streams held, a request to replica %d got %d, want 429", i, r.Status)
			}
		}
		_ = held[0].Body.Close() // the client leaves: the gateway cancels the provider's request and gives the slot back
		var admitted bool
		testutil.Eventually(t, 15*time.Second, "one slot to be free", func() bool {
			r := w.MustDo(pick(), conc, fakeprovider.ModelBasic)
			sent[conc]++
			admitted = r.Status == http.StatusOK
			return admitted
		})
		// The probe's own slot is given back when its request ends, just after its answer: the slot that was
		// free is taken by the first stream that finds it.
		var again *http.Response
		testutil.Eventually(t, 5*time.Second, "the slot that was free to be taken", func() bool {
			again = w.Stream(pick(), conc.Key, fakeprovider.ModelGatedStream)
			sent[conc]++
			if again.StatusCode == http.StatusOK {
				return true
			}
			_ = again.Body.Close()
			return false
		})
		if r := w.MustDo(pick(), conc, fakeprovider.ModelBasic); r.Status != http.StatusTooManyRequests {
			t.Errorf("when one ended, exactly one more was admitted; the next got %d, want 429", r.Status)
		}
		sent[conc]++
		w.Provider.Release()
		for _, h := range append(held[1:], again) {
			Drain(h)
		}
	})

	t.Run("tokens", func(t *testing.T) {
		const perRequest = 100
		ok := 0
		for range 160 {
			r := w.MustDo(pick(), tokens, fakeprovider.ModelBasic)
			sent[tokens]++
			if r.Status == http.StatusOK {
				ok++
			}
		}
		if ok*perRequest > 10_000 || ok < 95 {
			t.Errorf("%d requests of %d tokens admitted in a minute against a limit of 10 000: between 95 and 100 expected (the tokens of the admitted are at most the limit)", ok, perRequest)
		}
	})

	t.Run("quota", func(t *testing.T) {
		ok, refused := 0, 0
		for range 120 {
			r := w.MustDo(pick(), quota, fakeprovider.ModelBasic)
			sent[quota]++
			switch r.Status {
			case http.StatusOK:
				ok++
			case http.StatusTooManyRequests:
				refused++
			}
		}
		if ok != 50 || refused != 70 {
			t.Errorf("a quota of 50 admitted %d and refused %d of 120, want 50 and 70", ok, refused)
		}
	})

	t.Run("a second tenant is untouched", func(t *testing.T) {
		for i := range 20 {
			if r := w.MustDo(i%Count, other, fakeprovider.ModelBasic); r.Status != http.StatusOK {
				t.Fatalf("a tenant with room got %d while others were exhausted", r.Status)
			}
			sent[other]++
		}
	})
	last = time.Now()

	t.Run("every request has exactly one usage record", func(t *testing.T) {
		for tn, n := range sent {
			testutil.Eventually(t, 30*time.Second, "the ledger to hold every request of "+tn.Name, func() bool { return w.Requests(tn) == n })
			if got := w.Requests(tn); got != n {
				t.Errorf("%s: the ledger holds %d records for %d requests", tn.Name, got, n)
			}
		}
	})

	// The cut passes the last request after the horizon of 2 m 3 s and an interval.
	t.Run("after the cut the counters equal the ledger", func(t *testing.T) {
		testutil.Eventually(t, 4*time.Minute, "cut_lag to show the cut past the last request", func() bool {
			for i := range Count {
				lag, ok := w.Gauge(i, "pandokos_limits_cut_lag")
				if !ok || lag > time.Since(last).Seconds()-1 {
					return false
				}
			}
			return true
		})
		store := w.Store()
		cal, err := limits.NewCalendar(time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		period := cal.Of(limits.PerDay, last)
		for _, c := range []struct {
			tn     *Tenant
			metric limits.Metric
			want   int64
		}{{quota, limits.RequestsPerDay, 50}} {
			l := limits.Limit{Tenant: c.tn.UUID, Subject: limits.SubjectTenant, Metric: c.metric, Max: 50, Level: limits.LevelTenant, Period: period}
			got, ok, err := store.Counted(context.Background(), l)
			if err != nil || !ok {
				t.Fatalf("counted %s: %v %v", c.tn.Name, ok, err)
			}
			if got.N != c.want || int64(w.okRequests(c.tn)) != c.want {
				t.Errorf("%s: the counter holds %d, the ledger %d successful requests, want %d", c.tn.Name, got.N, w.okRequests(c.tn), c.want)
			}
		}
	})
}

// okRequests returns the successful requests of the tenant in the ledger's report.
func (w *World) okRequests(t *Tenant) int {
	w.tb.Helper()
	out := w.CLI(0, t.Admin, "usage", "report", "--tenant", t.ID, "--month", time.Now().UTC().Format("2006-01"), "-o", "json")
	return sumField(out, "requests_ok")
}
