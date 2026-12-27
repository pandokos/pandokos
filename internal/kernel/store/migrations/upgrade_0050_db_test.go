package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
)

// TestUpgrade0050: the four functions of the retention keep their rights, their settings and their results, the call that
// a worker of the schema before makes is the same, and the file rolls from schema 48.
func TestUpgrade0050(t *testing.T) {
	d := dbtest.New(t)
	d.MigrateTo(t, 49)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	names := []string{"platform_retention", "tenant_retention", "deleted_tenant_retention", "organization_retention"}
	var before, after string
	if err := super.QueryRow(ctx, functionFacts, names).Scan(&before); err != nil {
		t.Fatal(err)
	}
	tn := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "up50")
	now := time.Now().UTC()
	for _, back := range []int{40, 30, 0, 36, 0} {
		d.SealedRow(t, tn, now.AddDate(0, -back, 0), "a.row")
	}
	d.MigrateTo(t, 50)
	if err := super.QueryRow(ctx, functionFacts, names).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before == "" || after != before {
		t.Errorf("the functions were\n%s\nand are\n%s", before, after)
	}
	tx, err := d.Connect(t, "worker").Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tn.String()); err != nil {
		t.Fatal(err)
	}
	var usage, rollup, audit int64
	if err := tx.QueryRow(ctx, `SELECT r.usage_rows, r.rollup_rows, r.audit_rows FROM pandokos.tenant_retention(0, 24) r`).Scan(&usage, &rollup, &audit); err != nil || audit != 2 {
		t.Errorf("a pass removes %d rows of the log, %v, want the two before the first one to keep", audit, err)
	}
	lintRolls(t, 50, 48)
}
