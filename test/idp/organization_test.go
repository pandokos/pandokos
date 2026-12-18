//go:build idp

package idp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// The sign-in of an organization through a real provider (sprint 13.4, T-1638). Part D adds to the realm of Keycloak and
// to the blueprint of authentik a client of its own for it, the groups below and the settings that make idp-up writes to
// local/idp/env:
//
//	PANDOKOS_TEST_IDP_KEYCLOAK_ORG_CLIENT, PANDOKOS_TEST_IDP_KEYCLOAK_ORG_SECRET
//	PANDOKOS_TEST_IDP_AUTHENTIK_ORG_CLIENT, PANDOKOS_TEST_IDP_AUTHENTIK_ORG_SECRET, PANDOKOS_TEST_IDP_AUTHENTIK_ORG_USER,
//	PANDOKOS_TEST_IDP_AUTHENTIK_ORG_PASSWORD, PANDOKOS_TEST_IDP_AUTHENTIK_ADMIN_URL, PANDOKOS_TEST_IDP_AUTHENTIK_ADMIN_TOKEN
//
// The redirect address of both clients is the callback of PANDOKOS_TEST_IDP_ORIGIN. The tests fail, never skip, while part D
// has not made them.
const (
	groupOrgAdmins   = "pandokos-org-admins"   // rule: organization:organization-admin=pandokos-org-admins
	groupOrgAuditors = "pandokos-org-auditors" // rule: organization:organization-auditor=pandokos-org-auditors
	groupOrgTenant   = "pandokos-org-alpha"    // rule: tenant:alpha:tenant-admin=pandokos-org-alpha
)

func orgEnv(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv("PANDOKOS_TEST_IDP_" + name)
	if v == "" {
		t.Fatalf("PANDOKOS_TEST_IDP_%s is not set: part D adds the clients of the sign-in of an organization to the providers and to local/idp/env", name)
	}
	return v
}

// organizationProc is the process under test with an organization, its tenant alpha and the administrator's key.
type organizationProc struct {
	*peopleProc
	name, orgKey, alpha string
}

func startOrganization(t *testing.T) *organizationProc {
	t.Helper()
	d := dbtest.NewMigrated(t)
	origin := os.Getenv("PANDOKOS_TEST_IDP_ORIGIN")
	if origin == "" {
		t.Fatal("PANDOKOS_TEST_IDP_ORIGIN is not set: part D writes it to local/idp/env")
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		t.Fatalf("PANDOKOS_TEST_IDP_ORIGIN %q", origin)
	}
	p := &peopleProc{addr: u.Host, origin: "http://" + u.Host}
	boot := filepath.Join(t.TempDir(), "boot.key")
	initEnv := append([]string{"PATH=" + os.Getenv("PATH")}, d.Env(t)...)
	run(t, initEnv, "init", "--admin-username", "root.admin", "--key-out", boot)
	p.boot = boot
	p.gw = start(t, d, nil, "PANDOKOS_LISTENERS_ADMIN_ADDRESS="+p.addr, "PANDOKOS_AUTH_PUBLIC_ORIGIN="+p.origin, "PANDOKOS_AUTH_ORGANIZATION_OIDC_PRIVATE_HOSTS=localhost")
	d.CompleteUpgrade(t)
	o := &organizationProc{peopleProc: p, name: "signin-org"}
	o.orgKey = filepath.Join(t.TempDir(), "organization.key")
	p.cli(t, "organization", "create", "--max-tenants", "10", "--administrator-key-out", o.orgKey, o.name)
	out := run(t, []string{"PANDOKOS_CLI_SERVER=" + p.origin, "PANDOKOS_CLI_KEY_FILE=" + o.orgKey}, "tenant", "create", "--organization", o.name, "alpha")
	o.alpha = regexp.MustCompile(`(?m)^id: ([0-9a-f-]{36})$`).FindStringSubmatch(out)[1]
	return o
}

