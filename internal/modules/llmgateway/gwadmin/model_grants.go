package gwadmin

import (
	"context"
	"sort"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// The grants of models to organizations (by the platform) and of organizations to their tenants (sprint 13.3, section 5.2). The
// platform's run in platform scope; the organization's in the session of the organization of the caller, which the permission and
// the path already named: another organization's route is not found before a handler runs.

// ListModelGrants lists the organizations a model is granted to, by organization ID.
func (s *server) ListModelGrants(ctx context.Context, in adminapi.ListModelGrantsInput) (*adminapi.ModelOrganizationGrantList, error) {
	after, _, id, err := admin.DecodeCursor(in.Cursor, "organization")
	if err != nil {
		return nil, err
	}
	limit, ask := admin.LimitOf(in.Limit)
	out := &adminapi.ModelOrganizationGrantList{Items: []adminapi.ModelOrganizationGrant{}}
	err = s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries) error {
		q := queries.New(tx)
		if _, err := q.GetModel(ctx, in.Model); err != nil {
			if admin.IsNoRowsErr(err) {
				return admin.ErrNotFound
			}
			return err
		}
		rows, err := q.ListModelOrganizationGrants(ctx, queries.ListModelOrganizationGrantsParams{ModelID: in.Model, After: after, AfterID: admin.AfterID(after, id), PageSize: ask})
		if err != nil {
			return err
		}
		names := organizationNames{}
		for i, r := range rows {
			if i == limit {
				out.NextCursor = admin.EncodeCursor("organization", "", rows[limit-1].OrganizationID)
				break
			}
			name, err := names.of(ctx, kq, r.OrganizationID)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, adminapi.ModelOrganizationGrant{OrganizationID: r.OrganizationID, OrganizationName: name, CreatedAt: r.CreatedAt.UTC()})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GrantModel grants a model to an organization; granting twice changes nothing. A model of availability all needs no grant, and the
// row is kept for when it becomes selected.
func (s *server) GrantModel(ctx context.Context, in adminapi.GrantModelInput) (*adminapi.ModelOrganizationGrant, error) {
	if err := s.requireConverted(ctx); err != nil {
		return nil, err
	}
	var out adminapi.ModelOrganizationGrant
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries) error {
		q := queries.New(tx)
		m, err := q.GetModel(ctx, in.Model)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		org, err := organizationByRef(ctx, kq, in.Organization)
		if err != nil {
			return err
		}
		n, err := q.GrantModelToOrganization(ctx, queries.GrantModelToOrganizationParams{ModelID: m.ID, OrganizationID: org.ID})
		if err != nil {
			return err
		}
		g, err := q.GetModelOrganizationGrant(ctx, queries.GetModelOrganizationGrantParams{ModelID: m.ID, OrganizationID: org.ID})
		if err != nil {
			return err
		}
		out = adminapi.ModelOrganizationGrant{OrganizationID: org.ID, OrganizationName: org.Name, CreatedAt: g.CreatedAt.UTC()}
		if n == 0 {
			return nil
		}
		return recordPlatformOnOrganization(ctx, tx, org.ID, admin.PlatformEvent(ctx, "model_grant.grant", "model", m.ID, map[string]any{
			"provider": m.Provider, "name": m.Name, "organization_id": org.ID, "organization_name": org.Name}))
	})
	if err != nil {
		return nil, mapCatalogError(err)
	}
	return &out, nil
}

