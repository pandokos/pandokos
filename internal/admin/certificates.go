package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/adminapi"
	"github.com/pandokos/pandokos/internal/audit"
	"github.com/pandokos/pandokos/internal/authz"
	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/internal/store/queries"
	"github.com/pandokos/pandokos/internal/tenant"
)

// Certificate scopes are the platform's: they run in platform scope and their audit rows go to the
// platform log. Certificate mappings are the tenant's: they run in the session of the tenant of the
// path and their audit rows go to its log. A tenant reads its own scopes and nothing else about them
// (section 5.10 of the design).

func certificateScopeOut(r queries.PandokosCertificateScope) adminapi.CertificateScope {
	return adminapi.CertificateScope{
		ID: r.ID, TenantID: r.TenantID, Kind: adminapi.CertificateKind(r.Kind), Pattern: r.Pattern, Description: r.Description,
		Enabled: r.Enabled, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func certificateMappingOut(r queries.GetCertificateMappingRow) adminapi.CertificateMapping {
	return adminapi.CertificateMapping{
		ID: r.ID, ScopeID: r.ScopeID, Identity: r.Identity, ServiceAccountID: r.ServiceAccountID, Description: r.Description,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// mapCertificateError turns the refusals of the certificate tables into answers: an overlap and a scope
// that still has mappings are conflicts (without saying what holds the pattern); a pattern, an identity
// or a description that breaks a rule is a 400 on its member.
func mapCertificateError(err error) error {
	kind, name, ok := store.ConstraintViolation(err)
	if !ok {
		return err
	}
	if name == "" {
		name = store.ErrorConstraint(err)
	}
	switch kind {
	case "unique":
		switch name {
		case "certificate_scope_overlap", "certificate_scope_pattern_key", "certificate_mapping_identity_key":
			return errConflict
		}
	case "foreign_key":
		switch name {
		case "certificate_mapping_scope_fkey":
			return errConflict
		case "certificate_scope_tenant_fkey":
			return invalid("tenant_id", "must name a tenant")
		}
	case "check":
		switch name {
		case "certificate_scope_pattern_format":
			return invalid("pattern", "is not accepted")
		case "certificate_scope_description_length", "certificate_mapping_description_length":
			return invalid("description", "is not accepted")
		case "certificate_mapping_identity_format", "certificate_mapping_identity_in_scope":
			return invalid("identity", "must be an identity of the scope")
		case "certificate_scope_kind_valid":
			return invalid("kind", "is not accepted")
		}
	}
	return err
}

// ListCertificateScopes: List the certificate scopes
func (s *server) ListCertificateScopes(ctx context.Context, in adminapi.ListCertificateScopesInput) (*adminapi.CertificateScopeList, error) {
	return s.listCertificateScopes(ctx, in.Sort, in.Cursor, in.Limit, in.Tenant, func(ctx context.Context, f func(context.Context, store.Tx, *queries.Queries) error) error {
		return s.inPlatform(ctx, f)
	})
}

// ListTenantCertificateScopes: List the certificate scopes of a tenant
func (s *server) ListTenantCertificateScopes(ctx context.Context, in adminapi.ListTenantCertificateScopesInput) (*adminapi.CertificateScopeList, error) {
	return s.listCertificateScopes(ctx, in.Sort, in.Cursor, in.Limit, "", func(ctx context.Context, f func(context.Context, store.Tx, *queries.Queries) error) error {
		return s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, _ tenant.ID) error { return f(ctx, tx, q) })
	})
}

func (s *server) listCertificateScopes(ctx context.Context, sort adminapi.Sort, cursor string, lim int, tenantFilter string,
	run func(context.Context, func(context.Context, store.Tx, *queries.Queries) error) error) (*adminapi.CertificateScopeList, error) {
	sortBy := string(sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := decodeCursor(cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := limitOf(lim)
	var rows []queries.PandokosCertificateScope
	err = run(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		rows, err = q.ListCertificateScopes(ctx, queries.ListCertificateScopesParams{TenantID: tenantFilter, After: after, Sort: sortBy, AfterID: afterID(after, id), PageSize: ask})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.CertificateScopeList{Items: []adminapi.CertificateScope{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = encodeCursor(sortBy, "", rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, certificateScopeOut(r))
	}
	return out, nil
}

// CreateCertificateScope: Give a tenant the certificate identities under a pattern
func (s *server) CreateCertificateScope(ctx context.Context, in adminapi.CreateCertificateScopeInput) (*adminapi.CertificateScope, error) {
	b := in.Body
	if hasControl(b.Pattern) {
		return nil, invalid("pattern", "must not contain control characters")
	}
	if hasControl(b.Description) {
		return nil, invalid("description", "must not contain control characters")
	}
	var out adminapi.CertificateScope
	err := s.inPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		row, err := q.CreateCertificateScope(ctx, queries.CreateCertificateScopeParams{
			TenantID: b.TenantID, Kind: string(b.Kind), Pattern: b.Pattern, Description: b.Description, Enabled: b.Enabled,
		})
		if err != nil {
			return err
		}
		out = certificateScopeOut(row)
		return audit.RecordPlatform(ctx, tx, s.platformEvent(ctx, "certificate_scope.create", "certificate_scope", row.ID,
			map[string]any{"tenant_id": row.TenantID, "kind": row.Kind, "pattern": row.Pattern, "enabled": row.Enabled}))
	})
	if err != nil {
		return nil, mapCertificateError(err)
	}
	return &out, nil
}

// GetCertificateScope: Read a certificate scope
func (s *server) GetCertificateScope(ctx context.Context, in adminapi.GetCertificateScopeInput) (*adminapi.CertificateScope, error) {
	var out adminapi.CertificateScope
	err := s.inPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		row, err := q.GetCertificateScope(ctx, in.Scope)
		if err != nil {
			return err
		}
		out = certificateScopeOut(row)
		return nil
	})
	if isNoRowsErr(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateCertificateScope: Change, disable or enable a certificate scope
func (s *server) UpdateCertificateScope(ctx context.Context, in adminapi.UpdateCertificateScopeInput) (*adminapi.CertificateScope, error) {
	b := in.Body
	if b.Description.Set && hasControl(b.Description.Value) {
		return nil, invalid("description", "must not contain control characters")
	}
	var out adminapi.CertificateScope
	err := s.inPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		if _, err := q.LockCertificateScope(ctx, in.Scope); err != nil {
			return err
		}
		cur, err := q.GetCertificateScope(ctx, in.Scope)
		if err != nil {
			return err
		}
		par := queries.UpdateCertificateScopeParams{ID: cur.ID}
		detail := map[string]any{}
		if b.Description.Set && b.Description.Value != cur.Description {
			v := b.Description.Value
			par.Description = &v
			detail["description"] = true
		}
		if b.Enabled.Set && b.Enabled.Value != cur.Enabled {
			v := b.Enabled.Value
			par.Enabled = &v
			detail["enabled"] = v
		}
		if len(detail) == 0 {
			out = certificateScopeOut(cur)
			return nil
		}
		row, err := q.UpdateCertificateScope(ctx, par)
		if err != nil {
			return err
		}
		out = certificateScopeOut(row)
		detail["tenant_id"] = row.TenantID
		detail["pattern"] = row.Pattern
		return audit.RecordPlatform(ctx, tx, s.platformEvent(ctx, "certificate_scope.update", "certificate_scope", row.ID, detail))
	})
	if isNoRowsErr(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, mapCertificateError(err)
	}
	return &out, nil
}

// DeleteCertificateScope: Delete a certificate scope that has no mappings
func (s *server) DeleteCertificateScope(ctx context.Context, in adminapi.DeleteCertificateScopeInput) (*adminapi.NoContent, error) {
	err := s.inPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		if _, err := q.LockCertificateScope(ctx, in.Scope); err != nil {
			return err
		}
		row, err := q.DeleteCertificateScope(ctx, in.Scope)
		if err != nil {
			return err
		}
		return audit.RecordPlatform(ctx, tx, s.platformEvent(ctx, "certificate_scope.delete", "certificate_scope", row.ID,
			map[string]any{"tenant_id": row.TenantID, "kind": row.Kind, "pattern": row.Pattern}))
	})
	if isNoRowsErr(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, mapCertificateError(err)
	}
	return &adminapi.NoContent{}, nil
}

