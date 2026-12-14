package admin

import (
	"context"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The service accounts of an organization (sprint 13.2, section 5.3): the programs of the organization, holding
// its roles. A key or an identity of an organization issuer is one of them; nothing is deleted, an account is
// disabled.

func organizationAccountOut(r queries.PandokosOrganizationServiceAccount) adminapi.OrganizationServiceAccount {
	return adminapi.OrganizationServiceAccount{
		ID: r.ID, Name: r.Name, Description: r.Description, Roles: sortedCopy(r.Roles), State: adminapi.ServiceAccountState(r.State),
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
}

// organizationEvent is the audit event of a successful change by the principal of the request in the log of its
// organization.
func organizationEvent(ctx context.Context, action, resourceType, resourceID string, detail map[string]any) audit.Event {
	return TenantEvent(ctx, action, resourceType, resourceID, detail)
}

// organizationAccountByRef reads the account of the organization that a path or a body names, by ID or by name.
func organizationAccountByRef(ctx context.Context, q *queries.Queries, ref string) (queries.PandokosOrganizationServiceAccount, error) {
	if isUUID(ref) {
		row, err := q.GetOrganizationServiceAccount(ctx, ref)
		if err == nil || !IsNoRowsErr(err) {
			return row, err
		}
	}
	row, err := q.GetOrganizationServiceAccountByName(ctx, ref)
	if IsNoRowsErr(err) {
		return row, ErrNotFound
	}
	return row, err
}

// checkOrganizationRoles refuses a role that is not one of the organization roles.
func checkOrganizationRoles(roles []string) error {
	for _, r := range roles {
		if def, ok := authz.RoleByName(r); !ok || def.Scope != authz.ScopeOrganization {
			return Invalid("roles", "must name organization roles")
		}
	}
	return nil
}

// organizationRolePermissions is the union of the permissions of built-in organization roles.
func organizationRolePermissions(roles []string) []string {
	byRole := map[string][]string{}
	for _, r := range roles {
		if def, ok := authz.RoleByName(r); ok {
			byRole[r] = def.Permissions
		}
	}
	return permissionsOf(roles, byRole)
}

func mapOrganizationAccountConstraint(err error) error {
	if kind, name, ok := store.ConstraintViolation(err); ok && kind == "unique" && name == "organization_service_account_name_key" {
		return ErrConflict
	}
	return err
}

// ListOrganizationServiceAccounts lists the service accounts of the organization of the caller.
func (s *server) ListOrganizationServiceAccounts(ctx context.Context, in adminapi.ListOrganizationServiceAccountsInput) (*adminapi.OrganizationServiceAccountList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, name, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	var rows []queries.PandokosOrganizationServiceAccount
	err = s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListOrganizationServiceAccounts(ctx, queries.ListOrganizationServiceAccountsParams{
			State: string(in.State), Name: in.Name, After: after, Sort: sortBy, AfterID: AfterID(after, id), AfterName: name, PageSize: ask,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.OrganizationServiceAccountList{Items: []adminapi.OrganizationServiceAccount{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = EncodeCursor(sortBy, rows[limit-1].Name, rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, organizationAccountOut(r))
	}
	return out, nil
}

// CreateOrganizationServiceAccount creates a service account of the organization with its roles.
func (s *server) CreateOrganizationServiceAccount(ctx context.Context, in adminapi.CreateOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	b := in.Body
	if hasControl(b.Description) {
		return nil, Invalid("description", "must not contain control characters")
	}
	if err := checkOrganizationRoles(b.Roles); err != nil {
		return nil, err
	}
	p := PrincipalOf(ctx)
	var out adminapi.OrganizationServiceAccount
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		if err := s.guardGrant(ctx, p, organizationRolePermissions(b.Roles)); err != nil {
			return err
		}
		row, err := queries.New(tx).CreateOrganizationServiceAccount(ctx, queries.CreateOrganizationServiceAccountParams{
			OrganizationID: p.OrganizationID.String(), Name: b.Name, Description: b.Description, Roles: b.Roles,
		})
		if err != nil {
			return err
		}
		out = organizationAccountOut(row)
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationEvent(ctx, "organization_service_account.create",
			"organization_service_account", row.ID, map[string]any{"name": row.Name, "roles": sortedCopy(row.Roles)}))
	})
	if err != nil {
		return nil, mapOrganizationAccountConstraint(err)
	}
	return &out, nil
}

// GetOrganizationServiceAccount reads a service account of the organization.
func (s *server) GetOrganizationServiceAccount(ctx context.Context, in adminapi.GetOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	var out adminapi.OrganizationServiceAccount
	err := s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		row, err := organizationAccountByRef(ctx, queries.New(tx), in.ServiceAccount)
		if err != nil {
			return err
		}
		out = organizationAccountOut(row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateOrganizationServiceAccount changes the description and the roles of an account. A change of roles is a
// grant: the caller must hold what it gives and what it takes away.
func (s *server) UpdateOrganizationServiceAccount(ctx context.Context, in adminapi.UpdateOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	b := in.Body
	if !b.Description.Set && !b.Roles.Set {
		return nil, Invalid("body", "must change the description or the roles")
	}
	if b.Description.Set && hasControl(b.Description.Value) {
		return nil, Invalid("description", "must not contain control characters")
	}
	if b.Roles.Set {
		if len(b.Roles.Value) == 0 {
			return nil, Invalid("roles", "must have at least 1 items")
		}
		if err := checkOrganizationRoles(b.Roles.Value); err != nil {
			return nil, err
		}
	}
	p := PrincipalOf(ctx)
	var out adminapi.OrganizationServiceAccount
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		found, err := organizationAccountByRef(ctx, q, in.ServiceAccount)
		if err != nil {
			return err
		}
		if _, err := q.LockOrganizationServiceAccount(ctx, found.ID); err != nil {
			return err
		}
		cur, err := q.GetOrganizationServiceAccount(ctx, found.ID)
		if err != nil {
			return err
		}
		detail := map[string]any{}
		par := queries.UpdateOrganizationServiceAccountParams{ID: cur.ID}
		if b.Description.Set && b.Description.Value != cur.Description {
			par.SetDescription, par.Description = true, b.Description.Value
			detail["description"] = Change(cur.Description, b.Description.Value)
		}
		if b.Roles.Set && !SameStrings(sortedCopy(b.Roles.Value), sortedCopy(cur.Roles)) {
			added, removed := diffStrings(b.Roles.Value, cur.Roles)
			if err := s.guardGrant(ctx, p, organizationRolePermissions(added), organizationRolePermissions(removed)); err != nil {
				return err
			}
			par.SetRoles, par.Roles = true, sortedCopy(b.Roles.Value)
			detail["roles"] = Change(sortedCopy(cur.Roles), par.Roles)
		}
		if len(detail) == 0 {
			out = organizationAccountOut(cur)
			return nil
		}
		if _, err := q.UpdateOrganizationServiceAccount(ctx, par); err != nil {
			return err
		}
		row, err := q.GetOrganizationServiceAccount(ctx, cur.ID)
		if err != nil {
			return err
		}
		out = organizationAccountOut(row)
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationEvent(ctx, "organization_service_account.update",
			"organization_service_account", cur.ID, detail))
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// setOrganizationAccountState disables or enables an account of the organization. Disabling one takes away what its
// roles give, so the caller must hold it.
func (s *server) setOrganizationAccountState(ctx context.Context, ref, reason, to, action string) (*adminapi.OrganizationServiceAccount, error) {
	p := PrincipalOf(ctx)
	var out adminapi.OrganizationServiceAccount
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		found, err := organizationAccountByRef(ctx, q, ref)
		if err != nil {
			return err
		}
		lock, err := q.LockOrganizationServiceAccount(ctx, found.ID)
		if err != nil {
			return err
		}
		cur, err := q.GetOrganizationServiceAccount(ctx, found.ID)
		if err != nil {
			return err
		}
		if lock.State != to {
			if err := s.guardGrant(ctx, p, organizationRolePermissions(cur.Roles)); err != nil {
				return err
			}
			if _, err := q.SetOrganizationServiceAccountState(ctx, queries.SetOrganizationServiceAccountStateParams{ID: cur.ID, State: to}); err != nil {
				return err
			}
			e := organizationEvent(ctx, action, "organization_service_account", cur.ID, map[string]any{"name": cur.Name})
			e.Reason = reason
			if err := audit.RecordOrganization(ctx, tx, p.OrganizationID, e); err != nil {
				return err
			}
		}
		row, err := q.GetOrganizationServiceAccount(ctx, cur.ID)
		if err != nil {
			return err
		}
		out = organizationAccountOut(row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DisableOrganizationServiceAccount disables an account: its keys and identities are refused.
func (s *server) DisableOrganizationServiceAccount(ctx context.Context, in adminapi.DisableOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	return s.setOrganizationAccountState(ctx, in.ServiceAccount, in.Body.Reason, "disabled", "organization_service_account.disable")
}

// EnableOrganizationServiceAccount enables an account.
func (s *server) EnableOrganizationServiceAccount(ctx context.Context, in adminapi.EnableOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	return s.setOrganizationAccountState(ctx, in.ServiceAccount, in.Body.Reason, "active", "organization_service_account.enable")
}

// diffStrings returns what want holds that have does not, and what have holds that want does not.
func diffStrings(want, have []string) (added, removed []string) {
	for _, w := range want {
		if !slices.Contains(have, w) {
			added = append(added, w)
		}
	}
	for _, h := range have {
		if !slices.Contains(want, h) {
			removed = append(removed, h)
		}
	}
	return added, removed
}

// isUUID reports whether ref is the text of an identifier; an organization ID parses as one.
func isUUID(ref string) bool {
	_, err := organization.ParseID(ref)
	return err == nil
}
