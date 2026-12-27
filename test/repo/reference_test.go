package repo

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/internal/cli"
	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/outbox/schema"
)

// The completeness of the reference: what the code names, the reference names too. Each reader is given a
// made-up name that it must report.

// constValues returns the string values of the constants of a Go file whose names match re, in order.
func constValues(t *testing.T, rel string, re *regexp.Regexp) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root(t), rel), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if !re.MatchString(n.Name) || i >= len(vs.Values) {
					continue
				}
				if s, ok := stringLit(vs.Values[i]); ok {
					out = append(out, s)
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s has no constant that matches %s", rel, re)
	}
	return out
}

// The codes of an answer that Pandokos makes itself, by the surface that answers.
func adminCodes(t *testing.T) []string {
	return constValues(t, "internal/kernel/adminapi/adminapi.gen.go", regexp.MustCompile(`^ProblemCode[A-Z]`))
}

func modelCodes(t *testing.T) []string {
	return constValues(t, "internal/modules/llmgateway/family/family.go", regexp.MustCompile(`^Code[A-Z]`))
}

func brokeredCodes(t *testing.T) []string {
	return constValues(t, "internal/modules/credentialbroker/call/problem.go", regexp.MustCompile(`^Code[A-Z]`))
}

// codeRows returns the rows of the tables headed "Code | Status": the code to its cell of the status.
func codeRows(doc string) map[string]string {
	rows := map[string]string{}
	in := false
	for _, line := range strings.Split(doc, "\n") {
		if !strings.HasPrefix(line, "|") {
			in = false
			continue
		}
		cells := docTableCells(line)
		switch {
		case len(cells) > 1 && strings.Trim(cells[0], "` ") == "code" || len(cells) > 1 && cells[0] == "Code":
			in = cells[1] == "Status"
		case in && len(cells) > 1 && strings.HasPrefix(cells[0], "`"):
			rows[strings.Trim(cells[0], "`")] = cells[1]
		}
	}
	return rows
}

// without returns the names that are not keys of have.
func without[V any](names []string, have map[string]V) []string {
	var out []string
	for _, n := range names {
		if _, ok := have[n]; !ok {
			out = append(out, n)
		}
	}
	return out
}

func toSet(names []string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

// adminStatuses reads the status of each code of the administration API from its table of problems.
func adminStatuses(t *testing.T) map[string]string {
	t.Helper()
	values := map[string]string{}
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root(t), "internal/kernel/adminapi/adminapi.gen.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if vs, ok := n.(*ast.ValueSpec); ok && len(vs.Names) == 1 && len(vs.Values) == 1 {
			if s, ok := stringLit(vs.Values[0]); ok {
				values[vs.Names[0].Name] = s
			}
		}
		return true
	})
	out := map[string]string{}
	re := regexp.MustCompile(`adminapi\.(ProblemCode\w+):\s+\{(\d{3}),`)
	for _, m := range re.FindAllStringSubmatch(read(t, "internal/kernel/admin/problem.go"), -1) {
		out[values[m[1]]] = m[2]
	}
	return out
}

func TestReferenceCodes(t *testing.T) {
	for _, c := range []struct {
		surface, doc string
		codes        []string
	}{
		{"the administration API", "docs/reference/admin-api.md", adminCodes(t)},
		{"model calls", "docs/operations/gateway.md", modelCodes(t)},
		{"brokered calls", "docs/operations/connections.md", brokeredCodes(t)},
	} {
		t.Run(c.surface, func(t *testing.T) {
			rows := codeRows(read(t, c.doc))
			for _, code := range without(c.codes, rows) {
				t.Errorf("%s: no row of a table \"Code | Status\" has the code %s of %s", c.doc, code, c.surface)
			}
			if got := without([]string{"made_up_code"}, rows); !slices.Equal(got, []string{"made_up_code"}) {
				t.Errorf("a made-up code is not reported: %v", got)
			}
		})
	}
	t.Run("the status of the administration API is the code's", func(t *testing.T) {
		rows := codeRows(read(t, "docs/reference/admin-api.md"))
		statuses := adminStatuses(t)
		for _, code := range adminCodes(t) {
			if got, ok := rows[code]; ok && got != statuses[code] {
				t.Errorf("admin-api.md: %s has the status %q, the code answers %q", code, got, statuses[code])
			}
		}
	})
}

