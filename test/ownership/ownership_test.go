package ownership

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestViolations is T-1369: the rule of ADR 0088 on synthetic owners and imports, each case of the
// table of the design once, with the shell transparent, and the result sorted.
func TestViolations(t *testing.T) {
	t.Parallel()
	owners := map[string]string{
		"internal/k":                         "kernel",
		"internal/k2":                        "kernel",
		"internal/k3":                        "kernel",
		"internal/k4":                        "kernel",
		"internal/k5":                        "kernel",
		"internal/kernel/internal/x":         "kernel", // marked internal
		"internal/kernel/vault/internal/kek": "kernel", // marked internal
		"internal/kernel/vault":              "kernel", // public
		"internal/m":                         "llm-gateway",
		"internal/m2":                        "llm-gateway",
		"internal/o":                         "credential-broker",
		"internal/s1":                        "shell",
		"internal/s2":                        "shell",
		"internal/s3":                        "shell",
		"internal/s4":                        "shell",
	}
	imports := map[string][]string{
		// kernel -> a module
		"internal/k": {"internal/m"},
		// kernel -> shell -> shell -> module: Via is the first shell package
		"internal/k2": {"internal/s1"},
		// kernel -> the second shell package -> module
		"internal/k3": {"internal/s2"},
		// the direct import wins over the one through the shell, whatever the order
		"internal/k4": {"internal/s1", "internal/m"},
		// kernel -> shell that reaches only the kernel: allowed
		"internal/k5": {"internal/s3"},
		"internal/s1": {"internal/s2"},
		"internal/s2": {"internal/m"},
		"internal/s3": {"internal/k"},
		// a module -> another module, two kernel packages marked internal, a public kernel
		// package, the kernel's other public package, its own package, a shell package that
		// leads back to itself: only the first three are reported
		"internal/m": {
			"internal/o",
			"internal/kernel/internal/x",
			"internal/kernel/vault/internal/kek",
			"internal/kernel/vault",
			"internal/k",
			"internal/m2",
			"internal/s1",
		},
		"internal/m2": {"internal/s1"},
		// a package with no owner is skipped
		"internal/orphan": {"internal/m", "internal/o"},
		// a shell package imports anything
		"internal/s4": {"internal/m", "internal/k", "internal/o"},
	}

	const (
		ruleKernel = "kernel imports a module"
		ruleModule = "module imports another module"
		ruleMarked = "module imports a kernel package marked internal"
	)
	want := []Violation{
		{From: "internal/k", To: "internal/m", Rule: ruleKernel},
		{From: "internal/k2", To: "internal/m", Via: "internal/s1", Rule: ruleKernel},
		{From: "internal/k3", To: "internal/m", Via: "internal/s2", Rule: ruleKernel},
		{From: "internal/k4", To: "internal/m", Rule: ruleKernel},
		{From: "internal/m", To: "internal/kernel/internal/x", Rule: ruleMarked},
		{From: "internal/m", To: "internal/kernel/vault/internal/kek", Rule: ruleMarked},
		{From: "internal/m", To: "internal/o", Rule: ruleModule},
	}
	got := Violations(owners, imports)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Violations:\n got  %+v\n want %+v", got, want)
	}
}

// validMap is the smallest map that Check accepts, one of each kind of entry.
func validMap() *Map {
	return &Map{
		Modules: []Module{{Name: "llm-gateway", Package: "llmgateway"}},
		Packages: map[string][]string{
			"kernel":      {"internal/a", "internal/b"},
			"llm-gateway": {"internal/m"},
			"shell":       {"cmd/x"},
		},
		Tables: map[string][]string{
			"kernel":      {"t_a", "t_b"},
			"llm-gateway": {"t_m"},
		},
	}
}

// withEntries adds one mixed entry and one exception, as the map had them in sprints 14.1 to 14.3. Since
// sprint 14.3 validUntil accepts no sprint, so Check refuses both.
func withEntries(m *Map) {
	m.Mixed = []Mixed{{Package: "internal/a", Until: "14.3", Holds: "the handlers of the module"}}
	m.Exceptions = []Exception{
		{From: "internal/a", To: "internal/m", Until: "14.3", Reason: "the handlers call the module"},
	}
}

const validYAML = `modules:
  - name: llm-gateway
    package: llmgateway
packages:
  kernel:
    - internal/a
    - internal/b
  llm-gateway:
    - internal/m
  shell:
    - cmd/x
tables:
  kernel:
    - t_a
    - t_b
  llm-gateway:
    - t_m
`

