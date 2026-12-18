package admin

// The people of an organization (sprint 13.2, section 5.6): users that the organization creates, whose roles are the
// organization's and whose memberships, in its tenants only, it sets. They sign in by naming the organization. One
// transaction of the organization's session per operation, with the audit rows inside it.

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/account"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

func organizationUserOut(r queries.ListOrganizationUsersRow, locked *time.Time) adminapi.OrganizationUser {
	return adminapi.OrganizationUser{
		ID: r.ID, SignIn: adminapi.SignInMethod(r.SignIn), Username: r.Username, DisplayName: r.DisplayName, Email: r.Email, State: adminapi.UserState(r.State),
		Roles: sortedCopy(r.Roles), MustChangePassword: r.MustChange, Split: r.Split, LockedUntil: utc(locked),
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
}

// mapOrganizationUserConstraint turns the violations that a request on a user of an organization can cause into
// problems.
func mapOrganizationUserConstraint(err error) error {
	if kind, name, ok := store.ConstraintViolation(err); ok && kind == "unique" && name == "organization_local_account_username_key" {
		return ErrConflict
	}
	return mapPeopleConstraint(err)
}

// organizationUserEvent is an audit event of the log of the organization about one of its users.
func organizationUserEvent(ctx context.Context, action, userID, reason string, detail map[string]any) audit.Event {
	e := TenantEvent(ctx, action, "organization_user", userID, detail)
	e.Reason = reason
	return e
}

// organizationUserRow reads the user of the organization of q's session that ref names, by ID or by username.
func organizationUserRow(ctx context.Context, q *queries.Queries, ref string) (queries.ListOrganizationUsersRow, error) {
	id := ref
	if !isUUID(ref) {
		var err error
		if id, err = q.GetOrganizationUserIDByUsername(ctx, strings.ToLower(ref)); err != nil {
			if IsNoRowsErr(err) {
				return queries.ListOrganizationUsersRow{}, ErrNotFound
			}
			return queries.ListOrganizationUsersRow{}, err
		}
	}
	rows, err := q.ListOrganizationUsers(ctx, queries.ListOrganizationUsersParams{UserID: &id, PageSize: 1})
	if err != nil {
		return queries.ListOrganizationUsersRow{}, err
	}
	if len(rows) == 0 {
		return queries.ListOrganizationUsersRow{}, ErrNotFound
	}
	return rows[0], nil
}

// organizationLocks reads, in the platform scope, the end of the lock of each user that is locked now.
func (s *server) organizationLocks(ctx context.Context, id organization.ID, usernames []string) (map[string]time.Time, error) {
	keys := make(map[string][]byte, len(usernames))
	for _, u := range usernames {
		if u != "" {
			keys[u] = account.OrganizationUsernameKey(id, u)
		}
	}
	return s.lockedUntilKeys(ctx, keys)
}

// organizationUserResult reads a user again, after a change or for the read of one; withTenants adds the tenants it
// is a member of.
func (s *server) organizationUserResult(ctx context.Context, ref string, withTenants bool) (*adminapi.OrganizationUser, error) {
	oid := PrincipalOf(ctx).OrganizationID
	var row queries.ListOrganizationUsersRow
	var tenants []adminapi.NamedRef
	err := s.db.WithOrganization(ctx, oid, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if row, err = organizationUserRow(ctx, q, ref); err != nil {
			return err
		}
		if !withTenants {
			return nil
		}
		ids, err := q.ListOrganizationUserTenants(ctx, row.ID)
		if err != nil {
			return err
		}
		tenants = []adminapi.NamedRef{}
		for _, id := range ids {
			tid := id
			t, err := q.ListOrganizationTenants(ctx, queries.ListOrganizationTenantsParams{Tenant: &tid, PageSize: 1})
			if err != nil {
				return err
			}
			for _, r := range t {
				tenants = append(tenants, adminapi.NamedRef{ID: r.ID, Name: r.Name})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	locks, err := s.organizationLocks(ctx, oid, []string{row.Username})
	if err != nil {
		return nil, err
	}
	out := organizationUserOut(row, lockOf(locks, row.Username))
	out.Tenants = tenants
	return &out, nil
}

// organizationUser runs fn in the session of the organization of the caller on the user that ref names.
func (s *server) organizationUser(ctx context.Context, ref string, fn func(ctx context.Context, tx store.Tx, q *queries.Queries, cur queries.ListOrganizationUsersRow) error) error {
	return s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		cur, err := organizationUserRow(ctx, q, ref)
		if err != nil {
			return err
		}
		return fn(ctx, tx, q, cur)
	})
}

// allOrganizationUsers reads every user of the organization of the caller, by ID.
func allOrganizationUsers(ctx context.Context, q *queries.Queries) ([]queries.ListOrganizationUsersRow, error) {
	var all []queries.ListOrganizationUsersRow
	var after *string
	for {
		rows, err := q.ListOrganizationUsers(ctx, queries.ListOrganizationUsersParams{AfterID: after, PageSize: 200})
		if err != nil {
			return nil, err
		}
		all = append(all, rows...)
		if len(rows) < 200 {
			return all, nil
		}
		last := rows[len(rows)-1].ID
		after = &last
	}
}

// ListOrganizationUsers lists the users of the organization.
func (s *server) ListOrganizationUsers(ctx context.Context, in adminapi.ListOrganizationUsersInput) (*adminapi.OrganizationUserList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, name, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, _ := LimitOf(in.Limit)
	oid := PrincipalOf(ctx).OrganizationID
	var rows []queries.ListOrganizationUsersRow
	err = s.db.WithOrganization(ctx, oid, func(ctx context.Context, tx store.Tx) error {
		var err error
		rows, err = allOrganizationUsers(ctx, queries.New(tx))
		return err
	})
	if err != nil {
		return nil, err
	}
	kept := rows[:0]
	username := strings.ToLower(in.Username)
	for _, r := range rows {
		if (in.State == "" || r.State == string(in.State)) && (username == "" || r.Username == username) {
			kept = append(kept, r)
		}
	}
	rows = kept
	// The order of the cursor: by username and ID, or by ID, ascending or descending.
	less := func(a, b queries.ListOrganizationUsersRow) bool {
		switch sortBy {
		case "username", "-username":
			if a.Username != b.Username {
				return (a.Username < b.Username) == (sortBy == "username")
			}
		}
		return (a.ID < b.ID) == !strings.HasPrefix(sortBy, "-")
	}
	sort.SliceStable(rows, func(i, j int) bool { return less(rows[i], rows[j]) })
	if after {
		start := sort.Search(len(rows), func(i int) bool { return less(queries.ListOrganizationUsersRow{Username: name, ID: id}, rows[i]) })
		rows = rows[start:]
	}
	out := &adminapi.OrganizationUserList{Items: []adminapi.OrganizationUser{}}
	if len(rows) > limit {
		last := rows[limit-1]
		out.NextCursor = EncodeCursor(sortBy, last.Username, last.ID)
		rows = rows[:limit]
	}
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r.Username)
	}
	locks, err := s.organizationLocks(ctx, oid, names)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out.Items = append(out.Items, organizationUserOut(r, lockOf(locks, r.Username)))
	}
	return out, nil
}

