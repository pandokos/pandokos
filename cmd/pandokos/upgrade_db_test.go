package main

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
)

// T-1463 (upgrade) and T-2111 are pandokos upgrade status and upgrade complete: the status names the schema, the
// completed version and the two counts, and nothing about identities or ceilings; complete records once, converts
// nothing and prints unchanged the second time, exit code 0 for both.
func TestUpgradeCommands(t *testing.T) {
	t.Parallel()
	tree := instance.Build(t)
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	schema := strconv.Itoa(len(ms))
	d := dbtest.NewMigrated(t)
	run := func(args ...string) (int, string) {
		code, out, errs := tree.Run(t, d.Env(t), args...)
		return code, out + errs
	}
	code, out := run("upgrade", "status")
	if code != 0 || !strings.Contains(out, "schema version: "+schema) || !strings.Contains(out, "data keys in the installation form") {
		t.Fatalf("status: %d %s", code, out)
	}
	code, out = run("upgrade", "complete")
	if code != 0 || !strings.Contains(out, "completed") || !strings.Contains(out, schema) {
		t.Fatalf("complete: %d %s", code, out)
	}
	code, out = run("upgrade", "complete")
	if code != 0 || !strings.Contains(out, "unchanged") {
		t.Fatalf("second complete: %d %s", code, out)
	}
	code, out = run("upgrade", "status")
	if code != 0 || !strings.Contains(out, "completed upgrade") {
		t.Fatalf("status after: %d %s", code, out)
	}
}

// T-1692: a custom role that has the name of a built-in role added after it, connection-user or
// pseudonymization-user. The migration does not fail on the row; upgrade status names the tenant and the role;
// upgrade complete fails, records nothing and names them;
// the row cannot be updated and can be deleted; after that the upgrade completes.
func TestUpgradeCommandsCollidingRole(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"connection-user", "pseudonymization-user"} {
		t.Run(role, func(t *testing.T) { testCollidingRole(t, role) })
	}
}

func testCollidingRole(t *testing.T, role string) {
	t.Helper()
	t.Parallel()
	tree := instance.Build(t)
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	d := dbtest.New(t)
	d.MigrateTo(t, 27)
	org := dbtest.NewOrganization(t, d)
	collide := d.SeedOrganizationTenant(t, org, "collide")
	other := d.SeedOrganizationTenant(t, org, "harmless")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	super := d.Super(t)
	insert := `INSERT INTO pandokos.tenant_role (tenant_id, name, description, permissions) VALUES ($1::uuid, $2, '', '{model:invoke}')`
	for tid, name := range map[string]string{collide.String(): role, other.String(): role + "s"} {
		if _, err := super.Exec(ctx, insert, tid, name); err != nil {
			t.Fatal(err)
		}
	}
	// 0045 asks that the previous release has recorded its own completion.
	d.MigrateTo(t, 44)
	d.ActivateKEK(t, d.KEKVersion(t))
	d.CompleteUpgrade(t)
	d.MigrateTo(t, len(ms))

	run := func(args ...string) (int, string) {
		code, out, errs := tree.Run(t, d.Env(t), args...)
		return code, out + errs
	}
	listed := "  tenant collide: " + role + "\n"
	code, out := run("upgrade", "status")
	if code != 0 || !strings.Contains(out, "custom roles with the name of a built-in role: 1\n") || !strings.Contains(out, listed) || strings.Contains(out, "harmless") {
		t.Errorf("status: %d\n%s", code, out)
	}
	code, out = run("upgrade", "complete")
	if code != 1 || !strings.Contains(out, listed) || !strings.Contains(out, "error: replace these roles") {
		t.Errorf("complete: %d\n%s", code, out)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.upgrade_completed WHERE schema_version > 44`); n != 0 {
		t.Errorf("a refused completion recorded %d rows", n)
	}
	_, err = super.Exec(ctx, `UPDATE pandokos.tenant_role SET description = 'x' WHERE name = $1`, role)
	if err == nil || !strings.Contains(err.Error(), "tenant_role_name_not_builtin") {
		t.Errorf("an update of the colliding role: %v", err)
	}
	if _, err := super.Exec(ctx, `DELETE FROM pandokos.tenant_role WHERE name = $1`, role); err != nil {
		t.Fatalf("delete: %v", err)
	}
	code, out = run("upgrade", "complete")
	if code != 0 || !strings.Contains(out, "completed") {
		t.Fatalf("complete after the role is gone: %d\n%s", code, out)
	}
	code, out = run("upgrade", "status")
	if code != 0 || !strings.Contains(out, "custom roles with the name of a built-in role: 0\n") {
		t.Errorf("status after: %d\n%s", code, out)
	}
}
