package pseudonymization_test

// The store of the policies and the bindings: T-1995, T-1999, T-2012 and the part of T-2006 on a content that cannot
// be read, proved on psstore without the API.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// policyStore is one tenant and the store of the administration process on a database of its own.
type policyStore struct {
	d   *dbtest.Database
	s   *psstore.Store
	id  tenant.ID
	log *testutil.LogBuffer
	ctx context.Context
}

func newPolicyStore(t testing.TB) *policyStore {
	t.Helper()
	d := newDB(t)
	db := d.Open(t, store.RoleAdmin)
	ring, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, d), DB: db})
	if err != nil {
		t.Fatal(err)
	}
	log := &testutil.LogBuffer{}
	return &policyStore{d: d, id: d.SeedTenant(t, "policies"), log: log, ctx: asPlatform(t),
		s: psstore.New(psstore.Options{DB: db, Keys: ring, Logger: telemetry.NewLogger(log, "debug")})}
}

func (p *policyStore) account(t testing.TB, name string) string {
	t.Helper()
	return p.d.SeedServiceAccount(t, p.id, name)
}

func (p *policyStore) put(t testing.TB, x policy.Policy, mayWeaken bool) psstore.Change {
	t.Helper()
	c, err := p.s.PutPolicy(p.ctx, p.id, x, mayWeaken, nil)
	if err != nil {
		t.Fatalf("put %s: %v", x.Name, err)
	}
	return c
}

func (p *policyStore) bind(t testing.TB, account string, to psstore.Target, mayWeaken bool) psstore.Change {
	t.Helper()
	c, err := p.s.SetBinding(p.ctx, p.id, account, to, mayWeaken, nil)
	if err != nil {
		t.Fatalf("set the binding: %v", err)
	}
	return c
}

func (p *policyStore) applied(t testing.TB, account string) psstore.Applied {
	t.Helper()
	a, err := p.s.AppliedPolicy(p.ctx, p.id, account)
	if err != nil {
		t.Fatalf("the applied policy: %v", err)
	}
	return a
}

func (p *policyStore) row(t testing.TB, name string) psstore.PolicyRow {
	t.Helper()
	r, err := p.s.Policy(p.ctx, p.id, name, false)
	if err != nil {
		t.Fatalf("the policy %s: %v", name, err)
	}
	return r
}

