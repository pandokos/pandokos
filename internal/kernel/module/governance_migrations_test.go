package module_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
	"github.com/pandokos/pandokos/test/isolation"
)

// T-1532 is the migrations of governance: the rolling rule (L-24) finds nothing in 0023 and 0025, the versions of the
// merged list are unique and consecutive, and the kernel's 0023 precedes the gateway's files (T-R140 after the
// renumbering of the gateway's migration to 0024).
func TestGovernanceMigrations(t *testing.T) {
	t.Parallel()
	all, err := module.Migrations([]module.Module{llmgateway.New(llmgateway.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]string{}
	var earlier []string
	kernel23, gateway24 := -1, -1
	for i, m := range all {
		if other, dup := seen[m.Version]; dup {
			t.Errorf("version %d is %s and %s", m.Version, other, m.Name)
		}
		seen[m.Version] = m.Name
		if m.Version != i+1 {
			t.Errorf("the list has version %d at place %d", m.Version, i+1)
		}
		switch m.Version {
		case 23:
			kernel23 = i
			if m.Name != "organization_events" {
				t.Errorf("0023 is %s, want organization_events", m.Name)
			}
		case 24:
			gateway24 = i
			if m.Name != "limit_identity" {
				t.Errorf("0024 is %s, want limit_identity", m.Name)
			}
		case 25:
			if m.Name != "governance" {
				t.Errorf("0025 is %s, want governance", m.Name)
			}
		}
		if m.Version == 23 || m.Version == 25 {
			if m.CompatibleFrom != 20 {
				t.Errorf("%04d declares compatible-from %d, want 20", m.Version, m.CompatibleFrom)
			}
			if fs := isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
				t.Errorf("L-24 findings on %04d: %+v", m.Version, fs)
			}
		}
		earlier = append(earlier, m.SQL)
	}
	if kernel23 < 0 || gateway24 < 0 || kernel23 > gateway24 {
		t.Errorf("0023 is at %d and the gateway's 0024 at %d: the kernel's file must come first", kernel23, gateway24)
	}
}
