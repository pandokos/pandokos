//go:build sprint132c2

// Part C2 removes the tag: the administration listener builds its authenticator with TokenOptions.Listener.

package admin_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/fakeidp"
)

// tokenAPI is an administration API that accepts keys and tokens, and a fake issuer for them.
func tokenAPI(t *testing.T) (*apitest.API, *fakeidp.Server) {
	t.Helper()
	idp := fakeidp.Start(t, fakeidp.Options{})
	keys := apitest.NewIDPKeys(idp)
	api := apitest.NewPeople(t, apitest.PeopleConfig{Admin: func(o *admin.Options) {
		a, err := authn.New(authn.Options{
			DB: o.Base.DB(), Logger: o.Base.Logger(), Kinds: []authn.Kind{authn.KindTenant, authn.KindPlatform, authn.KindOrganization, authn.KindToken},
			Tokens: authn.TokenOptions{Keys: keys, MaxBytes: 8192, ClockSkew: time.Minute, MaxLifetime: 24 * time.Hour, Listener: "admin"},
		})
		if err != nil {
			t.Fatalf("authn.New: %v", err)
		}
		o.Authenticator = a
	}})
	return api, idp
}

// presentation holds the members of /v1/me that say how the account authenticated.
var presentation = []string{"key_id", "key", "issuer", "issuer_id", "subject", "certificate_bound", "credential"}

func withoutPresentation(m map[string]any) map[string]any {
	for _, k := range presentation {
		delete(m, k)
	}
	return m
}

// T-1489 is that a key and a token of one account are equal: for a platform account and an organization account the
// principals differ only in the presentation fields, and every read operation answers the same by key and by token.
func TestKeyAndTokenOfOneAccountAreEqual(t *testing.T) {
	apitest.Need(t, "C2", "createPlatformServiceAccount", "createOrganizationServiceAccount", "createPlatformSubjectMapping", "createOrganizationSubjectMapping")
	api, idp := tokenAPI(t)
	org := api.Organization(t, apitest.UniqueName("org"), 5)
	tid, _ := org.Tenant(t, "equal")

	platformAcct, platformKey := api.NewPlatformServiceAccount(t, "platform-auditor")
	orgAcct, orgKey := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	platformIssuer := object(t, "platform issuer", api.PlatformCaller().Do(t, http.MethodPost, "/v1/platform-issuers", map[string]any{"name": apitest.UniqueName("pi"),
		"issuer": idp.Issuer(), "audience": "aud-platform"}, newIdem()), http.StatusCreated)
	status(t, "platform mapping", api.PlatformCaller().Do(t, http.MethodPost, "/v1/platform-subject-mappings",
		map[string]any{"issuer": text(platformIssuer, "id"), "subject": "platform-1", "service_account": platformAcct.ID}, newIdem()), http.StatusCreated)
	orgIssuer := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{Issuer: idp.Issuer(), Audience: "aud-org"})
	status(t, "organization mapping", org.Do(t, http.MethodPost, "/subject-mappings",
		map[string]any{"issuer": orgIssuer.ID, "subject": "org-1", "service_account": orgAcct.ID}, newIdem()), http.StatusCreated)

	sign := func(sub, aud string) string { return idp.Sign("ES256", idp.Standard(sub, aud, 10*time.Minute)) }
	cases := []struct {
		name      string
		key       *apitest.Caller
		token     *apitest.Caller
		operation func(op adminapi.Operation) bool
		params    apitest.Params
	}{
		{"platform account", platformKey, &apitest.Caller{API: api, Key: sign("platform-1", "aud-platform")},
			func(op adminapi.Operation) bool {
				return strings.HasPrefix(op.Path, "/v1/platform-") || op.Path == "/v1/organizations" || op.Path == "/v1/me"
			},
			apitest.Params{PlatformAccount: platformAcct.ID}},
		{"organization account", orgKey, &apitest.Caller{API: api, Key: orgIssuerToken(idp, orgIssuer, "org-1")},
			func(op adminapi.Operation) bool {
				return strings.HasPrefix(op.Path, "/v1/organizations/{organization}") || op.Path == "/v1/me"
			},
			apitest.Params{Organization: org.ID, OrganizationAccount: orgAcct.ID, OrganizationIssuer: orgIssuer.ID, Tenant: tid}},
	}
	for _, c := range cases {
		byKey := object(t, c.name+" me by key", c.key.Do(t, http.MethodGet, "/v1/me", nil, nil), http.StatusOK)
		byToken := object(t, c.name+" me by token", c.token.Do(t, http.MethodGet, "/v1/me", nil, nil), http.StatusOK)
		a, b := withoutPresentation(byKey), withoutPresentation(byToken)
		if len(a) != len(b) {
			t.Errorf("%s: me by key %v, by token %v", c.name, a, b)
		}
		for k, v := range a {
			if text(b, k) != text(a, k) && (text(a, k) != "" || v != nil && b[k] == nil) {
				t.Errorf("%s: member %s differs: %v and %v", c.name, k, v, b[k])
			}
		}
		walked := 0
		for _, op := range adminapi.Operations {
			if op.Method != http.MethodGet || !c.operation(op) {
				continue
			}
			call := apitest.CallFor(t, op, c.params)
			x := c.key.Do(t, call.Method, call.Path, nil, nil)
			y := c.token.Do(t, call.Method, call.Path, nil, nil)
			walked++
			if x.Status != y.Status || x.Problem() != y.Problem() {
				t.Errorf("%s: %s answers %d %s by key and %d %s by token", c.name, op.ID, x.Status, x.Problem(), y.Status, y.Problem())
			}
		}
		if walked < 3 {
			t.Errorf("%s: %d operations walked", c.name, walked)
		}
	}
}

func orgIssuerToken(idp *fakeidp.Server, i apitest.Issuer, sub string) string {
	return idp.Sign("ES256", idp.Standard(sub, i.Audience, 10*time.Minute))
}
