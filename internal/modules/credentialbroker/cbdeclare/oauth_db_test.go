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
// the line that says the client secret is left out; an update that would discard the client secret is a conflict and
// makes no call. A change of the scopes keeps the secret: it is an update, with or without a token obtained, and
// their order is not a change.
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

	if got := lines(in.plan(t, strings.Replace(declaredOAuth, "[read, write]", "[write, read]", 1))); len(got) != 0 {
		t.Errorf("the scopes in another order: the plan is %v", got)
	}
	fewer := strings.Replace(declaredOAuth, "[read, write]", "[read]", 1)
	if got, want := lines(in.plan(t, fewer)), []string{"update connection crm"}; !slices.Equal(got, want) {
		t.Errorf("other scopes with a stored secret and no token: the plan is %v, want %v", got, want)
	}
	// What a renewal stores; the administration reads none of the sealed value.
	if _, err := in.api.DB.Super(t).Exec(testContext(t), `INSERT INTO pandokos.connection_grant
		(tenant_id, connection_id, settings_version, key_version, access_id, access_sealed, access_obtained_at)
		SELECT tenant_id, id, settings_version, 1, pandokos.uuid_v7(), decode(repeat('00', 61), 'hex'), now()
		FROM pandokos.connection WHERE name = 'crm'`); err != nil {
		t.Fatal(err)
	}
	p = in.plan(t, fewer)
	if got, want := lines(p), []string{"update connection crm"}; !slices.Equal(got, want) {
		t.Fatalf("other scopes with a token obtained: the plan is %v, want %v", got, want)
	}
	if r := in.apply(t, p); r.Conflicts != 0 {
		t.Errorf("%d conflicts", r.Conflicts)
	}
	after := in.body(t, "/connections/crm")
	if !strings.Contains(after, `"credential":{`) || strings.Contains(after, `"grant":{`) || strings.Contains(after, `"write"`) {
		t.Errorf("after the scopes changed, the secret stays and the token goes: %s", after)
	}
}

const declaredApplication = `connections:
  - name: crm
    scheme:
      type: oauth2_authorization_code
      application: crm-app
`

// T-1775, second half: the second type, without a base address, naming its application; the export leaves the
// consent out; an update that would discard a consent is a conflict and makes no call.
func TestApplicationConnectionInADocument(t *testing.T) {
	t.Parallel()
	in := newInstallation(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := in.api.DB.Super(t).Exec(testContext(t), sql, args...); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	var org string
	in.api.DB.SuperQueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &org, in.target.Tenant)
	for _, name := range []string{"crm-app", "mail-app"} {
		var id string
		in.api.DB.SuperQueryRow(t, `SELECT pandokos.uuid_v7()::text`, &id)
		exec(`INSERT INTO pandokos.organization_kek (organization_id, version, kek_version, wrapped_key)
			SELECT $1::uuid, 1, v.id, decode(repeat('ab', 61), 'hex') FROM pandokos.kek_version v WHERE v.state = 'active'
			AND NOT EXISTS (SELECT 1 FROM pandokos.organization_kek k WHERE k.organization_id = $1::uuid)`, org)
		exec(`INSERT INTO pandokos.organization_secret (organization_id, id, purpose, sealed, key_version)
			VALUES ($1::uuid, $2::uuid, 'credential-broker/oauth-application', decode(repeat('00', 40), 'hex'), 1)`, org, id)
		exec(`INSERT INTO pandokos.organization_oauth_application (organization_id, id, name, base_url, authorization_url, token_url, client_id)
			VALUES ($1::uuid, $2::uuid, $3, 'https://api.example.test', 'https://auth.example.test/authorize', 'https://auth.example.test/token', 'c')`, org, id, name)
	}
	p := in.plan(t, declaredApplication)
	if got, want := lines(p), []string{"create connection crm"}; !slices.Equal(got, want) {
		t.Fatalf("the plan is %v, want %v", got, want)
	}
	in.apply(t, p)
	if got := in.body(t, "/connections/crm"); !strings.Contains(got, `"crm-app"`) || !strings.Contains(got, `"base_url"`) {
		t.Errorf("the connection: %s", got)
	}
	if again := in.plan(t, declaredApplication); len(lines(again)) != 0 {
		t.Errorf("a second plan has %v", lines(again))
	}
	moved := strings.Replace(declaredApplication, "crm-app", "mail-app", 1)
	if got, want := lines(in.plan(t, moved)), []string{"update connection crm"}; !slices.Equal(got, want) {
		t.Errorf("another application without a consent: %v, want %v", got, want)
	}
	exec(`INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, application_version, key_version, access_id, access_sealed,
		access_obtained_at, consented_at) SELECT tenant_id, id, settings_version, 1, 1, pandokos.uuid_v7(), '\x00', now(), now()
		FROM pandokos.connection WHERE name = 'crm'`)
	doc, err := declarer().Export(testContext(t), in.client, in.target)
	if err != nil {
		t.Fatal(err)
	}
	b, err := doc.YAML()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "application: crm-app") || strings.Contains(string(b), "base_url") || !slices.Contains(doc.LeftOut, "connection crm: consent") {
		t.Errorf("the export (left out %v):\n%s", doc.LeftOut, b)
	}
	before := in.body(t, "/connections/crm")
	p = in.plan(t, moved)
	if got, want := lines(p), []string{"conflict connection crm"}; !slices.Equal(got, want) {
		t.Fatalf("another application with a consent: %v, want %v", got, want)
	}
	if r := in.apply(t, p); r.Conflicts != 1 {
		t.Errorf("%d conflicts", r.Conflicts)
	}
	if after := in.body(t, "/connections/crm"); after != before {
		t.Errorf("a conflict changed the connection: %s", after)
	}
}
