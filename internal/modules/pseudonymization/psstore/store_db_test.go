package psstore

// The store against PostgreSQL, without the API: concurrency, the order of the locks, the moment of a read, the
// binding of a sealed value, the group of an erasure and the worker's part. Every value is invented here, and a
// failure prints positions and counts.

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	mrand "math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

type bed struct {
	t     testing.TB
	d     *dbtest.Database
	ring  *vault.Keyring
	lines *lockedBuffer
	ctx   context.Context
	super sync.Mutex // one connection
}

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func newBed(t testing.TB) *bed {
	t.Helper()
	d := dbtest.NewMigrated(t)
	ring, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, d), DB: d.Open(t, store.RoleAdmin)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	ctx = authz.WithPrincipal(ctx, authz.Principal{Kind: authz.KindPlatform, ID: "test", Name: "test"})
	return &bed{t: t, d: d, ring: ring, lines: &lockedBuffer{}, ctx: ctx}
}

// store is one instance of the administration role, with a pool of its own.
func (b *bed) store() *Store {
	return New(Options{DB: b.d.Open(b.t, store.RoleAdmin), Keys: b.ring,
		Logger: slog.New(slog.NewJSONHandler(b.lines, nil))})
}

func (b *bed) tenant(name string) tenant.ID { return b.d.SeedTenant(b.t, name) }

func (b *bed) count(sql string, args ...any) int { return b.d.Count(b.t, sql, args...) }

func (b *bed) exec(sql string, args ...any) {
	b.t.Helper()
	b.super.Lock()
	defer b.super.Unlock()
	if _, err := b.d.SharedSuper(b.t).Exec(b.ctx, sql, args...); err != nil {
		b.t.Fatalf("%v\n%s", err, sql)
	}
}

const letters = "abcdefghijklmnopqrstuvwxyz"

// word is an invented word, built at run time.
func word() string {
	r := make([]byte, 10)
	_, _ = rand.Read(r)
	for i := range r {
		r[i] = letters[int(r[i])%len(letters)]
	}
	return "Zq" + string(r)
}

const sep = " , "

func decode(t testing.TB, text string) jsontext.View {
	v, err := jsontext.Decode(text, true)
	if err != nil {
		t.Errorf("decode: %v", err)
	}
	return v
}

func nearNone(string) bool { return false }

// findings takes a text of parts parted by sep: a token-shaped part is one of the kind text, any other a name word.
func findings(v jsontext.View) (out []scope.Found) {
	at, run := 0, 0
	for _, part := range strings.Split(v.Text(), sep) {
		f := scope.Found{Start: at, End: at + len(part), Kind: scope.KindName, Written: part}
		if len(token.Scan(part, nearNone)) == 1 {
			f.Kind = scope.KindText
		} else {
			run++
			f.NameRun = run
		}
		out = append(out, f)
		at += len(part) + len(sep)
	}
	return out
}

// protect does what the handler of protect does with the store.
func protect(ctx context.Context, t testing.TB, s *Store, id tenant.ID, name, text string) (string, error) {
	view := decode(t, text)
	var repl [][]jsontext.Replacement
	compute := func(state *scope.State, _ Meta) (p scope.Plan, err error) {
		repl, p, _, err = state.Protect([]scope.Text{{View: view}}, [][]scope.Found{findings(view)})
		return p, err
	}
	for range 4 {
		state, meta, err := s.Read(ctx, id, name)
		if err != nil {
			return "", err
		}
		if err := meta.Retired(); err != nil {
			return "", err
		}
		p, err := compute(state, meta)
		if err != nil {
			return "", err
		}
		if empty(p) {
			err = s.TouchUsed(ctx, id, meta, p.Used)
			if errors.Is(err, ErrChanged) {
				continue
			}
		} else {
			_, _, err = s.Write(ctx, id, name, meta, true, compute, nil)
		}
		if err != nil {
			return "", err
		}
		return view.Rewrite(repl[0])
	}
	return "", ErrBusy
}

// restore does what the handler of restore does with the store.
func restore(ctx context.Context, t testing.TB, s *Store, id tenant.ID, name, text string) (string, error) {
	view := decode(t, text)
	views := []jsontext.View{view}
	refs, _ := scope.Refs(views, nearNone)
	_, shown, err := s.Restore(ctx, id, name, refs, func(_ Meta, held map[scope.Ref]scope.Shown) ([]scope.Ref, func(context.Context, store.Tx) error) {
		var used []scope.Ref
		for ref := range held {
			used = append(used, ref)
		}
		return used, nil
	})
	if err != nil {
		return "", err
	}
	repl, _ := scope.Restore(views, shown, nearNone)
	return view.Rewrite(repl[0])
}

func (b *bed) protect(s *Store, id tenant.ID, name string, words ...string) string {
	b.t.Helper()
	out, err := protect(b.ctx, b.t, s, id, name, strings.Join(words, sep))
	if err != nil {
		b.t.Fatalf("protect: %v", err)
	}
	return out
}

func (b *bed) restore(s *Store, id tenant.ID, name, text string) string {
	b.t.Helper()
	out, err := restore(b.ctx, b.t, s, id, name, text)
	if err != nil {
		b.t.Fatalf("restore: %v", err)
	}
	return out
}

// sameOrLeft compares a restored text with the original: every part is the original one, or the token that was
// written for it, never another value.
func sameOrLeft(t testing.TB, original, protected, restored string) {
	o, p, r := strings.Split(original, sep), strings.Split(protected, sep), strings.Split(restored, sep)
	if len(o) != len(p) || len(o) != len(r) {
		t.Errorf("%d parts protected and %d restored for %d", len(p), len(r), len(o))
		return
	}
	for i := range o {
		if p[i] == o[i] {
			t.Errorf("part %d was not protected", i)
		}
		if r[i] != o[i] && r[i] != p[i] {
			t.Errorf("part %d restored to another value", i)
		}
	}
}

