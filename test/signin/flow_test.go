package signin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
)

// TestOrganizationSignIn is T-1629: the start redirects to the organization's provider with PKCE and a nonce, the
// callback makes the session of an organization user, and the organization's log says so.
func TestOrganizationSignIn(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idp)
	org := w.Organization(t)
	w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))

	idp.SignInAs("ada")
	b := w.API.NewBrowser()
	start := w.Start(t, b, org.Name)
	if start.Status != http.StatusSeeOther || !strings.HasPrefix(start.Location, idp.AuthorizeURL()+"?") {
		t.Fatalf("the start answers %d %q, want a redirect to %s", start.Status, start.Location, idp.AuthorizeURL())
	}
	u, err := url.Parse(start.Location)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("client_id") != idp.ClientID() || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" ||
		len(q.Get("code_challenge")) < 43 || q.Get("state") == "" || len(q.Get("nonce")) < 16 ||
		q.Get("redirect_uri") != apitest.PublicOrigin+"/v1/auth/oidc/callback" || !strings.Contains(" "+q.Get("scope")+" ", " openid ") {
		t.Errorf("authorization request %v", q)
	}
	if c := strings.Join(start.Header.Values("Set-Cookie"), "|"); !strings.HasPrefix(c, "__Host-pandokos_oidc=") || !strings.Contains(c, "HttpOnly") || !strings.Contains(c, "SameSite=Lax") {
		t.Errorf("the start sets %q", c)
	}
	if n := w.DB.Count(t, "SELECT count(*) FROM pandokos.oidc_login WHERE organization_id = $1::uuid", org.ID); n != 1 {
		t.Errorf("%d sign-in transactions name the organization, want 1", n)
	}

	cbq, _ := idp.Authorize(start.Location)
	hops := b.Navigate(t, "/v1/auth/oidc/callback?"+cbq.Encode())
	if !SignedIn(b, hops) {
		t.Fatalf("the callback ends %+v", Last(hops))
	}
	if n := w.DB.Count(t, "SELECT count(*) FROM pandokos.oidc_login WHERE organization_id = $1::uuid", org.ID); n != 0 {
		t.Errorf("the transaction stays after the callback: %d", n)
	}

	me := object(t, "me", b.Do(t, "GET", "/v1/me", nil, nil), 200)
	sess, _ := me["session"].(map[string]any)
	orgRef, _ := me["organization"].(map[string]any)
	if me["principal_type"] != "user" || sess["method"] != "oidc" || orgRef["id"] != org.ID || !equal(strs(me["roles"]), []string{"organization-admin"}) {
		t.Errorf("me %v", me)
	}
	// The session is the one of an organization user: it acts on the organization.
	if r := b.Do(t, "GET", org.Path("/users"), nil, nil); r.Status != 200 {
		t.Errorf("the session reads the organization's users: %d %s", r.Status, r.Body)
	}
	if list := federated(t, org); len(list) != 1 || list[0]["display_name"] != "Ada Lovelace" || list[0]["email"] != "ada@example.test" || list[0]["sign_in"] != "oidc" {
		t.Errorf("federated users %v", list)
	}

	entries := rowsOf(t, w, org.ID, signInActions...)
	var ok bool
	for _, r := range entries {
		if r.Outcome == "success" && r.Detail["method"] == "oidc" {
			ok = true
		}
	}
	if !ok {
		t.Errorf("no sign-in row of the method oidc in the organization's log: %+v", entries)
	}
	for _, r := range w.DB.PlatformAuditRows(t) {
		if r.Detail["method"] == "oidc" {
			t.Errorf("the platform's log has a sign-in row: %+v", r)
		}
	}
	if created := rowsOf(t, w, org.ID, "user.create"); len(created) != 1 || created[0].Detail["source"] != "idp" {
		t.Errorf("user.create rows %+v", created)
	}
}

