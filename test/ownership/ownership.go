// Package ownership reads the ownership map of ADR 0088 and computes the imports that break its rule.
package ownership

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	_ = root
	return nil, errNotImplemented
}

// Check applies the form rules of the map and returns one error per offence.
func (m *Map) Check() []error {
	return []error{errNotImplemented}
}

// PackageOwners returns the owner of each package path.
func (m *Map) PackageOwners() map[string]string {
	return nil
}

// TableOwners returns the owner of each table.
func (m *Map) TableOwners() map[string]string {
	return nil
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