// state is every row of the two tables: what a refused change must leave as it was.
func (p *policyStore) state(t testing.TB) string {
	t.Helper()
	var out string
	if err := p.d.Super(t).QueryRow(ctxFor(t), `SELECT
		coalesce((SELECT string_agg(x::text, E'\n' ORDER BY x.id) FROM pandokos.pseudonymization_policy x), '') ||
		coalesce((SELECT string_agg(b::text, E'\n' ORDER BY b.service_account_id) FROM pandokos.pseudonymization_binding b), '')`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// weakening demands a refusal with these words that wrote nothing.
func (p *policyStore) weakening(t testing.TB, what string, change func(record psstore.Record) error, words ...string) {
	t.Helper()
	before := p.state(t)
	err := change(func(context.Context, store.Tx, psstore.Change) error {
		t.Errorf("%s: a refused change is recorded", what)
		return nil
	})
	var weak *psstore.WeakeningError
	if !errors.As(err, &weak) || !slices.Equal(weak.Words, words) {
		t.Errorf("%s: %v, want a weakening of %v", what, err, words)
	}
	if p.state(t) != before {
		t.Errorf("%s: something was written", what)
	}
}

func named(name string, mutate ...func(*policy.Policy)) policy.Policy {
	p := policy.Policy{Name: name, Kinds: []scope.Kind{}, ScopeRequired: true}
	for _, m := range mutate {
		m(&p)
	}
	return p
}

func asDefault(p *policy.Policy) { p.Default = true }

func only(kinds ...scope.Kind) func(*policy.Policy) {
	return func(p *policy.Policy) { p.Kinds = append([]scope.Kind{}, kinds...) }
}

func withTerms(values ...string) func(*policy.Policy) {
	return func(p *policy.Policy) { p.Content.Terms = []policy.Terms{{Label: "PROJECT", Values: values}} }
}

// T-1995 and the store of the policies: a put creates and replaces, a repeat writes nothing, a content is kept in its
// order and given only when asked, an empty list of kinds stays one, the limit and the deletion.
func TestPolicyStore(t *testing.T) {
	t.Parallel()
	p := newPolicyStore(t)
	var recorded []psstore.Change
	record := func(_ context.Context, _ store.Tx, c psstore.Change) error {
		recorded = append(recorded, c)
		return nil
	}
	full := named("standard", withTerms("Boreale", "Aurora"), func(x *policy.Policy) {
		x.Description = "the usual one"
		x.Content.Patterns = []policy.Pattern{{Label: "PRACTICE", Expression: "PR-[0-9]{6}"}}
		x.Content.Allow = []string{"Studio Esempio"}
		x.ExemptModels = []string{"local/small"}
	})
	for i, want := range []struct {
		put              policy.Policy
		created, changed bool
		version          int64
	}{{full, true, true, 1}, {full, false, false, 1}, {named("standard", withTerms("Aurora", "Boreale"), func(x *policy.Policy) {
		x.Description, x.Content.Patterns, x.Content.Allow, x.ExemptModels = "the usual one", full.Content.Patterns, full.Content.Allow, full.ExemptModels
	}), false, true, 2}} {
		c, err := p.s.PutPolicy(p.ctx, p.id, want.put, false, record)
		if err != nil {
			t.Fatalf("put %d: %v", i, err)
		}
		if c.Created != want.created || c.Changed != want.changed || c.Version != want.version || c.ID == "" || len(c.Weakened) != 0 {
			t.Errorf("put %d: created %v, changed %v, version %d, weakened %v", i, c.Created, c.Changed, c.Version, c.Weakened)
		}
	}
	if len(recorded) != 2 || recorded[0].Before != nil || recorded[1].Before == nil || recorded[1].After == nil ||
		recorded[1].BeforeCounts != (psstore.Counts{Patterns: 1, Terms: 2, Allow: 1}) {
		t.Fatalf("%d changes recorded", len(recorded))
	}

	row := p.row(t, "standard")
	if row.Counts != (psstore.Counts{Patterns: 1, Terms: 2, Allow: 1}) || row.Version != 2 || row.ContentLost || row.BoundAccounts != 0 ||
		len(row.Policy.Content.Terms)+len(row.Policy.Content.Patterns)+len(row.Policy.Content.Allow) != 0 ||
		len(row.Policy.Kinds) != 0 || row.CreatedAt.IsZero() {
		t.Errorf("the row without its content: counts %v, version %d, %d kinds", row.Counts, row.Version, len(row.Policy.Kinds))
	}
	whole, err := p.s.Policy(p.ctx, p.id, "standard", true)
	if err != nil || !slices.Equal(whole.Policy.Content.Terms[0].Values, []string{"Aurora", "Boreale"}) ||
		!slices.Equal(whole.Policy.Content.Patterns, full.Content.Patterns) || !slices.Equal(whole.Policy.Content.Allow, full.Content.Allow) {
		t.Fatalf("the content: %v", err)
	}

	// An empty list of kinds is none.
	p.put(t, named("known-only", only()), false)
	if got := p.row(t, "known-only").Policy.Kinds; got == nil || len(got) != 0 {
		t.Errorf("an empty list of kinds reads as %v", got)
	}
	if n := p.d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_policy WHERE name = 'known-only' AND sealed IS NULL AND key_version IS NULL`); n != 1 {
		t.Error("a policy with no content has a sealed value")
	}
	if c := p.put(t, named("known-only", only()), false); c.Changed {
		t.Error("a repeat of a policy with no kind changes it")
	}

	for i := range 48 {
		p.put(t, named(fmt.Sprintf("p%02d", i)), false)
	}
	if _, err := p.s.PutPolicy(p.ctx, p.id, named("one-too-many"), true, nil); !errors.Is(err, psstore.ErrPolicyLimit) {
		t.Errorf("the 51st policy: %v", err)
	}
	p.put(t, named("p00", func(x *policy.Policy) { x.Description = "still replaced at the limit" }), false)
	page, err := p.s.Policies(p.ctx, p.id, "", 2)
	if err != nil || len(page) != 2 || page[0].Policy.Name != "known-only" || page[1].Policy.Name != "p00" {
		t.Fatalf("the first page: %d rows, %v", len(page), err)
	}
	page, err = p.s.Policies(p.ctx, p.id, "p47", 100)
	if err != nil || len(page) != 1 || page[0].Policy.Name != "standard" || page[0].Counts.Terms != 2 {
		t.Fatalf("the last page: %d rows, %v", len(page), err)
	}

	account := p.account(t, "program")
	// From no policy at all to one with an allow list: the binding weakens.
	p.bind(t, account, psstore.Target{Policy: "standard"}, true)
	if got := p.row(t, "standard").BoundAccounts; got != 1 {
		t.Errorf("%d bound accounts", got)
	}
	if _, err := p.s.DeletePolicy(p.ctx, p.id, "standard", true, nil); !errors.Is(err, psstore.ErrPolicyInUse) {
		t.Errorf("delete a bound policy: %v", err)
	}
	c, err := p.s.DeletePolicy(p.ctx, p.id, "p00", false, record)
	if err != nil || !c.Changed || len(c.Weakened) != 0 || c.Before == nil || c.Before.Name != "p00" || c.ID == "" {
		t.Errorf("delete a policy that protects nobody: %v, weakened %v", err, c.Weakened)
	}
	for _, name := range []string{"p00", "never"} {
		if _, err := p.s.DeletePolicy(p.ctx, p.id, name, true, nil); !errors.Is(err, psstore.ErrNotFound) {
			t.Errorf("delete %s: %v", name, err)
		}
		if _, err := p.s.Policy(p.ctx, p.id, name, false); !errors.Is(err, psstore.ErrNotFound) {
			t.Errorf("read %s: %v", name, err)
		}
	}
	// A record that fails undoes the change.
	before := p.state(t)
	failed := errors.New("no audit")
	if _, err := p.s.PutPolicy(p.ctx, p.id, named("p01", asDefault), true,
		func(context.Context, store.Tx, psstore.Change) error { return failed }); !errors.Is(err, failed) || p.state(t) != before {
		t.Errorf("a failed record: %v", err)
	}
}

// T-1995: the default moves in one transaction, and what it weakens is that of both policies.
func TestPolicyDefaultMoves(t *testing.T) {
	t.Parallel()
	p := newPolicyStore(t)
	put := func(x policy.Policy) func(psstore.Record) error {
		return func(record psstore.Record) error {
			_, err := p.s.PutPolicy(p.ctx, p.id, x, false, record)
			return err
		}
	}
	strict := only(scope.KindEmail, "person")
	p.put(t, named("strict", asDefault, strict), false)
	p.weakening(t, "a weaker default", put(named("mail", asDefault, only(scope.KindEmail))), "kinds")
	// Not a default: it protects nobody, and is written with no other permission.
	p.put(t, named("mail", only(scope.KindEmail)), false)
	p.weakening(t, "an existing weaker policy made the default", put(named("mail", asDefault, only(scope.KindEmail))), "kinds")
	p.weakening(t, "the default taken away", put(named("strict", strict)), "removed", "kinds")
	p.weakening(t, "the default deleted", func(record psstore.Record) error {
		_, err := p.s.DeletePolicy(p.ctx, p.id, "strict", false, record)
		return err
	}, "removed", "kinds")

	var got psstore.Change
	strictID := p.row(t, "strict").ID
	c, err := p.s.PutPolicy(p.ctx, p.id, named("mail", asDefault, only(scope.KindEmail)), true,
		func(_ context.Context, _ store.Tx, c psstore.Change) error { got = c; return nil })
	if err != nil || !slices.Equal(c.Weakened, []string{"kinds"}) || c.DefaultMovedFrom != "strict" || got.DefaultMovedFromID != strictID {
		t.Fatalf("move the default: %v, weakened %v, from %q", err, c.Weakened, c.DefaultMovedFrom)
	}
	if p.row(t, "strict").Policy.Default || p.row(t, "strict").Version != 2 || !p.row(t, "mail").Policy.Default {
		t.Error("the default did not move")
	}
	if c := p.put(t, named("strict", asDefault, strict), false); len(c.Weakened) != 0 || c.DefaultMovedFrom != "mail" {
		t.Errorf("move the default back: weakened %v", c.Weakened)
	}
	if c, err := p.s.DeletePolicy(p.ctx, p.id, "strict", true, nil); err != nil || !slices.Equal(c.Weakened, []string{"removed", "kinds"}) {
		t.Errorf("delete the default: %v, %v", err, c.Weakened)
	}
}

// T-1995: two puts that make two policies the default at once, 200 rounds: one default, and no error.
func TestPolicyTwoDefaultsAtOnce(t *testing.T) {
	t.Parallel()
	p := newPolicyStore(t)
	for round := range 200 {
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, name := range []string{"first", "second"} {
			x := named(name, asDefault, func(x *policy.Policy) { x.Description = fmt.Sprint(round) })
			wg.Go(func() { _, errs[i] = p.s.PutPolicy(p.ctx, p.id, x, false, nil) })
		}
		wg.Wait()
		if errs[0] != nil || errs[1] != nil {
			t.Fatalf("round %d: %v; %v", round, errs[0], errs[1])
		}
		if n := p.d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_policy WHERE is_default`); n != 1 {
			t.Fatalf("round %d: %d defaults", round, n)
		}
	}
}

