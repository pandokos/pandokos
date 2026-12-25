package repo

// The profiles of the product come from a build of its own (tag "profile"): the released binary has no profile code
// and no profile endpoint. T-R232.

import (
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// onlyWithTag says whether a build constraint of the file leaves it out of a build without the tag.
func onlyWithTag(t *testing.T, path, tag string) bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments|parser.PackageClauseOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range f.Comments {
		for _, c := range group.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			expr, err := constraint.Parse(c.Text)
			if err != nil {
				t.Fatal(err)
			}
			// Every other tag holds: without this one the file must still be left out.
			return !expr.Eval(func(other string) bool { return other != tag })
		}
	}
	return false
}

func TestProfilesAreOnlyInTheirOwnBuild(t *testing.T) {
	list := func(args ...string) []string {
		t.Helper()
		cmd := exec.Command("go", append([]string{"list"}, args...)...)
		cmd.Dir = root(t)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list %v: %v", args, err)
		}
		return strings.Fields(string(out))
	}
	if slices.Contains(list("-deps", "./cmd/pandokos"), "net/http/pprof") {
		t.Error("the product links net/http/pprof")
	}
	const files = `{{range .GoFiles}}{{.}} {{end}}`
	if slices.Contains(list("-f", files, "./cmd/pandokos"), "profile.go") {
		t.Error("profile.go is in a build without the tag")
	}
	if !slices.Contains(list("-tags", "profile", "-f", files, "./cmd/pandokos"), "profile.go") {
		t.Error("profile.go is not in the build with the tag")
	}
	tagged := 0
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root(t), dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			only := onlyWithTag(t, path, "profile")
			if only {
				tagged++
			}
			for _, i := range f.Imports {
				name, err := strconv.Unquote(i.Path.Value)
				if err != nil {
					return err
				}
				if (name == "runtime/pprof" || name == "net/http/pprof") && !only {
					t.Errorf("%s imports %s and is built without the tag \"profile\"", path, name)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if tagged == 0 {
		t.Error("no file of the product has the tag \"profile\"")
	}
}
