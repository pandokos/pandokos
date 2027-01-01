package main

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
)

// TestMigrateStopsOnDataOf0x is T-2823: what migrate prints when the database holds pseudonymization data of 0.x,
// with nothing of 0057 applied.
func TestMigrateStopsOnDataOf0x(t *testing.T) {
	t.Parallel()
	tree := instance.Build(t)
	d := dbtest.New(t)
	d.MigrateTo(t, 56)
	id := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "holds-a-policy")
	if _, err := d.Super(t).Exec(t.Context(), `INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, kinds)
		VALUES ($1::uuid, 'standard', '{name}')`, id.String()); err != nil {
		t.Fatal(err)
	}
	before := ledgerRows(t, d)
	code, out, errs := tree.Run(t, d.Env(t), "migrate")
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s%s", code, out, errs)
	}
	if got := ledgerRows(t, d); got != before {
		t.Errorf("the ledger has %d rows, want %d: nothing is applied", got, before)
	}
	for _, want := range []string{
		"v1.0.0 does not read the pseudonymization data of release 0.x: 1 tenant(s) hold some",
		"\n  tenant holds-a-policy (" + id.String() + "): 1 policies, 0 stored values\nhint: This step changed nothing",
	} {
		if !strings.Contains(errs, want) {
			t.Errorf("migrate does not print %q:\n%s", want, errs)
		}
	}
	if strings.Contains(errs, "standard") {
		t.Errorf("the stop names a policy:\n%s", errs)
	}
}