// T-1996, the store: the four ways a policy applies, the list of the bindings and the account that is not there.
func TestPolicyBindingStore(t *testing.T) {
	t.Parallel()
	p := newPolicyStore(t)
	bound, exempt, free := p.account(t, "bound"), p.account(t, "exempt"), p.account(t, "free")
	if a := p.applied(t, free); a.Source != "none" || a.Policy != nil || a.ID != "" {
		t.Errorf("with no policy: %s", a.Source)
	}
	p.put(t, named("strict", asDefault, only("person"), withTerms("Aurora")), false)
	p.put(t, named("second", only("person")), false)
	c := p.bind(t, bound, psstore.Target{Policy: "second"}, true)
	if !c.Changed || c.From != "default:strict" || c.To != "policy:second" || !slices.Equal(c.Weakened, []string{"terms"}) ||
		c.Before == nil || c.Before.Name != "strict" || c.After == nil || c.After.Name != "second" {
		t.Errorf("bind: from %q to %q, weakened %v", c.From, c.To, c.Weakened)
	}
	c = p.bind(t, exempt, psstore.Target{Exempt: true}, true)
	if c.From != "default:strict" || c.To != "exempt" || c.After != nil || !slices.Equal(c.Weakened, []string{"removed", "kinds"}) {
		t.Errorf("exempt: from %q to %q, weakened %v", c.From, c.To, c.Weakened)
	}
	for account, want := range map[string]struct{ source, name string }{
		bound: {"binding", "second"}, exempt: {"exempt", ""}, free: {"default", "strict"}, "": {"default", "strict"},
	} {
		a := p.applied(t, account)
		name := ""
		if a.Policy != nil {
			name = a.Policy.Name
		}
		if a.Source != want.source || name != want.name || (a.ID == "") != (name == "") || (a.Version == 0) != (name == "") {
			t.Errorf("applied: %s %q, want %s %q", a.Source, name, want.source, want.name)
		}
		if name == "strict" && !slices.Equal(a.Policy.Content.Terms[0].Values, []string{"Aurora"}) {
			t.Error("the applied policy has not its content")
		}
		got, err := p.s.Account(p.ctx, p.id, account)
		if err != nil || got.Source != want.source || got.Applies != want.name || got.Exempt != (want.source == "exempt") ||
			(got.Bound != "") != (want.source == "binding") {
			t.Errorf("the account: %+v, %v", got, err)
		}
	}
	list, err := p.s.Bindings(p.ctx, p.id, "", 10)
	if err != nil || len(list) != 2 || list[0].Account > list[1].Account {
		t.Fatalf("the bindings: %d, %v", len(list), err)
	}
	for _, b := range list {
		if b.Account == bound && (b.Policy != "second" || b.Exempt || b.AccountName != "bound") ||
			b.Account == exempt && (b.Policy != "" || !b.Exempt || b.AccountName != "exempt") {
			t.Errorf("a binding: %+v", b)
		}
	}
	if rest, err := p.s.Bindings(p.ctx, p.id, list[0].Account, 10); err != nil || len(rest) != 1 || rest[0] != list[1] {
		t.Errorf("the second page: %d, %v", len(rest), err)
	}
	// The same target again writes nothing and needs no permission.
	for account, to := range map[string]psstore.Target{bound: {Policy: "second"}, exempt: {Exempt: true}, free: {}} {
		if c := p.bind(t, account, to, false); c.Changed {
			t.Errorf("a repeat changes the binding %+v", to)
		}
	}
	other := p.d.SeedServiceAccount(t, p.d.SeedTenant(t, "other"), "theirs")
	for what, args := range map[string]struct {
		account string
		to      psstore.Target
	}{
		"a policy that is not there":   {free, psstore.Target{Policy: "never"}},
		"an account that is not there": {"00000000-0000-7000-8000-000000000000", psstore.Target{Exempt: true}},
		"an account of another tenant": {other, psstore.Target{Policy: "strict"}},
		"a text that is no identifier": {"not-an-identifier", psstore.Target{Exempt: true}},
	} {
		if _, err := p.s.SetBinding(p.ctx, p.id, args.account, args.to, true, nil); !errors.Is(err, psstore.ErrNotFound) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := p.s.AppliedPolicy(p.ctx, p.id, "not-an-identifier"); err == nil {
		t.Error("a text that is no identifier is given a policy")
	}
	p.put(t, named("stricter", only("person"), withTerms("Aurora", "Boreale")), false)
	p.bind(t, free, psstore.Target{Policy: "stricter"}, false)
	p.weakening(t, "a binding cleared to a weaker default", func(record psstore.Record) error {
		_, err := p.s.SetBinding(p.ctx, p.id, free, psstore.Target{}, false, record)
		return err
	}, "terms")
	c = p.bind(t, exempt, psstore.Target{}, false)
	if c.From != "exempt" || c.To != "default:strict" || len(c.Weakened) != 0 {
		t.Errorf("clear the exemption: from %q to %q, weakened %v", c.From, c.To, c.Weakened)
	}
}

// T-1995, T-1997: a change of a policy, of the default and of a binding are one after the other: what a change weakens
// is judged on what the one before it left.
func TestPolicyChangesDoNotCross(t *testing.T) {
	t.Parallel()
	p := newPolicyStore(t)
	account := p.account(t, "program")
	p.put(t, named("strict", asDefault), false)
	p.bind(t, account, psstore.Target{Exempt: true}, true)

	allowing := func(x *policy.Policy) { x.Content.Allow = []string{"Studio Esempio"} }
	// The default moves to a policy that protects less than an exemption, by what it allows, and the transaction is not
	// yet committed.
	inside, release := make(chan struct{}), make(chan struct{})
	moved := make(chan error, 1)
	go func() {
		_, err := p.s.PutPolicy(p.ctx, p.id, named("mail", asDefault, only(scope.KindEmail), allowing), true,
			func(context.Context, store.Tx, psstore.Change) error { close(inside); <-release; return nil })
		moved <- err
	}()
	<-inside
	// A call served meanwhile has the policy from before, whole.
	if a := p.applied(t, ""); a.Policy == nil || a.Policy.Name != "strict" {
		t.Errorf("during the move the default is not that of before: %s", a.Source)
	}
	cleared := make(chan error, 1)
	go func() {
		_, err := p.s.SetBinding(p.ctx, p.id, account, psstore.Target{}, false, nil)
		cleared <- err
	}()
	select {
	case err := <-cleared:
		t.Errorf("the binding did not wait for the change of the default: %v", err)
		cleared <- err
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-moved; err != nil {
		t.Fatalf("move the default: %v", err)
	}
	var weak *psstore.WeakeningError
	if err := <-cleared; !errors.As(err, &weak) || !slices.Equal(weak.Words, []string{"allow"}) {
		t.Errorf("clear the exemption after the move: %v, want a weakening of the allow list", err)
	}
}

// T-1999: no column of any table holds a term, an allow value or a literal of an expression as text, and a content put
// under the identifier of another policy does not open: the line names the cause and no value.
func TestPolicyContentIsSealed(t *testing.T) {
	t.Parallel()
	p := newPolicyStore(t)
	term, allowed, literal, described := invented("Zq"), invented("Qv"), invented("Xk"), invented("Wj")
	full := named("first", withTerms(term), func(x *policy.Policy) {
		x.Description = described
		x.Content.Patterns = []policy.Pattern{{Label: "PRACTICE", Expression: literal + "-[0-9]{6}"}}
		x.Content.Allow = []string{allowed}
	})
	p.put(t, full, false)
	p.put(t, named("second", withTerms(invented("Hh"))), false)
	if got := found(t, p.d, described); !slices.Equal(got, []string{"pseudonymization_policy.description"}) {
		t.Fatalf("the search does not find a value written in clear: %v", got)
	}
	for i, v := range []string{term, allowed, literal} {
		if got := found(t, p.d, v); len(got) != 0 {
			t.Errorf("value %d is in clear in %v", i, got)
		}
	}
	account := p.account(t, "program")
	p.bind(t, account, psstore.Target{Policy: "second"}, true)
	p.d.SuperExecReplica(t, "move the content", `UPDATE pandokos.pseudonymization_policy x SET sealed = y.sealed
		FROM pandokos.pseudonymization_policy y WHERE x.name = 'second' AND y.name = 'first'`)
	spoil := func(cause, set string) {
		if set != "" {
			p.d.SuperExecReplica(t, "spoil", `UPDATE pandokos.pseudonymization_policy SET `+set+` WHERE name = 'second'`)
		}
		p.log.Reset()
		_, err := p.s.AppliedPolicy(p.ctx, p.id, account)
		var unusable *psstore.UnusableError
		if !errors.As(err, &unusable) || !errors.Is(err, psstore.ErrPolicyUnusable) || unusable.Cause != cause {
			t.Fatalf("%s: %v", cause, err)
		}
		lines := p.log.Find(t, "pseudonymization policy unusable")
		if len(lines) != 1 || lines[0]["level"] != "ERROR" || lines[0]["cause"] != cause {
			t.Errorf("%s: %d lines", cause, len(lines))
		}
		if _, err := p.s.Policy(p.ctx, p.id, "second", true); !errors.Is(err, psstore.ErrPolicyUnusable) {
			t.Errorf("%s: the content is given: %v", cause, err)
		}
		if _, err := p.s.Policy(p.ctx, p.id, "second", false); err != nil {
			t.Errorf("%s: the row without its content: %v", cause, err)
		}
		for i, v := range []string{term, allowed, literal} {
			if strings.Contains(p.log.String()+err.Error(), v) {
				t.Errorf("%s: value %d is in the error or the log", cause, i)
			}
		}
	}
	spoil("authentication", "")
	spoil("lost", "key_version = 999")
	spoil("lost", "sealed = NULL, key_version = NULL, content_lost = true")
}

// T-2006, the store: a content that cannot be read can be replaced, and replacing it, moving the default to or from it
// and binding to or from it need the permission to weaken.
func TestPolicyUnreadableContent(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]string{
		"lost":    "sealed = NULL, key_version = NULL, content_lost = true",
		"spoiled": "sealed = decode(repeat('00', 61), 'hex')",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPolicyStore(t)
			bound, free := p.account(t, "bound"), p.account(t, "free")
			p.put(t, named("broken", only("person"), withTerms("Aurora")), false)
			p.put(t, named("sound", only("person"), withTerms("Aurora")), false)
			p.bind(t, bound, psstore.Target{Policy: "broken"}, true)
			p.d.SuperExecReplica(t, "spoil", `UPDATE pandokos.pseudonymization_policy SET `+spoil+` WHERE name = 'broken'`)
			binding := func(account string, to psstore.Target) func(psstore.Record) error {
				return func(record psstore.Record) error {
					_, err := p.s.SetBinding(p.ctx, p.id, account, to, false, record)
					return err
				}
			}
			put := func(x policy.Policy) func(psstore.Record) error {
				return func(record psstore.Record) error {
					_, err := p.s.PutPolicy(p.ctx, p.id, x, false, record)
					return err
				}
			}
			p.weakening(t, "a binding from it", binding(bound, psstore.Target{Policy: "sound"}), "content_unknown")
			p.weakening(t, "a binding cleared from it", binding(bound, psstore.Target{}), "removed", "kinds", "content_unknown")
			p.weakening(t, "a binding to it", binding(free, psstore.Target{Policy: "broken"}), "content_unknown")
			p.weakening(t, "the default given to it", put(named("broken", asDefault, only("person"), withTerms("Aurora"))), "content_unknown")
			p.weakening(t, "a replacement", put(named("broken", only("person"), withTerms("Aurora"))), "content_unknown")
			// Its row can still be read, and a repeat of the binding it has changes nothing.
			if c := p.bind(t, bound, psstore.Target{Policy: "broken"}, false); c.Changed {
				t.Error("a repeat changes the binding")
			}
			c := p.put(t, named("broken", only("person"), withTerms("Aurora")), true)
			if !c.Changed || !slices.Equal(c.Weakened, []string{"content_unknown"}) || c.Before == nil || !c.Before.ContentUnknown ||
				c.BeforeCounts.Terms != 1 {
				t.Errorf("replace it: weakened %v", c.Weakened)
			}
			if a := p.applied(t, bound); a.Policy == nil || a.Policy.ContentUnknown || len(a.Policy.Content.Terms) != 1 {
				t.Error("the replaced policy does not apply")
			}
			// The default taken from a content that cannot be read.
			p.put(t, named("broken", asDefault, only("person"), withTerms("Aurora")), true)
			p.d.SuperExecReplica(t, "spoil again", `UPDATE pandokos.pseudonymization_policy SET `+spoil+` WHERE name = 'broken'`)
			p.weakening(t, "the default taken from it", put(named("sound", only("person"), asDefault, withTerms("Aurora"))), "content_unknown")
			if c := p.put(t, named("sound", only("person"), asDefault, withTerms("Aurora")), true); c.DefaultMovedFrom != "broken" {
				t.Errorf("the default moved from %q", c.DefaultMovedFrom)
			}
		})
	}
}

