package pseudonymization_test

// The cost of the four operations of a request, table of the design (section 7): T-1961. The figures are logged;
// they are asserted only with PANDOKOS_TEST_BUDGET=enforce, on a machine that runs nothing else.

import (
	"maps"
	"net/http"
	"net/http/httptest"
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
	w := newWorld(t).detecting(t)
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

// TestPolicyBudget is the table of T-2011 (section 11 of the design): what a policy adds to protectTexts, without the
// recognizer. It logs the figures; it asserts them only with PANDOKOS_TEST_BUDGET=enforce.
func TestPolicyBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("measures times")
	}
	w := newWorld(t)
	w.send(t, "PATCH", "/settings", obj{"country": "IT"})
	six := []string{"email", "phone", "tax_code", "bank_account", "card", "vat"}
	message := "Il resto del messaggio non ha nulla da proteggere. "
	sizes := []struct {
		name        string
		text        string
		plain, full time.Duration
	}{
		{"a chat message", strings.Repeat(message, 4)[:200], time.Millisecond, 3 * time.Millisecond},
		{"the largest call", strings.Repeat(message, 1200)[:20000], 30 * time.Millisecond, 500 * time.Millisecond},
	}
	// The slowest patterns that validation accepts: two of the largest shape and eighteen small ones.
	patterns := []obj{{"label": "CASE", "expression": `(a|\pL){60}=`}}
	for i := range 19 {
		patterns = append(patterns, obj{"label": "FILE", "expression": `F` + strconv.Itoa(i) + `-[0-9]{4}`})
	}
	values := make([]string, 2000)
	for i := range values {
		values[i] = "term number " + strconv.Itoa(i)
	}
	enforce := os.Getenv("PANDOKOS_TEST_BUDGET") == "enforce"
	measure := func(body obj) time.Duration {
		var times []time.Duration
		for range 40 {
			start := time.Now()
			r := w.post(t, "/protect", body)
			times = append(times, time.Since(start))
			if r.Status != http.StatusOK {
				t.Fatalf("protect: %d %q", r.Status, r.Problem())
			}
		}
		slices.Sort(times)
		return times[len(times)*95/100]
	}
	for _, size := range sizes {
		texts := []obj{{"text": size.text}}
		if size.name == "the largest call" {
			texts = []obj{{"text": size.text}, {"text": size.text}, {"text": size.text}}
		}
		body := obj{"scope": "budget", "texts": texts}
		base := measure(body)
		for _, p := range []struct {
			name   string
			policy obj
			limit  time.Duration
		}{
			{"six kinds", obj{"default": true, "kinds": six}, size.plain},
			{"with 20 patterns and 2,000 terms", obj{"default": true, "kinds": six, "patterns": patterns, "terms": terms("PROJECT", values...)}, size.full},
		} {
			w.putPolicy(t, "budget", p.policy)
			added := measure(body) - base
			t.Logf("%s, %s: p95 adds %s (budget %s)", size.name, p.name, added.Round(100*time.Microsecond), p.limit)
			if enforce && added > p.limit {
				t.Errorf("%s, %s: over its budget", size.name, p.name)
			}
		}
		// Back to no policy, so that the next size is measured against it.
		if r := w.send(t, http.MethodDelete, "/policies/budget", nil); r.Status != http.StatusNoContent {
			t.Fatalf("delete: %d %q", r.Status, r.Problem())
		}
	}
}

// T-2010, the counter: the findings of a call are counted by stage, with no other attribute.
func TestFindingsAreCounted(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.putPolicy(t, "standard", obj{"default": true, "kinds": []string{"email"}, "terms": terms("PROJECT", "Aurora"),
		"patterns": []obj{{"label": "PRACTICE", "expression": "PR-[0-9]{6}"}}, "allow": []string{"info@example.test"}})
	w.rec.Value("email", "anna@example.test")
	w.rec.Value("email", "info@example.test")
	w.must(t, "/protect", obj{"scope": "counted", "texts": []obj{{"text": "Aurora, PR-123456, anna@example.test, info@example.test"}}}, nil)
	scrape := httptest.NewRecorder()
	w.metrics.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	got := map[string]string{}
	for _, line := range strings.Split(scrape.Body.String(), "\n") {
		if !strings.HasPrefix(line, "pandokos_pseudonymization_findings_total{") {
			continue
		}
		_, rest, found := strings.Cut(line, `pandokos_pseudonymization_stage="`)
		stage, _, _ := strings.Cut(rest, `"`)
		if found {
			got[stage] = line[strings.LastIndex(line, " ")+1:]
		}
	}
	want := map[string]string{"recognizer": "1", "custom": "1", "term": "1", "allowed": "1"}
	if !maps.Equal(got, want) {
		t.Errorf("the findings by stage are %v, want %v", got, want)
	}
}
