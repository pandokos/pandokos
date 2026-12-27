package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/account"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/jwks"
	"github.com/pandokos/pandokos/internal/kernel/oidc"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/session"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// The sign-in of the people of an organization through its provider (sprint 13.4, section 5.8): the start and the callback
// are the platform's, with the organization stored in the transaction. Whoever is told no, is told the redirect of an
// outage and nothing of why; the organization's log, where it is known, says why.

// signinRelyingParties are the key cache and the client of the token endpoint that the providers of organizations share:
// the egress of the installation, the hosts of auth.organization_oidc.private_hosts, no redirect.
type signinRelyingParties struct {
	cache *jwks.Cache
	http  *http.Client
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newSigninRelyingParties(o OrganizationOIDCOptions, s *server) (*signinRelyingParties, error) {
	if !o.Enabled || o.Guard == nil {
		return nil, nil
	}
	hosts := make([]string, 0, len(o.PrivateHosts))
	private := map[string]bool{}
	for _, h := range o.PrivateHosts {
		hosts = append(hosts, strings.ToLower(h))
		private[strings.ToLower(h)] = true
	}
	or := func(d, def time.Duration) time.Duration {
		if d > 0 {
			return d
		}
		return def
	}
	cache, err := jwks.New(jwks.Options{
		Transport: o.Guard.Transport, PrivateHosts: hosts,
		FetchTimeout: or(o.JWKS.FetchTimeout, 5*time.Second), RefreshInterval: or(o.JWKS.RefreshInterval, 15*time.Minute),
		MinRefetchInterval: or(o.JWKS.MinRefetchInterval, 10*time.Second), MaxStale: or(o.JWKS.MaxStale, 6*time.Hour), Logger: s.log,
	})
	if err != nil {
		return nil, err
	}
	pub, priv := o.Guard.Transport(false), o.Guard.Transport(true)
	return &signinRelyingParties{cache: cache, http: &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if private[strings.ToLower(r.URL.Hostname())] {
				return priv.RoundTrip(r)
			}
			return pub.RoundTrip(r)
		}),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       10 * time.Second,
	}}, nil
}

// organizationSigninOn says whether the installation lets the people of organizations sign in through a provider.
func (s *server) organizationSigninOn() bool {
	return s.orgOIDC.Enabled && s.orgRP != nil && s.accounts != nil
}

var (
	errSigninOff        = fmt.Errorf("%w: sign-in of organizations is off", authz.ErrUnavailable)
	errNoSigninProvider = errors.New("admin: the organization has no usable sign-in provider")
)

// noOrganization is the ID of no organization: the first UUID of version 7, of 1970. It stands for a name that no
// organization has, so that the reads of an organization run for such a name too.
var noOrganization, _ = organization.ParseID("00000000-0000-7000-8000-000000000000")

// organizationNamed resolves a name, in the platform scope: the organization, whatever its state, or noOrganization. A cell
// that serves one organization knows no other.
func (s *server) organizationNamed(ctx context.Context, name string) (id organization.ID, active bool, err error) {
	var row queries.PandokosOrganization
	err = s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		row, err = queries.New(tx).GetOrganizationByName(ctx, strings.ToLower(name))
		return err
	})
	if IsNoRowsErr(err) {
		return noOrganization, false, nil
	}
	if err != nil {
		return organization.ID{}, false, err
	}
	id, err = organization.ParseID(row.ID)
	if err == nil && s.pin.Pinned() && !s.pin.AllowsOrganization(id) {
		return noOrganization, false, nil
	}
	return id, row.State == string(organization.StateActive), err
}

// signinProvider is the provider of an organization at a sign-in: its row, its rules and its relying party.
type signinProvider struct {
	row   queries.GetOrganizationSigninProviderRow
	rules []oidc.OrganizationRule
	rp    *oidc.Provider
}