func register(ctx context.Context, s *Store, id tenant.ID, name string, p scope.Person) (scope.RegisterReport, error) {
	_, meta, err := s.Read(ctx, id, name)
	if err != nil {
		return scope.RegisterReport{}, err
	}
	var rep scope.RegisterReport
	_, _, err = s.Write(ctx, id, name, meta, true, func(state *scope.State, _ Meta) (plan scope.Plan, err error) {
		plan, rep, err = state.Register([]scope.Person{p})
		return plan, err
	}, nil)
	return rep, err
}

// erase does what the handler of erase does: each scope of the group for a value, or the whole.
func erase(ctx context.Context, s *Store, id tenant.ID, name string, sel scope.Selector) error {
	return s.Group(ctx, id, []string{name}, sel.All, func(ctx context.Context, g *Group) error {
		if sel.All {
			_, err := g.EraseAll(ctx)
			return err
		}
		for _, m := range g.Members() {
			state, err := g.State(ctx, m.ID)
			if err != nil {
				return err
			}
			p, _, err := state.Erase(sel)
			if err != nil {
				return err
			}
			if err := g.Apply(ctx, m.ID, p); err != nil {
				return err
			}
		}
		return nil
	})
}

func retire(ctx context.Context, s *Store, id tenant.ID, from, into string) error {
	return s.Group(ctx, id, []string{from, into}, false, func(ctx context.Context, g *Group) error {
		_, err := g.Retire(ctx)
		return err
	})
}

// invariants are what the tables of a tenant hold true whatever ran.
func (b *bed) invariants() {
	b.t.Helper()
	for what, sql := range map[string]string{
		"a count of entries that is not that of the rows": `SELECT count(*)::int FROM pandokos.pseudonymization_scope s WHERE s.entries <>
			(SELECT count(*) FROM pandokos.pseudonymization_entry e WHERE e.tenant_id = s.tenant_id AND e.scope_id = s.id)`,
		"a count of people that is not that of the rows": `SELECT count(*)::int FROM pandokos.pseudonymization_scope s WHERE s.people <>
			(SELECT count(*) FROM pandokos.pseudonymization_person p WHERE p.tenant_id = s.tenant_id AND p.scope_id = s.id)`,
		"a number above its counter": `SELECT count(*)::int FROM pandokos.pseudonymization_entry e WHERE e.number > coalesce(
			(SELECT c.last FROM pandokos.pseudonymization_counter c WHERE c.tenant_id = e.tenant_id AND c.scope_id = e.scope_id
			AND c.series = CASE WHEN e.kind = 'other' THEN 'other:' || e.label ELSE e.kind END), 0)`,
		"two scopes with one clear name": `SELECT count(*)::int FROM (SELECT 1 FROM pandokos.pseudonymization_scope
			WHERE name IS NOT NULL GROUP BY tenant_id, name HAVING count(*) > 1) x`,
		"a chain of retired scopes": `SELECT count(*)::int FROM pandokos.pseudonymization_scope a JOIN pandokos.pseudonymization_scope b
			ON b.tenant_id = a.tenant_id AND b.id = a.retired_into WHERE b.retired_into IS NOT NULL`,
		"a count of scopes that is not that of the rows": `SELECT count(*)::int FROM pandokos.pseudonymization_settings t WHERE t.scopes <>
			(SELECT count(*) FROM pandokos.pseudonymization_scope s WHERE s.tenant_id = t.tenant_id)`,
	} {
		if n := b.count(sql); n != 0 {
			b.t.Errorf("%s: %d", what, n)
		}
	}
}

func allowed(err error) bool {
	var retired *RetiredError
	if store.SQLState(err) == "40P01" { // a deadlock is a lock taken out of order
		return false
	}
	return err == nil || errors.Is(err, ErrBusy) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidState) || errors.As(err, &retired)
}

