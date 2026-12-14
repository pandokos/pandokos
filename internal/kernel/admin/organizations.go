package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/account"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The operations of the platform on organizations (sprint 13.1, section 5.5). Every handler runs in a platform
// transaction. What the platform does to an organization is written in the platform log and in the log of the
// organization (section 5.7).

// organizationByRef reads the organization that a path names, by ID or by name.
func organizationByRef(ctx context.Context, q *queries.Queries, ref string) (queries.PandokosOrganization, error) {
	if id, err := organization.ParseID(ref); err == nil {
		row, err := q.GetOrganization(ctx, id.String())
		if err == nil || !IsNoRowsErr(err) {
			return row, err
		}
	}
	row, err := q.GetOrganizationByName(ctx, ref)
	if IsNoRowsErr(err) {
		return row, ErrNotFound
	}
	return row, err
}

// organizationsOut is the API form of organization rows, with the number of tenants of each.
func organizationsOut(ctx context.Context, q *queries.Queries, rows []queries.PandokosOrganization) ([]adminapi.Organization, error) {
	out := make([]adminapi.Organization, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	counts, err := q.OrganizationTenantCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]int32, len(counts))
	for _, c := range counts {
		byID[c.OrganizationID] = c.Tenants
	}
	for i, r := range rows {
		out[i] = adminapi.Organization{
			ID: r.ID, Name: r.Name, DisplayName: r.DisplayName, State: adminapi.OrganizationState(r.State), MaxTenants: int(r.MaxTenants),
			BillingCurrency: r.BillingCurrency, Tenants: int(byID[r.ID]),
			CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), StateChangedAt: r.StateChangedAt.UTC(),
		}
	}
	return out, nil
}

// organizationOut is organizationsOut for one row.
func organizationOut(ctx context.Context, q *queries.Queries, r queries.PandokosOrganization) (adminapi.Organization, error) {
	out, err := organizationsOut(ctx, q, []queries.PandokosOrganization{r})
	if err != nil {
		return adminapi.Organization{}, err
	}
	return out[0], nil
}

// recordOrganizationControl writes what the platform did to an organization in the platform log and in the
// organization's. tx is in platform scope.
func recordOrganizationControl(ctx context.Context, tx store.Tx, id string, e audit.Event) error {
	oid, err := organization.ParseID(id)
	if err != nil {
		return err
	}
	if err := audit.RecordPlatform(ctx, tx, e); err != nil {
		return err
	}
	return audit.RecordOrganization(ctx, tx, oid, e)
}

// newAdministratorKey makes the service account of an administrator of the organization (default name admin, the role
// organization-admin and no other) and its key. The platform holds organization:write, which is what the decision of
// the request required; the role is fixed, so the account gives nothing that the request did not name (CanGrant is
// the rule between holders of one scope: the platform holds no permission of the organization scope, and no role is
// chosen here). tx is in platform scope.
func (s *server) newAdministratorKey(ctx context.Context, q *queries.Queries, tx store.Tx, org organization.ID, a adminapi.OrganizationAdministrator) (adminapi.OrganizationAPIKeyCreated, error) {
	if a.ExpiresAt != nil && !a.ExpiresAt.After(s.now()) {
		return adminapi.OrganizationAPIKeyCreated{}, Invalid("expires_at", "must be in the future")
	}
	if hasControl(a.Description) {
		return adminapi.OrganizationAPIKeyCreated{}, Invalid("description", "must not contain control characters")
	}
	name := a.Name
	if name == "" {
		name = "admin"
	}
	account, err := q.CreateOrganizationServiceAccount(ctx, queries.CreateOrganizationServiceAccountParams{
		OrganizationID: org.String(), Name: name, Description: a.Description, Roles: []string{authz.RoleOrganizationAdmin},
	})
	if err != nil {
		return adminapi.OrganizationAPIKeyCreated{}, mapOrganizationAccountConstraint(err)
	}
	key, err := issueOrganizationKey(ctx, q, org, account, a.Description, a.ExpiresAt)
	if err != nil {
		return adminapi.OrganizationAPIKeyCreated{}, err
	}
	if err := recordOrganizationControl(ctx, tx, org.String(), PlatformEvent(ctx, "organization_service_account.create", "organization_service_account", account.ID,
		map[string]any{"name": account.Name, "roles": sortedCopy(account.Roles)})); err != nil {
		return adminapi.OrganizationAPIKeyCreated{}, err
	}
	if err := recordOrganizationControl(ctx, tx, org.String(), PlatformEvent(ctx, "organization_key.create", "organization_key", key.KeyID,
		keyCreateDetail(account, a.Description, a.ExpiresAt))); err != nil {
		return adminapi.OrganizationAPIKeyCreated{}, err
	}
	return key, nil
}