// register registers the provider as the organization's administrator does, with the secret from a file.
func (o *organizationProc) register(t *testing.T, issuer, client, clientSecret string) {
	t.Helper()
	secretFile := testutil.WriteSecret(t, "organization-client", clientSecret)
	run(t, []string{"PANDOKOS_CLI_SERVER=" + o.origin, "PANDOKOS_CLI_KEY_FILE=" + o.orgKey},
		"organization", "signin-provider", "set", o.name, "--issuer", issuer, "--client-id", client, "--client-secret-file", secretFile,
		"--rule", "organization:organization-admin="+groupOrgAdmins, "--rule", "organization:organization-auditor="+groupOrgAuditors,
		"--rule", "tenant:alpha:tenant-admin="+groupOrgTenant, "--auto-provision", "--display-name", "Real provider")
}

// signIn starts a sign-in naming the organization, lets login play the person's side at the provider and returns the
// browser and the last hop.
func (o *organizationProc) signIn(t *testing.T, login func(authURL string) string) (*apitest.Browser, apitest.Hop) {
	t.Helper()
	b := o.browser()
	start := b.Navigate(t, "/v1/auth/oidc/start?organization="+url.QueryEscape(o.name))
	hop := start[len(start)-1]
	if hop.Status != http.StatusSeeOther {
		return b, hop
	}
	back := login(hop.Location)
	if back == "" {
		return b, apitest.Hop{}
	}
	hops := b.Navigate(t, back)
	return b, hops[len(hops)-1]
}

func (o *organizationProc) roles(t *testing.T, b *apitest.Browser) ([]string, []string) {
	t.Helper()
	m := me(t, b)
	if m.Organization == nil || m.Organization.Name != o.name || m.Session == nil || m.Session.Method != "oidc" {
		t.Fatalf("getMe: %+v", m)
	}
	var tenantAdmin []string
	for _, ms := range m.Memberships {
		if ms.Tenant.ID == o.alpha {
			tenantAdmin = ms.Roles
		}
	}
	return m.Roles, tenantAdmin
}

func signedIn(h apitest.Hop) bool {
	return h.Status == http.StatusSeeOther && !strings.Contains(h.Location, "sign_in_error")
}

// TestKeycloakOrganizationSignIn is T-1638 for Keycloak: a person signs in through the provider of an organization, gets
// the role of a group, and loses it when it is taken out of the group.
func TestKeycloakOrganizationSignIn(t *testing.T) {
	o := startOrganization(t)
	o.register(t, env["PANDOKOS_TEST_IDP_KEYCLOAK_ISSUER"], orgEnv(t, "KEYCLOAK_ORG_CLIENT"), orgEnv(t, "KEYCLOAK_ORG_SECRET"))
	kc := newKeycloakAdmin(t)
	who := person(t, "alice")
	login := func(authURL string) string { return kcLogin(t, authURL, who) }
	for _, g := range []string{groupOrgAdmins, groupOrgAuditors, groupOrgTenant} {
		if err := kc.setGroup(who.username, g, false); err != nil {
			t.Fatalf("clear %s: %v", g, err)
		}
	}
	t.Cleanup(func() {
		for _, g := range []string{groupOrgAdmins, groupOrgAuditors, groupOrgTenant} {
			_ = kc.setGroup(who.username, g, false)
		}
	})

	if err := kc.setGroup(who.username, groupOrgAdmins, true); err != nil {
		t.Fatal(err)
	}
	if err := kc.setGroup(who.username, groupOrgTenant, true); err != nil {
		t.Fatal(err)
	}
	b, end := o.signIn(t, login)
	if !signedIn(end) || b.Token() == "" {
		t.Fatalf("the sign-in ended with %d %q", end.Status, end.Location)
	}
	org, alpha := o.roles(t, b)
	if strings.Join(org, ",") != "organization-admin" || strings.Join(alpha, ",") != "tenant-admin" {
		t.Errorf("roles %v, in alpha %v, want organization-admin and tenant-admin by the groups", org, alpha)
	}
	if r := b.Do(t, "GET", "/v1/organizations/"+o.name+"/users", nil, nil); r.Status != 200 || !strings.Contains(string(r.Body), `"sign_in":"oidc"`) {
		t.Errorf("the administrator reads the users of its organization: %d %s", r.Status, r.Body)
	}

	// Taken out of the groups and put in another, the next sign-in changes what the person holds.
	for g, member := range map[string]bool{groupOrgAdmins: false, groupOrgTenant: false, groupOrgAuditors: true} {
		if err := kc.setGroup(who.username, g, member); err != nil {
			t.Fatal(err)
		}
	}
	b2, end := o.signIn(t, login)
	if !signedIn(end) {
		t.Fatalf("the second sign-in ended with %d %q", end.Status, end.Location)
	}
	org, alpha = o.roles(t, b2)
	if strings.Join(org, ",") != "organization-auditor" || len(alpha) != 0 {
		t.Errorf("roles %v, in alpha %v after the groups changed, want organization-auditor and none", org, alpha)
	}
	if r := b2.Do(t, "POST", "/v1/organizations/"+o.name+"/tenants", map[string]any{"name": "beta"}, nil); r.Status != 403 {
		t.Errorf("the auditor creates a tenant: %d", r.Status)
	}

	// A person that is new and in no group of the rules is refused and nothing says why.
	stranger := person(t, "bob")
	b3, end := o.signIn(t, func(authURL string) string { return kcLogin(t, authURL, stranger) })
	if signedIn(end) || b3.Token() != "" {
		t.Errorf("a person with no group signed in: %d %q", end.Status, end.Location)
	}
}

