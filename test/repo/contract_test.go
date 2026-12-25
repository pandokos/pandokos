package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/test/ownership"
)

// The tests of sprint 14.3 that read the repository: the module contract, the owners of operations,
// statements and migrations, the keys, the shared history and the record. Each is skipped until the part of
// the sprint that makes it true; the part removes the skip.

// contractMap loads the ownership map.
func contractMap(t *testing.T) *ownership.Map {
	t.Helper()
	m, err := ownership.Load(root(t))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// contractModuleDirs returns the directory of each module of the map, by name.
func contractModuleDirs(m *ownership.Map) map[string]string {
	out := map[string]string{}
	for _, mod := range m.Modules {
		out[mod.Name] = "internal/modules/" + mod.Package
	}
	return out
}

// contractSources returns the Go files (tests excepted) under the directories, relative to the root.
func contractSources(t *testing.T, dirs ...string) []string {
	t.Helper()
	var out []string
	for _, f := range goFiles(t, dirs...) {
		rel, _ := filepath.Rel(root(t), f)
		out = append(out, filepath.ToSlash(rel))
	}
	return out
}

func contractParse(t *testing.T, rel string, mode parser.Mode) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root(t), rel), nil, mode)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func contractImports(f *ast.File) []string {
	var out []string
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		out = append(out, p)
	}
	return out
}

// TestNoExceptionLeft is T-R137: the map's exceptions and mixed are present and empty; the linter rule
// kernel-never-imports-a-module has no exclusion; no non-test file under internal/kernel imports a path under
// internal/modules (read from the files, not from the map).
func TestNoExceptionLeft(t *testing.T) {
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(read(t, "docs/architecture/ownership.yaml")), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"exceptions", "mixed"} {
		v, ok := raw[key]
		if !ok {
			t.Errorf("the map has no key %q: the key stays so that a later entry is a visible change", key)
			continue
		}
		if l, _ := v.([]any); len(l) != 0 {
			t.Errorf("the map's %q holds %d entries, want none", key, len(l))
		}
	}

	var lint struct {
		Linters struct {
			Settings struct {
				Depguard struct {
					Rules map[string]struct {
						Files []string `yaml:"files"`
					} `yaml:"rules"`
				} `yaml:"depguard"`
			} `yaml:"settings"`
		} `yaml:"linters"`
	}
	if err := yaml.Unmarshal([]byte(read(t, ".golangci.yml")), &lint); err != nil {
		t.Fatal(err)
	}
	rule, ok := lint.Linters.Settings.Depguard.Rules["kernel-never-imports-a-module"]
	if !ok {
		t.Fatal(".golangci.yml has no rule kernel-never-imports-a-module")
	}
	for _, f := range rule.Files {
		if strings.HasPrefix(f, "!") && f != "!$test" {
			t.Errorf("the rule excludes %q: the kernel has no exception left", f)
		}
	}

	for _, rel := range contractSources(t, "internal/kernel") {
		for _, p := range contractImports(contractParse(t, rel, parser.ImportsOnly)) {
			if strings.HasPrefix(p, ownership.ModulePath+"/internal/modules") {
				t.Errorf("%s imports %s", rel, p)
			}
		}
	}
}

// TestModuleMatchesTheMap is T-R138: for the list of the binary, Name and the Go package are the map's,
// Tables equal the map's tables of the module, and its permissions carry its name as owner. A module's New is
// called in non-test files by internal/composition only; test/probe is imported by test files only.
func TestModuleMatchesTheMap(t *testing.T) {
	m := contractMap(t)
	mods := contractModules()
	if len(mods) != len(m.Modules) {
		t.Fatalf("the list has %d modules, the map %d", len(mods), len(m.Modules))
	}
	for i, c := range mods {
		want := m.Modules[i]
		if c.Name != want.Name || c.Package != want.Package {
			t.Errorf("module %d is %s in package %s, the map says %s in %s", i, c.Name, c.Package, want.Name, want.Package)
		}
		tables := slices.Clone(m.Tables[c.Name])
		sort.Strings(tables)
		if !slices.Equal(c.Tables, tables) {
			t.Errorf("%s: Tables() is %v, the map has %v", c.Name, c.Tables, tables)
		}
		for _, o := range c.PermissionOwners {
			if o != c.Name {
				t.Errorf("%s: a permission carries the owner %q", c.Name, o)
			}
		}
	}

	packages := map[string]bool{}
	for _, mod := range m.Modules {
		packages[mod.Package] = true
	}
	probeImport := ownership.ModulePath + "/test/probe"
	for _, rel := range contractSources(t, "cmd", "internal", "test") {
		f := contractParse(t, rel, parser.ParseComments)
		for _, p := range contractImports(f) {
			if p == probeImport && !strings.HasPrefix(rel, "test/probe/") {
				t.Errorf("%s imports test/probe: only test files do", rel)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "New" {
					if id, ok := s.X.(*ast.Ident); ok && packages[id.Name] && !strings.HasPrefix(rel, "internal/composition/") {
						t.Errorf("%s calls %s.New: only internal/composition does", rel, id.Name)
					}
				}
			}
			return true
		})
	}
}

// pseudonymizationMoveCheck is the check of the vault's values in a bundle; only its store may import the vault.
const pseudonymizationMoveCheck = "internal/modules/pseudonymization/psstore/movecheck.go"

