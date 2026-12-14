package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// platformKeyOut is the API form of a key's metadata with the service account whose roles it acts with. A key that
// no account has adopted yet (issued by an instance of v0.4) names none.
func platformKeyOut(ctx context.Context, q *queries.Queries, r pkRow) (adminapi.PlatformKey, error) {
	out := r.out()
	a, err := q.GetPlatformKeyAccount(ctx, r.KeyID)
	if IsNoRowsErr(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.ServiceAccount = &adminapi.NamedRef{ID: a.ServiceAccountID, Name: a.ServiceAccountName}
	return out, nil
}

// platformKeyRole is the role a platform key row holds for an instance of v0.4: the role with the most permissions
// (the administrator's, when the account holds it), the first of them on a tie (the trigger of the database keeps it
// so afterwards).
func platformKeyRole(roles []string) string {
	best, most := roles[0], -1
	for _, r := range roles {
		if def, ok := authz.RoleByName(r); ok && len(def.Permissions) > most {
			best, most = r, len(def.Permissions)
		}
	}
	return best
}

// ListPlatformKeys lists platform keys.
func (s *server) ListPlatformKeys(ctx context.Context, in adminapi.ListPlatformKeysInput) (*adminapi.PlatformKeyList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	out := &adminapi.PlatformKeyList{Items: []adminapi.PlatformKey{}}
	err = s.InPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		rows, err := q.ListPlatformKeys(ctx, queries.ListPlatformKeysParams{State: string(in.State), After: after, Sort: sortBy, AfterID: AfterID(after, id), PageSize: ask})
		if err != nil {
			return err
		}
		for i, r := range rows {
			if i == limit {
				out.NextCursor = EncodeCursor(sortBy, "", rows[limit-1].ID)
				break
			}
			o, err := platformKeyOut(ctx, q, pkRow{r.KeyID, r.Description, r.Role, r.Bootstrap, r.ExpiresAt, r.RevokedAt, r.CreatedAt, r.State})
			if err != nil {
				return err
			}
			out.Items = append(out.Items, o)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetPlatformKey reads the metadata of a platform key.
func (s *server) GetPlatformKey(ctx context.Context, in adminapi.GetPlatformKeyInput) (*adminapi.PlatformKey, error) {
	var out adminapi.PlatformKey
	err := s.InPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		row, err := q.GetPlatformKey(ctx, in.Key)
		if err != nil {
			return err
		}
		out, err = platformKeyOut(ctx, q, pkRow{row.KeyID, row.Description, row.Role, row.Bootstrap, row.ExpiresAt, row.RevokedAt, row.CreatedAt, row.State})
		return err
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CreatePlatformKey issues a key for a service account of the platform. Without an account the key brings its own,
// key-<key id>, with a platform role (default platform-admin): what a client of v0.4 expects.
func (s *server) CreatePlatformKey(ctx context.Context, in adminapi.CreatePlatformKeyInput) (*adminapi.PlatformKeyCreated, error) {
	b := in.Body
	if b.ExpiresAt != nil && !b.ExpiresAt.After(s.now()) {
		return nil, Invalid("expires_at", "must be in the future")
	}
	var ownRoles []string
	if b.ServiceAccount == "" {
		role := b.Role
		if role == "" {
			role = authz.RolePlatformAdmin
		}
		var err error
		if ownRoles, err = accountRoles([]string{role}); err != nil {
			return nil, Invalid("role", "must name a platform role")
		}
	}
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	var out adminapi.PlatformKeyCreated
	for attempt := 0; ; attempt++ {
		key, keyID, hash, gerr := authn.Generate(authn.KindPlatform)
		if gerr != nil {
			return nil, gerr
		}
		err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
			var acct queries.PandokosPlatformServiceAccount
			created := false
			if b.ServiceAccount != "" {
				var err error
				if acct, err = platformAccountByRef(ctx, q, b.ServiceAccount); IsNoRowsErr(err) {
					return Invalid("service_account", "must name a service account of the platform")
				} else if err != nil {
					return err
				}
				if err := s.guardGrant(ctx, p, platformRolePermissions(acct.Roles)); err != nil {
					return err
				}
			} else {
				if err := s.guardGrant(ctx, p, platformRolePermissions(ownRoles)); err != nil {
					return err
				}
				var err error
				if acct, err = q.CreatePlatformServiceAccount(ctx, queries.CreatePlatformServiceAccountParams{Name: "key-" + keyID, Description: b.Description, Roles: ownRoles}); err != nil {
					return err
				}
				created = true
			}
			row, err := q.CreatePlatformKey(ctx, queries.CreatePlatformKeyParams{
				KeyID: keyID, Description: b.Description, Role: platformKeyRole(acct.Roles), SecretHash: hash[:], ExpiresAt: UTCPtr(b.ExpiresAt),
			})
			if err != nil {
				return err
			}
			if err := q.CreatePlatformKeyAccount(ctx, queries.CreatePlatformKeyAccountParams{KeyID: row.ID, ServiceAccountID: acct.ID}); err != nil {
				return err
			}
			// The trigger of the link sets the role the row holds for v0.4: read it again.
			cur, err := q.GetPlatformKey(ctx, keyID)
			if err != nil {
				return err
			}
			o, err := platformKeyOut(ctx, q, pkRow{cur.KeyID, cur.Description, cur.Role, cur.Bootstrap, cur.ExpiresAt, cur.RevokedAt, cur.CreatedAt, cur.State})
			if err != nil {
				return err
			}
			out = adminapi.PlatformKeyCreated{Key: o, Secret: revealOnce(key)}
			if created {
				if err := audit.RecordPlatform(ctx, tx, PlatformEvent(ctx, "platform_service_account.create", "platform_service_account", acct.ID,
					map[string]any{"name": acct.Name, "roles": sortedCopy(acct.Roles), "key_id": keyID})); err != nil {
					return err
				}
			}
			detail := map[string]any{"description": row.Description, "service_account": acct.ID}
			if row.ExpiresAt != nil {
				detail["expires_at"] = FmtTime(row.ExpiresAt)
			}
			return audit.RecordPlatform(ctx, tx, audit.Event{Actor: audit.ActorOf(p), Action: "platform_key.create", ResourceType: "platform_key",
				ResourceID: keyID, Outcome: "success", RequestID: st.id, Detail: detail})
		})
		if kind, name, ok := store.ConstraintViolation(err); ok && kind == "unique" && name == "platform_key_key_id_key" && attempt == 0 {
			continue
		}
		if err != nil {
			return nil, mapPlatformAccountError(err)
		}
		return &out, nil
	}
}

// RevokePlatformKey revokes a platform key; revoking a revoked key changes nothing.
func (s *server) RevokePlatformKey(ctx context.Context, in adminapi.RevokePlatformKeyInput) (*adminapi.PlatformKey, error) {
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	var out adminapi.PlatformKey
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		n, err := q.RevokePlatformKey(ctx, in.Key)
		if err != nil {
			return err
		}
		row, err := q.GetPlatformKey(ctx, in.Key)
		if IsNoRowsErr(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if out, err = platformKeyOut(ctx, q, pkRow{row.KeyID, row.Description, row.Role, row.Bootstrap, row.ExpiresAt, row.RevokedAt, row.CreatedAt, row.State}); err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		return audit.RecordPlatform(ctx, tx, audit.Event{Actor: audit.ActorOf(p), Action: "platform_key.revoke", ResourceType: "platform_key",
			ResourceID: in.Key, Outcome: "success", RequestID: st.id, Reason: in.Body.Reason, Detail: map[string]any{"bootstrap": row.Bootstrap}})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
