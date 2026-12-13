package store

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

func connectOwner(ctx context.Context, o ConnOptions) (*pgx.Conn, error) {
	cfg, err := connConfig(o, "pandokos-migrate")
	if err != nil {
		return nil, err
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("cannot connect: %w", err)
	}
	return conn, nil
}

func closeConn(ctx context.Context, conn *pgx.Conn) {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = conn.Close(c)
}

// Migrate connects as the owner user of o and applies the pending migrations of ms.
func Migrate(ctx context.Context, o ConnOptions, ms []migrate.Migration, pandokosVersion string) (migrate.Result, error) {
	return MigrateWith(ctx, o, ms, pandokosVersion, migrate.Options{})
}

// MigrateWith is Migrate with the options of migrate.ApplyWith.
func MigrateWith(ctx context.Context, o ConnOptions, ms []migrate.Migration, pandokosVersion string, opts migrate.Options) (migrate.Result, error) {
	conn, err := connectOwner(ctx, o)
	if err != nil {
		return migrate.Result{}, err
	}
	defer closeConn(ctx, conn)
	return migrate.ApplyWith(ctx, conn, ms, pandokosVersion, opts)
}

// MigrationStatus connects as the owner user of o and reports the state of the schema.
func MigrationStatus(ctx context.Context, o ConnOptions, ms []migrate.Migration) (migrate.Status, error) {
	conn, err := connectOwner(ctx, o)
	if err != nil {
		return migrate.Status{}, err
	}
	defer closeConn(ctx, conn)
	return migrate.ReadStatus(ctx, conn, ms)
}

// sqlSetOwnerRole is the statement of migrate.OwnerRole, as the migrator runs it: what the migration functions run as.
const sqlSetOwnerRole = "SET LOCAL ROLE pandokos_owner"

// RecordUpgradeComplete connects as the owner user of o and records that the upgrade to schema version is
// complete, in platform scope, as actor (upgrade_complete, migration 0021). It returns "completed", or
// "unchanged" when the version was already recorded. pandokos migrate calls it when it has created the schema
// from nothing: such an installation has no binary of the previous release to wait for (D-4).
func RecordUpgradeComplete(ctx context.Context, o ConnOptions, version int, actor string) (string, error) {
	if version < 1 || version > math.MaxInt32 {
		return "", fmt.Errorf("record the completed upgrade: invalid schema version %d", version)
	}
	conn, err := connectOwner(ctx, o)
	if err != nil {
		return "", err
	}
	defer closeConn(ctx, conn)
	tx, err := conn.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rctx) // an error after Commit is expected and irrelevant
	}()
	if _, err := tx.Exec(ctx, sqlSetOwnerRole); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, "SELECT pg_catalog.set_config($1, $2, true)", settingScope, scopePlatform); err != nil {
		return "", err
	}
	res, err := queries.New(tx).CompleteUpgrade(ctx, queries.CompleteUpgradeParams{SchemaVersion: int32(version), Actor: actor}) //nolint:gosec // bounded above
	if err != nil {
		return "", fmt.Errorf("record the completed upgrade: %w", err)
	}
	return res, tx.Commit(ctx)
}
