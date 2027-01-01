package pseudonymization_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization"
	"github.com/pandokos/pandokos/test/ownership"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestModule is T-2013: the module's name, eight tables, six permissions, one role and two migrations, one section;
// no event type or export kind; it is in the ownership map; neither of it and another module imports the other.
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
	tables := slices.Clone(m.Tables())
	slices.Sort(tables)
	want := []string{"pseudonymization_binding", "pseudonymization_counter", "pseudonymization_entry", "pseudonymization_exempt_day",
		"pseudonymization_organization_export", "pseudonymization_person",
		"pseudonymization_person_entry", "pseudonymization_policy", "pseudonymization_scope", "pseudonymization_settings"}
	if !slices.Equal(tables, want) {
		t.Errorf("tables %v", tables)
	}

	ranks := map[string]int{"pseudonymization:protect": 1240, "pseudonymization:restore": 1250, "pseudonymization:manage": 1260,
		"pseudonymization_policy:read": 1270, "pseudonymization_policy:write": 1280, "pseudonymization_policy:weaken": 1290,
		"organization_pseudonymization:manage": 1310, "pseudonymization:export": 1300}
	perms := m.Permissions()
	if len(perms) != len(ranks) {
		t.Errorf("%d permissions, want %d", len(perms), len(ranks))
	}
	for _, p := range perms {
		if p.Rank != ranks[p.Name] || p.Scope != scopeOf(p.Name) || p.Support ||
			p.Owner != "pseudonymization" || p.Description == "" {
			t.Errorf("permission %s: rank %d, scope %s, support %v, owner %q", p.Name, p.Rank, p.Scope, p.Support, p.Owner)
		}
	}
	roles := m.Roles()
	if len(roles) != 1 {
		t.Fatalf("%d roles, want 1", len(roles))
	}
	r := roles[0]
	if r.Name != "pseudonymization-user" || r.Scope != authz.ScopeTenant || r.Members || r.Owner != "pseudonymization" || r.Description == "" ||
		!slices.Equal(r.Permissions, []string{"pseudonymization:protect"}) {
		t.Errorf("role %s: scope %s, members %v, owner %q, permissions %v", r.Name, r.Scope, r.Members, r.Owner, r.Permissions)
	}

	// The export kinds it declares are held by TestExportKinds.
	if len(m.EventTypes()) != 0 {
		t.Error("the module declares an event type")
	}
	if s := m.Sections(); len(s) != 1 || s[0].Key != "pseudonymization" || s[0].Order != 120 {
		t.Errorf("%d sections, want the member pseudonymization", len(s))
	}
	f := m.Migrations()
	if f == nil {
		t.Error("the module has no migrations")
	} else if names, err := fs.Glob(f, "*.sql"); err != nil || !slices.Equal(names, strings.Fields("0041_pseudonymization.sql 0042_pseudonymization_policies.sql "+
		"0043_pseudonymization_gateway.sql 0044_pseudonymization_export.sql 0055_restoration_tokens.sql "+
		"0056_recognition_kinds.sql 0057_no_data_of_0x.sql")) {
		t.Errorf("migrations %v %v", names, err)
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

// scopeOf is the level of a permission of the module: the destination of the export is the organization's.
func scopeOf(permission string) authz.Scope {
	if strings.HasPrefix(permission, "organization_") {
		return authz.ScopeOrganization
	}
	return authz.ScopeTenant
}