// GetOrganizationUser reads a user of the organization, with the tenants it is a member of.
func (s *server) GetOrganizationUser(ctx context.Context, in adminapi.GetOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	return s.organizationUserResult(ctx, in.User, true)
}

// CreateOrganizationUser creates a user of the organization with a generated password, shown once, that must be
// changed.
func (s *server) CreateOrganizationUser(ctx context.Context, in adminapi.CreateOrganizationUserInput) (*adminapi.OrganizationUserPassword, error) {
	b := in.Body
	if !s.authOpts.LocalEnabled {
		return nil, InvalidState("account", "local accounts are switched off")
	}
	if err := checkOrganizationRoles(b.Roles); err != nil {
		return nil, err
	}
	if err := s.requireUpgradeComplete(ctx); err != nil {
		return nil, err
	}
	p := PrincipalOf(ctx)
	g, err := s.accounts.Generate(ctx) // hashed before the transaction
	if err != nil {
		return nil, err
	}
	var id string
	err = s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		if err := s.guardGrant(ctx, p, organizationRolePermissions(b.Roles)); err != nil {
			return err
		}
		q := queries.New(tx)
		var err error
		if id, err = q.CreateOrganizationUser(ctx, queries.CreateOrganizationUserParams{DisplayName: b.DisplayName, Email: b.Email, Roles: sortedCopy(b.Roles)}); err != nil {
			return err
		}
		if err := s.accounts.CreateOrganizationAccount(ctx, tx, p.OrganizationID, id, b.Username, g); err != nil {
			return err
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationUserEvent(ctx, "organization_user.create", id, "",
			map[string]any{"username": b.Username, "roles": sortedCopy(b.Roles)}))
	})
	if err != nil {
		return nil, mapOrganizationUserConstraint(err)
	}
	u, err := s.organizationUserResult(ctx, id, false)
	if err != nil {
		return nil, err
	}
	return &adminapi.OrganizationUserPassword{User: *u, InitialPassword: g.Password.Reveal()}, nil
}

