package admin

import (
	"context"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The keys of an organization (sprint 13.1, section 5.5): the organization lists, issues and revokes its own. A key
// is shown once, when it is issued, and is stored as a hash; no statement here reads the hash.

// organizationKeyOut is the API form of a key's metadata.
func organizationKeyOut(r queries.ListOrganizationKeysRow) adminapi.OrganizationAPIKey {
	return adminapi.OrganizationAPIKey{
		ID: r.ID, KeyID: r.KeyID, Description: r.Description, Roles: NonNil(r.Roles), ExpiresAt: UTCPtr(r.ExpiresAt),
		RevokedAt: UTCPtr(r.RevokedAt), CreatedAt: r.CreatedAt.UTC(),
	}
}

// ListOrganizationKeys lists the keys of the organization of the caller.
func (s *server) ListOrganizationKeys(ctx context.Context, in adminapi.ListOrganizationKeysInput) (*adminapi.OrganizationAPIKeyList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	var rows []queries.ListOrganizationKeysRow
	err = s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListOrganizationKeys(ctx, queries.ListOrganizationKeysParams{
			State: string(in.State), After: after, Sort: sortBy, AfterID: AfterID(after, id), PageSize: ask,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.OrganizationAPIKeyList{Items: []adminapi.OrganizationAPIKey{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = EncodeCursor(sortBy, "", rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, organizationKeyOut(r))
	}
	return out, nil
}

// organizationRolePermissions is the union of the permissions of the roles, which must all be roles of the
// organization scope.
func organizationRolePermissions(roles []string) ([]string, error) {
	var perms []string
	for _, name := range roles {
		def, ok := authz.RoleByName(name)
		if !ok || def.Scope != authz.ScopeOrganization {
			return nil, Invalid("roles", "must name roles of an organization")
		}
		perms = append(perms, def.Permissions...)
	}
	return perms, nil
}

// keyAccount creates the service account that holds the roles of a key: until the routes of sprint 13.2 name an
// account, a key brings its own, called key-<key id>, as the migration does for the keys it found.
func keyAccount(ctx context.Context, q *queries.Queries, org, keyID, description string, roles []string) (string, error) {
	a, err := q.CreateOrganizationServiceAccount(ctx, queries.CreateOrganizationServiceAccountParams{
		OrganizationID: org, Name: "key-" + keyID, Description: description, Roles: roles,
	})
	return a.ID, err
}

// CreateOrganizationKey issues a key of the organization of the caller. The roles must be held in full by the
// caller: nobody gives a permission they do not hold.
func (s *server) CreateOrganizationKey(ctx context.Context, in adminapi.CreateOrganizationKeyInput) (*adminapi.OrganizationAPIKeyCreated, error) {
	b := in.Body
	if b.ExpiresAt != nil && !b.ExpiresAt.After(s.now()) {
		return nil, Invalid("expires_at", "must be in the future")
	}
	roles := slices.Clone(b.Roles)
	slices.Sort(roles)
	roles = slices.Compact(roles)
	perms, err := organizationRolePermissions(roles)
	if err != nil {
		return nil, err
	}
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	if err := s.guardGrant(ctx, p, perms); err != nil {
		return nil, err
	}
	var out adminapi.OrganizationAPIKeyCreated
	for attempt := 0; ; attempt++ {
		key, keyID, hash, gerr := authn.Generate(authn.KindOrganization)
		if gerr != nil {
			return nil, gerr
		}
		err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
			q := queries.New(tx)
			account, err := keyAccount(ctx, q, p.OrganizationID.String(), keyID, b.Description, roles)
			if err != nil {
				return err
			}
			row, err := q.InsertOrganizationKey(ctx, queries.InsertOrganizationKeyParams{
				OrganizationID: p.OrganizationID.String(), KeyID: keyID, Description: b.Description, ServiceAccountID: account,
				SecretHash: hash[:], ExpiresAt: UTCPtr(b.ExpiresAt),
			})
			if err != nil {
				return err
			}
			out = adminapi.OrganizationAPIKeyCreated{
				ID: row.ID, KeyID: row.KeyID, Description: row.Description, Roles: NonNil(row.Roles), CreatedAt: row.CreatedAt.UTC(),
				ExpiresAt: UTCPtr(row.ExpiresAt), Key: revealOnce(key),
			}
			detail := map[string]any{"roles": row.Roles, "description": row.Description}
			if row.ExpiresAt != nil {
				detail["expires_at"] = FmtTime(row.ExpiresAt)
			}
			return audit.RecordOrganization(ctx, tx, p.OrganizationID, audit.Event{Actor: audit.ActorOf(p), Action: "organization_key.create",
				ResourceType: "organization_key", ResourceID: keyID, Outcome: "success", RequestID: st.id, Detail: detail})
		})
		if kind, name, ok := store.ConstraintViolation(err); ok && kind == "unique" && name == "organization_key_key_id_key" && attempt == 0 {
			continue
		}
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
}

// RevokeOrganizationKey revokes a key of the organization of the caller, its own included. Revoking a revoked key
// changes nothing. A key of another organization is not found: the session of the organization does not see it.
func (s *server) RevokeOrganizationKey(ctx context.Context, in adminapi.RevokeOrganizationKeyInput) (*adminapi.OrganizationAPIKey, error) {
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	var out adminapi.OrganizationAPIKey
	err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		cur, err := q.GetOrganizationKey(ctx, in.Key)
		if IsNoRowsErr(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		n, err := q.RevokeOrganizationKey(ctx, in.Key)
		if err != nil {
			return err
		}
		row, err := q.GetOrganizationKey(ctx, in.Key)
		if err != nil {
			return err
		}
		out = organizationKeyOut(queries.ListOrganizationKeysRow(row))
		if n == 0 {
			return nil
		}
		return audit.RecordOrganization(ctx, tx, p.OrganizationID, audit.Event{Actor: audit.ActorOf(p), Action: "organization_key.revoke",
			ResourceType: "organization_key", ResourceID: cur.KeyID, Outcome: "success", RequestID: st.id, Reason: in.Body.Reason,
			Detail: map[string]any{"roles": cur.Roles}})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