// TestOrganizationFromTransaction is T-1630: the organization is the one the stored transaction says.
func TestOrganizationFromTransaction(t *testing.T) {
	t.Parallel()
	idpA, idpB := dbtest.FakeOrganizationIDP(t, people), dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idpA, idpB)
	a, b := w.Organization(t), w.Organization(t)
	w.Seed(t, a, idpA, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
	w.Seed(t, b, idpB, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
	idpA.SignInAs("ada")
	idpB.SignInAs("ada")
	noUsers := func(what string) {
		t.Helper()
		if n := len(federated(t, b)); n != 0 {
			t.Errorf("%s: %d users of B", what, n)
		}
	}

	t.Run("B named in the query of A's callback", func(t *testing.T) {
		br := w.API.NewBrowser()
		start := w.Start(t, br, a.Name)
		q, _ := idpA.Authorize(start.Location)
		q.Set("organization", b.Name)
		sentB := idpB.TokenRequests()
		hops := br.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode())
		// The name in the query changes nothing: A's code goes to A's provider and the sign-in is A's.
		if n := idpB.TokenRequests() - sentB; n != 0 || !SignedIn(br, hops) {
			t.Errorf("signed in %v; B's token endpoint got %d requests at A's callback", SignedIn(br, hops), n)
		}
		if SignedIn(br, hops) {
			me := object(t, "me", br.Do(t, "GET", "/v1/me", nil, nil), 200)
			if o, _ := me["organization"].(map[string]any); o["id"] != a.ID {
				t.Errorf("signed in as %v, want A", o)
			}
		} else if refused, _ := Refused(br, hops); !refused {
			t.Errorf("neither signed in nor refused: %+v", Last(hops))
		}
		noUsers("naming B")
	})

	t.Run("a code of B's provider", func(t *testing.T) {
		br, brB := w.API.NewBrowser(), w.API.NewBrowser()
		startA, startB := w.Start(t, br, a.Name), w.Start(t, brB, b.Name)
		qA, _ := idpA.Authorize(startA.Location)
		qB, _ := idpB.Authorize(startB.Location)
		qA.Set("code", qB.Get("code"))
		hops := br.Navigate(t, "/v1/auth/oidc/callback?"+qA.Encode())
		if refused, _ := Refused(br, hops); !refused {
			t.Errorf("B's code at A's callback: %+v", Last(hops))
		}
		// The state of B's transaction with A's binding cookie.
		br2 := w.API.NewBrowser()
		w.Start(t, br2, a.Name)
		qB2, _ := idpB.Authorize(startB.Location)
		hops = br2.Navigate(t, "/v1/auth/oidc/callback?"+qB2.Encode())
		if refused, _ := Refused(br2, hops); !refused {
			t.Errorf("B's transaction in another browser: %+v", Last(hops))
		}
		noUsers("a foreign code")
	})

	t.Run("replayed", func(t *testing.T) {
		br := w.API.NewBrowser()
		start := w.Start(t, br, a.Name)
		q, _ := idpA.Authorize(start.Location)
		// The first callback clears the binding cookie: keep it, so that only the state can refuse the replay.
		bound := br.Cookie("__Host-pandokos_oidc")
		if bound == "" {
			t.Fatal("the start sets no binding cookie")
		}
		if hops := br.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode()); !SignedIn(br, hops) {
			t.Fatalf("the first callback: %+v", Last(hops))
		}
		again := w.API.NewBrowser()
		again.SetCookie("__Host-pandokos_oidc", br.Cookie("__Host-pandokos_oidc"))
		hops := again.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode())
		if refused, _ := Refused(again, hops); !refused {
			t.Errorf("the replay: %+v", Last(hops))
		}
		holder := w.API.NewBrowser()
		holder.SetCookie("__Host-pandokos_oidc", bound)
		sentA := idpA.TokenRequests()
		hops = holder.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode())
		refused, _ := Refused(holder, hops)
		if n := idpA.TokenRequests() - sentA; n != 0 || !refused {
			t.Errorf("replay with the binding cookie: refused %v, the token endpoint got %d requests", refused, n)
		}
	})

	t.Run("A completes after B has started", func(t *testing.T) {
		brA, brB := w.API.NewBrowser(), w.API.NewBrowser()
		startA := w.Start(t, brA, a.Name)
		w.Start(t, brB, b.Name)
		q, _ := idpA.Authorize(startA.Location)
		hops := brA.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode())
		if !SignedIn(brA, hops) {
			t.Fatalf("A's callback: %+v", Last(hops))
		}
		me := object(t, "me", brA.Do(t, "GET", "/v1/me", nil, nil), 200)
		if o, _ := me["organization"].(map[string]any); o["id"] != a.ID {
			t.Errorf("signed in as %v, want A", o)
		}
	})
}

