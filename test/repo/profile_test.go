package repo

// The profiles of the product come from a build of its own (tag "profile"): the released binary has no profile code
// and no profile endpoint. T-R232.

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// onlyWithTag says whether the file's build constraint is this tag, and nothing that a build without it could meet.
func onlyWithTag(t *testing.T, path, tag string) bool {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // a source file of this tree
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(b), "\npackage ")
	return slices.Contains(strings.Split(head, "\n"), "//go:build "+tag)
}

// releasedGoFiles are the source files of the directories that are part of the released product: not those of the
// profile build.
func releasedGoFiles(t *testing.T, dirs ...string) []string {
	t.Helper()
	return slices.DeleteFunc(goFiles(t, dirs...), func(f string) bool { return onlyWithTag(t, f, "profile") })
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
