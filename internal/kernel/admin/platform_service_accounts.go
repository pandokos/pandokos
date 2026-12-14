package admin

import (
	"context"
	"regexp"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The service accounts of the platform (sprint 13.2, section 5.3): the programs that act with platform roles. A key
// or a token of an issuer reaches one; no account is deleted, it is disabled.

var reUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func platformAccountOut(r queries.PandokosPlatformServiceAccount) adminapi.PlatformServiceAccount {
	return adminapi.PlatformServiceAccount{
		ID: r.ID, Name: r.Name, Description: r.Description, Roles: NonNil(r.Roles), State: adminapi.ServiceAccountState(r.State),
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
}

// platformAccountByRef reads the service account of the platform that a path or a body names, by ID or by name.
func platformAccountByRef(ctx context.Context, q *queries.Queries, ref string) (queries.PandokosPlatformServiceAccount, error) {
	if reUUID.MatchString(ref) {
		row, err := q.GetPlatformServiceAccount(ctx, ref)
		if err == nil || !IsNoRowsErr(err) {
			return row, err
		}
	}
	return q.GetPlatformServiceAccountByName(ctx, ref)
}

// accountRoles refuses a role that is not a built-in role of the platform and drops repeated ones.
func accountRoles(roles []string) ([]string, error) {
	out := make([]string, 0, len(roles))
	for _, r := range roles {
		if def, ok := authz.RoleByName(r); !ok || def.Scope != authz.ScopePlatform {
			return nil, Invalid("roles", "must name built-in platform roles")
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out, nil
}

func mapPlatformAccountError(err error) error {
	kind, name, ok := store.ConstraintViolation(err)
	switch {
	case ok && kind == "unique" && name == "platform_service_account_name_key":
		return ErrConflict
	case ok && kind == "check":
		switch name {
		case "platform_service_account_name_format":
			return Invalid("name", "is not accepted")
		case "platform_service_account_description_length":
			return Invalid("description", "is not accepted")
		case "platform_service_account_roles_format":
			return Invalid("roles", "is not accepted")
		}
	}
	return err
}

// ListPlatformServiceAccounts: List the service accounts of the platform
func (s *server) ListPlatformServiceAccounts(ctx context.Context, in adminapi.ListPlatformServiceAccountsInput) (*adminapi.PlatformServiceAccountList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, name, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	var rows []queries.PandokosPlatformServiceAccount
	err = s.InPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		rows, err = q.ListPlatformServiceAccounts(ctx, queries.ListPlatformServiceAccountsParams{
			State: string(in.State), Name: in.Name, After: after, Sort: sortBy, AfterID: AfterID(after, id), AfterName: name, PageSize: ask,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.PlatformServiceAccountList{Items: []adminapi.PlatformServiceAccount{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = EncodeCursor(sortBy, rows[limit-1].Name, rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, platformAccountOut(r))
	}
	return out, nil
}

// CreatePlatformServiceAccount: Create a service account of the platform
func (s *server) CreatePlatformServiceAccount(ctx context.Context, in adminapi.CreatePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	b := in.Body
	roles, err := accountRoles(b.Roles)
	if err != nil {
		return nil, err
	}
	if hasControl(b.Description) {
		return nil, Invalid("description", "must not contain control characters")
	}
	p := PrincipalOf(ctx)
	var out adminapi.PlatformServiceAccount
	err = s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		if err := s.guardGrant(ctx, p, platformRolePermissions(roles)); err != nil {
			return err
		}
		row, err := q.CreatePlatformServiceAccount(ctx, queries.CreatePlatformServiceAccountParams{Name: b.Name, Description: b.Description, Roles: roles})
		if err != nil {
			return err
		}
		out = platformAccountOut(row)
		return audit.RecordPlatform(ctx, tx, PlatformEvent(ctx, "platform_service_account.create", "platform_service_account", row.ID,
			map[string]any{"name": row.Name, "roles": sortedCopy(roles)}))
	})
	if err != nil {
		return nil, mapPlatformAccountError(err)
	}
	return &out, nil
}

// GetPlatformServiceAccount: Read a service account of the platform
func (s *server) GetPlatformServiceAccount(ctx context.Context, in adminapi.GetPlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	var out adminapi.PlatformServiceAccount
	err := s.InPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		row, err := platformAccountByRef(ctx, q, in.ServiceAccount)
		if err != nil {
			return err
		}
		out = platformAccountOut(row)
		return nil
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdatePlatformServiceAccount: Change the description or the roles of a service account of the platform
func (s *server) UpdatePlatformServiceAccount(ctx context.Context, in adminapi.UpdatePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	b := in.Body
	if !b.Description.Set && !b.Roles.Set {
		return nil, Invalid("body", "must change at least one member")
	}
	var roles []string
	if b.Roles.Set {
		var err error
		if roles, err = accountRoles(b.Roles.Value); err != nil {
			return nil, err
		}
	}
	if b.Description.Set && hasControl(b.Description.Value) {
		return nil, Invalid("description", "must not contain control characters")
	}
	p := PrincipalOf(ctx)
	var out adminapi.PlatformServiceAccount
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		cur, err := platformAccountByRef(ctx, q, in.ServiceAccount)
		if err != nil {
			return err
		}
		if _, err := q.LockPlatformServiceAccount(ctx, cur.ID); err != nil {
			return err
		}
		if cur, err = q.GetPlatformServiceAccount(ctx, cur.ID); err != nil {
			return err
		}
		par := queries.UpdatePlatformServiceAccountParams{ID: cur.ID}
		detail := map[string]any{}
		if b.Description.Set && b.Description.Value != cur.Description {
			par.SetDescription, par.Description = true, b.Description.Value
			detail["description"] = Change(cur.Description, b.Description.Value)
		}
		if b.Roles.Set && !SameStrings(sortedCopy(roles), sortedCopy(cur.Roles)) {
			added, removed := difference(roles, cur.Roles), difference(cur.Roles, roles)
			if err := s.guardGrant(ctx, p, platformRolePermissions(added), platformRolePermissions(removed)); err != nil {
				return err
			}
			par.SetRoles, par.Roles = true, roles
			detail["roles"] = Change(sortedCopy(cur.Roles), sortedCopy(roles))
		}
		if len(detail) == 0 {
			out = platformAccountOut(cur)
			return nil
		}
		if _, err := q.UpdatePlatformServiceAccount(ctx, par); err != nil {
			return err
		}
		row, err := q.GetPlatformServiceAccount(ctx, cur.ID)
		if err != nil {
			return err
		}
		out = platformAccountOut(row)
		return audit.RecordPlatform(ctx, tx, PlatformEvent(ctx, "platform_service_account.update", "platform_service_account", cur.ID, detail))
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapPlatformAccountError(err)
	}
	return &out, nil
}

// setPlatformAccountState disables or enables an account. Disabling waits for the completion of the upgrade: an instance of
// v0.4 reads no account, so the keys of a disabled one would still work there.
func (s *server) setPlatformAccountState(ctx context.Context, ref, reason, to, action string) (*adminapi.PlatformServiceAccount, error) {
	if to == "disabled" {
		complete, err := s.db.IdentityComplete(ctx)
		if err != nil {
			return nil, err
		}
		if !complete {
			return nil, errUpgradePending
		}
	}
	var out adminapi.PlatformServiceAccount
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		cur, err := platformAccountByRef(ctx, q, ref)
		if err != nil {
			return err
		}
		lock, err := q.LockPlatformServiceAccount(ctx, cur.ID)
		if err != nil {
			return err
		}
		if lock.State != to {
			if _, err := q.SetPlatformServiceAccountState(ctx, queries.SetPlatformServiceAccountStateParams{ID: cur.ID, State: to}); err != nil {
				return err
			}
			e := PlatformEvent(ctx, action, "platform_service_account", cur.ID, map[string]any{"name": cur.Name})
			e.Reason = reason
			if err := audit.RecordPlatform(ctx, tx, e); err != nil {
				return err
			}
		}
		row, err := q.GetPlatformServiceAccount(ctx, cur.ID)
		if err != nil {
			return err
		}
		out = platformAccountOut(row)
		return nil
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DisablePlatformServiceAccount: Disable a service account of the platform
func (s *server) DisablePlatformServiceAccount(ctx context.Context, in adminapi.DisablePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	return s.setPlatformAccountState(ctx, in.ServiceAccount, in.Body.Reason, "disabled", "platform_service_account.disable")
}

// EnablePlatformServiceAccount: Enable a service account of the platform
func (s *server) EnablePlatformServiceAccount(ctx context.Context, in adminapi.EnablePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	return s.setPlatformAccountState(ctx, in.ServiceAccount, in.Body.Reason, "active", "platform_service_account.enable")
}
