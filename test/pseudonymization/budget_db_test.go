package pseudonymization_test

// The cost of the four operations of a request, table of the design (section 7): T-1961. The figures are logged;
// they are asserted only with PANDOKOS_TEST_BUDGET=enforce, on a machine that runs nothing else.

import (
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fill declares people with 32 values each until the scope has n entries.
func (w *world) fill(t testing.TB, name string, n int) {
	t.Helper()
	var people []obj
	for i := 0; i*32 < n; i++ {
		people = append(people, obj{"id": "fill-" + strconv.Itoa(i), "others": labelled(strconv.Itoa(i), min(32, n-i*32))})
		if len(people) == 100 || (i+1)*32 >= n {
			w.register(t, name, people...)
			people = people[:0]
		}
	}
}

func TestCallBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("measures times")
	}
	w := newWorld(t)
	text := "Ha scritto Mario Rossi per la pratica, poi Giulia Bianchi ha risposto. " + strings.Repeat("Il resto del messaggio non ha nomi. ", 30)
	w.rec.people("Mario", "Rossi", "Giulia", "Bianchi")
	var fresh struct {
		sync.Mutex
		n int
	}
	three := func() string {
		fresh.Lock()
		defer fresh.Unlock()
		fresh.n += 3
		return "scrivi a " + typed(fresh.n, 3)
	}
	enforce := os.Getenv("PANDOKOS_TEST_BUDGET") == "enforce"
	for _, size := range []int{100, 10000} {
		scope := "size-" + strconv.Itoa(size)
		w.fill(t, scope, size-4)
		tokens := w.protected(t, scope, text)
		for _, op := range []struct {
			name, sub string
			body      func() obj
			// The budget of the design, at the 95th percentile, for 100 and for 10,000 entries.
			small, large time.Duration
		}{
			{"protect, nothing new", "/protect", func() obj { return obj{"scope": scope, "texts": []obj{{"text": text}}} }, 10 * time.Millisecond, 60 * time.Millisecond},
			{"protect, three new", "/protect", func() obj { return obj{"scope": scope, "texts": []obj{{"text": three()}}} }, 20 * time.Millisecond, 70 * time.Millisecond},
			{"restore", "/restore", func() obj { return obj{"scope": scope, "texts": []string{tokens}} }, 15 * time.Millisecond, 15 * time.Millisecond},
			{"check", "/check", func() obj { return obj{"scope": scope, "texts": []string{tokens}} }, 8 * time.Millisecond, 8 * time.Millisecond},
		} {
			budget := op.small
			if size > 100 {
				budget = op.large
			}
			for _, callers := range []int{1, 8} {
				var mu sync.Mutex
				var times []time.Duration
				var wg sync.WaitGroup
				for range callers {
					wg.Go(func() {
						for range 100 / callers {
							body := op.body()
							start := time.Now()
							r := w.post(t, op.sub, body)
							// A scope that many write at once can change under a read three times: the call is then
							// busy and the caller repeats it, which is part of its time.
							for tries := 1; r.Status == http.StatusServiceUnavailable && r.Problem() == "scope_busy" && tries < 10; tries++ {
								r = w.post(t, op.sub, body)
							}
							d := time.Since(start)
							if r.Status != http.StatusOK {
								t.Errorf("%s: %d %q", op.name, r.Status, r.Problem())
								return
							}
							mu.Lock()
							times = append(times, d)
							mu.Unlock()
						}
					})
				}
				wg.Wait()
				if t.Failed() {
					t.FailNow()
				}
				slices.Sort(times)
				p95 := times[len(times)*95/100]
				t.Logf("%6d entries, %d callers, %-20s p95 %8s (budget %s)", size, callers, op.name, p95.Round(100*time.Microsecond), budget)
				if enforce && callers == 1 && p95 > budget {
					t.Errorf("%s at %d entries is over its budget", op.name, size)
				}
			}
		}
	}
}