// T-1933: eight callers on two instances, random calls on three scopes: no answer ever restores to another value.
func TestConcurrentCalls(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	stores := []*Store{b.store(), b.store()}
	worker := New(Options{DB: b.d.Open(t, store.RoleWorker)})
	tid := b.tenant("concurrent")
	scopes := []string{"contact-1", "contact-2", "contact-3"}
	words := []string{word(), word(), word(), word(), word(), word()}
	type answer struct{ scope, original, protected string }
	var (
		mu      sync.Mutex
		answers []answer
		calls   atomic.Int64
		busy    atomic.Int64
		wg      sync.WaitGroup
		kinds   [8]atomic.Int64
	)
	for g := range 8 {
		wg.Go(func() {
			rng := mrand.New(mrand.NewPCG(1, uint64(g)))
			s := stores[g%2]
			for calls.Add(1) <= 600 {
				name, other := scopes[rng.IntN(3)], scopes[rng.IntN(3)]
				pick := func() string { return words[rng.IntN(len(words))] }
				var err error
				kind := rng.IntN(20)
				switch {
				case kind < 8:
					parts := []string{pick(), pick()}
					if rng.IntN(3) == 0 {
						parts = append(parts, "<NAME_"+strconv.Itoa(1+rng.IntN(20))+">")
					}
					original := strings.Join(parts, sep)
					var out string
					if out, err = protect(b.ctx, t, s, tid, name, original); err == nil {
						mu.Lock()
						answers = append(answers, answer{name, original, out})
						mu.Unlock()
						kinds[0].Add(1)
					}
				case kind < 12:
					mu.Lock()
					var a answer
					if len(answers) > 0 {
						a = answers[rng.IntN(len(answers))]
					}
					mu.Unlock()
					if a.scope == "" {
						continue
					}
					var out string
					if out, err = restore(b.ctx, t, s, tid, a.scope, a.protected); err == nil {
						sameOrLeft(t, a.original, a.protected, out)
						kinds[1].Add(1)
					}
				case kind < 14:
					_, err = register(b.ctx, s, tid, name, scope.Person{ID: "p" + strconv.Itoa(rng.IntN(3)),
						Names: []scope.Name{{Text: pick() + " " + pick()}}})
				case kind < 15:
					_, meta, rerr := s.Read(b.ctx, tid, name)
					if err = rerr; err == nil && meta.Exists {
						_, _, err = s.Write(b.ctx, tid, name, meta, false, func(st *scope.State, _ Meta) (scope.Plan, error) {
							p, _ := st.Remove([]string{"p" + strconv.Itoa(rng.IntN(3))})
							return p, nil
						}, nil)
					}
				case kind < 16:
					err = erase(b.ctx, s, tid, name, scope.Selector{Values: []scope.Value{{Text: pick()}}})
				case kind < 17:
					err = erase(b.ctx, s, tid, name, scope.Selector{All: true})
				case kind < 19:
					err = retire(b.ctx, s, tid, name, other)
				default:
					// One scope at a time and in the order of id, as every statement of the module: one statement over
					// all the scopes deadlocks with a call that holds one of them and waits for another.
					for _, n := range scopes {
						b.exec(`WITH aged AS MATERIALIZED (SELECT e.id FROM pandokos.pseudonymization_entry e
  JOIN pandokos.pseudonymization_scope s ON s.id = e.scope_id
 WHERE s.name = $1 AND e.number % 3 = 0 ORDER BY e.id FOR UPDATE OF e)
UPDATE pandokos.pseudonymization_entry e SET last_used_on = CURRENT_DATE - 100 FROM aged WHERE e.id = aged.id`, n)
					}
					var ids []string
					if ids, err = worker.UnusedScopes(b.ctx, tid, 30); err == nil {
						for _, id := range ids {
							if _, err = worker.Expire(b.ctx, tid, id, 30); !allowed(err) {
								break
							}
						}
					}
				}
				if errors.Is(err, ErrBusy) {
					t.Logf("busy: kind %d state %q", kind, store.SQLState(err))
					busy.Add(1)
				}
				if !allowed(err) {
					t.Errorf("call of kind %d: %v", kind, err)
				}
			}
		})
	}
	wg.Wait()
	for _, a := range answers {
		out, err := restore(b.ctx, t, stores[0], tid, a.scope, a.protected)
		if err != nil {
			t.Fatalf("restore after: %v", err)
		}
		sameOrLeft(t, a.original, a.protected, out)
	}
	b.invariants()
	if strings.Contains(b.lines.String(), "pseudonymization write repeated") {
		t.Error("a unique constraint fired twice")
	}
	t.Logf("%d protected, %d restored, %d busy", kinds[0].Load(), kinds[1].Load(), busy.Load())
}

// Retire against erase with all, against the opposite retire and against a retire of a third scope into the first,
// and creations beside an erasure and a change of the settings: no deadlock and one outcome.
func TestLocksInOneOrder(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s1, s2 := b.store(), b.store()
	tid := b.tenant("order")
	x := word()
	for i := range 40 {
		a, c, d := "a"+strconv.Itoa(i), "b"+strconv.Itoa(i), "c"+strconv.Itoa(i)
		for _, n := range []string{a, c, d} {
			b.protect(s1, tid, n, x)
		}
		var wg sync.WaitGroup
		run := func(fn func() error) {
			wg.Go(func() {
				if err := fn(); !allowed(err) {
					t.Errorf("round %d: %v", i, err)
				}
			})
		}
		switch i % 4 {
		case 0:
			run(func() error { return retire(b.ctx, s1, tid, a, c) })
			run(func() error { return erase(b.ctx, s2, tid, c, scope.Selector{All: true}) })
		case 1:
			run(func() error { return retire(b.ctx, s1, tid, a, c) })
			run(func() error { return retire(b.ctx, s2, tid, c, a) })
		case 2:
			run(func() error { return retire(b.ctx, s1, tid, a, c) })
			run(func() error { return retire(b.ctx, s2, tid, d, a) })
		case 3:
			run(func() error { return erase(b.ctx, s1, tid, a, scope.Selector{All: true}) })
			run(func() error { _, err := protect(b.ctx, t, s2, tid, "n"+a, x); return err })
			run(func() error { _, err := protect(b.ctx, t, s1, tid, a, x+sep+word()); return err })
			run(func() error {
				days := 10 + i
				_, err := s2.UpdateSettings(b.ctx, tid, SettingsChange{SetRetention: true, UnusedRetentionDays: &days}, nil)
				return err
			})
		}
		wg.Wait()
	}
	b.invariants()
	if n := b.count(`SELECT deadlocks::int FROM pg_stat_database WHERE datname = current_database()`); n != 0 {
		t.Errorf("%d deadlocks", n)
	}
}

