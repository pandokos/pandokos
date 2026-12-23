package cbdeclare_test

import (
	"context"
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
	client *adminapi.Client
}

func newInstallation(t *testing.T) *installation {
	t.Helper()
	api := apitest.New(t)
	api.DB.CompleteUpgrade(t)
	tn, key := api.Tenant(t, apitest.UniqueName("declare"))
	return &installation{api: api, target: declare.Target{Tenant: tn.ID}, key: key, client: api.Client(key)}
}

func testContext(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return c
}

func (in *installation) plan(t *testing.T, yaml string) declare.Plan {
	t.Helper()
	doc, err := declarer().Parse([]byte("pandokos: v1\nkind: tenant\n" + yaml))
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(in.target); err != nil {
		t.Fatal(err)
	}
	p, err := declarer().Diff(testContext(t), in.client, in.target, doc)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// lines are the lines of the plan about connections.
func lines(p declare.Plan) []string {
	var out []string
	for _, c := range p.Changes {
		if strings.HasPrefix(c.Resource, "connection ") {
			out = append(out, c.Action+" "+c.Resource)
		}
	}
	slices.Sort(out)
	return out
}

func (in *installation) apply(t *testing.T, p declare.Plan) declare.Result {
	t.Helper()
	r, err := p.Apply(testContext(t), in.client)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (in *installation) body(t *testing.T, path string) string {
	t.Helper()
	r := in.api.Do(t, "GET", "/v1/tenants/"+in.target.Tenant+path, in.key, nil, nil)
	if r.Status != 200 {
		t.Fatalf("GET %s: %d %s", path, r.Status, r.Body)
	}
	return string(r.Body)
}

const declared = `service_accounts:
  - name: agent
    roles: [inference]
connections:
  - name: crm
    base_url: https://api.example.test/v1
    scheme: {type: bearer}
    access: {all: false, service_accounts: [agent]}
  - name: billing
    base_url: https://billing.example.test
    scheme: {type: basic, username: alice}
`

// T-1683: create, update, not in document and a conflict on an update that would discard a credential, which makes
// no call; access lists name accounts that the same document creates.
func TestPlanAndApply(t *testing.T) {
	t.Parallel()
	in := newInstallation(t)
	p := in.plan(t, declared)
	if got, want := lines(p), []string{"create connection billing", "create connection crm"}; !slices.Equal(got, want) {
		t.Fatalf("the plan is %v, want %v", got, want)
	}
	in.apply(t, p)
	if got := in.body(t, "/connections/crm"); !strings.Contains(got, `"agent"`) {
		t.Errorf("the access list names no account: %s", got)
	}
	if again := in.plan(t, declared); len(lines(again)) != 0 {
		t.Errorf("a second plan has %v", lines(again))
	}

	if r := in.api.Do(t, "PUT", "/v1/tenants/"+in.target.Tenant+"/connections/crm/credential", in.key, map[string]any{"secret": "value-of-the-declared-crm-01"}, nil); r.Status != 200 {
		t.Fatalf("write: %d %s", r.Status, r.Body)
	}
	update := strings.Replace(declared, "scheme: {type: basic, username: alice}", "scheme: {type: basic, username: bob}\n    description: changed", 1)
	update = strings.Replace(update, "https://api.example.test/v1", "https://api.example.test/v2", 1)
	p = in.plan(t, update)
	if got, want := lines(p), []string{"conflict connection crm", "update connection billing"}; !slices.Equal(got, want) {
		t.Fatalf("the plan is %v, want %v", got, want)
	}
	before := in.body(t, "/connections/crm")
	if r := in.apply(t, p); r.Conflicts != 1 {
		t.Errorf("%d conflicts", r.Conflicts)
	}
	if after := in.body(t, "/connections/crm"); after != before || !strings.Contains(after, `"fingerprint"`) {
		t.Errorf("a conflict changed the connection: %s", after)
	}
	if got := in.body(t, "/connections/billing"); !strings.Contains(got, `"bob"`) || !strings.Contains(got, "changed") {
		t.Errorf("billing was not updated: %s", got)
	}

	p = in.plan(t, "connections: []\n")
	if got, want := lines(p), []string{"not in document connection billing", "not in document connection crm"}; !slices.Equal(got, want) {
		t.Errorf("the plan of an empty list is %v, want %v", got, want)
	}
	in.apply(t, p)
	in.body(t, "/connections/billing")
}

// T-1682 (export) and T-1683: the export has every connection sorted by name, no secret and a line for each stored
// credential left out; applying the export changes nothing.
func TestExport(t *testing.T) {
	t.Parallel()
	in := newInstallation(t)
	in.apply(t, in.plan(t, declared))
	const value = "value-of-the-exported-crm-0001"
	if r := in.api.Do(t, "PUT", "/v1/tenants/"+in.target.Tenant+"/connections/crm/credential", in.key, map[string]any{"secret": value}, nil); r.Status != 200 {
		t.Fatalf("write: %d %s", r.Status, r.Body)
	}
	doc, err := declarer().Export(testContext(t), in.client, in.target)
	if err != nil {
		t.Fatal(err)
	}
	b, err := doc.YAML()
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	billing, crm := strings.Index(text, "name: billing"), strings.Index(text, "name: crm")
	if billing < 0 || crm < 0 || billing > crm {
		t.Errorf("the export does not list every connection by name:\n%s", text)
	}
	if strings.Contains(text, value) || strings.Contains(text, "fingerprint") {
		t.Errorf("the export holds something of the credential:\n%s", text)
	}
	var left []string
	for _, l := range doc.LeftOut {
		if strings.HasPrefix(l, "connection ") {
			left = append(left, l)
		}
	}
	if !slices.Equal(left, []string{"connection crm: credential"}) {
		t.Errorf("left out: %v", doc.LeftOut)
	}
	again, err := declarer().Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	p, err := declarer().Diff(testContext(t), in.client, in.target, again)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range p.Changes {
		if c.Action == "create" || c.Action == "update" || c.Action == "conflict" {
			t.Errorf("export then apply: %s", c.Line())
		}
	}
}

// T-1694: a tenant document that gives connection-user to a service account validates, plans and applies, and the
// exported document names it.
func TestConnectionUserInADocument(t *testing.T) {
	t.Parallel()
	in := newInstallation(t)
	const doc = "service_accounts:\n  - name: caller\n    roles: [connection-user]\n"
	in.apply(t, in.plan(t, doc))
	if got := in.body(t, "/service-accounts"); !strings.Contains(got, `"connection-user"`) {
		t.Errorf("the account has no connection-user: %s", got)
	}
	exported, err := declarer().Export(testContext(t), in.client, in.target)
	if err != nil {
		t.Fatal(err)
	}
	b, err := exported.YAML()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "connection-user") {
		t.Errorf("the export does not name the role:\n%s", b)
	}
}

// T-1683: a description that is left out stays; one that is stated empty is cleared.
func TestDescriptionInADocument(t *testing.T) {
	t.Parallel()
	in := newInstallation(t)
	const entry = "connections:\n  - name: crm\n    base_url: https://api.example.test\n    scheme: {type: bearer}\n"
	in.apply(t, in.plan(t, entry+"    description: the CRM\n"))
	if p := in.plan(t, entry); len(lines(p)) != 0 {
		t.Errorf("a description left out: the plan is %v", lines(p))
	}
	p := in.plan(t, entry+"    description: \"\"\n")
	if got, want := lines(p), []string{"update connection crm"}; !slices.Equal(got, want) {
		t.Fatalf("an empty description: the plan is %v, want %v", got, want)
	}
	in.apply(t, p)
	if got := in.body(t, "/connections/crm"); strings.Contains(got, "the CRM") {
		t.Errorf("the description was not cleared: %s", got)
	}
}

// T-1850: a connection stopped from outside is not enabled by a document: with "enabled: true", or without the
// member, the plan has a conflict that says who stopped it, and the apply makes no call.
func TestStoppedConnectionInADocument(t *testing.T) {
	t.Parallel()
	in := newInstallation(t)
	in.apply(t, in.plan(t, declared))
	stop := func(by string) {
		t.Helper()
		if _, err := in.api.DB.Super(t).Exec(testContext(t), `UPDATE pandokos.connection SET enabled = false, stopped_by = $1,
			stopped_reason = 'a reason', stopped_at = now() WHERE name = 'crm'`, by); err != nil {
			t.Fatal(err)
		}
	}
	stated := strings.Replace(declared, "  - name: crm\n", "  - name: crm\n    enabled: true\n", 1)
	for _, by := range []string{"platform", "organization"} {
		stop(by)
		before := in.body(t, "/connections/crm")
		for what, doc := range map[string]string{"enabled": stated, "without the member": declared} {
			p := in.plan(t, doc)
			if got, want := lines(p), []string{"conflict connection crm"}; !slices.Equal(got, want) {
				t.Fatalf("%s, %s: %v, want %v", by, what, got, want)
			}
			var text string
			for _, c := range p.Changes {
				text += c.Line()
			}
			if !strings.Contains(text, by) {
				t.Errorf("%s, %s: the line does not say who stopped it: %s", by, what, text)
			}
			if r := in.apply(t, p); r.Conflicts != 1 {
				t.Errorf("%s: %d conflicts", what, r.Conflicts)
			}
			if after := in.body(t, "/connections/crm"); after != before {
				t.Errorf("%s: the apply changed the connection: %s", what, after)
			}
		}
		// A document that keeps it disabled says nothing against the stop.
		if got := lines(in.plan(t, strings.Replace(stated, "enabled: true", "enabled: false", 1))); slices.Contains(got, "conflict connection crm") {
			t.Errorf("%s, disabled in the document: %v", by, got)
		}
	}
}
