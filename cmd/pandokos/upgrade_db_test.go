package main

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
)

// T-1463 (upgrade) is pandokos upgrade status and upgrade complete: the status names the schema, the completed
// version and the counts; complete records once and prints unchanged the second time, exit code 0 for both.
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
	if code != 0 || !strings.Contains(out, "schema version: "+schema) || !strings.Contains(out, "tenants without an organization") {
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

// T-1522 (the upgrade commands) is the identity lines of pandokos upgrade status and upgrade complete: status counts what
// is mirrored, what stays legacy, the identities in several tenants, the federated members and the users to split;
// complete converts after the record and prints the result and the list, a user not split because the organization
// holds its username included.
func TestUpgradeCommandsIdentityLines(t *testing.T) {
	t.Parallel()
	tree := instance.Build(t)
	d := dbtest.NewMigrated(t)
	w := d.SeedLegacyWorld(t)
	d.SeedOrganizationUser(t, w.OrgA, w.Split.Username)
	run := func(args ...string) (int, string) {
		code, out, errs := tree.Run(t, d.Env(t), args...)
		return code, out + errs
	}
	code, out := run("upgrade", "status")
	if code != 0 {
		t.Fatalf("status: %d %s", code, out)
	}
	for _, want := range []string{"mirrored issuers", "legacy platform issuers", "identities in several tenants", "federated members", "users to split"} {
		if !strings.Contains(out, want) {
			t.Errorf("status has no line %q:\n%s", want, out)
		}
	}
	code, out = run("upgrade", "complete")
	if code != 0 {
		t.Fatalf("complete: %d %s", code, out)
	}
	for _, want := range []string{"converted", "tenant issuers", "platform issuers", "users split", "several_organizations", "identity_in_several_tenants", "username_taken"} {
		if !strings.Contains(out, want) {
			t.Errorf("complete does not print %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "users split") || !regexp.MustCompile(`(?m)^  organization \S+: \d+ users split$`).MatchString(out) {
		t.Errorf("complete does not list the split users for each organization:\n%s", out)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.trusted_issuer`); n != 0 {
		t.Errorf("%d issuers of v0.4 are left after upgrade complete", n)
	}
	code, out = run("upgrade", "status")
	if code != 0 || !strings.Contains(out, "0 mirrored issuers") {
		t.Errorf("status after: %d\n%s", code, out)
	}
}

// The governance lines of pandokos upgrade status and upgrade complete: mirrored before, a line for the conversion
// at complete, converted after, and the count of ceilings in another currency.
func TestUpgradeCommandsGovernanceLines(t *testing.T) {
	t.Parallel()
	tree := instance.Build(t)
	d := dbtest.NewMigrated(t)
	d.SeedLegacyWorld(t)
	run := func(args ...string) (int, string) {
		code, out, errs := tree.Run(t, d.Env(t), args...)
		return code, out + errs
	}
	code, out := run("upgrade", "status")
	if code != 0 || !strings.Contains(out, "governance: mirrored") || !strings.Contains(out, "cost ceilings in a currency other than") {
		t.Fatalf("status before: %d\n%s", code, out)
	}
	code, out = run("upgrade", "complete")
	if code != 0 || !strings.Contains(out, "governance: ") {
		t.Fatalf("complete: %d\n%s", code, out)
	}
	code, out = run("upgrade", "status")
	if code != 0 || !strings.Contains(out, "governance: converted") {
		t.Fatalf("status after: %d\n%s", code, out)
	}
	code, out = run("upgrade", "complete")
	if code != 0 || !strings.Contains(out, "governance: nothing left to convert") {
		t.Fatalf("second complete: %d\n%s", code, out)
	}
}

// T-1692: a custom role that has the name of a built-in role added after it, connection-user or
// pseudonymization-user. The migration does not fail on the row; upgrade status names the tenant and the role; upgrade complete fails, records nothing and names them;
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
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.upgrade_completed`); n != 0 {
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