// RevokeModelGrant takes a model back from an organization, and with it from every tenant of the organization, and returns the
// grant as it was.
func (s *server) RevokeModelGrant(ctx context.Context, in adminapi.RevokeModelGrantInput) (*adminapi.ModelOrganizationGrant, error) {
	if err := s.requireConverted(ctx); err != nil {
		return nil, err
	}
	var out adminapi.ModelOrganizationGrant
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries) error {
		q := queries.New(tx)
		m, err := q.GetModel(ctx, in.Model)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		org, err := organizationByRef(ctx, kq, in.Organization)
		if err != nil {
			return err
		}
		g, err := q.GetModelOrganizationGrant(ctx, queries.GetModelOrganizationGrantParams{ModelID: m.ID, OrganizationID: org.ID})
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		removed, err := q.RevokeModelFromOrganization(ctx, queries.RevokeModelFromOrganizationParams{ModelID: m.ID, OrganizationID: org.ID})
		if err != nil {
			return err
		}
		if removed < 0 {
			return admin.ErrNotFound
		}
		out = adminapi.ModelOrganizationGrant{OrganizationID: org.ID, OrganizationName: org.Name, CreatedAt: g.CreatedAt.UTC()}
		return recordPlatformOnOrganization(ctx, tx, org.ID, admin.PlatformEvent(ctx, "model_grant.revoke", "model", m.ID, map[string]any{
			"provider": m.Provider, "name": m.Name, "organization_id": org.ID, "organization_name": org.Name, "tenant_grants_removed": removed}))
	})
	if err != nil {
		return nil, mapCatalogError(err)
	}
	return &out, nil
}

