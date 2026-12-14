package admin

import (
	"context"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The keys of an organization (sprint 13.1, section 5.5): the organization lists, issues and revokes its own. A key
// is shown once, when it is issued, and is stored as a hash; no statement here reads the hash.

// organizationKeyOut is the API form of a key's metadata.
func organizationKeyOut(r queries.ListOrganizationKeysRow) adminapi.OrganizationAPIKey {
	return adminapi.OrganizationAPIKey{
		ID: r.ID, KeyID: r.KeyID, Description: r.Description, ServiceAccount: adminapi.NamedRef{ID: r.ServiceAccountID, Name: r.ServiceAccountName}, ExpiresAt: UTCPtr(r.ExpiresAt),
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

// issueOrganizationKey makes a key for an account of the organization and stores its hash; the secret is in the result
// once. The session of q is the organization's, or the platform's for the first administrator.
func issueOrganizationKey(ctx context.Context, q *queries.Queries, org organization.ID, account queries.PandokosOrganizationServiceAccount,
	description string, expires *time.Time) (adminapi.OrganizationAPIKeyCreated, error) {
	key, keyID, hash, err := authn.Generate(authn.KindOrganization)
	if err != nil {
		return adminapi.OrganizationAPIKeyCreated{}, err
	}
	row, err := q.InsertOrganizationKey(ctx, queries.InsertOrganizationKeyParams{
		OrganizationID: org.String(), KeyID: keyID, Description: description, ServiceAccountID: account.ID, SecretHash: hash[:], ExpiresAt: UTCPtr(expires),
	})
	if err != nil {
		return adminapi.OrganizationAPIKeyCreated{}, err
	}
	return adminapi.OrganizationAPIKeyCreated{
		ID: row.ID, KeyID: row.KeyID, Description: row.Description, ServiceAccount: adminapi.NamedRef{ID: account.ID, Name: account.Name},
		ExpiresAt: UTCPtr(row.ExpiresAt), CreatedAt: row.CreatedAt.UTC(), Key: revealOnce(key),
	}, nil
}

// keyCreateDetail is what the audit row of a new key holds: never the secret or its hash.
func keyCreateDetail(account queries.PandokosOrganizationServiceAccount, description string, expires *time.Time) map[string]any {
	detail := map[string]any{"roles": sortedCopy(account.Roles), "description": description, "service_account_id": account.ID}
	if expires != nil {
		detail["expires_at"] = FmtTime(expires)
	}
	return detail
}

// CreateOrganizationKey issues a key for a service account of the organization: the key holds the roles of the
// account. The caller must hold what the account holds.
func (s *server) CreateOrganizationKey(ctx context.Context, in adminapi.CreateOrganizationKeyInput) (*adminapi.OrganizationAPIKeyCreated, error) {
	b := in.Body
	if hasControl(b.Description) {
		return nil, Invalid("description", "must not contain control characters")
	}
	if b.ExpiresAt != nil && !b.ExpiresAt.After(s.now()) {
		return nil, Invalid("expires_at", "must be in the future")
	}
	p := PrincipalOf(ctx)
	var out adminapi.OrganizationAPIKeyCreated
	for attempt := 0; ; attempt++ {
		err := s.db.WithOrganization(ctx, p.OrganizationID, func(ctx context.Context, tx store.Tx) error {
			q := queries.New(tx)
			account, err := organizationAccountByRef(ctx, q, b.ServiceAccount)
			if err != nil {
				return err
			}
			if account.State != "active" {
				return InvalidState("service_account", "is disabled")
			}
			if err := s.guardGrant(ctx, p, organizationRolePermissions(account.Roles)); err != nil {
				return err
			}
			if out, err = issueOrganizationKey(ctx, q, p.OrganizationID, account, b.Description, b.ExpiresAt); err != nil {
				return err
			}
			return audit.RecordOrganization(ctx, tx, p.OrganizationID, organizationEvent(ctx, "organization_key.create", "organization_key", out.KeyID,
				keyCreateDetail(account, b.Description, b.ExpiresAt)))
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
