package admin

import (
	"context"
	"errors"
	"maps"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The subject mappings of a tenant (sprint 13.2, section 5.4): an identity of an issuer of the tenant's organization
// acts as a service account of the tenant. They are rows of identity_mapping, read in the tenant's session.

func tenantMappingOut(r queries.GetTenantIdentityMappingRow) adminapi.SubjectMapping {
	var account string
	if r.ServiceAccountID != nil {
		account = *r.ServiceAccountID
	}
	return adminapi.SubjectMapping{
		ID: r.ID, Issuer: adminapi.NamedRef{ID: r.IssuerID, Name: r.IssuerName}, Subject: r.Subject,
		ServiceAccount: adminapi.NamedRef{ID: account, Name: r.ServiceAccountName}, Description: r.Description,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.CreatedAt.UTC(),
	}
}

// tenantMappingDetail is what an audit row holds of a mapping: identifiers, names and the subject, which is a public
// identifier of a workload, never a credential.
func tenantMappingDetail(m adminapi.SubjectMapping) map[string]any {
	return map[string]any{"issuer_id": m.Issuer.ID, "issuer_name": m.Issuer.Name, "subject": m.Subject, "service_account_id": m.ServiceAccount.ID,
		"service_account_name": m.ServiceAccount.Name, "description": m.Description}
}

// tenantAccountID resolves a service account of the tenant named by ID or by name; a name may look like an ID.
func tenantAccountID(ctx context.Context, q *queries.Queries, ref string) (string, error) {
	if isUUID(ref) {
		row, err := q.GetServiceAccount(ctx, ref)
		if err == nil {
			return row.ID, nil
		}
		if !IsNoRowsErr(err) {
			return "", err
		}
	}
	rows, err := q.ListServiceAccounts(ctx, queries.ListServiceAccountsParams{Name: ref, Sort: "created_at", AfterID: AfterID(false, ""), PageSize: 1})
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", ErrNotFound
	}
	return rows[0].ID, nil
}