// Two writes that both planned the same new word: with the lock of the scope bypassed, the unique constraint and
// the second run give one token; a second violation is busy, with one line.
func TestUniqueConstraintIsTheLastDefence(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	s.noLock = true
	tid := b.tenant("unique")
	b.protect(s, tid, "contact-1", word())
	w := word()
	var ready sync.WaitGroup
	ready.Add(2)
	var wg sync.WaitGroup
	out := make([]string, 2)
	for i := range out {
		wg.Go(func() {
			var once sync.Once
			var repl [][]jsontext.Replacement
			view := decode(t, w)
			_, meta, err := s.Read(b.ctx, tid, "contact-1")
			if err != nil {
				t.Error(err)
			}
			_, _, err = s.Write(b.ctx, tid, "contact-1", meta, true, func(st *scope.State, _ Meta) (p scope.Plan, err error) {
				repl, p, _, err = st.Protect([]scope.Text{{View: view}}, [][]scope.Found{findings(view)})
				once.Do(func() { ready.Done(); ready.Wait() })
				return p, err
			}, nil)
			if err != nil {
				t.Errorf("write %d: %v", i, err)
				return
			}
			out[i], _ = view.Rewrite(repl[0])
		})
	}
	wg.Wait()
	if out[0] == "" || out[0] != out[1] {
		t.Error("two writes of one word gave two answers")
	}
	b.invariants()

	b.exec(`CREATE FUNCTION public.refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		RAISE unique_violation USING CONSTRAINT = 'pseudonymization_entry_lookup_key'; END $$`)
	b.exec(`CREATE TRIGGER refuse BEFORE INSERT ON pandokos.pseudonymization_entry FOR EACH ROW EXECUTE FUNCTION public.refuse()`)
	if _, err := protect(b.ctx, t, s, tid, "contact-2", word()); !errors.Is(err, ErrBusy) {
		t.Errorf("a second violation: %v", err)
	}
	if n := strings.Count(b.lines.String(), "pseudonymization write repeated"); n != 1 {
		t.Errorf("%d lines", n)
	}
	if n := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_scope`); n != 1 {
		t.Errorf("%d scopes: the refused write left one", n)
	}
}

// A held lock: busy within its time, nothing written; restore and a protect with nothing new answer meanwhile.
func TestHeldLock(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	tid := b.tenant("held")
	w := word()
	out := b.protect(s, tid, "contact-1", w)
	tx, err := b.d.Super(t).Begin(b.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(b.ctx, `SELECT 1 FROM pandokos.pseudonymization_scope FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := protect(b.ctx, t, s, tid, "contact-1", word()); !errors.Is(err, ErrBusy) {
		t.Errorf("a write on a held scope: %v", err)
	}
	if d := time.Since(start); d > 2500*time.Millisecond {
		t.Errorf("it waited %v", d)
	}
	if b.restore(s, tid, "contact-1", out) != w || b.protect(s, tid, "contact-1", w) != out {
		t.Error("a read waits for the lock or answers something else")
	}
}

// A read without the lock is of one moment: a write between its statements repeats it, three tries in all.
func TestReadOfOneMoment(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	tid := b.tenant("moment")
	b.protect(s, tid, "contact-1", word())
	var reads, writes int
	s.afterRows = func() {
		if reads++; reads <= writes {
			b.exec(`UPDATE pandokos.pseudonymization_scope SET version = version + 1`)
		}
	}
	for _, c := range []struct{ writes, reads int }{{1, 2}, {2, 3}, {100, 3}} {
		reads, writes = 0, c.writes
		_, _, err := s.Read(b.ctx, tid, "contact-1")
		if reads != c.reads || (c.writes < tries) != (err == nil) || err != nil && !errors.Is(err, ErrBusy) {
			t.Errorf("%d writes: %d reads, %v", c.writes, reads, err)
		}
	}
}

