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
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

const aTenant = "01a26585-fb92-7b66-88b4-da6927b72534"

// stub answers what a test needs and counts what it is asked; any other method of the storage panics.
type stub struct {
	Store
	rows           []Row
	writes, opened int
	writeError     error
}

func (f *stub) Read(context.Context, tenant.ID, string) (*scope.State, Meta, error) {
	return &scope.State{}, Meta{}, nil
}

func (f *stub) Write(context.Context, tenant.ID, string, Meta, *scope.Options,
	func(*scope.State, Meta) (scope.Plan, error), func(store.Tx, Meta, scope.Plan) error) (scope.Plan, Meta, error) {
	f.writes++
	return scope.Plan{}, Meta{}, f.writeError
}

func (f *stub) ByNumber(context.Context, store.Tx, string, []scope.Ref, bool) (Meta, []Row, error) {
	return Meta{ID: "a-scope", Exists: true}, f.rows, nil
}

func (f *stub) Touch(context.Context, store.Tx, []string) error { return nil }

func (f *stub) Open(context.Context, tenant.ID, []Row) (map[scope.Ref]scope.Shown, error) {
	f.opened++
	return map[scope.Ref]scope.Shown{}, nil
}

func server(f Store, logs *bytes.Buffer, record error) *Server {
	return New(Options{Logger: slog.New(slog.NewJSONHandler(logs, nil)), Store: f, Lists: names.Load(),
		Upgraded: func(context.Context, int) (bool, error) { return true, nil },
		InTenant: func(ctx context.Context, _ tenant.ID, fn func(context.Context, store.Tx) error) error {
			return fn(ctx, nil)
		},
		Record: func(context.Context, store.Tx, tenant.ID, audit.Event) error { return record }})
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
	s := server(struct{ Store }{}, &logs, nil)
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
	f := &stub{}
	_, err := server(f, &logs, nil).ProtectTexts(caller(), adminapi.ProtectTextsInput{Tenant: aTenant,
		Body: adminapi.ProtectRequest{Scope: "c", Texts: []adminapi.ProtectText{{Text: "Zanzibar"}}}})
	refusedWith(t, "no recognizer", err, 409, adminapi.ProblemCodeRecognizerNotConfigured)
	if f.writes != 0 || strings.Contains(logs.String(), "Zanzibar") || !strings.Contains(logs.String(), "pseudonymization refused") {
		t.Errorf("%d writes; the log is %s", f.writes, logs.String())
	}
}

func TestNothingIsRestoredWithoutTheRow(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	f := &stub{rows: []Row{{ID: "e", Ref: scope.Ref{Kind: canon.Name, Number: 1}}}}
	failure := errors.New("the row cannot be written")
	out, err := server(f, &logs, failure).RestoreTexts(caller(), adminapi.RestoreTextsInput{Tenant: aTenant,
		Body: adminapi.RestoreRequest{Scope: "c", Texts: []string{"<NAME_1>"}}})
	if out != nil || !errors.Is(err, failure) || f.opened != 0 {
		t.Errorf("answered %v, error %v, %d openings", out != nil, err, f.opened)
	}
}

func TestAWriteRefusedTwiceIsBusy(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	f := &stub{writeError: &RepeatedError{Constraint: "a_key"}}
	_, err := server(f, &logs, nil).RegisterPeople(caller(), adminapi.RegisterPeopleInput{Tenant: aTenant,
		Body: adminapi.RegisterRequest{Scope: "c", People: []adminapi.DeclaredPerson{{ID: "p"}}}})
	refusedWith(t, "a repeated write", err, 503, adminapi.ProblemCodeScopeBusy)
	if f.writes != 2 || !strings.Contains(logs.String(), `"constraint":"a_key"`) {
		t.Errorf("%d writes; the log is %s", f.writes, logs.String())
	}
}

func TestWithoutAStorageNothingIsServed(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	_, err := server(nil, &logs, nil).GetPseudonymizationSettings(caller(),
		adminapi.GetPseudonymizationSettingsInput{Tenant: aTenant})
	refusedWith(t, "no storage", err, 503, adminapi.ProblemCodeUnavailable)
}