// writeMap writes content as docs/architecture/ownership.yaml of a temporary root and returns the root.
func writeMap(t *testing.T, content string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "docs", "architecture")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ownership.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestCheck is T-1370: the form rules of the map. A minimal valid map has no error; each variant
// breaks one rule and the error names the offending entry. Decoding is strict.
func TestCheck(t *testing.T) {
	t.Parallel()

	t.Run("valid", func(t *testing.T) {
		t.Parallel()
		for _, err := range validMap().Check() {
			t.Errorf("valid map: %v", err)
		}
	})

	t.Run("load", func(t *testing.T) {
		t.Parallel()
		m, err := Load(writeMap(t, validYAML))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if !reflect.DeepEqual(m, validMap()) {
			t.Errorf("Load:\n got  %+v\n want %+v", m, validMap())
		}
	})

	t.Run("unknown member", func(t *testing.T) {
		t.Parallel()
		_, err := Load(writeMap(t, validYAML+"bogus: 1\n"))
		if err == nil || !strings.Contains(err.Error(), "bogus") {
			t.Errorf("Load with an unknown member: error %v, want one naming it", err)
		}
	})

	t.Run("missing file", func(t *testing.T) {
		t.Parallel()
		if _, err := Load(t.TempDir()); err == nil {
			t.Error("Load of a root without the map: no error")
		}
	})

	// want lists the acceptable names of the offending entry: the error must contain one of them.
	cases := []struct {
		name   string
		mutate func(m *Map)
		want   []string
	}{
		{"bad module name", func(m *Map) {
			m.Modules = append(m.Modules, Module{Name: "bad_name", Package: "bad_name"})
		}, []string{"kebab case"}},
		{"package is not the name without hyphens", func(m *Map) {
			m.Modules = append(m.Modules, Module{Name: "cred-broker", Package: "broker"})
		}, []string{`module "cred-broker": package is "broker"`}},
		{"duplicate module name", func(m *Map) {
			m.Modules = append(m.Modules, Module{Name: "llm-gateway", Package: "llmgateway"})
		}, []string{`module name "llm-gateway" appears twice`}},
		{"duplicate module package", func(m *Map) {
			m.Modules = append(m.Modules, Module{Name: "llmgateway", Package: "llmgateway"})
		}, []string{`module package "llmgateway" appears twice`}},
		{"unknown owner of a package", func(m *Map) {
			m.Packages["ghost"] = []string{"internal/z"}
		}, []string{"ghost"}},
		{"unknown owner of a table", func(m *Map) {
			m.Tables["ghost"] = []string{"t_z"}
		}, []string{"ghost"}},
		{"the shell owns a table", func(m *Map) {
			m.Tables["shell"] = []string{"t_z"}
		}, []string{"shell", "t_z"}},
		{"unsorted list of packages", func(m *Map) {
			m.Packages["kernel"] = []string{"internal/b", "internal/a"}
		}, []string{"kernel", "internal/a", "internal/b"}},
		{"unsorted list of tables", func(m *Map) {
			m.Tables["kernel"] = []string{"t_b", "t_a"}
		}, []string{"kernel", "t_a", "t_b"}},
		{"duplicate in a list of packages", func(m *Map) {
			m.Packages["kernel"] = []string{"internal/a", "internal/a", "internal/b"}
		}, []string{"internal/a"}},
		{"duplicate in a list of tables", func(m *Map) {
			m.Tables["kernel"] = []string{"t_a", "t_a", "t_b"}
		}, []string{"t_a"}},
		{"a package under two owners", func(m *Map) {
			m.Packages["llm-gateway"] = []string{"internal/a", "internal/m"}
		}, []string{"internal/a"}},
		{"a table under two owners", func(m *Map) {
			m.Tables["llm-gateway"] = []string{"t_a", "t_m"}
		}, []string{"t_a"}},
		{"a path outside internal and cmd", func(m *Map) {
			m.Packages["kernel"] = []string{"internal/a", "internal/b", "pkg/zzz"}
		}, []string{"pkg/zzz"}},
		{"a bad table name", func(m *Map) {
			m.Tables["kernel"] = []string{"1bad", "t_a", "t_b"}
		}, []string{"1bad"}},
		{"a mixed entry of sprint 14.3", func(m *Map) {
			withEntries(m)
		}, []string{"internal/a", "amendment of ADR 0088"}},
		{"an exception of sprint 14.3", func(m *Map) {
			withEntries(m)
		}, []string{"internal/m", "amendment of ADR 0088"}},
		{"a mixed entry names an unknown package", func(m *Map) {
			withEntries(m)
			m.Mixed = append(m.Mixed, Mixed{Package: "internal/ghost", Until: "14.3", Holds: "x"})
		}, []string{"internal/ghost"}},
		{"an exception names an unknown package as from", func(m *Map) {
			withEntries(m)
			m.Exceptions[0].From = "internal/ghost"
		}, []string{"internal/ghost"}},
		{"an exception names an unknown package as to", func(m *Map) {
			withEntries(m)
			m.Exceptions[0].To = "internal/ghost"
		}, []string{"internal/ghost"}},
		{"until of a mixed entry", func(m *Map) {
			withEntries(m)
			m.Mixed[0].Until = "14.4"
		}, []string{"14.4"}},
		{"until of an exception", func(m *Map) {
			withEntries(m)
			m.Exceptions[0].Until = "15.1"
		}, []string{"15.1"}},
		{"empty holds", func(m *Map) {
			withEntries(m)
			m.Mixed[0].Holds = ""
		}, []string{"internal/a", "holds"}},
		{"empty reason", func(m *Map) {
			withEntries(m)
			m.Exceptions[0].Reason = ""
		}, []string{"internal/a", "internal/m", "reason"}},
		{"an exception from a shell package", func(m *Map) {
			withEntries(m)
			m.Exceptions[0].From = "cmd/x"
		}, []string{"cmd/x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := validMap()
			tc.mutate(m)
			errs := m.Check()
			if len(errs) == 0 {
				t.Fatal("Check found no error")
			}
			if tc.name == "bad module name" || tc.name == "package is not the name without hyphens" || tc.name == "duplicate module package" {
				if len(errs) != 1 {
					t.Fatalf("Check: %d errors, want exactly one: %v", len(errs), errs)
				}
			}
			for _, err := range errs {
				for _, w := range tc.want {
					if strings.Contains(err.Error(), w) {
						return
					}
				}
			}
			t.Errorf("no error names %q: %v", tc.want, errs)
		})
	}
}