// ListCertificateMappings: List the certificate mappings of a tenant
func (s *server) ListCertificateMappings(ctx context.Context, in adminapi.ListCertificateMappingsInput) (*adminapi.CertificateMappingList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := decodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := limitOf(in.Limit)
	var rows []queries.ListCertificateMappingsRow
	err = s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		var err error
		rows, err = q.ListCertificateMappings(ctx, queries.ListCertificateMappingsParams{
			ScopeID: in.Scope, ServiceAccountID: in.ServiceAccount, Identity: in.Identity, After: after, Sort: sortBy, AfterID: afterID(after, id), PageSize: ask,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.CertificateMappingList{Items: []adminapi.CertificateMapping{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = encodeCursor(sortBy, "", rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, certificateMappingOut(queries.GetCertificateMappingRow(r)))
	}
	return out, nil
}

// CreateCertificateMapping: Let a certificate identity act as a service account
func (s *server) CreateCertificateMapping(ctx context.Context, in adminapi.CreateCertificateMappingInput) (*adminapi.CertificateMapping, error) {
	b := in.Body
	if hasControl(b.Identity) {
		return nil, invalid("identity", "must not contain control characters")
	}
	if hasControl(b.Description) {
		return nil, invalid("description", "must not contain control characters")
	}
	var out adminapi.CertificateMapping
	err := s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		// A scope of another tenant, a scope that does not exist, a service account of another
		// tenant and one that does not exist are all the same answer: not found.
		if _, err := q.GetCertificateScope(ctx, b.ScopeID); err != nil {
			return err
		}
		grant, err := q.GetServiceAccountGrant(ctx, b.ServiceAccountID)
		if err != nil {
			return err
		}
		if err := s.guardGrant(ctx, principalOf(ctx), targetPrincipal(authz.KindServiceAccount, tid, grant.Roles, grant.Granted, nil).Effective()); err != nil {
			return err
		}
		row, err := q.CreateCertificateMapping(ctx, queries.CreateCertificateMappingParams{
			TenantID: tid.String(), ScopeID: b.ScopeID, Identity: b.Identity, ServiceAccountID: b.ServiceAccountID, Description: b.Description,
		})
		if err != nil {
			return err
		}
		out = certificateMappingOut(queries.GetCertificateMappingRow(row))
		return audit.RecordTenant(ctx, tx, tid, tenantEvent(ctx, "certificate_mapping.create", "certificate_mapping", row.ID,
			map[string]any{"scope_id": row.ScopeID, "identity": row.Identity, "service_account_id": row.ServiceAccountID, "service_account": row.ServiceAccountName}))
	})
	if isNoRowsErr(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, mapCertificateError(err)
	}
	return &out, nil
}

// GetCertificateMapping: Read a certificate mapping
func (s *server) GetCertificateMapping(ctx context.Context, in adminapi.GetCertificateMappingInput) (*adminapi.CertificateMapping, error) {
	var out adminapi.CertificateMapping
	err := s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		row, err := q.GetCertificateMapping(ctx, in.Mapping)
		if err != nil {
			return err
		}
		out = certificateMappingOut(row)
		return nil
	})
	if isNoRowsErr(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteCertificateMapping: Delete a certificate mapping
func (s *server) DeleteCertificateMapping(ctx context.Context, in adminapi.DeleteCertificateMappingInput) (*adminapi.NoContent, error) {
	err := s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		row, err := q.DeleteCertificateMapping(ctx, in.Mapping)
		if err != nil {
			return err
		}
		return audit.RecordTenant(ctx, tx, tid, tenantEvent(ctx, "certificate_mapping.delete", "certificate_mapping", row.ID,
			map[string]any{"scope_id": row.ScopeID, "identity": row.Identity, "service_account_id": row.ServiceAccountID}))
	})
	if isNoRowsErr(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	return &adminapi.NoContent{}, nil
}
