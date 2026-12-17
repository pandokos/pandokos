//go:build upgrade && sprint134

package upgrade

import (
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// platformSignIn signs a person in through the platform's provider at the process, with the fake provider's claims, and
// returns the browser and the last hop. The administration listener answers at the address that auth.public_origin names.
func platformSignIn(t *testing.T, p *instance.Process, idp *fakeidp.Server, organization string) (*apitest.Browser, apitest.Hop) {
	t.Helper()
	b := apitest.NewBrowserAt(p.Scheme+"://"+p.Admin, http.DefaultTransport)
	path := "/v1/auth/oidc/start"
	if organization != "" {
		path += "?organization=" + url.QueryEscape(organization)
	}
	start := b.Navigate(t, path)
	hop := start[len(start)-1]
	if hop.Status != http.StatusSeeOther || !strings.HasPrefix(hop.Location, idp.AuthorizeURL()) {
		return b, hop
	}
	q, _ := idp.Authorize(hop.Location)
	hops := b.Navigate(t, "/v1/auth/oidc/callback?"+q.Encode())
	return b, hops[len(hops)-1]
}

func memberships(t *testing.T, b *apitest.Browser) string {
	t.Helper()
	r := b.Do(t, http.MethodGet, "/v1/me", nil, nil)
	if r.Status != 200 {
		t.Fatalf("getMe: %d %s", r.Status, r.Body)
	}
	var m adminapi.Me
	r.JSON(t, &m)
	var parts []string
	for _, ms := range m.Memberships {
		parts = append(parts, ms.Tenant.Name+":"+strings.Join(ms.Roles, "+"))
	}
	return strings.Join(parts, ",")
}

// TestFederatedPlatformUserSignsInThroughItsOrganization is T-1643: a federated platform user with memberships in the
// tenants of one organization, made by v0.4.1 through the platform's provider, keeps signing in through it before and
// after the completion; once its organization registers the issuer, the user signs in naming the organization with the same
// memberships.
func TestFederatedPlatformUserSignsInThroughItsOrganization(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := w.tenants["a"]

	// The platform's provider is the world's fake provider; v0.4.1 gives the person a membership by a group rule.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	w.idp.RegisterRedirectURI("http://" + addr + "/v1/auth/oidc/callback")
	w.idp.IDTokenClaims(func(c fakeidp.Claims) fakeidp.Claims {
		return c.With("name", "Federated Person").With("email", "federated@example.test").With("groups", []string{"engineers"})
	})
	w.idp.SignInAs("federated-person")
	clientSecret := testutil.WriteSecret(t, "oidc-client", w.idp.ClientSecret())
	oidcEnv := []string{
		"PANDOKOS_LISTENERS_ADMIN_ADDRESS=" + addr, "PANDOKOS_AUTH_PUBLIC_ORIGIN=http://" + addr,
		"PANDOKOS_AUTH_OIDC_ENABLED=true", "PANDOKOS_AUTH_OIDC_AUTO_PROVISION=true", "PANDOKOS_AUTH_OIDC_ISSUER=" + w.idp.Issuer(),
		"PANDOKOS_AUTH_OIDC_CLIENT_ID=" + w.idp.ClientID(), "PANDOKOS_AUTH_OIDC_CLIENT_SECRET_FILE=" + clientSecret,
		"PANDOKOS_AUTH_OIDC_PRIVATE_HOSTS=localhost", "PANDOKOS_AUTH_OIDC_GROUP_MAPPINGS=tenant:" + a.Name + ":tenant-admin=engineers",
		"PANDOKOS_AUTH_ORGANIZATION_OIDC_PRIVATE_HOSTS=localhost",
	}
	w.proc.Stop(t)
	w.inst.Env = append(w.inst.Env, oidcEnv...)
	w.env = append(w.env, oidcEnv...)
	old := w.inst.Serve(t)
	old.Ready(t)
	w.proc = old

	// v0.4.1: the person signs in and holds the membership the rule gave.
	b, end := platformSignIn(t, old, w.idp, "")
	if end.Status != http.StatusSeeOther || strings.Contains(end.Location, "sign_in_error") || b.Token() == "" {
		t.Fatalf("the sign-in through the platform's provider on v0.4.1 ended with %d %q", end.Status, end.Location)
	}
	want := memberships(t, b)
	if want != a.Name+":tenant-admin" {
		t.Fatalf("memberships on v0.4.1: %q", want)
	}

	// After the upgrade, before and after the completion, the same.
	p, _, proc := quietUpgrade(t, w)
	check := func(when string, pr *instance.Process) {
		t.Helper()
		testutil.Eventually(t, time.Minute, "the platform's provider works "+when, func() bool {
			b, end := platformSignIn(t, pr, w.idp, "")
			return end.Status == http.StatusSeeOther && !strings.Contains(end.Location, "sign_in_error") && b.Token() != "" && memberships(t, b) == want
		})
	}
	check("on the new binary", proc)
	completeUpgrade(t, w)
	proc.Stop(t)
	proc = p.Start(t)
	proc.Ready(t)
	check("after the completion", proc)

	// The organization registers the issuer: the person is a user of the organization with the same memberships.
	org := w.organizationOf(t, a.ID)
	keyFile := filepath.Join(t.TempDir(), "organization.key")
	if code, out, errs := proc.CLI(t, w.admin, "organization", "administrator", "--key-out", keyFile, org); code != 0 {
		t.Fatalf("organization administrator: exit %d\n%s%s", code, out, errs)
	}
	if code, out, errs := proc.CLI(t, keyFile, "organization", "signin-provider", "set", org, "--issuer", w.idp.Issuer(), "--client-id", w.idp.ClientID(),
		"--client-secret-file", clientSecret, "--display-name", "Upgrade"); code != 0 {
		t.Fatalf("organization signin-provider set: exit %d\n%s%s", code, out, errs)
	}
	testutil.Eventually(t, time.Minute, "the person signs in naming the organization", func() bool {
		b, end := platformSignIn(t, proc, w.idp, org)
		return end.Status == http.StatusSeeOther && !strings.Contains(end.Location, "sign_in_error") && b.Token() != "" && memberships(t, b) == want
	})
	b, _ = platformSignIn(t, proc, w.idp, org)
	r := b.Do(t, http.MethodGet, "/v1/me", nil, nil)
	var m adminapi.Me
	r.JSON(t, &m)
	if m.Organization == nil || m.Organization.Name != org || m.Session == nil || m.Session.Method != "oidc" {
		t.Errorf("getMe after the registration: %+v", m)
	}
}
