package repo

import (
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/cli"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/telemetry"
)

var updateStable = flag.Bool("update-stable", false, "add the names of the code to test/repo/testdata/stable-1.0.txt")

const stableFile = "test/repo/testdata/stable-1.0.txt"

const stableHeader = `# The names that 1.x keeps: none of them is removed or renamed before 2.0 (docs/reference/stability.md).
# TestStableNames fails when a line of this file is not in the code. It holds names, not their meaning.
# A new minor adds its names with: go test ./test/repo/ -run TestStableNames -update-stable
# Lines are never removed or edited before 2.0.
#
# Not promised, so not listed:
`

// notStable are names of the code that the stability page excludes.
var notStable = map[string]string{
	"config credential-broker.private_networks":            "deprecated from its first release",
	"variable PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS": "deprecated from its first release",
}

// warnLines are the messages of the log reference of level warn and above that the code writes. A message
// that the code only writes below warn is not among them, whatever the reference says.
func warnLines(t *testing.T) []string {
	t.Helper()
	high, low := map[string]bool{}, map[string]bool{}
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root(t), dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				args, into := call.Args, high
				switch strings.TrimSuffix(sel.Sel.Name, "Context") {
				case "Warn", "Error":
				case "Debug", "Info":
					into = low
				default:
					return true
				}
				if strings.HasSuffix(sel.Sel.Name, "Context") && len(args) > 0 {
					args = args[1:]
				}
				if len(args) > 0 {
					if msg, ok := stringLit(args[0]); ok {
						into[msg] = true
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	literals := stringLiterals(t, "cmd", "internal")
	reRow := regexp.MustCompile("(?m)^### `(.+)`\n\nLevel: (.+)$")
	var out []string
	for _, m := range reRow.FindAllStringSubmatch(read(t, "docs/reference/logs.md"), -1) {
		msg, level := m[1], m[2]
		if !strings.Contains(level, "warn") && !strings.Contains(level, "error") {
			continue
		}
		// The lines of net/http's error log have no literal in the product.
		written := msg == "http: *" || literals[msg] != nil
		if written && (high[msg] || !low[msg]) {
			out = append(out, msg)
		}
	}
	return out
}

// codeNames are the names of the code, one for each line of the file: the kind and the name.
func codeNames(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	add := func(kind string, names ...string) {
		for _, n := range names {
			out[kind+" "+n] = true
		}
	}
	for _, op := range adminapi.Operations {
		add("operation", op.Method+" "+op.Path+" "+op.ID)
	}
	add("code admin", adminCodes(t)...)
	add("code model", modelCodes(t)...)
	add("code brokered", brokeredCodes(t)...)
	for _, p := range authz.Catalogue() {
		add("permission", p.Name)
	}
	add("variable", "PANDOKOS_CONFIG", "PANDOKOS_CLI_SERVER", "PANDOKOS_CLI_KEY_FILE", "PANDOKOS_CLI_CA_FILE")
	for _, k := range config.Keys() {
		add("config", k.Name)
		add("variable", k.Env)
	}
	for _, m := range telemetry.Catalogue() {
		add("metric", m.Name+" "+m.Unit)
	}
	add("log", warnLines(t)...)
	// The commands of the API client, and those of the process itself, which only the help lists.
	add("command", cli.Commands()...)
	add("command", slices.Collect(maps.Keys(helpCommands(usageText(t))))...)
	add("value", chartValues(t)...)
	add("event", eventTypeNames()...)
	return out
}

// stableKinds start the lines of the file.
var stableKinds = []string{"operation", "code admin", "code model", "code brokered", "permission", "config", "variable",
	"metric", "log", "command", "value", "event"}

func stableLines(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// TestStableNames: every line of the file of stable names is a name of the code. Additions to the
// code pass.
func TestStableNames(t *testing.T) {
	code := codeNames(t)
	for name := range notStable {
		if !code[name] {
			t.Errorf("notStable names %q, which is not in the code", name)
		}
	}
	path := filepath.Join(root(t), stableFile)
	if *updateStable {
		b, err := os.ReadFile(path) //nolint:gosec // a file of the repository
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		all := toSet(stableLines(string(b)))
		for name := range code {
			if _, excluded := notStable[name]; !excluded {
				all[name] = true
			}
		}
		text := stableHeader
		for _, name := range sortedKeys(notStable) {
			text += "#   " + name + ": " + notStable[name] + "\n"
		}
		text += strings.Join(sortedKeys(all), "\n") + "\n"
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil { //nolint:gosec // a file of the repository
			t.Fatal(err)
		}
	}
	text := read(t, stableFile)
	listed := stableLines(text)
	for _, name := range without(listed, code) {
		t.Errorf("%s: %q is promised until 2.0 and is not in the code", stableFile, name)
	}
	if !slices.IsSorted(listed) || len(toSet(listed)) != len(listed) {
		t.Errorf("%s is not sorted, or lists a name twice", stableFile)
	}
	for name, reason := range notStable {
		if slices.Contains(listed, name) {
			t.Errorf("%s lists %q, which is excluded: %s", stableFile, name, reason)
		}
		if !strings.Contains(text, "#   "+name+": "+reason) {
			t.Errorf("%s does not say that %q is excluded", stableFile, name)
		}
	}
	for _, kind := range stableKinds {
		var one string
		for _, l := range listed {
			if strings.HasPrefix(l, kind+" ") {
				one = l
				break
			}
		}
		if one == "" {
			t.Errorf("%s has no line of the kind %q", stableFile, kind)
			continue
		}
		t.Run("a name that is taken out: "+kind, func(t *testing.T) {
			less := maps.Clone(code)
			delete(less, one)
			if got := without(listed, less); !slices.Contains(got, one) || len(got) != len(without(listed, code))+1 {
				t.Errorf("without %q the check reports %q", one, got)
			}
		})
	}
}
