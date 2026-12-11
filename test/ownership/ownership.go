// Package ownership reads the ownership map of ADR 0088 and computes the imports that break its rule.
package ownership

import (
	"bytes"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ModulePath is the module path of the product.
const ModulePath = "github.com/pandokos/pandokos"

// Map is the ownership map, docs/architecture/ownership.yaml.
type Map struct {
	Modules    []Module            `yaml:"modules"`
	Packages   map[string][]string `yaml:"packages"`
	Tables     map[string][]string `yaml:"tables"`
	Mixed      []Mixed             `yaml:"mixed"`
	Exceptions []Exception         `yaml:"exceptions"`
}

// Module is a module of the product: its name in kebab case and its Go package.
type Module struct {
	Name    string `yaml:"name"`
	Package string `yaml:"package"`
}

// Mixed is a package that still holds code of another owner, and the sprint in which it leaves.
type Mixed struct {
	Package string `yaml:"package"`
	Until   string `yaml:"until"`
	Holds   string `yaml:"holds"`
}

// Exception is an import that breaks the rule today and the sprint that removes it.
type Exception struct {
	From   string `yaml:"from"`
	To     string `yaml:"to"`
	Until  string `yaml:"until"`
	Reason string `yaml:"reason"`
}

// Violation is an import that breaks the rule of ADR 0088. Via is the shell package through which
// From reaches To, empty when From imports To directly.
type Violation struct{ From, To, Via, Rule string }

const (
	ownerKernel = "kernel"
	ownerShell  = "shell"
)

var (
	moduleNameRE = regexp.MustCompile(`^[a-z]+(-[a-z]+)*$`)
	tableNameRE  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

// Root returns the directory of the go.mod of ModulePath, found upwards from this file.
func Root() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("ownership: cannot locate the source file")
	}
	dir := filepath.Dir(file)
	for {
		b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil && strings.Contains(string(b), "module "+ModulePath+"\n") {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("ownership: no go.mod of %s above %s", ModulePath, filepath.Dir(file))
		}
		dir = parent
	}
}

// Load reads docs/architecture/ownership.yaml under root with strict decoding.
func Load(root string) (*Map, error) {
	path := filepath.Join(root, "docs", "architecture", "ownership.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("ownership: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var m Map
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("ownership: decode %s: %w", path, err)
	}
	return &m, nil
}

// Check applies the form rules of the map and returns one error per offence.
func (m *Map) Check() []error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf("ownership: "+format, args...)) }

	names := map[string]bool{}
	pkgNames := map[string]bool{}
	for _, mod := range m.Modules {
		if !moduleNameRE.MatchString(mod.Name) {
			add("module name %q is not in kebab case", mod.Name)
		}
		if want := strings.ReplaceAll(mod.Name, "-", ""); mod.Package != want {
			add("module %q: package is %q, want %q", mod.Name, mod.Package, want)
		}
		if names[mod.Name] {
			add("module name %q appears twice", mod.Name)
		}
		if pkgNames[mod.Package] {
			add("module package %q appears twice", mod.Package)
		}
		names[mod.Name] = true
		pkgNames[mod.Package] = true
	}

	pkgOwner := m.checkLists(add, "packages", m.Packages, func(owner string) bool {
		return owner == ownerKernel || owner == ownerShell || names[owner]
	}, func(path string) bool {
		return strings.HasPrefix(path, "internal/") || strings.HasPrefix(path, "cmd/")
	}, "does not start with internal/ or cmd/")
	m.checkLists(add, "tables", m.Tables, func(owner string) bool {
		return owner == ownerKernel || names[owner]
	}, tableNameRE.MatchString, "is not a table name")

	for _, owners := range sortedKeys(m.Tables) {
		if owners == ownerShell {
			for _, t := range m.Tables[owners] {
				add("tables: the shell owns table %q; it owns no table", t)
			}
		}
	}

	for _, x := range m.Mixed {
		if _, ok := pkgOwner[x.Package]; !ok {
			add("mixed: package %q is not in the map", x.Package)
		}
		if !validUntil(x.Until) {
			add("mixed %q: until %q is not accepted: an entry needs an amendment of ADR 0088", x.Package, x.Until)
		}
		if strings.TrimSpace(x.Holds) == "" {
			add("mixed %q: holds is empty", x.Package)
		}
	}
	for _, x := range m.Exceptions {
		id := x.From + " -> " + x.To
		for _, p := range []string{x.From, x.To} {
			if _, ok := pkgOwner[p]; !ok {
				add("exception %s: package %q is not in the map", id, p)
			}
		}
		if owner, ok := pkgOwner[x.From]; ok && owner == ownerShell {
			add("exception %s: %q is a shell package, which has no rule", id, x.From)
		}
		if !validUntil(x.Until) {
			add("exception %s: until %q is not accepted: an entry needs an amendment of ADR 0088", id, x.Until)
		}
		if strings.TrimSpace(x.Reason) == "" {
			add("exception %s: reason is empty", id)
		}
	}
	return errs
}

