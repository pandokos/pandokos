package admin

import (
	"context"
	"math"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The token issuers of an organization (sprint 13.2, section 5.4): the registrations whose tokens act as service
// accounts of the organization or of its tenants. A tenant reads them and maps identities onto its accounts; it
// registers none. An issuer that mirrors a tenant issuer of v0.4 (legacy) is read, not changed, until the upgrade is
// complete.

func organizationIssuerValues(r queries.PandokosOrganizationIssuer) issuerValues {
	return issuerValues{Name: r.Name, Description: r.Description, Issuer: r.Issuer, Audience: r.Audience, JwksURI: r.JwksUri,
		Algorithms: NonNil(r.Algorithms), SubjectClaim: r.SubjectClaim, RequiredClaims: claimsOut(r.RequiredClaims), Enabled: r.Enabled,
		RequireBinding: r.RequireCertificateBinding, Authorities: r.ClientCertificateAuthorities}
}

// organizationIssuerOut is the API form of an issuer; mappings is the number of mappings onto the organization's own
// accounts, the tenants' are not its to count.
func organizationIssuerOut(r queries.PandokosOrganizationIssuer, mappings int64) adminapi.OrganizationIssuer {
	return adminapi.OrganizationIssuer{
		ID: r.ID, Name: r.Name, Description: r.Description, Issuer: r.Issuer, Audience: r.Audience, JwksUri: r.JwksUri,
		Algorithms: NonNil(r.Algorithms), SubjectClaim: r.SubjectClaim, RequiredClaims: claimsOut(r.RequiredClaims), Enabled: r.Enabled,
		RequireCertificateBinding: r.RequireCertificateBinding, ClientCertificateAuthorities: r.ClientCertificateAuthorities,
		ClientCertificateAuthorityInfo: authorityInfo(r.ClientCertificateAuthorities), Legacy: r.LegacySource != nil, Mappings: int(mappings),
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
}

// organizationIssuersOut converts rows of one session, counting the mappings of each.
func organizationIssuersOut(ctx context.Context, q *queries.Queries, rows []queries.PandokosOrganizationIssuer) ([]adminapi.OrganizationIssuer, error) {
	out := make([]adminapi.OrganizationIssuer, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	mappings, err := q.ListOrganizationIdentityMappings(ctx, queries.ListOrganizationIdentityMappingsParams{
		Sort: "created_at", AfterID: AfterID(false, ""), PageSize: math.MaxInt32,
	})
	if err != nil {
		return nil, err
	}
	byID := make(map[string]int64, len(rows))
	for _, m := range mappings {
		byID[m.IssuerID]++
	}
	for i, r := range rows {
		out[i] = organizationIssuerOut(r, byID[r.ID])
	}
	return out, nil
}

// organizationIssuerByRef reads the issuer of the organization that a path or a body names, by ID or by name.
func organizationIssuerByRef(ctx context.Context, q *queries.Queries, ref string) (queries.PandokosOrganizationIssuer, error) {
	if isUUID(ref) {
		row, err := q.GetOrganizationIssuer(ctx, ref)
		if err == nil || !IsNoRowsErr(err) {
			return row, err
		}
	}
	row, err := q.GetOrganizationIssuerByName(ctx, ref)
	if IsNoRowsErr(err) {
		return row, ErrNotFound
	}
	return row, err
}

// ListOrganizationIssuers lists the issuers of the organization of the caller.
func (s *server) ListOrganizationIssuers(ctx context.Context, in adminapi.ListOrganizationIssuersInput) (*adminapi.OrganizationIssuerList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, name, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	out := &adminapi.OrganizationIssuerList{Items: []adminapi.OrganizationIssuer{}}
	err = s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		rows, err := q.ListOrganizationIssuers(ctx, queries.ListOrganizationIssuersParams{
			Name: in.Name, Enabled: string(in.Enabled), After: after, Sort: sortBy, AfterID: AfterID(after, id), AfterName: name, PageSize: ask,
		})
		if err != nil {
			return err
		}
		if len(rows) > limit {
			out.NextCursor = EncodeCursor(sortBy, rows[limit-1].Name, rows[limit-1].ID)
			rows = rows[:limit]
		}
		out.Items, err = organizationIssuersOut(ctx, q, rows)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CreateOrganizationIssuer registers an issuer of the organization.
func (s *server) CreateOrganizationIssuer(ctx context.Context, in adminapi.CreateOrganizationIssuerInput) (*adminapi.OrganizationIssuer, error) {
	b := in.Body
	v := withDefaults(issuerValues{Name: b.Name, Description: b.Description, Issuer: b.Issuer, Audience: b.Audience, JwksURI: b.JwksUri,
		SubjectClaim: b.SubjectClaim, Algorithms: b.Algorithms, RequiredClaims: b.RequiredClaims, Enabled: b.Enabled,
		RequireBinding: b.RequireCertificateBinding, Authorities: b.ClientCertificateAuthorities})
	if err := v.checked(); err != nil {
		return nil, err
	}
	p := PrincipalOf(ctx)
	var out adminapi.OrganizationIssuer
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		row, err := queries.New(tx).CreateOrganizationIssuer(ctx, queries.CreateOrganizationIssuerParams{
			OrganizationID: p.OrganizationID.String(), Name: v.Name, Description: v.Description, Issuer: v.Issuer, Audience: v.Audience,
			JwksUri: v.JwksURI, Algorithms: v.Algorithms, SubjectClaim: v.SubjectClaim, RequiredClaims: claimsText(v.RequiredClaims), Enabled: v.Enabled,
			RequireCertificateBinding: v.RequireBinding, ClientCertificateAuthorities: v.Authorities,
		})
		if err != nil {
			return err
		}
		out = organizationIssuerOut(row, 0)
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationEvent(ctx, "organization_issuer.create", "organization_issuer", row.ID, v.createDetail()))
	})
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}

// GetOrganizationIssuer reads an issuer of the organization.
func (s *server) GetOrganizationIssuer(ctx context.Context, in adminapi.GetOrganizationIssuerInput) (*adminapi.OrganizationIssuer, error) {
	var out adminapi.OrganizationIssuer
	err := s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		row, err := organizationIssuerByRef(ctx, q, in.Issuer)
		if err != nil {
			return err
		}
		rows, err := organizationIssuersOut(ctx, q, []queries.PandokosOrganizationIssuer{row})
		if err != nil {
			return err
		}
		out = rows[0]
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateOrganizationIssuer changes, disables or enables an issuer of the organization. An issuer that mirrors one of
// v0.4 is not changed until the upgrade is complete.
func (s *server) UpdateOrganizationIssuer(ctx context.Context, in adminapi.UpdateOrganizationIssuerInput) (*adminapi.OrganizationIssuer, error) {
	patch := patchOfToken(in.Body)
	if err := patch.validate(); err != nil {
		return nil, err
	}
	p := PrincipalOf(ctx)
	var out adminapi.OrganizationIssuer
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		found, err := organizationIssuerByRef(ctx, q, in.Issuer)
		if err != nil {
			return err
		}
		lock, err := q.LockOrganizationIssuer(ctx, found.ID)
		if err != nil {
			return err
		}
		if lock.LegacySource != nil {
			return errUpgradePending
		}
		cur, err := q.GetOrganizationIssuer(ctx, found.ID)
		if err != nil {
			return err
		}
		values := organizationIssuerValues(cur)
		if err := bindingRule(patch.resultingBinding(values)); err != nil {
			return err
		}
		change, detail := patch.diff(values)
		row := cur
		if detail != nil {
			row, err = q.UpdateOrganizationIssuer(ctx, queries.UpdateOrganizationIssuerParams{
				ID: cur.ID, Name: change.Name, Description: change.Description, Issuer: change.Issuer, Audience: change.Audience, JwksUri: change.JwksURI,
				Algorithms: derefStrings(change.Algorithms), SubjectClaim: change.SubjectClaim, RequiredClaims: claimsPtr(change.RequiredClaims),
				Enabled: change.Enabled, RequireCertificateBinding: change.RequireBinding, ClientCertificateAuthorities: change.Authorities,
			})
			if err != nil {
				return err
			}
			if err := audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationEvent(ctx, "organization_issuer.update", "organization_issuer", cur.ID, detail)); err != nil {
				return err
			}
		}
		rows, err := organizationIssuersOut(ctx, q, []queries.PandokosOrganizationIssuer{row})
		if err != nil {
			return err
		}
		out = rows[0]
		return nil
	})
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}

