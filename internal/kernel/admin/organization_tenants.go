package admin

import (
	"context"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/idem"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The tenants of an organization (sprint 13.1, section 5.5): the organization creates them; the platform does not.

// provisionedTenant is what a new tenant starts with, as the response of its creation shows it.
type provisionedTenant struct {
	serviceAccount adminapi.ServiceAccount
	key            adminapi.VirtualKeyCreated
	keyID          string
}

// provisionTenant writes what a new tenant starts with, in the session of the tenant: its data key, the service
// account named saName with the role owner, the virtual key of that account with its expiry (shown once, in the
// result), and their rows in
// the tenant's audit log, by the principal of the request. tx is a transaction whose tenant is tid: an organization
// transaction after store.BindOrganizationTenant. The caller activates the tenant and writes the row of its creation.
func (s *server) provisionTenant(ctx context.Context, tx store.Tx, tid tenant.ID, saName string, expires *time.Time) (provisionedTenant, error) {
	q := queries.New(tx)
	st := stateOf(ctx)
	created, kekVersion, err := s.sealer.EnsureDataKey(ctx, tx, tid)
	if err != nil {
		return provisionedTenant{}, err
	}
	sa, err := q.CreateServiceAccount(ctx, queries.CreateServiceAccountParams{TenantID: tid.String(), Name: saName})
	if err != nil {
		return provisionedTenant{}, err
	}
	if err := q.CreateRoleAssignment(ctx, queries.CreateRoleAssignmentParams{TenantID: sa.TenantID, ServiceAccountID: sa.ID, Role: authz.RoleOwner}); err != nil {
		return provisionedTenant{}, err
	}
	key, keyID, hash, err := authn.Generate(authn.KindTenant)
	if err != nil {
		return provisionedTenant{}, err
	}
	vk, err := q.CreateVirtualKey(ctx, queries.CreateVirtualKeyParams{
		TenantID: sa.TenantID, ServiceAccountID: sa.ID, KeyID: keyID, SecretHash: hash[:], ExpiresAt: expires, CredentialID: nil, Models: nil, ModelsRestricted: false,
	})
	if err != nil {
		return provisionedTenant{}, err
	}
	actor := audit.ActorOf(PrincipalOf(ctx))
	if err := audit.RecordTenant(ctx, tx, tid, audit.Event{Actor: actor, Action: "service_account.create", ResourceType: "service_account", ResourceID: sa.ID,
		Outcome: "success", RequestID: st.id, Detail: map[string]any{"name": saName, "roles": []string{authz.RoleOwner}}}); err != nil {
		return provisionedTenant{}, err
	}
	keyDetail := map[string]any{"service_account_id": sa.ID}
	if expires != nil {
		keyDetail["expires_at"] = FmtTime(expires)
	}
	if err := audit.RecordTenant(ctx, tx, tid, audit.Event{Actor: actor, Action: "virtual_key.create", ResourceType: "virtual_key", ResourceID: keyID,
		Outcome: "success", RequestID: st.id, Detail: keyDetail}); err != nil {
		return provisionedTenant{}, err
	}
	if created {
		if err := audit.RecordTenant(ctx, tx, tid, audit.Event{Actor: actor, Action: "data_key.create", ResourceType: "data_key", ResourceID: "1",
			Outcome: "success", RequestID: st.id, Detail: map[string]any{"version": 1, "kek_version": kekVersion}}); err != nil {
			return provisionedTenant{}, err
		}
	}
	saOut := saRow{sa.ID, sa.TenantID, sa.Name, sa.Description, sa.State, sa.ValidFrom, sa.ValidUntil, sa.CreatedAt, sa.UpdatedAt, []string{authz.RoleOwner}}
	return provisionedTenant{
		serviceAccount: saOut.out(),
		keyID:          keyID,
		key: adminapi.VirtualKeyCreated{
			Key:    vkRow{vk.KeyID, vk.TenantID, vk.ServiceAccountID, vk.Description, vk.Scopes, vk.Scoped, vk.ExpiresAt, vk.RevokedAt, vk.CreatedAt, vk.State, vk.CredentialID, vk.Models, vk.ModelsRestricted}.out(),
			Secret: revealOnce(key),
		},
	}, nil
}

// organizationTenantOut is the API form of a row of organization_tenants.
func organizationTenantOut(r queries.ListOrganizationTenantsRow) adminapi.OrganizationTenant {
	t := adminapi.OrganizationTenant{
		ID: r.ID, Name: r.Name, DisplayName: r.DisplayName, State: adminapi.TenantState(r.State), ExternalReference: r.ExternalReference,
		TimeZone: r.TimeZone, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), StateChangedAt: r.StateChangedAt.UTC(),
	}
	if r.SuspendedBy != "" {
		t.SuspendedBy = adminapi.OrganizationTenantSuspendedBy(r.SuspendedBy)
	}
	if r.DeletionState != "" {
		t.Deletion = &adminapi.OrganizationTenantDeletion{State: adminapi.TenantDeletionState(r.DeletionState), ExecuteAfter: r.DeletionNotBefore.UTC()}
	}
	return t
}

