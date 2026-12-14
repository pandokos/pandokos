//go:build sprint131c2

// The test of the commands pandokos upgrade status and upgrade complete (part of T-1463) needs part C2 of
// sprint 13.1, which deletes the build constraint above and adapts the names it chooses.
package main

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
)

// T-1463 (upgrade) is pandokos upgrade status and upgrade complete: the status names the schema, the completed
// version and the counts; complete records once and prints unchanged the second time, exit code 0 for both.
func TestUpgradeCommands(t *testing.T) {
	d := dbtest.NewMigrated(t)
	out, code := runMain(t, d, "upgrade", "status")
	if code != 0 || !strings.Contains(out, "schema") || !strings.Contains(out, "21") {
		t.Fatalf("status: %d %s", code, out)
	}
	out, code = runMain(t, d, "upgrade", "complete")
	if code != 0 || !strings.Contains(out, "completed") {
		t.Fatalf("complete: %d %s", code, out)
	}
	out, code = runMain(t, d, "upgrade", "complete")
	if code != 0 || !strings.Contains(out, "unchanged") {
		t.Fatalf("second complete: %d %s", code, out)
	}
}
