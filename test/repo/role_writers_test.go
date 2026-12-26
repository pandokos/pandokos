package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A gain of roles or of permissions expires the pending passwords of the accounts of a tenant. This test lists the
// code that can give one, so that a new writer is noticed: it must expire them too, or be of a kind of account
// that has no such rule.
func TestWritersOfRolesAndRolePermissionsAreKnown(t *testing.T) {
	const why = "it may give an account of a tenant a role or a permission: call account.InvalidatePending there, " +
		"or say in this list why no pending password of such an account can be concerned"
	// Function (or package-level declaration) by file, and what it writes.
	want := []string{
		// A new account; an existing one is not added.
		"internal/kernel/admin/members.go CreateMember AddMembershipRole",
		"internal/kernel/admin/members.go UpdateMember AddMembershipRole",
		// Users of an organization only: one role issues their passwords and holds everything.
		"internal/kernel/admin/organization_users.go PutOrganizationUserMembership AddMembershipRole",
		// Users of an identity provider only: they have no password.
		"internal/kernel/account/federated.go reconcileMembership AddMembershipRole",
		"internal/kernel/admin/roles.go UpdateRole UpdateTenantRole",
		"internal/kernel/admin/roles.go setRoleState SetTenantRoleState",
		// The rows of a tenant as another cell had them: nothing is gained.
		"internal/kernel/move/inventory.go kernelTables COPY membership_role",
		"internal/kernel/move/inventory.go kernelTables COPY tenant_role",
	}
	calls := []string{"AddMembershipRole", "UpdateTenantRole", "SetTenantRoleState"}
	write := regexp.MustCompile(`(?i)\b(INSERT\s+INTO|UPDATE|COPY|MERGE\s+INTO)\s+(?:pandokos\.)?(membership_role|tenant_role)\b(\s+FROM\s+STDIN)?`)
	tree := root(t)
	var got []string
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(tree, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(path, tree+string(filepath.Separator)))
			if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, "internal/kernel/store/queries/") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			for _, decl := range file.Decls {
				name := declName(decl)
				ast.Inspect(decl, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.SelectorExpr:
						if slices.Contains(calls, n.Sel.Name) {
							got = append(got, rel+" "+name+" "+n.Sel.Name)
						}
					case *ast.BasicLit:
						if n.Kind != token.STRING {
							return true
						}
						text, err := strconv.Unquote(n.Value)
						if err != nil {
							return true
						}
						for _, m := range write.FindAllStringSubmatch(text, -1) {
							if verb := strings.ToUpper(m[1]); verb != "COPY" || m[3] != "" {
								got = append(got, rel+" "+name+" "+verb+" "+strings.ToLower(m[2]))
							}
						}
					}
					return true
				})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// The queries that write the two tables, which the calls above are the generated form of.
	wantQueries := []string{"AddMembershipRole", "CreateTenantRole", "SetTenantRoleState", "UpdateTenantRole"}
	var gotQueries []string
	files, err := filepath.Glob(filepath.Join(tree, "internal/kernel/store/queries/sql/*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no query files: %v", err)
	}
	for _, f := range files {
		text, err := os.ReadFile(f) //nolint:gosec // a file of the repository
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range strings.Split(string(text), "-- name: ")[1:] {
			if write.MatchString(q) {
				gotQueries = append(gotQueries, strings.Fields(q)[0])
			}
		}
	}
	for what, pair := range map[string][2][]string{"code": {got, want}, "queries": {gotQueries, wantQueries}} {
		g, w := slices.Clone(pair[0]), slices.Clone(pair[1])
		slices.Sort(g)
		slices.Sort(w)
		g = slices.Compact(g)
		for _, x := range g {
			if !slices.Contains(w, x) {
				t.Errorf("%s: unknown writer %q: %s", what, x, why)
			}
		}
		for _, x := range w {
			if !slices.Contains(g, x) {
				t.Errorf("%s: %q is listed and no longer writes: correct the list", what, x)
			}
		}
	}
}

// declName is the name of a function, or of the first name that a declaration declares.
func declName(d ast.Decl) string {
	switch d := d.(type) {
	case *ast.FuncDecl:
		return d.Name.Name
	case *ast.GenDecl:
		for _, s := range d.Specs {
			if v, ok := s.(*ast.ValueSpec); ok {
				return v.Names[0].Name
			}
		}
	}
	return ""
}
