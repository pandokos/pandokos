package admin

import (
	"context"
	"slices"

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

// tenantIssuerOut is the metadata of an issuer of the tenant's organization, as the function of the
// database gives it to the session of a tenant.
func tenantIssuerOut(r queries.ListTenantOrganizationIssuersRow) adminapi.TokenIssuer {
	return adminapi.TokenIssuer{
		ID: r.ID, Name: r.Name, Description: r.Description, Issuer: r.Issuer, Audience: r.Audience, SubjectClaim: r.SubjectClaim,
		Enabled: r.Enabled, RequireCertificateBinding: r.RequireCertificateBinding,
	}
}

// tenantIssuerBefore says whether a comes before b in the order of the list.
func tenantIssuerBefore(sortBy string, a, b queries.ListTenantOrganizationIssuersRow) bool {
	switch sortBy {
	case "name":
		return a.Name < b.Name || (a.Name == b.Name && a.ID < b.ID)
	case "-name":
		return a.Name > b.Name || (a.Name == b.Name && a.ID > b.ID)
	case "-created_at":
		return a.ID > b.ID
	}
	return a.ID < b.ID
}

// ListTokenIssuers: List the token issuers of the organization of a tenant. The tenant reads them and registers none:
// the organization does. The function of the database returns the metadata of the issuers of the tenant's own
// organization, so the order, the filters and the pages are made here.
func (s *server) ListTokenIssuers(ctx context.Context, in adminapi.ListTokenIssuersInput) (*adminapi.TokenIssuerList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, name, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, _ := LimitOf(in.Limit)
	var rows []queries.ListTenantOrganizationIssuersRow
	err = s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		var err error
		rows, err = q.ListTenantOrganizationIssuers(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	cursor := queries.ListTenantOrganizationIssuersRow{ID: id, Name: name}
	kept := rows[:0]
	for _, r := range rows {
		if (in.Name != "" && r.Name != in.Name) || (in.Enabled != "" && r.Enabled != (in.Enabled == "true")) {
			continue
		}
		if after && !tenantIssuerBefore(sortBy, cursor, r) {
			continue
		}
		kept = append(kept, r)
	}
	slices.SortFunc(kept, func(a, b queries.ListTenantOrganizationIssuersRow) int {
		switch {
		case tenantIssuerBefore(sortBy, a, b):
			return -1
		case tenantIssuerBefore(sortBy, b, a):
			return 1
		}
		return 0
	})
	out := &adminapi.TokenIssuerList{Items: []adminapi.TokenIssuer{}}
	for i, r := range kept {
		if i == limit {
			out.NextCursor = EncodeCursor(sortBy, kept[limit-1].Name, kept[limit-1].ID)
			break
		}
		out.Items = append(out.Items, tenantIssuerOut(r))
	}
	return out, nil
}

// GetTokenIssuer: Read a token issuer of the organization of a tenant, by ID or by name.
func (s *server) GetTokenIssuer(ctx context.Context, in adminapi.GetTokenIssuerInput) (*adminapi.TokenIssuer, error) {
	var out adminapi.TokenIssuer
	err := s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		row, err := tenantIssuerOf(ctx, q, in.Issuer)
		if err != nil {
			return err
		}
		out = tenantIssuerOut(row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// tenantIssuerOf finds the issuer of the tenant's organization that a path or a body names, by ID or by name; an
// issuer of another organization is not there to find.
func tenantIssuerOf(ctx context.Context, q *queries.Queries, ref string) (queries.ListTenantOrganizationIssuersRow, error) {
	rows, err := q.ListTenantOrganizationIssuers(ctx)
	if err != nil {
		return queries.ListTenantOrganizationIssuersRow{}, err
	}
	for _, r := range rows {
		if r.ID == ref {
			return r, nil
		}
	}
	for _, r := range rows {
		if r.Name == ref {
			return r, nil
		}
	}
	return queries.ListTenantOrganizationIssuersRow{}, ErrNotFound
}
