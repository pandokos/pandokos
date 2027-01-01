package pseudonymization_test

// Calls at the same time, on one process and on two: T-1933 to T-1937, T-1965 and T-1975. A deadlock is counted by
// PostgreSQL itself.

import (
	"context"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

func (w *world) deadlocks(t testing.TB) int {
	t.Helper()
	time.Sleep(1500 * time.Millisecond) // the statistics of a backend are written with a delay
	return w.count(t, `SELECT deadlocks::int FROM pg_stat_database WHERE datname = current_database()`)
}

// status sends a call and gives its status and code: safe in any goroutine.
func (w *world) status(t testing.TB, method, sub string, body any) (int, string) {
	r := w.send(t, method, sub, body)
	return r.Status, r.Problem()
}

// answered is a protect that succeeded, kept to be restored later under its name.
type answered struct{ scope, given, got string }

// T-1933: 8 goroutines on two processes, 400 random calls on three scopes. After them: numbers and indexes are
// unique, and every answer of protect restores to its text under the name that gave it, or keeps a token as
// written and lists it; never another value.
func TestRandomConcurrentCalls(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	words := []string{"Mario", "Giulia", "Paola", "Carlo", "Elena", "Rossi", "Bianchi", "Verdi"}
	w.rec.people(words...)
	w.protect(t, "s0", "Ciao.")
	two := []*world{w, w.with(newServer(t, w.d, w.rec))}
	var mu sync.Mutex
	var answers []answered
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			r := rand.New(rand.NewPCG(uint64(g), 1933))
			at := two[g%2]
			for i := range 50 {
				scope := "s" + strconv.Itoa(r.IntN(3))
				word := words[r.IntN(len(words))]
				var method, sub string
				var body any
				method = http.MethodPost
				switch n := r.IntN(100); {
				case n < 50:
					text := word + " e " + words[r.IntN(len(words))]
					if n < 10 { // typed tokens, enough in all to pass the bound of the text entries
						text += " " + typed(g*100000+i*500+1, 150)
					}
					res := at.post(t, "/protect", obj{"scope": scope, "texts": []obj{{"text": text}}})
					var out protectOut
					if res.Status == http.StatusOK {
						res.JSON(t, &out)
						mu.Lock()
						answers = append(answers, answered{scope, text, out.Texts[0]})
						mu.Unlock()
					} else if code := res.Problem(); code != "scope_retired" && code != "scope_busy" {
						t.Errorf("seed %d call %d: protect %d %q", g, i, res.Status, code)
					}
					continue
				case n < 60:
					sub, body = "/people/register", obj{"scope": scope, "people": []obj{person("p-"+word, word+" Rossi")}}
				case n < 65:
					sub, body = "/people/remove", obj{"scope": scope, "people": []string{"p-" + word}}
				case n < 75:
					sub, body = "/erase", obj{"scope": scope, "values": []obj{{"text": word}}}
				case n < 78:
					sub, body = "/scopes/retire", obj{"scope": scope, "into": "s" + strconv.Itoa(r.IntN(3))}
				default:
					sub, body = "/restore", obj{"scope": scope, "texts": []string{"<NAME_1> <SURNAME_2>"}}
				}
				if status, code := at.status(t, method, sub, body); status >= 500 && code != "scope_busy" {
					t.Errorf("seed %d call %d: %s %d %q", g, i, sub, status, code)
				}
			}
		})
	}
	wg.Wait()
	if len(answers) == 0 {
		t.Fatal("no protect succeeded")
	}
	for i, a := range answers {
		got := w.restore(t, a.scope, a.got)
		// What is left as written is listed; with it put aside, the text is the given one.
		text := got.Texts[0]
		if text == a.given {
			continue
		}
		if len(got.Unknown) == 0 {
			t.Errorf("answer %d restores to another text with nothing listed", i)
			continue
		}
		parts := []string{text}
		for _, tok := range got.Unknown {
			var next []string
			for _, p := range parts {
				next = append(next, strings.Split(p, tok)...)
			}
			parts = next
		}
		rest := a.given
		for _, p := range parts {
			j := strings.Index(rest, p)
			if j < 0 {
				t.Errorf("answer %d restores a value that its text does not have", i)
				break
			}
			rest = rest[j+len(p):]
		}
	}
	for what, sql := range map[string]string{
		"a number names two things":  `SELECT count(*)::int FROM (SELECT 1 FROM pandokos.pseudonymization_entry GROUP BY tenant_id, scope_id, kind, label, number HAVING count(*) > 1) x`,
		"an index is there twice":    `SELECT count(*)::int FROM (SELECT 1 FROM pandokos.pseudonymization_entry GROUP BY tenant_id, scope_id, kind, lookup HAVING count(*) > 1) x`,
		"two people have one number": `SELECT count(*)::int FROM (SELECT 1 FROM pandokos.pseudonymization_person GROUP BY tenant_id, scope_id, number HAVING count(*) > 1) x`,
		"a counter is below a number": `SELECT count(*)::int FROM pandokos.pseudonymization_entry e WHERE NOT EXISTS (SELECT 1 FROM pandokos.pseudonymization_counter c
			WHERE c.tenant_id = e.tenant_id AND c.scope_id = e.scope_id AND c.series = CASE WHEN e.kind = 'other' THEN 'other:' || e.label ELSE e.kind END AND c.last >= e.number)`,
	} {
		if n := w.count(t, sql); n != 0 {
			t.Errorf("%s: %d times", what, n)
		}
	}
}

