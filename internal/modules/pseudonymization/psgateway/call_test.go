package psgateway_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// vaultStore is a store whose every read is of its own state, as that of the database is. at, when set, runs
// before each operation and may fail it, block or panic.
type vaultStore struct {
	memStore
	at func(ctx context.Context, op string) error

	lock     sync.Mutex
	plans    map[string][]scope.Plan
	restored [][]string
	exempt   int
	policies int
}

var _ psgateway.Store = (*vaultStore)(nil)

func vault(change func(*policy.Policy)) *vaultStore {
	v := &vaultStore{plans: map[string][]scope.Plan{}}
	v.applied = with(change).applied
	return v
}

func (v *vaultStore) hook(ctx context.Context, op string) error {
	if v.at == nil {
		return nil
	}
	return v.at(ctx, op)
}

func (v *vaultStore) AppliedPolicy(ctx context.Context, _ tenant.ID, _ string) (psstore.Applied, error) {
	v.lock.Lock()
	v.policies++
	applied := v.applied
	v.lock.Unlock()
	return applied, v.hook(ctx, "policy")
}

func (v *vaultStore) build(name string) (*scope.State, psstore.Meta) {
	s := &scope.State{Options: scope.Options{Restore: canon.Normalized}}
	for _, p := range v.plans[name] {
		s.Apply(p)
	}
	return s, psstore.Meta{ID: "id-" + name, Exists: len(v.plans[name]) > 0}
}

func (v *vaultStore) Read(ctx context.Context, _ tenant.ID, name string) (*scope.State, psstore.Meta, error) {
	if err := v.hook(ctx, "read"); err != nil {
		return nil, psstore.Meta{}, err
	}
	v.lock.Lock()
	defer v.lock.Unlock()
	s, m := v.build(name)
	return s, m, nil
}

func (v *vaultStore) Write(ctx context.Context, _ tenant.ID, name string, _ psstore.Meta, _ bool, plan psstore.Plan,
	_ psstore.Audit,
) (scope.Plan, psstore.Meta, error) {
	if err := v.hook(ctx, "write"); err != nil {
		return scope.Plan{}, psstore.Meta{}, err
	}
	v.lock.Lock()
	defer v.lock.Unlock()
	s, m := v.build(name)
	p, err := plan(s, m)
	if err != nil {
		return scope.Plan{}, psstore.Meta{}, err
	}
	v.plans[name] = append(v.plans[name], p)
	return p, m, nil
}

func (v *vaultStore) RecordRestoration(ctx context.Context, _ tenant.ID, _, _, _, _ string, tokens []string) error {
	if err := v.hook(ctx, "restoration"); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	v.lock.Lock()
	defer v.lock.Unlock()
	v.restored = append(v.restored, tokens)
	return nil
}

func (v *vaultStore) RecordExemptTraffic(ctx context.Context, _ tenant.ID, _, _, _ string) error {
	if err := v.hook(ctx, "exempt"); err != nil {
		return err
	}
	v.lock.Lock()
	defer v.lock.Unlock()
	v.exempt++
	return nil
}

func over(t testing.TB, v *vaultStore, change func(*psgateway.Options)) *psgateway.Gateway {
	o := psgateway.Options{Store: v}
	if lists(v.applied, canon.Email) {
		o.Recognizer = recognizing(t, nil).client(t)
	}
	if change != nil {
		change(&o)
	}
	return psgateway.New(o)
}