// CreateOrganizationTenant creates a tenant of the organization of the caller with its first administrator, in one
// transaction: the tenant row through the function of the organization (which counts the maximum), then, in the
// session of the tenant, what provisionTenant writes, then the activation and the row of the organization's log.
func (s *server) CreateOrganizationTenant(ctx context.Context, in adminapi.CreateOrganizationTenantInput) (*adminapi.OrganizationTenantCreated, error) {
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	b := in.Body
	if b.AdminKeyExpiresAt != nil && !b.AdminKeyExpiresAt.After(s.now()) {
		return nil, Invalid("admin_key_expires_at", "must be in the future")
	}
	if err := s.CheckZone(b.TimeZone); err != nil {
		return nil, err
	}
	saName := b.AdminServiceAccountName
	if saName == "" {
		saName = "admin"
	}
	var expires *time.Time
	if b.AdminKeyExpiresAt != nil {
		u := b.AdminKeyExpiresAt.UTC()
		expires = &u
	}
	var out adminapi.OrganizationTenantCreated
	for attempt := 0; ; attempt++ {
		err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
			q := queries.New(tx)
			id, err := q.CreateOrganizationTenant(ctx, queries.CreateOrganizationTenantParams{
				Name: b.Name, DisplayName: b.DisplayName, TimeZone: b.TimeZone, ExternalReference: b.ExternalReference,
			})
			if err != nil {
				return err
			}
			if err := idem.Mark(ctx, tx, "tenant", id); err != nil {
				return err
			}
			tid, err := tenant.ParseID(id)
			if err != nil {
				return err
			}
			if err := store.BindOrganizationTenant(ctx, tx, tid); err != nil {
				return err
			}
			prov, err := s.provisionTenant(ctx, tx, tid, saName, expires)
			if err != nil {
				return err
			}
			if _, err := q.SetOrganizationTenantState(ctx, queries.SetOrganizationTenantStateParams{Tenant: id, ToState: "active"}); err != nil {
				return err
			}
			rows, err := q.ListOrganizationTenants(ctx, queries.ListOrganizationTenantsParams{Tenant: &id, PageSize: 1})
			if err != nil {
				return err
			}
			if len(rows) != 1 {
				return ErrNotFound
			}
			detail := map[string]any{"name": b.Name, "display_name": b.DisplayName, "time_zone": b.TimeZone,
				"admin_service_account_id": prov.serviceAccount.ID, "admin_key_id": prov.keyID}
			if b.ExternalReference != "" {
				detail["external_reference"] = b.ExternalReference
			}
			if err := audit.RecordOrganization(ctx, tx, p.OrganizationID, audit.Event{Actor: audit.ActorOf(p), Action: "tenant.create", ResourceType: "tenant",
				ResourceID: id, Outcome: "success", RequestID: st.id, Detail: detail}); err != nil {
				return err
			}
			out = adminapi.OrganizationTenantCreated{Tenant: organizationTenantOut(rows[0]), AdminServiceAccount: prov.serviceAccount, AdminKey: &prov.key}
			return nil
		})
		if kind, name, ok := store.ConstraintViolation(err); ok && kind == "unique" {
			if name == "virtual_key_key_id_key" && attempt == 0 {
				continue
			}
			if name == "tenant_name_key" {
				return nil, ErrConflict
			}
		}
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
}