// eventTypeNames are the types of the kernel and of every module.
func eventTypeNames() []string {
	all := schema.Types()
	for _, m := range composition.Declared() {
		all = append(all, m.EventTypes()...)
	}
	return outbox.Types(all)
}

func TestReferenceEvents(t *testing.T) {
	named := toSet(setOf(read(t, "docs/reference/events.md")))
	for _, typ := range without(eventTypeNames(), named) {
		t.Errorf("docs/reference/events.md does not name the event type %s", typ)
	}
	made := "io.pandokos.made.up.v1"
	if got := without([]string{made}, named); !slices.Equal(got, []string{made}) {
		t.Errorf("a made-up event type is not reported: %v", got)
	}
}

// expandAlternatives reads "a b|c d|e" as "a b", "a c d" and "a e": the words before the first one with a bar
// are shared, and what follows is a list of alternatives of one or more words.
func expandAlternatives(words []string) [][]string {
	for i, w := range words {
		if strings.Contains(w, "|") {
			var out [][]string
			for _, alt := range strings.Split(strings.Join(words[i:], " "), "|") {
				out = append(out, slices.Concat(words[:i], strings.Fields(alt)))
			}
			return out
		}
	}
	return [][]string{words}
}

// usageText is the constant that "pandokos help" prints.
func usageText(t *testing.T) string {
	t.Helper()
	return constValues(t, "cmd/pandokos/usage.go", regexp.MustCompile(`^usage$`))[0]
}

var reUsageEnd = regexp.MustCompile(`\s{2,}|\s[\[\(\-"A-Z]`)

// helpCommands are the commands a help text names: its lines of two spaces and a lower-case word, up to the
// first flag, argument or description.
func helpCommands(text string) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if len(line) < 3 || line[:2] != "  " || line[2] < 'a' || line[2] > 'z' {
			continue
		}
		head := line[2:]
		if at := reUsageEnd.FindStringIndex(head); at != nil {
			head = head[:at[0]]
		}
		for _, c := range expandAlternatives(strings.Fields(head)) {
			out[strings.Join(c, " ")] = true
		}
	}
	return out
}

var (
	reCodeSpan   = regexp.MustCompile("`([^`]*)`")
	reParens     = regexp.MustCompile(` ?\([^()]*\)`)
	reListJoiner = regexp.MustCompile(`^\s*(,|and|or|, and|, or|/)?\s*$`)
	reColumnHead = regexp.MustCompile("^Command \\(`pandokos ([a-z -]+) …`\\)$")
)

// commandsIn marks the commands of all that a piece of code names in full, the longest first at each word.
func commandsIn(code string, all, found map[string]bool) {
	for _, words := range expandAlternatives(strings.Fields(code)) {
		for i := 0; i < len(words); {
			step := 1
			for n := 3; n > 0; n-- {
				if i+n > len(words) {
					continue
				}
				c := strings.Join(words[i:i+n], " ")
				// One word alone is a command only where a command starts.
				if all[c] && (n > 1 || i == 0 || words[i-1] == "pandokos") {
					found[c], step = true, n
					break
				}
			}
			i += step
		}
	}
}

// guideCommands are the commands of all that a document names with their group: in a fenced block, in a code
// span, in a list of spans that continues one ("`key list`, `create`") and in a column whose heading gives
// the group ("Command (`pandokos pseudonymization …`)").
func guideCommands(doc string, all map[string]bool) map[string]bool {
	found := map[string]bool{}
	fence := false
	column, group := -1, ""
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence
			continue
		}
		if fence {
			commandsIn(line, all, found)
			continue
		}
		if !strings.HasPrefix(line, "|") {
			column = -1
		} else {
			cells := docTableCells(line)
			head := false
			for i, c := range cells {
				if m := reColumnHead.FindStringSubmatch(c); m != nil {
					column, group, head = i, m[1], true
				}
			}
			if !head && column >= 0 && column < len(cells) && !strings.HasPrefix(cells[column], "none") {
				for _, m := range reCodeSpan.FindAllStringSubmatch(cells[column], -1) {
					commandsIn(group+" "+m[1], all, found)
				}
			}
		}
		for _, m := range reCodeSpan.FindAllStringSubmatch(line, -1) {
			commandsIn(m[1], all, found)
		}
		continuedCommands(line, all, found)
	}
	return found
}