// TestOrganizationProvisioning is T-1631: users are made and their roles follow the groups.
func TestOrganizationProvisioning(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idp)
	org := w.Organization(t)
	alpha, _ := org.Tenant(t, "alpha")
	beta, _ := org.Tenant(t, "beta")
	w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
	groups := func(g ...string) {
		idp.IDTokenClaims(func(c fakeidp.Claims) fakeidp.Claims { return c.With("groups", g) })
	}
	in := func() string {
		t.Helper()
		br, hops := w.SignIn(t, org.Name, idp, "ada")
		if !SignedIn(br, hops) {
			t.Fatalf("sign-in ends %+v", Last(hops))
		}
		list := federated(t, org)
		if len(list) != 1 {
			t.Fatalf("%d federated users", len(list))
		}
		return list[0]["id"].(string)
	}

	groups("admins", "alpha-admins", "missing-tenant")
	id := in()
	if got := orgRoles(t, w, id); got != "organization-admin" {
		t.Errorf("organization roles %q, want organization-admin", got)
	}
	if got := tenantRoles(t, w, alpha, id); got != "tenant-admin:idp" {
		t.Errorf("roles in alpha %q, want tenant-admin:idp", got)
	}
	if got := tenantRoles(t, w, beta, id); got != "" {
		t.Errorf("roles in beta %q: no rule names it", got)
	}
	// A rule for a tenant that does not exist gives nothing and the log does not name the group.
	if n := w.DB.Count(t, "SELECT count(*) FROM pandokos.membership_role WHERE user_id = $1::uuid", id); n != 1 {
		t.Errorf("%d membership roles, want 1", n)
	}
	if strings.Contains(w.API.Logs.String(), "missing-tenant") {
		t.Error("the log names the group of a rule that gave nothing")
	}

	// A manual membership in another tenant stays, and so does a manual role beside the rule's.
	w.DB.Member(t, mustTenant(t, beta), id, []string{"read-only"})

	groups("auditors")
	if in() != id {
		t.Fatal("the second sign-in is another user")
	}
	if got := orgRoles(t, w, id); got != "organization-auditor" {
		t.Errorf("organization roles %q after losing the group, want exactly organization-auditor", got)
	}
	if got := tenantRoles(t, w, alpha, id); got != "" {
		t.Errorf("roles in alpha %q after losing the group", got)
	}
	if got := tenantRoles(t, w, beta, id); got != "read-only:manual" {
		t.Errorf("the manual membership in beta is %q", got)
	}

	groups("admins", "alpha-admins")
	in()
	if got := tenantRoles(t, w, alpha, id); got != "tenant-admin:idp" {
		t.Errorf("roles in alpha %q when the group comes back", got)
	}
	for _, r := range rowsOf(t, w, org.ID, "user.create", "organization_user.roles") {
		if r.Detail["source"] == nil && r.Action == "user.create" {
			t.Errorf("user.create without a source: %+v", r)
		}
	}
	if rows := rowsOf(t, w, org.ID, "organization_user.roles"); len(rows) < 2 {
		t.Errorf("%d role changes audited, want one for each change of roles", len(rows))
	}
	if rows := rowsOf(t, w, org.ID, "user.create"); len(rows) != 1 {
		t.Errorf("%d user.create rows, want 1", len(rows))
	}
}

// TestOrganizationIdentities is T-1632: the same subject of the same issuer in two organizations is two users.
func TestOrganizationIdentities(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idp)
	a, b := w.Organization(t), w.Organization(t)
	for _, o := range []*apitest.Organization{a, b} {
		w.Seed(t, o, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
	}
	before := w.DB.Count(t, "SELECT count(*) FROM pandokos.user_identity")
	for _, o := range []*apitest.Organization{a, b} {
		if br, hops := w.SignIn(t, o.Name, idp, "ada"); !SignedIn(br, hops) {
			t.Fatalf("sign-in at %s ends %+v", o.Name, Last(hops))
		}
	}
	la, lb := federated(t, a), federated(t, b)
	if len(la) != 1 || len(lb) != 1 || la[0]["id"] == lb[0]["id"] {
		t.Fatalf("users of A %v, of B %v: want two users", la, lb)
	}
	if n := w.DB.Count(t, "SELECT count(*) FROM pandokos.organization_user_identity WHERE subject = 'ada'"); n != 2 {
		t.Errorf("%d identities, want 2", n)
	}
	if n := w.DB.Count(t, "SELECT count(*) FROM pandokos.user_identity"); n != before {
		t.Errorf("user_identity changed: %d, was %d", n, before)
	}
	// A's user does not read B's organization.
	br, _ := w.SignIn(t, a.Name, idp, "ada")
	if r := br.Do(t, "GET", b.Path("/users"), nil, nil); r.Status != 404 {
		t.Errorf("A's user at B's users: %d", r.Status)
	}
}

