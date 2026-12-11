package repo

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/test/ownership"
)

const (
	ownershipFile = "docs/architecture/ownership.yaml"
	adrIndexFile  = "docs/adr/README.md"
)

// loadOwnership reads the ownership map of the repository once for a test.
func loadOwnership(t *testing.T) *ownership.Map {
	t.Helper()
	m, err := ownership.Load(root(t))
	if err != nil {
		t.Fatalf("%s: %v", ownershipFile, err)
	}
	return m
}

// sortedKeys returns the keys of a set in order, for reports that name every difference.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TestOwnershipMap is T-R125: the ownership map loads, passes the form rules, and names the module
// llm-gateway with the Go package llmgateway.
func TestOwnershipMap(t *testing.T) {
	t.Parallel()
	m := loadOwnership(t)
	for _, err := range m.Check() {
		t.Errorf("%s: %v", ownershipFile, err)
	}
	found := false
	for _, mod := range m.Modules {
		if mod.Name == "llm-gateway" && mod.Package == "llmgateway" {
			found = true
		}
	}
	if !found {
		t.Errorf("%s: the modules do not include llm-gateway with the package llmgateway", ownershipFile)
	}
}

// TestEveryPackageHasOneOwner is T-R126: the packages of internal/ and cmd/ are exactly the packages of
// the map.
func TestEveryPackageHasOneOwner(t *testing.T) {
	t.Parallel()
	m := loadOwnership(t)
	pkgs, err := ownership.GoPackages(root(t))
	if err != nil {
		t.Fatal(err)
	}
	owners := m.PackageOwners()
	found := map[string]bool{}
	for _, p := range pkgs {
		found[p] = true
		if _, ok := owners[p]; !ok {
			t.Errorf("package %s has no owner: add it to %s", p, ownershipFile)
		}
	}
	for _, p := range sortedKeys(owners) {
		if !found[p] {
			t.Errorf("%s lists %s, which is not a package of the tree: remove it", ownershipFile, p)
		}
	}
}

// TestEveryTableHasOneOwner is T-R127: the tables the migrations leave in the schema are exactly the
// tables of the map.
func TestEveryTableHasOneOwner(t *testing.T) {
	t.Parallel()
	m := loadOwnership(t)
	tables, err := ownership.MigrationTables(root(t))
	if err != nil {
		t.Fatal(err)
	}
	owners := m.TableOwners()
	found := map[string]bool{}
	for _, tb := range tables {
		found[tb] = true
	}
	for _, tb := range sortedKeys(found) {
		if _, ok := owners[tb]; !ok {
			t.Errorf("table %s has no owner: add it to %s", tb, ownershipFile)
		}
	}
	for _, tb := range sortedKeys(owners) {
		if !found[tb] {
			t.Errorf("%s lists the table %s, which the migrations do not leave in the schema: remove it", ownershipFile, tb)
		}
	}
}

// TestImportRule is T-R128: the imports of the tree break the rule of ADR 0088 only where the map
// lists a known exception, and every known exception still occurs.
func TestImportRule(t *testing.T) {
	t.Parallel()
	r := root(t)
	m := loadOwnership(t)
	pkgs, err := ownership.GoPackages(r)
	if err != nil {
		t.Fatal(err)
	}
	imports, err := ownership.Imports(r, pkgs)
	if err != nil {
		t.Fatal(err)
	}
	known := map[[2]string]bool{}
	for _, e := range m.Exceptions {
		known[[2]string{e.From, e.To}] = true
	}
	occurs := map[[2]string]bool{}
	for _, v := range ownership.Violations(m.PackageOwners(), imports) {
		key := [2]string{v.From, v.To}
		occurs[key] = true
		if known[key] {
			continue
		}
		via := ""
		if v.Via != "" {
			via = " through " + v.Via
		}
		t.Errorf("%s imports %s%s: %s; not a known exception (ADR 0088, %s)", v.From, v.To, via, v.Rule, ownershipFile)
	}
	var stale []string
	for key := range known {
		if !occurs[key] {
			stale = append(stale, fmt.Sprintf("known exception %s -> %s no longer occurs: remove it from %s", key[0], key[1], ownershipFile))
		}
	}
	sort.Strings(stale)
	for _, s := range stale {
		t.Error(s)
	}
}

// TestKnownExceptionsOnlyShrink is T-R129: the exceptions and the mixed packages of the map are
// subsets of those of sprint 14.1; a later sprint may remove entries, never add one.
func TestKnownExceptionsOnlyShrink(t *testing.T) {
	t.Parallel()
	m := loadOwnership(t)

	// The exceptions and mixed packages of sprint 14.1, as changed by decision D-9 of sprint 14.2; a later sprint may only remove entries (ADR 0088, D-10).
	exceptions := map[[3]string]bool{
		{"internal/kernel/admin", "internal/catalog", "14.3"}:                        true,
		{"internal/kernel/admin", "internal/limits", "14.3"}:                         true,
		{"internal/kernel/admin", "internal/pricing", "14.3"}:                        true,
		{"internal/kernel/admin", "internal/modules/llmgateway/credentials", "14.3"}: true,
	}
	mixed := map[[2]string]bool{
		{"internal/kernel/admin", "14.3"}:         true,
		{"internal/kernel/authz", "14.3"}:         true,
		{"internal/kernel/declare", "14.3"}:       true,
		{"internal/kernel/outbox/schema", "14.3"}: true,
		{"internal/kernel/store/queries", "14.3"}: true,
		{"internal/kernel/tenantexport", "14.3"}:  true,
		{"internal/kernel/tenantmove", "14.3"}:    true,
	}
	for _, e := range m.Exceptions {
		if !exceptions[[3]string{e.From, e.To, e.Until}] {
			t.Errorf("exception %s -> %s (until %s) is not one of sprint 14.1: a new exception needs a decision, not an entry", e.From, e.To, e.Until)
		}
	}
	for _, x := range m.Mixed {
		if !mixed[[2]string{x.Package, x.Until}] {
			t.Errorf("mixed package %s (until %s) is not one of sprint 14.1: a new mixed package needs a decision, not an entry", x.Package, x.Until)
		}
	}
}

