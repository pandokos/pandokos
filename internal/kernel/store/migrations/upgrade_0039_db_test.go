package migrations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0039 is the upgrade part of T-1928 for the reserved name: a custom role that already has the name
// pseudonymization-user survives migration 0039, no new one is taken, and the file rolls from the previous release.
func TestUpgrade0039(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 38)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	tn := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "up39-tenant")
	insert := func(name string) error {
		_, err := super.Exec(ctx, `INSERT INTO pandokos.tenant_role (tenant_id, name, description, permissions) VALUES ($1::uuid, $2, '', '{model:invoke}')`, tn.String(), name)
		return err
	}
	if err := insert("pseudonymization-user"); err != nil {
		t.Fatalf("the name before the migration: %v", err)
	}
	d.MigrateTo(t, 39)
	var kept int
	if err := super.QueryRow(ctx, `SELECT count(*) FROM pandokos.tenant_role WHERE name = 'pseudonymization-user'`).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("%d roles kept the name, %v", kept, err)
	}
	other := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "up39-other")
	tn = other
	for _, name := range []string{"pseudonymization-user", "connection-user", "owner"} {
		var pg *pgconn.PgError
		if err := insert(name); !errors.As(err, &pg) || pg.ConstraintName != "tenant_role_name_not_builtin" {
			t.Errorf("insert %s: %v, want the constraint tenant_role_name_not_builtin", name, err)
		}
	}

	var earlier []string
	for _, m := range embeddedMigrations(t) {
		if m.Version == 39 {
			if m.CompatibleFrom != 38 {
				t.Errorf("0039 declares compatible-from %d, want 38", m.CompatibleFrom)
			}
			for _, f := range isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier) {
				t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
			}
		}
		earlier = append(earlier, m.SQL)
	}
}