// UpdateOrganizationTenant changes a tenant of the organization of the caller: the name, the display name and the
// external reference through the function of the organization, the time zone by the rule of section 5.7 in the
// session of the tenant. The tenant is named by its ID or its name; another organization's tenant is not found.
func (s *server) UpdateOrganizationTenant(ctx context.Context, in adminapi.UpdateOrganizationTenantInput) (*adminapi.OrganizationTenant, error) {
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	b := in.Body
	if !b.Name.Set && !b.DisplayName.Set && !b.TimeZone.Set && !b.ExternalReference.Set {
		return nil, Invalid("body", "must change the name, the display name, the time zone or the external reference")
	}
	if b.TimeZone.Set {
		if err := s.CheckZone(b.TimeZone.Value); err != nil {
			return nil, err
		}
	}
	var out adminapi.OrganizationTenant
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		id, err := s.organizationTenantID(ctx, q, in.Tenant)
		if err != nil {
			return err
		}
		tid, err := tenant.ParseID(id)
		if err != nil {
			return err
		}
		rows, err := q.ListOrganizationTenants(ctx, queries.ListOrganizationTenantsParams{Tenant: &id, PageSize: 1})
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return ErrNotFound
		}
		cur := rows[0]
		if cur.State == "deleted" {
			return ErrInvalidState
		}
		detail := map[string]any{}
		par := queries.UpdateOrganizationTenantParams{Tenant: id}
		if b.Name.Set && b.Name.Value != cur.Name {
			v := b.Name.Value
			par.Name = &v
			detail["name"] = Change(cur.Name, v)
		}
		if b.DisplayName.Set && b.DisplayName.Value != cur.DisplayName {
			v := b.DisplayName.Value
			par.DisplayName = &v
			detail["display_name"] = Change(cur.DisplayName, v)
		}
		if b.ExternalReference.Set && b.ExternalReference.Value != cur.ExternalReference {
			v := b.ExternalReference.Value
			par.ExternalReference = &v
			detail["external_reference"] = Change(cur.ExternalReference, v)
		}
		if par.Name != nil || par.DisplayName != nil || par.ExternalReference != nil {
			if err := q.UpdateOrganizationTenant(ctx, par); err != nil {
				return err
			}
		}
		if b.TimeZone.Set {
			if err := store.BindOrganizationTenant(ctx, tx, tid); err != nil {
				return err
			}
			ch, err := s.SetTimeZone(ctx, q, id, b.TimeZone.Value)
			if err != nil {
				return err
			}
			if ch.Changed {
				detail["time_zone"] = Change(ch.From, ch.To)
				detail["time_zone_effective_from"] = FmtTime(ch.Effective)
			}
		}
		if rows, err = q.ListOrganizationTenants(ctx, queries.ListOrganizationTenantsParams{Tenant: &id, PageSize: 1}); err != nil {
			return err
		}
		if len(rows) != 1 {
			return ErrNotFound
		}
		out = organizationTenantOut(rows[0])
		if len(detail) == 0 {
			return nil
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, audit.Event{Actor: audit.ActorOf(p), Action: "tenant.update", ResourceType: "tenant",
			ResourceID: id, Outcome: "success", RequestID: st.id, Detail: detail})
	})
	if kind, _, ok := store.ConstraintViolation(err); ok && kind == "unique" {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// organizationTenantID resolves a tenant of the organization of the session, named by ID or by name.
func (s *server) organizationTenantID(ctx context.Context, q *queries.Queries, ref string) (string, error) {
	if _, err := tenant.ParseID(ref); err == nil {
		rows, err := q.ListOrganizationTenants(ctx, queries.ListOrganizationTenantsParams{Tenant: &ref, PageSize: 1})
		if err != nil {
			return "", err
		}
		if len(rows) == 1 {
			return rows[0].ID, nil
		}
		return "", ErrNotFound
	}
	after := ""
	for {
		par := queries.ListOrganizationTenantsParams{PageSize: 200}
		if after != "" {
			par.AfterID = &after
		}
		rows, err := q.ListOrganizationTenants(ctx, par)
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			// A name is unique among the tenants that are not deleted: never a deleted one.
			if r.Name == ref && r.State != "deleted" {
				return r.ID, nil
			}
		}
		if len(rows) < 200 {
			return "", ErrNotFound
		}
		after = rows[len(rows)-1].ID
	}
}

// GetOwnOrganization reads the organization of the caller.
func (s *server) GetOwnOrganization(ctx context.Context, _ adminapi.GetOwnOrganizationInput) (*adminapi.Organization, error) {
	p := PrincipalOf(ctx)
	var out adminapi.Organization
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		row, err := q.GetOrganization(ctx, p.OrganizationID.String())
		if err != nil {
			return err
		}
		out, err = organizationOut(ctx, q, row)
		if err != nil {
			return err
		}
		// The tenant table is not visible in this scope: the count is that of the function of the database.
		out.Tenants, err = countOrganizationTenants(ctx, q)
		return err
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out.UsageTotalsReadBy = adminapi.UsageTotalsReadByPlatform
	return &out, nil
}

