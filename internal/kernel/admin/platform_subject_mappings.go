package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The mappings of the identities of a platform issuer onto service accounts of the platform (sprint 13.2, section 5.4).
// A platform issuer that still lists tenants is a registration of v0.4: it takes no mapping of this kind.

var (
	errPlatformMappingIssuer  = Invalid("issuer", "must name a platform issuer")
	errPlatformMappingAccount = Invalid("service_account", "must name a service account of the platform")
	// errIssuerLegacy is a change that the model of v0.4 no longer allows.
	errIssuerLegacy = &adminapi.RequestError{Code: adminapi.ProblemCodeIssuerLegacy}
)

// pmRow is a platform subject mapping as the statements of identity.sql return it: each has these members and no other.
type pmRow queries.GetPlatformSubjectMappingRow

func (r pmRow) out() adminapi.PlatformSubjectMapping {
	return adminapi.PlatformSubjectMapping{
		ID: r.ID, Issuer: adminapi.NamedRef{ID: r.IssuerID, Name: r.IssuerName}, Subject: r.Subject,
		ServiceAccount: adminapi.NamedRef{ID: r.ServiceAccountID, Name: r.ServiceAccountName}, Description: r.Description,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.CreatedAt.UTC(),
	}
}

func (r pmRow) detail() map[string]any {
	return map[string]any{"issuer": r.IssuerID, "issuer_name": r.IssuerName, "subject": r.Subject, "service_account": r.ServiceAccountID,
		"service_account_name": r.ServiceAccountName}
}

// platformIssuerByRef reads the platform issuer that a body names, by ID or by name.
func platformIssuerByRef(ctx context.Context, q *queries.Queries, ref string) (queries.GetPlatformIssuerRow, error) {
	if reUUID.MatchString(ref) {
		row, err := q.GetPlatformIssuer(ctx, ref)
		if err == nil || !IsNoRowsErr(err) {
			return row, err
		}
	}
	rows, err := q.ListPlatformIssuers(ctx, queries.ListPlatformIssuersParams{Name: ref, Sort: "created_at", AfterID: AfterID(false, ""), PageSize: 1})
	if err != nil {
		return queries.GetPlatformIssuerRow{}, err
	}
	if len(rows) == 0 {
		return queries.GetPlatformIssuerRow{}, store.ErrNoRows
	}
	return queries.GetPlatformIssuerRow(rows[0]), nil
}

// ListPlatformSubjectMappings: List the subject mappings of the platform
func (s *server) ListPlatformSubjectMappings(ctx context.Context, in adminapi.ListPlatformSubjectMappingsInput) (*adminapi.PlatformSubjectMappingList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	out := &adminapi.PlatformSubjectMappingList{Items: []adminapi.PlatformSubjectMapping{}}
	err = s.InPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		// A filter that names nothing that exists lists nothing.
		par := queries.ListPlatformSubjectMappingsParams{Sort: sortBy, PageSize: ask}
		if in.Issuer != "" {
			i, err := platformIssuerByRef(ctx, q, in.Issuer)
			if IsNoRowsErr(err) {
				return nil
			}
			if err != nil {
				return err
			}
			par.IssuerID = i.ID
		}
		if in.ServiceAccount != "" {
			a, err := platformAccountByRef(ctx, q, in.ServiceAccount)
			if IsNoRowsErr(err) {
				return nil
			}
			if err != nil {
				return err
			}
			par.ServiceAccountID = a.ID
		}
		// The statement has no filter on the subject: rows are read until the page is full of matches.
		for last := ""; ; {
			par.After, par.AfterID = after, AfterID(after, id)
			if last != "" {
				par.After, par.AfterID = true, last
			}
			rows, err := q.ListPlatformSubjectMappings(ctx, par)
			if err != nil {
				return err
			}
			for _, r := range rows {
				last = r.ID
				if in.Subject != "" && r.Subject != in.Subject {
					continue
				}
				if len(out.Items) == limit {
					out.NextCursor = EncodeCursor(sortBy, "", out.Items[limit-1].ID)
					return nil
				}
				out.Items = append(out.Items, pmRow(r).out())
			}
			if len(rows) < int(ask) {
				return nil
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CreatePlatformSubjectMapping: Let an identity of a platform issuer act as a service account of the platform
func (s *server) CreatePlatformSubjectMapping(ctx context.Context, in adminapi.CreatePlatformSubjectMappingInput) (*adminapi.PlatformSubjectMapping, error) {
	b := in.Body
	if hasControl(b.Subject) {
		return nil, Invalid("subject", "must not contain control characters")
	}
	if hasControl(b.Description) {
		return nil, Invalid("description", "must not contain control characters")
	}
	p := PrincipalOf(ctx)
	var out adminapi.PlatformSubjectMapping
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		issuer, err := platformIssuerByRef(ctx, q, b.Issuer)
		if IsNoRowsErr(err) {
			return errPlatformMappingIssuer
		}
		if err != nil {
			return err
		}
		if _, err := q.LockPlatformIssuer(ctx, issuer.ID); err != nil {
			return err
		}
		if n, err := q.GetPlatformIssuer(ctx, issuer.ID); err != nil {
			return err
		} else if n.TenantCount > 0 {
			return errIssuerLegacy
		}
		account, err := platformAccountByRef(ctx, q, b.ServiceAccount)
		if IsNoRowsErr(err) {
			return errPlatformMappingAccount
		}
		if err != nil {
			return err
		}
		if err := s.guardGrant(ctx, p, platformRolePermissions(account.Roles)); err != nil {
			return err
		}
		row, err := q.CreatePlatformSubjectMapping(ctx, queries.CreatePlatformSubjectMappingParams{
			IssuerID: issuer.ID, Subject: b.Subject, ServiceAccountID: account.ID, Description: b.Description,
		})
		if err != nil {
			return err
		}
		m := pmRow(row)
		out = m.out()
		return audit.RecordPlatform(ctx, tx, PlatformEvent(ctx, "platform_subject_mapping.create", "platform_subject_mapping", row.ID, m.detail()))
	})
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}

// GetPlatformSubjectMapping: Read a subject mapping of the platform
func (s *server) GetPlatformSubjectMapping(ctx context.Context, in adminapi.GetPlatformSubjectMappingInput) (*adminapi.PlatformSubjectMapping, error) {
	var out adminapi.PlatformSubjectMapping
	err := s.InPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		row, err := q.GetPlatformSubjectMapping(ctx, in.Mapping)
		if err != nil {
			return err
		}
		out = pmRow(row).out()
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

// DeletePlatformSubjectMapping: Delete a subject mapping of the platform
func (s *server) DeletePlatformSubjectMapping(ctx context.Context, in adminapi.DeletePlatformSubjectMappingInput) (*adminapi.NoContent, error) {
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		row, err := q.GetPlatformSubjectMapping(ctx, in.Mapping)
		if err != nil {
			return err
		}
		if _, err := q.DeletePlatformSubjectMapping(ctx, in.Mapping); err != nil {
			return err
		}
		return audit.RecordPlatform(ctx, tx, PlatformEvent(ctx, "platform_subject_mapping.delete", "platform_subject_mapping", row.ID, pmRow(row).detail()))
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &adminapi.NoContent{}, nil
}
