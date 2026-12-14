package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// ListTenants lists tenants.
func (s *server) ListTenants(ctx context.Context, in adminapi.ListTenantsInput) (*adminapi.TenantList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, name, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	var rows []queries.PandokosTenant
	err = s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListTenants(ctx, queries.ListTenantsParams{
			State: string(in.State), Name: in.Name, After: after, Sort: sortBy, AfterID: AfterID(after, id), AfterName: name, PageSize: ask,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.TenantList{Items: []adminapi.Tenant{}}
	for i, r := range rows {
		if i == limit {
			last := rows[limit-1]
			out.NextCursor = EncodeCursor(sortBy, last.Name, last.ID)
			break
		}
		out.Items = append(out.Items, s.tenantOut(r))
	}
	if err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		return s.addOrganizations(ctx, queries.New(tx), out.Items)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// addOrganizations sets the organization of each tenant that has one.
func (s *server) addOrganizations(ctx context.Context, q *queries.Queries, tenants []adminapi.Tenant) error {
	if len(tenants) == 0 {
		return nil
	}
	ids := make([]string, len(tenants))
	for i, t := range tenants {
		ids[i] = t.ID
	}
	links, err := q.OrganizationsOfTenants(ctx, ids)
	if err != nil {
		return err
	}
	byTenant := make(map[string]string, len(links))
	for _, l := range links {
		byTenant[l.TenantID] = l.OrganizationID
	}
	for i := range tenants {
		tenants[i].OrganizationID = byTenant[tenants[i].ID]
	}
	return nil
}

// AfterID returns a UUID the statement can cast when there is no cursor: the value is not used.
func AfterID(after bool, id string) string {
	if after {
		return id
	}
	return "00000000-0000-0000-0000-000000000000"
}

// GetTenant reads a tenant.
func (s *server) GetTenant(ctx context.Context, in adminapi.GetTenantInput) (*adminapi.Tenant, error) {
	var t adminapi.Tenant
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		var row queries.PandokosTenant
		var err error
		row, err = queries.New(tx).GetTenant(ctx, in.Tenant)
		if err != nil {
			return err
		}
		t = s.tenantOut(row)
		one := []adminapi.Tenant{t}
		if err := s.addOrganizations(ctx, queries.New(tx), one); err != nil {
			return err
		}
		t = one[0]
		return nil
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// tenantWithOrganization is the API form of a tenant row, with its organization.
func (s *server) tenantWithOrganization(ctx context.Context, q *queries.Queries, r queries.PandokosTenant) (adminapi.Tenant, error) {
	one := []adminapi.Tenant{s.tenantOut(r)}
	if err := s.addOrganizations(ctx, q, one); err != nil {
		return adminapi.Tenant{}, err
	}
	return one[0], nil
}

// recordTenantControl writes what the platform did to a tenant in the platform log and, when the tenant has an
// organization, in the log of the organization (sprint 13.1, section 5.7). tx is in platform scope.
func (s *server) recordTenantControl(ctx context.Context, tx store.Tx, q *queries.Queries, tenantID string, e audit.Event) error {
	if err := audit.RecordPlatform(ctx, tx, e); err != nil {
		return err
	}
	owner, err := q.OrganizationOfTenant(ctx, tenantID)
	if IsNoRowsErr(err) {
		return nil
	}
	if err != nil {
		return err
	}
	oid, err := organization.ParseID(owner)
	if err != nil {
		return err
	}
	return audit.RecordOrganization(ctx, tx, oid, e)
}

// transition suspends or reactivates a tenant.
func (s *server) transition(ctx context.Context, id, reason, from, to, action string) (*adminapi.Tenant, error) {
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	var out adminapi.Tenant
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		cur, err := q.GetTenantForUpdate(ctx, id)
		if IsNoRowsErr(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		event := func(detail map[string]any) audit.Event {
			return audit.Event{Actor: audit.ActorOf(p), Action: action, ResourceType: "tenant", ResourceID: cur.ID,
				Outcome: "success", RequestID: st.id, Reason: reason, Detail: detail}
		}
		switch cur.State {
		case to:
			if out, err = s.tenantWithOrganization(ctx, q, cur); err != nil {
				return err
			}
			if to != "suspended" {
				return nil
			}
			// Suspending what the organization suspended takes the suspension over: it is the platform's now.
			n, err := q.ClearOrganizationSuspension(ctx, cur.ID)
			if err != nil || n == 0 {
				return err
			}
			return s.recordTenantControl(ctx, tx, q, cur.ID, event(map[string]any{"from": from, "to": to, "takes_over": true}))
		case from:
		default:
			return ErrInvalidState
		}
		upd, err := q.SetTenantState(ctx, queries.SetTenantStateParams{ID: cur.ID, State: to})
		if err != nil {
			return err
		}
		if to == "suspended" {
			if _, err := q.ClearOrganizationSuspension(ctx, cur.ID); err != nil {
				return err
			}
		}
		if out, err = s.tenantWithOrganization(ctx, q, upd); err != nil {
			return err
		}
		return s.recordTenantControl(ctx, tx, q, cur.ID, event(map[string]any{"from": from, "to": to}))
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SuspendTenant suspends a tenant.
func (s *server) SuspendTenant(ctx context.Context, in adminapi.SuspendTenantInput) (*adminapi.Tenant, error) {
	return s.transition(ctx, in.Tenant, in.Body.Reason, "active", "suspended", "tenant.suspend")
}

// ReactivateTenant reactivates a suspended tenant.
func (s *server) ReactivateTenant(ctx context.Context, in adminapi.ReactivateTenantInput) (*adminapi.Tenant, error) {
	return s.transition(ctx, in.Tenant, in.Body.Reason, "suspended", "active", "tenant.reactivate")
}
