package cbdeclare_test

// The OAuth applications in an organization's document (sprint 15.4, section 5.7): T-1849.

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/test/apitest"
)

const applicationValue = "a-client-value-of-the-document-test"

type organizationInstallation struct {
	installation
	org *apitest.Organization
}

func newOrganizationInstallation(t *testing.T) *organizationInstallation {
	t.Helper()
	api := apitest.New(t)
	api.DB.CompleteUpgrade(t)
	org := api.Organization(t, apitest.UniqueName("declare"), 10)
	return &organizationInstallation{installation: installation{api: api, target: declare.Target{Organization: org.ID}, key: org.AdminKey,
		client: api.Client(org.AdminKey)}, org: org}
}

func (in *organizationInstallation) register(t *testing.T, name string, extra map[string]any) {
	t.Helper()
	b := map[string]any{"base_url": "https://api.example.test/v1", "authorization_url": "https://auth.example.test/authorize",
		"token_url": "https://auth.example.test/token", "revocation_url": "https://auth.example.test/revoke", "client_id": "client-1",
		"client_secret": applicationValue, "scopes": []string{"read", "write"}, "enabled": true}
	for k, v := range extra {
		b[k] = v
	}
	if r := in.org.Do(t, "PUT", "/oauth-applications/"+name, b, nil); r.Status >= 300 {
		t.Fatalf("register %s: %d %s", name, r.Status, r.Body)
	}
}

