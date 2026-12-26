package admin

import (
	"context"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/oidc"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// The sign-in provider of an organization (sprint 13.4, section 5.6 and 5.7). The client secret is sealed under the
// organization's key with the purpose vault.PurposeSigninProvider; no statement here reads it except the one that
// carries it over a replace that gives no new one, and nothing of it reaches a response, a row of a log or an error.

// OrganizationOIDCOptions are the settings of the sign-in providers of organizations.
type OrganizationOIDCOptions struct {
	// Enabled is auth.organization_oidc.enabled with auth.public_origin set (config.OrganizationOIDCActive).
	Enabled bool
	// PrivateHosts is auth.organization_oidc.private_hosts: the hosts that may name a private address.
	PrivateHosts []string
	// Guard is the egress of the metadata, the key set and the token endpoint of a provider; it follows no redirect.
	Guard *egress.Guard
	// JWKS are the timings of the key cache of the providers (tokens.jwks.*); a member that is zero takes the default of the
	// configuration.
	JWKS struct{ FetchTimeout, RefreshInterval, MinRefetchInterval, MaxStale time.Duration }
}

const (
	signinCallbackPath = "/v1/auth/oidc/callback"
	signinResource     = "organization_signin_provider"
)

var (
	signinAlgorithms = []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512", "EdDSA"}
	claimFormat      = regexp.MustCompile(`^[A-Za-z0-9_.:/-]{1,128}$`)
)

func (s *server) signinProviderOut(r queries.GetOrganizationSigninProviderRow) adminapi.OrganizationSigninProvider {
	return adminapi.OrganizationSigninProvider{
		Issuer: r.Issuer, ClientID: r.ClientID, ClientAuth: adminapi.SigninClientAuth(r.ClientAuth), Scopes: r.Scopes, Algorithms: r.Algorithms,
		NameClaim: r.NameClaim, EmailClaim: r.EmailClaim, GroupsClaim: r.GroupsClaim, GroupRules: r.GroupRules, AutoProvision: r.AutoProvision,
		DisplayName: r.DisplayName, Enabled: r.Enabled, ClientSecretSetAt: r.ClientSecretSetAt.UTC(),
		RedirectUri: strings.TrimRight(s.origin.Public, "/") + signinCallbackPath, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
}

// GetOrganizationSigninProvider reads the sign-in provider of the organization of the caller.
func (s *server) GetOrganizationSigninProvider(ctx context.Context, _ adminapi.GetOrganizationSigninProviderInput) (*adminapi.OrganizationSigninProvider, error) {
	var row queries.GetOrganizationSigninProviderRow
	err := s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		var err error
		row, err = queries.New(tx).GetOrganizationSigninProvider(ctx, PrincipalOf(ctx).OrganizationID.String())
		return err
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := s.signinProviderOut(row)
	return &out, nil
}

// PutOrganizationSigninProvider registers or replaces the sign-in provider of the organization of the caller. A replace is
// complete: a member that is absent takes its default, but the client secret, when absent, is kept, unless the issuer changes: then it is required.
func (s *server) PutOrganizationSigninProvider(ctx context.Context, in adminapi.PutOrganizationSigninProviderInput) (*adminapi.OrganizationSigninProvider, error) {
	if !s.orgOIDC.Enabled {
		return nil, ErrConflict
	}
	p := PrincipalOf(ctx)
	org := p.OrganizationID
	b, rules, err := s.checkSigninProvider(in.Body)
	if err != nil {
		return nil, err
	}
	if err := s.guardSigninRules(ctx, p, rules); err != nil {
		return nil, err
	}
	if err := s.ensureOrganizationKey(ctx, org); err != nil {
		return nil, err
	}
	var out adminapi.OrganizationSigninProvider
	err = s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		set := queries.UpsertOrganizationSigninProviderParams{
			Organization: org.String(), Issuer: b.Issuer, ClientID: b.ClientID, ClientAuth: string(b.ClientAuth), Scopes: b.Scopes, Algorithms: b.Algorithms,
			NameClaim: b.NameClaim, EmailClaim: b.EmailClaim, GroupsClaim: b.GroupsClaim, GroupRules: b.GroupRules, AutoProvision: b.AutoProvision,
			DisplayName: b.DisplayName, Enabled: b.Enabled, SetSecret: b.ClientSecret != "",
		}
		if set.SetSecret {
			if set.ClientSecret, set.ClientSecretKeyVersion, err = s.keys.SealOrganizationSecret(ctx, tx, org, vault.PurposeSigninProvider, secret.New(b.ClientSecret)); err != nil {
				return err
			}
		} else {
			kept, err := q.GetOrganizationSigninProviderSecret(ctx, org.String())
			if IsNoRowsErr(err) {
				return Invalid("client_secret", "is required when the provider is created")
			}
			if err != nil {
				return err
			}
			// The kept secret is posted to the token endpoint of the issuer: it does not follow a new issuer. A change of
			// client_auth alone only changes how it is sent to the same issuer and does not need it.
			cur, err := q.GetOrganizationSigninProvider(ctx, org.String())
			if err != nil {
				return err
			}
			if cur.Issuer != b.Issuer {
				return Invalid("client_secret", "is required when the issuer changes")
			}
			set.ClientSecret, set.ClientSecretKeyVersion = kept.ClientSecret, kept.ClientSecretKeyVersion
		}
		if _, err := q.UpsertOrganizationSigninProvider(ctx, set); err != nil {
			return err
		}
		row, err := q.GetOrganizationSigninProvider(ctx, org.String())
		if err != nil {
			return err
		}
		if _, err := q.OrganizationSigninAdoptUsers(ctx, org.String()); err != nil {
			return err
		}
		out = s.signinProviderOut(row)
		return s.recordSigninProvider(ctx, tx, org, "put", row, set.SetSecret)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteOrganizationSigninProvider removes the provider and answers it as it was. Federated users stay.
func (s *server) DeleteOrganizationSigninProvider(ctx context.Context, _ adminapi.DeleteOrganizationSigninProviderInput) (*adminapi.OrganizationSigninProvider, error) {
	org := PrincipalOf(ctx).OrganizationID
	var out adminapi.OrganizationSigninProvider
	err := s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		row, err := q.GetOrganizationSigninProvider(ctx, org.String())
		if IsNoRowsErr(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := q.DeleteOrganizationSigninProvider(ctx, org.String()); err != nil {
			if IsNoRowsErr(err) {
				return ErrNotFound
			}
			return err
		}
		out = s.signinProviderOut(row)
		return s.recordSigninProvider(ctx, tx, org, "delete", row, false)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// recordSigninProvider writes the row of a change in the organization's log: the host of the issuer, the client ID, the
// number of rules, the state and whether the secret changed; never the secret.
func (s *server) recordSigninProvider(ctx context.Context, tx store.Tx, org organization.ID, action string, r queries.GetOrganizationSigninProviderRow, secretChanged bool) error {
	return audit.RecordOrganization(ctx, tx, org, organizationEvent(ctx, signinResource+"."+action, signinResource, org.String(), map[string]any{
		"issuer_host": urlHost(r.Issuer), "client_id": r.ClientID, "rules": len(r.GroupRules), "enabled": r.Enabled, "secret_changed": secretChanged,
	}))
}

// checkSigninProvider validates a body and returns it with the defaults of the members that are absent, and the rules
// parsed. No message quotes a value.
func (s *server) checkSigninProvider(b adminapi.OrganizationSigninProviderPut) (adminapi.OrganizationSigninProviderPut, []oidc.OrganizationRule, error) {
	if err := s.checkSigninIssuer(b.Issuer); err != nil {
		return b, nil, err
	}
	if strings.ContainsAny(b.ClientID, " \t\r\n") || slices.ContainsFunc([]rune(b.ClientID), func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return b, nil, Invalid("client_id", "must not hold white space or a control character")
	}
	if b.ClientAuth == "" {
		b.ClientAuth = adminapi.SigninClientAuthBasic
	}
	if b.Scopes == nil {
		b.Scopes = []string{"openid", "profile", "email"}
	}
	if !slices.Contains(b.Scopes, "openid") {
		return b, nil, Invalid("scopes", "must contain openid")
	}
	if len(b.Scopes) > 20 || len(strings.Join(b.Scopes, " ")) > 512 || slices.ContainsFunc(b.Scopes, func(sc string) bool {
		return sc == "" || strings.ContainsAny(sc, " \t\r\n\"\\") || strings.ContainsFunc(sc, func(r rune) bool { return r < ' ' || r == 0x7f })
	}) {
		return b, nil, Invalid("scopes", "must be at most 20 words without white space, quotes or control characters")
	}
	if b.Algorithms == nil {
		b.Algorithms = []string{"RS256", "ES256"}
	}
	if len(b.Algorithms) == 0 || len(b.Algorithms) > 8 || slices.ContainsFunc(b.Algorithms, func(a string) bool { return !slices.Contains(signinAlgorithms, a) }) {
		return b, nil, Invalid("algorithms", "must be one or more of "+strings.Join(signinAlgorithms, ", "))
	}
	for _, c := range []struct {
		field, def string
		claim      *string
	}{{"name_claim", "name", &b.NameClaim}, {"email_claim", "email", &b.EmailClaim}, {"groups_claim", "groups", &b.GroupsClaim}} {
		if *c.claim == "" {
			*c.claim = c.def
		}
		if !claimFormat.MatchString(*c.claim) {
			return b, nil, Invalid(c.field, "must be a claim name of at most 128 letters, digits and _ . : / -")
		}
	}
	if strings.ContainsFunc(b.DisplayName, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return b, nil, Invalid("display_name", "must not hold a control character")
	}
	rules, err := oidc.ParseOrganizationRules(b.GroupRules)
	if err != nil {
		return b, nil, Invalid("group_rules", err.Error())
	}
	if slices.ContainsFunc(b.GroupRules, func(r string) bool {
		return strings.ContainsFunc(r, func(c rune) bool { return c < ' ' || c == 0x7f })
	}) {
		return b, nil, Invalid("group_rules", "must not hold a control character")
	}
	if b.GroupRules == nil {
		b.GroupRules = []string{}
	}
	if b.AutoProvision && len(rules) == 0 {
		return b, nil, Invalid("auto_provision", "needs at least one group rule")
	}
	return b, rules, nil
}

// checkSigninIssuer refuses an issuer that is not an https address with a host, one whose host is a forbidden address,
// and one whose host is, by its name, a private address or the local machine, unless the installation lists it. Where a name resolves
// is checked at sign-in, by the egress.
func (s *server) checkSigninIssuer(raw string) error {
	bad := Invalid("issuer", "must be an https URL with a host, without user information, query or fragment, and not on a private address")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return bad
	}
	host := strings.ToLower(u.Hostname())
	a, notLiteral := netip.ParseAddr(host)
	// The list of private hosts opens private addresses, never a forbidden one.
	if notLiteral == nil && egress.Classify(a) == egress.AddrForbidden {
		return bad
	}
	if slices.ContainsFunc(s.orgOIDC.PrivateHosts, func(h string) bool { return strings.EqualFold(h, host) }) {
		return nil
	}
	if notLiteral == nil {
		if egress.Classify(a) != egress.AddrPublic {
			return bad
		}
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return bad
	}
	return nil
}

// guardSigninRules applies the rule against escalation: whoever writes a rule that gives an organization role holds every
// permission of that role.
func (s *server) guardSigninRules(ctx context.Context, p authz.Principal, rules []oidc.OrganizationRule) error {
	var sets [][]string
	for _, r := range rules {
		if !r.Organization {
			continue
		}
		role, ok := authz.RoleByName(r.Role)
		if !ok {
			return Invalid("group_rules", "a rule names a role that does not exist")
		}
		sets = append(sets, role.Permissions)
	}
	return s.guardGrant(ctx, p, sets...)
}