// Whatever fails, is slow or panics, the call is refused and nothing is to be forwarded.
func TestDependenciesFail(t *testing.T) {
	ways := map[string]func(ctx context.Context) error{
		"fails": func(context.Context) error { return errors.New("down Zanzibar") },
		"is slow": func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
		"panics": func(context.Context) error { panic("Zanzibar") },
	}
	exempt := func(p *policy.Policy) { p.ExemptModels = []string{"openai/m-1"} }
	for how, way := range ways {
		for _, op := range []string{"policy", "read", "write", "exempt"} {
			change := func(*policy.Policy) {}
			if op == "exempt" {
				change = exempt
			}
			v := vault(change)
			v.at = func(ctx context.Context, got string) error {
				if got != op {
					return nil
				}
				return way(ctx)
			}
			g := over(t, v, func(o *psgateway.Options) { o.ProtectTimeout = 100 * time.Millisecond })
			s, err := g.Begin(context.Background(), call("s", "Zanzibar"))
			if s != nil || code(t, err) != "protection_unavailable" {
				t.Errorf("%s %s: %q", op, how, code(t, err))
			} else if strings.Contains(err.Error(), "Zanzibar") {
				t.Errorf("%s %s: the error holds a text", op, how)
			}
		}
	}
}

func TestRecognizerFails(t *testing.T) {
	named := func(p *policy.Policy) { p.Kinds = []canon.Kind{"person"} }
	_, err := over(t, vault(named), nil).Begin(context.Background(), call("", "Zanzibar"))
	if code(t, err) != "protection_unavailable" {
		t.Errorf("no recognizer: %q", code(t, err))
	}
	w := recognizing(t, nil)
	client := w.client(t)
	w.Close()
	_, err = over(t, vault(named), func(o *psgateway.Options) { o.Recognizer = client }).Begin(context.Background(), call("", "Zanzibar"))
	if code(t, err) != "protection_unavailable" {
		t.Errorf("a recognizer that is away: %q", code(t, err))
	}
}

// A policy is read again when it is older than its time, when a notification says so, and never kept when
// something was forgotten while it was read.
func TestPolicyAge(t *testing.T) {
	ask := func(g *psgateway.Gateway) { begin(t, g, call("", "x")) }
	v := vault(nil)
	g := over(t, v, func(o *psgateway.Options) { o.PolicyTTL = 50 * time.Millisecond })
	ask(g)
	ask(g)
	time.Sleep(60 * time.Millisecond)
	ask(g)
	if v.policies != 2 {
		t.Errorf("%d reads", v.policies)
	}
	v = vault(nil)
	g = over(t, v, func(o *psgateway.Options) { o.PolicyTTL = time.Hour })
	ask(g)
	for i, payload := range []string{"pseudonymization:" + acme.String(), "tenant:" + acme.String()} {
		g.Invalidate(payload)
		ask(g)
		if v.policies != i+2 {
			t.Errorf("%s: %d reads", payload, v.policies)
		}
	}
	for _, payload := range []string{"catalog", "limits:x", "vault:" + acme.String(), "pseudonymization:" + tenant.ID{9}.String()} {
		g.Invalidate(payload)
		ask(g)
	}
	if v.policies != 3 {
		t.Errorf("a payload of others: %d reads", v.policies)
	}
	g.Flush()
	v.at = func(_ context.Context, op string) error {
		if op == "policy" {
			g.Flush()
		}
		return nil
	}
	ask(g)
	ask(g)
	if v.policies != 5 {
		t.Errorf("an answer read while the policies were forgotten is kept: %d reads", v.policies)
	}
}

// Calls at once on one scope give one value one token, and another value another. Run with -race.
func TestOneNumberOneValue(t *testing.T) {
	v := vault(nil)
	g := over(t, v, nil)
	got := make([][]string, 20)
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() {
			s, err := g.Begin(context.Background(), call("s", "Zanzibar", []string{"Quokka", "a@example.com"}[i%2]))
			if err != nil {
				t.Error(err)
				return
			}
			got[i] = s.Texts()
		})
	}
	wg.Wait()
	for i := range got {
		if got[i][0] != got[0][0] || got[i][1] != got[i%2][1] || got[i][1] == got[i][0] {
			t.Fatalf("call %d: %v, the first %v", i, got[i], got[0])
		}
	}
}

