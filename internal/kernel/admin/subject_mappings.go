package admin

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The subject mappings of a tenant (sprint 13.2, section 5.4): an identity of an issuer of the tenant's organization
// acts as a service account of the tenant. They are rows of identity_mapping, read in the tenant's session. The
// mappings of the platform-level issuers of v0.4, which still list the tenant, are rows of the old table: they are
// listed with legacy: true and can be deleted, not created.

func tenantMappingOut(r queries.GetTenantIdentityMappingRow) adminapi.SubjectMapping {
	var account string
	if r.ServiceAccountID != nil {
		account = *r.ServiceAccountID
	}
	return adminapi.SubjectMapping{
		ID: r.ID, Issuer: adminapi.NamedRef{ID: r.IssuerID, Name: r.IssuerName}, Subject: r.Subject,
		ServiceAccount: adminapi.NamedRef{ID: account, Name: r.ServiceAccountName}, Description: r.Description, Legacy: r.Legacy,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.CreatedAt.UTC(),
	}
}

// tenantMappingDetail is what an audit row holds of a mapping: identifiers, names and the subject, which is a public
// identifier of a workload, never a credential.
func tenantMappingDetail(m adminapi.SubjectMapping) map[string]any {
	d := map[string]any{"issuer_id": m.Issuer.ID, "issuer_name": m.Issuer.Name, "subject": m.Subject, "service_account_id": m.ServiceAccount.ID,
		"service_account_name": m.ServiceAccount.Name, "description": m.Description}
	if m.Legacy {
		d["legacy"] = true
		d["issuer_scope"] = "platform"
	}
	return d
}

// legacyPlatformMappings reads the mappings of the old table that name a platform-level issuer, as many as the page
// needs: the statement reads the mappings of both kinds, so it is read on until enough of this kind are found.
func legacyPlatformMappings(ctx context.Context, q *queries.Queries, par queries.ListSubjectMappingsParams) ([]queries.ListSubjectMappingsRow, error) {
	var out []queries.ListSubjectMappingsRow
	for len(out) < int(par.PageSize) {
		rows, err := q.ListSubjectMappings(ctx, par)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.IssuerScope == "platform" {
				out = append(out, r)
			}
		}
		if len(rows) < int(par.PageSize) {
			break
		}
		par.After, par.AfterID = true, rows[len(rows)-1].ID
	}
	return out, nil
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
	var items []adminapi.SubjectMapping
	err = s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		// The issuer filter names an issuer of the organization or a legacy platform issuer of the tenant: each half of
		// the page is read with the ID of its own kind. A half the name does not match is empty.
		orgIssuer, legacyIssuer, orgHalf, legacyHalf := in.Issuer, in.Issuer, true, true
		if in.Issuer != "" && !isUUID(in.Issuer) {
			orgHalf, legacyHalf = false, false
			if issuer, err := tenantIssuerOf(ctx, q, in.Issuer); err == nil {
				orgIssuer, orgHalf = issuer.ID, true
			} else if !errors.Is(err, ErrNotFound) {
				return err
			}
			platform, err := q.ListTenantPlatformIssuers(ctx, queries.ListTenantPlatformIssuersParams{Sort: "created_at", AfterID: AfterID(false, ""), PageSize: math.MaxInt32})
			if err != nil {
				return err
			}
			for _, pi := range platform {
				if pi.Name == in.Issuer {
					legacyIssuer, legacyHalf = pi.ID, true
					break
				}
			}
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
		var rows []queries.ListTenantIdentityMappingsRow
		if orgHalf {
			var err error
			rows, err = q.ListTenantIdentityMappings(ctx, queries.ListTenantIdentityMappingsParams{
				IssuerID: orgIssuer, ServiceAccountID: accountID, Subject: in.Subject, After: after, Sort: sortBy, AfterID: AfterID(after, id), PageSize: ask,
			})
			if err != nil {
				return err
			}
		}
		for _, r := range rows {
			items = append(items, tenantMappingOut(queries.GetTenantIdentityMappingRow(r)))
		}
		if !legacyHalf {
			return nil
		}
		legacy, err := legacyPlatformMappings(ctx, q, queries.ListSubjectMappingsParams{
			IssuerID: legacyIssuer, ServiceAccountID: accountID, Subject: in.Subject, After: after, Sort: sortBy, AfterID: AfterID(after, id), PageSize: ask,
		})
		if err != nil {
			return err
		}
		for _, r := range legacy {
			items = append(items, mappingRow(queries.GetSubjectMappingRow(r)).out())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(items, func(a, b adminapi.SubjectMapping) int {
		if sortBy == "-created_at" {
			return -compareIDs(a.ID, b.ID)
		}
		return compareIDs(a.ID, b.ID)
	})
	out := &adminapi.SubjectMappingList{Items: []adminapi.SubjectMapping{}}
	for i, m := range items {
		if i == limit {
			out.NextCursor = EncodeCursor(sortBy, "", items[limit-1].ID)
			break
		}
		out.Items = append(out.Items, m)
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

func compareIDs(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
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
		if err == nil {
			out = tenantMappingOut(row)
			return nil
		}
		if !IsNoRowsErr(err) {
			return err
		}
		legacy, err := q.GetSubjectMapping(ctx, in.Mapping)
		if err != nil {
			return err
		}
		out = mappingRow(legacy).out()
		// A mapping of a tenant issuer of v0.4 that the upgrade has not mirrored is still the old model's.
		out.Legacy = true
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
// rules of the mapping go with it. A mapping that mirrors one of v0.4 is not deleted until the upgrade is complete.
func (s *server) DeleteSubjectMapping(ctx context.Context, in adminapi.DeleteSubjectMappingInput) (*adminapi.SubjectMapping, error) {
	var out adminapi.SubjectMapping
	err := s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		if err := s.subjectRemoving(ctx, tx); err != nil {
			return err
		}
		var remove func() error
		row, err := q.GetTenantIdentityMapping(ctx, queries.GetTenantIdentityMappingParams{ID: in.Mapping, TenantID: tid.String()})
		switch {
		case err == nil:
			if row.Legacy {
				return errUpgradePending
			}
			out = tenantMappingOut(row)
			remove = func() error {
				return deleted(q.DeleteTenantIdentityMapping(ctx, queries.DeleteTenantIdentityMappingParams{ID: row.ID, TenantID: tid.String()}))
			}
		case IsNoRowsErr(err):
			legacy, err := q.GetSubjectMapping(ctx, in.Mapping)
			if err != nil {
				return err
			}
			// Only a mapping of a platform issuer that still lists the tenant is deleted here; one of a tenant issuer
			// of v0.4 without its twin in the new model waits for the upgrade.
			if legacy.IssuerScope != "platform" {
				return errUpgradePending
			}
			out = mappingRow(legacy).out()
			remove = func() error {
				_, err := q.DeleteSubjectMapping(ctx, legacy.ID)
				return err
			}
		default:
			return err
		}
		detail := tenantMappingDetail(out)
		hooked, err := s.subjectRemoved(ctx, tx, SubjectRemoval{Cause: CauseMappingDeleted, CauseID: in.Mapping, TenantID: tid})
		if err != nil {
			return err
		}
		if err := remove(); err != nil {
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
