package admin

import (
	"context"
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/account"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/session"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// PrincipalOf returns the principal of the request. The router cannot call a handler without the
// Before hook, so a missing principal is a programming error.
func PrincipalOf(ctx context.Context) authz.Principal {
	p, ok := authz.FromContext(ctx)
	if !ok {
		panic("admin: a handler was called without a principal")
	}
	return p
}

// TenantID parses a tenant ID of a path, or returns the not-found error of the API.
func TenantID(s string) (tenant.ID, error) {
	id, err := tenant.ParseID(s)
	if err != nil {
		return tenant.ID{}, ErrNotFound
	}
	return id, nil
}

// GetMe is built from the principal; for a key it reads nothing, for a user it reads the user's
// tenants and its roles in each (section 5.3).
func (s *server) GetMe(ctx context.Context, _ adminapi.GetMeInput) (*adminapi.Me, error) {
	p := PrincipalOf(ctx)
	m := &adminapi.Me{
		PrincipalType: adminapi.PrincipalType(p.Kind), ID: p.ID, Name: p.Name, KeyID: p.KeyID, Bootstrap: p.Bootstrap,
		Roles: NonNil(append([]string(nil), p.Roles...)), Permissions: NonNil(p.Effective()),
	}
	if !p.OrganizationID.IsZero() {
		m.Organization = &adminapi.OrganizationRef{ID: p.OrganizationID.String(), Name: p.OrganizationName}
	}
	if p.Kind == authz.KindServiceAccount && !p.TenantID.IsZero() { // the principal of an organization key has no tenant
		m.Tenant = &adminapi.TenantRef{ID: p.TenantID.String(), Name: p.TenantName, State: adminapi.TenantState(p.TenantState)}
		// In the tenant's own session the tenant reads the organization it belongs to (ORG-21, first half).
		err := s.db.WithTenant(ctx, p.TenantID, func(ctx context.Context, tx store.Tx) error {
			o, err := queries.New(tx).GetTenantOrganization(ctx)
			if err != nil {
				return err
			}
			m.Tenant.OrganizationID = o.ID
			m.Organization = &adminapi.OrganizationRef{ID: o.ID, Name: o.Name, DisplayName: o.DisplayName}
			m.UsageTotalsReadBy = adminapi.UsageTotalsReadByOrganization
			return nil
		})
		if err != nil && !IsNoRowsErr(err) { // no row: the tenant has no organization
			return nil, err
		}
	}
	if p.Kind != authz.KindServiceAccount && p.TenantID.IsZero() {
		actions, err := s.openSupportActions(ctx, p)
		if err != nil {
			return nil, err
		}
		m.SupportActions = actions
	}
	if p.Kind != authz.KindUser {
		return m, nil
	}
	st := stateOf(ctx)
	if st.session == nil || st.user == nil {
		panic("admin: a user principal without a session")
	}
	m.MustChangePassword = p.MustChangePassword
	m.Session = s.sessionBody(*st.session, *st.user, true)
	var ids []string
	if err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		ids, err = queries.New(tx).UserTenants(ctx, p.ID)
		return err
	}); err != nil {
		return nil, err
	}
	m.Memberships = []adminapi.Membership{}
	for _, raw := range ids {
		tid, err := tenant.ParseID(raw)
		if err != nil {
			return nil, err
		}
		if !p.OrganizationID.IsZero() {
			// A tenant that left the organization gives no role to its user.
			if err := s.organizationOwns(ctx, p.OrganizationID, tid); errors.Is(err, ErrNotFound) {
				continue
			} else if err != nil {
				return nil, err
			}
		}
		mp, err := s.memberPrincipal(ctx, *st.user, *st.session, tid)
		if errors.Is(err, ErrNotFound) {
			continue // removed since the first read
		}
		if err != nil {
			return nil, err
		}
		m.Memberships = append(m.Memberships, adminapi.Membership{
			Tenant: adminapi.TenantRef{ID: tid.String(), Name: mp.TenantName, State: adminapi.TenantState(mp.TenantState)},
			Roles:  NonNil(mp.Roles),
			// What the hook enforces in this tenant: both are built by memberPrincipal.
			Permissions: NonNil(mp.Effective()),
		})
	}
	sort.Slice(m.Memberships, func(i, j int) bool { return m.Memberships[i].Tenant.Name < m.Memberships[j].Tenant.Name })
	return m, nil
}

// sessionBody is the API form of a session; current says that it is the session of the request.
func (s *server) sessionBody(sess session.Session, u account.User, current bool) *adminapi.Session {
	idle := 0
	if s.sessions != nil {
		idle = int(s.sessions.IdleTimeout() / time.Second)
	}
	return &adminapi.Session{
		ID: sess.ID, Method: adminapi.SignInMethod(sess.Method), MustChangePassword: u.MustChange, Current: current,
		User:      adminapi.SessionUser{ID: u.ID, SignIn: adminapi.SignInMethod(u.SignIn), Username: u.Username, DisplayName: u.DisplayName},
		CreatedAt: sess.CreatedAt, LastUsedAt: sess.LastUsedAt, ExpiresAt: sess.ExpiresAt, IdleTimeoutSeconds: idle,
	}
}

// openSupportActions lists the open support actions of a platform principal: the actions of the caller
// in each tenant, for a principal that may open them while support actions are on. Nothing otherwise.
func (s *server) openSupportActions(ctx context.Context, p authz.Principal) ([]adminapi.SupportGrant, error) {
	if !s.support.enabled || !slices.Contains(p.Effective(), authz.TenantSupportOpen) {
		return nil, nil
	}
	actor := audit.ActorOf(p)
	var rows []queries.ListOpenSupportActionsOfActorRow
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListOpenSupportActionsOfActor(ctx, queries.ListOpenSupportActionsOfActorParams{ActorType: string(actor.Type), ActorID: actor.ID})
		return err
	})
	if err != nil {
		return nil, err
	}
	var out []adminapi.SupportGrant
	for _, r := range rows {
		out = append(out, adminapi.SupportGrant{
			ID: r.ID, Tenant: adminapi.TenantRef{ID: r.TenantID, Name: r.TenantName, State: adminapi.TenantState(r.TenantState)},
			Permissions: NonNil(r.Permissions), ExpiresAt: r.ExpiresAt.UTC(),
		})
	}
	return out, nil
}
