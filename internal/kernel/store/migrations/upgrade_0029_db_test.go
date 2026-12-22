package migrations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0029 is T-1696: migration 0029 replaces the check of the reserved role names without validating it;
// a custom role named connection-user, or with a name of the old list, is refused by the constraint for every
// role that may insert; other names pass; the file declares compatible-from 27 and L-24 has no finding.
func TestUpgrade0029(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 29)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	var validated bool
	if err := super.QueryRow(ctx, `SELECT convalidated FROM pg_catalog.pg_constraint WHERE conname = 'tenant_role_name_not_builtin'`).Scan(&validated); err != nil {
		t.Fatal(err)
	}
	if validated {
		t.Error("the constraint is validated: a row that has the name would fail the upgrade")
	}

	tn := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "up29-tenant")
	insert := func(role, name string) error {
		return pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
			if role != "" {
				if _, err := tx.Exec(ctx, `SET LOCAL ROLE `+role); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, tn.String()); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, `INSERT INTO pandokos.tenant_role (tenant_id, name, description, permissions) VALUES ($1::uuid, $2, '', '{model:invoke}')`, tn.String(), name)
			return err
		})
	}
	// pandokos_admin is the one runtime role with INSERT on the table; "" is the superuser.
	for _, role := range []string{"pandokos_admin", ""} {
		for _, name := range []string{"connection-user", "owner", "tenant-admin", "credential-manager", "usage-viewer", "auditor", "developer",
			"inference", "read-only", "platform-admin", "platform-auditor", "platform-x", "pandokos-x"} {
			var pg *pgconn.PgError
			if err := insert(role, name); !errors.As(err, &pg) || pg.ConstraintName != "tenant_role_name_not_builtin" {
				t.Errorf("%q inserts %s: %v, want the constraint tenant_role_name_not_builtin", role, name, err)
			}
		}
	}
	for _, name := range []string{"connection-users", "caller"} {
		if err := insert("pandokos_admin", name); err != nil {
			t.Errorf("insert %s: %v", name, err)
		}
	}

	var earlier []string
	for _, m := range embeddedMigrations(t) {
		if m.Version == 29 {
			if m.CompatibleFrom != 27 {
				t.Errorf("0029 declares compatible-from %d, want 27", m.CompatibleFrom)
			}
			for _, f := range isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier) {
				t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
			}
		}
		earlier = append(earlier, m.SQL)
	}
}
