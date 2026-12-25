package admin_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/session"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/fakeidp"
)

// tokenWorld is an administration API that accepts tokens (tokens.admin_listener), a fake issuer
// registered by the tenant's organization and at platform level, and the service accounts they map to.
type tokenWorld struct {
	*people
	idp                  *fakeidp.Server
	other                adminapi.Tenant
	tenantIssuer, shared string
	sa, platformSA       string
	tenantTok, sharedTok string
}

const (
	audTenant = "pandokos-acme"
	audShared = "pandokos-shared"
)

func newTokenWorld(t *testing.T, tokens bool) *tokenWorld {
	t.Helper()
	w := &tokenWorld{idp: fakeidp.Start(t, fakeidp.Options{})}
	keys := apitest.NewIDPKeys(w.idp)
	api := apitest.NewPeople(t, apitest.PeopleConfig{Admin: func(o *admin.Options) {
		kinds := []authn.Kind{authn.KindTenant, authn.KindPlatform, authn.KindOrganization}
		var tok authn.TokenOptions
		if tokens {
			kinds = append(kinds, authn.KindToken)
			tok = authn.TokenOptions{Listener: authn.ListenerAdmin, Keys: keys, MaxBytes: 8192, ClockSkew: time.Minute, MaxLifetime: 24 * time.Hour}
		}
		a, err := authn.New(authn.Options{DB: o.Base.DB(), Logger: o.Base.Logger(), Kinds: kinds, Tokens: tok})
		if err != nil {
			t.Fatalf("authn.New: %v", err)
		}
		o.Authenticator = a
	}})
	w.people = peopleOn(t, api)
	w.other, _ = api.Tenant(t, "globex")
	sa := decode[adminapi.ServiceAccount](t, w.tenantKey(t, "POST", "/v1/tenants/"+w.tenant.ID+"/service-accounts", map[string]any{"name": "token-admin", "roles": []string{"tenant-admin"}}), 201)
	w.sa = sa.ID
	super := api.Super(t)
	scan := func(sql string, args ...any) string {
		var id string
		if err := super.QueryRow(ctx(t), sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	org, err := organization.ParseID(w.tenant.OrganizationID)
	if err != nil {
		t.Fatal(err)
	}
	w.tenantIssuer = scan(`INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience) VALUES ($1::uuid, 'acme-idp', $2, $3) RETURNING id::text`, org.String(), w.idp.Issuer(), audTenant)
	w.shared = scan(`INSERT INTO pandokos.platform_issuer (name, issuer, audience, tenant_claim) VALUES ('shared-idp', $1, $2, '-') RETURNING id::text`, w.idp.Issuer(), audShared)
	api.DB.SeedTenantIdentityMapping(t, org, w.tenantIssuer, w.tid, w.sa, "workload-1")
	w.platformSA = api.DB.SeedPlatformServiceAccount(t, "token-reader", "platform-auditor")
	if _, err := super.Exec(ctx(t), `INSERT INTO pandokos.platform_subject_mapping (issuer_id, subject, service_account_id) VALUES ($1::uuid, 'workload-p', $2::uuid)`, w.shared, w.platformSA); err != nil {
		t.Fatal(err)
	}
	w.tenantTok = w.sign("workload-1", audTenant, nil)
	// The claim that names the tenant is not read: the account of the platform is the principal.
	w.sharedTok = w.sign("workload-p", audShared, map[string]any{"org": "acme"})
	return w
}

func (w *tokenWorld) sign(sub, aud string, extra map[string]any) string {
	c := w.idp.Standard(sub, aud, 10*time.Minute)
	for k, v := range extra {
		c = c.With(k, v)
	}
	return w.idp.Sign("ES256", c)
}

func (w *tokenWorld) get(t *testing.T, token, path string) *apitest.Response {
	t.Helper()
	return w.api.Do(t, "GET", path, token, nil, nil)
}

// TestTokensOnAdminListener is T-823.
func TestTokensOnAdminListener(t *testing.T) {
	t.Parallel()
	w := newTokenWorld(t, true)
	mine, theirs := "/v1/tenants/"+w.tenant.ID+"/service-accounts", "/v1/tenants/"+w.other.ID+"/service-accounts"

	// The token of each issuer is its account and nothing more: the tenant's account acts in its tenant, the platform's
	// reads the platform with the role it has. Neither is a user or a session.
	for _, c := range []struct {
		name, tok, kind, account, role, tenant string
		mine, theirs, platform, create         int
	}{
		{"an issuer of the organization", w.tenantTok, "service_account", w.sa, "tenant-admin", w.tenant.ID, 200, 404, 403, 201},
		{"an issuer of the platform", w.sharedTok, "platform", w.platformSA, "platform-auditor", "", 403, 403, 200, 403},
	} {
		me := decode[adminapi.Me](t, w.get(t, c.tok, "/v1/me"), 200)
		tenantID := ""
		if me.Tenant != nil {
			tenantID = me.Tenant.ID
		}
		if string(me.PrincipalType) != c.kind || me.ID != c.account || tenantID != c.tenant || strings.Join(me.Roles, ",") != c.role {
			t.Errorf("%s: me %+v", c.name, me)
		}
		for path, want := range map[string]int{mine: c.mine, theirs: c.theirs, "/v1/tenants": c.platform, "/v1/users": c.platform, "/v1/auth/sessions": 403} {
			if path == "/v1/users" && c.platform == 200 {
				continue // a permission of the role, not of the kind of the principal
			}
			if r := w.get(t, c.tok, path); r.Status != want {
				t.Errorf("%s: %s: %d, want %d %s", c.name, path, r.Status, want, r.Body)
			}
		}
		if r := w.api.Do(t, "POST", mine, c.tok, map[string]any{"name": "made-by-token", "roles": []string{"inference"}}, nil); r.Status != c.create {
			t.Errorf("%s: a create with a token: %d, want %d %s", c.name, r.Status, c.create, r.Body)
		}
		// Nor does it pass for a session: as a cookie it is nothing.
		b := w.api.NewBrowser()
		b.SetCookie(session.CookieName, c.tok)
		if r := b.Do(t, "GET", "/v1/me", nil, nil); r.Status != 401 {
			t.Errorf("%s as a cookie: %d", c.name, r.Status)
		}
	}

	// Every refusal is the same 401.
	other := fakeidp.Start(t, fakeidp.Options{})
	refused := map[string]string{
		"an unmapped subject":         w.sign("stranger", audTenant, nil),
		"a wrong audience":            w.sign("workload-1", "someone-else", nil),
		"another issuer's key":        other.Sign("ES256", w.idp.Standard("workload-1", audTenant, time.Minute), fakeidp.WithKID(w.idp.KeyID("ES256"))),
		"an expired token":            w.idp.Sign("ES256", w.idp.StandardAt(time.Now().Add(-time.Hour), "workload-1", audTenant, 10*time.Minute)),
		"a platform subject unmapped": w.sign("workload-1", audShared, map[string]any{"org": "acme"}),
		"a not a token":               "eyJ.eyJ.sig",
	}
	var want *apitest.Response
	for name, tok := range refused {
		r := w.get(t, tok, "/v1/me")
		if r.Status != 401 || problem(t, r).Code != "unauthenticated" {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
			continue
		}
		if want == nil {
			want = r
		} else if normalize(r) != normalize(want) || r.Header.Get("Www-Authenticate") != want.Header.Get("Www-Authenticate") {
			t.Errorf("%s: the 401 differs:\n%s\n%s", name, normalize(r), normalize(want))
		}
	}

	// A failure writes the row of ADR 0032 with listener admin, in the log of the organization of the issuer when
	// it names no tenant.
	var found bool
	for _, row := range w.d.OrganizationAuditRows(t, w.tenant.OrganizationID) {
		if row.Action == "auth.failure" && row.ResourceType == "token_issuer" && row.ResourceID == w.tenantIssuer && row.Detail["reason"] == "subject_not_mapped" {
			found = true
			if row.Detail["listener"] != "admin" || row.ActorType != "anonymous" {
				t.Errorf("failure row %+v", row)
			}
		}
	}
	if !found {
		t.Error("no auth.failure row for the unmapped subject in the organization's log")
	}
}

// TestPlatformIssuerFailureAudit: the administration listener applies the rule of the inference listener: a token that
// names a platform issuer writes a row of the platform's log only when its subject was verified; a stranger's forgery
// writes none.
func TestPlatformIssuerFailureAudit(t *testing.T) {
	t.Parallel()
	w := newTokenWorld(t, true)
	other := fakeidp.Start(t, fakeidp.Options{})
	count := func() int {
		n := 0
		for _, row := range w.d.PlatformAuditRows(t) {
			if row.Action == "auth.failure" && row.ResourceType == "token_issuer" && row.ResourceID == w.shared {
				n++
			}
		}
		return n
	}
	forged := other.Sign("ES256", w.idp.Standard("workload-p", audShared, time.Minute), fakeidp.WithKID(w.idp.KeyID("ES256")))
	if r := w.get(t, forged, "/v1/me"); r.Status != 401 {
		t.Fatalf("an unverified token: %d %s", r.Status, r.Body)
	}
	if n := count(); n != 0 {
		t.Fatalf("an unverified token wrote %d rows in the platform's log", n)
	}
	// A claim that names a tenant changes nothing: the subject is not mapped.
	if r := w.get(t, w.sign("stranger", audShared, map[string]any{"org": "acme"}), "/v1/me"); r.Status != 401 {
		t.Fatalf("an unmapped subject: %d %s", r.Status, r.Body)
	}
	if n := count(); n != 1 {
		t.Fatalf("an unmapped subject wrote %d rows in the platform's log, want 1", n)
	}
}

// TestTokensOffOnAdminListener is the other half of T-823: with the switch off a token is a 401.
func TestTokensOffOnAdminListener(t *testing.T) {
	t.Parallel()
	w := newTokenWorld(t, false)
	for name, tok := range map[string]string{"tenant-bound": w.tenantTok, "platform-level": w.sharedTok} {
		r := w.get(t, tok, "/v1/me")
		if r.Status != 401 || problem(t, r).Code != "unauthenticated" {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
	if r := w.get(t, w.api.PlatformKey(), "/v1/me"); r.Status != 200 {
		t.Errorf("a key with the switch off: %d", r.Status)
	}
}