// The rule of §5.13: the kernel's statements name no table of a module; a module writes only its own
// tables; it reads, besides its own, the kernel tables its rows point at (a literal: adding to it is a
// decision of the maintainer).
// Sprint 13.2 adds identity_mapping: a rule of the gateway names an identity of it (§13 of the sprint).
var moduleMayRead = []string{"identity_mapping", "tenant", "virtual_key"}

var (
	reTableRef = regexp.MustCompile(`(?i)\bpandokos\.([a-z_][a-z0-9_]*)`)
	reWrite    = regexp.MustCompile(`(?is)\b(?:INSERT\s+INTO|UPDATE|DELETE\s+FROM|COPY)\s+(?:ONLY\s+)?pandokos\.([a-z_][a-z0-9_]*)`)
	reSQLStart = regexp.MustCompile(`(?is)^\s*(SELECT|INSERT|UPDATE|DELETE|WITH|COPY)\b`)
)

// contractStatement is one SQL contractStatement and where it was read.
type contractStatement struct{ where, sql string }

// TestStatementsPerOwner is T-R139: the four rules of §5.13 on the SQL files of both query directories and
// on the SQL string literals of non-test Go files of each owner; the read list is the literal of three
// tables; sqlc.yaml has one entry per owner with the same schema list, which names every migration
// directory that holds a file; the generated models of the kernel hold no struct of a module's table.
func TestStatementsPerOwner(t *testing.T) {
	m := contractMap(t)
	owners := m.TableOwners()
	pkgOwners := m.PackageOwners()
	dirs := contractModuleDirs(m)

	collect := func(owner string) []contractStatement {
		var out []contractStatement
		queryDir := "internal/kernel/store/queries/sql"
		if owner != "kernel" {
			queryDir = dirs[owner] + "/queries/sql"
		}
		files, _ := filepath.Glob(filepath.Join(root(t), queryDir, "*.sql"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			// sqlc statements are separated by "-- name:" lines.
			for _, s := range regexp.MustCompile(`(?m)^-- name:`).Split(string(b), -1)[1:] {
				out = append(out, contractStatement{filepath.Base(f), s})
			}
		}
		for _, rel := range contractSources(t, "cmd", "internal") {
			dir := filepath.ToSlash(filepath.Dir(rel))
			if pkgOwners[dir] != owner || strings.HasSuffix(dir, "/queries") {
				continue
			}
			f := contractParse(t, rel, 0)
			ast.Inspect(f, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil && reSQLStart.MatchString(s) && strings.Contains(s, "pandokos.") {
						out = append(out, contractStatement{rel, s})
					}
				}
				return true
			})
		}
		return out
	}

	for _, s := range collect("kernel") {
		for _, r := range reTableRef.FindAllStringSubmatch(s.sql, -1) {
			if o := owners[r[1]]; o != "" && o != "kernel" {
				t.Errorf("%s: a kernel statement names %s, a table of %s", s.where, r[1], o)
			}
		}
	}
	for name := range dirs {
		for _, s := range collect(name) {
			for _, w := range reWrite.FindAllStringSubmatch(s.sql, -1) {
				if owners[w[1]] != name {
					t.Errorf("%s: a statement of %s writes %s, a table of %s", s.where, name, w[1], owners[w[1]])
				}
			}
			for _, r := range reTableRef.FindAllStringSubmatch(s.sql, -1) {
				if o := owners[r[1]]; o != "" && o != name && !slices.Contains(moduleMayRead, r[1]) {
					t.Errorf("%s: a statement of %s names %s, a table of %s that a module may not read", s.where, name, r[1], o)
				}
			}
		}
	}

	var cfg struct {
		SQL []struct {
			Schema  yaml.Node `yaml:"schema"`
			Queries string    `yaml:"queries"`
		} `yaml:"sql"`
	}
	if err := yaml.Unmarshal([]byte(read(t, "sqlc.yaml")), &cfg); err != nil {
		t.Fatal(err)
	}
	owning := 1 // the kernel, and each module that has statements
	for _, d := range dirs {
		if files, _ := filepath.Glob(filepath.Join(root(t), d, "queries/sql/*.sql")); len(files) > 0 {
			owning++
		}
	}
	if len(cfg.SQL) != owning {
		t.Fatalf("sqlc.yaml has %d entries, want one per owner with statements (%d)", len(cfg.SQL), owning)
	}
	var holding []string
	for _, d := range append([]string{"internal/kernel/store/migrations/sql"}, contractMigrationDirs(m)...) {
		if files, _ := filepath.Glob(filepath.Join(root(t), d, "*.sql")); len(files) > 0 {
			holding = append(holding, d)
		}
	}
	sort.Strings(holding)
	for _, e := range cfg.SQL {
		var schema []string
		if e.Schema.Kind == yaml.SequenceNode {
			_ = e.Schema.Decode(&schema)
		} else {
			schema = []string{e.Schema.Value}
		}
		sort.Strings(schema)
		if !slices.Equal(schema, holding) {
			t.Errorf("the entry for %s has the schema %v, want every directory that holds a migration: %v", e.Queries, schema, holding)
		}
	}
	models := read(t, "internal/kernel/store/queries/models.go")
	for table, o := range owners {
		if o == "kernel" {
			continue
		}
		if regexp.MustCompile(`(?m)^type ` + contractPascal(table) + ` struct`).MatchString(models) {
			t.Errorf("the models of the kernel hold %s, a table of %s", contractPascal(table), o)
		}
	}
}