// holdLock locks the rows a statement selects until the function it returns is called.
func (w *world) holdLock(t testing.TB, sql string, args ...any) (commit func(), exec func(string, ...any)) {
	t.Helper()
	ctx := ctxFor(t)
	tx, err := w.d.Super(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
	return func() {
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
		}, func(q string, a ...any) {
			if _, err := tx.Exec(ctx, q, a...); err != nil {
				t.Fatal(err)
			}
		}
}

// T-1934: a held lock: 503 scope_busy with Retry-After within 2.5 s, nothing written; what takes no lock answers.
func TestHeldLock(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Giulia")
	mario := w.protected(t, "contact-1", "Mario.")
	before := w.api.SnapshotTenant(t, w.tid)
	commit, _ := w.holdLock(t, `SELECT 1 FROM pandokos.pseudonymization_scope WHERE tenant_id = $1::uuid FOR UPDATE`, w.tid)
	start := time.Now()
	r := w.post(t, "/protect", obj{"scope": "contact-1", "texts": []obj{{"text": "Giulia."}}})
	took := time.Since(start)
	refused(t, "a held lock", r, http.StatusServiceUnavailable, "scope_busy")
	if r.Header.Get("Retry-After") != "1" || took < 1500*time.Millisecond || took > 2500*time.Millisecond {
		t.Errorf("Retry-After %q after %s", r.Header.Get("Retry-After"), took)
	}
	// Before the calls below: a restoration is recorded in the audit log.
	if w.api.SnapshotTenant(t, w.tid) != before {
		t.Error("something was written")
	}
	if w.restored(t, "contact-1", mario) != "Mario." {
		t.Error("restore under a held lock")
	}
	w.must(t, "/check", obj{"scope": "contact-1", "texts": []string{mario}}, nil)
	if w.protected(t, "contact-1", "Mario.") != mario {
		t.Error("a protect with nothing new under a held lock")
	}
	commit()
}

// T-1935: the scope changes between the two phases of protect: everything but the recognizer's answer is computed
// again, and the answer is that of a call made after the change.
func TestChangeBetweenThePhases(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario Rossi", "Giulia")
	w.register(t, "contact-1", person("person-1", "Mario Rossi"))
	w.rec.once(func() {
		w.erase(t, "contact-1", obj{"people": []string{"person-1"}})
		w.register(t, "contact-1", person("person-2", "Giulia"))
	})
	asked := w.rec.count.Load()
	const text = "Mario Rossi e Giulia."
	got := w.protected(t, "contact-1", text)
	if n := w.rec.count.Load() - asked; n != 1 {
		t.Errorf("the recognizer had %d requests, want 1", n)
	}
	if after := w.protected(t, "contact-1", text); after != got {
		t.Errorf("the answer %q is not that of a call made after the change, %q", got, after)
	}
	if strings.Contains(got, "PERSON_") && strings.HasPrefix(got, "<PERSON_") {
		t.Errorf("the erased person is written: %q", got)
	}
	if w.restored(t, "contact-1", got) != text {
		t.Error("the answer does not restore")
	}
}

// T-1936: retire against erase with all, against the opposite retire and against a retire of a third scope into
// the first: no deadlock, one outcome, the set read again.
func TestRetireAgainstTheGroup(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.must(t, "/scopes/configure", obj{"scope": "probe"}, nil)
	before := w.deadlocks(t)
	type call struct {
		sub  string
		body obj
	}
	for name, rivals := range map[string]func(a, b, c string) call{
		"erase all":       func(a, _, _ string) call { return call{"/erase", obj{"scope": a, "all": true}} },
		"opposite retire": func(a, b, _ string) call { return call{"/scopes/retire", obj{"scope": b, "into": a}} },
		"a third retired": func(a, _, c string) call { return call{"/scopes/retire", obj{"scope": c, "into": a}} },
	} {
		for i := range 200 {
			p := strings.ReplaceAll(name, " ", "-") + "-" + strconv.Itoa(i)
			a, b, c := p+"-a", p+"-b", p+"-c"
			for _, s := range []string{a, b, c} {
				w.must(t, "/scopes/configure", obj{"scope": s}, nil)
			}
			rival := rivals(a, b, c)
			var wg sync.WaitGroup
			var first, second int
			var code, rivalCode string
			wg.Go(func() { first, code = w.status(t, "POST", "/scopes/retire", obj{"scope": a, "into": b}) })
			wg.Go(func() { second, rivalCode = w.status(t, "POST", rival.sub, rival.body) })
			wg.Wait()
			for _, got := range []struct {
				status int
				code   string
			}{{first, code}, {second, rivalCode}} {
				if got.status != 200 && got.code != "scope_retired" && got.code != "scope_busy" && got.code != "not_found" {
					t.Fatalf("%s, round %d: %d %q", name, i, got.status, got.code)
				}
			}
			if name == "opposite retire" && (first == 200) == (second == 200) {
				t.Fatalf("%s, round %d: statuses %d and %d, want one outcome", name, i, first, second)
			}
			// A chain is never longer than one.
			if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_scope s JOIN pandokos.pseudonymization_scope t
				ON t.tenant_id = s.tenant_id AND t.id = s.retired_into WHERE t.retired_into IS NOT NULL`); n != 0 {
				t.Fatalf("%s, round %d: a chain of two", name, i)
			}
		}
	}
	if n := w.deadlocks(t) - before; n != 0 {
		t.Errorf("%d deadlocks", n)
	}
}

// T-1937: erase of a person against register of the same, erase with all against protect; a protect whose scope is
// retired while it runs is scope_retired and writes nothing.
func TestEraseAgainstWrites(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Rossi", "Giulia")
	w.register(t, "contact-1", person("person-1", "Mario Rossi"))
	for i := range 40 {
		var wg sync.WaitGroup
		wg.Go(func() {
			if s, c := w.status(t, "POST", "/erase", obj{"scope": "contact-1", "people": []string{"person-1"}}); s != 200 && c != "scope_busy" {
				t.Errorf("round %d: erase %d %q", i, s, c)
			}
		})
		wg.Go(func() {
			if s, c := w.status(t, "POST", "/people/register", obj{"scope": "contact-1", "people": []obj{person("person-1", "Mario Rossi")}}); s != 200 && c != "scope_busy" {
				t.Errorf("round %d: register %d %q", i, s, c)
			}
		})
		wg.Go(func() {
			if s, c := w.status(t, "POST", "/erase", obj{"scope": "contact-2", "all": true}); s != 200 && c != "scope_busy" && c != "not_found" {
				t.Errorf("round %d: erase all %d %q", i, s, c)
			}
		})
		wg.Go(func() {
			if s, c := w.status(t, "POST", "/protect", obj{"scope": "contact-2", "texts": []obj{{"text": "Giulia."}}}); s != 200 && c != "scope_busy" {
				t.Errorf("round %d: protect %d %q", i, s, c)
			}
		})
		wg.Wait()
		// The person is whole or gone.
		if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_person p WHERE (SELECT count(*) FROM pandokos.pseudonymization_person_entry l
			WHERE l.tenant_id = p.tenant_id AND l.person_id = p.id AND l.form = 1) <> 2`); n != 0 {
			t.Fatalf("round %d: a person with a part of its name", i)
		}
	}

	w.protect(t, "from", "Mario.")
	w.protect(t, "into", "Mario.")
	var after string
	w.rec.once(func() {
		w.retire(t, "from", "into")
		after = w.api.SnapshotTenant(t, w.tid)
	})
	r := w.post(t, "/protect", obj{"scope": "from", "texts": []obj{{"text": "Ancora Giulia."}}})
	refused(t, "a scope retired while the call runs", r, http.StatusConflict, "scope_retired")
	if successor(r) != "into" {
		t.Errorf("successor %q", successor(r))
	}
	if w.api.SnapshotTenant(t, w.tid) != after {
		t.Error("the refused call wrote something")
	}
}

// T-1965: the retention job against a call that creates nothing: an entry deleted between the read and the answer
// makes the call compute again, so no answer holds a token that does not restore; an entry touched first survives.
func TestRetentionAgainstACall(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Giulia")
	mario := w.protected(t, "contact-1", "Mario.")
	w.protect(t, "contact-1", "Giulia.")
	// What the job does to the first entry, written by the test at the moment it needs.
	const forget = `DELETE FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid AND number = $2 AND kind = 'name'`
	lower := func(exec func(string, ...any), number int) {
		exec(forget, w.tid, number)
		exec(`UPDATE pandokos.pseudonymization_scope SET entries = entries - 1, version = version + 1 WHERE tenant_id = $1::uuid`, w.tid)
	}
	w.exec(t, agedDate)
	w.rec.once(func() {
		lower(func(q string, a ...any) { w.exec(t, q, a...) }, 1)
	})
	// A text not asked about before, since one asked before is answered from memory and nothing would run meanwhile.
	got := w.protected(t, "contact-1", "Ciao Mario.")
	if strings.Contains(got, strings.TrimSuffix(mario, ".")) {
		t.Error("the answer holds the token of the deleted entry")
	}
	if w.restored(t, "contact-1", got) != "Ciao Mario." {
		t.Error("the answer of the protect does not restore")
	}

	// Restore waits on the row it wants to touch; meanwhile the row goes.
	w.exec(t, agedDate)
	commit, exec := w.holdLock(t, `SELECT 1 FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid FOR UPDATE`, w.tid)
	var out restoreOut
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := w.post(t, "/restore", obj{"scope": "contact-1", "texts": []string{got}})
		if r.Status == http.StatusOK {
			r.JSON(t, &out)
		}
	}()
	testutil.Eventually(t, 10*time.Second, "restore waits for the row", func() bool {
		return w.count(t, `SELECT count(*)::int FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
	})
	lower(exec, 3)
	commit()
	<-done
	if out.Restored != 0 || len(out.Unknown) != 1 {
		t.Errorf("restore of an entry deleted while it ran: %d restored, %d unknown", out.Restored, len(out.Unknown))
	}

	// Touched first: the job keeps it.
	w.exec(t, agedDate)
	w.restore(t, "contact-1", w.protected(t, "contact-1", "Mario."))
	w.exec(t, `UPDATE pandokos.pseudonymization_settings SET unused_retention_days = 30 WHERE tenant_id = $1::uuid`, w.tid)
	start(t, retentionJob(t, w.d))
	eventually(t, 30*time.Second, "the entry not used is gone", func() bool {
		return w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry`) == 1
	})
}

