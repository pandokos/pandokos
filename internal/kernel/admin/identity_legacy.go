package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// ListLegacyIdentities: List what the upgrade to identity by level leaves in the model of v0.4. Only the kinds of the
// document are listed; the issuers of tenants that stay mirrored are for `pandokos upgrade status`.
func (s *server) ListLegacyIdentities(ctx context.Context, _ adminapi.ListLegacyIdentitiesInput) (*adminapi.LegacyIdentityList, error) {
	var rows []queries.ListLegacyIdentitiesRow
	err := s.InPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		rows, err = q.ListLegacyIdentities(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.LegacyIdentityList{Items: []adminapi.LegacyIdentity{}}
	for _, r := range rows {
		kind := adminapi.LegacyIdentityKind(r.Kind)
		if !kind.Valid() {
			continue
		}
		item := adminapi.LegacyIdentity{Kind: kind, Subject: r.Subject, Tenants: int(r.Tenants), Organizations: int(r.Organizations), Reason: r.Reason}
		if r.IssuerID != "" {
			item.Issuer = &adminapi.NamedRef{ID: r.IssuerID, Name: r.IssuerName}
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// issuerNotConvertible is the 409 that says why a platform issuer stays as it is.
func issuerNotConvertible(reason string) error {
	return &adminapi.RequestError{Code: adminapi.ProblemCodeIssuerNotConvertible, Fields: []adminapi.FieldError{{Field: "reason", Message: reason}}}
}

// ConvertPlatformIssuer: Make a platform issuer that lists the tenants of one organization the issuer of that organization
func (s *server) ConvertPlatformIssuer(ctx context.Context, in adminapi.ConvertPlatformIssuerInput) (*adminapi.PlatformIssuerConversion, error) {
	var out adminapi.PlatformIssuerConversion
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		cur, err := q.GetPlatformIssuer(ctx, in.Issuer)
		if err != nil {
			return err
		}
		// The list of tenants goes with the registration: its organization is read first.
		var orgID string
		tenants, err := q.ListPlatformIssuerTenants(ctx, queries.ListPlatformIssuerTenantsParams{IssuerID: in.Issuer, Sort: "created_at", AfterID: AfterID(false, ""), PageSize: 1})
		if err != nil {
			return err
		}
		if len(tenants) > 0 {
			if orgID, err = q.OrganizationOfTenant(ctx, tenants[0].TenantID); err != nil && !IsNoRowsErr(err) {
				return err
			}
		}
		result, err := q.ConvertPlatformIssuer(ctx, in.Issuer)
		if err != nil {
			return err
		}
		if result != "converted" {
			return issuerNotConvertible(result)
		}
		org, err := q.GetOrganization(ctx, orgID)
		if err != nil {
			return err
		}
		out = adminapi.PlatformIssuerConversion{Result: adminapi.PlatformIssuerConversionResultConverted, Organization: adminapi.NamedRef{ID: org.ID, Name: org.Name}}
		// The function of the database writes its own rows, with the actor host or upgrade; this one names the caller.
		return audit.RecordPlatform(ctx, tx, PlatformEvent(ctx, "platform_issuer.convert", "platform_issuer", cur.ID,
			map[string]any{"issuer": cur.Name, "organization": org.Name}))
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}