// T-2012, the store: eight readers while a writer replaces and deletes the default: every answer is one version of the
// policy, whole, or none.
func TestPolicyReadIsOfOneVersion(t *testing.T) {
	t.Parallel()
	p := newPolicyStore(t)
	// The two versions differ in the kinds, which are in clear, and in the terms, which are sealed: they go together.
	wide := named("standard", asDefault, only(scope.KindEmail, "person"), withTerms("Aurora"))
	narrow := named("standard", asDefault, only("person"))
	p.put(t, wide, true)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				a, err := p.s.AppliedPolicy(p.ctx, p.id, "")
				if err != nil {
					t.Errorf("read: %v", err)
					return
				}
				if a.Policy == nil {
					if a.Source != "none" {
						t.Errorf("no policy by %s", a.Source)
					}
					continue
				}
				if kinds, terms := len(a.Policy.Kinds), len(a.Policy.Content.Terms); kinds != terms+1 || a.Source != "default" {
					t.Errorf("%d kinds with %d lists of terms", kinds, terms)
					return
				}
			}
		})
	}
	for i := range 60 {
		x := []policy.Policy{narrow, wide}[i%2]
		p.put(t, x, true)
		if i%7 == 6 {
			if _, err := p.s.DeletePolicy(p.ctx, p.id, "standard", true, nil); err != nil {
				t.Errorf("delete: %v", err)
			}
			p.put(t, x, true)
		}
	}
	close(stop)
	wg.Wait()
}

