package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestMoveIsTheOrganizationsPackage is T-R151: the move's package is internal/kernel/move (sprint 13.4 renamed it from
// tenantmove, whose directory holds no Go file now), no Go file imports the old path, and the import rule holds for the
// new one: only cmd/pandokos, the module contract and its probe may import it, and it imports no server package.
func TestMoveIsTheOrganizationsPackage(t *testing.T) {
	if !holdsGoFile(t, "internal/kernel/move") {
		t.Error("internal/kernel/move holds no Go file")
	}
	if holdsGoFile(t, "internal/kernel/tenantmove") {
		t.Error("internal/kernel/tenantmove still holds a Go file")
	}
	serverPackages := []string{`"net/http"`, `"github.com/pandokos/pandokos/internal/server"`, `"github.com/pandokos/pandokos/internal/kernel/admin"`,
		`"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"`, `"github.com/pandokos/pandokos/internal/kernel/adminapi"`}
	for _, rel := range rootGoFiles(t) {
		text := read(t, rel)
		if strings.Contains(text, `"github.com/pandokos/pandokos/internal/kernel/`+`tenantmove"`) {
			t.Errorf("%s imports internal/kernel/tenantmove, which is internal/kernel/move now", rel)
		}
		if strings.HasSuffix(rel, "_test.go") {
			continue
		}
		if strings.HasPrefix(rel, "internal/kernel/move/") {
			for _, p := range serverPackages {
				if strings.Contains(text, p) {
					t.Errorf("%s imports %s: the move is a command line tool, not a server", rel, p)
				}
			}
		}
		if strings.Contains(text, `"github.com/pandokos/pandokos/internal/kernel/move"`) && !strings.HasPrefix(rel, "cmd/pandokos/") && !strings.HasPrefix(rel, "internal/kernel/move/") &&
			!strings.HasPrefix(rel, "internal/kernel/module/") && !strings.HasPrefix(rel, "internal/modules/llmgateway/gwmove/") && rel != brokerTables && rel != pseudonymizationTables && rel != brokerMoveCheck && rel != pseudonymizationMoveCheck && !strings.HasPrefix(rel, "test/probe/") {
			t.Errorf("%s imports internal/kernel/move: only cmd/pandokos and the module contract may", rel)
		}
	}
}

// TestMoveGuides is T-R149: the operations guides name no tenant-move command but the pointer page, which sends to the
// guide of organization-move; the table of what v0.5 deprecates in the upgrade guide and the release notes list the same
// entries.
func TestMoveGuides(t *testing.T) {
	command := regexp.MustCompile("pandokos tenant-move")
	entries, err := os.ReadDir(filepath.Join(root(t), "docs", "operations"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		rel := "docs/operations/" + e.Name()
		if e.IsDir() || !strings.HasSuffix(rel, ".md") {
			continue
		}
		text := read(t, rel)
		if rel == "docs/operations/tenant-move.md" {
			if !strings.Contains(text, "organization-move.md") || strings.Count(text, "\n") > 20 {
				t.Errorf("%s is not a short pointer to organization-move.md", rel)
			}
			continue
		}
		if command.MatchString(text) {
			t.Errorf("%s names the command tenant-move: the guides name organization-move", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(root(t), "docs", "operations", "organization-move.md")); err != nil {
		t.Errorf("no guide of organization-move: %v", err)
	}

	upgrade := read(t, "docs/operations/upgrade.md")
	_, table, ok := strings.Cut(upgrade, "Deprecated in v0.5")
	if !ok {
		t.Fatal("docs/operations/upgrade.md has no \"Deprecated in v0.5\" table")
	}
	notes := read(t, "docs/releases/v0.5.0.md")
	for _, entry := range []string{
		"tenancy.pinned_tenant", "tenant-move", "PlatformKey.role", "tenant:", "group_mappings",
	} {
		if !strings.Contains(table, entry) {
			t.Errorf("the deprecation table of the upgrade guide does not list %s", entry)
		}
		if !strings.Contains(notes, entry) {
			t.Errorf("the release notes do not list %s as deprecated", entry)
		}
	}
	if !strings.Contains(table, "v0.5.0") {
		t.Error("the deprecation table does not say when tenant-move is removed (v0.5.0)")
	}
}

// TestDecisionRecordsOfTheCells is T-R150: ADR 0095 to 0097 exist, are in the index of the records and have a history
// line; ADR 0073, 0083, 0084, 0085, 0090, 0091 and 0094 carry a history line of sprint 13.4.
func TestDecisionRecordsOfTheCells(t *testing.T) {
	index := read(t, "docs/adr/README.md")
	for _, n := range []string{"0095", "0096", "0097"} {
		files, _ := filepath.Glob(filepath.Join(root(t), "docs", "adr", n+"-*.md"))
		if len(files) != 1 {
			t.Errorf("ADR %s: %d files, want one", n, len(files))
			continue
		}
		name := filepath.Base(files[0])
		if !strings.Contains(index, "]("+name+")") {
			t.Errorf("the index of the records does not link %s", name)
		}
		if !regexp.MustCompile(`(?m)^## History\s*$`).MatchString(read(t, "docs/adr/"+name)) {
			t.Errorf("%s has no History section", name)
		}
	}
	history := regexp.MustCompile(`(?m)^## History\s*$`)
	for _, n := range []string{"0073", "0083", "0084", "0085", "0090", "0091", "0094"} {
		files, _ := filepath.Glob(filepath.Join(root(t), "docs", "adr", n+"-*.md"))
		if len(files) != 1 {
			t.Errorf("ADR %s: %d files, want one", n, len(files))
			continue
		}
		doc := read(t, "docs/adr/"+filepath.Base(files[0]))
		loc := history.FindStringIndex(doc)
		if loc == nil || !regexp.MustCompile(`(?m)^- .*sprint 13\.4`).MatchString(doc[loc[0]:]) {
			t.Errorf("ADR %s has no history line that names sprint 13.4", n)
		}
	}
}
