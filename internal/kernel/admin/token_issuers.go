package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// ListTenantPlatformIssuers: List the platform-level token issuers that list the tenant. The
// session is the tenant's: the policy of the tenant list leaves only its own entries, so nothing of
// the other tenants of a registration can be read.
func (s *server) ListTenantPlatformIssuers(ctx context.Context, in adminapi.ListTenantPlatformIssuersInput) (*adminapi.TenantPlatformIssuerList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	var rows []queries.ListTenantPlatformIssuersRow
	err = s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		var err error
		rows, err = q.ListTenantPlatformIssuers(ctx, queries.ListTenantPlatformIssuersParams{After: after, Sort: sortBy, AfterID: AfterID(after, id), PageSize: ask})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.TenantPlatformIssuerList{Items: []adminapi.TenantPlatformIssuer{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = EncodeCursor(sortBy, "", rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, tenantPlatformIssuerOut(queries.GetTenantPlatformIssuerRow(r)))
	}
	return out, nil
}

// ListTokenIssuers: List the trusted token issuers of a tenant
func (s *server) ListTokenIssuers(ctx context.Context, in adminapi.ListTokenIssuersInput) (*adminapi.TokenIssuerList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, name, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	var rows []queries.ListTrustedIssuersRow
	err = s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		var err error
		rows, err = q.ListTrustedIssuers(ctx, queries.ListTrustedIssuersParams{
			Name: in.Name, Enabled: string(in.Enabled), After: after, Sort: sortBy, AfterID: AfterID(after, id), AfterName: name, PageSize: ask,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.TokenIssuerList{Items: []adminapi.TokenIssuer{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = EncodeCursor(sortBy, rows[limit-1].Name, rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, tiRow(r).out())
	}
	return out, nil
}

// GetTokenIssuer: Read a trusted token issuer
func (s *server) GetTokenIssuer(ctx context.Context, in adminapi.GetTokenIssuerInput) (*adminapi.TokenIssuer, error) {
	var out adminapi.TokenIssuer
	err := s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		row, err := q.GetTrustedIssuer(ctx, in.Issuer)
		if err != nil {
			return err
		}
		out = tiRow(row).out()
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