// ListSubjectMappings: List the subject mappings of a tenant
func (s *server) ListSubjectMappings(ctx context.Context, in adminapi.ListSubjectMappingsInput) (*adminapi.SubjectMappingList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	out := &adminapi.SubjectMappingList{Items: []adminapi.SubjectMapping{}}
	err = s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		// The issuer filter names an issuer of the organization, by ID or by name; a name of none lists nothing.
		issuerID := in.Issuer
		if issuerID != "" && !isUUID(issuerID) {
			issuer, err := tenantIssuerOf(ctx, q, issuerID)
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			issuerID = issuer.ID
		}
		accountID := in.ServiceAccount
		if accountID != "" {
			var err error
			if accountID, err = tenantAccountID(ctx, q, accountID); errors.Is(err, ErrNotFound) {
				return nil // an account that is not there has no mappings
			} else if err != nil {
				return err
			}
		}
		rows, err := q.ListTenantIdentityMappings(ctx, queries.ListTenantIdentityMappingsParams{
			IssuerID: issuerID, ServiceAccountID: accountID, Subject: in.Subject, After: after, Sort: sortBy, AfterID: AfterID(after, id), PageSize: ask,
		})
		if err != nil {
			return err
		}
		for i, r := range rows {
			if i == limit {
				out.NextCursor = EncodeCursor(sortBy, "", rows[limit-1].ID)
				break
			}
			out.Items = append(out.Items, tenantMappingOut(queries.GetTenantIdentityMappingRow(r)))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// deleted turns the count of a delete into not found when no row went: nothing is audited for a delete that did nothing.
func deleted(n int64, err error) error {
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// errMappingIssuer and errMappingServiceAccount are what a mapping that names something the
// tenant cannot see is answered with. An issuer of another organization, an account of another
// tenant and an ID that exists nowhere give the same answer, so the request cannot be used to find
// out what exists elsewhere.
var (
	errMappingIssuer         = Invalid("issuer", "must name an issuer of the organization of this tenant")
	errMappingServiceAccount = Invalid("service_account", "must name a service account of this tenant")
)

// CreateSubjectMapping: Let a token subject act as a service account
func (s *server) CreateSubjectMapping(ctx context.Context, in adminapi.CreateSubjectMappingInput) (*adminapi.SubjectMapping, error) {
	b := in.Body
	if hasControl(b.Subject) {
		return nil, Invalid("subject", "must not contain control characters")
	}
	if hasControl(b.Description) {
		return nil, Invalid("description", "must not contain control characters")
	}
	var out adminapi.SubjectMapping
	err := s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		// The issuer must be one the session sees: the issuers of the tenant's organization.
		issuer, err := tenantIssuerOf(ctx, q, b.Issuer)
		if errors.Is(err, ErrNotFound) {
			return errMappingIssuer
		}
		if err != nil {
			return err
		}
		accountID, err := tenantAccountID(ctx, q, b.ServiceAccount)
		if errors.Is(err, ErrNotFound) {
			return errMappingServiceAccount
		}
		if err != nil {
			return err
		}
		grant, err := q.GetServiceAccountGrant(ctx, accountID)
		if IsNoRowsErr(err) {
			return errMappingServiceAccount
		}
		if err != nil {
			return err
		}
		if err := s.guardGrant(ctx, PrincipalOf(ctx), targetPrincipal(authz.KindServiceAccount, tid, grant.Roles, grant.Granted, nil).Effective()); err != nil {
			return err
		}
		row, err := q.CreateTenantIdentityMapping(ctx, queries.CreateTenantIdentityMappingParams{
			IssuerID: issuer.ID, Subject: b.Subject, TenantID: tid.String(), ServiceAccountID: accountID, Description: b.Description,
		})
		if err != nil {
			return err
		}
		out = tenantMappingOut(queries.GetTenantIdentityMappingRow(row))
		return audit.RecordTenant(ctx, tx, tid, TenantEvent(ctx, "subject_mapping.create", "subject_mapping", row.ID, tenantMappingDetail(out)))
	})
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}

// GetSubjectMapping: Read a subject mapping
func (s *server) GetSubjectMapping(ctx context.Context, in adminapi.GetSubjectMappingInput) (*adminapi.SubjectMapping, error) {
	var out adminapi.SubjectMapping
	err := s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, tid tenant.ID) error {
		row, err := q.GetTenantIdentityMapping(ctx, queries.GetTenantIdentityMappingParams{ID: in.Mapping, TenantID: tid.String()})
		if err != nil {
			return err
		}
		out = tenantMappingOut(row)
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

// DeleteSubjectMapping: Delete a subject mapping. The hooks of the modules run first, in the transaction: the limit
// rules of the mapping go with it.
func (s *server) DeleteSubjectMapping(ctx context.Context, in adminapi.DeleteSubjectMappingInput) (*adminapi.SubjectMapping, error) {
	var out adminapi.SubjectMapping
	err := s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		if err := s.subjectRemoving(ctx, tx); err != nil {
			return err
		}
		row, err := q.GetTenantIdentityMapping(ctx, queries.GetTenantIdentityMappingParams{ID: in.Mapping, TenantID: tid.String()})
		if err != nil {
			return err
		}
		out = tenantMappingOut(row)
		detail := tenantMappingDetail(out)
		hooked, err := s.subjectRemoved(ctx, tx, SubjectRemoval{Cause: CauseMappingDeleted, CauseID: in.Mapping, TenantID: tid})
		if err != nil {
			return err
		}
		if err := deleted(q.DeleteTenantIdentityMapping(ctx, queries.DeleteTenantIdentityMappingParams{ID: row.ID, TenantID: tid.String()})); err != nil {
			return err
		}
		maps.Copy(detail, hooked)
		return audit.RecordTenant(ctx, tx, tid, TenantEvent(ctx, "subject_mapping.delete", "subject_mapping", out.ID, detail))
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}