// continuedCommands reads the spans of a line without its parentheticals: after a span that is a command of a
// group, the next spans of the same list are commands of that group.
func continuedCommands(line string, all, found map[string]bool) {
	for {
		next := reParens.ReplaceAllString(line, "")
		if next == line {
			break
		}
		line = next
	}
	spans := reCodeSpan.FindAllStringSubmatchIndex(line, -1)
	var base []string
	for i, at := range spans {
		words := strings.Fields(strings.TrimPrefix(line[at[2]:at[3]], "pandokos "))
		if i > 0 && base != nil && reListJoiner.MatchString(line[spans[i-1][1]:at[0]]) {
			continued := false
			for _, w := range expandAlternatives(words) {
				for _, c := range [][]string{slices.Concat(base, w), slices.Concat(base[:1], w)} {
					if s := strings.Join(c, " "); all[s] {
						found[s], continued = true, true
					}
				}
			}
			if continued {
				continue
			}
		}
		base = nil
		for _, w := range expandAlternatives(words) {
			for n := min(3, len(w)); n > 1 && base == nil; n-- {
				if all[strings.Join(w[:n], " ")] {
					base = w[:n-1]
				}
			}
		}
	}
}

// commandGuides are the documents where a reader looks for a command.
func commandGuides(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, dir := range []string{"docs/operations", "docs/reference"} {
		files, err := filepath.Glob(filepath.Join(root(t), dir, "*.md"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s has no document: %v", dir, err)
		}
		for _, f := range files {
			out = append(out, relPath(t, f))
		}
	}
	return out
}

func TestReferenceCommands(t *testing.T) {
	commands := cli.Commands()
	all := toSet(commands)
	t.Run("the help", func(t *testing.T) {
		help := helpCommands(usageText(t))
		for _, c := range without(commands, help) {
			t.Errorf("the help does not name the command %q", c)
		}
		if got := without([]string{"key made-up"}, help); len(got) != 1 {
			t.Errorf("a made-up command is not reported: %v", got)
		}
	})
	t.Run("the guides", func(t *testing.T) {
		found := map[string]bool{}
		for _, doc := range commandGuides(t) {
			for c := range guideCommands(read(t, doc), all) {
				found[c] = true
			}
		}
		for _, c := range without(commands, found) {
			t.Errorf("no guide or reference names the command %q with its group", c)
		}
		if got := without([]string{"key made-up"}, found); len(got) != 1 {
			t.Errorf("a made-up command is not reported: %v", got)
		}
	})
	t.Run("the readers", func(t *testing.T) {
		help := helpCommands("  key list|create\n  limit list|time-zone get|time-zone set [--tenant T]\n  serve [--config FILE]   Start\n                                   key revoke\nkey get\n")
		if want := []string{"key create", "key list", "limit list", "limit time-zone get", "limit time-zone set", "serve"}; !slices.Equal(sortedKeys(help), want) {
			t.Errorf("the help reader gives %q, want %q", sortedKeys(help), want)
		}
		some := toSet([]string{"key list", "key create", "key get", "organization key list", "organization key create",
			"usage report", "organization usage report", "audit list", "audit head", "export", "price-list currency get", "price-list currency set",
			"pseudonymization policy get"})
		for _, c := range []struct {
			doc  string
			want []string
		}{
			{"`pandokos key list|create`", []string{"key create", "key list"}},
			{"| `organization key list`, `create` (`--key-out`) |", []string{"organization key create", "organization key list"}},
			{"`audit list`, `head`, `export`", []string{"audit head", "audit list", "export"}},
			{"`price-list currency get`, `set`", []string{"price-list currency get", "price-list currency set"}},
			{"```\npandokos organization usage report --month 2026-01\n```", []string{"organization usage report"}},
			{"| Command (`pandokos pseudonymization …`) |\n|---|\n| `policy get` |", []string{"pseudonymization policy get"}},
			// Refused: a subcommand without its group, a list that something else interrupts, prose outside code,
			// and the column after its table ends.
			{"`create` a key, `get` it", nil},
			{"`key list` shows them; then `create` one", []string{"key list"}},
			{"a key list is long", nil},
			{"| Command (`pandokos pseudonymization …`) |\n|---|\n\n| `policy get` |", nil},
		} {
			if got := sortedKeys(guideCommands(c.doc, some)); !slices.Equal(got, c.want) && len(got)+len(c.want) > 0 {
				t.Errorf("%q: the reader gives %q, want %q", c.doc, got, c.want)
			}
		}
	})
}

// chartValues are the values of values.schema.json: its leaves. "config" is one value, the configuration file
// of Pandokos, whose keys are those of the configuration reference.
func chartValues(t *testing.T) []string {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(read(t, "deploy/helm/pandokos/values.schema.json")), &doc); err != nil {
		t.Fatal(err)
	}
	defs, _ := doc["$defs"].(map[string]any)
	var out []string
	var walk func(node map[string]any, path string)
	walk = func(node map[string]any, path string) {
		if ref, ok := node["$ref"].(string); ok {
			node, _ = defs[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any)
		}
		props, _ := node["properties"].(map[string]any)
		if len(props) == 0 || path == "config" {
			out = append(out, path)
			return
		}
		for name, p := range props {
			walk(p.(map[string]any), strings.TrimPrefix(path+"."+name, "."))
		}
	}
	walk(doc, "")
	sort.Strings(out)
	return out
}

