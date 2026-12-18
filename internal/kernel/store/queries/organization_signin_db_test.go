package queries_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// organizationSigninStatements exercises the statements of the sign-in provider of an organization (sprint 13.4): the
// provider and its sealed secret, the sealing again by the worker, the user of a sign-in, the adoption of federated users
// and the organization of a sign-in transaction.
func organizationSigninStatements(c context.Context, t *testing.T, d *dbtest.Database, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	admin := d.Open(t, store.RoleAdmin)
	worker := d.Open(t, store.RoleWorker)
	org := d.NewOrganization(t)
	d.SeedOrganizationKEK(t, org)
	const issuer = "https://signin.statements.example"
	sealed := make([]byte, 40)
	sealed[0] = 1
	params := queries.UpsertOrganizationSigninProviderParams{
		Organization: org.String(), Issuer: issuer, ClientID: "client", ClientAuth: "basic", ClientSecret: sealed, ClientSecretKeyVersion: 1,
		Scopes: []string{"openid", "email"}, Algorithms: []string{"RS256"}, NameClaim: "name", EmailClaim: "email", GroupsClaim: "groups",
		GroupRules: []string{}, AutoProvision: true, DisplayName: "Statements", Enabled: true, SetSecret: true,
	}
	var setAt time.Time

	err := admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("UpsertOrganizationSigninProvider")
		p, err := q.UpsertOrganizationSigninProvider(c, params)
		if err != nil || p.Issuer != issuer || p.ClientAuth != "basic" || !p.AutoProvision || p.ClientSecretKeyVersion != 1 {
			t.Errorf("UpsertOrganizationSigninProvider: %+v %v", p, err)
		}
		mark("GetOrganizationSigninProvider")
		g, err := q.GetOrganizationSigninProvider(c, org.String())
		if err != nil || g.ClientID != "client" || len(g.Scopes) != 2 || g.ResealedAt != nil {
			t.Errorf("GetOrganizationSigninProvider: %+v %v", g, err)
		}
		mark("GetOrganizationSigninProviderSecret")
		s, err := q.GetOrganizationSigninProviderSecret(c, org.String())
		if err != nil || s.Issuer != issuer || len(s.ClientSecret) != 40 || s.ClientSecret[0] != 1 {
			t.Errorf("GetOrganizationSigninProviderSecret: %+v %v", s, err)
		}
		setAt = s.ClientSecretSetAt

		params.ClientID, params.SetSecret, params.ClientSecret = "client-two", false, make([]byte, 40)
		if p, err = q.UpsertOrganizationSigninProvider(c, params); err != nil || p.ClientID != "client-two" {
			t.Errorf("UpsertOrganizationSigninProvider without the secret: %+v %v", p, err)
		}
		if s, err = q.GetOrganizationSigninProviderSecret(c, org.String()); err != nil || s.ClientSecret[0] != 1 || !s.ClientSecretSetAt.Equal(setAt) {
			t.Errorf("the secret changed although it was not given: %+v %v", s, err)
		}

		mark("OrganizationSigninUser")
		name, email := "Ada", "ada@statements.example"
		u, err := q.OrganizationSigninUser(c, queries.OrganizationSigninUserParams{Issuer: issuer, Subject: "ada", DisplayName: &name, Email: &email, Roles: []string{"organization-auditor"}, Provision: true})
		if err != nil || !u.Created || u.State != "active" {
			t.Errorf("OrganizationSigninUser provisions: %+v %v", u, err)
		}
		again, err := q.OrganizationSigninUser(c, queries.OrganizationSigninUserParams{Issuer: issuer, Subject: "ada", Roles: []string{"organization-admin"}, Reconcile: true})
		if err != nil || again.Created || again.UserID != u.UserID || len(again.PreviousRoles) != 1 || again.PreviousRoles[0] != "organization-auditor" {
			t.Errorf("OrganizationSigninUser finds: %+v %v", again, err)
		}
		mark("OrganizationSigninAdoptUsers")
		if n, err := q.OrganizationSigninAdoptUsers(c, org.String()); err != nil || n != 0 {
			t.Errorf("OrganizationSigninAdoptUsers: %d %v", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the statements of the provider: %v", err)
	}

	err = worker.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("ResealOrganizationSigninProvider")
		if n, err := q.ResealOrganizationSigninProvider(c, queries.ResealOrganizationSigninProviderParams{
			Organization: org.String(), ClientSecret: make([]byte, 41), ClientSecretKeyVersion: 1, ClientSecretSetAt: setAt.Add(time.Second)}); err != nil || n != 0 {
			t.Errorf("ResealOrganizationSigninProvider of a secret replaced meanwhile: %d %v, want 0", n, err)
		}
		if n, err := q.ResealOrganizationSigninProvider(c, queries.ResealOrganizationSigninProviderParams{
			Organization: org.String(), ClientSecret: make([]byte, 41), ClientSecretKeyVersion: 1, ClientSecretSetAt: setAt}); err != nil || n != 1 {
			t.Errorf("ResealOrganizationSigninProvider: %d %v, want 1", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the statement of the worker: %v", err)
	}

	err = admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		g, err := q.GetOrganizationSigninProvider(c, org.String())
		if err != nil || g.ResealedAt == nil || !g.ClientSecretSetAt.Equal(setAt) {
			t.Errorf("the provider after the sealing again: %+v %v", g, err)
		}
		mark("DeleteOrganizationSigninProvider")
		if got, err := q.DeleteOrganizationSigninProvider(c, org.String()); err != nil || got != issuer {
			t.Errorf("DeleteOrganizationSigninProvider: %q %v", got, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the removal of the provider: %v", err)
	}

	err = admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var id string
		if err := tx.QueryRow(c, `SELECT user_id::text FROM pandokos.organization_user WHERE organization_id = $1::uuid LIMIT 1`, org.String()).Scan(&id); err != nil {
			t.Errorf("the user of the organization: %v", err)
			return nil
		}
		mark("LockOrganizationFederatedUser")
		if l, err := q.LockOrganizationFederatedUser(c, id); err != nil || l.ID != id || l.State != "active" {
			t.Errorf("LockOrganizationFederatedUser: %+v %v", l, err)
		}
		if _, err := q.LockOrganizationFederatedUser(c, "00000000-0000-4000-8000-000000000000"); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("LockOrganizationFederatedUser of a user that is not of an organization: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the lock of a federated user: %v", err)
	}

	hash := func(b byte) []byte {
		h := make([]byte, 32)
		h[0] = b
		return h
	}
	expires := time.Now().Add(5 * time.Minute)
	orgText := org.String()
	err = admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		if err := q.CreateOidcLogin(c, queries.CreateOidcLoginParams{StateHash: hash(1), ExpiresAt: expires, OrganizationID: &orgText}); err != nil {
			t.Errorf("CreateOidcLogin of an organization: %v", err)
		}
		if err := q.CreateOidcLogin(c, queries.CreateOidcLoginParams{StateHash: hash(2), ExpiresAt: expires}); err != nil {
			t.Errorf("CreateOidcLogin of the platform: %v", err)
		}
		if got, err := q.TakeOidcLogin(c, hash(1)); err != nil || got == nil || *got != orgText {
			t.Errorf("TakeOidcLogin: %v %v, want %s", got, err, orgText)
		}
		if got, err := q.TakeOidcLogin(c, hash(2)); err != nil || got != nil {
			t.Errorf("TakeOidcLogin of the platform's: %v %v, want none", got, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the sign-in transactions: %v", err)
	}
}