// loadSigninProvider reads the provider of an active organization, enabled, with the upgrade complete, and makes its relying
// party. An organization without one, and noOrganization, take the same statements, so that how long the answer takes does
// not say which it was. withSecret opens the client secret: the start does not need it, and it does not ask the key service for it.
func (s *server) loadSigninProvider(ctx context.Context, org organization.ID, withSecret bool) (*signinProvider, error) {
	complete, err := s.keys.UpgradeComplete(ctx)
	if err != nil {
		return nil, err
	}
	if !complete {
		return nil, errNoSigninProvider
	}
	p := &signinProvider{}
	clientSecret := secret.New("not-needed-to-start")
	scope := org
	if org == noOrganization && s.pin.Pinned() {
		scope = s.pin.Organization() // a cell reads in the scope of its own organization only
	}
	err = s.db.WithOrganization(ctx, scope, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		// Both are read before either is judged.
		o, err := q.GetOrganization(ctx, org.String())
		if err != nil && !IsNoRowsErr(err) {
			return err
		}
		if p.row, err = q.GetOrganizationSigninProvider(ctx, org.String()); err != nil {
			return err
		}
		if o.State != string(organization.StateActive) || !p.row.Enabled {
			return errNoSigninProvider
		}
		if !withSecret {
			return nil
		}
		sealed, err := q.GetOrganizationSigninProviderSecret(ctx, org.String())
		if err != nil {
			return err
		}
		clientSecret, err = s.keys.OpenOrganizationSecret(ctx, tx, org, vault.PurposeSigninProvider, sealed.ClientSecretKeyVersion, sealed.ClientSecret)
		return err
	})
	if IsNoRowsErr(err) {
		return nil, errNoSigninProvider
	}
	if err != nil {
		return nil, err
	}
	if p.rules, err = oidc.ParseOrganizationRules(p.row.GroupRules); err != nil {
		return nil, err
	}
	p.rp, err = oidc.New(oidc.Options{
		Issuer: p.row.Issuer, ClientID: p.row.ClientID, ClientSecret: clientSecret, ClientAuth: p.row.ClientAuth,
		RedirectURI: strings.TrimRight(s.origin.Public, "/") + signinCallbackPath, Scopes: p.row.Scopes, Algorithms: p.row.Algorithms,
		NameClaim: p.row.NameClaim, EmailClaim: p.row.EmailClaim, GroupsClaim: p.row.GroupsClaim,
		Cache: s.orgRP.cache, HTTP: s.orgRP.http, Logger: s.log,
	})
	return p, err
}

// organizationMethod is the answer of getAuthMethods for an organization: the method of its provider, or nothing.
func (s *server) organizationMethod(ctx context.Context, name string) (adminapi.OidcAuthMethod, error) {
	none := adminapi.OidcAuthMethod{}
	if !s.organizationSigninOn() {
		return none, nil
	}
	org, _, err := s.organizationNamed(ctx, name)
	if err != nil {
		return none, err
	}
	p, err := s.loadSigninProvider(ctx, org, false)
	if errors.Is(err, errNoSigninProvider) {
		return none, nil
	}
	if err != nil {
		return none, err
	}
	display := p.row.DisplayName
	return adminapi.OidcAuthMethod{Enabled: true, DisplayName: display, StartPath: "/v1/auth/oidc/start?organization=" + url.QueryEscape(strings.ToLower(name))}, nil
}

// organizationSigninFailed records a refused sign-in in the log of the organization, within the cap, and logs the reason.
func (s *server) organizationSigninFailed(ctx context.Context, st *reqState, org organization.ID, reason, userID, subject string) {
	audited := false
	if s.limiter.allow(personOf(org, tenant.ID{}, userID, subject)) {
		e := audit.Event{
			Actor:  audit.Actor{Type: audit.ActorAnonymous},
			Action: "auth.failure", ResourceType: "user", ResourceID: userID, Outcome: "failure", RequestID: st.id,
			Detail: map[string]any{"reason": reason, "method": "oidc", "listener": "admin"},
		}
		if subject != "" {
			e.Detail["subject"] = subject
		}
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		audited = s.db.Platform(c, func(c context.Context, tx store.Tx) error { return audit.RecordOrganization(c, tx, org, e) }) == nil
	}
	s.log.Warn("authentication failed", "listener", "admin", "request_id", st.id, "reason", reason, "audited", audited)
}

