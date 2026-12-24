package sdk

// The gateway of these suites has the real protection of calls, the module's gateway part, over a store in memory
// and a fake recognizer. One service account follows a policy; every other one has none. The adapter between the
// gateway and the module is that of the binary (cmd/pandokos/serve_pseudonymization.go), which no test can import.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/test/testutil"
)

// The key of the protected account, and its values, all invented.
var (
	protectedKey = func() string {
		k, _, _, err := authn.Generate(authn.KindTenant)
		if err != nil {
			panic(err)
		}
		return k.Reveal()
	}()
	protectedName  = "Anna"
	protectedEmail = strings.Join([]string{"anna.prova", "esempio.test"}, "@")
)

const (
	protectedAccount = "01990000-0000-7000-8000-000000000001"
	// maxProtected bounds the characters of one call, so that a test can pass the limit.
	maxProtected = 20_000
	// recognizerDown is a text the fake recognizer fails on; unrecorded is a scope whose audit row cannot be written.
	recognizerDown = "recognizer-down"
	unrecorded     = "unrecorded"
)

func protectedPrincipal() authz.Principal {
	p := testutil.InferencePrincipal()
	p.ID, p.KeyID = protectedAccount, "p"+strings.Repeat("b", 16)
	return p
}

// memStore holds the scopes of the calls in memory.
type memStore struct {
	mu     sync.Mutex
	scopes map[string]*scope.State
}

var _ psgateway.Store = (*memStore)(nil)

func (m *memStore) AppliedPolicy(_ context.Context, _ tenant.ID, account string) (psstore.Applied, error) {
	if account != protectedAccount {
		return psstore.Applied{Source: psstore.SourceNone}, nil
	}
	return psstore.Applied{Source: "binding", ID: "sdk", Version: 1, Policy: &policy.Policy{Name: "sdk",
		Kinds: []canon.Kind{canon.Email, canon.Name}, OrdinaryWords: "second_sign", Unreadable: "refuse", Analyse: "all",
		ScopeRequired: true}}, nil
}

func (m *memStore) state(name string) *scope.State {
	if s := m.scopes[name]; s != nil {
		return s
	}
	return &scope.State{Lists: names.Load(), Options: scope.Options{Restore: canon.Normalized}}
}

func (m *memStore) meta(name string) psstore.Meta {
	_, ok := m.scopes[name]
	return psstore.Meta{ID: name, Exists: ok}
}

func (m *memStore) Read(_ context.Context, _ tenant.ID, name string) (*scope.State, psstore.Meta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state(name), m.meta(name), nil
}

func (m *memStore) Write(_ context.Context, _ tenant.ID, name string, _ psstore.Meta, _ bool, plan psstore.Plan,
	_ psstore.Audit,
) (scope.Plan, psstore.Meta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state(name)
	p, err := plan(s, m.meta(name))
	if err != nil {
		return scope.Plan{}, psstore.Meta{}, err
	}
	s.Apply(p)
	m.scopes[name] = s
	return p, m.meta(name), nil
}

func (m *memStore) TouchUsed(context.Context, tenant.ID, psstore.Meta, []scope.Ref) error { return nil }

func (m *memStore) RecordRestoration(_ context.Context, _ tenant.ID, _, _, scopeID, _ string, _ []string) error {
	if scopeID == unrecorded {
		return errors.New("the audit row cannot be written")
	}
	return nil
}

func (m *memStore) RecordExemptTraffic(context.Context, tenant.ID, string, string, string) error {
	return nil
}

// fakeRecognizer finds the protected name, as a person.
func fakeRecognizer(t *testing.T) *recognizer.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Texts []string }
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &in); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		results := []any{}
		for _, text := range in.Texts {
			if strings.Contains(text, recognizerDown) {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			spans := []any{}
			if i := strings.Index(text, protectedName+"."); i >= 0 {
				start := utf8.RuneCountInString(text[:i])
				spans = append(spans, map[string]any{"start": start, "end": start + utf8.RuneCountInString(protectedName), "kind": "person", "score": 0.99})
			}
			results = append(results, map[string]any{"spans": spans})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": map[string]string{"name": "test-model", "digest": "sha256:" + strings.Repeat("a", 64)}, "results": results})
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return recognizer.New(recognizer.Options{Transport: srv.Client().Transport, Address: u, RequestTimeout: 5 * time.Second, MaxRequestBytes: 1 << 20})
}

// newProtection is the port a gateway of these suites is given.
func newProtection(t *testing.T) gateway.Pseudonymizer {
	t.Helper()
	return protection{psgateway.New(psgateway.Options{Store: &memStore{scopes: map[string]*scope.State{}}, Lists: names.Load(),
		Recognizer: fakeRecognizer(t), MaxCharacters: maxProtected})}
}

type protection struct{ gw *psgateway.Gateway }

func (a protection) Begin(ctx context.Context, c gateway.ProtectedCall) (gateway.Protection, error) {
	call := psgateway.Call{
		Tenant: c.Principal.TenantID, Account: accountOf(c.Principal), RequestID: c.RequestID, Provider: c.Provider,
		Model: c.Model, Operation: c.Operation, Scope: c.Scope, Marker: c.Marker, Unreadable: c.Unreadable,
		KeptAtProvider: c.KeptAtProvider, Reasoning: c.Reasoning, Searched: c.Searched, Metadata: c.Metadata,
		Fallbacks: c.Fallbacks, Unprotectable: c.Unprotectable,
		Texts: make([]psgateway.Input, len(c.Texts)), Identifiers: make([]psgateway.Identifier, len(c.Identifiers)),
	}
	for i, x := range c.Texts {
		call.Texts[i] = psgateway.Input{Value: x.Value}
	}
	for i, id := range c.Identifiers {
		call.Identifiers[i] = psgateway.Identifier{Member: id.Member, Value: id.Value}
	}
	s, err := a.gw.Begin(ctx, call)
	if err != nil {
		var refusal *psgateway.Refusal
		if errors.As(err, &refusal) {
			return nil, &gateway.ProtectionRefusal{Code: family.ErrorCode(refusal.Code), Reason: refusal.Reason, Member: refusal.Member}
		}
		return nil, err
	}
	return protectedSession{s}, nil
}

func (a protection) MayProtect(ctx context.Context, p authz.Principal) bool {
	return a.gw.MayProtect(ctx, p.TenantID, accountOf(p))
}

func accountOf(p authz.Principal) string {
	if p.Kind == authz.KindServiceAccount {
		return p.ID
	}
	return ""
}

type protectedSession struct{ s *psgateway.Session }

func (s protectedSession) State() gateway.ProtectionState {
	return gateway.ProtectionState(s.s.State())
}

func (s protectedSession) Texts() []string {
	if s.State() != gateway.ProtectionProtected {
		return nil
	}
	return s.s.Texts()
}

func (s protectedSession) NewText(kind family.TextKind, echo bool) family.TextRestorer {
	if s.State() != gateway.ProtectionProtected {
		return nil
	}
	return s.s.NewText(kind == family.Document, echo)
}

func (s protectedSession) Report() gateway.ProtectionReport {
	r := s.s.Report()
	return gateway.ProtectionReport{
		ValuesProtected: r.ValuesProtected, TokensRestored: r.Restored + r.Bare,
		TokensNotRestored: r.Unknown + r.Incomplete, NotRestored: r.NotRestored, Held: r.Held,
	}
}

func (s protectedSession) End(ctx context.Context, delivered bool) error {
	return s.s.End(ctx, delivered)
}