var (
	reCommentedValue = regexp.MustCompile(`^( *)# ( *)([A-Za-z][A-Za-z0-9]*):( .*)?$`)
	reValueLine      = regexp.MustCompile(`^( *)([A-Za-z][A-Za-z0-9]*):( .*)?$`)
)

// shownValues are the paths a values file shows, set or in a commented block ("# key:", indented as the key
// would be).
func shownValues(t *testing.T, text string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	var parsed any
	if err := yaml.Unmarshal([]byte(text), &parsed); err != nil {
		t.Fatal(err)
	}
	var walk func(n any, path string)
	walk = func(n any, path string) {
		out[path] = true
		if m, ok := n.(map[string]any); ok {
			for k, v := range m {
				walk(v, strings.TrimPrefix(path+"."+k, "."))
			}
		}
	}
	walk(parsed, "")
	type key struct {
		indent int
		name   string
	}
	push := func(stack []key, k key) []key {
		for len(stack) > 0 && stack[len(stack)-1].indent >= k.indent {
			stack = stack[:len(stack)-1]
		}
		return append(slices.Clip(stack), k)
	}
	var set, commented []key
	for _, line := range strings.Split(text, "\n") {
		if m := reValueLine.FindStringSubmatch(line); m != nil {
			set = push(set, key{len(m[1]), m[2]})
			commented = set
		} else if m := reCommentedValue.FindStringSubmatch(line); m != nil {
			commented = push(commented, key{len(m[1]) + len(m[2]), m[3]})
			var names []string
			for _, k := range commented {
				names = append(names, k.name)
			}
			out[strings.Join(names, ".")] = true
		}
	}
	return out
}

func TestReferenceChartValues(t *testing.T) {
	const file = "deploy/helm/pandokos/values.yaml"
	values := chartValues(t)
	t.Logf("%d values", len(values))
	shown := shownValues(t, read(t, file))
	for _, v := range without(values, shown) {
		t.Errorf("%s does not show the value %s", file, v)
	}
	if got := without([]string{"kek.madeUp"}, shown); len(got) != 1 {
		t.Errorf("a made-up value is not reported: %v", got)
	}
	got := shownValues(t, "a:\n  b: 1\n  # c:\n  #   d: \"\"\n  # Note: prose is no key of b.\ne: {}\n")
	for path, want := range map[string]bool{"a.b": true, "a.c.d": true, "a.d": false, "e": true, "c": false} {
		if got[path] != want {
			t.Errorf("the reader of a values file: %s shown is %v, want %v", path, got[path], want)
		}
	}
}