// T-2012, the calls: a policy replaced and deleted while eight callers protect, each in a scope of its own, so that no
// lock of a scope puts them in line. Every answer is that of one version of the policy, whole: the e-mail address and
// the term are both replaced, or neither is.
func TestPolicyReplacedWhileCallersProtect(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	address, term := invented("u")+"@example.com", invented("Zq")
	text := "Scrivi a " + address + " per " + term + "."
	w.rec.emails(address)
	both := obj{"default": true, "kinds": []string{"email"}, "terms": []obj{{"label": "PROJECT", "values": []string{term}}}}
	neither := obj{"default": true, "kinds": []string{}}
	put := func(body obj) {
		if r := w.send(t, http.MethodPut, "/policies/standard", body); r.Status >= 300 {
			t.Errorf("put: %d %q", r.Status, r.Problem())
		}
	}
	put(both)
	if t.Failed() {
		t.FailNow()
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for n := 0; ; n++ {
				select {
				case <-stop:
					return
				default:
				}
				r := w.post(t, "/protect", obj{"scope": fmt.Sprintf("contact-%d-%d", i, n), "texts": []obj{{"text": text}}})
				if r.Status != http.StatusOK {
					t.Errorf("protect: %d %q", r.Status, r.Problem())
					return
				}
				var out protectOut
				r.JSON(t, &out)
				if k := len(tokensIn(strings.Join(out.Texts, ""))); k != 0 && k != 2 {
					t.Errorf("caller %d: %d values replaced of 2", i, k)
					return
				}
			}
		})
	}
	for i := range 40 {
		put([]obj{neither, both}[i%2])
		if i%7 == 6 {
			if r := w.send(t, http.MethodDelete, "/policies/standard", nil); r.Status >= 300 {
				t.Errorf("delete: %d %q", r.Status, r.Problem())
			}
			put(both)
		}
	}
	close(stop)
	wg.Wait()
}