// TestOrganizationRefusals is T-1633: a refusal is audited where the organization is known and says nothing of why.
func TestOrganizationRefusals(t *testing.T) {
	t.Parallel()
	idp, away := dbtest.FakeOrganizationIDP(t, people), dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idp, away)
	// The start answers the same redirect to whatever the cause.
	t.Run("the start", func(t *testing.T) {
		none, off, suspended, deleted := w.Organization(t), w.Organization(t), w.Organization(t), w.Organization(t)
		w.Seed(t, off, idp, dbtest.WithDisabledProvider())
		w.Seed(t, suspended, idp)
		w.Seed(t, deleted, idp)
		if r := w.API.Do(t, "POST", "/v1/organizations/"+suspended.ID+"/suspend", w.API.PlatformKey(), map[string]any{"reason": "test"}, nil); r.Status != 200 {
			t.Fatalf("suspend: %d %s", r.Status, r.Body)
		}
		status(t, "delete the provider", deleted.Admin.Do(t, "DELETE", Path(deleted), nil, nil), 200)
		var want string
		for name, org := range map[string]string{"unknown": "no-such-organization", "no provider": none.Name, "disabled": off.Name, "suspended": suspended.Name, "deleted": deleted.Name} {
			br := w.API.NewBrowser()
			hop := w.Start(t, br, org)
			if refused, reason := Refused(br, []apitest.Hop{hop}); !refused || reason == "" {
				t.Errorf("%s: the start answers %d %q", name, hop.Status, hop.Location)
				continue
			}
			if want == "" {
				want = hop.Location
			}
			if hop.Location != want {
				t.Errorf("%s: the start redirects to %q, the others to %q", name, hop.Location, want)
			}
			if c := hop.Header.Values("Set-Cookie"); len(c) != 0 && strings.Contains(strings.Join(c, "|"), "__Host-pandokos_oidc=") && !strings.Contains(strings.Join(c, "|"), "Max-Age=0") {
				t.Errorf("%s: a binding cookie is set", name)
			}
		}
		if n := w.DB.Count(t, "SELECT count(*) FROM pandokos.oidc_login WHERE organization_id IS NOT NULL"); n != 0 {
			t.Errorf("%d transactions were stored for refused starts", n)
		}
	})

	t.Run("the callback", func(t *testing.T) {
		org := w.Organization(t)
		w.Seed(t, org, idp, dbtest.WithGroupRules(rules...)) // no auto-provision
		reasons := func() []string {
			var out []string
			for _, r := range rowsOf(t, w, org.ID, signInActions...) {
				if r.Outcome == "failure" {
					out = append(out, r.Detail["reason"].(string))
				}
			}
			return out
		}
		expect := func(what string, br *apitest.Browser, hops []apitest.Hop, reason string) {
			t.Helper()
			refused, shown := Refused(br, hops)
			if !refused {
				t.Errorf("%s: %+v", what, Last(hops))
				return
			}
			if shown != "sign_in_failed" && shown != "unavailable" {
				t.Errorf("%s: the redirect says %q", what, shown)
			}
			if loc := Last(hops).Location; strings.Contains(loc, "unmapped") || strings.Contains(loc, "disabled") || strings.Contains(loc, "suspended") {
				t.Errorf("%s: the redirect reveals the reason: %s", what, loc)
			}
			if reason != "" {
				found := false
				for _, r := range reasons() {
					found = found || r == reason
				}
				if !found {
					t.Errorf("%s: the log of the organization has the reasons %v, want %s", what, reasons(), reason)
				}
			}
		}

		br, hops := w.SignIn(t, org.Name, idp, "ada")
		expect("an unknown subject without provisioning", br, hops, "unmapped_subject")
		if n := len(federated(t, org)); n != 0 {
			t.Errorf("%d users made without provisioning", n)
		}

		// A known person who is disabled.
		w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
		if br, hops = w.SignIn(t, org.Name, idp, "ada"); !SignedIn(br, hops) {
			t.Fatalf("sign-in: %+v", Last(hops))
		}
		id := federated(t, org)[0]["id"].(string)
		status(t, "disable", org.Do(t, "POST", "/users/"+id+"/disable", map[string]any{}, nil), 200)
		br, hops = w.SignIn(t, org.Name, idp, "ada")
		expect("a disabled user", br, hops, "user_disabled")
		status(t, "enable", org.Do(t, "POST", "/users/"+id+"/enable", map[string]any{}, nil), 200)

		// The provider is deleted between the start and the callback.
		idp.SignInAs("ada")
		br = w.API.NewBrowser()
		start := w.Start(t, br, org.Name)
		q, _ := idp.Authorize(start.Location)
		status(t, "delete the provider", org.Admin.Do(t, "DELETE", Path(org), nil, nil), 200)
		hops = br.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode())
		expect("a deleted provider", br, hops, "")

		// The organization is suspended between the start and the callback.
		w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(rules...))
		br = w.API.NewBrowser()
		start = w.Start(t, br, org.Name)
		q, _ = idp.Authorize(start.Location)
		if r := w.API.Do(t, "POST", "/v1/organizations/"+org.ID+"/suspend", w.API.PlatformKey(), map[string]any{"reason": "test"}, nil); r.Status != 200 {
			t.Fatalf("suspend: %d %s", r.Status, r.Body)
		}
		hops = br.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode())
		expect("a suspended organization", br, hops, "")
		w.API.Do(t, "POST", "/v1/organizations/"+org.ID+"/reactivate", w.API.PlatformKey(), map[string]any{"reason": "test"}, nil)

		// The provider is away: at the start and at the callback, the redirect of an outage.
		idp.SignInAs("ada")
		br = w.API.NewBrowser()
		start = w.Start(t, br, org.Name)
		q, _ = idp.Authorize(start.Location)
		idp.Stop()
		hops = br.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode())
		expect("a provider that is away at the callback", br, hops, "")
		idp.Resume()
		// The metadata of a provider that was reached is kept: the start of one that never was reached finds it away.
		gone := w.Organization(t)
		w.Seed(t, gone, away)
		away.Stop()
		br = w.API.NewBrowser()
		hop := w.Start(t, br, gone.Name)
		expect("a provider that is away at the start", br, []apitest.Hop{hop}, "")
	})
}