// ruleExpectation is what .golangci.yml must hold for one depguard rule of the boundary.
type ruleExpectation struct {
	name  string   // the rule's name
	dir   string   // the directory the rule guards, repository-relative, with a trailing slash
	files []string // the files entries, without the exclusions of known exceptions
	allow []string
	deny  string // the one denied package
}

// TestBoundaryLinterRules is T-R130: .golangci.yml has the depguard rules of ADR 0088, one for the
// kernel and one per module of the map, with the text of the design; the only extra files entries are
// the exclusions of known exceptions whose from package is under the rule's directory.
func TestBoundaryLinterRules(t *testing.T) {
	t.Parallel()
	m, err := ownership.Load(root(t))
	if err != nil {
		t.Errorf("%s: %v", ownershipFile, err)
		m = &ownership.Map{}
	}

	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(read(t, ".golangci.yml")), &cfg); err != nil {
		t.Fatalf(".golangci.yml: %v", err)
	}
	rules, _ := walk(cfg, "linters", "settings", "depguard", "rules").(map[string]any)
	if rules == nil {
		t.Fatal(".golangci.yml has no depguard rules")
	}

	const prefix = ownership.ModulePath + "/internal/modules"
	want := []ruleExpectation{{
		name:  "kernel-never-imports-a-module",
		dir:   "internal/kernel/",
		files: []string{"**/internal/kernel/**", "!$test"},
		deny:  prefix,
	}}
	for _, mod := range m.Modules {
		want = append(want, ruleExpectation{
			name:  mod.Name + "-imports-no-other-module",
			dir:   "internal/modules/" + mod.Package + "/",
			files: []string{"**/internal/modules/" + mod.Package + "/**", "!$test"},
			allow: []string{prefix + "/" + mod.Package},
			deny:  prefix,
		})
	}
	for _, w := range want {
		rule, ok := rules[w.name].(map[string]any)
		if !ok {
			t.Errorf(".golangci.yml has no depguard rule %q (ADR 0088)", w.name)
			continue
		}
		if got := rule["list-mode"]; got != "lax" {
			t.Errorf("rule %s: list-mode = %v, want lax", w.name, got)
		}
		extras := map[string]bool{}
		for _, e := range m.Exceptions {
			if strings.HasPrefix(e.From, w.dir) {
				extras["!**/"+e.From+"/**"] = true
			}
		}
		var files []string
		for _, f := range stringList(rule["files"]) {
			if !extras[f] {
				files = append(files, f)
			}
		}
		if !reflect.DeepEqual(files, w.files) {
			t.Errorf("rule %s: files = %v, want %v (plus the exclusions of known exceptions)", w.name, files, w.files)
		}
		if got := stringList(rule["allow"]); !reflect.DeepEqual(got, w.allow) {
			t.Errorf("rule %s: allow = %v, want %v", w.name, got, w.allow)
		}
		deny, _ := rule["deny"].([]any)
		if len(deny) != 1 {
			t.Errorf("rule %s: %d deny entries, want 1", w.name, len(deny))
			continue
		}
		d, _ := deny[0].(map[string]any)
		if d["pkg"] != w.deny {
			t.Errorf("rule %s: deny pkg = %v, want %s", w.name, d["pkg"], w.deny)
		}
		if desc, _ := d["desc"].(string); !strings.Contains(desc, "ADR 0088") {
			t.Errorf("rule %s: desc %q does not name ADR 0088", w.name, desc)
		}
	}
}

// walk follows keys through nested maps and returns nil where a key is missing.
func walk(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func stringList(v any) []string {
	var out []string
	items, _ := v.([]any)
	for _, it := range items {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

var adrStatus = regexp.MustCompile(`(?m)^- Status: (proposed|accepted)$`)

// TestKernelBoundaryRecord is T-R131: ADR 0088 exists, is in the index and names the decisions, the
// requirements and the documents of the boundary; the documents that point to it do.
func TestKernelBoundaryRecord(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join(root(t), "docs", "adr", "0088-*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("docs/adr/0088-*.md: found %v (error %v), want exactly one file", files, err)
	}
	name := filepath.Base(files[0])
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	adr := string(b)
	if !adrStatus.MatchString(adr) {
		t.Errorf("%s: no status line `- Status: proposed` or `- Status: accepted`", name)
	}
	mentionsAll(t, name, adr,
		"K-1", "K-2", "K-3", "K-4", "K-7", "P-4", "P-7",
		"llm-gateway", "llmgateway", "credential-broker", "credentialbroker", "pseudonymization",
		"ownership.yaml", "kernel-and-modules-high-level-design",
		"KRN-01", "KRN-02", "KRN-03", "KRN-04", "KRN-11")
	mentionsAll(t, adrIndexFile, read(t, adrIndexFile), name)
	mentionsAll(t, "docs/adr/0003-single-binary-with-roles.md", read(t, "docs/adr/0003-single-binary-with-roles.md"), "ADR 0088")
	mentionsAll(t, "docs/architecture/overview.md", read(t, "docs/architecture/overview.md"),
		"ownership.yaml", "internal/kernel/", "internal/modules/")
	mentionsAll(t, "docs/architecture/data-model.md", read(t, "docs/architecture/data-model.md"), "ownership.yaml")
	mentionsAll(t, "CONTRIBUTING.md", read(t, "CONTRIBUTING.md"), "ownership.yaml")
}