// A scope erased between the read and the write of a call: the call is computed on what is there, and no later
// call restores what it issued before.
func TestErasedScope(t *testing.T) {
	v := vault(nil)
	g := over(t, v, nil)
	old := begin(t, g, call("s", "Quokka")).Texts()[0]
	v.at = func(_ context.Context, op string) error {
		if op == "write" {
			v.lock.Lock()
			clear(v.plans)
			v.lock.Unlock()
		}
		return nil
	}
	s := begin(t, g, call("s", "Zanzibar"))
	_, out := feed(t, s.NewText(false), s.Texts()[0])
	if out != "Zanzibar" {
		t.Error("the call is not restored")
	}
	v.at = nil
	later := begin(t, g, call("s", "nothing"))
	if _, out := feed(t, later.NewText(false), old); out != old {
		t.Error("an erased value is restored by a later call")
	}
}

// A session restores the tokens of its own call alone, also those another call wrote with the same number.
func TestSessionsDoNotShare(t *testing.T) {
	g := over(t, vault(nil), nil)
	a := begin(t, g, call("", "Quokka"))
	b := begin(t, g, call("", "Zanzibar"))
	_, fromA := feed(t, a.NewText(false), a.Texts()[0]+" <CLIENT_2>")
	_, fromB := feed(t, b.NewText(false), b.Texts()[0]+" <CLIENT_2>")
	if fromA != "Quokka <CLIENT_2>" || fromB != "Zanzibar <CLIENT_2>" {
		t.Errorf("%q %q", fromA, fromB)
	}
}

func TestIdentifiers(t *testing.T) {
	named := func(p *policy.Policy) { p.Kinds = []canon.Kind{canon.Email, "person"} }
	w := recognizing(t, nil)
	g := over(t, vault(named), func(o *psgateway.Options) { o.Recognizer = w.client(t) })
	// Identifiers are not sent: what only a recognizer would find in one passes.
	for value, refused := range map[string]bool{
		"mario_rossi": false, "Mario": false, "a@example.com": false, "Zanzibar": true,
		"support-agent": false, "weather_bot": false, "session-42": false,
	} {
		c := call("s", "hello")
		c.Identifiers = []psgateway.Identifier{{Member: "messages[].name", Value: value}}
		_, err := g.Begin(context.Background(), c)
		var r *psgateway.Refusal
		if got := errors.As(err, &r); got != refused || got && (r.Member != "messages[].name" || strings.Contains(err.Error(), value)) {
			t.Errorf("%q: %v", value, err)
		}
	}
	if w.times("mario") != 0 {
		t.Error("an identifier reached the recognizer")
	}
	// A value this call adds is known to what is searched.
	c := call("", "write to a@example.com")
	c.Searched = []string{"about a@example.com"}
	if _, err := g.Begin(context.Background(), c); code(t, err) != "content_not_protectable" {
		t.Errorf("searched: %q", code(t, err))
	}
	c = call("", "x")
	c.Metadata = []string{"Zanzibar"}
	if _, err := g.Begin(context.Background(), c); code(t, err) != "content_not_protectable" {
		t.Errorf("metadata: %q", code(t, err))
	}
}

func TestExemptRows(t *testing.T) {
	v := vault(func(p *policy.Policy) { p.ExemptModels = []string{"openai/m-1"} })
	g := over(t, v, nil)
	for range 3 {
		if s := begin0(t, g, call("", "Zanzibar")); s.State() != "exempt_model" || s.Texts() != nil {
			t.Fatal(s.State())
		}
	}
	if v.exempt != 1 {
		t.Errorf("%d rows", v.exempt)
	}
	// An exempt call is not looked at, whatever it holds.
	c := call("no spaces", "Zanzibar")
	c.Unprotectable, c.Unreadable, c.KeptAtProvider, c.Operation = true, 3, true, "embeddings"
	if s := begin0(t, g, c); s.State() != "exempt_model" {
		t.Error(s.State())
	}
}

