package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The keys of an organization (sprint 13.1, section 5.5): the organization lists, issues and revokes its own. A key
// is shown once, when it is issued, and is stored as a hash; no statement here reads the hash.

// organizationKeyOut is the API form of a key's metadata.
func organizationKeyOut(r queries.ListOrganizationKeysRow) adminapi.OrganizationAPIKey {
	return adminapi.OrganizationAPIKey{
		ID: r.ID, KeyID: r.KeyID, Description: r.Description, ServiceAccount: adminapi.NamedRef{ID: r.ServiceAccountID}, ExpiresAt: UTCPtr(r.ExpiresAt),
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

// keyAccount creates the service account that holds the roles of a key: until the routes of sprint 13.2 name an
// account, a key brings its own, called key-<key id>, as the migration does for the keys it found.
func keyAccount(ctx context.Context, q *queries.Queries, org, keyID, description string, roles []string) (string, error) {
	a, err := q.CreateOrganizationServiceAccount(ctx, queries.CreateOrganizationServiceAccountParams{
		OrganizationID: org, Name: "key-" + keyID, Description: description, Roles: roles,
	})
	return a.ID, err
}

// CreateOrganizationKey is not implemented yet (part C5 of sprint 13.2): a key now names the service account whose roles
// it holds.
func (s *server) CreateOrganizationKey(_ context.Context, _ adminapi.CreateOrganizationKeyInput) (*adminapi.OrganizationAPIKeyCreated, error) {
	return nil, ErrNotImplemented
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
