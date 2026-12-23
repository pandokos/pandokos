package cbadmin_test

// The OAuth applications of an organization over the administration API (sprint 15.3, section 5.3): T-1819 to
// T-1821 and T-1825.

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker"
	"github.com/pandokos/pandokos/test/apitest"
)

const redirectAddress = "https://broker.example.test/-/oauth/callback"

// orgWorld is an organization of an installation whose upgrade is complete, with one tenant.
type orgWorld struct {
	*world
	org *apitest.Organization
}

func newOrgWorld(t *testing.T, complete bool, mutate ...func(*admin.Options)) *orgWorld {
	t.Helper()
	api := apitest.NewPeople(t, apitest.PeopleConfig{Admin: func(o *admin.Options) {
		apitest.WithBroker(credentialbroker.Options{RedirectURI: redirectAddress})(o)
		for _, m := range mutate {
			m(o)
		}
	}})
	if complete {
		api.DB.CompleteUpgrade(t)
	}
	org := api.Organization(t, apitest.UniqueName("apps"), 10)
	tid, key := org.Tenant(t, apitest.UniqueName("apps"))
	return &orgWorld{world: &world{api: api, tid: tid, owner: key}, org: org}
}

type applicationJSON struct {
	Name                string            `json:"name"`
	Description         string            `json:"description"`
	BaseURL             string            `json:"base_url"`
	AuthorizationURL    string            `json:"authorization_url"`
	TokenURL            string            `json:"token_url"`
	RevocationURL       string            `json:"revocation_url"`
	ClientID            string            `json:"client_id"`
	ClientAuth          string            `json:"client_auth"`
	Scopes              []string          `json:"scopes"`
	AuthorizationParams map[string]string `json:"authorization_params"`
	Enabled             bool              `json:"enabled"`
	SecretSetAt         *time.Time        `json:"secret_set_at"`
	ClientRefusedAt     *time.Time        `json:"client_refused_at"`
	ConsentsVoided      *bool             `json:"consents_voided"`
}

// appBody is an application that is accepted, with the members of extra over it; a nil member is left out.
func appBody(extra ...obj) obj {
	b := obj{"base_url": "https://api.example.test/v1", "authorization_url": "https://auth.example.test/authorize",
		"token_url": "https://auth.example.test/token", "revocation_url": "https://auth.example.test/revoke", "client_id": "client-1",
		"client_secret": "a-client-value", "scopes": []string{"read", "write"}, "enabled": true}
	for _, e := range extra {
		for k, v := range e {
			if v == nil {
				delete(b, k)
			} else {
				b[k] = v
			}
		}
	}
	return b
}

func (w *orgWorld) put(t *testing.T, name string, body obj) applicationJSON {
	t.Helper()
	r := w.org.Do(t, "PUT", "/oauth-applications/"+name, body, nil)
	if r.Status != 200 && r.Status != 201 {
		t.Fatalf("put the application %s: %d %s", name, r.Status, r.Body)
	}
	if strings.Contains(string(r.Body), "a-client-value") {
		t.Error("an answer carries the client secret")
	}
	var a applicationJSON
	r.JSON(t, &a)
	return a
}

// T-1819: create, replace, the members that void the consents, the secret carried again, the refusals.
func TestOAuthApplications(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	got := w.put(t, "crm-app", appBody())
	if got.Name != "crm-app" || got.ClientAuth != "basic" || got.SecretSetAt == nil || !got.Enabled || !slices.Equal(got.Scopes, []string{"read", "write"}) {
		t.Errorf("created: %+v", got)
	}
	for _, path := range []string{"/oauth-applications", "/oauth-applications/crm-app"} {
		r := w.org.Do(t, "GET", path, nil, nil)
		if r.Status != 200 || strings.Contains(string(r.Body), "a-client-value") || strings.Contains(string(r.Body), `"client_secret"`) || !strings.Contains(string(r.Body), `"secret_set_at"`) {
			t.Errorf("GET %s: %d %s", path, r.Status, r.Body)
		}
	}
	kept := w.put(t, "crm-app", appBody(obj{"client_secret": nil, "description": "d"}))
	if kept.ConsentsVoided == nil || *kept.ConsentsVoided || kept.SecretSetAt == nil || !kept.SecretSetAt.Equal(*got.SecretSetAt) {
		t.Errorf("replaced without the secret: %+v", kept)
	}
	replaced := w.put(t, "crm-app", appBody(obj{"client_secret": "another-value", "description": "d"}))
	if replaced.SecretSetAt == nil || !replaced.SecretSetAt.After(*got.SecretSetAt) || replaced.ConsentsVoided == nil || *replaced.ConsentsVoided {
		t.Errorf("a new secret: %+v", replaced)
	}
	voided := w.put(t, "crm-app", appBody(obj{"client_secret": nil, "scopes": []string{"read"}}))
	if voided.ConsentsVoided == nil || !*voided.ConsentsVoided {
		t.Errorf("other scopes: %+v", voided)
	}

	refuse := func(what, field string, body obj) {
		t.Helper()
		r := w.org.Do(t, "PUT", "/oauth-applications/crm-app", body, nil)
		if r.Status != 400 || !slices.Contains(fields(r), field) {
			t.Errorf("%s: %d %v, want 400 on %s", what, r.Status, fields(r), field)
		}
	}
	for field, value := range map[string]string{"token_url": "https://auth.example.test/other", "revocation_url": "https://auth.example.test/other", "client_id": "client-2"} {
		refuse(field+" without the secret", "client_secret", appBody(obj{"client_secret": nil, "scopes": []string{"read"}, field: value}))
	}
	refuse("a private base address", "base_url", appBody(obj{"base_url": "https://10.1.2.3"}))
	refuse("http", "token_url", appBody(obj{"token_url": "http://auth.example.test/token"}))
	refuse("a private revocation address", "revocation_url", appBody(obj{"revocation_url": "https://127.0.0.1/revoke"}))
	refuse("a parameter of its own", "authorization_params", appBody(obj{"authorization_params": obj{"state": "x"}}))
	refuse("a secret with a space", "client_secret", appBody(obj{"client_secret": " x"}))
	if r := w.org.Do(t, "PUT", "/oauth-applications/fresh", appBody(obj{"client_secret": nil}), nil); r.Status != 400 || !slices.Contains(fields(r), "client_secret") {
		t.Errorf("created without a secret: %d %s", r.Status, r.Body)
	}

	early := newOrgWorld(t, false)
	refused(t, "before the upgrade is complete", early.org.Do(t, "PUT", "/oauth-applications/crm-app", appBody(), nil), 409, "upgrade_pending")
}