// DeleteOrganizationIssuer deletes an issuer of the organization with its mappings, the tenants' included. A tenant that
// holds limit rules on one of the identities keeps them: the issuer stays and the answer is issuer_in_use, so that
// nothing of a tenant is deleted by another party. An issuer that mirrors one of v0.4 is not deleted until the upgrade
// is complete.
func (s *server) DeleteOrganizationIssuer(ctx context.Context, in adminapi.DeleteOrganizationIssuerInput) (*adminapi.NoContent, error) {
	p := PrincipalOf(ctx)
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		found, err := organizationIssuerByRef(ctx, q, in.Issuer)
		if err != nil {
			return err
		}
		lock, err := q.LockOrganizationIssuer(ctx, found.ID)
		if err != nil {
			return err
		}
		if lock.LegacySource != nil {
			return errUpgradePending
		}
		n, err := q.CountIdentityMappingsOfIssuer(ctx, found.ID)
		if err != nil {
			return err
		}
		row, err := q.DeleteOrganizationIssuer(ctx, found.ID)
		if err != nil {
			return err
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationEvent(ctx, "organization_issuer.delete", "organization_issuer", row.ID,
			map[string]any{"name": row.Name, "mappings_deleted": n}))
	})
	if store.SQLState(err) == "23503" && store.ErrorConstraint(err) == "limit_rule_subject_mapping_fkey" {
		return nil, errIssuerInUse
	}
	if err != nil {
		return nil, err
	}
	return &adminapi.NoContent{}, nil
}
