// Package ownership reads the ownership map of ADR 0088 and computes the imports that break its rule.
package ownership

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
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

var errNotImplemented = errors.New("not implemented")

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
			add("mixed %q: until %q is not 14.2 or 14.3", x.Package, x.Until)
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
			add("exception %s: until %q is not 14.2 or 14.3", id, x.Until)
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

func validUntil(s string) bool { return s == "14.2" || s == "14.3" }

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
	_ = root
	return nil, errNotImplemented
}

// Imports returns the in-repository imports of the non-test files of each package, as directories.
func Imports(root string, pkgs []string) (map[string][]string, error) {
	_, _ = root, pkgs
	return nil, errNotImplemented
}

// MigrationTables returns the tables the migrations leave in the schema pandokos: created minus dropped.
func MigrationTables(root string) ([]string, error) {
	_ = root
	return nil, errNotImplemented
}

// Violations applies the import rule of ADR 0088 to the owners and imports, sorted by From, then To.
func Violations(owners map[string]string, imports map[string][]string) []Violation {
	_, _ = owners, imports
	return nil
}
