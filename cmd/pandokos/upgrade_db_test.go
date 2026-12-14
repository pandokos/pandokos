package main

import (
	"strconv"
	"strings"
	"testing"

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