// startOrganizationSignIn is the start for a person of the organization named.
func (s *server) startOrganizationSignIn(ctx context.Context, st *reqState, name string) (*oidc.Provider, organization.ID, error) {
	if !s.organizationSigninOn() {
		return nil, organization.ID{}, errSigninOff
	}
	org, active, err := s.organizationNamed(ctx, name)
	if err != nil {
		return nil, org, err
	}
	p, err := s.loadSigninProvider(ctx, org, false)
	if errors.Is(err, errNoSigninProvider) {
		switch {
		case org == noOrganization:
			// The log of the platform, as for a password.
			s.oidcFailed(ctx, st, "unknown_organization", "", "", tenant.ID{})
		case !active:
			s.organizationSigninFailed(ctx, st, org, "organization_inactive", "", "")
		default:
			s.organizationSigninFailed(ctx, st, org, "no_provider", "", "")
		}
	}
	if err != nil {
		return nil, org, err
	}
	return p.rp, org, nil
}

// completeOrganizationSignIn is the callback of a transaction that was started for the organization.
func (s *server) completeOrganizationSignIn(ctx context.Context, st *reqState, query url.Values, org organization.ID) (*adminapi.Redirect, error) {
	failed := func(reason, userID, subject string) (*adminapi.Redirect, error) {
		s.stats.oidc.Add("oidc", account.SignInRefused)
		s.organizationSigninFailed(ctx, st, org, reason, userID, subject)
		return s.postSignIn("sign_in_failed"), nil
	}
	p, err := s.loadSigninProvider(ctx, org, true)
	if errors.Is(err, errNoSigninProvider) {
		return failed("no_provider", "", "")
	}
	if err != nil {
		return s.oidcUnavailable(st, err), nil
	}
	id, err := p.rp.Complete(ctx, st.seed, query)
	if err != nil {
		var f *oidc.Failure
		if errors.As(err, &f) {
			return failed(f.Reason, "", "")
		}
		return s.oidcUnavailable(st, err), nil
	}
	in, err := s.organizationFederatedInput(ctx, org, p, id, st.presented)
	if err != nil {
		return s.oidcUnavailable(st, err), nil
	}
	res, err := s.accounts.SignInOrganizationFederated(ctx, in)
	if err != nil {
		var r *account.Refusal
		if errors.As(err, &r) {
			result := account.SignInRefused
			if r.Reason == "user_disabled" {
				result = account.SignInDisabled
			}
			s.stats.oidc.Add("oidc", result)
			s.organizationSigninFailed(ctx, st, org, r.Reason, r.UserID, id.Subject)
			return s.postSignIn("sign_in_failed"), nil
		}
		if c := store.ErrorConstraint(err); c == "organization_active" || c == "organization_signin_provider_enabled" {
			return failed("no_provider", "", "")
		}
		return s.oidcUnavailable(st, err), nil
	}
	s.stats.oidc.Add("oidc", account.SignInOK)
	setCookie(ctx, session.Cookie(res.Token))
	return &adminapi.Redirect{Location: s.postSignInPath()}, nil
}

