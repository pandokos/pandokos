package store

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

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
