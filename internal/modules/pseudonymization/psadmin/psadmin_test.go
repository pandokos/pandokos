package psadmin

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

const aTenant = "01a26585-fb92-7b66-88b4-da6927b72534"

// stub answers what a test needs and counts what it is asked; any other method of the storage panics.
type stub struct {
	Store
	writes     int
	writeError error
}

func (f *stub) Read(context.Context, tenant.ID, string) (*scope.State, psstore.Meta, error) {
	return &scope.State{}, psstore.Meta{}, nil
}

func (f *stub) Write(context.Context, tenant.ID, string, psstore.Meta, bool, psstore.Plan, psstore.Audit) (scope.Plan, psstore.Meta, error) {
	f.writes++
	return scope.Plan{}, psstore.Meta{}, f.writeError
}

func server(f Store, logs *bytes.Buffer) *Server {
	return New(Options{Logger: slog.New(slog.NewJSONHandler(logs, nil)), Store: f, Lists: names.Load(),
		Upgraded: func(context.Context, int) (bool, error) { return true, nil },
		Record:   func(context.Context, store.Tx, tenant.ID, audit.Event) error { return nil }})
}

func caller() context.Context { return authz.WithPrincipal(context.Background(), authz.Principal{}) }

func refusedWith(t *testing.T, what string, err error, status int, code adminapi.ProblemCode) {
	t.Helper()
	var re *adminapi.RequestError
	if !errors.As(err, &re) || re.Status != status || re.Code != code {
		t.Errorf("%s: %v, want %d %s", what, err, status, code)
	}
}

// What a rule refuses is refused before the storage is asked: the stub would panic.
func TestRefusedBeforeTheStorage(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	s := server(struct{ Store }{}, &logs)
	long := strings.Repeat("a", 20000)
	_, err := s.CheckTexts(caller(), adminapi.CheckTextsInput{Tenant: aTenant,
		Body: adminapi.CheckRequest{Scope: "c", Texts: []string{long, long, long, "b"}}})
	refusedWith(t, "too many characters", err, 400, adminapi.ProblemCodeInvalidRequest)
	_, err = s.EraseValues(caller(), adminapi.EraseValuesInput{Tenant: aTenant,
		Body: adminapi.EraseRequest{Scope: "c", All: true, People: []string{"p"}}})
	refusedWith(t, "two selectors", err, 400, adminapi.ProblemCodeInvalidRequest)
	_, err = s.RetireScope(caller(), adminapi.RetireScopeInput{Tenant: aTenant,
		Body: adminapi.RetireRequest{Scope: "c", Into: "c"}})
	refusedWith(t, "a scope into itself", err, 400, adminapi.ProblemCodeInvalidRequest)
	_, err = s.RegisterPeople(caller(), adminapi.RegisterPeopleInput{Tenant: aTenant, Body: adminapi.RegisterRequest{Scope: "c",
		People: []adminapi.DeclaredPerson{{ID: "p", Others: []adminapi.LabelledValue{{Label: "NAME", Value: "secret-value"}}}}}})
	refusedWith(t, "a reserved label", err, 400, adminapi.ProblemCodeInvalidRequest)
	if strings.Contains(logs.String(), "secret-value") {
		t.Error("a line holds a value")
	}
}

func TestWithoutARecognizerNothingIsProtected(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	// A policy that lists a kind needs the recognizer; with no policy only known values are replaced.
	p := policy.Normalize(policy.Policy{Name: "main", Kinds: []canon.Kind{"person"}})
	f := &policied{applied: psstore.Applied{Source: psstore.SourceDefault, ID: "id", Version: 1, Policy: &p}}
	_, err := server(f, &logs).ProtectTexts(caller(), adminapi.ProtectTextsInput{Tenant: aTenant,
		Body: adminapi.ProtectRequest{Scope: "c", Texts: []adminapi.ProtectText{{Text: "Zanzibar"}}}})
	refusedWith(t, "no recognizer", err, 409, adminapi.ProblemCodeRecognizerNotConfigured)
	if f.writes != 0 || strings.Contains(logs.String(), "Zanzibar") || !strings.Contains(logs.String(), "pseudonymization refused") {
		t.Errorf("%d writes; the log is %s", f.writes, logs.String())
	}
}

// The scope that changed under a call is computed again three times in all, and then the call is busy.
func TestAChangingScopeIsBusy(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	f := &stub{writeError: psstore.ErrChanged}
	_, err := server(f, &logs).RegisterPeople(caller(), adminapi.RegisterPeopleInput{Tenant: aTenant,
		Body: adminapi.RegisterRequest{Scope: "c", People: []adminapi.DeclaredPerson{{ID: "p"}}}})
	refusedWith(t, "a scope that keeps changing", err, 503, adminapi.ProblemCodeScopeBusy)
	if f.writes != 3 {
		t.Errorf("%d writes, want 3", f.writes)
	}
}