// UpdateOrganizationUser changes the members that are present; the roles are replaced as a set.
func (s *server) UpdateOrganizationUser(ctx context.Context, in adminapi.UpdateOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	b := in.Body
	if !b.DisplayName.Set && !b.Email.Set && !b.Roles.Set {
		return nil, Invalid("body", "must change at least one member")
	}
	if b.Roles.Set {
		if err := checkOrganizationRoles(b.Roles.Value); err != nil {
			return nil, err
		}
	}
	p := PrincipalOf(ctx)
	err := s.organizationUser(ctx, in.User, func(ctx context.Context, tx store.Tx, q *queries.Queries, cur queries.ListOrganizationUsersRow) error {
		par := queries.UpdateOrganizationUserParams{UserID: cur.ID}
		detail := map[string]any{}
		if b.DisplayName.Set && b.DisplayName.Value != cur.DisplayName {
			par.DisplayName = &b.DisplayName.Value
			detail["display_name"] = Change(cur.DisplayName, b.DisplayName.Value)
		}
		if b.Email.Set && b.Email.Value != cur.Email {
			par.Email = &b.Email.Value
			detail["email"] = Change(cur.Email, b.Email.Value)
		}
		if b.Roles.Set {
			want, have := sortedCopy(b.Roles.Value), sortedCopy(cur.Roles)
			if !SameStrings(want, have) {
				if cur.SignIn == "oidc" {
					owned, err := signinRulesOwnRolesOf(ctx, q, p.OrganizationID)
					if err != nil {
						return err
					}
					if owned {
						return ErrConflict
					}
				}
				if err := s.guardGrant(ctx, p, organizationRolePermissions(difference(want, have)), organizationRolePermissions(difference(have, want))); err != nil {
					return err
				}
				if p.Kind == authz.KindUser && p.ID == cur.ID && !coversAll(organizationRolePermissions(want), organizationRolePermissions(have)) {
					return InvalidState("roles", "a user cannot give up permissions of its own roles")
				}
				if _, err := q.SetOrganizationUserRoles(ctx, queries.SetOrganizationUserRolesParams{UserID: cur.ID, Roles: want}); err != nil {
					return err
				}
				detail["roles"] = Change(have, want)
			}
		}
		if par.DisplayName != nil || par.Email != nil {
			if _, err := q.UpdateOrganizationUser(ctx, par); err != nil {
				return err
			}
		}
		if len(detail) == 0 {
			return nil
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationUserEvent(ctx, "organization_user.update", cur.ID, "", detail))
	})
	if err != nil {
		return nil, mapOrganizationUserConstraint(err)
	}
	return s.organizationUserResult(ctx, in.User, false)
}