// A scope that changes at every try of a read is written without what a read gives: the plan is computed under the
// lock, on what the scope holds, and a plan with nothing new writes nothing.
func TestWriteWithoutARead(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	tid := b.tenant("unread")
	w := word()
	out := b.protect(s, tid, "contact-1", w)
	s.afterRows = func() { b.exec(`UPDATE pandokos.pseudonymization_scope SET version = version + 1`) }
	if _, _, err := s.Read(b.ctx, tid, "contact-1"); !errors.Is(err, ErrBusy) {
		t.Fatalf("the read of a scope that keeps changing: %v", err)
	}
	for _, c := range []struct {
		text string
		made int
	}{{w, 0}, {w + sep + word(), 1}} {
		view := decode(t, c.text)
		var repl [][]jsontext.Replacement
		p, meta, err := s.Write(b.ctx, tid, "contact-1", Meta{}, true, func(state *scope.State, _ Meta) (p scope.Plan, err error) {
			repl, p, _, err = state.Protect([]scope.Text{{View: view}}, [][]scope.Found{findings(view)})
			return p, err
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := view.Rewrite(repl[0])
		if err != nil || !strings.HasPrefix(got, out) || len(p.Entries) != c.made || meta.ID == "" {
			t.Errorf("%d new values: %d made, the token of the scope kept: %t, %v", c.made, len(p.Entries), strings.HasPrefix(got, out), err)
		}
	}
}

// An entry deleted between the read and the touch: a protect with nothing new is told, a restore starts again.
func TestDeletedBeforeTheTouch(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	tid := b.tenant("touch")
	w := word()
	out := b.protect(s, tid, "contact-1", w)
	b.exec(`UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 100`)
	state, meta, err := s.Read(b.ctx, tid, "contact-1")
	if err != nil {
		t.Fatal(err)
	}
	view := decode(t, w)
	_, plan, _, err := state.Protect([]scope.Text{{View: view}}, [][]scope.Found{findings(view)})
	if err != nil {
		t.Fatal(err)
	}
	refs, _ := scope.Refs([]jsontext.View{decode(t, out)}, nearNone)
	asked := 0
	_, shown, err := s.Restore(b.ctx, tid, "contact-1", refs, func(_ Meta, held map[scope.Ref]scope.Shown) ([]scope.Ref, func(context.Context, store.Tx) error) {
		if asked++; asked == 1 {
			b.exec(`DELETE FROM pandokos.pseudonymization_entry`)
		}
		var used []scope.Ref
		for ref := range held {
			used = append(used, ref, ref)
		}
		return used, nil
	})
	if err != nil || asked != 2 || len(shown) != 0 {
		t.Errorf("restore: %v, %d tries, %d values", err, asked, len(shown))
	}
	if err := s.TouchUsed(b.ctx, tid, meta, plan.Used); !errors.Is(err, ErrChanged) {
		t.Errorf("touch of a deleted entry: %v", err)
	}
}

// A sealed value opens only in its row, and a token of one scope or tenant names nothing in another.
func TestBoundToItsRowScopeAndTenant(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	one, two := b.tenant("one"), b.tenant("two")
	x, y := word(), word()
	out := b.protect(s, one, "contact-1", x, y)
	b.protect(s, one, "contact-2", word())
	b.protect(s, two, "contact-1", word())
	first := strings.Split(out, sep)[1]
	for what, at := range map[string]struct {
		t     tenant.ID
		scope string
	}{"another scope": {one, "contact-2"}, "another tenant": {two, "contact-1"}} {
		if got := b.restore(s, at.t, at.scope, first); got != first {
			t.Errorf("%s restores the second token of the first", what)
		}
	}
	entry := `FROM pandokos.pseudonymization_entry e JOIN pandokos.pseudonymization_scope s ON s.id = e.scope_id
		WHERE s.tenant_id = '` + one.String() + `' AND s.name = 'contact-1' AND e.number = `
	// The sealed value of another tenant's entry does not open here.
	b.exec(`UPDATE pandokos.pseudonymization_entry SET sealed = (SELECT sealed FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid LIMIT 1)
		WHERE id = (SELECT e.id `+entry+`1)`, two.String())
	if _, err := restore(b.ctx, t, s, one, "contact-1", out); !errors.Is(err, ErrIntegrity) {
		t.Errorf("another tenant's value: %v", err)
	}
	// A number given to another entry is seen at the opening.
	out2 := b.protect(s, one, "contact-3", x, y)
	b.exec(`UPDATE pandokos.pseudonymization_entry e SET number = 3 - e.number + 100 FROM pandokos.pseudonymization_scope s
		WHERE s.id = e.scope_id AND s.name = 'contact-3'`)
	b.exec(`UPDATE pandokos.pseudonymization_entry e SET number = e.number - 100 FROM pandokos.pseudonymization_scope s
		WHERE s.id = e.scope_id AND s.name = 'contact-3'`)
	if _, err := restore(b.ctx, t, s, one, "contact-3", out2); !errors.Is(err, ErrIntegrity) {
		t.Errorf("swapped numbers: %v", err)
	}
	if _, _, err := s.Read(b.ctx, one, "contact-3"); !errors.Is(err, ErrIntegrity) {
		t.Errorf("read of swapped numbers: %v", err)
	}
	log := b.lines.String()
	if !strings.Contains(log, `"cause":"authentication"`) || !strings.Contains(log, `"cause":"binding"`) {
		t.Error("the causes are not logged")
	}
	if strings.Contains(log, x) || strings.Contains(log, y) {
		t.Error("a value is in the log")
	}
}

// insertV07 adds to a scope an entry as v0.7 wrote it: the first form of the sealed value, and the index made with
// the message of v0.7 over the key v0.7 computed.
func (b *bed) insertV07(s *Store, tid tenant.ID, name string, ref scope.Ref, key, shown string) {
	b.t.Helper()
	var scopeID queries.UUID
	if err := b.d.SharedSuper(b.t).QueryRow(b.ctx, `SELECT id FROM pandokos.pseudonymization_scope WHERE tenant_id = $1::uuid AND name = $2`,
		tid.String(), name).Scan(&scopeID); err != nil {
		b.t.Fatal(err)
	}
	// The head of a plaintext and the message of the index, written out.
	number := strconv.Itoa(ref.Number)
	plain := "\x01" + string(ref.Kind) + "\x00\x00" + number + "\x00--\x00" + shown
	message := "\x01" + string(scopeID.Bytes[:]) + string(ref.Kind) + "\x00\x00--\x00" + key
	id := uuidOf("00000000-0000-4000-8000-" + strconv.Itoa(100000000000+ref.Number))
	err := s.db.WithTenant(b.ctx, tid, func(ctx context.Context, tx store.Tx) error {
		batch, err := s.seal(ctx, tx, tid, []vault.Value{{RecordID: id.String(), Plaintext: []byte(plain), Index: []byte(message)}})
		if err != nil {
			return err
		}
		q := queries.New(tx)
		role := ""
		if ref.Kind == scope.KindName {
			role = "given"
		}
		return q.InsertEntries(ctx, queries.InsertEntriesParams{TenantID: uuidOf(tid.String()), ScopeID: scopeID,
			ID: []queries.UUID{id}, Kind: []string{string(ref.Kind)}, Label: []string{""}, Number: []int32{int32(ref.Number)}, //nolint:gosec // small
			Role: []string{role}, AsNumber: []bool{false}, Part: []bool{false}, KeyVersion: batch.KeyVersion,
			Lookup: [][]byte{batch.Values[0].Fingerprint}, Sealed: [][]byte{batch.Values[0].Sealed}})
	})
	if err != nil {
		b.t.Fatal(err)
	}
	b.exec(`UPDATE pandokos.pseudonymization_scope SET entries = entries + 1, version = version + 1 WHERE id = $1`, scopeID)
	b.exec(`INSERT INTO pandokos.pseudonymization_counter (tenant_id, scope_id, series, last) VALUES ($1::uuid, $2, $3, $4)
		ON CONFLICT (tenant_id, scope_id, series) DO UPDATE SET last = greatest(pseudonymization_counter.last, excluded.last)`,
		tid.String(), scopeID, string(ref.Kind), ref.Number)
}

// value protects a text that is one value of a kind, found by the recognizer with no canonical form.
func (b *bed) value(s *Store, tid tenant.ID, name string, kind scope.Kind, text string) string {
	b.t.Helper()
	view := decode(b.t, text)
	var repl [][]jsontext.Replacement
	_, meta, err := s.Read(b.ctx, tid, name)
	if err != nil {
		b.t.Fatalf("read: %v", err)
	}
	_, _, err = s.Write(b.ctx, tid, name, meta, true, func(st *scope.State, _ Meta) (p scope.Plan, err error) {
		repl, p, _, err = st.Protect([]scope.Text{{View: view}}, [][]scope.Found{{{Start: 0, End: len(text), Kind: kind, Written: text}}})
		return p, err
	}, nil)
	if err != nil {
		b.t.Fatalf("write: %v", err)
	}
	out, err := view.Rewrite(repl[0])
	if err != nil {
		b.t.Fatalf("rewrite: %v", err)
	}
	return out
}

// TestT2794 is T-2794: a scope of v0.7 holds a phone under the key v0.7 computed. A new text whose key is that one is stored
// beside it and not refused by the index, the stored value is found in its writing, and two calls at once that store
// one value give one row.
func TestT2794(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	tid := b.tenant("v07")
	b.protect(s, tid, "contact-1", word())
	// The key of v0.7 dropped the Italian prefix; an entry of a kind with a canonical form now has another.
	const stored, national = "+39 342 000 1234", "342 000 1234"
	b.insertV07(s, tid, "contact-1", scope.Ref{Kind: scope.KindPhone, Number: 1}, "3420001234", stored)

	again := b.value(s, tid, "contact-1", scope.KindPhone, "+39.342.000.1234")
	if again != "<PHONE_1>" {
		t.Errorf("the stored value in another writing: %s", again)
	}
	other := b.value(s, tid, "contact-1", scope.KindPhone, national)
	if other != "<PHONE_2>" {
		t.Errorf("a text with the key of v0.7: %s", other)
	}
	if got := b.restore(s, tid, "contact-1", again+" "+other); got != stored+" "+national {
		t.Errorf("restored %q", got)
	}
	if err := erase(b.ctx, s, tid, "contact-1", scope.Selector{Values: []scope.Value{{Text: stored}, {Text: national}}}); err != nil {
		t.Fatal(err)
	}
	if n := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE kind = 'phone'`); n != 0 {
		t.Errorf("%d phones after the erasure", n)
	}

	s.noLock = true
	var wg sync.WaitGroup
	var ready sync.WaitGroup
	ready.Add(2)
	w := word()
	for range 2 {
		wg.Go(func() {
			var once sync.Once
			view := decode(t, w)
			_, meta, err := s.Read(b.ctx, tid, "contact-1")
			if err != nil {
				t.Error(err)
			}
			if _, _, err = s.Write(b.ctx, tid, "contact-1", meta, true, func(st *scope.State, _ Meta) (p scope.Plan, err error) {
				_, p, _, err = st.Protect([]scope.Text{{View: view}}, [][]scope.Found{findings(view)})
				once.Do(func() { ready.Done(); ready.Wait() })
				return p, err
			}, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE kind = 'name'`); n != 2 {
		t.Errorf("%d name words, want 2", n)
	}
}

// A value whose text to restore gives another key is found again after it is read back, and erased by value.
func TestKeyOfIdentitySurvivesTheSeal(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	tid := b.tenant("keys")
	p := scope.Person{ID: "p1", Others: []scope.Value{{Label: "BADGE", Text: "ab  12"}}, Emails: []string{"a  b@example.test"},
		Names: []scope.Name{{Given: "\u0131zqx", Family: "\u03c2qz"}}}
	first, err := register(b.ctx, s, tid, "contact-1", p)
	if err != nil {
		t.Fatal(err)
	}
	again, err := register(b.ctx, s, tid, "contact-1", p)
	if err != nil || again.EntriesCreated != 0 || first.EntriesCreated != 4 {
		t.Fatalf("%d entries, then %d: %v", first.EntriesCreated, again.EntriesCreated, err)
	}
	if err := erase(b.ctx, s, tid, "contact-1", scope.Selector{Values: []scope.Value{{Text: "ab  12"}, {Text: "a  b@example.test"}, {Text: "\u0131zqx"}}}); err != nil {
		t.Fatal(err)
	}
	if n := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_entry`); n != 1 {
		t.Errorf("%d entries after the erasure by value, want 1", n)
	}
}

// The bound on text entries: the oldest give way, never one the call uses, and every token of the answer restores.
func TestBoundOnTextEntries(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	tid := b.tenant("bound")
	typed := func(from, n int) (out []string) {
		for i := range n {
			out = append(out, "<NAME_"+strconv.Itoa(from+i)+">")
		}
		return out
	}
	b.protect(s, tid, "c", typed(1000, 500)...)
	b.exec(`UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 100`)
	b.protect(s, tid, "c", typed(2000, 500)...)
	words := append(typed(1000, 400), typed(3000, 100)...)
	out := b.protect(s, tid, "c", words...)
	if b.restore(s, tid, "c", out) != strings.Join(words, sep) {
		t.Error("a token of the answer does not restore")
	}
	if n := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_entry`); n != 1000 {
		t.Errorf("%d text entries", n)
	}
	b.invariants()
}