func contractPascal(s string) string {
	var b strings.Builder
	for _, p := range strings.Split(s, "_") {
		if p != "" {
			b.WriteString(strings.ToUpper(p[:1]) + p[1:])
		}
	}
	return b.String()
}

// contractMigrationDirs returns the migration directory of each module of the map, in the order of the map.
func contractMigrationDirs(m *ownership.Map) []string {
	var out []string
	for _, mod := range m.Modules {
		out = append(out, "internal/modules/"+mod.Package+"/migrations/sql")
	}
	return out
}

var (
	reMigName   = regexp.MustCompile(`^(\d{4})_[a-z0-9_]+\.sql$`)
	reDDLTarget = regexp.MustCompile(`(?is)\b(?:CREATE\s+TABLE(?:\s+IF\s+NOT\s+EXISTS)?|ALTER\s+TABLE(?:\s+ONLY)?(?:\s+IF\s+EXISTS)?|DROP\s+TABLE(?:\s+IF\s+EXISTS)?)\s+pandokos\.([a-z_][a-z0-9_]*)`)
)

// contractMigration is one file of one directory.
type contractMigration struct {
	owner, dir, name string
	version          int
	sql              string
}

func contractReadMigrations(t *testing.T, m *ownership.Map) []contractMigration {
	t.Helper()
	dirs := map[string]string{"kernel": "internal/kernel/store/migrations/sql"}
	for _, mod := range m.Modules {
		dirs[mod.Name] = "internal/modules/" + mod.Package + "/migrations/sql"
	}
	order := []string{"kernel"}
	for _, mod := range m.Modules {
		order = append(order, mod.Name)
	}
	var out []contractMigration
	for _, owner := range order {
		entries, err := os.ReadDir(filepath.Join(root(t), dirs[owner]))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".sql") {
				continue
			}
			g := reMigName.FindStringSubmatch(e.Name())
			if g == nil {
				t.Errorf("%s/%s: not a migration name", dirs[owner], e.Name())
				continue
			}
			v, _ := strconv.Atoi(g[1])
			b, err := os.ReadFile(filepath.Join(root(t), dirs[owner], e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, contractMigration{owner, dirs[owner], e.Name(), v, string(b)})
		}
	}
	return out
}

// TestMigrationsPerOwner is T-R140: one directory per owner; versions unique and without gap across them; a
// module's files are above 0020; among the files above the highest version of the previous release (read from
// local/previous/schema-version when present, else skipped with a message) each module's come in the order of the list
// (a kernel file may follow a module's: sprint 13.4 adds 0026 after the gateway's 0024 and 0025); above 0020 a kernel file names no module table and a module file creates, alters and
// drops only its own; each directory with SQL has a migrations.sum that matches.
func TestMigrationsPerOwner(t *testing.T) {
	m := contractMap(t)
	owners := m.TableOwners()
	for table, owner := range droppedTables {
		if now := owners[table]; now != "" {
			t.Errorf("%s was dropped and the map gives it to %s", table, now)
		}
		owners[table] = owner
	}
	files := contractReadMigrations(t, m)
	byVersion := map[int]contractMigration{}
	top := 0
	for _, f := range files {
		if other, dup := byVersion[f.version]; dup {
			t.Errorf("version %d is %s/%s and %s/%s", f.version, other.dir, other.name, f.dir, f.name)
		}
		byVersion[f.version] = f
		top = max(top, f.version)
		if f.owner != "kernel" && f.version <= 20 {
			t.Errorf("%s/%s: a module file at 0020 or lower", f.dir, f.name)
		}
	}
	for v := 1; v <= top; v++ {
		if _, ok := byVersion[v]; !ok {
			t.Errorf("version %d has no file in any directory", v)
		}
	}

	for _, f := range files {
		if f.version <= 20 {
			continue
		}
		sql := f.sql
		for name, version := range sharedShrunk {
			// A shared function created again names the tables of both owners, as it did (T-R193).
			if version == f.version && f.owner == "kernel" {
				sql = reFunction.ReplaceAllStringFunc(sql, func(body string) string {
					if reFunction.FindStringSubmatch(body)[1] == name {
						return ""
					}
					return body
				})
			}
		}
		for _, g := range reTableRef.FindAllStringSubmatch(sql, -1) {
			o := owners[g[1]]
			if f.owner == "kernel" && o != "" && o != "kernel" {
				t.Errorf("%s/%s: a kernel file names %s, a table of %s", f.dir, f.name, g[1], o)
			}
		}
		if f.owner != "kernel" {
			for _, g := range reDDLTarget.FindAllStringSubmatch(f.sql, -1) {
				if owners[g[1]] != f.owner {
					t.Errorf("%s/%s: a file of %s changes %s, a table of %s", f.dir, f.name, f.owner, g[1], owners[g[1]])
				}
			}
		}
	}

	if b, err := os.ReadFile(filepath.Join(root(t), "local/previous/schema-version")); err != nil {
		t.Log("local/previous/schema-version is absent: the order of the files added since the previous release is not checked (make previous-binary)")
	} else {
		prev, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			t.Fatalf("local/previous/schema-version: %v", err)
		}
		rank := map[string]int{}
		for i, mod := range m.Modules {
			rank[mod.Name] = i + 1
		}
		last := -1
		for v := prev + 1; v <= top; v++ {
			f := byVersion[v]
			if f.owner == "kernel" {
				continue
			}
			if rank[f.owner] < last {
				t.Errorf("%s/%s (version %d) is a file of %s after a file of a module that comes later in the list", f.dir, f.name, v, f.owner)
			}
			last = max(last, rank[f.owner])
		}
	}

	seen := map[string]bool{}
	for _, f := range files {
		if seen[f.dir] {
			continue
		}
		seen[f.dir] = true
	}
	for dir := range seen {
		var want []string
		for _, f := range files {
			if f.dir == dir {
				h := sha256.Sum256([]byte(f.sql))
				want = append(want, f.name+" "+hex.EncodeToString(h[:]))
			}
		}
		sort.Strings(want)
		var have []string
		for _, l := range strings.Split(read(t, filepath.ToSlash(filepath.Join(filepath.Dir(dir), "migrations.sum"))), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				have = append(have, l)
			}
		}
		sort.Strings(have)
		if !slices.Equal(want, have) {
			t.Errorf("%s: migrations.sum does not match the files", dir)
		}
	}
}

