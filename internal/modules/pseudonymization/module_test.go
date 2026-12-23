package pseudonymization_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization"
	"github.com/pandokos/pandokos/test/ownership"
	"github.com/pandokos/pandokos/test/testutil"
)

type registrar struct{ module.Registrar } // any registration would panic: the module has none

// TestModule is T-1886: the module's name; no table, permission, route, job or migration; it is in the ownership
// map; neither of it and another module imports the other.
func TestModule(t *testing.T) {
	var m module.Module
	for _, x := range composition.Declared() {
		if x.Name() == "pseudonymization" {
			m = x
		}
	}
	if m == nil || pseudonymization.Name != "pseudonymization" {
		t.Fatal("the binary's list has no pseudonymization")
	}
	if err := module.Check(composition.Declared()); err != nil {
		t.Errorf("module.Check: %v", err)
	}
	lc := m.Lifecycle()
	if len(m.Tables()) != 0 || len(m.Permissions()) != 0 || len(m.Roles()) != 0 || len(m.EventTypes()) != 0 ||
		len(m.Sections()) != 0 || len(m.ExportKinds()) != 0 || !reflect.ValueOf(lc).IsZero() {
		t.Error("the module declares something")
	}
	if f := m.Migrations(); f != nil {
		if entries, err := fs.ReadDir(f, "."); err != nil || len(entries) != 0 {
			t.Errorf("the module has migrations: %v %v", entries, err)
		}
	}
	// Routes and jobs are registered through the registrar: this one panics on any call.
	if err := m.Register(module.Kernel{}, registrar{}); err != nil {
		t.Errorf("Register: %v", err)
	}

	root := testutil.RepoRoot(t)
	dirs, err := filepath.Glob(filepath.Join(root, "internal", "modules", "*"))
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "github.com/pandokos/pandokos/internal/modules/"
	mine := 0
	for _, dir := range dirs {
		from := filepath.Base(dir)
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			if from == "pseudonymization" {
				mine++
			}
			for _, imp := range file.Imports {
				p, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return err
				}
				rest, ok := strings.CutPrefix(p, prefix)
				if !ok {
					continue
				}
				to, _, _ := strings.Cut(rest, "/")
				if to != from && (to == "pseudonymization" || from == "pseudonymization") {
					t.Errorf("%s imports %s", path, p)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if mine == 0 {
		t.Error("no file of the module was read")
	}

	om, err := ownership.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := om.PackageOwners(); got["internal/modules/pseudonymization"] != "pseudonymization" {
		t.Errorf("the ownership map: %v", got["internal/modules/pseudonymization"])
	}
}