func mustTenant(t testing.TB, id string) tenantID {
	t.Helper()
	tid, err := parseTenant(id)
	if err != nil {
		t.Fatal(err)
	}
	return tid
}

// TestOrganizationTransactionWithTheSigninOff: a transaction that names an organization, taken by a process on which the
// sign-in of organizations is off (a rolling change of auth.organization_oidc.enabled), is an unknown state and not a
// failure of the process.
func TestOrganizationTransactionWithTheSigninOff(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	on := NewWorld(t, Config{}, idp)
	org := on.Organization(t)
	on.MustRegister(t, org, idp, nil)
	idp.SignInAs("ada")
	start := on.Start(t, on.API.NewBrowser(), org.Name)
	if start.Status != http.StatusSeeOther || !strings.HasPrefix(start.Location, idp.AuthorizeURL()) {
		t.Fatalf("the start: %d %q", start.Status, start.Location)
	}
	var cookie string
	for _, c := range start.Header.Values("Set-Cookie") {
		if strings.HasPrefix(c, "__Host-pandokos_oidc=") {
			cookie = strings.SplitN(c, ";", 2)[0]
		}
	}
	if cookie == "" {
		t.Fatal("the start sets no binding cookie")
	}
	q, _ := idp.Authorize(start.Location)

	// The process has the platform's provider (the nil dereference was on the organization's relying party) and not the
	// organizations'.
	_, platform := apitest.NewPeopleOIDC(t, apitest.PeopleConfig{}, apitest.OIDCConfig{})
	off := &World{API: apitest.NewPeopleOn(t, on.DB, apitest.PeopleConfig{Admin: func(o *admin.Options) {
		o.OIDC = platform.Provider
		o.Auth.PostSignInPath = "/console"
		o.Origin.Public = apitest.PublicOrigin
		o.OrganizationOIDC = admin.OrganizationOIDCOptions{Enabled: false}
	}}), DB: on.DB}
	br := off.API.NewBrowser()
	br.Header = http.Header{"Cookie": {cookie}}
	hops := br.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode())
	if refused, shown := Refused(br, hops); !refused || shown != "state_unknown" && shown != "sign_in_failed" {
		t.Errorf("the callback at a process with the sign-in off: %+v, want a refusal redirect and no panic", Last(hops))
	}
}