// T-1820: the role matrix of the organization scope, limited keys, other organizations, a suspended one, and the
// principals that are not the organization's.
func TestOAuthApplicationAccess(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	w.put(t, "crm-app", appBody())
	path := w.org.Path("/oauth-applications")
	operations := []struct {
		method, path string
		body         any
		write        bool
	}{{"GET", path, nil, false}, {"GET", path + "/crm-app", nil, false}, {"PUT", path + "/crm-app", appBody(), true}, {"DELETE", path + "/crm-app", nil, true}}
	auditor, billing := w.org.CallerWith(t, "organization-auditor"), w.org.CallerWith(t, "organization-billing")
	for _, op := range operations {
		status := auditor.Do(t, op.method, op.path, op.body, nil).Status
		if op.write && status != 403 || !op.write && status != 200 {
			t.Errorf("the auditor: %s %s is %d", op.method, op.path, status)
		}
		for who, status := range map[string]int{
			"billing":            billing.Do(t, op.method, op.path, op.body, nil).Status,
			"a tenant's owner":   w.api.Do(t, op.method, op.path, w.owner, op.body, nil).Status,
			"the platform's key": w.api.Do(t, op.method, op.path, w.api.PlatformKey(), op.body, nil).Status,
		} {
			if status != 403 {
				t.Errorf("%s: %s %s is %d, want 403", who, op.method, op.path, status)
			}
		}
	}
	other := w.api.Organization(t, apitest.UniqueName("other"), 10)
	for _, op := range operations {
		if status := other.Admin.Do(t, op.method, op.path, op.body, nil).Status; status != 404 {
			t.Errorf("another organization: %s is %d, want 404", op.method, status)
		}
	}
	if r := w.api.Do(t, "POST", "/v1/organizations/"+w.org.ID+"/suspend", w.api.PlatformKey(), obj{"reason": "test"}, nil); r.Status >= 300 {
		t.Fatalf("suspend the organization: %d %s", r.Status, r.Body)
	}
	if status := w.org.Do(t, "PUT", "/oauth-applications/crm-app", appBody(), nil).Status; status != http.StatusConflict && status != http.StatusForbidden {
		t.Errorf("a suspended organization writes: %d", status)
	}
}

// T-1821: a tenant reads name, description, base address, scopes and enabled of every application of its
// organization, of no other, and nothing else.
func TestTenantApplications(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	w.put(t, "crm-app", appBody(obj{"description": "the CRM"}))
	w.put(t, "mail-app", appBody(obj{"enabled": false}))
	other := w.api.Organization(t, apitest.UniqueName("other"), 10)
	if r := other.Do(t, "PUT", "/oauth-applications/secret-app", appBody(), nil); r.Status >= 300 {
		t.Fatalf("put: %d %s", r.Status, r.Body)
	}
	r := w.do(t, "GET", "/v1/tenants/"+w.tid+"/oauth-applications", nil)
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if r.Status != 200 {
		t.Fatalf("the list: %d %s", r.Status, r.Body)
	}
	r.JSON(t, &page)
	if len(page.Items) != 2 {
		t.Fatalf("%d applications, want the two of the organization", len(page.Items))
	}
	for _, item := range page.Items {
		for member := range item {
			if !slices.Contains([]string{"name", "description", "base_url", "scopes", "enabled"}, member) {
				t.Errorf("a tenant reads %s", member)
			}
		}
		if item["name"] != "crm-app" && item["name"] != "mail-app" || item["base_url"] == nil || item["scopes"] == nil {
			t.Errorf("%v", item)
		}
	}
}

// T-1825: an application that a connection names is not deleted, and the answer says nothing of tenants; after the
// connection is gone it is, with the record of its secret.
func TestOAuthApplicationDeletion(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	w.put(t, "crm-app", appBody())
	ok(t, w.do(t, "POST", w.path(), obj{"name": "crm", "scheme": obj{"type": "oauth2_authorization_code", "application": "crm-app"}}), 201)
	r := w.org.Do(t, "DELETE", "/oauth-applications/crm-app", nil, nil)
	refused(t, "an application in use", r, 409, "invalid_state")
	if strings.Contains(string(r.Body), w.tid) {
		t.Error("the refusal names a tenant")
	}
	if r := w.do(t, "DELETE", w.path("crm"), nil); r.Status != 200 {
		t.Fatalf("delete the connection: %d %s", r.Status, r.Body)
	}
	if r := w.org.Do(t, "DELETE", "/oauth-applications/crm-app", nil, nil); r.Status != 204 {
		t.Fatalf("delete the application: %d %s", r.Status, r.Body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var n int
	if err := w.api.Super(t).QueryRow(ctx, `SELECT count(*)::int FROM pandokos.organization_secret`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d secrets are left, %v", n, err)
	}
}
