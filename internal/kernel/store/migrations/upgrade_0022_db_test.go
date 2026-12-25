package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0022 is the upgrade test of migration 0022 for the rolling rule: on a database at 20 that holds a
// platform key and a tenant with a trusted issuer and a mapping, the migration gives the key an account, mirrors
// the issuer and the mapping into the tenant's organization, declares compatible-from 20, records nothing as
// complete, changes nothing on a second run, and the lint of rule L-24 accepts the file.
func TestUpgrade0022(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 20)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	scalar := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := super.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}

	tn := d.SeedTenantBare(t, "up22-tenant")
	sa := d.SeedServiceAccount(t, tn, "up22-sa")
	issuer := seedTrustedIssuer(t, d, tn, "up22-issuer")
	seedSubjectMapping(t, d, tn, issuer, false, sa, "up22-subject")
	d.SuperExecReplica(t, "a platform key", `INSERT INTO pandokos.platform_key (key_id, description, role, secret_hash)
		VALUES ('pupgradetwentytwo', 'v0.4', 'platform-admin', sha256('x'))`)

	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:22], "v-test")
	if err != nil || len(res.Applied) != 2 || res.Applied[1].Version != 22 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}

	t.Run("the platform key has an account", func(t *testing.T) {
		if got := scalar(`SELECT a.name || ':' || a.roles::text FROM pandokos.platform_key_account l
			JOIN pandokos.platform_service_account a ON a.id = l.service_account_id`); got != "key-pupgradetwentytwo:{platform-admin}" {
			t.Errorf("the account of the key is %q", got)
		}
	})

	t.Run("the issuer and the mapping of the tenant are mirrored in its organization", func(t *testing.T) {
		if got := scalar(`SELECT count(*)::text FROM pandokos.organization_issuer`); got != "1" {
			t.Errorf("%s organization issuers, want 1", got)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.identity_mapping WHERE legacy AND tenant_id = $1::uuid AND subject = 'up22-subject'`, tn.String()); got != "1" {
			t.Errorf("%s mirrored mappings, want 1", got)
		}
		if got := scalar(`SELECT count(*)::text FROM pandokos.trusted_issuer`); got != "1" {
			t.Errorf("%s trusted issuers, the v0.4 row must stay, want 1", got)
		}
	})

	t.Run("nothing is complete and the ledger declares the upgrade as rolling", func(t *testing.T) {
		if got := scalar(`SELECT count(*)::text FROM pandokos.upgrade_completed WHERE schema_version >= 22`); got != "0" {
			t.Errorf("%s completed upgrades, want none", got)
		}
		if got := scalar(`SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 22`); got != "identity:20" {
			t.Errorf("row 22 is %q, want identity:20", got)
		}
	})

	t.Run("a second run changes nothing", func(t *testing.T) {
		res, err := migrate.Apply(ctx, d.Connect(t, "owner"), embeddedMigrations(t)[:22], "v-test")
		if err != nil || len(res.Applied) != 0 {
			t.Fatalf("a second run: %+v %v, want nothing applied", res, err)
		}
	})

	t.Run("the lint accepts the file (L-24)", func(t *testing.T) {
		var earlier []string
		for _, m := range embeddedMigrations(t) {
			if m.Version == 22 {
				if m.CompatibleFrom != 20 {
					t.Errorf("0022 declares compatible-from %d, want 20", m.CompatibleFrom)
				}
				if fs := isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
					t.Errorf("L-24 findings: %+v", fs)
				}
			}
			earlier = append(earlier, m.SQL)
		}
	})
}
