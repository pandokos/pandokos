package repo

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// removedNames are the tables, columns, keys and members that v1.0.0 removes.
var removedNames = []string{
	"trusted_issuer", "platform_issuer_tenant", "platform_limit_rule", "governance_state", "pinned_tenant",
	"tenant_claim", "legacy_source", "ordinary_words", "model_digest",
}

// keptRefusals are the places that name a removed key or member to refuse it and say what to use.
var keptRefusals = map[string][]string{
	"internal/config/removed.go":                 {"pinned_tenant", "model_digest"},
	"deploy/helm/pandokos/templates/_config.tpl": {"pinned_tenant"},
	"internal/kernel/declare/declare.go":         {"tenant_claim"},
	"internal/kernel/declare/kernel_sections.go": {"tenant_claim"},
}

// keptColumns are the places that name a column which is no longer a member of a policy and stays in the schema,
// with its rows, until a migration drops it: the move of an organization copies it, and the rights on it are listed.
var keptColumns = map[string][]string{
	"internal/modules/pseudonymization/lifecycle.go":          {"ordinary_words"},
	"internal/modules/pseudonymization/psstore/movecheck.go":  {"ordinary_words"},
	"internal/modules/pseudonymization/queries/policy.sql.go": {"ordinary_words"},
	"test/isolation/spec.go":                                  {"ordinary_words"},
}

// readsAsProduct tells whether a tracked file describes or is the product as it is: Go code that is not a test,
// query files, the OpenAPI documents, the chart and the living documents. Migrations, the record of decisions and
// of history, the release pages and the planning tree are not.
func readsAsProduct(f string) bool {
	switch {
	case f == "test/dbtest/upgrade.go": // support of the tests of old migrations
		return false
	case strings.HasPrefix(f, "docs/history/"), strings.HasPrefix(f, "docs/adr/"), strings.HasPrefix(f, "docs/releases/"),
		strings.HasPrefix(f, "planning/"):
		return false
	case strings.HasSuffix(f, ".go"):
		return !strings.HasSuffix(f, "_test.go")
	case strings.HasSuffix(f, ".sql"):
		return strings.Contains(f, "/queries/")
	case strings.HasPrefix(f, "api/openapi/"), strings.HasPrefix(f, "deploy/helm/"):
		return true
	}
	return strings.HasSuffix(f, ".md")
}

// withoutSection returns the document without the section under the heading that holds title, and the section.
func withoutSection(doc, title string) (rest, section string) {
	var out, in []string
	level := 0
	for _, line := range strings.Split(doc, "\n") {
		hashes := len(line) - len(strings.TrimLeft(line, "#"))
		switch {
		case level == 0 && hashes > 0 && strings.Contains(line, title):
			level = hashes
		case level > 0 && hashes > 0 && hashes <= level:
			level = 0
		}
		if level > 0 {
			in = append(in, line)
			out = append(out, "")
		} else {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n"), strings.Join(in, "\n")
}

// TestNothingNamesWhatWasRemoved is T-R194.
func TestNothingNamesWhatWasRemoved(t *testing.T) {
	var found []string
	for _, f := range tracked(t) {
		if !readsAsProduct(f) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root(t), f))
		if os.IsNotExist(err) {
			continue // removed in the working tree
		}
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if f == "docs/operations/upgrade.md" {
			text, _ = withoutSection(text, "Removed in v1.0.0")
		}
		for _, name := range slices.Concat(keptRefusals[f], keptColumns[f]) {
			text = strings.ReplaceAll(text, name, "")
		}
		var names []string
		for _, name := range removedNames {
			if strings.Contains(text, name) {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			found = append(found, f+" ("+strings.Join(names, ", ")+")")
		}
	}
	if len(found) > 0 {
		t.Errorf("%d files name what v1.0.0 removes:\n%s", len(found), strings.Join(found, "\n"))
	}
}

var (
	reUpgradeTest = regexp.MustCompile(`^upgrade_(\d{4})_db_test\.go$`)
	reCallsBare   = regexp.MustCompile(`\.SeedTenantBare\(`)
	reMigrateTo   = regexp.MustCompile(`\.MigrateTo\(\w+, (.*)\)`)
)

// migratesBelow45 says that the file stops the schema at a version, and that every version it names to MigrateTo is
// a number below 45.
func migratesBelow45(source string) bool {
	calls := reMigrateTo.FindAllStringSubmatch(source, -1)
	for _, c := range calls {
		if v, err := strconv.Atoi(c[1]); err != nil || v >= 45 {
			return false
		}
	}
	return len(calls) > 0
}

// TestTheRemovalRecord is T-R195: only tests of migrations below 45 seed a tenant without an organization; the
// upgrade guide says what to do before v1.0.0 and what was removed; ADR 0108 exists and ADR 0088 names it in its
// history.
func TestTheRemovalRecord(t *testing.T) {
	t.Run("SeedTenantBare", func(t *testing.T) {
		for _, f := range tracked(t) {
			if !strings.HasSuffix(f, ".go") || f == "test/dbtest/upgrade.go" || f == "test/repo/removal_test.go" {
				continue
			}
			b, err := os.ReadFile(filepath.Join(root(t), f))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reCallsBare.Match(b) {
				continue
			}
			// A test of a migration below 45 is named after its version, or stops the schema at older ones only.
			g := reUpgradeTest.FindStringSubmatch(path.Base(f))
			below := strings.HasSuffix(f, "_test.go") && migratesBelow45(string(b))
			if g != nil {
				v, err := strconv.Atoi(g[1])
				if err != nil {
					t.Fatal(err)
				}
				below = v < 45
			}
			if !below {
				t.Errorf("%s calls SeedTenantBare and is not a test of a migration below 45", f)
			}
		}
	})

	t.Run("the upgrade guide", func(t *testing.T) {
		guide := read(t, "docs/operations/upgrade.md")
		_, before := withoutSection(guide, "Before v1.0.0")
		if before == "" {
			t.Errorf("the upgrade guide has no section Before v1.0.0")
		}
		// The eight items, by the words of the line that the refusal of the migration prints for each.
		for _, item := range []string{
			"the upgrade to v0.7 is not complete", "has no organization", "lists N tenants", "subject S of issuer",
			"is not converted", "is a member of a tenant", "rows of v0.4 issuers and mappings", "still mirror an issuer of v0.4",
		} {
			if before != "" && !strings.Contains(before, item) {
				t.Errorf("Before v1.0.0 does not say %q", item)
			}
		}
		if _, removed := withoutSection(guide, "Removed in v1.0.0"); removed == "" {
			t.Errorf("the upgrade guide has no section Removed in v1.0.0")
		}
	})

	t.Run("the decision records", func(t *testing.T) {
		if found, err := filepath.Glob(filepath.Join(root(t), "docs/adr/0108-*.md")); err != nil || len(found) != 1 {
			t.Errorf("ADR 0108: %d files (%v)", len(found), err)
		}
		_, history := withoutSection(read(t, "docs/adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md"), "History")
		if !strings.Contains(history, "0108") {
			t.Errorf("the history of ADR 0088 does not name ADR 0108")
		}
	})
}