// TestAuthentikOrganizationSignIn is T-1638 for authentik, with the same steps.
func TestAuthentikOrganizationSignIn(t *testing.T) {
	o := startOrganization(t)
	o.register(t, env["PANDOKOS_TEST_IDP_AUTHENTIK_ISSUER"], orgEnv(t, "AUTHENTIK_ORG_CLIENT"), orgEnv(t, "AUTHENTIK_ORG_SECRET"))
	ak := newAuthentikAdmin(t)
	user, password := orgEnv(t, "AUTHENTIK_ORG_USER"), orgEnv(t, "AUTHENTIK_ORG_PASSWORD")
	login := func(authURL string) string { return authentikLogin(t, authURL, user, password) }
	groups := []string{groupOrgAdmins, groupOrgAuditors, groupOrgTenant}
	for _, g := range groups {
		ak.setGroup(t, user, g, false)
	}
	t.Cleanup(func() {
		for _, g := range groups {
			ak.setGroup(t, user, g, false)
		}
	})

	ak.setGroup(t, user, groupOrgAdmins, true)
	ak.setGroup(t, user, groupOrgTenant, true)
	b, end := o.signIn(t, login)
	if !signedIn(end) || b.Token() == "" {
		t.Fatalf("the sign-in ended with %d %q", end.Status, end.Location)
	}
	org, alpha := o.roles(t, b)
	if strings.Join(org, ",") != "organization-admin" || strings.Join(alpha, ",") != "tenant-admin" {
		t.Errorf("roles %v, in alpha %v, want organization-admin and tenant-admin by the groups", org, alpha)
	}

	ak.setGroup(t, user, groupOrgAdmins, false)
	ak.setGroup(t, user, groupOrgTenant, false)
	ak.setGroup(t, user, groupOrgAuditors, true)
	b2, end := o.signIn(t, login)
	if !signedIn(end) {
		t.Fatalf("the second sign-in ended with %d %q", end.Status, end.Location)
	}
	org, alpha = o.roles(t, b2)
	if strings.Join(org, ",") != "organization-auditor" || len(alpha) != 0 {
		t.Errorf("roles %v, in alpha %v after the groups changed, want organization-auditor and none", org, alpha)
	}
}

// authentikAdmin drives the API of authentik for the groups of the person.
type authentikAdmin struct {
	client *http.Client
	base   string
	token  string
}

func newAuthentikAdmin(t *testing.T) *authentikAdmin {
	t.Helper()
	return &authentikAdmin{client: providerClient(t), base: strings.TrimSuffix(orgEnv(t, "AUTHENTIK_ADMIN_URL"), "/"), token: orgEnv(t, "AUTHENTIK_ADMIN_TOKEN")}
}

func (a *authentikAdmin) do(t *testing.T, method, path string, body any) []byte {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.base+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		t.Fatalf("authentik %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		t.Fatalf("authentik %s %s: %d %s", method, path, resp.StatusCode, out)
	}
	return out
}

