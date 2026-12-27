package signin

import (
	"crypto/x509"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
)

// Config is the installation's side of a World.
type Config struct {
	// Disabled is auth.organization_oidc.enabled set to false.
	Disabled bool
	// PrivateHosts is auth.organization_oidc.private_hosts; "localhost" (where the fake providers listen) when nil.
	PrivateHosts []string
	// PublicOnly makes the list empty: an issuer on a private address is refused.
	PublicOnly bool
	// UpgradePending leaves the upgrade of the installation incomplete (the organizations are made as v0.4.1 left them).
	UpgradePending bool
	// Database is where the API runs; a new one when nil.
	Database *dbtest.Database
	// Pin is the organization of a cell that serves one only.
	Pin tenant.Pin
	// Admin changes the options of the API, last.
	Admin func(*admin.Options)
}

// World is an administration API with the sign-in of organizations on, and the fake providers it trusts.
//
// The wiring it needs from part C8 and C9 is this field of admin.Options, which does not exist before them:
//
//	OrganizationOIDC admin.OrganizationOIDCOptions
//	type OrganizationOIDCOptions struct {
//		Enabled      bool          // auth.organization_oidc.enabled
//		PrivateHosts []string      // auth.organization_oidc.private_hosts
//		Guard        *egress.Guard // the egress of the metadata, the key set and the token endpoint; no redirect is followed
//	}
//
// The handler makes the relying party of an organization (oidc.New) and the key cache from it, with the keyring of
// Options and auth.public_origin of Options.Origin.
type World struct {
	API    *apitest.API
	DB     *dbtest.Database
	Config Config
	Guard  *egress.Guard
}

// NewWorld makes an API on a migrated database whose egress trusts the authorities of the providers.
func NewWorld(tb testing.TB, cfg Config, idps ...*fakeidp.Server) *World {
	tb.Helper()
	pool := x509.NewCertPool()
	for _, idp := range idps {
		pem, err := os.ReadFile(idp.CAFile())
		if err != nil {
			tb.Fatal(err)
		}
		pool.AppendCertsFromPEM(pem)
	}
	guard, err := egress.New(egress.Options{ConnectTimeout: 2 * time.Second, RootCAs: pool})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(guard.CloseIdleConnections)
	hosts := cfg.PrivateHosts
	if hosts == nil && !cfg.PublicOnly {
		hosts = []string{"localhost"}
	}
	w := &World{Config: cfg, Guard: guard}
	if cfg.Database == nil {
		cfg.Database = dbtest.NewMigrated(tb)
	}
	w.API = apitest.NewPeopleOn(tb, cfg.Database, apitest.PeopleConfig{Admin: func(o *admin.Options) {
		o.Origin.Public = apitest.PublicOrigin
		o.Auth.PostSignInPath = "/console"
		if cfg.Pin.Pinned() {
			apitest.WithBase(func(b *admin.BaseOptions) {
				b.Pin, b.DB = cfg.Pin, cfg.Database.OpenPinned(tb, store.RoleAdmin, cfg.Pin, nil)
			})(o)
		}
		o.OrganizationOIDC = admin.OrganizationOIDCOptions{Enabled: !cfg.Disabled, PrivateHosts: hosts, Guard: guard}
		if cfg.Admin != nil {
			cfg.Admin(o)
		}
	}})
	w.API.PublicOrigin = apitest.PublicOrigin
	w.DB = w.API.DB
	return w
}

// Organization makes an organization with ten tenants allowed, once the upgrade is complete unless the config says
// otherwise.
func (w *World) Organization(tb testing.TB) *apitest.Organization {
	tb.Helper()
	org := w.API.Organization(tb, apitest.UniqueName("org"), 10)
	if !w.Config.UpgradePending {
		w.DB.CompleteUpgrade(tb)
	}
	return org
}

// Path is the route of the provider of the organization.
func Path(org *apitest.Organization) string { return org.Path("/signin-provider") }

// Put registers or replaces the provider as the organization's administrator does.
func (w *World) Put(tb testing.TB, org *apitest.Organization, body map[string]any) *apitest.Response {
	tb.Helper()
	return org.Admin.Do(tb, http.MethodPut, Path(org), body, nil)
}

// Register registers the fake provider for the organization through the API; the members of extra are added to the body.
func (w *World) Register(tb testing.TB, org *apitest.Organization, idp *fakeidp.Server, extra map[string]any) *apitest.Response {
	tb.Helper()
	body := map[string]any{"issuer": idp.Issuer(), "client_id": idp.ClientID(), "client_secret": idp.ClientSecret(), "display_name": "Organization sign-on"}
	for k, v := range extra {
		body[k] = v
	}
	w.API.Track(idp.ClientSecret())
	return w.Put(tb, org, body)
}

// MustRegister is Register that fails the test unless the answer is 200.
func (w *World) MustRegister(tb testing.TB, org *apitest.Organization, idp *fakeidp.Server, extra map[string]any) {
	tb.Helper()
	if r := w.Register(tb, org, idp, extra); r.Status != http.StatusOK {
		tb.Fatalf("register the provider of %s: %d %s", org.Name, r.Status, r.Body)
	}
}

// Seed writes the provider as dbtest.SeedSigninProvider does, with the keyring of the API.
func (w *World) Seed(tb testing.TB, org *apitest.Organization, idp *fakeidp.Server, opts ...dbtest.SigninOption) {
	tb.Helper()
	id, err := organization.ParseID(org.ID)
	if err != nil {
		tb.Fatal(err)
	}
	w.DB.SeedSigninProvider(tb, w.API.Keyring, id, idp, opts...)
}

// Start navigates to the start of a sign-in naming the organization and returns the hop.
func (w *World) Start(tb testing.TB, b *apitest.Browser, orgName string) apitest.Hop {
	tb.Helper()
	hops := b.Navigate(tb, "/v1/auth/oidc/start?organization="+url.QueryEscape(orgName))
	return hops[len(hops)-1]
}

// SignIn runs a whole sign-in of the person at the provider through the organization and returns the browser and every
// hop from the start to the end.
func (w *World) SignIn(tb testing.TB, orgName string, idp *fakeidp.Server, subject string) (*apitest.Browser, []apitest.Hop) {
	tb.Helper()
	idp.SignInAs(subject)
	b := w.API.NewBrowser()
	start := w.Start(tb, b, orgName)
	if start.Status != http.StatusSeeOther || !strings.HasPrefix(start.Location, idp.AuthorizeURL()) {
		return b, []apitest.Hop{start}
	}
	q, _ := idp.Authorize(start.Location)
	return b, append([]apitest.Hop{start}, b.Navigate(tb, "/v1/auth/oidc/callback?"+q.Encode())...)
}

// Last is the last hop.
func Last(h []apitest.Hop) apitest.Hop { return h[len(h)-1] }

// SignedIn reports whether the sign-in ended at the console with a session.
func SignedIn(b *apitest.Browser, hops []apitest.Hop) bool {
	end := Last(hops)
	return end.Status == http.StatusSeeOther && end.Location == "/console" && b.Token() != ""
}

// Refused reports whether the sign-in ended at the console with an error and without a session, and the value of the
// error.
func Refused(b *apitest.Browser, hops []apitest.Hop) (bool, string) {
	end := Last(hops)
	u, err := url.Parse(end.Location)
	if err != nil || end.Status != http.StatusSeeOther || u.Path != "/console" || b.Token() != "" {
		return false, ""
	}
	return u.Query().Get("sign_in_error") != "", u.Query().Get("sign_in_error")
}