// TestMigrationTables is T-1371: the tables the migrations leave in the schema, read from a
// temporary tree of migration files.
func TestMigrationTables(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := filepath.Join(root, "internal", "kernel", "store", "migrations", "sql")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"0001_a.sql": `
CREATE TABLE pandokos.alpha (id int);
create table if not exists pandokos.beta (id int);
Create Table If Not Exists pandokos.gamma (id int);
CREATE TABLE pandokos.doomed (id int);
CREATE TABLE PANDOKOS.UpperCase (id int);
CREATE TABLE pandokos.phoenix (id int);
CREATE TABLE pandokos.usage_parent (id int) PARTITION BY RANGE (id);
CREATE TABLE pandokos.usage_part PARTITION OF pandokos.usage_parent DEFAULT;
CREATE TABLE other.elsewhere (id int);
-- CREATE TABLE pandokos.commented (id int);
SELECT 1; -- CREATE TABLE pandokos.trailing (id int);
DO $$ BEGIN
  EXECUTE format('CREATE TABLE IF NOT EXISTS pandokos.%I PARTITION OF pandokos.usage_parent', 'usage_part_y2026m12');
END $$;
`,
		"0002_b.sql": `
DROP TABLE pandokos.doomed;
DROP TABLE IF EXISTS pandokos.beta;
DROP TABLE IF EXISTS pandokos.never_existed;
DROP TABLE pandokos.phoenix;
CREATE TABLE pandokos.phoenix (id int);
`,
		"README.txt": `CREATE TABLE pandokos.not_sql (id int);`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := MigrationTables(root)
	if err != nil {
		t.Fatalf("MigrationTables: %v", err)
	}
	sort.Strings(got)
	want := []string{"alpha", "gamma", "phoenix", "uppercase", "usage_parent", "usage_part"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("MigrationTables = %v, want %v", got, want)
	}
}

// TestMigrationTablesOfAModule is part of T-1371: a table created in a module's directory of migrations is read
// with the kernel's, after them, and MigrationFiles tells the owners apart.
func TestMigrationTablesOfAModule(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(dir, name, sql string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(dir), name), []byte(sql), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("internal/kernel/store/migrations/sql", "0001_a.sql", "CREATE TABLE pandokos.alpha (id int);\nCREATE TABLE pandokos.beta (id int);")
	write("internal/modules/probe/migrations/sql", "0002_b.sql", "CREATE TABLE pandokos.gamma (id int);\nDROP TABLE pandokos.beta;")
	write("internal/modules/probe/migrations/sql", "README.md", "CREATE TABLE pandokos.not_sql (id int);")
	write("internal/modules/empty/migrations/sql", "README.md", "no migration yet")
	got, err := MigrationTables(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"alpha", "gamma"}; !reflect.DeepEqual(got, want) {
		t.Errorf("MigrationTables = %v, want %v", got, want)
	}
	files, err := MigrationFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"kernel": {"0001_a.sql"}, "probe": {"0002_b.sql"}, "empty": {}}
	if !reflect.DeepEqual(files, want) {
		t.Errorf("MigrationFiles = %v, want %v", files, want)
	}
}