// administratorPassword checks the request for an administrator that is a user and makes its first password; the hash
// is computed before the transaction.
func (s *server) administratorPassword(ctx context.Context, a adminapi.OrganizationAdministrator) (account.Generated, error) {
	switch {
	case a.Username == "":
		return account.Generated{}, Invalid("username", "is required for a user")
	case a.ExpiresAt != nil:
		return account.Generated{}, Invalid("expires_at", "is for the key of a service account")
	case !s.authOpts.LocalEnabled:
		return account.Generated{}, InvalidState("account", "local accounts are switched off")
	case hasControl(a.DisplayName) || hasControl(a.Email):
		return account.Generated{}, Invalid("display_name", "must not contain control characters")
	}
	return s.accounts.Generate(ctx)
}

// newAdministratorUser makes a user of the organization with the role organization-admin and the generated password,
// as newAdministratorKey makes an account; the roles are fixed for the same reason. tx is in platform scope.
func (s *server) newAdministratorUser(ctx context.Context, tx store.Tx, org organization.ID, a adminapi.OrganizationAdministrator, g account.Generated) (*adminapi.OrganizationAdministratorUser, error) {
	q := queries.New(tx)
	oid := org.String()
	id, err := q.CreateOrganizationUser(ctx, queries.CreateOrganizationUserParams{OrganizationID: &oid, DisplayName: a.DisplayName, Email: a.Email, Roles: []string{authz.RoleOrganizationAdmin}})
	if err != nil {
		return nil, mapOrganizationUserConstraint(err)
	}
	if err := s.accounts.CreateOrganizationAccount(ctx, tx, org, id, a.Username, g); err != nil {
		return nil, mapOrganizationUserConstraint(err)
	}
	if err := recordOrganizationControl(ctx, tx, oid, PlatformEvent(ctx, "organization_user.create", "organization_user", id,
		map[string]any{"username": a.Username, "roles": []string{authz.RoleOrganizationAdmin}})); err != nil {
		return nil, err
	}
	return &adminapi.OrganizationAdministratorUser{ID: id, Username: a.Username, Password: g.Password.Reveal()}, nil
}

func administratorKeyOut(k adminapi.OrganizationAPIKeyCreated) *adminapi.OrganizationAdministratorKey {
	return &adminapi.OrganizationAdministratorKey{ID: k.ID, KeyID: k.KeyID, Key: k.Key, ServiceAccount: &adminapi.NamedRef{ID: k.ServiceAccount.ID, Name: k.ServiceAccount.Name}}
}