func slicesContain(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

// setOrganizationUserState disables or enables a user of the organization; disabling also ends its sessions.
// Repeating either changes nothing.
func (s *server) setOrganizationUserState(ctx context.Context, ref, reason, to, action string) (*adminapi.OrganizationUser, error) {
	p := PrincipalOf(ctx)
	err := s.organizationUser(ctx, ref, func(ctx context.Context, tx store.Tx, q *queries.Queries, cur queries.ListOrganizationUsersRow) error {
		if to == "disabled" && p.Kind == authz.KindUser && p.ID == cur.ID {
			return InvalidState("user", "a user cannot disable itself")
		}
		if cur.State == to {
			return nil
		}
		if _, err := q.UpdateOrganizationUser(ctx, queries.UpdateOrganizationUserParams{UserID: cur.ID, State: &to}); err != nil {
			return err
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationUserEvent(ctx, action, cur.ID, reason, nil))
	})
	if err != nil {
		return nil, err
	}
	return s.organizationUserResult(ctx, ref, false)
}

// DisableOrganizationUser disables a user of the organization and ends its sessions.
func (s *server) DisableOrganizationUser(ctx context.Context, in adminapi.DisableOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	return s.setOrganizationUserState(ctx, in.User, in.Body.Reason, "disabled", "organization_user.disable")
}

// EnableOrganizationUser enables a user of the organization; its sessions do not come back.
func (s *server) EnableOrganizationUser(ctx context.Context, in adminapi.EnableOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	return s.setOrganizationUserState(ctx, in.User, in.Body.Reason, "active", "organization_user.enable")
}

// UnlockOrganizationUser removes the lock and the failure count of the account of a user of the organization.
func (s *server) UnlockOrganizationUser(ctx context.Context, in adminapi.UnlockOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	p := PrincipalOf(ctx)
	err := s.organizationUser(ctx, in.User, func(ctx context.Context, tx store.Tx, _ *queries.Queries, cur queries.ListOrganizationUsersRow) error {
		if err := s.accounts.UnlockOrganization(ctx, tx, p.OrganizationID, cur.ID, cur.Username); err != nil {
			return err
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationUserEvent(ctx, "organization_user.unlock", cur.ID, in.Body.Reason, nil))
	})
	if err != nil {
		return nil, err
	}
	return s.organizationUserResult(ctx, in.User, false)
}

// ResetOrganizationUserPassword gives a user of the organization a generated password that must be changed, and ends
// its sessions.
func (s *server) ResetOrganizationUserPassword(ctx context.Context, in adminapi.ResetOrganizationUserPasswordInput) (*adminapi.OrganizationUserPassword, error) {
	p := PrincipalOf(ctx)
	g, err := s.accounts.Generate(ctx) // hashed before the transaction, which holds the lock of the user
	if err != nil {
		return nil, err
	}
	var password string
	err = s.organizationUser(ctx, in.User, func(ctx context.Context, tx store.Tx, _ *queries.Queries, cur queries.ListOrganizationUsersRow) error {
		if cur.SignIn == "oidc" {
			return ErrConflict // a person of the provider has no password
		}
		// Whoever gets the sign-in of the user gets what its roles give.
		target := authz.Principal{Kind: authz.KindUser, OrganizationID: p.OrganizationID, Roles: cur.Roles}
		if err := s.guardGrant(ctx, p, target.Effective()); err != nil {
			return err
		}
		pw, _, err := s.accounts.ResetOrganizationPassword(ctx, tx, p.OrganizationID, cur.ID, cur.Username, g)
		if err != nil {
			return err
		}
		password = pw.Reveal()
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationUserEvent(ctx, "organization_user.password_reset", cur.ID, in.Body.Reason, nil))
	})
	if err != nil {
		return nil, err
	}
	u, err := s.organizationUserResult(ctx, in.User, false)
	if err != nil {
		return nil, err
	}
	return &adminapi.OrganizationUserPassword{User: *u, InitialPassword: password}, nil
}

// RevokeOrganizationUserSessions ends every session of a user of the organization.
func (s *server) RevokeOrganizationUserSessions(ctx context.Context, in adminapi.RevokeOrganizationUserSessionsInput) (*adminapi.SessionsRevoked, error) {
	p := PrincipalOf(ctx)
	var n int32
	err := s.organizationUser(ctx, in.User, func(ctx context.Context, tx store.Tx, q *queries.Queries, cur queries.ListOrganizationUsersRow) error {
		var err error
		if n, err = q.ReleaseOrganizationUser(ctx, queries.ReleaseOrganizationUserParams{UserID: cur.ID, Sessions: true}); err != nil {
			return err
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationUserEvent(ctx, "organization_user.sessions_revoke", cur.ID, in.Body.Reason, map[string]any{"revoked": n}))
	})
	if err != nil {
		return nil, err
	}
	return &adminapi.SessionsRevoked{Revoked: int(n)}, nil
}

// inOrganizationUserTenant runs fn in the session of the organization with the tenant bound, on the user that ref
// names. A tenant that is not the organization's is not found.
func (s *server) inOrganizationUserTenant(ctx context.Context, organizationText, tenantText, ref string,
	fn func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID, cur queries.ListOrganizationUsersRow) error) error {
	return s.InOrganizationTenantPath(ctx, organizationText, tenantText, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		cur, err := organizationUserRow(ctx, q, ref)
		if err != nil {
			return err
		}
		return fn(ctx, tx, q, tid, cur)
	})
}

// membershipOut is the API form of a membership; the tenant is the one bound to q's session.
func membershipOut(ctx context.Context, q *queries.Queries, tid tenant.ID, roles []string) (*adminapi.OrganizationUserMembership, error) {
	id := tid.String()
	rows, err := q.ListOrganizationTenants(ctx, queries.ListOrganizationTenantsParams{Tenant: &id, PageSize: 1})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &adminapi.OrganizationUserMembership{Tenant: adminapi.NamedRef{ID: rows[0].ID, Name: rows[0].Name}, Roles: NonNil(sortedCopy(roles))}, nil
}