func (in *organizationInstallation) planOrganization(t *testing.T, yaml string) declare.Plan {
	t.Helper()
	doc, err := declarer().Parse([]byte("pandokos: v1\nkind: organization\n" + yaml))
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

// applicationLines are the changes of the plan about applications, with what they say.
func applicationLines(p declare.Plan) (lines []string, text string) {
	for _, c := range p.Changes {
		if strings.HasPrefix(c.Resource, "oauth_application ") {
			lines = append(lines, c.Action+" "+c.Resource)
			text += c.Line() + "\n"
		}
	}
	slices.Sort(lines)
	return lines, text
}

const entry = `oauth_applications:
  - name: crm
    description: The CRM
    base_url: https://api.example.test/v1
    authorization_url: https://auth.example.test/authorize
    token_url: https://auth.example.test/token
    revocation_url: https://auth.example.test/revoke
    client_id: client-1
    client_auth: basic
    scopes: [read, write]
    authorization_params: {access_type: offline}
    enabled: true
`

func TestOrganizationDocumentValidation(t *testing.T) {
	t.Parallel()
	parse := func(yaml string) error {
		doc, err := declarer().Parse([]byte("pandokos: v1\nkind: organization\n" + yaml))
		if err != nil {
			return err
		}
		return doc.Validate(declare.Target{Organization: "01890000-0000-7000-8000-000000000001"})
	}
	if err := parse(entry); err != nil {
		t.Errorf("an entry: %v", err)
	}
	for what, c := range map[string][2]string{
		"a client secret":   {"    enabled: true\n", "    enabled: true\n    client_secret: x\n"},
		"an unknown member": {"    enabled: true\n", "    enabled: true\n    surprise: x\n"},
		"no name":           {"name: crm", "name: \"\""},
		"no base address":   {"    base_url: https://api.example.test/v1\n", ""},
		"no client id":      {"    client_id: client-1\n", ""},
		"another way":       {"client_auth: basic", "client_auth: other"},
	} {
		if err := parse(strings.Replace(entry, c[0], c[1], 1)); err == nil {
			t.Errorf("%s is accepted", what)
		}
	}
	if err := parse(entry + strings.TrimPrefix(entry, "oauth_applications:\n")); err == nil {
		t.Error("a name twice is accepted")
	}
	// The member is of an organization's document alone.
	if _, err := declarer().Parse([]byte("pandokos: v1\nkind: tenant\n" + entry)); err == nil {
		t.Error("a tenant's document takes it")
	}
}

func TestOrganizationDocumentApplications(t *testing.T) {
	t.Parallel()
	in := newOrganizationInstallation(t)

	// An application the cell does not have is not created by a document.
	p := in.planOrganization(t, entry)
	got, text := applicationLines(p)
	if !slices.Equal(got, []string{"conflict oauth_application crm"}) || !strings.Contains(text, "register it with its client secret first") {
		t.Fatalf("a missing application: %v\n%s", got, text)
	}
	if r := in.apply(t, p); r.Conflicts != 1 {
		t.Errorf("%d conflicts", r.Conflicts)
	}
	if r := in.org.Do(t, "GET", "/oauth-applications/crm", nil, nil); r.Status != 404 {
		t.Fatalf("the apply made it: %d %s", r.Status, r.Body)
	}

	in.register(t, "crm", map[string]any{"description": "The CRM", "authorization_params": map[string]string{"access_type": "offline"}})
	in.register(t, "billing", map[string]any{"client_auth": "post", "revocation_url": ""})
	doc, err := declarer().Export(testContext(t), in.client, in.target)
	if err != nil {
		t.Fatal(err)
	}
	b, err := doc.YAML()
	if err != nil {
		t.Fatal(err)
	}
	exported := string(b)
	billing, crm := strings.Index(exported, "name: billing"), strings.Index(exported, "name: crm")
	if billing < 0 || crm < 0 || billing > crm {
		t.Errorf("the export does not list every application by name:\n%s", exported)
	}
	if strings.Contains(exported, applicationValue) || strings.Contains(exported, "client_secret") || strings.Contains(exported, "secret_set_at") {
		t.Errorf("the export holds something of the secret:\n%s", exported)
	}
	for _, name := range []string{"billing", "crm"} {
		if !slices.Contains(doc.LeftOut, "oauth_application "+name+": client secret") {
			t.Errorf("left out: %v", doc.LeftOut)
		}
	}
	again, err := declarer().Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	p, err = declarer().Diff(testContext(t), in.client, in.target, again)
	if err != nil {
		t.Fatal(err)
	}
	if got, text := applicationLines(p); len(got) != 0 {
		t.Errorf("export then apply: %s", text)
	}

	// The other member of the cell is reported and kept.
	p = in.planOrganization(t, entry)
	if _, text := applicationLines(p); !strings.Contains(text, "not in document") || !strings.Contains(text, "billing") {
		t.Errorf("billing is not reported: %s", text)
	}
	in.apply(t, p)
	if r := in.org.Do(t, "GET", "/oauth-applications/billing", nil, nil); r.Status != 200 {
		t.Errorf("billing is gone: %d", r.Status)
	}

	const ends = "the change ends every consent given through the application"
	const secretToo = "needs the client secret again"
	for what, c := range map[string]struct {
		from, to string
		secret   bool
	}{
		"the base address":          {"api.example.test/v1", "api.example.test/v2", false},
		"the authorization address": {"auth.example.test/authorize", "auth.example.test/other", false},
		"the token address":         {"auth.example.test/token", "auth.example.test/other", true},
		"the revocation address":    {"auth.example.test/revoke", "auth.example.test/other", true},
		"the client identifier":     {"client_id: client-1", "client_id: client-2", true},
		"the scopes":                {"scopes: [read, write]", "scopes: [read]", false},
	} {
		got, text := applicationLines(in.planOrganization(t, strings.Replace(entry, c.from, c.to, 1)))
		if !slices.Contains(got, "conflict oauth_application crm") || !strings.Contains(text, ends) ||
			!strings.Contains(text, "organization oauth-application set") || strings.Contains(text, secretToo) != c.secret {
			t.Errorf("%s: %v\n%s", what, got, text)
		}
	}
	if got, text := applicationLines(in.planOrganization(t, strings.Replace(entry, "[read, write]", "[write, read]", 1))); slices.Contains(got, "update oauth_application crm") || slices.Contains(got, "conflict oauth_application crm") {
		t.Errorf("the scopes in another order: %s", text)
	}

	// A tenant of the organization has consented through the application.
	tid, owner := in.org.Tenant(t, apitest.UniqueName("declare"))
	if r := in.api.Do(t, "POST", "/v1/tenants/"+tid+"/connections", owner,
		map[string]any{"name": "person", "scheme": map[string]any{"type": "oauth2_authorization_code", "application": "crm"}}, nil); r.Status != 201 {
		t.Fatalf("the connection: %d %s", r.Status, r.Body)
	}
	ctx := testContext(t)
	super := in.api.Super(t)
	if _, err := super.Exec(ctx, `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, application_version, key_version,
		access_id, access_sealed, access_obtained_at, access_expires_at, consented_at)
		SELECT c.tenant_id, c.id, c.settings_version, a.version, 1, pandokos.uuid_v7(), '\x02'::bytea, now(), now() + interval '1 hour', now()
		FROM pandokos.connection c JOIN pandokos.organization_oauth_application a ON a.id = c.application_id WHERE c.tenant_id = $1::uuid`, tid); err != nil {
		t.Fatal(err)
	}
	// consent is the application's version and whether the tenant's consent still stands at it.
	consent := func() (version int, stands bool) {
		t.Helper()
		if err := super.QueryRow(ctx, `SELECT a.version, EXISTS (SELECT 1 FROM pandokos.connection_grant g JOIN pandokos.connection c
			ON c.tenant_id = g.tenant_id AND c.id = g.connection_id WHERE c.application_id = a.id AND g.application_version = a.version
			AND g.settings_version = c.settings_version) FROM pandokos.organization_oauth_application a WHERE a.name = 'crm'`).Scan(&version, &stands); err != nil {
			t.Fatal(err)
		}
		return version, stands
	}
	versionBefore, stands := consent()
	if !stands {
		t.Fatal("the consent of the test does not stand")
	}

	// An update keeps the stored secret.
	read := func() (at, description, auth string) {
		t.Helper()
		r := in.org.Do(t, "GET", "/oauth-applications/crm", nil, nil)
		var a struct {
			SecretSetAt string `json:"secret_set_at"`
			Description string `json:"description"`
			ClientAuth  string `json:"client_auth"`
		}
		r.JSON(t, &a)
		return a.SecretSetAt, a.Description, a.ClientAuth
	}
	setAt, _, _ := read()
	changed := strings.NewReplacer("The CRM", "Changed", "client_auth: basic", "client_auth: post", "access_type: offline", "access_type: online", "enabled: true", "enabled: false").Replace(entry)
	p = in.planOrganization(t, changed)
	if got, text := applicationLines(p); !slices.Contains(got, "update oauth_application crm") || slices.Contains(got, "conflict oauth_application crm") {
		t.Fatalf("the other members: %s", text)
	}
	if r := in.apply(t, p); r.Conflicts != 0 {
		t.Errorf("%+v", r)
	}
	if at, description, auth := read(); at != setAt || at == "" || description != "Changed" || auth != "post" {
		t.Errorf("after the update: secret set %q (was %q), description %q, client_auth %q", at, setAt, description, auth)
	}
	if version, stands := consent(); version != versionBefore || !stands {
		t.Errorf("after the update: the application is at version %d (was %d) and the consent stands: %v", version, versionBefore, stands)
	}
	// Without the member the client authenticates in the header.
	if got, text := applicationLines(in.planOrganization(t, strings.Replace(changed, "    client_auth: post\n", "", 1))); !slices.Contains(got, "update oauth_application crm") {
		t.Errorf("an absent client_auth against post: %s", text)
	}

	// Reading an organization reads its applications.
	billingKey := in.org.CallerWith(t, "organization-billing").Key
	if _, err := declarer().Export(testContext(t), in.api.Client(billingKey), in.target); err == nil {
		t.Error("a caller without the permission exports the organization")
	}
}
