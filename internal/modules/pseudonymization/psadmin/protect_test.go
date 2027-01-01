package psadmin

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// AppliedPolicy makes the stub of the other tests one of a vault with no policy.
func (f *stub) AppliedPolicy(context.Context, tenant.ID, string) (psstore.Applied, error) {
	return psstore.Applied{Source: psstore.SourceNone}, nil
}

// policied answers the policy of an account and, when a call writes, computes it again on another state of the scope,
// as a write does when the scope changed between the read and the lock.
type policied struct {
	stub
	applied  psstore.Applied
	accounts []string
	changed  *scope.State
}

func (f *policied) AppliedPolicy(_ context.Context, _ tenant.ID, account string) (psstore.Applied, error) {
	f.accounts = append(f.accounts, account)
	return f.applied, nil
}

func (f *policied) Write(_ context.Context, _ tenant.ID, _ string, meta psstore.Meta, _ bool, plan psstore.Plan,
	_ psstore.Audit) (scope.Plan, psstore.Meta, error) {
	f.writes++
	p, err := plan(f.changed, meta)
	return p, meta, err
}

// counting counts what a call asks of package detect.
type counting struct {
	detect.Pipeline
	scans, finds *int
}

func (c *counting) Scan(views []jsontext.View, rules *policy.Compiled) (detect.Scanned, error) {
	*c.scans++
	return c.Pipeline.Scan(views, rules)
}

func (c *counting) Find(views []jsontext.View, spans detect.Spans, scanned detect.Scanned, known scope.Known,
	near func(string) bool) ([][]scope.Found, []jsontext.View, detect.Report) {
	*c.finds++
	return c.Pipeline.Find(views, spans, scanned, known, near)
}

func emailPolicy(expression string) psstore.Applied {
	p := policy.Normalize(policy.Policy{Name: "main", Kinds: []canon.Kind{},
		Content: policy.Content{Patterns: []policy.Pattern{{Label: "PRACTICE", Expression: expression}}}})
	return psstore.Applied{Source: psstore.SourceDefault, ID: "id", Version: 1, Policy: &p}
}

// T-2015: the patterns run once a call. A call whose scope changes between the read and the lock is computed twice
// and the texts are scanned once; the answer is that of the second computation. Each computation has a value to make,
// and so finds twice: the second time what it made is looked for in every text.
func TestThePatternsRunOnce(t *testing.T) {
	t.Parallel()
	const mail = "zeta@example.com"
	changed := &scope.State{}
	changed.Apply(scope.Plan{Entries: []scope.NewEntry{{Kind: canon.Email, Number: 7,
		Key: canon.Key(canon.Email, canon.Normalized, mail), Shown: mail}}})
	f := &policied{applied: emailPolicy("PR-[0-9]{6}"), changed: changed}
	var logs bytes.Buffer
	s := server(f, &logs)
	var scans, finds int
	s.newFinder = func() finder {
		return &counting{Pipeline: detect.Pipeline{}, scans: &scans, finds: &finds}
	}
	out, err := s.ProtectTexts(caller(), adminapi.ProtectTextsInput{Tenant: aTenant,
		Body: adminapi.ProtectRequest{Scope: "c", Texts: []adminapi.ProtectText{{Text: "a " + mail + " PR-123456"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if scans != 1 || finds != 4 || f.writes != 1 {
		t.Errorf("%d scans, %d findings, %d writes", scans, finds, f.writes)
	}
	if out.Texts[0].Text != "a <EMAIL_7> <PRACTICE_1>" || out.Policy != "main" {
		t.Errorf("the answer is not that of the second computation: %q under %q", out.Texts[0].Text, out.Policy)
	}
}

// The policy read is that of the service account of the call; a user has none of its own.
func TestThePolicyIsReadForTheCaller(t *testing.T) {
	t.Parallel()
	tid, err := tenant.ParseID(aTenant)
	if err != nil {
		t.Fatal(err)
	}
	const account = "01a26585-fb92-7b66-88b4-da6927b72535"
	f := &policied{applied: emailPolicy("PR-[0-9]{6}"), changed: &scope.State{}}
	var logs bytes.Buffer
	s := server(f, &logs)
	for _, p := range []authz.Principal{
		{Kind: authz.KindServiceAccount, ID: account, TenantID: tid},
		{Kind: authz.KindUser, ID: account, TenantID: tid},
	} {
		if _, err := s.ProtectTexts(authz.WithPrincipal(context.Background(), p), adminapi.ProtectTextsInput{Tenant: aTenant,
			Body: adminapi.ProtectRequest{Scope: "c", Texts: []adminapi.ProtectText{{Text: "nothing here"}}}}); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.accounts) != 2 || f.accounts[0] != account || f.accounts[1] != "" {
		t.Errorf("the accounts asked for: %v", f.accounts)
	}
}

// A policy whose expression this binary does not accept refuses the call: nothing is computed, and neither the line
// nor the error holds the expression.
func TestAnExpressionThatDoesNotCompile(t *testing.T) {
	t.Parallel()
	const expression = "zanzibar.*"
	f := &policied{applied: emailPolicy(expression)}
	var logs bytes.Buffer
	s := New(Options{Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Store: f,
		Upgraded: func(context.Context, int) (bool, error) { return true, nil }})
	_, err := s.ProtectTexts(caller(), adminapi.ProtectTextsInput{Tenant: aTenant,
		Body: adminapi.ProtectRequest{Scope: "c", Texts: []adminapi.ProtectText{{Text: "a text"}}}})
	refusedWith(t, "an expression that does not compile", err, 409, adminapi.ProblemCodePolicyUnusable)
	if !strings.Contains(logs.String(), `"cause":"expression"`) || !strings.Contains(logs.String(), "pseudonymization policy unusable") ||
		strings.Contains(logs.String()+err.Error(), "zanzibar") || f.writes != 0 {
		t.Errorf("the log: %s", logs.String())
	}
}

// A call that the expressions of its policy would take too long over is refused as one with texts too long.
func TestTooMuchToScan(t *testing.T) {
	t.Parallel()
	var refused *adminapi.RequestError
	if err := problemOf(detect.ErrTooMuch); !errors.As(err, &refused) || refused.Status != http.StatusBadRequest ||
		refused.Code != adminapi.ProblemCodeInvalidRequest || len(refused.Fields) != 1 || refused.Fields[0].Field != "texts" {
		t.Errorf("%v", err)
	}
}