// countOrganizationTenants is the number of tenants of the organization of the session that are not deleted.
func countOrganizationTenants(ctx context.Context, q *queries.Queries) (int, error) {
	n, after := 0, ""
	for {
		par := queries.ListOrganizationTenantsParams{PageSize: 1000}
		if after != "" {
			par.AfterID = &after
		}
		rows, err := q.ListOrganizationTenants(ctx, par)
		if err != nil {
			return 0, err
		}
		for _, r := range rows {
			if r.State != "deleted" {
				n++
			}
		}
		if len(rows) < 1000 {
			return n, nil
		}
		after = rows[len(rows)-1].ID
	}
}

// ListOrganizationTenants lists the tenants of the organization of the caller, by ID: the metadata that the
// function of the database returns, and nothing of a tenant's own tables.
func (s *server) ListOrganizationTenants(ctx context.Context, in adminapi.ListOrganizationTenantsInput) (*adminapi.OrganizationTenantList, error) {
	const sortKey = "organization-tenants"
	after, _, id, err := DecodeCursor(in.Cursor, sortKey)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	par := queries.ListOrganizationTenantsParams{PageSize: ask}
	if after {
		par.AfterID = &id
	}
	var rows []queries.ListOrganizationTenantsRow
	err = s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListOrganizationTenants(ctx, par)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.OrganizationTenantList{Items: []adminapi.OrganizationTenant{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = EncodeCursor(sortKey, "", rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, organizationTenantOut(r))
	}
	return out, nil
}

// organizationTenantRow reads one tenant of the organization of the transaction by ID or name: a tenant that is
// not the organization's is not found.
func (s *server) organizationTenantRow(ctx context.Context, q *queries.Queries, ref string) (queries.ListOrganizationTenantsRow, error) {
	id, err := s.organizationTenantID(ctx, q, ref)
	if err != nil {
		return queries.ListOrganizationTenantsRow{}, err
	}
	rows, err := q.ListOrganizationTenants(ctx, queries.ListOrganizationTenantsParams{Tenant: &id, PageSize: 1})
	if err != nil {
		return queries.ListOrganizationTenantsRow{}, err
	}
	if len(rows) != 1 {
		return queries.ListOrganizationTenantsRow{}, ErrNotFound
	}
	return rows[0], nil
}

// GetOrganizationTenant reads a tenant of the organization of the caller.
func (s *server) GetOrganizationTenant(ctx context.Context, in adminapi.GetOrganizationTenantInput) (*adminapi.OrganizationTenant, error) {
	var out adminapi.OrganizationTenant
	err := s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		row, err := s.organizationTenantRow(ctx, queries.New(tx), in.Tenant)
		out = organizationTenantOut(row)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// organizationTenantDeletionOut is the deletion that a row of the list carries.
func organizationTenantDeletionOut(r queries.ListOrganizationTenantsRow) (adminapi.OrganizationTenantDeletion, bool) {
	if r.DeletionState == "" {
		return adminapi.OrganizationTenantDeletion{}, false
	}
	return adminapi.OrganizationTenantDeletion{State: adminapi.TenantDeletionState(r.DeletionState), ExecuteAfter: r.DeletionNotBefore.UTC()}, true
}

// GetOrganizationTenantDeletion reads the deletion requested for a tenant of the organization.
func (s *server) GetOrganizationTenantDeletion(ctx context.Context, in adminapi.GetOrganizationTenantDeletionInput) (*adminapi.OrganizationTenantDeletion, error) {
	var out adminapi.OrganizationTenantDeletion
	err := s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		row, err := s.organizationTenantRow(ctx, queries.New(tx), in.Tenant)
		if err != nil {
			return err
		}
		d, ok := organizationTenantDeletionOut(row)
		if !ok {
			return ErrNotFound
		}
		out = d
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// transitionOrganizationTenant suspends or reactivates a tenant of the organization of the caller. The function of
// the database refuses the reactivation of a suspension of the platform; asking for the state a tenant is in
// changes nothing.
func (s *server) transitionOrganizationTenant(ctx context.Context, ref, reason, to, action string) (*adminapi.OrganizationTenant, error) {
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	var out adminapi.OrganizationTenant
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		cur, err := s.organizationTenantRow(ctx, q, ref)
		if err != nil {
			return err
		}
		previous, err := q.SetOrganizationTenantState(ctx, queries.SetOrganizationTenantStateParams{Tenant: cur.ID, ToState: to})
		if err != nil {
			return err
		}
		row, err := s.organizationTenantRow(ctx, q, cur.ID)
		if err != nil {
			return err
		}
		out = organizationTenantOut(row)
		if previous == to {
			return nil
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, audit.Event{Actor: audit.ActorOf(p), Action: action, ResourceType: "tenant",
			ResourceID: cur.ID, Outcome: "success", RequestID: st.id, Reason: reason, Detail: map[string]any{"from": previous, "to": to}})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SuspendOrganizationTenant suspends a tenant of the organization of the caller.
func (s *server) SuspendOrganizationTenant(ctx context.Context, in adminapi.SuspendOrganizationTenantInput) (*adminapi.OrganizationTenant, error) {
	return s.transitionOrganizationTenant(ctx, in.Tenant, in.Body.Reason, "suspended", "tenant.suspend")
}

// ReactivateOrganizationTenant reactivates a tenant that the organization suspended.
func (s *server) ReactivateOrganizationTenant(ctx context.Context, in adminapi.ReactivateOrganizationTenantInput) (*adminapi.OrganizationTenant, error) {
	return s.transitionOrganizationTenant(ctx, in.Tenant, in.Body.Reason, "active", "tenant.reactivate")
}

// RequestOrganizationTenantDeletion suspends a tenant of the organization and schedules its deletion, with the grace
// period of the installation. A tenant that has a request keeps it.
func (s *server) RequestOrganizationTenantDeletion(ctx context.Context, in adminapi.RequestOrganizationTenantDeletionInput) (*adminapi.OrganizationTenantDeletion, error) {
	if err := checkReasonText(in.Body.Reason); err != nil {
		return nil, err
	}
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	var out adminapi.OrganizationTenantDeletion
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		cur, err := s.organizationTenantRow(ctx, q, in.Tenant)
		if err != nil {
			return err
		}
		if in.Body.ConfirmName != cur.Name {
			return Invalid("confirm_name", "must be the name of the tenant")
		}
		actor := audit.ActorOf(p)
		notBefore, err := q.RequestOrganizationTenantDeletion(ctx, queries.RequestOrganizationTenantDeletionParams{
			Tenant: cur.ID, Reason: in.Body.Reason, ByType: string(actor.Type), ByID: actor.ID, ByName: actor.Name, RequestID: st.id,
			Grace: store.Interval(s.deletionGrace),
		})
		if err != nil {
			return err
		}
		row, err := s.organizationTenantRow(ctx, q, cur.ID)
		if err != nil {
			return err
		}
		out, _ = organizationTenantDeletionOut(row)
		if cur.DeletionState != "" {
			return nil
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, audit.Event{Actor: actor, Action: "tenant.delete_request", ResourceType: "tenant",
			ResourceID: cur.ID, Outcome: "success", RequestID: st.id, Reason: in.Body.Reason,
			Detail: map[string]any{"from": cur.State, "not_before": notBefore.UTC().Format(time.RFC3339)}})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelOrganizationTenantDeletion removes a deletion of a tenant of the organization that has not started and that
// the organization requested; the tenant stays suspended.
func (s *server) CancelOrganizationTenantDeletion(ctx context.Context, in adminapi.CancelOrganizationTenantDeletionInput) (*adminapi.OrganizationTenant, error) {
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	var out adminapi.OrganizationTenant
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		cur, err := s.organizationTenantRow(ctx, q, in.Tenant)
		if err != nil {
			return err
		}
		cancelled, err := q.CancelOrganizationTenantDeletion(ctx, cur.ID)
		if err != nil {
			return err
		}
		if !cancelled {
			return ErrNotFound
		}
		row, err := s.organizationTenantRow(ctx, q, cur.ID)
		if err != nil {
			return err
		}
		out = organizationTenantOut(row)
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, audit.Event{Actor: audit.ActorOf(p), Action: "tenant.delete_cancel", ResourceType: "tenant",
			ResourceID: cur.ID, Outcome: "success", RequestID: st.id, Detail: map[string]any{}})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
