package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// tenantEvent is the audit event of a successful change by the principal of the request in a
// tenant's log.
func tenantEvent(ctx context.Context, action, resourceType, resourceID string, detail map[string]any) audit.Event {
	return audit.Event{Actor: audit.ActorOf(principalOf(ctx)), Action: action, ResourceType: resourceType, ResourceID: resourceID,
		Outcome: "success", RequestID: stateOf(ctx).id, Detail: detail}
}

// inTenantPath runs fn in the session of the tenant named by a path, with the statements bound to it.
func (s *server) inTenantPath(ctx context.Context, tenantText string, fn func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error) error {
	tid, err := tenantID(tenantText)
	if err != nil {
		return err
	}
	return s.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error { return fn(ctx, tx, queries.New(tx), tid) })
}

// ListTenantPlatformIssuers: List the platform-level token issuers that list the tenant. The
// session is the tenant's: the policy of the tenant list leaves only its own entries, so nothing of
// the other tenants of a registration can be read.
func (s *server) ListTenantPlatformIssuers(ctx context.Context, in adminapi.ListTenantPlatformIssuersInput) (*adminapi.TenantPlatformIssuerList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := decodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := limitOf(in.Limit)
	var rows []queries.ListTenantPlatformIssuersRow
	err = s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		var err error
		rows, err = q.ListTenantPlatformIssuers(ctx, queries.ListTenantPlatformIssuersParams{After: after, Sort: sortBy, AfterID: afterID(after, id), PageSize: ask})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.TenantPlatformIssuerList{Items: []adminapi.TenantPlatformIssuer{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = encodeCursor(sortBy, "", rows[limit-1].ID)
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
	after, name, id, err := decodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := limitOf(in.Limit)
	var rows []queries.ListTrustedIssuersRow
	err = s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		var err error
		rows, err = q.ListTrustedIssuers(ctx, queries.ListTrustedIssuersParams{
			Name: in.Name, Enabled: string(in.Enabled), After: after, Sort: sortBy, AfterID: afterID(after, id), AfterName: name, PageSize: ask,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.TokenIssuerList{Items: []adminapi.TokenIssuer{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = encodeCursor(sortBy, rows[limit-1].Name, rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, tiRow(r).out())
	}
	return out, nil
}

// CreateTokenIssuer: Register a trusted token issuer
func (s *server) CreateTokenIssuer(ctx context.Context, in adminapi.CreateTokenIssuerInput) (*adminapi.TokenIssuer, error) {
	v := tokenCreateValues(in.Body)
	if err := v.checked(); err != nil {
		return nil, err
	}
	var out adminapi.TokenIssuer
	err := s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		row, err := q.CreateTrustedIssuer(ctx, queries.CreateTrustedIssuerParams{
			TenantID: tid.String(), Name: v.Name, Description: v.Description, Issuer: v.Issuer, Audience: v.Audience, JwksUri: v.JwksURI,
			Algorithms: v.Algorithms, SubjectClaim: v.SubjectClaim, RequiredClaims: claimsText(v.RequiredClaims), Enabled: v.Enabled,
			RequireCertificateBinding: v.RequireBinding, ClientCertificateAuthorities: v.Authorities,
		})
		if err != nil {
			return err
		}
		out = tiRow(row).out()
		return audit.RecordTenant(ctx, tx, tid, tenantEvent(ctx, "token_issuer.create", "token_issuer", row.ID, v.createDetail()))
	})
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}

// GetTokenIssuer: Read a trusted token issuer
func (s *server) GetTokenIssuer(ctx context.Context, in adminapi.GetTokenIssuerInput) (*adminapi.TokenIssuer, error) {
	var out adminapi.TokenIssuer
	err := s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		row, err := q.GetTrustedIssuer(ctx, in.Issuer)
		if err != nil {
			return err
		}
		out = tiRow(row).out()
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

// UpdateTokenIssuer: Change, disable or enable a trusted token issuer
func (s *server) UpdateTokenIssuer(ctx context.Context, in adminapi.UpdateTokenIssuerInput) (*adminapi.TokenIssuer, error) {
	patch := patchOfToken(in.Body)
	if err := patch.validate(); err != nil {
		return nil, err
	}
	var out adminapi.TokenIssuer
	err := s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		if _, err := q.LockTrustedIssuer(ctx, in.Issuer); err != nil {
			return err
		}
		cur, err := q.GetTrustedIssuer(ctx, in.Issuer)
		if err != nil {
			return err
		}
		if err := bindingRule(patch.resultingBinding(tiRow(cur).values())); err != nil {
			return err
		}
		change, detail := patch.diff(tiRow(cur).values())
		if detail == nil {
			out = tiRow(cur).out()
			return nil
		}
		if changesTrust(change, tiRow(cur).values()) {
			if err := s.guardMappedAccounts(ctx, q, tid, cur.ID); err != nil {
				return err
			}
		}
		row, err := q.UpdateTrustedIssuer(ctx, queries.UpdateTrustedIssuerParams{
			ID: cur.ID, Name: change.Name, Description: change.Description, Issuer: change.Issuer, Audience: change.Audience, JwksUri: change.JwksURI,
			Algorithms: derefStrings(change.Algorithms), SubjectClaim: change.SubjectClaim, RequiredClaims: claimsPtr(change.RequiredClaims), Enabled: change.Enabled,
			RequireCertificateBinding: change.RequireBinding, ClientCertificateAuthorities: change.Authorities,
		})
		if err != nil {
			return err
		}
		out = tiRow(row).out()
		return audit.RecordTenant(ctx, tx, tid, tenantEvent(ctx, "token_issuer.update", "token_issuer", cur.ID, detail))
	})
	if isNoRowsErr(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, mapIssuerError(err)
	}
	return &out, nil
}

// changesTrust reports whether a change of a trusted issuer decides which tokens it accepts: the
// issuer, the audience, the key set, the algorithms, the subject claim and the required claims, or
// enabling it, and the certificate binding: turning the requirement off, or adding an authority that the
// stored bundle does not hold. Whoever controls these controls the tokens that act as the mapped service
// accounts, so the change is a grant (sprint 4.3, section 5.4). Name, description, disabling, requiring the
// binding and removing authorities only tighten, and are not. cur is the stored row; c is the diff.
func changesTrust(c issuerPatch, cur issuerValues) bool {
	return c.Issuer != nil || c.Audience != nil || c.JwksURI != nil || c.Algorithms != nil ||
		c.SubjectClaim != nil || c.RequiredClaims != nil || (c.Enabled != nil && *c.Enabled) ||
		(c.RequireBinding != nil && !*c.RequireBinding) ||
		(c.Authorities != nil && addsAuthority(cur.Authorities, *c.Authorities))
}

// addsAuthority reports whether the new bundle holds a certificate that the old one does not, by DER.
func addsAuthority(oldBundle, newBundle string) bool {
	have := map[string]bool{}
	old, _ := authn.LoadAuthorities(oldBundle)
	for _, c := range old {
		have[string(c.Raw)] = true
	}
	added, _ := authn.LoadAuthorities(newBundle)
	for _, c := range added {
		if !have[string(c.Raw)] {
			return true
		}
	}
	return false
}

// guardMappedAccounts applies the guard to the service accounts that subjects of the trusted issuer
// act as: the caller must hold the union of what they can do. The issuer's lock is held, so no
// mapping is added meanwhile.
func (s *server) guardMappedAccounts(ctx context.Context, q *queries.Queries, tid tenant.ID, issuerID string) error {
	rows, err := q.ListMappedServiceAccountGrants(ctx, issuerID)
	if err != nil {
		return err
	}
	sets := make([][]string, 0, len(rows))
	for _, r := range rows {
		sets = append(sets, targetPrincipal(authz.KindServiceAccount, tid, r.Roles, r.Granted, nil).Effective())
	}
	return s.guardGrant(ctx, principalOf(ctx), sets...)
}

func derefStrings(p *[]string) []string {
	if p == nil {
		return nil
	}
	return *p
}

// DeleteTokenIssuer: Delete a trusted token issuer with its subject mappings
func (s *server) DeleteTokenIssuer(ctx context.Context, in adminapi.DeleteTokenIssuerInput) (*adminapi.TokenIssuer, error) {
	var out adminapi.TokenIssuer
	err := s.inTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		if err := q.LockLimitRules(ctx); err != nil {
			return err
		}
		// The lock keeps a mapping from being added between the count and the deletion.
		if _, err := q.LockTrustedIssuer(ctx, in.Issuer); err != nil {
			return err
		}
		n, err := q.CountSubjectMappingsOfIssuer(ctx, in.Issuer)
		if err != nil {
			return err
		}
		rules, err := deleteSubjectRules(ctx, tx, q, tid, subjectOfRules{issuerID: in.Issuer}, causeTokenIssuerDeleted, in.Issuer, "")
		if err != nil {
			return err
		}
		row, err := q.DeleteTrustedIssuer(ctx, in.Issuer)
		if err != nil {
			return err
		}
		out = tiRow(row).out()
		return audit.RecordTenant(ctx, tx, tid, tenantEvent(ctx, "token_issuer.delete", "token_issuer", row.ID,
			map[string]any{"name": row.Name, "mappings_deleted": n, "limit_rules_deleted": rules}))
	})
	if isNoRowsErr(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}
