package psdeclare_test

// The member pseudonymization against an installation (sprint.md §6.17): T-2008.

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/test/apitest"
)

type installation struct {
	api    *apitest.API
	target declare.Target
	key    string
}

func newInstallation(t *testing.T, complete bool) *installation {
	t.Helper()
	api := apitest.New(t)
	if complete {
		api.DB.CompleteUpgrade(t)
	}
	tn, key := api.Tenant(t, apitest.UniqueName("declare"))
	return &installation{api: api, target: declare.Target{Tenant: tn.ID}, key: key}
}

func testContext(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return c
}

func (in *installation) diff(t *testing.T, key, yaml string) (declare.Plan, error) {
	t.Helper()
	doc, err := declarer().Parse([]byte("pandokos: v1\nkind: tenant\n" + yaml))
	if err != nil {
		t.Fatal(err)
	}
	return declarer().Diff(testContext(t), in.api.Client(key), in.target, doc)
}

func (in *installation) plan(t *testing.T, yaml string) declare.Plan {
	t.Helper()
	p, err := in.diff(t, in.key, yaml)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (in *installation) apply(t *testing.T, p declare.Plan) {
	t.Helper()
	if _, err := p.Apply(testContext(t), in.api.Client(in.key)); err != nil {
		t.Fatal(err)
	}
}

// lines are the actions and resources of the lines of the member, in the order of the plan.
func lines(p declare.Plan) []string {
	var out []string
	for _, c := range p.Changes {
		if strings.HasPrefix(c.Resource, "pseudonymization_") {
			out = append(out, c.Action+" "+c.Resource)
		}
	}
	return out
}

// line is the line of a resource, empty when the plan has none.
func line(p declare.Plan, resource string) string {
	for _, c := range p.Changes {
		if c.Resource == resource {
			return c.Line()
		}
	}
	return ""
}

func (in *installation) do(t *testing.T, method, path string, body any) string {
	t.Helper()
	r := in.api.Do(t, method, "/v1/tenants/"+in.target.Tenant+path, in.key, body, nil)
	if r.Status >= 300 {
		t.Fatalf("%s %s: %d %q", method, path, r.Status, r.Problem())
	}
	return string(r.Body)
}

func (in *installation) account(t *testing.T, name string) string {
	t.Helper()
	l, err := in.api.Client(in.key).ListServiceAccounts(testContext(t), adminapi.ListServiceAccountsInput{Tenant: in.target.Tenant, Name: name})
	if err != nil || len(l.Items) != 1 {
		t.Fatalf("the account %s: %v", name, err)
	}
	return l.Items[0].ID
}

// caller is the key of a new service account whose custom role holds these permissions.
func (in *installation) caller(t *testing.T, permissions []string) string {
	t.Helper()
	role := in.api.CustomRole(t, in.target.Tenant, permissions...)
	sa, err := in.api.Client(in.key).CreateServiceAccount(testContext(t), adminapi.CreateServiceAccountInput{Tenant: in.target.Tenant,
		Body: adminapi.ServiceAccountCreate{Name: apitest.UniqueName("caller"), Roles: []string{role}}})
	if err != nil {
		t.Fatal(err)
	}
	r := in.api.Do(t, "POST", "/v1/tenants/"+in.target.Tenant+"/virtual-keys", in.key, map[string]any{"service_account_id": sa.ID}, nil)
	var key struct {
		Secret string `json:"secret"`
	}
	if r.Status != http.StatusCreated {
		t.Fatalf("a key: %d %q", r.Status, r.Problem())
	}
	r.JSON(t, &key)
	return key.Secret
}

// The values that no line may hold.
const (
	canaryTerm       = "Zzcanaryterm"
	canaryAllow      = "Zzcanaryallow"
	canaryExpression = "Zzcanaryexpr-[0-9]{4}"
)

const declared = `service_accounts:
  - name: intake
  - name: pages
  - name: other
pseudonymization:
  policies:
    - name: standard
      default: true
      kinds: [email, phone]
      labels: it
      terms:
        - {label: PROJECT, values: [` + canaryTerm + `, Boreale]}
      patterns:
        - {label: PRACTICE, expression: '` + canaryExpression + `'}
      allow: ["` + canaryAllow + `"]
    - name: strict
      kinds: []
      service_accounts: [intake]
  exempt_service_accounts: [pages]
`

func noCanary(t *testing.T, what, text string) {
	t.Helper()
	for _, c := range []string{canaryTerm, canaryAllow, "Zzcanaryexpr"} {
		if strings.Contains(strings.ToLower(text), strings.ToLower(c)) {
			t.Errorf("%s holds a value of the content", what)
		}
	}
}

func all(p declare.Plan) string {
	return strings.Join(p.Preview().Lines, "\n")
}

// T-2008: create, with the accounts that the same document creates; applied twice changes nothing; a replacement
// with its members, counts, labels and weakening; a policy not in the document is left; no line holds a value.
func TestPlanAndApply(t *testing.T) {
	t.Parallel()
	in := newInstallation(t, true)
	p := in.plan(t, declared)
	want := []string{"create pseudonymization_policy strict", "create pseudonymization_policy standard",
		"create pseudonymization_binding intake", "create pseudonymization_binding pages"}
	if got := lines(p); !slices.Equal(got, want) {
		t.Fatalf("the plan is %v, want %v", got, want)
	}
	noCanary(t, "the plan", all(p))
	for _, w := range []string{"PRACTICE", "PROJECT", "terms 2", "weakens: kinds"} {
		if !strings.Contains(line(p, "pseudonymization_policy standard"), w) {
			t.Errorf("the line of standard lacks %q: %s", w, line(p, "pseudonymization_policy standard"))
		}
	}
	in.apply(t, p)
	if got := in.do(t, "GET", "/pseudonymization/policies/strict", nil); !strings.Contains(got, `"kinds":[]`) {
		t.Errorf("kinds [] were not written as none: %s", got)
	}
	if again := in.plan(t, declared); len(lines(again)) != 0 {
		t.Errorf("a second plan has %v: %s", lines(again), all(again))
	}

	changed := strings.Replace(declared, "Boreale]}", "Boreale, "+canaryTerm+"2]}", 1)
	changed = strings.Replace(changed, "kinds: [email, phone]", "kinds: [email]", 1)
	p = in.plan(t, changed)
	got := line(p, "pseudonymization_policy standard")
	for _, w := range []string{"update", "kinds", "terms 2 \u2192 3", "weakens: kinds"} {
		if !strings.Contains(got, w) {
			t.Errorf("the line lacks %q: %s", w, got)
		}
	}
	if strings.Contains(got, "allow") || len(lines(p)) != 1 {
		t.Errorf("the plan says more than changed: %s", all(p))
	}
	noCanary(t, "the plan of a change", all(p))
	in.apply(t, p)

	p = in.plan(t, "pseudonymization:\n  policies:\n    - {name: standard, default: true, kinds: [email]}\n")
	if got := line(p, "pseudonymization_policy strict"); got != "not in document pseudonymization_policy strict" {
		t.Errorf("a policy not in the document: %q", got)
	}
}

// T-2008: the default moves in one call, the new default last; the old one is not made weaker on the way.
func TestTheDefaultMoves(t *testing.T) {
	t.Parallel()
	in := newInstallation(t, true)
	const two = "pseudonymization:\n  policies:\n    - {name: aaa, default: %s, kinds: [email]}\n    - {name: bbb, default: %s, kinds: [email, phone]}\n"
	doc := func(a, b string) string {
		return strings.Replace(strings.Replace(two, "%s", a, 1), "%s", b, 1)
	}
	in.apply(t, in.plan(t, doc("true", "false")))
	p := in.plan(t, doc("false", "true"))
	if got, want := lines(p), []string{"update pseudonymization_policy bbb"}; !slices.Equal(got, want) {
		t.Fatalf("the plan is %v, want %v: %s", got, want, all(p))
	}
	if strings.Contains(all(p), "weakens") {
		t.Errorf("moving the default to a stricter policy weakens nothing: %s", all(p))
	}
	writer := in.caller(t, writerPermissions(t, in, "pseudonymization_policy:read", "pseudonymization_policy:write"))
	q, err := in.diff(t, writer, doc("false", "true"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Apply(testContext(t), in.api.Client(writer)); err != nil {
		t.Fatalf("who may not weaken moves the default to a stricter policy: %v", err)
	}
	if again := in.plan(t, doc("false", "true")); len(lines(again)) != 0 {
		t.Errorf("a second plan has %v", lines(again))
	}
}

// writerPermissions are those of the built-in role read-only but the module's, and those given.
func writerPermissions(t *testing.T, in *installation, more ...string) []string {
	t.Helper()
	me, err := in.api.Client(in.key).ListRoles(testContext(t), adminapi.ListRolesInput{Tenant: in.target.Tenant})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range me.Items {
		if r.Name != "read-only" {
			continue
		}
		for _, p := range r.Permissions {
			if !strings.HasPrefix(p, "pseudonymization") {
				out = append(out, p)
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no permissions of read-only")
	}
	return append(out, more...)
}

// T-2008: a binding and an exemption made by hand and not in the member are cleared, and refused as a weakening to
// who may not; a document without the member clears nothing.
func TestByHandIsCleared(t *testing.T) {
	t.Parallel()
	in := newInstallation(t, true)
	in.apply(t, in.plan(t, declared))
	in.do(t, "PUT", "/pseudonymization/accounts/"+in.account(t, "other"), map[string]any{"policy": "strict"})
	without := "service_accounts:\n  - name: intake\n"
	if p := in.plan(t, without); len(lines(p)) != 0 {
		t.Errorf("a document without the member has %v", lines(p))
	}
	// Strict protects nothing here, so clearing its binding weakens nothing; clearing the binding of an account to a
	// policy with a term does.
	in.do(t, "PUT", "/pseudonymization/policies/byhand", map[string]any{"kinds": []string{"email", "phone"},
		"terms": []any{map[string]any{"label": "PROJECT", "values": []string{canaryTerm + "3"}}}})
	in.do(t, "PUT", "/pseudonymization/accounts/"+in.account(t, "intake"), map[string]any{"policy": "byhand"})
	p := in.plan(t, declared)
	if got := line(p, "pseudonymization_binding other"); !strings.Contains(got, "clear") {
		t.Errorf("the binding made by hand: %q", got)
	}
	got := line(p, "pseudonymization_binding intake")
	if !strings.Contains(got, "strict") || !strings.Contains(got, "weakens") {
		t.Errorf("the binding changed by hand: %q", got)
	}
	noCanary(t, "the plan", all(p))
	writer := in.caller(t, writerPermissions(t, in, "pseudonymization_policy:read", "pseudonymization_policy:write"))
	q, err := in.diff(t, writer, declared)
	if err != nil {
		t.Fatal(err)
	}
	r, err := q.Apply(testContext(t), in.api.Client(writer))
	if err == nil || !strings.Contains(err.Error(), "weakening_refused") {
		t.Fatalf("who may not weaken: %v", err)
	}
	noCanary(t, "the refusal", err.Error()+strings.Join(r.Lines, "\n"))
	in.apply(t, in.plan(t, declared))
	if again := in.plan(t, declared); len(lines(again)) != 1 { // byhand is left
		t.Errorf("a second plan has %v", lines(again))
	}
	list := in.do(t, "GET", "/pseudonymization/bindings", nil)
	if strings.Contains(list, `"other"`) || !strings.Contains(list, `"pages"`) || strings.Contains(list, "byhand") {
		t.Errorf("the bindings are %s", list)
	}
	// The exemption made by hand, and left out of the member.
	noExempt := strings.Replace(declared, "  exempt_service_accounts: [pages]\n", "", 1)
	p = in.plan(t, noExempt)
	if got := line(p, "pseudonymization_binding pages"); !strings.Contains(got, "clear") || strings.Contains(got, "weakens") {
		t.Errorf("clearing an exemption: %q", got)
	}
}

// T-2008: an account that neither the tenant nor the document has is an error of the document with its place.
func TestUnknownAccount(t *testing.T) {
	t.Parallel()
	in := newInstallation(t, true)
	for yaml, place := range map[string]string{
		"pseudonymization:\n  policies:\n    - {name: a, service_accounts: [nobody]}\n": "policies[0].service_accounts",
		"pseudonymization:\n  exempt_service_accounts: [nobody]\n":                      "exempt_service_accounts",
	} {
		_, err := in.diff(t, in.key, yaml)
		if err == nil || !strings.Contains(err.Error(), place) || !strings.Contains(err.Error(), "nobody") {
			t.Errorf("an unknown account: %v", err)
		}
	}
}

func (in *installation) export(t *testing.T, key string) (string, []string) {
	t.Helper()
	doc, err := declarer().Export(testContext(t), in.api.Client(key), in.target)
	if err != nil {
		t.Fatal(err)
	}
	b, err := doc.YAML()
	if err != nil {
		t.Fatal(err)
	}
	return string(b), doc.LeftOut
}

func leftOfModule(left []string) []string {
	return slices.DeleteFunc(slices.Clone(left), func(s string) bool { return !strings.HasPrefix(s, "pseudonymization") })
}

// T-2008: the export with the content, which applied changes nothing; without the permission of the content the
// member is left out and named.
func TestExport(t *testing.T) {
	t.Parallel()
	in := newInstallation(t, true)
	if doc, left := in.export(t, in.key); strings.Contains(doc, "pseudonymization:") || len(leftOfModule(left)) != 0 {
		t.Errorf("a tenant with no policy: %v", left)
	}
	in.apply(t, in.plan(t, declared))
	doc, left := in.export(t, in.key)
	for _, w := range []string{canaryTerm, canaryAllow, "Zzcanaryexpr", "kinds: []", "exempt_service_accounts", "intake"} {
		if !strings.Contains(doc, w) {
			t.Errorf("the export lacks %q", w)
		}
	}
	if len(leftOfModule(left)) != 0 {
		t.Errorf("left out %v", left)
	}
	p, err := declarer().Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := declarer().Diff(testContext(t), in.api.Client(in.key), in.target, p)
	if err != nil || len(lines(plan)) != 0 {
		t.Errorf("the export applied: %v %v", lines(plan), err)
	}

	for name, key := range map[string]string{
		"read without write": in.caller(t, writerPermissions(t, in, "pseudonymization_policy:read")),
		"no permission":      in.caller(t, writerPermissions(t, in)),
	} {
		doc, left := in.export(t, key)
		noCanary(t, name+": the export", doc+strings.Join(left, "\n"))
		if strings.Contains(doc, "\npseudonymization:") || len(leftOfModule(left)) != 1 || !strings.Contains(leftOfModule(left)[0], "may not") {
			t.Errorf("%s: left out %v", name, left)
		}
		if p, err := in.diff(t, key, "service_accounts:\n  - name: intake\n"); err != nil || len(lines(p)) != 0 {
			t.Errorf("%s: a document without the member: %v", name, err)
		} else if _, err := p.Apply(testContext(t), in.api.Client(key)); err != nil {
			t.Errorf("%s: apply without the member: %v", name, err)
		}
		_, err := in.diff(t, key, declared)
		if err == nil || !strings.Contains(err.Error(), "pseudonymization: the caller may not read") {
			t.Errorf("%s: with the member: %v", name, err)
		}
	}
}

// T-2008: with a pending upgrade a document without the member works; with the member the refusal names the cause.
func TestPendingUpgrade(t *testing.T) {
	t.Parallel()
	in := newInstallation(t, false)
	without := "service_accounts:\n  - name: intake\n"
	in.apply(t, in.plan(t, without))
	if doc, _ := in.export(t, in.key); !strings.Contains(doc, "intake") {
		t.Error("the export lacks the account")
	}
	p := in.plan(t, "pseudonymization:\n  policies:\n    - {name: a, kinds: [email, name]}\n")
	if _, err := p.Apply(testContext(t), in.api.Client(in.key)); err == nil || !strings.Contains(err.Error(), "upgrade_pending") {
		t.Errorf("with the member: %v", err)
	}
}

// T-2008: a content that cannot be read does not break a document without the member; with the member the policy is
// written again, which weakens; the export leaves the member out and names why.
func TestUnreadableContent(t *testing.T) {
	t.Parallel()
	in := newInstallation(t, true)
	in.apply(t, in.plan(t, declared))
	if _, err := in.api.Super(t).Exec(testContext(t), `UPDATE pandokos.pseudonymization_policy
		SET sealed = set_byte(sealed, 20, (get_byte(sealed, 20) + 1) % 256) WHERE tenant_id = $1::uuid AND name = 'standard'`,
		in.target.Tenant); err != nil {
		t.Fatal(err)
	}
	if p := in.plan(t, "service_accounts:\n  - name: intake\n"); len(lines(p)) != 0 {
		t.Errorf("a document without the member has %v", lines(p))
	}
	doc, left := in.export(t, in.key)
	if strings.Contains(doc, "\npseudonymization:") || len(leftOfModule(left)) != 1 || !strings.Contains(leftOfModule(left)[0], "standard") {
		t.Errorf("the export: left out %v", left)
	}
	p := in.plan(t, declared)
	got := line(p, "pseudonymization_policy standard")
	if !strings.Contains(got, "update") || !strings.Contains(got, "content_unknown") {
		t.Errorf("the line is %q", got)
	}
	noCanary(t, "the plan", all(p))
	in.apply(t, p)
	if again := in.plan(t, declared); len(lines(again)) != 0 {
		t.Errorf("a second plan has %v", lines(again))
	}
}
