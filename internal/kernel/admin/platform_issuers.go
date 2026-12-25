package admin

import (
	"context"
	"math"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The operations on platform-level registrations run in platform scope and their audit rows go to
// the platform log only. Which principals may call them is decided before a handler runs, by the
// permissions platform_issuer:* of the document, which only platform roles hold.

// ListPlatformIssuers: List the platform-level token issuers
func (s *server) ListPlatformIssuers(ctx context.Context, in adminapi.ListPlatformIssuersInput) (*adminapi.PlatformIssuerList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, name, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	var rows []queries.ListPlatformIssuersRow
	err = s.InPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		rows, err = q.ListPlatformIssuers(ctx, queries.ListPlatformIssuersParams{
			Name: in.Name, Enabled: string(in.Enabled), After: after, Sort: sortBy, AfterID: AfterID(after, id), AfterName: name, PageSize: ask,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.PlatformIssuerList{Items: []adminapi.PlatformIssuer{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = EncodeCursor(sortBy, rows[limit-1].Name, rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, piRow(r).out())
	}
	return out, nil
}

// CreatePlatformIssuer: Register a platform-level token issuer
func (s *server) CreatePlatformIssuer(ctx context.Context, in adminapi.CreatePlatformIssuerInput) (*adminapi.PlatformIssuer, error) {
	v := platformCreateValues(in.Body)
	if err := v.checked(); err != nil {
		return nil, err
	}
	var out adminapi.PlatformIssuer
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		row, err := q.CreatePlatformIssuer(ctx, queries.CreatePlatformIssuerParams{
			Name: v.Name, Description: v.Description, Issuer: v.Issuer, Audience: v.Audience, JwksUri: v.JwksURI, Algorithms: v.Algorithms,
			SubjectClaim: v.SubjectClaim, RequiredClaims: claimsText(v.RequiredClaims), Enabled: v.Enabled,
			RequireCertificateBinding: v.RequireBinding, ClientCertificateAuthorities: v.Authorities,
		})
		if err != nil {
			return err
		}
		out = piRow(row).out()
		return audit.RecordPlatform(ctx, tx, PlatformEvent(ctx, "platform_issuer.create", "platform_issuer", row.ID, v.createDetail()))
	})
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}

// GetPlatformIssuer: Read a platform-level token issuer
func (s *server) GetPlatformIssuer(ctx context.Context, in adminapi.GetPlatformIssuerInput) (*adminapi.PlatformIssuer, error) {
	var out adminapi.PlatformIssuer
	err := s.InPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		row, err := q.GetPlatformIssuer(ctx, in.Issuer)
		if err != nil {
			return err
		}
		out = piRow(row).out()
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

// UpdatePlatformIssuer: Change, disable or enable a platform-level token issuer
func (s *server) UpdatePlatformIssuer(ctx context.Context, in adminapi.UpdatePlatformIssuerInput) (*adminapi.PlatformIssuer, error) {
	patch := patchOfPlatform(in.Body)
	if err := patch.validate(); err != nil {
		return nil, err
	}
	var out adminapi.PlatformIssuer
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		if _, err := q.LockPlatformIssuer(ctx, in.Issuer); err != nil {
			return err
		}
		cur, err := q.GetPlatformIssuer(ctx, in.Issuer)
		if err != nil {
			return err
		}
		if err := bindingRule(patch.resultingBinding(piRow(cur).values())); err != nil {
			return err
		}
		change, detail := patch.diff(piRow(cur).values())
		if detail == nil {
			out = piRow(cur).out()
			return nil
		}
		row, err := q.UpdatePlatformIssuer(ctx, queries.UpdatePlatformIssuerParams{
			ID: cur.ID, Name: change.Name, Description: change.Description, Issuer: change.Issuer, Audience: change.Audience, JwksUri: change.JwksURI,
			Algorithms: derefStrings(change.Algorithms), SubjectClaim: change.SubjectClaim,
			RequiredClaims: claimsPtr(change.RequiredClaims), Enabled: change.Enabled,
			RequireCertificateBinding: change.RequireBinding, ClientCertificateAuthorities: change.Authorities,
		})
		if err != nil {
			return err
		}
		out = piRow(row).out()
		return audit.RecordPlatform(ctx, tx, PlatformEvent(ctx, "platform_issuer.update", "platform_issuer", cur.ID, detail))
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}

// DeletePlatformIssuer: Delete a platform-level token issuer with its subject mappings
func (s *server) DeletePlatformIssuer(ctx context.Context, in adminapi.DeletePlatformIssuerInput) (*adminapi.PlatformIssuer, error) {
	var out adminapi.PlatformIssuer
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		if _, err := q.LockPlatformIssuer(ctx, in.Issuer); err != nil {
			return err
		}
		// The mappings go with the registration: they are counted first. They are the platform's, so no tenant
		// holds a limit rule on one of them.
		mappings, err := q.ListPlatformSubjectMappings(ctx, queries.ListPlatformSubjectMappingsParams{
			IssuerID: in.Issuer, Sort: "created_at", AfterID: AfterID(false, ""), PageSize: math.MaxInt32,
		})
		if err != nil {
			return err
		}
		row, err := q.DeletePlatformIssuer(ctx, in.Issuer)
		if err != nil {
			return err
		}
		out = piRow(row).out()
		return audit.RecordPlatform(ctx, tx, PlatformEvent(ctx, "platform_issuer.delete", "platform_issuer", row.ID,
			map[string]any{"name": row.Name, "mappings_deleted": len(mappings), "limit_rules_deleted": 0}))
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func derefStrings(p *[]string) []string {
	if p == nil {
		return nil
	}
	return *p
}
