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
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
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
	return &scope.State{Options: scope.Options{Restore: canon.Normalized}}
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

func gatewayOf(t testing.TB, s *memStore, change func(*psgateway.Options)) *psgateway.Gateway {
	t.Helper()
	o := psgateway.Options{Store: s}
	if lists(s.applied, canon.Email) {
		o.Recognizer = recognizing(t, nil).client(t)
	}
	if change != nil {
		change(&o)
	}
	return psgateway.New(o)
}

// lists reports whether the policy that applies lists the kind: then there is a recognizer to find it.
func lists(a psstore.Applied, kind canon.Kind) bool {
	return a.Policy != nil && slices.Contains(a.Policy.Kinds, kind)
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

var emailAddress = regexp.MustCompile(`[A-Za-z0-9._-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+`)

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

// words is a recognizer of version 2 that finds some words, as persons or as addresses, and every e-mail address,
// which it has verified; it calls every candidate a name, and remembers what it was sent.
type words struct {
	*httptest.Server
	mu     sync.Mutex
	find   map[string]string // the word and the kind
	sent   []string
	calls  int
	digest string
	sleep  time.Duration
}

// catalogueKinds are the kinds that words lists; those of the second list are national.
const (
	catalogueKinds    = "person address place email phone card bank_account id_code identity_document date organization account secret network_address url coordinates vehicle"
	catalogueNational = "tax_code vat"
)

// theCatalogue is the answer of /v2/info of words, for a digest.
func theCatalogue(digest string) map[string]any {
	countries := []string{"DE", "ES", "FR", "GB", "IT", "US"}
	languages, kinds := map[string]any{}, map[string]any{}
	for _, l := range []string{"de", "en", "es", "fr", "it"} {
		languages[l] = map[string]bool{"roles": true, "similar": true}
	}
	for _, k := range strings.Fields(catalogueKinds) {
		kinds[k] = map[string]any{"level": "declared"}
	}
	for _, k := range strings.Fields(catalogueNational) {
		kinds[k] = map[string]any{"level": "declared", "countries": countries}
	}
	return map[string]any{"contract": "2.0", "engine": map[string]string{"name": "test", "version": "2.0.0"},
		"digest": digest, "model": map[string]string{"name": "test-model", "digest": "sha256:" + strings.Repeat("c", 64)},
		"languages": languages, "countries": countries, "kinds": kinds,
		"limits": map[string]int{"max_body_bytes": 1 << 20, "max_texts": 256, "max_text_chars": 20000,
			"max_total_chars": 20000, "max_candidates": 4096}}
}

func recognizing(t testing.TB, find map[string]string) *words {
	t.Helper()
	w := &words{find: find, digest: "sha256:" + strings.Repeat("a", 64)}
	w.Server = httptest.NewServer(http.HandlerFunc(w.serve))
	t.Cleanup(w.Close)
	return w
}

func (w *words) serve(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/v2/info" {
		w.mu.Lock()
		digest := w.digest
		w.mu.Unlock()
		_ = json.NewEncoder(rw).Encode(theCatalogue(digest))
		return
	}
	var in struct {
		Texts, Kinds []string
		Candidates   [][]struct{ Start, End int }
	}
	body, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(body, &in); err != nil || r.URL.Path != "/v2/analyze" {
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
	for i, text := range in.Texts {
		type found struct {
			Start     int              `json:"start"`
			End       int              `json:"end"`
			Kind      string           `json:"kind"`
			Canonical string           `json:"canonical,omitempty"`
			Parts     []map[string]any `json:"parts,omitempty"`
		}
		findings := []found{}
		if slices.Contains(in.Kinds, "email") {
			for _, at := range emailAddress.FindAllStringIndex(text, -1) {
				start := utf8.RuneCountInString(text[:at[0]])
				findings = append(findings, found{Start: start, End: start + utf8.RuneCountInString(text[at[0]:at[1]]),
					Kind: "email", Canonical: strings.ToLower(text[at[0]:at[1]])})
			}
		}
		for word, kind := range w.find {
			at := strings.Index(text, word)
			if at < 0 || !slices.Contains(in.Kinds, kind) {
				continue
			}
			start := utf8.RuneCountInString(text[:at])
			f := found{Start: start, End: start + utf8.RuneCountInString(word), Kind: kind}
			if kind == "person" {
				rest, past := word, start
				for _, part := range strings.Fields(word) {
					before, after, _ := strings.Cut(rest, part)
					from := past + utf8.RuneCountInString(before)
					rest, past = after, from+utf8.RuneCountInString(part)
					f.Parts = append(f.Parts, map[string]any{"start": from, "end": past, "role": "name"})
				}
			}
			findings = append(findings, f)
		}
		slices.SortFunc(findings, func(a, b found) int { return a.Start - b.Start })
		result := map[string]any{"findings": findings}
		if in.Candidates != nil {
			verdicts := []string{}
			for range in.Candidates[i] {
				verdicts = append(verdicts, "name")
			}
			result["verdicts"] = verdicts
		}
		results = append(results, result)
	}
	_ = json.NewEncoder(rw).Encode(map[string]any{"digest": digest, "results": results})
}

// client is one that holds the catalogue, as after a probe.
func (w *words) client(t testing.TB) *recognizer.Client {
	t.Helper()
	return connected(t, w.URL)
}

// connected is a client of the recognizer at an address, its catalogue read.
func connected(t testing.TB, address string) *recognizer.Client {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	c := recognizer.New(recognizer.Options{Transport: http.DefaultTransport, Address: u, RequestTimeout: 5 * time.Second,
		MaxRequestBytes: 1 << 20})
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatalf("the catalogue: %v", err)
	}
	return c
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
