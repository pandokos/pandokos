//go:build failures

package failures

import (
	"maps"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// expired is how long after a failure begins no cache of the request path can still hold what a call needs.
const expired = 1500 * time.Millisecond

// databaseCase is one way the database fails.
type databaseCase struct {
	mode valkeytest.Mode
	// bound is how long a call that begins while the database is away may take; underWay, one that had begun.
	bound, underWay time.Duration
}

// scenario is the five steps of a failure of the database and what holds in each of them.
func (w *world) scenario(t *testing.T, c databaseCase) {
	t.Helper()
	const during = 14 * time.Second
	p := w.serve(shortLifetimes...)
	defer p.Stop(t)
	before := len(w.provider.Requests())
	l := startLoad(p, 20, map[string]string{"plain": w.first.Key, "protected": w.protected, "other tenant": w.second.Key})
	stopped := false
	defer func() {
		w.postgres.Set(valkeytest.Pass)
		if !stopped {
			l.end()
		}
	}()
	start := time.Now()
	testutil.Eventually(t, 30*time.Second, "calls served before the failure", func() bool { return l.served(start) >= 40 })
	refusals := func() float64 {
		return w.counter(p, "pandokos_gateway_requests_total", `pandokos_error_code="unavailable"`) +
			w.counter(p, "pandokos_gateway_requests_total", `pandokos_error_code="protection_unavailable"`)
	}
	refusedBefore := refusals()

	failed := time.Now()
	w.postgres.Set(c.mode)
	time.Sleep(during - 6*time.Second)
	if code, _ := w.health(p, "/readyz"); code != http.StatusServiceUnavailable {
		t.Errorf("/readyz during the failure: %d, want 503", code)
	}
	time.Sleep(time.Until(failed.Add(during)))
	ended := time.Now()
	w.postgres.Set(valkeytest.Pass)

	testutil.Eventually(t, 30*time.Second, "calls served after the failure", func() bool { return l.served(ended.Add(time.Second)) >= 20 })
	testutil.Eventually(t, 30*time.Second, "readiness after the failure", func() bool {
		code, _ := w.health(p, "/readyz")
		return code == http.StatusOK
	})
	answers := l.end()
	stopped = true

	var served []string
	refused, slowest := 0, time.Duration(0)
	for _, a := range answers {
		if a.err != nil {
			t.Fatalf("a call of %q started %v after the failure began got no answer: %v after %v", a.account, a.start.Sub(failed), a.err, a.took)
		}
		inFailure := a.start.After(failed) && a.start.Before(ended)
		if inFailure {
			slowest = max(slowest, a.took)
		}
		limit := c.underWay
		if inFailure {
			limit = c.bound
		}
		if a.took > limit {
			t.Errorf("a call of %q started %v after the failure began took %v, over %v: status %d %s", a.account, a.start.Sub(failed), a.took, limit, a.status, a.code)
		}
		switch a.status {
		case http.StatusOK:
			served = append(served, a.requestID)
			// What ends while the database is still away, and began after the caches expired, was verified by nothing.
			if a.start.After(failed.Add(expired)) && a.start.Add(a.took).Before(ended) {
				t.Errorf("a call of %q was served %v after the failure began, after every cache had expired", a.account, a.start.Sub(failed))
			}
		case http.StatusServiceUnavailable:
			refused++
			if a.retryAfter != "5" || a.code != "unavailable" && a.code != "protection_unavailable" {
				t.Errorf("a refusal of %q: code %q, Retry-After %q, started %v after the failure began", a.account, a.code, a.retryAfter, a.start.Sub(failed))
			}
		default:
			t.Errorf("a call of %q: status %d %q", a.account, a.status, a.code)
		}
	}
	t.Logf("%d calls: %d served, %d refused; the slowest that began during the failure took %v", len(answers), len(served), refused, slowest)
	if refused == 0 {
		t.Error("no call was refused: the failure was not felt")
	}
	// Nothing is forwarded that was not answered: the provider received exactly the calls that were served.
	if got := len(w.provider.Requests()) - before; got != len(served) {
		t.Errorf("the provider received %d calls, %d were served", got, len(served))
	}
	testutil.Eventually(t, 30*time.Second, "one usage record for each call served", func() bool {
		rows, _ := w.records(served)
		return rows >= len(served)
	})
	if rows, twice := w.records(served); rows != len(served) || twice != 0 {
		t.Errorf("%d usage records for %d calls served, %d of them twice", rows, len(served), twice)
	}
	requireLog(t, p, "readiness check failed")
	requireLog(t, p, "ledger write failing")
	if after := refusals(); after <= refusedBefore {
		t.Errorf("the count of refused requests did not move: %v then %v", refusedBefore, after)
	}
}

// TestDatabaseRefused: the port of the database is closed. Refusals are immediate.
func TestDatabaseRefused(t *testing.T) {
	newWorld(t).scenario(t, databaseCase{mode: valkeytest.Refuse, bound: 3 * time.Second, underWay: 3 * time.Second})
}

// TestDatabaseCut: every connection is closed while calls run.
func TestDatabaseCut(t *testing.T) {
	newWorld(t).scenario(t, databaseCase{mode: valkeytest.Cut, bound: 3 * time.Second, underWay: 3 * time.Second})
}

// TestDatabaseSilent: the database accepts and never answers, with traffic. A call that begins meanwhile is
// refused within 6 s, one that was under way within 12 s, and none waits for its client. The process is warm (it
// has served) or cold (it has served nothing).
func TestDatabaseSilent(t *testing.T) {
	w := newWorld(t)
	t.Run("warm", func(t *testing.T) {
		w.scenario(t, databaseCase{mode: valkeytest.Stall, bound: 6 * time.Second, underWay: 12 * time.Second})
	})
	t.Run("cold", func(t *testing.T) {
		p := w.serve(shortLifetimes...)
		defer p.Stop(t)
		before := len(w.provider.Requests())
		w.postgres.Set(valkeytest.Stall)
		defer w.postgres.Set(valkeytest.Pass)
		refusedAll(t, p, map[string]string{"plain": w.first.Key, "protected": w.protected, "other tenant": w.second.Key}, 6*time.Second)
		if got := len(w.provider.Requests()) - before; got != 0 {
			t.Errorf("the provider received %d calls", got)
		}
		w.postgres.Set(valkeytest.Pass)
		client := &http.Client{Timeout: clientTimeout}
		testutil.Eventually(t, 30*time.Second, "a call served after the failure", func() bool {
			return call(client, p, "plain", w.first.Key).status == http.StatusOK
		})
	})
}

// refusedAll makes 20 calls at once, the accounts in turn, and requires each to be refused within bound.
func refusedAll(t *testing.T, p *instance.Process, accounts map[string]string, bound time.Duration) {
	t.Helper()
	client := &http.Client{Timeout: clientTimeout}
	names := slices.Sorted(maps.Keys(accounts))
	var wg sync.WaitGroup
	for i := range 20 {
		name := names[i%len(names)]
		wg.Add(1)
		go func() {
			defer wg.Done()
			a := call(client, p, name, accounts[name])
			if a.err != nil || a.status != http.StatusServiceUnavailable || a.retryAfter != "5" || a.took > bound {
				t.Errorf("a call of %q: status %d %q, Retry-After %q, after %v (%v)", name, a.status, a.code, a.retryAfter, a.took, a.err)
			}
		}()
	}
	wg.Wait()
}

// TestDatabaseSlow: every packet of the database is 200 ms late. What the caches hold is served without waiting
// for the database; what has to be read is served, later.
func TestDatabaseSlow(t *testing.T) {
	const late = 200 * time.Millisecond
	w := newWorld(t)
	p := w.serve()
	defer p.Stop(t)
	client := &http.Client{Timeout: clientTimeout}
	before := len(w.provider.Requests())
	served := 0
	make1 := func(name, key string) answer {
		t.Helper()
		a := call(client, p, name, key)
		if a.err != nil {
			t.Fatalf("a call of %q got no answer: %v", name, a.err)
		}
		if a.status == http.StatusOK {
			served++
		} else if a.status != http.StatusServiceUnavailable || a.retryAfter != "5" {
			t.Errorf("a call of %q: status %d %q, Retry-After %q", name, a.status, a.code, a.retryAfter)
		}
		return a
	}
	if a := make1("plain", w.first.Key); a.status != http.StatusOK {
		t.Fatalf("before the failure: %d %q", a.status, a.code)
	}
	defer w.postgres.Set(valkeytest.Pass)
	// A call served from the caches waits for no read. The proof is not a time: while nothing passes between the
	// product and the database, no read can be answered, and a call that needed one would be refused at the end of
	// lookup.Timeout.
	w.postgres.Set(valkeytest.Stall)
	for range 10 {
		if a := make1("plain", w.first.Key); a.status != http.StatusOK || a.took >= lookup.Timeout {
			t.Fatalf("a call served from the caches, the database silent: status %d %q after %v", a.status, a.code, a.took)
		}
	}
	w.postgres.Set(valkeytest.Delay(late))
	began := time.Now()
	for range 10 {
		if a := make1("plain", w.first.Key); a.status != http.StatusOK {
			t.Errorf("a call served from the caches, the database slow: status %d %q after %v", a.status, a.code, a.took)
		}
	}
	// A caller of which nothing is cached. A call that reads for longer than a stage lasts is refused; what the
	// loads shared by several calls read is kept, so the caller that comes back is served.
	for name, key := range map[string]string{"other tenant": w.second.Key, "protected": w.protected} {
		var took []time.Duration
		ok := false
		for range 4 {
			a := make1(name, key)
			took = append(took, a.took.Round(time.Millisecond))
			// The reads before the admission, the rows of the credential and the shared load of the data key have
			// lookup.Timeout each.
			if a.took > 3*lookup.Timeout+2*time.Second {
				t.Errorf("a call of %q took %v", name, a.took)
			}
			if ok = a.status == http.StatusOK; ok {
				break
			}
		}
		t.Logf("%q: served %v at try %d, %v after the database became slow; the tries took %v",
			name, ok, len(took), time.Since(began).Round(time.Millisecond), took)
		if !ok {
			t.Errorf("a call of %q was never served by the slow database", name)
		}
	}
	w.postgres.Set(valkeytest.Pass)
	if got := len(w.provider.Requests()) - before; got != served {
		t.Errorf("the provider received %d calls, %d were served", got, served)
	}
}