func begin0(t *testing.T, g *psgateway.Gateway, c psgateway.Call) *psgateway.Session {
	t.Helper()
	s, err := g.Begin(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestUnprotectableAndEmbeddings(t *testing.T) {
	g := over(t, vault(func(p *policy.Policy) { p.Unreadable = "allow" }), nil)
	c := call("s", "x")
	c.Unprotectable = true
	if _, err := g.Begin(context.Background(), c); code(t, err) != "content_not_protectable" {
		t.Errorf("unprotectable: %q", code(t, err))
	}
	c = call("s", "x")
	c.Operation, c.Unreadable = "embeddings", 1
	if _, err := g.Begin(context.Background(), c); code(t, err) != "content_not_protectable" {
		t.Errorf("embeddings: %q", code(t, err))
	}
}

// The cap on new values is of what is added to a scope: a long conversation without one adds nothing.
func TestNewValuesWithoutScope(t *testing.T) {
	g := over(t, vault(nil), func(o *psgateway.Options) { o.MaxNewValues = 1 })
	begin(t, g, call("", "a@example.com b@example.com"))
}

func TestEnd(t *testing.T) {
	v := vault(nil)
	g := over(t, v, nil)
	s := begin(t, g, call("", "Zanzibar", "Quokka"))
	if err := s.End(context.Background(), true); err != nil || len(v.restored) != 0 {
		t.Fatalf("no token restored: %d rows, %v", len(v.restored), err)
	}
	s = begin(t, g, call("", "Zanzibar", "Quokka"))
	first, second := s.Texts()[0], s.Texts()[1]
	feed(t, s.NewText(false), `{"a":"`+first+" "+strings.Trim(first, "<>")+" "+strings.Trim(second, "<>")+`"}`)
	feed(t, s.NewText(true), second) // an echo is not audited
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for range 2 {
		if err := s.End(gone, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(v.restored) != 1 || !slices.Equal(v.restored[0], []string{second, first}) && !slices.Equal(v.restored[0], []string{first, second}) {
		t.Errorf("rows %v", v.restored)
	}
	if r := s.Report(); r.ValuesProtected != 2 || r.Restored != 1 || r.Bare != 1 {
		t.Errorf("%+v", r)
	}
	for how, way := range map[string]func() error{"fails": func() error { return errors.New("down") }, "panics": func() error { panic("x") }} {
		v.at = func(_ context.Context, op string) error {
			if op == "restoration" {
				return way()
			}
			return nil
		}
		s = begin(t, g, call("", "Zanzibar"))
		feed(t, s.NewText(false), s.Texts()[0])
		if s.End(context.Background(), true) == nil {
			t.Errorf("a row that %s gives no error", how)
		}
	}
}

// A session of a call that is not protected restores nothing, and a token in an answer to it does no harm.
func TestNotProtectedSession(t *testing.T) {
	v := vault(nil)
	v.applied = psstore.Applied{Source: psstore.SourceNone}
	s := begin0(t, over(t, v, nil), call("", "x"))
	if _, out := feed(t, s.NewText(false), "<NAME_1> CLIENT_2"); out != "<NAME_1> CLIENT_2" {
		t.Error(out)
	}
	if err := s.End(context.Background(), true); err != nil || len(v.restored) != 0 {
		t.Error(err)
	}
}

// Whether a policy may apply: no only when the policy read for the account says so.
func TestMayProtect(t *testing.T) {
	for source, want := range map[string]bool{"binding": true, "default": true, psstore.SourceExempt: false, psstore.SourceNone: false} {
		v := vault(nil)
		v.applied.Source = source
		if got := over(t, v, nil).MayProtect(context.Background(), acme, "account-1"); got != want {
			t.Errorf("%s: %v", source, got)
		}
	}
	v := vault(nil)
	v.applied.Source = psstore.SourceNone
	v.at = func(context.Context, string) error { return errors.New("down") }
	if !over(t, v, nil).MayProtect(context.Background(), acme, "account-1") {
		t.Error("a policy that cannot be read is taken for none")
	}
}