// ListOrganizations lists organizations.
func (s *server) ListOrganizations(ctx context.Context, in adminapi.ListOrganizationsInput) (*adminapi.OrganizationList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, name, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	out := &adminapi.OrganizationList{Items: []adminapi.Organization{}}
	err = s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		rows, err := q.ListOrganizations(ctx, queries.ListOrganizationsParams{
			State: string(in.State), Name: in.Name, After: after, Sort: sortBy, AfterID: AfterID(after, id), AfterName: name, PageSize: ask,
		})
		if err != nil {
			return err
		}
		if len(rows) > limit {
			last := rows[limit-1]
			out.NextCursor = EncodeCursor(sortBy, last.Name, last.ID)
			rows = rows[:limit]
		}
		out.Items, err = organizationsOut(ctx, q, rows)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetOrganization reads an organization.
func (s *server) GetOrganization(ctx context.Context, in adminapi.GetOrganizationInput) (*adminapi.Organization, error) {
	var out adminapi.Organization
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		row, err := organizationByRef(ctx, q, in.Organization)
		if err != nil {
			return err
		}
		out, err = organizationOut(ctx, q, row)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateOrganization creates an organization with the key of its first administrator and, when the upgrade is
// complete, the first version of its key-encryption key, in one transaction.
func (s *server) CreateOrganization(ctx context.Context, in adminapi.CreateOrganizationInput) (*adminapi.OrganizationCreated, error) {
	b := in.Body
	var admin adminapi.OrganizationAdministrator
	if b.Administrator != nil {
		admin = *b.Administrator
	}
	ofUser := admin.Kind == adminapi.OrganizationAdministratorKindUser
	var gen account.Generated
	if ofUser {
		if err := s.requireUpgradeComplete(ctx); err != nil {
			return nil, err
		}
		var err error
		if gen, err = s.administratorPassword(ctx, admin); err != nil {
			return nil, err
		}
	}
	var out adminapi.OrganizationCreated
	for attempt := 0; ; attempt++ {
		err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
			q := queries.New(tx)
			row, err := q.CreateOrganization(ctx, queries.CreateOrganizationParams{
				Name: b.Name, DisplayName: b.DisplayName, MaxTenants: int32(b.MaxTenants), BillingCurrency: b.BillingCurrency, //nolint:gosec // 0 to 100000, by the document
			})
			if err != nil {
				return err
			}
			oid, err := organization.ParseID(row.ID)
			if err != nil {
				return err
			}
			var key adminapi.OrganizationAPIKeyCreated
			var user *adminapi.OrganizationAdministratorUser
			detail := map[string]any{"name": row.Name, "display_name": row.DisplayName, "max_tenants": row.MaxTenants,
				"billing_currency": row.BillingCurrency}
			if ofUser {
				if user, err = s.newAdministratorUser(ctx, tx, oid, admin, gen); err != nil {
					return err
				}
				detail["administrator_user_id"] = user.ID
			} else {
				if key, err = s.newAdministratorKey(ctx, q, tx, oid, admin); err != nil {
					return err
				}
				detail["administrator_key_id"] = key.KeyID
			}
			complete, err := s.keys.UpgradeComplete(ctx)
			if err != nil {
				return err
			}
			if complete {
				version, err := s.keys.CreateOrganizationKey(ctx, tx, oid)
				if err != nil {
					return err
				}
				detail["key_version"] = version
			}
			if err := recordOrganizationControl(ctx, tx, row.ID, PlatformEvent(ctx, "organization.create", "organization", row.ID, detail)); err != nil {
				return err
			}
			o, err := organizationOut(ctx, q, row)
			if err != nil {
				return err
			}
			out = adminapi.OrganizationCreated{Organization: o, AdministratorUser: user}
			if !ofUser {
				out.AdministratorKey = administratorKeyOut(key)
			}
			return nil
		})
		if kind, name, ok := store.ConstraintViolation(err); ok && kind == "unique" {
			if name == "organization_key_key_id_key" && attempt == 0 {
				continue
			}
			if name == "organization_name_key" {
				return nil, ErrConflict
			}
		}
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
}

// UpdateOrganization changes the name, the display name, the maximum of tenants and the billing currency of an
// organization.
func (s *server) UpdateOrganization(ctx context.Context, in adminapi.UpdateOrganizationInput) (*adminapi.Organization, error) {
	b := in.Body
	if !b.Name.Set && !b.DisplayName.Set && !b.MaxTenants.Set && !b.BillingCurrency.Set {
		return nil, Invalid("body", "must change the name, the display name, the maximum of tenants or the billing currency")
	}
	var out adminapi.Organization
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		cur, err := organizationByRef(ctx, q, in.Organization)
		if err != nil {
			return err
		}
		if cur.State == "deleted" {
			return ErrInvalidState
		}
		detail := map[string]any{}
		par := queries.UpdateOrganizationParams{ID: cur.ID}
		if b.Name.Set && b.Name.Value != cur.Name {
			par.SetName, par.Name = true, b.Name.Value
			detail["name"] = Change(cur.Name, b.Name.Value)
		}
		if b.DisplayName.Set && b.DisplayName.Value != cur.DisplayName {
			par.SetDisplayName, par.DisplayName = true, b.DisplayName.Value
			detail["display_name"] = Change(cur.DisplayName, b.DisplayName.Value)
		}
		if limit := int32(b.MaxTenants.Value); b.MaxTenants.Set && limit != cur.MaxTenants { //nolint:gosec // 0 to 100000, by the document
			par.SetMaxTenants, par.MaxTenants = true, limit
			detail["max_tenants"] = Change(cur.MaxTenants, limit)
		}
		if b.BillingCurrency.Set && b.BillingCurrency.Value != cur.BillingCurrency {
			par.SetBillingCurrency, par.BillingCurrency = true, b.BillingCurrency.Value
			detail["billing_currency"] = Change(cur.BillingCurrency, b.BillingCurrency.Value)
		}
		upd := cur
		if len(detail) > 0 {
			if upd, err = q.UpdateOrganization(ctx, par); err != nil {
				return err
			}
			if err := recordOrganizationControl(ctx, tx, cur.ID, PlatformEvent(ctx, "organization.update", "organization", cur.ID, detail)); err != nil {
				return err
			}
		}
		out, err = organizationOut(ctx, q, upd)
		return err
	})
	if kind, _, ok := store.ConstraintViolation(err); ok && kind == "unique" {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// transitionOrganization suspends or reactivates an organization (action organization.suspend or .reactivate), or
// requests its deletion. The function of the database moves the tenants with it and refuses what the states do not
// allow; asking for the state an organization is in changes nothing. check refuses a request before it changes
// anything.
func (s *server) transitionOrganization(ctx context.Context, ref, reason, to, action string, check func(queries.PandokosOrganization) error) (*adminapi.Organization, error) {
	if err := checkReasonText(reason); err != nil {
		return nil, err
	}
	var out adminapi.Organization
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		cur, err := organizationByRef(ctx, q, ref)
		if err != nil {
			return err
		}
		if check != nil {
			if err := check(cur); err != nil {
				return err
			}
		}
		if cur.State == to {
			out, err = organizationOut(ctx, q, cur)
			return err
		}
		changed, err := q.SetOrganizationState(ctx, queries.SetOrganizationStateParams{Organization: cur.ID, ToState: to})
		if err != nil {
			return err
		}
		upd, err := q.GetOrganization(ctx, cur.ID)
		if err != nil {
			return err
		}
		e := PlatformEvent(ctx, action, "organization", cur.ID, map[string]any{"from": cur.State, "to": to, "tenants_changed": changed})
		e.Reason = reason
		if err := recordOrganizationControl(ctx, tx, cur.ID, e); err != nil {
			return err
		}
		out, err = organizationOut(ctx, q, upd)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SuspendOrganization suspends an organization and its active tenants.
func (s *server) SuspendOrganization(ctx context.Context, in adminapi.SuspendOrganizationInput) (*adminapi.Organization, error) {
	return s.transitionOrganization(ctx, in.Organization, in.Body.Reason, "suspended", "organization.suspend", nil)
}

// ReactivateOrganization reactivates a suspended organization and the tenants its suspension suspended.
func (s *server) ReactivateOrganization(ctx context.Context, in adminapi.ReactivateOrganizationInput) (*adminapi.Organization, error) {
	return s.transitionOrganization(ctx, in.Organization, in.Body.Reason, "active", "organization.reactivate", nil)
}

// RequestOrganizationDeletion puts an organization in the state deleting, when every tenant of it is deleting or
// deleted. The worker completes it.
func (s *server) RequestOrganizationDeletion(ctx context.Context, in adminapi.RequestOrganizationDeletionInput) (*adminapi.Organization, error) {
	return s.transitionOrganization(ctx, in.Organization, in.Body.Reason, "deleting", "organization.delete_request", func(cur queries.PandokosOrganization) error {
		if in.Body.ConfirmName != cur.Name {
			return Invalid("confirm_name", "must be the name of the organization")
		}
		return nil
	})
}

// CreateOrganizationAdministrator makes another administrator of an organization, as createOrganization makes the
// first: a service account with the role organization-admin and its key, shown once.
func (s *server) CreateOrganizationAdministrator(ctx context.Context, in adminapi.CreateOrganizationAdministratorInput) (*adminapi.OrganizationAdministratorCreated, error) {
	ofUser := in.Body.Kind == adminapi.OrganizationAdministratorKindUser
	var gen account.Generated
	if ofUser {
		if err := s.requireUpgradeComplete(ctx); err != nil {
			return nil, err
		}
		var err error
		if gen, err = s.administratorPassword(ctx, in.Body); err != nil {
			return nil, err
		}
	}
	var out adminapi.OrganizationAdministratorCreated
	for attempt := 0; ; attempt++ {
		err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
			q := queries.New(tx)
			row, err := organizationByRef(ctx, q, in.Organization)
			if err != nil {
				return err
			}
			// The row stays share-locked: the erasure of the organization (which locks it for update) waits for
			// this key, or this request sees the erasure.
			if row, err = q.LockOrganizationShared(ctx, row.ID); err != nil {
				return err
			}
			if row.State == "deleted" {
				return ErrInvalidState
			}
			oid, err := organization.ParseID(row.ID)
			if err != nil {
				return err
			}
			if ofUser {
				user, err := s.newAdministratorUser(ctx, tx, oid, in.Body, gen)
				if err != nil {
					return err
				}
				out = adminapi.OrganizationAdministratorCreated{AdministratorUser: user}
				return recordOrganizationControl(ctx, tx, row.ID, PlatformEvent(ctx, "organization.administrator_create", "organization", row.ID,
					map[string]any{"kind": "user", "user_id": user.ID, "username": user.Username}))
			}
			key, err := s.newAdministratorKey(ctx, q, tx, oid, in.Body)
			if err != nil {
				return err
			}
			out = adminapi.OrganizationAdministratorCreated{AdministratorKey: administratorKeyOut(key)}
			return recordOrganizationControl(ctx, tx, row.ID, PlatformEvent(ctx, "organization.administrator_create", "organization", row.ID,
				map[string]any{"kind": "service_account", "service_account_id": key.ServiceAccount.ID, "name": key.ServiceAccount.Name, "key_id": key.KeyID}))
		})
		if kind, name, ok := store.ConstraintViolation(err); ok && kind == "unique" && name == "organization_key_key_id_key" && attempt == 0 {
			continue
		}
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
}
