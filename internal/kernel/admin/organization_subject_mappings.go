package admin

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The identities an organization maps onto its own service accounts (sprint 13.2, section 5.4). The organization reads
// and changes the mappings of its own accounts only; the mappings of its tenants are the tenants'.

func organizationMappingOut(r queries.GetOrganizationIdentityMappingRow) adminapi.OrganizationSubjectMapping {
	var account string
	if r.ServiceAccountID != nil {
		account = *r.ServiceAccountID
	}
	return adminapi.OrganizationSubjectMapping{
		ID: r.ID, Issuer: adminapi.NamedRef{ID: r.IssuerID, Name: r.IssuerName}, Subject: r.Subject,
		ServiceAccount: adminapi.NamedRef{ID: account, Name: r.ServiceAccountName}, Description: r.Description, Legacy: r.Legacy,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.CreatedAt.UTC(),
	}
}

func mappingDetail(m adminapi.OrganizationSubjectMapping) map[string]any {
	return map[string]any{"issuer_id": m.Issuer.ID, "issuer": m.Issuer.Name, "subject": m.Subject, "service_account_id": m.ServiceAccount.ID,
		"service_account": m.ServiceAccount.Name}
}

// ListOrganizationSubjectMappings lists the mappings onto accounts of the organization.
func (s *server) ListOrganizationSubjectMappings(ctx context.Context, in adminapi.ListOrganizationSubjectMappingsInput) (*adminapi.OrganizationSubjectMappingList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	out := &adminapi.OrganizationSubjectMappingList{Items: []adminapi.OrganizationSubjectMapping{}}
	err = s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		par := queries.ListOrganizationIdentityMappingsParams{Subject: in.Subject, After: after, Sort: sortBy, AfterID: AfterID(after, id), PageSize: ask}
		if in.Issuer != "" {
			issuer, err := organizationIssuerByRef(ctx, q, in.Issuer)
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			par.IssuerID = issuer.ID
		}
		if in.ServiceAccount != "" {
			account, err := organizationAccountByRef(ctx, q, in.ServiceAccount)
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			par.ServiceAccountID = account.ID
		}
		rows, err := q.ListOrganizationIdentityMappings(ctx, par)
		if err != nil {
			return err
		}
		for i, r := range rows {
			if i == limit {
				out.NextCursor = EncodeCursor(sortBy, "", rows[limit-1].ID)
				break
			}
			out.Items = append(out.Items, organizationMappingOut(queries.GetOrganizationIdentityMappingRow(r)))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CreateOrganizationSubjectMapping lets an identity of an issuer of the organization act as one of its service
// accounts. The caller must hold what the account holds. The issuer and the account are the organization's: another
// organization's, a tenant's and an unknown one are not found alike.
func (s *server) CreateOrganizationSubjectMapping(ctx context.Context, in adminapi.CreateOrganizationSubjectMappingInput) (*adminapi.OrganizationSubjectMapping, error) {
	b := in.Body
	if hasControl(b.Subject) {
		return nil, Invalid("subject", "must not contain control characters")
	}
	if hasControl(b.Description) {
		return nil, Invalid("description", "must not contain control characters")
	}
	p := PrincipalOf(ctx)
	var out adminapi.OrganizationSubjectMapping
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		issuer, err := organizationIssuerByRef(ctx, q, b.Issuer)
		if err != nil {
			return err
		}
		account, err := organizationAccountByRef(ctx, q, b.ServiceAccount)
		if err != nil {
			return err
		}
		if err := s.guardGrant(ctx, p, organizationRolePermissions(account.Roles)); err != nil {
			return err
		}
		row, err := q.CreateOrganizationIdentityMapping(ctx, queries.CreateOrganizationIdentityMappingParams{
			OrganizationID: p.OrganizationID.String(), IssuerID: issuer.ID, Subject: b.Subject, ServiceAccountID: account.ID, Description: b.Description,
		})
		if err != nil {
			return err
		}
		out = organizationMappingOut(queries.GetOrganizationIdentityMappingRow(row))
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationEvent(ctx, "organization_subject_mapping.create", "organization_subject_mapping", row.ID, mappingDetail(out)))
	})
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}

// GetOrganizationSubjectMapping reads a mapping onto an account of the organization.
func (s *server) GetOrganizationSubjectMapping(ctx context.Context, in adminapi.GetOrganizationSubjectMappingInput) (*adminapi.OrganizationSubjectMapping, error) {
	var out adminapi.OrganizationSubjectMapping
	err := s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		row, err := queries.New(tx).GetOrganizationIdentityMapping(ctx, in.Mapping)
		if err != nil {
			return err
		}
		out = organizationMappingOut(row)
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

// DeleteOrganizationSubjectMapping deletes a mapping onto an account of the organization.
func (s *server) DeleteOrganizationSubjectMapping(ctx context.Context, in adminapi.DeleteOrganizationSubjectMappingInput) (*adminapi.NoContent, error) {
	p := PrincipalOf(ctx)
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		cur, err := q.GetOrganizationIdentityMapping(ctx, in.Mapping)
		if err != nil {
			return err
		}
		if err := deleted(q.DeleteOrganizationIdentityMapping(ctx, cur.ID)); err != nil {
			return err
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationEvent(ctx, "organization_subject_mapping.delete", "organization_subject_mapping", cur.ID,
			mappingDetail(organizationMappingOut(cur))))
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &adminapi.NoContent{}, nil
}
