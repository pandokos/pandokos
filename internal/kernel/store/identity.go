package store

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// IdentityConversion is what one pass of ConvertIdentity did: whether the upgrade is complete (before it is, only
// the mirror of the issuers of tenants is kept) and how many issuers of tenants, issuers of the platform and
// users it moved.
type IdentityConversion struct {
	Complete        bool
	TenantIssuers   int
	PlatformIssuers int
	Users           int
	FailedTenants   int // tenants whose conversion raised and was rolled back; the others went on
}

// AdoptPlatformKeys gives every platform key without a service account one of its own, with the role the key
// holds, and returns how many it adopted. A v0.4 instance still issues keys without one, so it runs at the start
// of the administration listener and on every pass of the worker. Platform scope.
func (db *DB) AdoptPlatformKeys(ctx context.Context) (int, error) {
	var n int32
	err := db.Platform(ctx, func(ctx context.Context, tx Tx) error {
		var err error
		n, err = queries.New(tx).AdoptPlatformKeys(ctx)
		return err
	})
	return int(n), err
}

// ConvertIdentity converts what v0.4 holds into identity by level, idempotently: before the upgrade is complete it
// mirrors the issuers of tenants; after, it removes the rows of v0.4, moves the platform issuers that can become an
// organization's and splits the users. Platform scope.
func (db *DB) ConvertIdentity(ctx context.Context) (IdentityConversion, error) {
	var out IdentityConversion
	err := db.Platform(ctx, func(ctx context.Context, tx Tx) error {
		r, err := queries.New(tx).ConvertIdentity(ctx)
		out = IdentityConversion{Complete: r.Complete, TenantIssuers: int(r.TenantIssuers), PlatformIssuers: int(r.PlatformIssuers), Users: int(r.Users), FailedTenants: int(r.FailedTenants)}
		return err
	})
	return out, err
}

// UpgradeCompleted reports whether the operator declared complete an upgrade to the schema version or a later one.
func (db *DB) UpgradeCompleted(ctx context.Context, version int) (bool, error) {
	var done bool
	err := db.Unscoped(ctx, func(ctx context.Context, tx Tx) error {
		completed, err := queries.New(tx).UpgradeCompleted(ctx)
		done = int(completed) >= version
		return err
	})
	return done, err
}

// IdentityComplete reports whether the operator declared the upgrade to schema 22 complete.
func (db *DB) IdentityComplete(ctx context.Context) (bool, error) {
	var done bool
	err := db.Unscoped(ctx, func(ctx context.Context, tx Tx) error {
		var err error
		done, err = queries.New(tx).IdentityComplete(ctx)
		return err
	})
	return done, err
}

// IdentityPending counts, for `pandokos upgrade status`, the issuers of tenants that are mirrored as issuers of
// their organization and the platform-managed local users with memberships that no organization holds yet.
// Platform scope.
func (db *DB) IdentityPending(ctx context.Context) (mirrored, toSplit int, err error) {
	err = db.Platform(ctx, func(ctx context.Context, tx Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM pandokos.organization_issuer WHERE legacy_source IS NOT NULL`).Scan(&mirrored); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT pandokos.identity_split_pending()`).Scan(&toSplit)
	})
	return mirrored, toSplit, err
}

// SplitUsers is the number of users that the split of the people made in an organization.
type SplitUsers struct {
	Organization string
	Users        int
}

// IdentitySplitUsers lists, for `pandokos upgrade complete`, the users that the split made, for each organization by
// name. Platform scope.
func (db *DB) IdentitySplitUsers(ctx context.Context) ([]SplitUsers, error) {
	var out []SplitUsers
	err := db.Platform(ctx, func(ctx context.Context, tx Tx) error {
		rows, err := tx.Query(ctx, `SELECT o.name, count(*)::int FROM pandokos.organization_user ou
			JOIN pandokos.organization o ON o.id = ou.organization_id WHERE ou.split_from IS NOT NULL
			GROUP BY o.name ORDER BY o.name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r SplitUsers
			if err := rows.Scan(&r.Organization, &r.Users); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// OrganizationAdoptFederated makes the users of the platform's provider that are in fact people of the organization its
// users, when the organization has an enabled provider of their issuer, and returns how many. Platform scope.
func (db *DB) OrganizationAdoptFederated(ctx context.Context, org organization.ID) (int, error) {
	var n int32
	err := db.Platform(ctx, func(ctx context.Context, tx Tx) error {
		var err error
		n, err = queries.New(tx).OrganizationSigninAdoptUsers(ctx, org.String())
		return err
	})
	return int(n), err
}
