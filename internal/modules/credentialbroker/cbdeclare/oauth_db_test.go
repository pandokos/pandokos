package cbdeclare_test

import (
	"slices"
	"strings"
	"testing"
)

const declaredOAuth = `connections:
  - name: crm
    base_url: https://api.example.test/v1
    scheme:
      type: oauth2_client_credentials
      token_url: https://auth.example.test/token
      client_id: client-1
      scopes: [read, write]
`

// T-1775: a document with the client-credentials type validates, plans and applies; the export has the members and
// the line that says the client secret is left out; an update that would discard the secret or a token obtained with
// it is a conflict and makes no call.
func TestClientCredentialsInADocument(t *testing.T) {
	t.Parallel()
	in := newInstallation(t)
	p := in.plan(t, declaredOAuth)
	if got, want := lines(p), []string{"create connection crm"}; !slices.Equal(got, want) {
		t.Fatalf("the plan is %v, want %v", got, want)
	}
	in.apply(t, p)
	got := in.body(t, "/connections/crm")
	for _, member := range []string{`"oauth2_client_credentials"`, `"https://auth.example.test/token"`, `"client-1"`, `"basic"`, `"read"`} {
		if !strings.Contains(got, member) {
			t.Errorf("the connection has no %s: %s", member, got)
		}
	}
	if again := in.plan(t, declaredOAuth); len(lines(again)) != 0 {
		t.Errorf("a second plan has %v", lines(again))
	}

	doc, err := declarer().Export(testContext(t), in.client, in.target)
	if err != nil {
		t.Fatal(err)
	}
	b, err := doc.YAML()
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range []string{"token_url: https://auth.example.test/token", "client_id: client-1", "client_auth: basic", "read", "write"} {
		if !strings.Contains(string(b), member) {
			t.Errorf("the export has no %q:\n%s", member, b)
		}
	}
	if slices.Contains(doc.LeftOut, "connection crm: credential") {
		t.Errorf("no secret is stored and the export says one is left out: %v", doc.LeftOut)
	}

	// With nothing stored a change of the client is an update.
	if got, want := lines(in.plan(t, strings.Replace(declaredOAuth, "client-1", "client-2", 1))), []string{"update connection crm"}; !slices.Equal(got, want) {
		t.Errorf("with nothing stored the plan is %v, want %v", got, want)
	}

	if r := in.api.Do(t, "PUT", "/v1/tenants/"+in.target.Tenant+"/connections/crm/credential", in.key, map[string]any{"secret": "client-value-of-the-document"}, nil); r.Status != 200 {
		t.Fatalf("write: %d %s", r.Status, r.Body)
	}
	exported, err := declarer().Export(testContext(t), in.client, in.target)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(exported.LeftOut, "connection crm: credential") {
		t.Errorf("left out: %v", exported.LeftOut)
	}
	before := in.body(t, "/connections/crm")
	for what, change := range map[string][2]string{
		"the token address":     {"auth.example.test/token", "auth.example.test/other"},
		"the client identifier": {"client-1", "client-2"},
		"the client's way":      {"client_id: client-1", "client_id: client-1\n      client_auth: post"},
		"the scopes":            {"[read, write]", "[read]"},
		"the base address":      {"/v1", "/v2"},
	} {
		p := in.plan(t, strings.Replace(declaredOAuth, change[0], change[1], 1))
		if got, want := lines(p), []string{"conflict connection crm"}; !slices.Equal(got, want) {
			t.Errorf("%s with a stored secret: the plan is %v, want %v", what, got, want)
			continue
		}
		if r := in.apply(t, p); r.Conflicts != 1 {
			t.Errorf("%s: %d conflicts", what, r.Conflicts)
		}
		if after := in.body(t, "/connections/crm"); after != before {
			t.Errorf("%s: a conflict changed the connection: %s", what, after)
		}
	}
}
