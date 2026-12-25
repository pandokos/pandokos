package e2e

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
)

// migrateThroughPreviousRelease upgrades a database of an early release with the binary of this tree. The first run
// applies what still rolls and stops before 0045, which asks for the completion that the previous release records;
// that completion is recorded as its `pandokos upgrade complete` does, and the second run applies the rest. It returns
// what the two runs printed.
func migrateThroughPreviousRelease(t *testing.T, d *dbtest.Database) string {
	t.Helper()
	code, first, errs := runBinary(t, d.Env(t), "migrate")
	if code != 1 || !strings.Contains(errs, "this installation is not ready for v1.0.0") {
		t.Fatalf("migrate without the completion of the previous release: exit %d\nstdout: %s\nstderr: %s", code, first, errs)
	}
	d.CompleteUpgrade(t)
	code, second, errs := runBinary(t, d.Env(t), "migrate")
	if code != 0 {
		t.Fatalf("migrate: exit %d\nstdout: %s\nstderr: %s", code, second, errs)
	}
	return first + second
}