// operationsOfDocument returns the operations of the OpenAPI document: operationId to tag and permission, and
// the owner of each tag.
func operationsOfDocument(t *testing.T) (ops map[string]struct{ Tag, Permission string }, tagOwner map[string]string, tagsPerOp map[string]int) {
	t.Helper()
	var doc struct {
		Tags []struct {
			Name  string `yaml:"name"`
			Owner string `yaml:"x-pandokos-owner"`
		} `yaml:"tags"`
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal([]byte(read(t, "api/openapi/admin.v1.yaml")), &doc); err != nil {
		t.Fatal(err)
	}
	tagOwner = map[string]string{}
	for _, tg := range doc.Tags {
		if tg.Owner == "" {
			t.Errorf("the tag %s has no x-pandokos-owner", tg.Name)
		}
		tagOwner[tg.Name] = tg.Owner
	}
	ops, tagsPerOp = map[string]struct{ Tag, Permission string }{}, map[string]int{}
	for _, item := range doc.Paths {
		for method, n := range item {
			if !slices.Contains([]string{"get", "put", "post", "delete", "patch"}, method) {
				continue
			}
			var op struct {
				ID         string   `yaml:"operationId"`
				Tags       []string `yaml:"tags"`
				Permission string   `yaml:"x-pandokos-permission"`
			}
			if err := n.Decode(&op); err != nil {
				t.Fatal(err)
			}
			tagsPerOp[op.ID] = len(op.Tags)
			if len(op.Tags) == 1 {
				ops[op.ID] = struct{ Tag, Permission string }{op.Tags[0], op.Permission}
			}
		}
	}
	return ops, tagOwner, tagsPerOp
}

// TestOperationOwners is T-R141: in the document every tag has x-pandokos-owner, kernel or a module of the map;
// every operation has one tag; the owner of an operation's permission is the operation's owner;
// adminapi.Operations carry the same owners; 107 and 72. The extension is documented in
// docs/reference/admin-api.md.
func TestOperationOwners(t *testing.T) {
	m := contractMap(t)
	valid := map[string]bool{"kernel": true}
	for _, mod := range m.Modules {
		valid[mod.Name] = true
	}
	ops, tagOwner, perOp := operationsOfDocument(t)
	for tag, o := range tagOwner {
		if !valid[o] {
			t.Errorf("the tag %s has the owner %q", tag, o)
		}
	}
	permOwner, opOwner := contractPermissionOwners(), contractOperationOwners()
	count := map[string]int{}
	for id, n := range perOp {
		if n != 1 {
			t.Errorf("the operation %s has %d tags, want one", id, n)
		}
	}
	for id, op := range ops {
		owner := tagOwner[op.Tag]
		count[owner]++
		if got := opOwner[id]; got != owner {
			t.Errorf("%s: the document says %s, adminapi.Operations says %q", id, owner, got)
		}
		if op.Permission != "" && permOwner[op.Permission] != owner {
			t.Errorf("%s: owner %s, but its permission %s belongs to %q", id, owner, op.Permission, permOwner[op.Permission])
		}
	}
	if count["kernel"] != 173 || count["llm-gateway"] != 91 || count["credential-broker"] != 24 || count["pseudonymization"] != 25 ||
		len(opOwner) != 313 {
		t.Errorf("operations by owner: %v (%d in adminapi), want kernel 173, llm-gateway 91, credential-broker 24 and pseudonymization 25", count, len(opOwner))
	}
	if !strings.Contains(read(t, "docs/reference/admin-api.md"), "x-pandokos-owner") {
		t.Error("docs/reference/admin-api.md does not document x-pandokos-owner")
	}
}

// contractMethods returns the exported methods of the type with a receiver of that name in the non-test files of a
// directory.
func contractMethods(t *testing.T, dir, typ string) []string {
	t.Helper()
	var out []string
	for _, rel := range contractSources(t, dir) {
		if filepath.ToSlash(filepath.Dir(rel)) != dir {
			continue
		}
		for _, d := range contractParse(t, rel, 0).Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || len(fn.Recv.List) != 1 || !fn.Name.IsExported() {
				continue
			}
			rt := fn.Recv.List[0].Type
			if s, ok := rt.(*ast.StarExpr); ok {
				rt = s.X
			}
			if id, ok := rt.(*ast.Ident); ok && id.Name == typ {
				out = append(out, fn.Name.Name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// TestAdminSplit is T-R142: the kernel's server type has a method for every operation of owner kernel and for
// no other; gwadmin's for every llm-gateway one and no other; neither package names Opener, NewOpener or
// OpenerOptions; gwadmin imports of the kernel only public packages; admin.Hooks has the three fields of §5.5
// and admin.Zones the two methods (a fourth is a failing test, to be changed with a decision).
func TestAdminSplit(t *testing.T) {
	ops, tagOwner, _ := operationsOfDocument(t)
	want := map[string][]string{}
	for id, op := range ops {
		want[tagOwner[op.Tag]] = append(want[tagOwner[op.Tag]], strings.ToUpper(id[:1])+id[1:])
	}
	for _, v := range want {
		sort.Strings(v)
	}
	for owner, dir := range map[string]string{"kernel": "internal/kernel/admin", "llm-gateway": "internal/modules/llmgateway/gwadmin"} {
		got := contractMethods(t, dir, "server")
		for _, m := range want[owner] {
			if !slices.Contains(got, m) {
				t.Errorf("%s: the server has no method %s", dir, m)
			}
		}
		for _, m := range got {
			if slices.Contains(want[map[string]string{"kernel": "llm-gateway", "llm-gateway": "kernel"}[owner]], m) {
				t.Errorf("%s: the server has the method %s of the other owner", dir, m)
			}
		}
		for _, rel := range contractSources(t, dir) {
			f := contractParse(t, rel, 0)
			ast.Inspect(f, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && (id.Name == "Opener" || id.Name == "NewOpener" || id.Name == "OpenerOptions") {
					t.Errorf("%s names %s: the administration plane never opens a credential", rel, id.Name)
				}
				return true
			})
			if owner == "llm-gateway" {
				for _, p := range contractImports(f) {
					if strings.Contains(p, "/internal/kernel/") && strings.Contains(p[strings.Index(p, "/internal/kernel/")+len("/internal/kernel/"):], "internal/") {
						t.Errorf("%s imports %s, a kernel package marked internal", rel, p)
					}
				}
			}
		}
	}

	hooks, zones := map[string]bool{}, map[string]bool{}
	for _, rel := range contractSources(t, "internal/kernel/admin") {
		for _, d := range contractParse(t, rel, 0).Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, s := range g.Specs {
				ts, ok := s.(*ast.TypeSpec)
				if !ok {
					continue
				}
				switch ts.Name.Name {
				case "Hooks":
					if st, ok := ts.Type.(*ast.StructType); ok {
						for _, f := range st.Fields.List {
							for _, n := range f.Names {
								hooks[n.Name] = true
							}
						}
					}
				case "Zones":
					if it, ok := ts.Type.(*ast.InterfaceType); ok {
						for _, f := range it.Methods.List {
							for _, n := range f.Names {
								zones[n.Name] = true
							}
						}
					}
				}
			}
		}
	}
	if !contractSetIs(hooks, "CheckVirtualKey", "VirtualKeyDetail", "SubjectRemoving", "SubjectRemoved") {
		t.Errorf("admin.Hooks has the fields %v, want CheckVirtualKey, VirtualKeyDetail, SubjectRemoving and SubjectRemoved", hooks)
	}
	if !contractSetIs(zones, "Canonical", "NextChange") {
		t.Errorf("admin.Zones has the methods %v, want Canonical and NextChange", zones)
	}
}

// contractSetIs reports whether the set holds exactly the names.
func contractSetIs(set map[string]bool, names ...string) bool {
	if len(set) != len(names) {
		return false
	}
	for _, n := range names {
		if !set[n] {
			return false
		}
	}
	return true
}

// TestKeysStayInTheKernel is T-R143: non-test files under internal/modules have no selector Wrap, Unwrap,
// NewDataKey, UnwrapDataKey, RewrapDataKey, DataAAD, GetDataKey, CreateDataKey, OpenNamed, SealNamed or
// OpenSecret, no vault.NewDomain whose first argument is not the literal name of the module of the package
// (a module has its own key domains only, never "kernel" or another module's), no method call on a
// vault.KeyProvider value (they are the Wrap and Unwrap above), no type vault.DataKey except in the signature
// and body of CheckSecrets of gwmove and in the broker's movecheck.go, and no import of store/migrate. The strings pandokos/vault/v1/,
// pandokos/credential/v1 and pandokos/webhook-secret/v1 occur, in non-test Go files, in
// internal/kernel/vault/domain.go and named.go only.
func TestKeysStayInTheKernel(t *testing.T) {
	forbidden := []string{"Wrap", "Unwrap", "NewDataKey", "UnwrapDataKey", "RewrapDataKey", "DataAAD", "GetDataKey", "CreateDataKey",
		"OpenNamed", "SealNamed", "OpenSecret", "WrapDataKey", "CreateOrganizationKey", "RewrapOrganizationKey"} // OpenNamed, SealNamed and OpenSecret work in the kernel's own domains
	names := map[string]string{} // the module of each package under internal/modules
	for name, dir := range contractModuleDirs(contractMap(t)) {
		names[strings.TrimPrefix(dir, "internal/modules/")] = name
	}
	for _, rel := range contractSources(t, "internal/modules") {
		f := contractParse(t, rel, 0)
		// The broker's check of a bundle of a move is the other place that is handed a data key (sprint 15.4).
		moveCheck := rel == brokerMoveCheck || rel == pseudonymizationMoveCheck
		name := names[strings.Split(strings.TrimPrefix(rel, "internal/modules/"), "/")[0]]
		if name == "" {
			t.Errorf("%s is in no package of a module of the map", rel)
		}
		for _, p := range contractImports(f) {
			if p == ownership.ModulePath+"/internal/kernel/store/migrate" {
				t.Errorf("%s imports store/migrate: only the kernel applies migrations", rel)
			}
		}
		var walk func(n ast.Node, inCheckSecrets bool)
		walk = func(n ast.Node, inCheckSecrets bool) {
			ast.Inspect(n, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.FuncDecl:
					if x != n {
						return true
					}
					if !inCheckSecrets && x.Name.Name == "CheckSecrets" && strings.HasPrefix(rel, "internal/modules/llmgateway/gwmove/") {
						walk(x, true)
						return false
					}
				case *ast.CallExpr:
					// a module makes its own key domain only: the first argument of vault.NewDomain is the
					// literal name of the module
					if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "NewDomain" && len(x.Args) > 0 {
						lit, _ := x.Args[0].(*ast.BasicLit)
						if lit == nil || lit.Kind != token.STRING || lit.Value != strconv.Quote(name) {
							t.Errorf("%s calls NewDomain with a first argument that is not the literal %q: a module has its own key domains only", rel, name)
						}
					}
				case *ast.SelectorExpr:
					if slices.Contains(forbidden, x.Sel.Name) {
						t.Errorf("%s names %s: the keys stay in the kernel", rel, x.Sel.Name)
					}
					if id, ok := x.X.(*ast.Ident); ok && id.Name == "vault" && x.Sel.Name == "DataKey" && !inCheckSecrets && !moveCheck {
						t.Errorf("%s names vault.DataKey outside CheckSecrets of gwmove", rel)
					}
				}
				return true
			})
		}
		walk(f, false)
	}
	for _, rel := range contractSources(t, "cmd", "internal", "test") {
		if rel == "internal/kernel/vault/domain.go" || rel == "internal/kernel/vault/named.go" {
			continue
		}
		b := read(t, rel)
		for _, lit := range []string{"pandokos/vault/v1/", "pandokos/credential/v1", "pandokos/webhook-secret/v1"} {
			if strings.Contains(b, lit) {
				t.Errorf("%s holds %q: the labels of the keys are in vault/domain.go and named.go only", rel, lit)
			}
		}
	}
}

// The eight functions of migrations 0001 to 0020 whose body names tables of both owners (§5.13, §12).
var sharedFunctions = []string{
	"delete_platform_issuer_limit_rules", "deleted_tenant_retention", "platform_retention", "tenant_erasure_access",
	"tenant_erasure_configuration", "tenant_erasure_secrets", "tenant_outbox_retention", "tenant_retention",
}

var reFunction = regexp.MustCompile(`(?is)CREATE\s+(?:OR\s+REPLACE\s+)?FUNCTION\s+pandokos\.([a-z_][a-z0-9_]*)\s*\(.*?\$([a-z_]*)\$(.*?)\$([a-z_]*)\$`)

// mixedFunctions returns the functions that the migrations up to version max (or all, when max is 0) leave and
// whose body names tables of the kernel and of a module.
func mixedFunctions(t *testing.T, m *ownership.Map, files []contractMigration, from, to int) []string {
	t.Helper()
	owners := m.TableOwners()
	body := map[string]string{}
	for _, f := range files {
		if f.version < from || f.version > to {
			continue
		}
		for _, g := range reFunction.FindAllStringSubmatch(f.sql, -1) {
			body[g[1]] = g[3]
		}
	}
	var out []string
	for name, b := range body {
		kinds := map[bool]bool{}
		for _, r := range reTableRef.FindAllStringSubmatch(b, -1) {
			if o := owners[r[1]]; o != "" {
				kinds[o == "kernel"] = true
			}
		}
		if kinds[true] && kinds[false] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// moduleEventWriters are the functions of a module's migrations that write the event log of a tenant, a table of
// the kernel: triggers on the module's own tables, running as their owner (ADR 0100, amending ADR 0088).
var moduleEventWriters = map[string]bool{"connection_grant_event": true}

// moduleKernelAccess are the definer functions of a module that name one table of the kernel, each with that table:
// the tenant's state, read by those that work without a session, and the tenant's audit log, for the two facts that
// no administration request writes (ADR 0100).
var moduleKernelAccess = map[string]string{
	"connection_revocation_take": "tenant",
	"connection_consent_record":  "audit_event", "connection_revocation_finish": "audit_event",
	// The rows of a restoration and of exempt traffic: the role of the gateway, which serves the call, cannot
	// write the log.
	"pseudonymization_record_gateway_restoration": "audit_event", "pseudonymization_record_exempt_traffic": "audit_event",
	// The check that the identity a limit rule names is one of the tenant's: a trigger of the gateway on its own
	// rules, created again by migration 0046.
	"limit_rule_identity": "identity_mapping",
}

// droppedTables are the tables that a later migration removed, with the owner they had: the ownership map holds
// what exists, the rules on the migration files hold for what each file found.
var droppedTables = map[string]string{
	"trusted_issuer": "kernel", "subject_mapping": "kernel", "platform_issuer_tenant": "kernel",
	"platform_limit_rule": "llm-gateway", "governance_state": "llm-gateway",
}

// TestSharedHistory is T-R144: the functions that migrations 0001 to 0020 leave and whose body names
// pandokos.<table> of both owners are the eight of §5.13; the gateway's columns on kernel tables are the four
// groups; no migration above 0020 creates or replaces a function that names tables of two owners, or adds to a
// kernel table a column from a module's directory.
func TestSharedHistory(t *testing.T) {
	m := contractMap(t)
	files := contractReadMigrations(t, m)
	if got := mixedFunctions(t, m, files, 1, 20); !slices.Equal(got, sharedFunctions) {
		t.Errorf("the functions of 0001 to 0020 that name tables of both owners are %v, want %v", got, sharedFunctions)
	}
	if got := slices.DeleteFunc(mixedFunctions(t, m, files, 21, 1<<30), func(f string) bool {
		// The shared functions that shrank are still of both owners (T-R193).
		return moduleEventWriters[f] || moduleKernelAccess[f] != "" || sharedShrunk[f] != 0
	}); len(got) != 0 {
		t.Errorf("a migration above 0020 defines %v, which name tables of two owners", got)
	}

	// The columns of the gateway on kernel tables: the four groups. A kernel table points at a table of the
	// gateway only through them.
	owners := m.TableOwners()
	reCreate := regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?pandokos\.([a-z_]+)\s*\((.*?)\n\)`)
	reAdd := regexp.MustCompile(`(?is)ALTER\s+TABLE\s+(?:ONLY\s+)?pandokos\.([a-z_]+)\s+(.*?);`)
	groups := map[string][]string{"tenant": {"time_zone", "active_currency"}, "virtual_key": {"credential_id", "models"}}
	found := map[string]bool{}
	for _, f := range files {
		if f.version > 20 {
			continue
		}
		for _, g := range reCreate.FindAllStringSubmatch(f.sql, -1) {
			if owners[g[1]] == "kernel" {
				for _, c := range groups[g[1]] {
					if regexp.MustCompile(`(?m)^\s*` + c).MatchString(g[2]) {
						found[g[1]+"."+c] = true
					}
				}
			}
		}
		for _, g := range reAdd.FindAllStringSubmatch(f.sql, -1) {
			if owners[g[1]] == "kernel" {
				for _, c := range groups[g[1]] {
					if regexp.MustCompile(`(?i)ADD\s+COLUMN\s+(?:IF\s+NOT\s+EXISTS\s+)?` + c).MatchString(g[2]) {
						found[g[1]+"."+c] = true
					}
				}
			}
		}
	}
	for table, cols := range groups {
		for _, c := range cols {
			if !found[table+"."+c] {
				t.Errorf("no migration of 0001 to 0020 adds %s.%s*: the closed list of D-18 names it", table, c)
			}
		}
	}
	for _, f := range files {
		if f.owner == "kernel" {
			continue
		}
		for _, g := range reAdd.FindAllStringSubmatch(f.sql, -1) {
			if owners[g[1]] == "kernel" && regexp.MustCompile(`(?i)ADD\s+COLUMN`).MatchString(g[2]) {
				t.Errorf("%s/%s adds a column to %s, a table of the kernel", f.dir, f.name, g[1])
			}
		}
	}
}

// TestTheContractRecord is T-R145: ADR 0088 names sprint 14.3, K-5, K-6, K-8, K-9, K-10, KRN-04 to KRN-09,
// internal/kernel/module, key domains with the two domains of v0.4, the one sequence of versions and the
// closed lists of D-18, has no sentence that says exceptions or mixed packages remain, and a history line of
// this sprint; ADR 0008, 0033 and 0017 have their history line; the README names the security kernel and
// llm-gateway as the first module and links the proposal; the layout block of the overview names the
// directories of §4. The record under docs/history is written when the epic is closed, not by this sprint.
func TestTheContractRecord(t *testing.T) {
	adr := read(t, "docs/adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md")
	for _, w := range []string{"14.3", "K-5", "K-6", "K-8", "K-9", "K-10", "KRN-04", "KRN-09", "internal/kernel/module", "key domain",
		"llm-gateway/provider-credentials", "kernel/webhook-secret", "one sequence", "D-18"} {
		if !strings.Contains(adr, w) {
			t.Errorf("ADR 0088 lacks %q", w)
		}
	}
	for _, re := range []string{`(?i)exceptions?\s+(still\s+)?remain`, `(?i)mixed\s+packages?\s+(still\s+)?remain`, `(?i)until\s+(sprint\s+)?14\.3`} {
		if regexp.MustCompile(re).MatchString(adr) {
			t.Errorf("ADR 0088 still says %q", re)
		}
	}
	for _, n := range []string{"0008", "0033", "0017"} {
		matches, _ := filepath.Glob(filepath.Join(root(t), "docs/adr", n+"-*.md"))
		if len(matches) != 1 {
			t.Fatalf("ADR %s: %d files", n, len(matches))
		}
		if b, _ := os.ReadFile(matches[0]); !strings.Contains(string(b), "14.3") {
			t.Errorf("ADR %s has no history line of sprint 14.3", n)
		}
	}
	readme := read(t, "README.md")
	if !strings.Contains(readme, "security kernel") || !strings.Contains(readme, "llm-gateway") || !regexp.MustCompile(`\]\([^)]*proposal[^)]*\)`).MatchString(readme) {
		t.Error("the README does not name the security kernel and llm-gateway as the first module with a link to the proposal")
	}
	overview := read(t, "docs/architecture/overview.md")
	for _, d := range []string{"internal/kernel/module", "internal/modules/llmgateway/perm", "internal/modules/llmgateway/events", "internal/modules/llmgateway/gwadmin",
		"internal/modules/llmgateway/gwdeclare", "internal/modules/llmgateway/gwmove", "internal/modules/llmgateway/queries", "internal/modules/llmgateway/migrations", "test/probe"} {
		if !strings.Contains(overview, d) {
			t.Errorf("the layout of the overview does not name %s", d)
		}
	}
}

// sharedShrunk are the shared functions that a migration above 0020 creates again without the tables that went,
// each with the version of that migration.
var sharedShrunk = map[string]int{"tenant_erasure_access": 45, "tenant_erasure_configuration": 46}

// moduleDropsOfOthers are the functions that a migration of a module drops although the module did not create
// them. organization_time_zones is a function of the kernel: its only caller was governance_convert, which 0046 runs
// for the last time, so the kernel's migration, which is applied before, could not drop it. It is an exception, not a
// rule.
var moduleDropsOfOthers = []string{"organization_time_zones"}

// TestModulesDropTheirOwnFunctions: above 0020 a migration of a module drops only functions that the module created,
// but for the names of moduleDropsOfOthers.
func TestModulesDropTheirOwnFunctions(t *testing.T) {
	files := contractReadMigrations(t, contractMap(t))
	slices.SortStableFunc(files, func(a, b contractMigration) int { return a.version - b.version })
	// Only the header: reFunction takes the body too, and can run over the next definition.
	reCreate := regexp.MustCompile(`(?i)CREATE\s+(?:OR\s+REPLACE\s+)?FUNCTION\s+pandokos\.([a-z_][a-z0-9_]*)`)
	reDrop := regexp.MustCompile(`(?i)DROP\s+FUNCTION\s+(?:IF\s+EXISTS\s+)?pandokos\.([a-z_][a-z0-9_]*)`)
	reComment := regexp.MustCompile(`--[^\n]*`)
	creator := map[string]string{}
	var used []string
	for _, f := range files {
		sql := reComment.ReplaceAllString(f.sql, "")
		for _, g := range reCreate.FindAllStringSubmatch(sql, -1) {
			if creator[g[1]] == "" {
				creator[g[1]] = f.owner
			}
		}
		if f.owner == "kernel" || f.version <= 20 {
			continue
		}
		for _, g := range reDrop.FindAllStringSubmatch(sql, -1) {
			name := g[1]
			if creator[name] == f.owner {
				continue
			}
			if !slices.Contains(moduleDropsOfOthers, name) {
				t.Errorf("%s/%s drops %s, a function that %s did not create", f.dir, f.name, name, f.owner)
			}
			used = append(used, name)
		}
	}
	for _, name := range moduleDropsOfOthers {
		if !slices.Contains(used, name) {
			t.Errorf("no migration of a module drops %s: take it out of moduleDropsOfOthers", name)
		}
	}
}

// TestSharedFunctionsShrink is T-R193: the two shared functions of sharedShrunk are created again in their
// migration with a body that names a subset of the tables of 0001 to 0020; seven shared functions exist; no other
// migration above 0020 creates one again.
func TestSharedFunctionsShrink(t *testing.T) {
	m := contractMap(t)
	files := contractReadMigrations(t, m)
	tables := func(body string) map[string]bool {
		out := map[string]bool{}
		for _, r := range reTableRef.FindAllStringSubmatch(body, -1) {
			out[r[1]] = true
		}
		return out
	}
	before := map[string]string{}
	for _, f := range files {
		if f.version <= 20 {
			for _, g := range reFunction.FindAllStringSubmatch(f.sql, -1) {
				before[g[1]] = g[3]
			}
		}
	}

	again := map[string]bool{}
	dropped := map[string]bool{}
	for _, f := range files {
		if f.version <= 20 {
			continue
		}
		for _, g := range reFunction.FindAllStringSubmatch(f.sql, -1) {
			name := g[1]
			if !slices.Contains(sharedFunctions, name) {
				continue
			}
			if sharedShrunk[name] != f.version {
				t.Errorf("%s/%s creates the shared function %s again", f.dir, f.name, name)
				continue
			}
			again[name] = true
			was := tables(before[name])
			for table := range tables(g[3]) {
				if !was[table] {
					t.Errorf("%s/%s: %s names %s, which its body of 0001 to 0020 does not", f.dir, f.name, name, table)
				}
			}
		}
		for _, name := range sharedFunctions {
			if regexp.MustCompile(`(?i)DROP\s+FUNCTION\s+(IF\s+EXISTS\s+)?pandokos\.`+name+`\b`).MatchString(f.sql) && sharedShrunk[name] == 0 {
				dropped[name] = true
			}
		}
	}
	for name, version := range sharedShrunk {
		if !again[name] {
			t.Errorf("the migration of version %d does not create %s again", version, name)
		}
	}
	var exist []string
	for _, name := range sharedFunctions {
		if !dropped[name] {
			exist = append(exist, name)
		}
	}
	want := []string{
		"deleted_tenant_retention", "platform_retention", "tenant_erasure_access", "tenant_erasure_configuration",
		"tenant_erasure_secrets", "tenant_outbox_retention", "tenant_retention",
	}
	if !slices.Equal(exist, want) {
		t.Errorf("the shared functions that exist are %v, want %v (delete_platform_issuer_limit_rules goes with the platform issuer's tenants)", exist, want)
	}
}