// T-1975: the locks are taken in one order: creating scopes, erasing one whole and changing the settings at once;
// two calls that touch the same entries in opposite orders of their texts. No deadlock.
func TestOneOrderOfLocks(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	words := []string{"Mario", "Giulia", "Paola", "Carlo", "Elena"}
	w.rec.people(words...)
	w.protect(t, "shared", strings.Join(words, " e ")+".")
	before := w.deadlocks(t)
	forward := strings.Join(words, ", ")
	reverse := slices.Clone(words)
	slices.Reverse(reverse)
	backward := strings.Join(reverse, ", ")
	for i := range 200 {
		n := strconv.Itoa(i)
		w.exec(t, agedDate)
		var wg sync.WaitGroup
		for _, c := range []struct {
			method, sub string
			body        obj
		}{
			{"POST", "/protect", obj{"scope": "new-a-" + n, "texts": []obj{{"text": "Mario."}}}},
			{"POST", "/protect", obj{"scope": "new-b-" + n, "texts": []obj{{"text": "Giulia."}}}},
			{"POST", "/erase", obj{"scope": "new-a-" + strconv.Itoa(i-1), "all": true}},
			{"PATCH", "/settings", obj{"default_similar_words": i%2 == 0}},
			{"POST", "/protect", obj{"scope": "shared", "texts": []obj{{"text": forward}}}},
			{"POST", "/protect", obj{"scope": "shared", "texts": []obj{{"text": backward}}}},
		} {
			wg.Go(func() {
				if s, code := w.status(t, c.method, c.sub, c.body); s != 200 && code != "scope_busy" && code != "not_found" {
					t.Errorf("round %d: %s %d %q", i, c.sub, s, code)
				}
			})
		}
		wg.Wait()
		if t.Failed() {
			t.FailNow()
		}
	}
	if n := w.deadlocks(t) - before; n != 0 {
		t.Errorf("%d deadlocks", n)
	}
}
