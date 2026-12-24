package repo_test

// The canary of personal values (test/personal) says in tables where a value may be and which outputs are searched.
// This test holds the tables and the suites together.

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

	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
)

var residualRow = regexp.MustCompile(`C-[0-9]+`)

// canaryCalls are the calls of the methods of a personal.Canary in the test files of a directory, by the constant of
// the row that each names.
func canaryCalls(t *testing.T, dir string) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(testutil.RepoRoot(t), dir, "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no file in %s: %v", dir, err)
	}
	out := map[string][]string{}
	for _, f := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			method, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			// The row is the first argument, but every argument of Verify is a row that it judges.
			rows := call.Args[:1]
			if method.Sel.Name == "Verify" {
				rows = call.Args
			}
			for _, a := range rows {
				row, ok := a.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				if pkg, ok := row.X.(*ast.Ident); ok && pkg.Name == "personal" {
					out[row.Sel.Name] = append(out[row.Sel.Name], method.Sel.Name)
				}
			}
			return true
		})
	}
	return out
}

// T-R190: every row of the outputs has a collector, a control and a leak in the suite that it names, which judges it; the tables are
// whole.
func TestPersonalCanaryTables(t *testing.T) {
	t.Parallel()
	if len(personal.Outputs) != int(personal.OutVaultExport) {
		t.Fatalf("%d outputs for %d constants", len(personal.Outputs), personal.OutVaultExport)
	}
	calls := map[string]map[string][]string{}
	for i, o := range personal.Outputs {
		if int(o.Row) != i+1 || o.Name == "" || o.Constant == "" || o.Control == "" || o.Leak == "" {
			t.Errorf("row %d of the outputs is not whole", i+1)
		}
		if o.Suite == "" {
			if o.Pending == "" {
				t.Errorf("output %d has no suite, and no part is named that brings it", o.Row)
			}
			continue
		}
		if calls[o.Suite] == nil {
			calls[o.Suite] = canaryCalls(t, o.Suite)
		}
		got := calls[o.Suite][o.Constant]
		leak := "Leak"
		if o.Leak == personal.LeakWritten {
			leak = "WriteLeak"
		}
		for _, method := range []string{"Collect", "Control", leak, "Verify"} {
			if !slices.Contains(got, method) {
				t.Errorf("output %d (%s): %s has no call of %s", o.Row, o.Name, o.Suite, method)
			}
		}
	}

	places := map[string]bool{}
	for _, p := range slices.Concat(personal.Places, personal.Elsewhere) {
		if places[p.ID] || p.ID == "" || p.Place == "" {
			t.Errorf("a place without an identifier of its own: %q", p.ID)
		}
		places[p.ID] = true
	}
	residual := map[string]bool{}
	for i, r := range personal.Residual {
		if want := "C-" + string(rune('1'+i)); r.ID != want || r.InClear == "" || r.FoundIn == "" || r.DecidedBy == "" {
			t.Errorf("row %d of the residual is not %s, whole", i+1, want)
		}
		residual[r.ID] = false
	}
	for i := 1; i <= 15; i++ {
		if !places["Q-"+itoa(i)] {
			t.Errorf("no place Q-%d", i)
		}
	}
	for _, p := range personal.Places {
		for _, outcome := range []string{p.Known, p.Unknown} {
			// An outcome may hold several: each row of the residual that it names is counted.
			for _, id := range residualRow.FindAllString(outcome, -1) {
				if _, ok := residual[id]; !ok {
					t.Errorf("%s names %s, which the residual does not hold", p.ID, id)
				}
				residual[id] = true
			}
		}
	}
	for id, named := range residual {
		if !named {
			t.Errorf("no place leaves a value in clear as %s", id)
		}
	}
}

// canaryRows are the lines that the guide of pseudonymization holds for the tables of the canary.
func canaryRows() []string {
	var rows []string
	for _, p := range personal.Places {
		rows = append(rows, "| "+p.ID+" | "+p.Place+" | "+p.Known+" | "+p.Unknown+" |")
	}
	for _, p := range personal.Elsewhere {
		rows = append(rows, "| "+p.ID+" | "+p.Place+" |")
	}
	for _, r := range personal.Residual {
		rows = append(rows, "| "+r.ID+" | "+r.InClear+" | "+r.FoundIn+" |")
	}
	for _, o := range personal.Outputs {
		suite := "none yet"
		if o.Suite != "" {
			suite = "`" + o.Suite + "`"
		}
		rows = append(rows, "| "+strconv.Itoa(int(o.Row))+" | "+o.Name+" | "+o.Control+" | "+o.Leak+" | "+suite+" |")
	}
	return rows
}

// T-R190: the tables of the guide are those of test/personal.
func TestPersonalCanaryTablesInTheGuide(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs/operations/pseudonymization.md"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	for _, row := range canaryRows() {
		if !slices.Contains(lines, row) {
			t.Errorf("the guide misses the row:\n%s", row)
		}
	}
}

// T-R190: the live measure calls real providers with real keys, so no job of CI builds or runs it.
func TestNoJobRunsTheLiveMeasure(t *testing.T) {
	t.Parallel()
	root := testutil.RepoRoot(t)
	err := filepath.WalkDir(filepath.Join(root, ".github"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			for _, forbidden := range []string{"-tags live", "-tags=live", "make live"} {
				if strings.Contains(line, forbidden) {
					t.Errorf("%s:%d runs the live measure", path, i+1)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