// Erasure over a group, the fingerprint in place of a name, and numbers that go on.
func TestEraseOverAGroup(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	tid := b.tenant("group")
	old, into := "c-"+word(), "c-"+word()
	x := word()
	a := b.protect(s, tid, old, x)
	b.protect(s, tid, into, x, word())
	if err := retire(b.ctx, s, tid, old, into); err != nil {
		t.Fatal(err)
	}
	var retired *RetiredError
	if _, err := protect(b.ctx, t, s, tid, old, word()); !errors.As(err, &retired) || retired.Successor != into {
		t.Fatalf("a protect under the retired name: %T", err)
	}
	if err := erase(b.ctx, s, tid, old, scope.Selector{All: true}); err != nil {
		t.Fatal(err)
	}
	if n := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_entry`); n != 2 {
		t.Errorf("after all under the retired name: %d entries, want the successor's 2", n)
	}
	if b.restore(s, tid, old, a) != a {
		t.Error("an erased token restores")
	}
	if _, err := protect(b.ctx, t, s, tid, old, x); !errors.As(err, &retired) {
		t.Errorf("an erased retired scope is still retired: %v", err)
	}
	if err := erase(b.ctx, s, tid, into, scope.Selector{All: true}); err != nil {
		t.Fatal(err)
	}
	if n := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_scope WHERE name IS NULL AND retired_into IS NULL`); n != 2 {
		t.Errorf("%d erased scopes apart, want 2", n)
	}
	for _, n := range []string{old, into} {
		if c := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_scope WHERE name = $1`, n); c != 0 {
			t.Error("a clear name of an erased scope remains")
		}
		meta, err := s.Describe(b.ctx, tid, n)
		if err != nil || meta.Name != nil || meta.ErasedAt == nil {
			t.Errorf("describe of an erased name: %v", err)
		}
	}
	if got := b.protect(s, tid, into, word()); got != "<NAME_3>" && got != "<SURNAME_3>" {
		t.Errorf("the numbers do not go on: %q", got)
	}
	b.invariants()
}

// The worker: no sealed value, the retention with what a deleted entry takes, and the erasure of a tenant.
func TestWorker(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	worker := New(Options{DB: b.d.Open(t, store.RoleWorker), Keys: b.ring})
	tid, other := b.tenant("worker"), b.tenant("stays")
	first, last := word(), word()
	for _, id := range []tenant.ID{tid, other} {
		if _, err := register(b.ctx, s, id, "contact-1", scope.Person{ID: "p1", Names: []scope.Name{{Given: first, Family: last}},
			Phones: []string{"333 000 0000"}, Emails: []string{"nobody@example.test"}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := worker.Read(b.ctx, tid, "contact-1"); err == nil || store.SQLState(err) != "42501" {
		t.Errorf("the worker reads sealed values: %v", store.SQLState(err))
	}
	b.exec(`UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 100 WHERE tenant_id = $1::uuid
		AND (kind = 'phone' OR kind = 'name' AND number = (SELECT min(number) FROM pandokos.pseudonymization_entry WHERE kind = 'name' AND tenant_id = $1::uuid))`, tid.String())
	ids, err := worker.UnusedScopes(b.ctx, tid, 30)
	if err != nil || len(ids) != 1 {
		t.Fatalf("%d scopes with unused entries: %v", len(ids), err)
	}
	n, err := worker.Expire(b.ctx, tid, ids[0], 30)
	if err != nil || n != 2 {
		t.Fatalf("expired %d: %v", n, err)
	}
	links := func(where string) int {
		return b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_person_entry WHERE tenant_id = $1::uuid AND `+where, tid.String())
	}
	if links("form = 0") != 2 || links("form > 0") != 0 {
		t.Errorf("%d values and %d words of names, want the e-mail and the word left", links("form = 0"), links("form > 0"))
	}
	b.invariants()

	for left := int64(1); left > 0; {
		if err := worker.db.WithTenant(b.ctx, tid, func(ctx context.Context, tx store.Tx) (err error) {
			left, err = EraseTenant(ctx, tx, 2)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if n := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid`, tid.String()); n != 0 {
		t.Errorf("%d entries left", n)
	}
	if n := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid`, other.String()); n != 4 {
		t.Errorf("another tenant has %d entries, want 4", n)
	}
}

// The check of a move opens every entry and fails on one that is not of its row.
func TestCheckOfAMove(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	tid := b.tenant("move")
	b.protect(s, tid, "contact-1", word(), word())
	if n := b.count(`SELECT count(*)::int FROM information_schema.columns WHERE table_schema = 'pandokos'
		AND table_name = 'pseudonymization_entry' AND column_name = ($1::text[])[ordinal_position]`, EntryColumns); n != len(EntryColumns) {
		t.Errorf("%d columns of %d in their place", n, len(EntryColumns))
	}
	super := b.d.Super(t)
	var wrapped []byte
	var kekVersion string
	if err := super.QueryRow(b.ctx, `SELECT kek_version, wrapped_key FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`,
		tid.String()).Scan(&kekVersion, &wrapped); err != nil {
		t.Fatal(err)
	}
	open := func(d vault.Domain, _ string) (dk *vault.DataKey, err error) {
		err = b.d.Open(t, store.RoleAdmin).WithTenant(b.ctx, tid, func(ctx context.Context, tx store.Tx) error {
			raw, err := b.ring.UnwrapDataKey(ctx, tx, tid, 1, kekVersion, wrapped)
			if err != nil {
				return err
			}
			dk, err = vault.NewDataKey(raw, d, tid, 1)
			return err
		})
		return dk, err
	}
	check := func() (int, error) {
		dir := t.TempDir()
		path := filepath.Join(dir, filepath.FromSlash(move.TenantTablePath(tid.String(), "pseudonymization_entry")))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(path) //nolint:gosec // a file of the test
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if _, err := super.PgConn().CopyTo(b.ctx, io.Writer(f), "COPY pandokos.pseudonymization_entry TO STDOUT"); err != nil {
			t.Fatal(err)
		}
		return CheckSecrets(dir, tid.String(), open)
	}
	b.insertV07(s, tid, "contact-1", scope.Ref{Kind: scope.KindPhone, Number: 1}, "3420001234", "+39 342 000 1234")
	if n, err := check(); err != nil || n != 3 {
		t.Errorf("%d entries opened: %v", n, err)
	}

	// A row whose sealed value is in the first form of 0.7 is not read.
	var id string
	var kind string
	var number int32
	var sealed []byte
	if err := super.QueryRow(b.ctx, `SELECT id::text, kind, number, sealed FROM pandokos.pseudonymization_entry
		WHERE label = '' AND NOT as_number AND NOT part LIMIT 1`).Scan(&id, &kind, &number, &sealed); err != nil {
		t.Fatal(err)
	}
	first := "\x01" + kind + "\x00\x00" + strconv.Itoa(int(number)) + "\x00--\x00x"
	var batch vault.Batch
	if err := s.db.WithTenant(b.ctx, tid, func(ctx context.Context, tx store.Tx) (err error) {
		batch, err = s.seal(ctx, tx, tid, []vault.Value{{RecordID: id, Plaintext: []byte(first), Index: []byte("any")}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	b.exec(`UPDATE pandokos.pseudonymization_entry SET sealed = $2 WHERE id = $1`, id, batch.Values[0].Sealed)
	if _, err := check(); err == nil {
		t.Error("an entry in a form of 0.7 passes")
	}
	b.exec(`UPDATE pandokos.pseudonymization_entry SET sealed = $2 WHERE id = $1`, id, sealed)

	b.exec(`UPDATE pandokos.pseudonymization_entry SET number = number + 10`)
	if _, err := check(); err == nil {
		t.Error("an entry that is not of its row passes")
	}
}

// TestCheckOfManyTokens: the labels of a scope are read once for a call, not once for each token asked for.
func TestCheckOfManyTokens(t *testing.T) {
	b := newBed(t)
	s := b.store()
	id := b.tenant("many-tokens")
	b.protect(s, id, "large", word())
	b.exec(`INSERT INTO pandokos.pseudonymization_entry
	               (tenant_id, id, scope_id, kind, label, number, lookup, key_version, sealed)
	        SELECT s.tenant_id, pandokos.uuid_v7(), s.id, 'other', 'BADGE', n, decode(md5(n::text), 'hex'), 1,
	               decode(repeat('00', 40), 'hex')
	          FROM pandokos.pseudonymization_scope s, generate_series(1, 9990) n
	         WHERE s.tenant_id = '` + id.String() + `'`)
	b.exec(`ANALYZE pandokos.pseudonymization_entry`)
	refs := make([]scope.Ref, 2000)
	for i := range refs {
		refs[i] = scope.Ref{Kind: scope.KindOther, Label: "BADGE", Number: i + 1}
	}
	start := time.Now()
	meta, held, err := s.Check(b.ctx, id, "large", refs)
	took := time.Since(start)
	if err != nil || len(held) != len(refs) || len(meta.Labels) != 1 {
		t.Fatalf("%d entries held, %d labels: %v", len(held), len(meta.Labels), err)
	}
	// One pass over the entries for each token takes several seconds; one for the call some tens of milliseconds.
	if took > 1500*time.Millisecond {
		t.Errorf("check took %v", took)
	}
}

// TestRetentionAgainstAnUncommittedUse: the job has read an entry as unused while a call that uses it has not yet
// committed. It waits for the row, sees the new date and keeps the entry; the other unused one goes.
func TestRetentionAgainstAnUncommittedUse(t *testing.T) {
	t.Parallel()
	b := newBed(t)
	s := b.store()
	worker := New(Options{DB: b.d.Open(t, store.RoleWorker), Keys: b.ring})
	id := b.tenant("touched")
	if _, err := register(b.ctx, s, id, "contact-1", scope.Person{ID: "p1", Phones: []string{"333 000 0000"},
		Emails: []string{"nobody@example.test"}}); err != nil {
		t.Fatal(err)
	}
	b.exec(`UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 100 WHERE tenant_id = $1::uuid`, id.String())
	ids, err := worker.UnusedScopes(b.ctx, id, 30)
	if err != nil || len(ids) != 1 {
		t.Fatalf("%d scopes with unused entries: %v", len(ids), err)
	}

	use, err := b.d.Super(t).Begin(b.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = use.Rollback(context.Background()) }()
	if _, err := use.Exec(b.ctx, `UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE
		WHERE tenant_id = $1::uuid AND kind = 'phone'`, id.String()); err != nil {
		t.Fatal(err)
	}
	type result struct {
		n   int
		err error
	}
	done := make(chan result, 1)
	go func() {
		n, err := worker.Expire(b.ctx, id, ids[0], 30)
		done <- result{n, err}
	}()
	for deadline := time.Now().Add(1500 * time.Millisecond); ; time.Sleep(10 * time.Millisecond) {
		if b.count(`SELECT count(*)::int FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the job does not wait for the entry that is in use")
		}
	}
	if err := use.Commit(b.ctx); err != nil {
		t.Fatal(err)
	}
	if got := <-done; got.err != nil || got.n != 1 {
		t.Fatalf("expired %d entries, want the e-mail address alone: %v", got.n, got.err)
	}
	if n := b.count(`SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid AND kind = 'phone'`, id.String()); n != 1 {
		t.Error("the entry that was used is gone")
	}
	b.invariants()
}