// ListOrganizationModelGrants lists the models the organization holds, each with the tenants it was granted to.
func (s *server) ListOrganizationModelGrants(ctx context.Context, in adminapi.ListOrganizationModelGrantsInput) (*adminapi.OrganizationModelGrantList, error) {
	after, _, id, err := admin.DecodeCursor(in.Cursor, "model")
	if err != nil {
		return nil, err
	}
	limit, ask := admin.LimitOf(in.Limit)
	out := &adminapi.OrganizationModelGrantList{Items: []adminapi.OrganizationModelGrant{}}
	err = s.inOwnOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx) error {
		q, kq := queries.New(tx), kqueries.New(tx)
		models, err := q.ListOrganizationModelGrants(ctx, queries.ListOrganizationModelGrantsParams{After: after, AfterID: admin.AfterID(after, id), PageSize: ask})
		if err != nil {
			return err
		}
		if len(models) > limit {
			out.NextCursor = admin.EncodeCursor("model", "", models[limit-1].ModelID)
			models = models[:limit]
		}
		if len(models) == 0 {
			return nil
		}
		ids := make([]string, len(models))
		for i, m := range models {
			ids[i] = m.ModelID
		}
		grants, err := q.ListOrganizationTenantGrantsOf(ctx, queries.ListOrganizationTenantGrantsOfParams{ModelIds: ids})
		if err != nil {
			return err
		}
		byModel := map[string][]queries.ListOrganizationTenantGrantsOfRow{}
		for _, g := range grants {
			byModel[g.ModelID] = append(byModel[g.ModelID], g)
		}
		names := map[string]string{}
		for _, m := range models {
			item := adminapi.OrganizationModelGrant{ModelID: m.ModelID, Provider: m.Provider, Model: m.Model, Tenants: []adminapi.OrganizationModelGrantTenant{}}
			for _, g := range byModel[m.ModelID] {
				name, ok := names[g.TenantID]
				if !ok {
					rows, err := kq.ListOrganizationTenants(ctx, kqueries.ListOrganizationTenantsParams{Tenant: &g.TenantID, PageSize: 1})
					if err != nil {
						return err
					}
					if len(rows) != 1 {
						continue
					}
					name = rows[0].Name
					names[g.TenantID] = name
				}
				item.Tenants = append(item.Tenants, adminapi.OrganizationModelGrantTenant{TenantID: g.TenantID, TenantName: name, CreatedAt: g.CreatedAt.UTC()})
			}
			sort.Slice(item.Tenants, func(i, j int) bool { return item.Tenants[i].TenantID < item.Tenants[j].TenantID })
			out.Items = append(out.Items, item)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// mapOrganizationGrantError turns what organization_grant_set refuses into its answers: a model the organization does not hold is
// model_not_granted, a tenant that is not its own is not found.
func mapOrganizationGrantError(err error) error {
	switch store.ErrorConstraint(err) {
	case "model_organization_grant_missing":
		return modelNotGranted()
	case "organization_tenant_unknown":
		return admin.ErrNotFound
	}
	return err
}

// tenantGrant is the grant of a model to a tenant of the organization of the session, as organization_tenant_grants lists it.
func tenantGrant(ctx context.Context, q *queries.Queries, model, tenantID string) (queries.ListOrganizationTenantGrantsOfRow, bool, error) {
	grants, err := q.ListOrganizationTenantGrantsOf(ctx, queries.ListOrganizationTenantGrantsOfParams{ModelIds: []string{model}, TenantID: &tenantID})
	if err != nil {
		return queries.ListOrganizationTenantGrantsOfRow{}, false, err
	}
	for _, g := range grants {
		if g.ModelID == model && g.TenantID == tenantID {
			return g, true, nil
		}
	}
	return queries.ListOrganizationTenantGrantsOfRow{}, false, nil
}

// setOrganizationGrant gives a tenant of the organization of the caller a model the organization holds, or takes it back, and
// writes the row of the change in the organization's log and in the tenant's.
func (s *server) setOrganizationGrant(ctx context.Context, organizationText, modelID, tenantText string, granted bool) (*adminapi.ModelGrant, error) {
	if err := s.requireConverted(ctx); err != nil {
		return nil, err
	}
	var out adminapi.ModelGrant
	action := "organization_grant.grant"
	if !granted {
		action = "organization_grant.revoke"
	}
	err := s.inOwnOrganization(ctx, organizationText, func(ctx context.Context, tx store.Tx) error {
		q, kq := queries.New(tx), kqueries.New(tx)
		t, err := organizationTenantOf(ctx, kq, tenantText)
		if err != nil {
			return err
		}
		tid, err := tenant.ParseID(t.ID)
		if err != nil {
			return err
		}
		if !granted {
			g, ok, err := tenantGrant(ctx, q, modelID, t.ID)
			if err != nil {
				return err
			}
			if !ok {
				return admin.ErrNotFound
			}
			out = adminapi.ModelGrant{ModelID: g.ModelID, TenantID: t.ID, TenantName: t.Name, CreatedAt: g.CreatedAt.UTC()}
		}
		changed, err := q.SetOrganizationGrant(ctx, queries.SetOrganizationGrantParams{ModelID: modelID, TenantID: t.ID, Granted: granted})
		if err != nil {
			return err
		}
		if granted {
			g, ok, err := tenantGrant(ctx, q, modelID, t.ID)
			if err != nil {
				return err
			}
			if !ok {
				return admin.ErrNotFound
			}
			out = adminapi.ModelGrant{ModelID: g.ModelID, TenantID: t.ID, TenantName: t.Name, CreatedAt: g.CreatedAt.UTC()}
		}
		if !changed {
			return nil
		}
		if err := store.BindOrganizationTenant(ctx, tx, tid); err != nil {
			return err
		}
		return recordOrganizationOnTenant(ctx, tx, tid, admin.TenantEvent(ctx, action, "model", modelID, map[string]any{"tenant_id": t.ID, "tenant_name": t.Name}))
	})
	if err != nil {
		return nil, mapOrganizationGrantError(err)
	}
	return &out, nil
}

// GrantOrganizationModel gives a tenant of the organization a model the organization holds; granting twice changes nothing.
func (s *server) GrantOrganizationModel(ctx context.Context, in adminapi.GrantOrganizationModelInput) (*adminapi.ModelGrant, error) {
	return s.setOrganizationGrant(ctx, in.Organization, in.Model, in.Tenant, true)
}

// RevokeOrganizationModel takes a model back from a tenant of the organization and returns the grant as it was.
func (s *server) RevokeOrganizationModel(ctx context.Context, in adminapi.RevokeOrganizationModelInput) (*adminapi.ModelGrant, error) {
	return s.setOrganizationGrant(ctx, in.Organization, in.Model, in.Tenant, false)
}