func (a *authentikAdmin) pk(t *testing.T, path, query string) any {
	t.Helper()
	var out struct {
		Results []struct {
			PK any `json:"pk"`
		} `json:"results"`
	}
	if err := json.Unmarshal(a.do(t, "GET", path+"?"+query, nil), &out); err != nil || len(out.Results) == 0 {
		t.Fatalf("authentik %s?%s finds nothing: %v", path, query, err)
	}
	return out.Results[0].PK
}

// setGroup puts the user in the group or takes it out.
func (a *authentikAdmin) setGroup(t *testing.T, username, group string, member bool) {
	t.Helper()
	user := a.pk(t, "/api/v3/core/users/", "username="+url.QueryEscape(username))
	g := a.pk(t, "/api/v3/core/groups/", "name="+url.QueryEscape(group))
	verb := "remove_user"
	if member {
		verb = "add_user"
	}
	a.do(t, "POST", fmt.Sprintf("/api/v3/core/groups/%v/%s/", g, verb), map[string]any{"pk": user})
}

// authentikLogin plays the browser at the authentication flow of authentik: it follows the redirect that starts the
// flow, answers the identification and password stages through the flow executor and returns the path and query that the
// provider redirects to, on the origin of Pandokos ("" when the provider refused the person).
func authentikLogin(t *testing.T, authURL, user, password string) string {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := providerClient(t)
	client.Jar = jar
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	origin := os.Getenv("PANDOKOS_TEST_IDP_ORIGIN")
	next := authURL
	var flow *url.URL
	for i := 0; i < 8; i++ {
		resp, err := client.Get(next)
		if err != nil {
			t.Fatalf("authentik: %v", err)
		}
		resp.Body.Close()
		loc := resp.Header.Get("Location")
		if loc == "" {
			t.Fatalf("authentik answered %d with no redirect", resp.StatusCode)
		}
		abs, err := resp.Request.URL.Parse(loc)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(abs.String(), origin) {
			return abs.RequestURI()
		}
		if strings.Contains(abs.Path, "/if/flow/") {
			flow = abs
			break
		}
		next = abs.String()
	}
	if flow == nil {
		t.Fatal("authentik did not send the browser to a flow")
	}
	slug := strings.Trim(strings.TrimPrefix(flow.Path, "/if/flow/"), "/")
	executor := flow.Scheme + "://" + flow.Host + "/api/v3/flows/executor/" + slug + "/?query=" + url.QueryEscape(flow.RawQuery)
	// The executor answers an answer to a stage with a redirect to the next challenge: a request follows it by hand, as a GET.
	do := func(method string, body map[string]any) map[string]any {
		target := executor
		for hops := 0; hops < 4; hops++ {
			var rd io.Reader
			if body != nil {
				b, _ := json.Marshal(body)
				rd = bytes.NewReader(b)
			}
			req, err := http.NewRequest(method, target, rd)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := client.Do(req)
			if err != nil {
				t.Fatalf("authentik flow: %v", err)
			}
			var out map[string]any
			_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
			resp.Body.Close()
			if loc := resp.Header.Get("Location"); resp.StatusCode/100 == 3 && loc != "" {
				next, err := resp.Request.URL.Parse(loc)
				if err != nil {
					t.Fatal(err)
				}
				target, method, body = next.String(), http.MethodGet, nil
				continue
			}
			return out
		}
		t.Fatal("authentik flow: too many redirects")
		return nil
	}
	// The stages of the default authentication flow: identification, then password; any other stage is answered empty.
	to := ""
	ch := do(http.MethodGet, nil)
	for i := 0; i < 6 && to == ""; i++ {
		switch component, _ := ch["component"].(string); component {
		case "ak-stage-identification":
			ch = do(http.MethodPost, map[string]any{"uid_field": user})
		case "ak-stage-password":
			ch = do(http.MethodPost, map[string]any{"password": password})
		case "xak-flow-redirect":
			to, _ = ch["to"].(string)
		default:
			ch = do(http.MethodPost, map[string]any{"component": component})
		}
	}
	if to == "" {
		return ""
	}
	toURL, err := flow.Parse(to)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Get(toURL.String())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if loc == "" || !strings.HasPrefix(loc, origin) {
		return ""
	}
	u, _ := url.Parse(loc)
	return u.RequestURI()
}