// GetOrganizationUserMembership reads the membership of a user in a tenant of the organization.
func (s *server) GetOrganizationUserMembership(ctx context.Context, in adminapi.GetOrganizationUserMembershipInput) (*adminapi.OrganizationUserMembership, error) {
	var out *adminapi.OrganizationUserMembership
	err := s.inOrganizationUserTenant(ctx, in.Organization, in.Tenant, in.User, func(ctx context.Context, _ store.Tx, q *queries.Queries, tid tenant.ID, cur queries.ListOrganizationUsersRow) error {
		m, err := q.GetMember(ctx, cur.ID)
		if IsNoRowsErr(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		out, err = membershipOut(ctx, q, tid, m.Roles)
		return err
	})
	return out, err
}

// PutOrganizationUserMembership makes a user of the organization a member of one of its tenants with the roles, or
// replaces its roles there. The organization acts in the tenant as its owner does: the permission to write its
// users is what it needs (decision D-12, O-6). The rows go to the log of the tenant, with the caller as actor, and
// to the organization's.
func (s *server) PutOrganizationUserMembership(ctx context.Context, in adminapi.PutOrganizationUserMembershipInput) (*adminapi.OrganizationUserMembership, error) {
	p := PrincipalOf(ctx)
	var out *adminapi.OrganizationUserMembership
	err := s.inOrganizationUserTenant(ctx, in.Organization, in.Tenant, in.User, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID, cur queries.ListOrganizationUsersRow) error {
		if _, err := s.resolveRoles(ctx, q, in.Body.Roles, true); err != nil {
			return err
		}
		want := sortedCopy(in.Body.Roles)
		member, err := q.GetMember(ctx, cur.ID)
		have := []string(nil)
		action := "member.update"
		switch {
		case IsNoRowsErr(err):
			action = "member.add"
			if _, err := q.CreateMembership(ctx, queries.CreateMembershipParams{TenantID: tid.String(), UserID: cur.ID, Source: "manual"}); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			have = sortedCopy(member.Roles)
		}
		if action == "member.update" && SameStrings(want, have) {
			out, err = membershipOut(ctx, q, tid, want)
			return err
		}
		for _, r := range difference(want, have) {
			if err := q.AddMembershipRole(ctx, queries.AddMembershipRoleParams{TenantID: tid.String(), UserID: cur.ID, Role: r, Source: "manual"}); err != nil {
				return err
			}
		}
		for _, r := range difference(have, want) {
			if _, err := q.RemoveMembershipRole(ctx, queries.RemoveMembershipRoleParams{UserID: cur.ID, Role: r}); err != nil {
				return err
			}
		}
		st := stateOf(ctx)
		detail := map[string]any{"roles": want, "source": "manual"}
		if action == "member.update" {
			detail["roles"] = Change(have, want)
		}
		if err := audit.RecordTenant(ctx, tx, tid, memberEvent(p, st.id, action, cur.ID, "", detail)); err != nil {
			return err
		}
		if err := audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationUserEvent(ctx, "organization_user.membership_set", cur.ID, "",
			map[string]any{"tenant_id": tid.String(), "roles": want})); err != nil {
			return err
		}
		out, err = membershipOut(ctx, q, tid, want)
		return err
	})
	if err != nil {
		return nil, mapPeopleConstraint(err)
	}
	return out, nil
}

// DeleteOrganizationUserMembership removes a user of the organization from one of its tenants.
func (s *server) DeleteOrganizationUserMembership(ctx context.Context, in adminapi.DeleteOrganizationUserMembershipInput) (*adminapi.NoContent, error) {
	p := PrincipalOf(ctx)
	err := s.inOrganizationUserTenant(ctx, in.Organization, in.Tenant, in.User, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID, cur queries.ListOrganizationUsersRow) error {
		member, err := q.GetMember(ctx, cur.ID)
		if IsNoRowsErr(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := q.DeleteMembership(ctx, cur.ID); err != nil {
			return err
		}
		if err := audit.RecordTenant(ctx, tx, tid, memberEvent(p, stateOf(ctx).id, "member.remove", cur.ID, "", map[string]any{"roles": sortedCopy(member.Roles)})); err != nil {
			return err
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationUserEvent(ctx, "organization_user.membership_remove", cur.ID, "",
			map[string]any{"tenant_id": tid.String()}))
	})
	if err != nil {
		return nil, err
	}
	return &adminapi.NoContent{}, nil
}

// coversAll reports whether every permission of need is in held.
func coversAll(held, need []string) bool {
	for _, n := range need {
		if !slicesContain(held, n) {
			return false
		}
	}
	return true
}

// requireUpgradeComplete refuses with upgrade_pending until the upgrade is complete. An organization user is an
// app_user without tenant: an instance of v0.4.1 reads it as a platform-managed user, accepts its session and could
// give it platform roles, so none is made while an instance of v0.4 may still run.
func (s *server) requireUpgradeComplete(ctx context.Context) error {
	complete, err := s.db.IdentityComplete(ctx)
	if err != nil {
		return err
	}
	if !complete {
		return errUpgradePending
	}
	return nil
}
