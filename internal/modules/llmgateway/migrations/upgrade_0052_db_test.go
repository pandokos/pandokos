package migrations_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestMigration0052: the notifications of the limits roll from schema 48. What they say is in
// TestCeilingChangesAreNotified.
func TestMigration0052(t *testing.T) {
	all, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 52 || all[51].Name != "limit_notifications" || all[51].CompatibleFrom != 48 {
		t.Fatalf("%d migrations; want 0052_limit_notifications, compatible from 48", len(all))
	}
	var earlier []string
	for _, e := range all[:51] {
		earlier = append(earlier, e.SQL)
	}
	for _, f := range isolation.LintRollingMigration(52, all[51].CompatibleFrom, all[51].SQL, earlier) {
		t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
	}
}
