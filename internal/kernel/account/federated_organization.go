package account

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// OrganizationFederatedInput is what a sign-in through the provider of an organization hands over. TenantRoles is
// keyed by the ID of a tenant of the organization that a rule names, and holds only tenants that exist.
type OrganizationFederatedInput struct {
	Organization                        organization.ID
	Issuer, Subject, DisplayName, Email string
	AutoProvision                       bool
	Reconcile                           bool // the provider has organization rules: the roles of the user follow them
	OrganizationRoles                   []string
	TenantRoles                         map[string][]string
	ReconcileTenants                    bool // the provider has tenant rules: the roles of source idp follow them
	Presented                           string
	// Assignable, when set, is called in the transaction of each tenant whose roles are reconciled, with the roles that
	// the rules give there, and returns those that may be assigned: the caller reads the custom roles in that
	// transaction, so a role deleted meanwhile is not assigned.
	Assignable func(ctx context.Context, q *queries.Queries, tid tenant.ID, roles []string) ([]string, error)
}

// SignInOrganizationFederated finds or makes the user of the subject in the organization, reconciles its roles with the
// rules and creates a session (method oidc). A subject that maps to no user, and a disabled user, are a *Refusal
// (unmapped_subject, user_disabled) that names the organization.
func (s *Service) SignInOrganizationFederated(ctx context.Context, in OrganizationFederatedInput) (SignInResult, error) {
	name, mail := displayName(in.DisplayName), emailAddress(in.Email)
	roles := sortedUnique(in.OrganizationRoles)
	granted := len(roles) > 0
	for _, r := range in.TenantRoles {
		granted = granted || len(r) > 0
	}
	var u User
	var created bool
	var before []string
	err := s.o.DB.WithOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx) error {
		row, err := queries.New(tx).OrganizationSigninUser(ctx, queries.OrganizationSigninUserParams{
			Issuer: in.Issuer, Subject: in.Subject, DisplayName: &name, Email: &mail, Roles: roles,
			Provision: in.AutoProvision && granted, Reconcile: in.Reconcile,
		})
		if errors.Is(err, store.ErrNoRows) {
			return &Refusal{Reason: "unmapped_subject", OrganizationID: in.Organization}
		}
		if err != nil {
			return err
		}
		u = User{ID: row.UserID, SignIn: "oidc", DisplayName: name, Email: mail, State: row.State, OrganizationID: in.Organization}
		if row.State != "active" {
			return &Refusal{Reason: "user_disabled", UserID: u.ID, OrganizationID: in.Organization}
		}
		created, before = row.Created, sortedUnique(row.PreviousRoles)
		switch {
		case created:
			return audit.RecordOrganization(ctx, tx, in.Organization, audit.Event{Actor: idpActor(u), Action: "user.create", ResourceType: "user", ResourceID: u.ID,
				Outcome: "success", Detail: map[string]any{"sign_in": "oidc", "source": sourceIDP, "roles": roles}})
		case in.Reconcile && !equalStrings(before, roles):
			return audit.RecordOrganization(ctx, tx, in.Organization, audit.Event{Actor: idpActor(u), Action: "organization_user.roles", ResourceType: "user", ResourceID: u.ID,
				Outcome: "success", Detail: map[string]any{"roles": map[string]any{"from": before, "to": roles}, "source": sourceIDP}})
		}
		return nil
	})
	if err != nil {
		return SignInResult{}, err
	}

	if in.ReconcileTenants {
		var member []string
		err := s.o.DB.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
			var err error
			member, err = queries.New(tx).UserTenants(ctx, u.ID)
			return err
		})
		if err != nil {
			return SignInResult{}, err
		}
		if err := s.reconcileOrganizationTenants(ctx, in.Organization, u, member, in.TenantRoles, in.Assignable); err != nil {
			return SignInResult{}, err
		}
	}

	var res SignInResult
	err = s.o.DB.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		// A disable that committed after the first read ended the sessions of the user: no new one.
		lock, err := queries.New(tx).LockOrganizationFederatedUser(ctx, u.ID)
		if err != nil {
			return err
		}
		if lock.State != "active" {
			return &Refusal{Reason: "user_disabled", UserID: u.ID, OrganizationID: in.Organization}
		}
		if in.Presented != "" {
			if err := s.o.Sessions.DeletePresented(ctx, tx, in.Presented, u.ID); err != nil {
				return err
			}
		}
		tok, sess, err := s.o.Sessions.Create(ctx, tx, u.ID, "oidc")
		if err != nil {
			return err
		}
		res = SignInResult{User: u, Token: tok, Session: sess}
		return audit.RecordOrganization(ctx, tx, in.Organization, audit.Event{Actor: idpActor(u), Action: "auth.sign_in", ResourceType: "user", ResourceID: u.ID,
			Outcome: "success", Detail: map[string]any{"method": "oidc"}})
	})
	return res, err
}

// reconcileOrganizationTenants runs one transaction for each tenant that has something to change: the tenants the user
// is a member of, and those that the rules give it a role in. Each one is bound in the session of the organization. A tenant that is no longer the organization's is left as it is.
func (s *Service) reconcileOrganizationTenants(ctx context.Context, org organization.ID, u User, member []string, want map[string][]string,
	assignable func(context.Context, *queries.Queries, tenant.ID, []string) ([]string, error)) error {
	return s.eachTenant(member, want, func(tid tenant.ID, roles []string) error {
		err := s.o.DB.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
			if err := store.BindOrganizationTenant(ctx, tx, tid); err != nil {
				return err
			}
			return reconcileMembership(ctx, tx, tid, u, roles, assignable)
		})
		if errors.Is(err, store.ErrNotInOrganization) {
			return nil
		}
		return err
	})
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