// checkLists checks one section (packages or tables) and returns the owner of each entry.
func (m *Map) checkLists(add func(string, ...any), section string, lists map[string][]string,
	knownOwner func(string) bool, validName func(string) bool, badName string) map[string]string {
	seen := map[string]string{}
	for _, owner := range sortedKeys(lists) {
		list := lists[owner]
		if !knownOwner(owner) {
			add("%s: unknown owner %q", section, owner)
		}
		if !sort.StringsAreSorted(list) {
			add("%s: the list of %q is not sorted", section, owner)
		}
		for _, name := range list {
			if !validName(name) {
				add("%s: %q of %q %s", section, name, owner, badName)
			}
			if prev, dup := seen[name]; dup {
				add("%s: %q appears twice (under %q and %q)", section, name, prev, owner)
				continue
			}
			seen[name] = owner
		}
	}
	return seen
}

// validUntil accepts no sprint: since sprint 14.3 the lists of known exceptions and mixed packages are empty,
// and an entry needs an amendment of ADR 0088.
func validUntil(string) bool { return false }

func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// PackageOwners returns the owner of each package path.
func (m *Map) PackageOwners() map[string]string { return invert(m.Packages) }

// TableOwners returns the owner of each table.
func (m *Map) TableOwners() map[string]string { return invert(m.Tables) }

// invert maps each entry to its owner; the first owner in name order wins.
func invert(lists map[string][]string) map[string]string {
	out := map[string]string{}
	for _, owner := range sortedKeys(lists) {
		for _, name := range lists[owner] {
			if _, ok := out[name]; !ok {
				out[name] = owner
			}
		}
	}
	return out
}

// GoPackages returns the sorted repository-relative directories of the Go packages under internal and cmd.
func GoPackages(root string) ([]string, error) {
	var pkgs []string
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				return nil
			}
			if name := d.Name(); path != filepath.Join(root, top) && (name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			files, err := goFiles(path)
			if err != nil {
				return err
			}
			if len(files) > 0 {
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				pkgs = append(pkgs, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("ownership: walk %s: %w", top, err)
		}
	}
	sort.Strings(pkgs)
	return pkgs, nil
}

// goFiles returns the names of the non-test Go files of a directory.
func goFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && !strings.HasPrefix(n, "_") && !strings.HasPrefix(n, ".") && strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			files = append(files, n)
		}
	}
	return files, nil
}

// Imports returns the in-repository imports of the non-test files of each package, as directories.
func Imports(root string, pkgs []string) (map[string][]string, error) {
	prefix := ModulePath + "/"
	out := make(map[string][]string, len(pkgs))
	for _, pkg := range pkgs {
		dir := filepath.Join(root, filepath.FromSlash(pkg))
		files, err := goFiles(dir)
		if err != nil {
			return nil, fmt.Errorf("ownership: %w", err)
		}
		seen := map[string]bool{}
		fset := token.NewFileSet()
		for _, name := range files {
			f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ImportsOnly)
			if err != nil {
				return nil, fmt.Errorf("ownership: %w", err)
			}
			for _, spec := range f.Imports {
				path, err := strconv.Unquote(spec.Path.Value)
				if err != nil || !strings.HasPrefix(path, prefix) {
					continue
				}
				rest := strings.TrimPrefix(path, prefix)
				if strings.HasPrefix(rest, "internal/") || strings.HasPrefix(rest, "cmd/") {
					seen[rest] = true
				}
			}
		}
		list := make([]string, 0, len(seen))
		for p := range seen {
			list = append(list, p)
		}
		sort.Strings(list)
		out[pkg] = list
	}
	return out, nil
}

var (
	createTableRE = regexp.MustCompile(`(?i)CREATE\s+(?:UNLOGGED\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?pandokos\.([a-z_][a-z0-9_]*)`)
	dropTableRE   = regexp.MustCompile(`(?i)DROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?pandokos\.([a-z_][a-z0-9_]*)`)
	sqlCommentRE  = regexp.MustCompile(`--[^\n]*`)
)

