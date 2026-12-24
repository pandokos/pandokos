package psgateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// memStore holds the scopes and the policy of one tenant in memory, for the tests that need no database.
type memStore struct {
	mu      sync.Mutex
	applied psstore.Applied
	err     error
	scopes  map[string]*scope.State
	retired map[string]string // a retired scope and its successor
	written []string          // the scope of each write
	reads   int
}

var _ psgateway.Store = (*memStore)(nil)

func (m *memStore) AppliedPolicy(context.Context, tenant.ID, string) (psstore.Applied, error) {
	return m.applied, m.err
}

func (m *memStore) meta(name string) psstore.Meta {
	if to, ok := m.retired[name]; ok {
		return psstore.Meta{ID: name, Exists: true, RetiredInto: to, Successor: to}
	}
	_, ok := m.scopes[name]
	return psstore.Meta{ID: name, Exists: ok}
}

func (m *memStore) state(name string) *scope.State {
	if s := m.scopes[name]; s != nil {
		return s
	}
	return &scope.State{Lists: names.Load(), Options: scope.Options{Restore: canon.Normalized}}
}

func (m *memStore) Read(_ context.Context, _ tenant.ID, name string) (*scope.State, psstore.Meta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reads++
	return m.state(name), m.meta(name), m.err
}

func (m *memStore) Write(_ context.Context, _ tenant.ID, name string, _ psstore.Meta, _ bool, plan psstore.Plan,
	_ psstore.Audit,
) (scope.Plan, psstore.Meta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if to, ok := m.retired[name]; ok {
		return scope.Plan{}, psstore.Meta{}, &psstore.RetiredError{Successor: to}
	}
	s := m.state(name)
	p, err := plan(s, m.meta(name))
	if err != nil {
		return scope.Plan{}, psstore.Meta{}, err
	}
	s.Apply(p)
	if m.scopes == nil {
		m.scopes = map[string]*scope.State{}
	}
	m.scopes[name] = s
	m.written = append(m.written, name)
	return p, m.meta(name), nil
}

func (m *memStore) TouchUsed(context.Context, tenant.ID, psstore.Meta, []scope.Ref) error { return nil }

func (m *memStore) RecordRestoration(context.Context, tenant.ID, string, string, string, string, []string) error {
	return nil
}

func (m *memStore) RecordExemptTraffic(context.Context, tenant.ID, string, string, string) error {
	return nil
}

var _ = store.Tx(nil) // the audit of a write is given the transaction of the store

// with gives a store whose account has a policy.
func with(change func(*policy.Policy)) *memStore {
	p := policy.Policy{Name: "p", Kinds: []canon.Kind{canon.Email}, Unreadable: "refuse", OrdinaryWords: "second_sign",
		Content: policy.Content{Terms: []policy.Terms{{Label: "CLIENT", Values: []string{"Zanzibar", "Quokka", `O"Brien \ Co`}}}}}
	if change != nil {
		change(&p)
	}
	return &memStore{applied: psstore.Applied{Source: "binding", ID: "p1", Version: 1, Policy: &p}}
}

func gatewayOf(t *testing.T, s *memStore, change func(*psgateway.Options)) *psgateway.Gateway {
	t.Helper()
	o := psgateway.Options{Store: s, Lists: names.Load()}
	if change != nil {
		change(&o)
	}
	return psgateway.New(o)
}

var acme = func() tenant.ID {
	id, err := tenant.ParseID("0198a2c4-5b7e-7c31-9d2f-8a4b6c0e1f23")
	if err != nil {
		panic(err)
	}
	return id
}()

// call is a call of chat completions with these texts.
func call(scopeName string, texts ...string) psgateway.Call {
	c := psgateway.Call{Tenant: acme, Account: "account-1", RequestID: "req-1", Provider: "openai", Model: "m-1",
		Operation: "chat.completions", Scope: scopeName}
	for _, x := range texts {
		c.Texts = append(c.Texts, psgateway.Input{Value: x})
	}
	return c
}

func begin(t *testing.T, g *psgateway.Gateway, c psgateway.Call) *psgateway.Session {
	t.Helper()
	s, err := g.Begin(context.Background(), c)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if n := len(s.Texts()); n != len(c.Texts) {
		t.Fatalf("%d texts to send, %d given", n, len(c.Texts))
	}
	return s
}

// code is the code of a refusal, "" when there is none.
func code(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		return ""
	}
	var r *psgateway.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("an error that is no refusal")
	}
	return r.Code
}

var tokenInText = regexp.MustCompile(`<[A-Z]+_[0-9]+>`)

// issued protects values, each in a text of its own, and gives the session and the token of each.
func issued(t *testing.T, g *psgateway.Gateway, values ...string) (*psgateway.Session, []string) {
	t.Helper()
	s := begin(t, g, call("", values...))
	tokens := s.Texts()
	for i, x := range tokens {
		if tokenInText.FindString(x) != x {
			t.Fatalf("value %d is not replaced by one token", i)
		}
	}
	return s, tokens
}

// words is a recognizer that finds some words, as names or as addresses, and remembers what it was sent.
type words struct {
	*httptest.Server
	mu     sync.Mutex
	find   map[string]string // the word and the kind
	sent   []string
	calls  int
	digest string
	sleep  time.Duration
}

func recognizing(t *testing.T, find map[string]string) *words {
	t.Helper()
	w := &words{find: find, digest: "sha256:" + strings.Repeat("a", 64)}
	w.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Texts []string }
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &in); err != nil {
			rw.WriteHeader(http.StatusBadRequest)
			return
		}
		w.mu.Lock()
		w.calls++
		w.sent = append(w.sent, in.Texts...)
		digest, sleep := w.digest, w.sleep
		w.mu.Unlock()
		select {
		case <-time.After(sleep):
		case <-r.Context().Done():
			return
		}
		results := []any{}
		for _, text := range in.Texts {
			spans := []any{}
			for word, kind := range w.find {
				if i := strings.Index(text, word); i >= 0 {
					start := utf8.RuneCountInString(text[:i])
					spans = append(spans, map[string]any{"start": start, "end": start + utf8.RuneCountInString(word), "kind": kind, "score": 0.99})
				}
			}
			results = append(results, map[string]any{"spans": spans})
		}
		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(map[string]any{"model": map[string]string{"name": "test-model", "digest": digest}, "results": results})
	}))
	t.Cleanup(w.Close)
	return w
}

func (w *words) client(t *testing.T) *recognizer.Client {
	t.Helper()
	u, err := url.Parse(w.URL)
	if err != nil {
		t.Fatal(err)
	}
	return recognizer.New(recognizer.Options{Transport: http.DefaultTransport, Address: u, RequestTimeout: 5 * time.Second,
		MaxRequestBytes: 1 << 20})
}

// times says how often a text holding part was sent to the recognizer.
func (w *words) times(part string) (n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.sent {
		if strings.Contains(s, part) {
			n++
		}
	}
	return n
}