// organizationFederatedInput gives the rules of the provider their groups: the tenants that rules name are looked up among
// the organization's each time, and a rule whose tenant does not exist, or names a role that cannot be held in a tenant, is
// skipped with a line that gives its position only.
func (s *server) organizationFederatedInput(ctx context.Context, org organization.ID, p *signinProvider, id oidc.Identity, presented string) (account.OrganizationFederatedInput, error) {
	in := account.OrganizationFederatedInput{
		Organization: org, Issuer: p.row.Issuer, Subject: id.Subject, DisplayName: id.Name, Email: id.Email,
		AutoProvision: p.row.AutoProvision, Presented: presented,
	}
	var tenantRule bool
	for _, r := range p.rules {
		in.Reconcile = in.Reconcile || r.Organization
		tenantRule = tenantRule || !r.Organization
	}
	in.ReconcileTenants = tenantRule
	roles, byName := oidc.OrganizationGrants(p.rules, id.Groups)
	in.OrganizationRoles = roles
	if !tenantRule {
		return in, nil
	}
	ids := map[string]string{}
	err := s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		var after *string
		for {
			rows, err := queries.New(tx).ListOrganizationTenants(ctx, queries.ListOrganizationTenantsParams{AfterID: after, PageSize: 200})
			if err != nil {
				return err
			}
			for _, r := range rows {
				ids[r.Name] = r.ID
			}
			if len(rows) < 200 {
				return nil
			}
			after = &rows[len(rows)-1].ID
		}
	})
	if err != nil {
		return in, err
	}
	requestID := stateOf(ctx).id
	skip := map[string]bool{} // by "tenant name:role": the rules that give nothing
	for i, r := range p.rules {
		if r.Organization {
			continue
		}
		if _, ok := ids[r.Tenant]; !ok {
			ruleSkipped(s.log, i+1, requestID)
			skip[r.Tenant+":"+r.Role] = true
			continue
		}
		if !ruleRole(r.Role) {
			ruleSkipped(s.log, i+1, requestID)
			skip[r.Tenant+":"+r.Role] = true
		}
	}
	in.TenantRoles = map[string][]string{}
	for name, roles := range byName {
		for _, role := range roles {
			if !skip[name+":"+role] {
				in.TenantRoles[ids[name]] = append(in.TenantRoles[ids[name]], role)
			}
		}
	}
	// The roles are read again in the transaction that assigns them: a custom role deleted or deactivated since is not assigned.
	in.Assignable = func(ctx context.Context, q *queries.Queries, tid tenant.ID, roles []string) ([]string, error) {
		kept, dropped, err := keepAssignable(ctx, q, roles)
		for _, role := range dropped {
			for i, r := range p.rules {
				if !r.Organization && r.Role == role && ids[r.Tenant] == tid.String() {
					ruleSkipped(s.log, i+1, requestID)
				}
			}
		}
		return kept, err
	}
	return in, nil
}

// keepAssignable splits roles into those that the tenant of q may give now (built-in roles and active custom roles) and
// those that it may not.
func keepAssignable(ctx context.Context, q *queries.Queries, roles []string) (kept, dropped []string, err error) {
	var custom []string
	for _, role := range roles {
		if _, builtin := authz.RoleByName(role); !builtin {
			custom = append(custom, role)
		}
	}
	states, err := lockCustomRoles(ctx, q, custom)
	if err != nil {
		return nil, nil, err
	}
	for _, role := range roles {
		if _, builtin := authz.RoleByName(role); builtin || states[role] == "active" {
			kept = append(kept, role)
		} else {
			dropped = append(dropped, role)
		}
	}
	return kept, dropped, nil
}

// signinRulesOwnRoles says whether the provider of the organization has a rule that gives an organization role: the
// roles of its federated users are the provider's, not the administrator's.
func signinRulesOwnRoles(rules []string) bool {
	return slices.ContainsFunc(rules, func(r string) bool { return strings.HasPrefix(r, "organization:") })
}

// signinRulesOwnRolesOf reads the rules of the provider of the organization of the session of q, if it has one.
func signinRulesOwnRolesOf(ctx context.Context, q *queries.Queries, org organization.ID) (bool, error) {
	row, err := q.GetOrganizationSigninProvider(ctx, org.String())
	if IsNoRowsErr(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return signinRulesOwnRoles(row.GroupRules), nil
}