// MigrationDirs returns the directories of migrations, relative to root and in the order of the ledger: the
// kernel's first, then each module's by package name. A module's directory that does not exist is left out.
func MigrationDirs(root string) ([]string, error) {
	dirs := []string{"internal/kernel/store/migrations/sql"}
	found, err := filepath.Glob(filepath.Join(root, "internal", "modules", "*", "migrations", "sql"))
	if err != nil {
		return nil, fmt.Errorf("ownership: %w", err)
	}
	sort.Strings(found)
	for _, d := range found {
		rel, err := filepath.Rel(root, d)
		if err != nil {
			return nil, fmt.Errorf("ownership: %w", err)
		}
		dirs = append(dirs, filepath.ToSlash(rel))
	}
	return dirs, nil
}

// MigrationFiles returns the names of the migration files (*.sql) of each owner, sorted: the key is "kernel" or the
// name of the module's package (the directory under internal/modules).
func MigrationFiles(root string) (map[string][]string, error) {
	dirs, err := MigrationDirs(root)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, d := range dirs {
		owner := "kernel"
		if rest, ok := strings.CutPrefix(d, "internal/modules/"); ok {
			owner, _, _ = strings.Cut(rest, "/")
		}
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(d))) // sorted by file name
		if err != nil {
			return nil, fmt.Errorf("ownership: %w", err)
		}
		names := []string{}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
				names = append(names, e.Name())
			}
		}
		out[owner] = names
	}
	return out, nil
}

// MigrationTables returns the tables the migrations leave in the schema pandokos: created minus dropped, over the
// kernel's directory and each module's, in the order of the ledger.
func MigrationTables(root string) ([]string, error) {
	dirs, err := MigrationDirs(root)
	if err != nil {
		return nil, err
	}
	tables := map[string]bool{}
	for _, d := range dirs {
		dir := filepath.Join(root, filepath.FromSlash(d))
		entries, err := os.ReadDir(dir) // sorted by file name
		if err != nil {
			return nil, fmt.Errorf("ownership: %w", err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				return nil, fmt.Errorf("ownership: %w", err)
			}
			for _, stmt := range strings.Split(sqlCommentRE.ReplaceAllString(string(b), ""), ";") {
				for _, m := range createTableRE.FindAllStringSubmatch(stmt, -1) {
					tables[strings.ToLower(m[1])] = true
				}
				for _, m := range dropTableRE.FindAllStringSubmatch(stmt, -1) {
					delete(tables, strings.ToLower(m[1]))
				}
			}
		}
	}
	out := make([]string, 0, len(tables))
	for t := range tables {
		out = append(out, t)
	}
	sort.Strings(out)
	return out, nil
}

const (
	ruleKernelImportsModule = "kernel imports a module"
	ruleModuleImportsModule = "module imports another module"
	ruleModuleImportsMarked = "module imports a kernel package marked internal"
)

// Violations applies the import rule of ADR 0088 to the owners and imports, sorted by From, then To.
// The shell is transparent: the packages reached through a chain of shell packages count as imported by From.
func Violations(owners map[string]string, imports map[string][]string) []Violation {
	var out []Violation
	for from, a := range owners {
		if a == ownerShell {
			continue
		}
		found := map[string]Violation{}
		report := func(to, via string) {
			if _, ok := found[to]; ok {
				return
			}
			if rule := ruleFor(a, owners[to], to); rule != "" {
				found[to] = Violation{From: from, To: to, Via: via, Rule: rule}
			}
		}
		// Direct imports first, so that a direct violation wins over one through the shell.
		var shells []string
		for _, to := range imports[from] {
			switch owner, ok := owners[to]; {
			case !ok:
			case owner == ownerShell:
				shells = append(shells, to)
			default:
				report(to, "")
			}
		}
		visited := map[string]bool{}
		var walk func(shell, via string)
		walk = func(shell, via string) {
			if visited[shell] {
				return
			}
			visited[shell] = true
			for _, to := range imports[shell] {
				switch owner, ok := owners[to]; {
				case !ok:
				case owner == ownerShell:
					walk(to, via)
				default:
					report(to, via)
				}
			}
		}
		for _, sh := range shells {
			walk(sh, sh)
		}
		for _, v := range found {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].To < out[j].To
	})
	return out
}

// ruleFor returns the rule that an import from an owner a to a package b of owner b breaks, or "".
func ruleFor(a, b, to string) string {
	switch {
	case a == ownerKernel && b != ownerKernel:
		return ruleKernelImportsModule
	case a != ownerKernel && b == ownerKernel:
		if strings.Contains("/"+strings.TrimPrefix(to, "internal/")+"/", "/internal/") {
			return ruleModuleImportsMarked
		}
	case a != ownerKernel && b != ownerKernel && a != b:
		return ruleModuleImportsModule
	}
	return ""
}
