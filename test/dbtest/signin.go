package dbtest

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/fakeidp"
)

// SigninRedirectURI is the address that an organization's provider is registered with in the tests: the public origin
// of apitest.PublicOrigin and the callback of the administration API.
const SigninRedirectURI = "https://admin.example.test/v1/auth/oidc/callback"

// signinPurpose is the purpose a sign-in provider's client secret is sealed with (vault.PurposeSigninProvider).
const signinPurpose = "signin-provider"

// FakeOrganizationIDP starts the in-process provider of test/fakeidp for the people given, with a client ID and a client
// secret made now, and registers the redirect address of the administration API at it.
func FakeOrganizationIDP(tb testing.TB, people map[string]fakeidp.Claims) *fakeidp.Server {
	tb.Helper()
	idp := fakeidp.Start(tb, fakeidp.Options{Users: people})
	idp.RegisterRedirectURI(SigninRedirectURI)
	return idp
}

// SigninProvider is the row of organization_signin_provider that SeedSigninProvider writes.
type SigninProvider struct {
	Issuer, ClientID, ClientSecret, ClientAuth string
	Scopes, Algorithms, GroupRules             []string
	NameClaim, EmailClaim, GroupsClaim         string
	DisplayName                                string
	AutoProvision, Disabled                    bool
}

// SigninOption changes the provider that SeedSigninProvider makes.
type SigninOption func(*SigninProvider)

// WithGroupRules sets the group rules of the provider ("organization:<role>=<group>", "tenant:<name>:<role>=<group>").
func WithGroupRules(rules ...string) SigninOption {
	return func(p *SigninProvider) { p.GroupRules = rules }
}

// WithAutoProvision sets auto_provision.
func WithAutoProvision() SigninOption { return func(p *SigninProvider) { p.AutoProvision = true } }

// WithDisabledProvider sets enabled to false.
func WithDisabledProvider() SigninOption { return func(p *SigninProvider) { p.Disabled = true } }

// WithProviderName sets the display name.
func WithProviderName(name string) SigninOption {
	return func(p *SigninProvider) { p.DisplayName = name }
}

// WithClientSecret replaces the client secret of the provider (the secret of the fake provider by default).
func WithClientSecret(value string) SigninOption {
	return func(p *SigninProvider) { p.ClientSecret = value }
}

// SeedSigninProvider registers the fake provider as the sign-in provider of the organization as the administration does:
// the organization has an active key, the client secret is sealed under it, and the row is written in the organization's
// session. The keyring is the one of the API under test (apitest.API.Keyring) or one on the same database.
func (d *Database) SeedSigninProvider(tb testing.TB, kr *vault.Keyring, org organization.ID, idp *fakeidp.Server, opts ...SigninOption) SigninProvider {
	tb.Helper()
	p := SigninProvider{
		Issuer: idp.Issuer(), ClientID: idp.ClientID(), ClientSecret: idp.ClientSecret(), ClientAuth: "basic",
		Scopes: []string{"openid", "profile", "email"}, Algorithms: []string{"RS256", "ES256"},
		NameClaim: "name", EmailClaim: "email", GroupsClaim: "groups", DisplayName: "Organization sign-on",
	}
	for _, o := range opts {
		o(&p)
	}
	if p.GroupRules == nil {
		p.GroupRules = []string{}
	}
	ctx, cancel := ctx30()
	defer cancel()
	if err := kr.EnsureOrganizationKey(ctx, org); err != nil {
		tb.Fatalf("seed a sign-in provider: the key of the organization: %v", err)
	}
	err := d.InOrganization(tb, store.RoleAdmin, org, func(c context.Context, tx store.Tx) error {
		sealed, version, err := kr.SealOrganizationSecret(c, tx, org, signinPurpose, secret.New(p.ClientSecret))
		if err != nil {
			return err
		}
		_, err = queries.New(tx).UpsertOrganizationSigninProvider(c, queries.UpsertOrganizationSigninProviderParams{
			Organization: org.String(), Issuer: p.Issuer, ClientID: p.ClientID, ClientAuth: p.ClientAuth, ClientSecret: sealed,
			ClientSecretKeyVersion: version, Scopes: p.Scopes, Algorithms: p.Algorithms, NameClaim: p.NameClaim, EmailClaim: p.EmailClaim,
			GroupsClaim: p.GroupsClaim, GroupRules: p.GroupRules, AutoProvision: p.AutoProvision, DisplayName: p.DisplayName,
			Enabled: !p.Disabled, SetSecret: true,
		})
		return err
	})
	if err != nil {
		tb.Fatalf("seed a sign-in provider: %v", err)
	}
	return p
}
