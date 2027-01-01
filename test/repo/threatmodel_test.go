package repo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// mdTable returns the rows of the first Markdown table of text whose header row is exactly header
// (cells trimmed), without the header and the separator; nil when there is none.
func mdTable(text string, header ...string) [][]string {
	lines := strings.Split(text, "\n")
	for i := 0; i+1 < len(lines); i++ {
		if !equalCells(mdCells(lines[i]), header) || !isSeparator(lines[i+1]) {
			continue
		}
		rows := [][]string{}
		for _, l := range lines[i+2:] {
			if !strings.HasPrefix(strings.TrimSpace(l), "|") {
				break
			}
			rows = append(rows, mdCells(l))
		}
		return rows
	}
	return nil
}

// mdCells splits a table row into trimmed cells; an escaped bar (\|) stays in its cell.
func mdCells(line string) []string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "|") {
		return nil
	}
	line = strings.TrimSuffix(strings.TrimPrefix(line, "|"), "|")
	const placeholder = "\x00"
	parts := strings.Split(strings.ReplaceAll(line, `\|`, placeholder), "|")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(strings.ReplaceAll(p, placeholder, "|"))
	}
	return parts
}

func isSeparator(line string) bool {
	cells := mdCells(line)
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		if strings.Trim(c, "-: ") != "" || !strings.Contains(c, "-") {
			return false
		}
	}
	return true
}

func equalCells(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

var backtickRE = regexp.MustCompile("`([^`]*)`")

// backticked returns the texts between back quotes in a cell.
func backticked(cell string) []string {
	var out []string
	for _, m := range backtickRE.FindAllStringSubmatch(cell, -1) {
		out = append(out, m[1])
	}
	return out
}

// testFunctions maps "package.Function" to the files that declare a top-level Test… or Fuzz…
// function of that name, for every _test.go file under internal, test and cmd; the package is the
// last element of the directory, "main" for cmd/pandokos. Build tags are ignored (go/parser).
func testFunctions(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, top := range []string{"internal", "test", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root(t), top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root(t), path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			pkg := filepath.Base(filepath.Dir(rel))
			if rel == "cmd/pandokos/"+filepath.Base(rel) {
				pkg = "main"
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv != nil {
					continue
				}
				if strings.HasPrefix(fn.Name.Name, "Test") || strings.HasPrefix(fn.Name.Name, "Fuzz") {
					out[pkg+"."+fn.Name.Name] = append(out[pkg+"."+fn.Name.Name], rel)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for k := range out {
		sort.Strings(out[k])
	}
	return out
}

const modelFile = "docs/architecture/security-model.md"

// reviewedCommits holds the commit that a review record read, for the records that TestThreatModelReview reads.
var reviewedCommits = map[string]string{
	"threat-model-review-2026-12e.md": "d845e53c35ea3ef05eef62a2cdb95c8b7038bfaf", // the assessment of sprint 10.2
	"threat-model-review-2026-12f.md": "3483e1f3306c4336413144edf1d8e07e4f338645", // the short record of sprint 10.3
	"threat-model-review-2027-01.md":  "084458d9e97b21432ec8b6650203c2c5fd2598ee", // the review of sprint 17.4, its first pass
}

// addedBy names the record with which an identifier entered the model, for those newer than the assessment: no older
// record can have a row for it.
var addedBy = map[string]string{"TM-159": "threat-model-review-2027-01.md"}

// newestReview returns the path of the newest review record (the lexically greatest file name of
// docs/architecture/threat-model-review-*.md), relative to the root.
func newestReview(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root(t), "docs", "architecture", "threat-model-review-*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no review record docs/architecture/threat-model-review-*.md (%v)", err)
	}
	sort.Strings(files)
	rel, err := filepath.Rel(root(t), files[len(files)-1])
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(rel)
}

// tableOf returns the rows of the first table of text whose header starts with the cells given
// (further columns are allowed), the header included in header.
func tableOf(text string, start ...string) (header []string, rows [][]string) {
	lines := strings.Split(text, "\n")
	for i := 0; i+1 < len(lines); i++ {
		cells := mdCells(lines[i])
		if len(cells) < len(start) || !isSeparator(lines[i+1]) || !equalCells(cells[:len(start)], start) {
			continue
		}
		for _, l := range lines[i+2:] {
			if !strings.HasPrefix(strings.TrimSpace(l), "|") {
				break
			}
			rows = append(rows, mdCells(l))
		}
		return cells, rows
	}
	return nil, nil
}

// consecutive checks that the identifiers of the first column are prefix-1 to prefix-n with no
// hole (zero-padded to width digits), at least min of them, and returns them.
func consecutive(t *testing.T, what, prefix string, width, min int, rows [][]string) []string {
	t.Helper()
	var ids []string
	for i, r := range rows {
		want := prefix + fmt.Sprintf("%0*d", width, i+1)
		if len(r) == 0 || r[0] != want {
			got := ""
			if len(r) > 0 {
				got = r[0]
			}
			t.Errorf("%s: row %d is %q, want %q (identifiers are unique and consecutive)", what, i+1, got, want)
			continue
		}
		ids = append(ids, want)
	}
	if len(ids) < min {
		t.Errorf("%s: %d rows, at least %d (a row of the model is never deleted)", what, len(ids), min)
	}
	return ids
}

// modelIdentifiers reads the three identifier tables of the security model: boundaries, statements
// and threats, each with the columns ID, a name, Controls, Code and Proof.
func modelIdentifiers(t *testing.T) (boundaries, statements, threats [][]string, text string) {
	t.Helper()
	text = read(t, modelFile)
	for _, c := range []struct {
		name  string
		rows  *[][]string
		first string
	}{
		{"Boundary", &boundaries, "TB-"}, {"Statement", &statements, "TS-"}, {"Threat", &threats, "TM-"},
	} {
		header := []string{"ID", c.name, "Controls", "Code", "Proof"}
		if *c.rows = mdTable(text, header...); *c.rows == nil {
			t.Errorf("%s has no table with the header | %s |", modelFile, strings.Join(header, " | "))
		}
	}
	return
}

var proofRE = regexp.MustCompile(`^[a-z][a-z0-9]*\.(Test|Fuzz)[A-Za-z0-9_]*$`)

// TestThreatModelTraceability is T-R89 (sprint 12.2, section 5.4): the security model has its
// tables with their headers; identifiers are unique and consecutive; every path of Code exists;
// every name of Proof resolves to exactly one Test or Fuzz function declared in a _test.go file of
// a directory whose last element is the package name; every row of the parser table names a
// function that exists and a fuzz target that exists; the status line links the newest record.
func TestThreatModelTraceability(t *testing.T) {
	boundaries, statements, threats, text := modelIdentifiers(t)
	consecutive(t, "boundaries", "TB-", 1, 19, boundaries)
	consecutive(t, "statements", "TS-", 1, 3, statements)
	consecutive(t, "threats", "TM-", 2, 151, threats)

	tests := testFunctions(t)
	check := func(kind string, rows [][]string) {
		for _, r := range rows {
			if len(r) != 5 {
				t.Errorf("%s row %v: %d cells, want 5", kind, r, len(r))
				continue
			}
			id := r[0]
			code := backticked(r[3])
			if len(code) < 1 || len(code) > 3 {
				t.Errorf("%s: %d paths in Code, want 1 to 3", id, len(code))
			}
			for _, p := range code {
				if _, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(p))); err != nil {
					t.Errorf("%s: Code names %s, which does not exist", id, p)
				}
			}
			proof := backticked(r[4])
			if len(proof) < 1 || len(proof) > 6 {
				t.Errorf("%s: %d tests in Proof, want 1 to 6", id, len(proof))
			}
			for _, p := range proof {
				switch files := tests[p]; {
				case !proofRE.MatchString(p):
					t.Errorf("%s: Proof names %q, which is not package.TestName or package.FuzzName", id, p)
				case len(files) == 0:
					t.Errorf("%s: Proof names %s, which no _test.go file declares", id, p)
				case len(files) > 1:
					t.Errorf("%s: Proof names %s, which %d files declare: %v", id, p, len(files), files)
				}
			}
		}
	}
	check("boundary", boundaries)
	check("statement", statements)
	check("threat", threats)

	t.Run("the status line links the newest record", func(t *testing.T) {
		var status string
		for _, l := range strings.Split(text, "\n") {
			if strings.HasPrefix(l, "- Status: ") {
				status = l
				break
			}
		}
		newest := filepath.Base(newestReview(t))
		re := regexp.MustCompile(`^- Status: reviewed against the code on \d{4}-\d{2}-\d{2} \((sprint \d+\.\d+|release v\d+\.\d+\.\d+)\)`)
		if !re.MatchString(status) {
			t.Errorf("the status line is %q: want \"- Status: reviewed against the code on <date> (sprint N.N or release vX.Y.Z): [review record](...)\"", status)
		}
		if !strings.Contains(status, "]("+newest+")") {
			t.Errorf("the status line does not link the newest record %s: %q", newest, status)
		}
	})

	t.Run("the parsers that read from the network", func(t *testing.T) {
		if !strings.Contains(text, "\n## Parsers that read from the network") {
			t.Fatal("the model has no section 'Parsers that read from the network'")
		}
		if !strings.Contains(text, "\n## Reviews") {
			t.Error("the model has no last section 'Reviews'")
		}
	})
}

// declaredFunctions maps "package.Name" (a function or a method) to the non-test files of a
// directory under internal, test or cmd whose last element is the package that declare it.
func declaredFunctions(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, top := range []string{"internal", "test", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root(t), top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root(t), path)
			pkg := filepath.Base(filepath.Dir(rel))
			if filepath.ToSlash(filepath.Dir(rel)) == "cmd/pandokos" {
				pkg = "main"
			}
			for _, decl := range file.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok {
					out[pkg+"."+fn.Name.Name] = append(out[pkg+"."+fn.Name.Name], filepath.ToSlash(rel))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// makefileFuzzRuns returns the fuzz commands of the Makefile as "package.FuzzName" with the
// directory of each.
func makefileFuzzRuns(t *testing.T) map[string]string {
	t.Helper()
	makefile := read(t, "Makefile")
	i := strings.Index(makefile, "\nfuzz:")
	if i < 0 {
		t.Fatal("the Makefile has no fuzz target")
	}
	block := makefile[i+1:]
	if j := strings.Index(block, "\n\n"); j >= 0 {
		block = block[:j]
	}
	runs := map[string]string{}
	re := regexp.MustCompile(`go test (\./[^ ]+) .*-fuzz '\^(Fuzz[A-Za-z0-9_]+)\$\$'`)
	for _, m := range re.FindAllStringSubmatch(block, -1) {
		dir := strings.TrimSuffix(strings.TrimPrefix(m[1], "./"), "/")
		pkg := filepath.Base(dir)
		if dir == "cmd/pandokos" {
			pkg = "main"
		}
		runs[pkg+"."+m[2]] = dir
	}
	return runs
}

// TestNetworkParsersAreFuzzed is T-R91: every row of the parser table of the model names a
// function that exists in the package it names and a fuzz target that exists and runs in make fuzz;
// every fuzz target of the Makefile is in the table.
func TestNetworkParsersAreFuzzed(t *testing.T) {
	text := read(t, modelFile)
	rows := mdTable(text, "Input", "Parser", "Fuzz target")
	if len(rows) == 0 {
		t.Fatalf("%s has no table with the header | Input | Parser | Fuzz target |", modelFile)
	}
	tests := testFunctions(t)
	declared := declaredFunctions(t)
	runs := makefileFuzzRuns(t)
	listed := map[string]bool{}
	for _, r := range rows {
		if len(r) != 3 {
			t.Errorf("row %v: %d cells, want 3", r, len(r))
			continue
		}
		parsers := backticked(r[1])
		if len(parsers) == 0 {
			t.Errorf("%q names no parser in back quotes", r[0])
		}
		for _, p := range parsers {
			if !strings.Contains(p, ".") {
				continue // a part of speech, not a function: `package.Function` names are the ones checked
			}
			if len(declared[p]) == 0 {
				t.Errorf("%q: the parser %s is declared by no function of that package", r[0], p)
			}
		}
		targets := backticked(r[2])
		if len(targets) == 0 {
			t.Errorf("%q names no fuzz target", r[0])
		}
		for _, f := range targets {
			listed[f] = true
			files := tests[f]
			switch {
			case !strings.Contains(f, ".Fuzz"):
				t.Errorf("%q: %s is not a fuzz target (package.FuzzName)", r[0], f)
			case len(files) != 1:
				t.Errorf("%q: the fuzz target %s is declared by %d files", r[0], f, len(files))
			default:
				dir := runs[f]
				if dir == "" {
					t.Errorf("%q: the fuzz target %s is not run by make fuzz", r[0], f)
				} else if filepath.ToSlash(filepath.Dir(files[0])) != dir {
					t.Errorf("%q: %s is declared in %s and make fuzz runs it in %s", r[0], f, filepath.Dir(files[0]), dir)
				}
			}
		}
	}
	var missing []string
	for f := range runs {
		if !listed[f] {
			missing = append(missing, f)
		}
	}
	sort.Strings(missing)
	for _, f := range missing {
		t.Errorf("make fuzz runs %s, which the parser table of the model does not list", f)
	}
}

var (
	reviewStatusSet   = regexp.MustCompile(`^(proved|proved \(wording corrected\)|test added|fixed)(; residual accepted)?$`)
	reviewDecisionSet = map[string]bool{"fixed": true, "test added": true, "wording": true, "accepted": true, "deferred": true, "maintainer action": true, "withheld": true}
	hex40             = regexp.MustCompile(`^[0-9a-f]{40}$`)
	isoDate           = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)
)

// closingWords names a closing commit that the record is part of.
var closingWords = regexp.MustCompile("^the commit that merges sprint \\d+\\.\\d+ into `main`$")

// noFindingsRE is the line of a record that continues another and found nothing.
var noFindingsRE = regexp.MustCompile(`(?m)^Findings: none\.?$`)

// reviewRecords returns the text of every review record by its file name.
func reviewRecords(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root(t), "docs", "architecture", "threat-model-review-*.md"))
	if err != nil {
		t.Fatal(err)
	}
	records := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		records[filepath.Base(f)] = string(b)
	}
	return records
}

// TestThreatModelReview is T-R90 (sprint 12.2, section 5.4) and T-R272 (sprint 10.3): the record of the assessment and
// the newest record, when it is another, have the form that reviewProblems checks and name the commit they read.
func TestThreatModelReview(t *testing.T) {
	boundaries, statements, threats, _ := modelIdentifiers(t)
	var identifiers []string
	for _, rows := range [][][]string{boundaries, statements, threats} {
		for _, r := range rows {
			if len(r) > 0 {
				identifiers = append(identifiers, r[0])
			}
		}
	}
	records, tests := reviewRecords(t), testFunctions(t)
	names := []string{filepath.Base(assessmentRecord(t)), filepath.Base(newestReview(t))}
	for _, name := range slices.Compact(names) {
		t.Run(name, func(t *testing.T) {
			known := slices.DeleteFunc(slices.Clone(identifiers), func(id string) bool { return addedBy[id] > name })
			for _, p := range reviewProblems(name, records, known, tests) {
				t.Error(p)
			}
			if want := reviewedCommits[name]; !hex40.MatchString(want) {
				t.Errorf("reviewedCommits does not name the commit that %s read", name)
			} else if !strings.Contains(records[name], "\n- Reviewed commit: `"+want+"`\n") {
				t.Errorf("Reviewed commit is not %s", want)
			}
		})
	}
}

// TestReviewFormRefuses runs reviewProblems on two small records, a full one and one that continues it, each broken in
// one way at a time.
func TestReviewFormRefuses(t *testing.T) {
	const full, short = "threat-model-review-2026-01.md", "threat-model-review-2026-02.md"
	good := map[string]string{full: read(t, "test/repo/testdata/review/full.md"), short: read(t, "test/repo/testdata/review/short.md")}
	identifiers := []string{"TB-1", "TS-1", "TM-01", "TM-02"}
	tests := map[string][]string{"repo.TestThreatModelReview": {"threatmodel_test.go"}}
	for name := range good {
		if p := reviewProblems(name, good, identifiers, tests); len(p) != 0 {
			t.Fatalf("the good record %s: %v", name, p)
		}
	}
	const (
		continues = "- Continues: [the full record](" + full + ")\n"
		found     = "| Finding | Decision | Shown by | Deferred to | Accepted by | What was found |\n|---|---|---|---|---|---|\n"
	)
	for _, c := range []struct{ name, changed, old, new, checked, want string }{
		{"an identifier in neither", full, "| TM-01 | fixed | - |\n", "", short, "TM-01"},
		{"an identifier that a full record lacks", full, "| TM-01 | fixed | - |\n", "", full, "TM-01"},
		{"a full record that a newer one completes", full, "| TM-02 | proved; residual accepted | - |\n", "", full, "TM-02"},
		{"no line on the record it continues", short, continues, "", short, "TM-01"},
		{"a record that does not exist", short, "](" + full + ")", "](threat-model-review-2025-01.md)", short, "threat-model-review-2025-01.md"},
		{"no link to a record", short, "[the full record](" + full + ")", "the full record", short, "Continues"},
		{"a record that continues itself", short, "](" + full + ")", "](" + short + ")", short, "older"},
		{"a record that continues another one", full, "- Reviewed by:", "- Continues: [r](threat-model-review-2025-01.md)\n- Reviewed by:", short, "full record"},
		{"no row at all", short, "| TM-02 | proved; residual accepted | - |\n", "", short, "Status"},
		{"an unknown identifier", short, "| TM-02 |", "| TM-03 |", short, "TM-03"},
		{"an unknown status", short, "| proved; residual accepted |", "| as before |", short, "TM-02"},
		{"no findings and no line that says so", short, "Findings: none", "Nothing.", short, "Findings: none"},
		{"the line and a finding", short, "Findings: none", "Findings: none\n\n" + found + "| F-3 | accepted | A sentence | - | 2026-02-10 | A limit |", short, "Findings: none"},
		{"a full record with no findings", full, "## Findings\n", "## Findings\n\nFindings: none\n", full, "Findings: none"},
		{"a finding with a number that is taken", short, "Findings: none", found + "| F-2 | accepted | A sentence | - | 2026-02-10 | A limit |", short, "F-3"},
		{"no supply chain", short, "## Supply chain", "## Parts", short, "Supply chain"},
		{"no commit", short, "`0123456789012345678901234567890123456789`", "the last one", short, "Reviewed commit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(good[c.changed], c.old) {
				t.Fatalf("the good record does not hold %q", c.old)
			}
			records := maps.Clone(good)
			records[c.changed] = strings.Replace(good[c.changed], c.old, c.new, 1)
			if problems := reviewProblems(c.checked, records, identifiers, tests); !strings.Contains(strings.Join(problems, "\n"), c.want) {
				t.Errorf("problems %q, want one about %q", problems, c.want)
			}
		})
	}
	t.Run("a finding of a record that continues another", func(t *testing.T) {
		records := maps.Clone(good)
		records[short] = strings.Replace(good[short], "Findings: none", found+"| F-3 | accepted | A sentence | - | 2026-02-10 | A limit |", 1)
		if p := reviewProblems(short, records, identifiers, tests); len(p) != 0 {
			t.Errorf("refused: %v", p)
		}
	})
}

// reviewProblems says what the record called name lacks of its form. It has its header fields and its sections; one status
// row for each identifier of the model and none more, from the closed set; one row for each finding with a decision from
// the closed set, a test that exists for every `fixed` and `test added` (every test named in "Shown by" must exist, once),
// a sprint or an issue for every `deferred` and an acceptance with a date for every `accepted`. The placeholder `pending
// (plan F5)` counts as empty, so the test is red until the maintainer has decided.
//
// A record with the line "- Continues: [...](record)" has rows only for the identifiers that it read again: the full
// record that it continues has the others. It says "Findings: none" when it has none.
func reviewProblems(name string, records map[string]string, identifiers []string, tests map[string][]string) (problems []string) {
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	text := records[name]
	field := func(text, field string) (string, bool) {
		for _, l := range strings.Split(text, "\n") {
			if v, ok := strings.CutPrefix(l, "- "+field+":"); ok {
				return strings.TrimSpace(v), true
			}
		}
		return "", false
	}
	needed := func(name string) string {
		v, ok := field(text, name)
		if !ok {
			bad("no line \"- %s: ...\"", name)
		}
		return v
	}
	statuses := func(text string) (ids, status []string) {
		_, rows := tableOf(text, "ID", "Status")
		for _, r := range rows {
			if len(r) >= 2 {
				ids, status = append(ids, r[0]), append(status, r[1])
			}
		}
		return ids, status
	}

	if v := needed("Date"); !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(v) {
		bad("Date %q is not a date", v)
	}
	if v := strings.Trim(needed("Reviewed commit"), "` "); !hex40.MatchString(v) {
		bad("Reviewed commit %q is not a 40-digit commit hash", v)
	}
	// A record that is merged with what it records cannot hold the hash of that commit: it names it in fixed words.
	if v := needed("Closing commit"); !hex40.MatchString(strings.Trim(v, "` ")) && !closingWords.MatchString(v) {
		bad("Closing commit %q is neither a 40-digit commit hash nor \"the commit that merges sprint N.N into `main`\"", v)
	}
	for _, name := range []string{"Reviewed by", "Risk"} {
		if v := needed(name); len(v) < 10 || strings.Contains(strings.ToLower(v), "pending") {
			bad("%s is %q", name, v)
		}
	}
	for _, h := range []string{"Method", "Findings", "Residual exposures", "Supply chain", "Not (reviewed|assessed)"} {
		if !regexp.MustCompile(`(?m)^#{2,3} .*` + h).MatchString(text) {
			bad("no section about %q", h)
		}
	}

	// The full record that this one continues, and the identifiers that have their row there.
	line, short := field(text, "Continues")
	elsewhere := map[string]bool{}
	if short {
		link := mdLinkRE.FindStringSubmatch(line)
		if link == nil {
			bad("Continues %q does not link a record", line)
		} else if base, ok := records[link[1]]; !ok {
			bad("Continues %s, which does not exist", link[1])
		} else if link[1] >= name {
			bad("Continues %s, which is not an older record", link[1])
		} else if _, again := field(base, "Continues"); again {
			bad("Continues %s, which is not a full record: it continues another", link[1])
		} else {
			ids, _ := statuses(base)
			for _, id := range ids {
				elsewhere[id] = true
			}
		}
	}

	ids, status := statuses(text)
	if len(ids) == 0 {
		bad("no table | ID | Status | ... | with a row")
	}
	got := map[string]bool{}
	for i, id := range ids {
		if got[id] {
			bad("%s: two rows", id)
		}
		got[id] = true
		if !slices.Contains(identifiers, id) {
			bad("%s: a row for an identifier the model does not have", id)
		}
		if !reviewStatusSet.MatchString(status[i]) {
			bad("%s: the status %q is not one of proved, proved (wording corrected), test added, fixed, each optionally followed by \"; residual accepted\"", id, status[i])
		}
	}
	for _, id := range identifiers {
		if !got[id] && !elsewhere[id] {
			bad("%s: no row in the record, nor in a full record that it continues", id)
		}
	}

	header, rows := tableOf(text, "Finding", "Decision")
	switch none := noFindingsRE.MatchString(text); {
	case none && (!short || len(rows) > 0):
		bad("the line \"Findings: none\" is for a record that continues another and has no finding")
	case none:
		return problems
	case len(rows) == 0:
		bad("no table | Finding | Decision | ... |; a record that continues another and has no finding says \"Findings: none\"")
		return problems
	}
	col := map[string]int{}
	for i, h := range header {
		col[h] = i
	}
	for _, name := range []string{"Shown by", "Deferred to", "Accepted by"} {
		if _, ok := col[name]; !ok {
			bad("the findings table has no column %q (header %v)", name, header)
			return problems
		}
	}
	cell := func(r []string, name string) string {
		if col[name] < len(r) {
			return strings.TrimSpace(r[col[name]])
		}
		return ""
	}
	empty := func(s string) bool {
		s = strings.ToLower(strings.TrimSpace(s))
		return s == "" || s == "-" || s == "n/a" || strings.Contains(s, "pending")
	}
	seen := map[string]bool{}
	for _, r := range rows {
		id := r[0]
		if !regexp.MustCompile(`^F-\d+$`).MatchString(id) {
			bad("a finding row with the identifier %q", id)
			continue
		}
		seen[id] = true
		decision := cell(r, "Decision")
		if !reviewDecisionSet[decision] {
			bad("%s: the decision %q is not one of fixed, test added, wording, accepted, deferred, maintainer action, withheld", id, decision)
		}
		shown := cell(r, "Shown by")
		// A withheld row shows nothing until its advisory is published (TestAssessmentRecord).
		if empty(shown) && decision != "withheld" {
			bad("%s: nothing shows the decision", id)
		}
		switch decision {
		case "fixed", "test added":
			named := 0
			for _, b := range backticked(shown) {
				if !proofRE.MatchString(b) {
					continue
				}
				named++
				if len(tests[b]) != 1 {
					bad("%s: %q names %s, which resolves to %d test functions, not exactly one", id, decision, b, len(tests[b]))
				}
			}
			if named == 0 {
				bad("%s: %q is shown by no test (package.TestName in back quotes)", id, decision)
			}
		case "deferred":
			if to := cell(r, "Deferred to"); !regexp.MustCompile(`sprint \d+\.\d+|#\d+`).MatchString(to) {
				bad("%s: deferred to %q, which is neither a sprint nor an issue", id, to)
			}
		case "accepted":
			by := cell(r, "Accepted by")
			if empty(by) || !isoDate.MatchString(by) {
				bad("%s: accepted, and the acceptance %q has no maintainer and no date (the placeholder pending (plan F5) is empty)", id, by)
			}
		}
	}
	// Findings are numbered across records: those of a record run on, with no hole, from the last finding of the records
	// before it, so that an F- identifier names one finding of one review.
	first := lastFinding(name, records) + 1
	for n := first; n < first+len(seen); n++ {
		if id := "F-" + strconv.Itoa(n); !seen[id] {
			bad("no row for %s: the findings run from F-%d with no hole", id, first)
		}
	}
	return problems
}

// lastFinding returns the greatest F- number of the records older than the one called name, or 0 when there is none.
func lastFinding(name string, records map[string]string) int {
	last := 0
	for other, text := range records {
		if other >= name {
			continue
		}
		_, rows := tableOf(text, "Finding", "Decision")
		for _, r := range rows {
			if n, err := strconv.Atoi(strings.TrimPrefix(r[0], "F-")); err == nil && n > last {
				last = n
			}
		}
	}
	return last
}

// The security assessment has a record with a form of its own. assessmentProblems says what a text
// lacks of it; the tests below run it on the record and on a small record of testdata that is
// broken in one way at a time.

func TestAssessmentFormRefuses(t *testing.T) {
	// The record while a finding is withheld, and the one after the advisories, which has the tables.
	records := map[bool]string{
		false: read(t, "test/repo/testdata/assessment/good.md"),
		true:  read(t, "test/repo/testdata/assessment/good-advisories-out.md"),
	}
	for out, text := range records {
		if p := assessmentProblems(text); len(p) != 0 {
			t.Fatalf("the good record, advisories out %v: %v", out, p)
		}
	}
	const withheld = "| F-58 | withheld | high | - | - | - | - | - |"
	type brokenRecord struct{ name, old, new, want string }
	whileWithheld := []brokenRecord{
		{"no limitation", "## Limitation", "## Caveat", "Limitation"},
		{"a section before the limitation", "## Limitation", "## Summary\n\n## Limitation", "first section"},
		{"other words", "it missed here too", "it may have missed here", "fixed words"},
		{"the reviewer without the phrase", "- Reviewed by: an automated reviewer that wrote none of the code", "- Reviewed by: a reviewer", "Reviewed by"},
		{"no outcome", "## Outcome", "## Result", "Outcome"},

		{"a withheld row with a proof", withheld, "| F-58 | withheld | high | - | `repo.TestX` | - | - | - |", "Shown by"},
		{"a withheld row with a description", withheld, "| F-58 | withheld | high | - | - | - | - | Something |", "What was found"},
		{"a withheld row with a release", withheld, "| F-58 | withheld | high | yes | - | - | - | - |", "Released"},
		{"a withheld finding named elsewhere", "A1, the first,", "A1, for F-58,", "F-58"},
		{"no withheld line", "- Withheld:", "- Kept:", "Withheld"},
		{"a wrong count", "Withheld: 1 finding", "Withheld: 2 findings", "Withheld"},
		{"no end of the wait", ", until the advisory published with v1.0.0", "", "until"},

		{"no severity", "| withheld | high |", "| withheld | - |", "severity"},
		{"an unknown severity", "| fixed | low |", "| fixed | minor |", "severity"},
		{"a critical finding accepted", "| fixed | low |", "| accepted | critical |", "accepted"},
		{"a high finding deferred", "| fixed | low |", "| deferred | high |", "deferred"},
		{"a medium finding accepted", "| fixed | low |", "| accepted | medium |", "accepted"},
		{"a medium finding accepted with a date only", "| F-59 | accepted | medium | yes | A sentence | - | accepted by the maintainer on 2026-12-26 |", "| F-59 | accepted | medium | yes | A sentence | - | 2026-12-26 |", "F-59"},
		{"a medium finding accepted with no date", "maintainer on 2026-12-26", "maintainer on that day", "F-59"},

		{"rows left out and not said", "Questions left out until the advisories: 1", "", "left out"},
		{"rows left out said twice", "Questions left out until the advisories: 1", "Questions left out until the advisories: 1\n\nQuestions left out until the advisories: 1", "left out"},
		{"no totals", "Totals, for all the areas together:", "Some totals:", "totals"},
		{"an area that is not listed", "- A7 Area\n", "", "A7"},
		{"a table of an area", "The areas that were assessed:", "### A2 Second\n\n| Question | Result | How, finding or reason |\n|---|---|---|\n| Can one? | held | read |\n\nThe areas that were assessed:", "no table by area"},
		{"a heading of an area", "- A3 Area", "### A3 Area", "no table by area"},
		{"figures of an area", "- A3 Area", "- A3 Area: 4 held", "A3"},
		{"an exposure with a word of its own", "| Two | TB-2 | 2026-11-24 | stated |", "| Two | TB-2 | 2026-11-24 | wider |", "one word"},
		{"a table of the limits", "Three limits, for all of them later.", "| Limit | This assessment |\n|---|---|\n| Three | as stated |", "limits"},

		{"no column of the check", "| Proof checked |", "| Checked |", "Proof checked"},
		{"an unknown check", "| proved | read |", "| proved | seen |", "TB-2"},

		{"no not-assessed section", "## Not assessed", "## Left out", "Not assessed"},
		{"no attack section", "## What was attacked", "## What was done", "What was attacked"},
	}
	advisoriesOut := []brokenRecord{
		{"rows left out with no withheld finding", "### A1 First", "Questions left out until the advisories: 1\n\n### A1 First", "left out"},
		{"an area not tried and not named", "- A2: no identity provider here.", "- Nothing.", "A2"},
		{"an area without a table", "### A16 Area", "### Last", "A16"},
		{"an unknown result", "| Can two? | broken |", "| Can two? | partly |", "partly"},
		{"a result with no reason", "| not tried | no identity provider here |", "| not tried | - |", "A2"},
		{"broken with no finding", "| broken | F-57 |", "| broken | yes |", "broken"},
	}
	for out, broken := range map[bool][]brokenRecord{false: whileWithheld, true: advisoriesOut} {
		good := records[out]
		for _, c := range broken {
			t.Run(c.name, func(t *testing.T) {
				if !strings.Contains(good, c.old) {
					t.Fatalf("the good record does not hold %q", c.old)
				}
				problems := assessmentProblems(strings.Replace(good, c.old, c.new, 1))
				if !strings.Contains(strings.Join(problems, "\n"), c.want) {
					t.Errorf("problems %q, want one about %q", problems, c.want)
				}
			})
		}
	}
}

// assessmentRecord returns the path of the record of the security assessment. The test is skipped
// only while there is no such record and no record newer than the one of release v0.7.0.
func assessmentRecord(t *testing.T) string {
	t.Helper()
	const dir = "docs/architecture/"
	names := []string{"threat-model-review-2026-12e.md", "threat-model-review-2027-01.md"}
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(dir+n))); err == nil {
			return dir + n
		}
	}
	if newest := newestReview(t); newest != dir+"threat-model-review-2026-12d.md" {
		t.Fatalf("%s is a new record, and none of %v exists: the record of the assessment has one of these names", newest, names)
	}
	t.Skipf("the record of the security assessment, %s%s, is not written yet", dir, names[0])
	return ""
}

// TestAssessmentRecord is T-R250 to T-R253 and T-R255 (sprint 10.2, section 14).
func TestAssessmentRecord(t *testing.T) {
	path := assessmentRecord(t)
	for _, p := range assessmentProblems(read(t, path)) {
		t.Errorf("%s: %s", path, p)
	}
}

// TestAssessmentLinks is T-R254: the documents that promised an assessment say who made it and
// link the limitation of the record.
func TestAssessmentLinks(t *testing.T) {
	t.Run("the check refuses", func(t *testing.T) {
		const rec = "docs/architecture/record.md"
		good := "Made by an automated reviewer that\nwrote none of the code ([record](../architecture/record.md#limitation))."
		if p := linkProblems("docs/releases/page.md", good, rec); len(p) != 0 {
			t.Errorf("a good text: %v", p)
		}
		for name, text := range map[string]string{
			"no phrase":     "[record](../architecture/record.md#limitation)",
			"no link":       "an automated reviewer that wrote none of the code",
			"no anchor":     "an automated reviewer that wrote none of the code [r](../architecture/record.md)",
			"another place": "an automated reviewer that wrote none of the code [r](record.md#limitation)",
		} {
			if len(linkProblems("docs/releases/page.md", text, rec)) == 0 {
				t.Errorf("%s: accepted", name)
			}
		}
	})

	record := assessmentRecord(t)
	page := "docs/releases/v1.0.0-draft.md"
	if _, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(page))); err != nil {
		page = "docs/releases/v1.0.0.md"
	}
	for _, doc := range []string{"README.md", "docs/requirements/README.md", modelFile, page} {
		for _, p := range linkProblems(doc, read(t, doc), record) {
			t.Errorf("%s: %s", doc, p)
		}
	}
}

const (
	// reviewerPhrase takes the place of "independent" wherever the assessment is promised.
	reviewerPhrase = "an automated reviewer that wrote none of the code"
	// limitationWords open the record, in these words.
	limitationWords = "This assessment was made by an automated reviewer that wrote none of the code. It is not an independent " +
		"assessment: no person and no firm outside the project has assessed Pandokos. The assessor was given the code and " +
		"what the project promises in public, and not the authors' conclusions. The reviews of the earlier records were " +
		"made with the same kind of tool; this one differs in what the assessor was given and in having written nothing of " +
		"what it read, not in kind. What such a reviewer tends to miss, it missed here too. Read \"Not assessed\" before you " +
		"rely on this record."
	// assessedAreas is the number of areas of the assessment, A1 to A16.
	assessedAreas = 16
)

var (
	severitySet    = map[string]bool{"critical": true, "high": true, "medium": true, "low": true}
	proofCheckSet  = map[string]bool{"run without the control": true, "read": true, "not runnable here": true}
	findingRE      = regexp.MustCompile(`\bF-\d+\b`)
	findingRangeRE = regexp.MustCompile(`\bF-\d+ to F-\d+\b`)
	maintainerRE   = regexp.MustCompile(`accepted by the maintainer on \d{4}-\d{2}-\d{2}\b`)
	leftOutRE      = regexp.MustCompile(`(?m)^Questions left out until the advisories: \d+\.?$`)
	totalsRE       = regexp.MustCompile(`(?m)^Totals, for all the areas together: \d+ questions held, \d+ broken by a finding that is described below, \d+ not tried\.$`)
	mdLinkRE       = regexp.MustCompile(`\]\(([^)\s]+)\)`)
)

// oneLine joins the words of a text, without the marks of a quotation.
func oneLine(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimPrefix(l, ">")
	}
	return strings.Join(strings.Fields(strings.Join(lines, "\n")), " ")
}

// sectionsOf splits a text at the headings of one level: the titles in order and the text of each.
func sectionsOf(text, mark string) (titles []string, bodies map[string]string) {
	bodies = map[string]string{}
	title := ""
	for _, l := range strings.Split(text, "\n") {
		if v, ok := strings.CutPrefix(l, mark+" "); ok {
			title = strings.TrimSpace(v)
			titles = append(titles, title)
			continue
		}
		if title != "" {
			bodies[title] += l + "\n"
		}
	}
	return titles, bodies
}

// emptyCell says whether a cell of a table holds nothing.
func emptyCell(s string) bool { return s == "" || s == "-" }

func assessmentProblems(text string) (problems []string) {
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	header := func(name string) (string, bool) {
		for _, l := range strings.Split(text, "\n") {
			if v, ok := strings.CutPrefix(l, "- "+name+":"); ok {
				return strings.TrimSpace(v), true
			}
		}
		return "", false
	}

	titles, sections := sectionsOf(text, "##")
	if len(titles) == 0 || titles[0] != "Limitation" {
		bad("the first section is not Limitation: %q", titles)
	}
	if !strings.Contains(oneLine(sections["Limitation"]), limitationWords) {
		bad("the section Limitation does not hold its fixed words")
	}
	for _, name := range []string{"Outcome", "What was attacked", "Not assessed"} {
		if strings.TrimSpace(sections[name]) == "" {
			bad("no section \"## %s\" with a text", name)
		}
	}
	if v, _ := header("Reviewed by"); !strings.Contains(v, reviewerPhrase) {
		bad("Reviewed by does not say %q", reviewerPhrase)
	}

	// The findings: a severity for each, none of the grave ones left open, and nothing but the
	// severity for a withheld one.
	columns, rows := tableOf(text, "Finding", "Decision")
	col := map[string]int{}
	for i, h := range columns {
		col[h] = i
	}
	for _, name := range []string{"Severity", "Released", "Shown by", "What was found"} {
		if _, ok := col[name]; !ok {
			bad("the findings table has no column %q", name)
			return problems
		}
	}
	withheld := map[string]bool{}
	known := map[string]bool{}
	for _, r := range rows {
		if len(r) != len(columns) {
			bad("a finding row with %d cells, want %d: %q", len(r), len(columns), r)
			continue
		}
		id, decision, severity := r[0], r[col["Decision"]], r[col["Severity"]]
		known[id] = true
		if !severitySet[severity] {
			bad("%s: the severity %q is not one of critical, high, medium, low", id, severity)
		}
		if severity != "low" {
			by := ""
			if i, ok := col["Accepted by"]; ok {
				by = r[i]
			}
			if decision == "deferred" || decision == "accepted" && !maintainerRE.MatchString(by) {
				bad("%s: a finding of severity %s is %s", id, severity, decision)
			}
		}
		if decision != "withheld" {
			continue
		}
		withheld[id] = true
		for i, cell := range r {
			if i != col["Finding"] && i != col["Decision"] && i != col["Severity"] && !emptyCell(cell) {
				bad("%s is withheld and has a text in %q", id, columns[i])
			}
		}
	}
	elsewhere := map[string]int{}
	for _, id := range findingRE.FindAllString(findingRangeRE.ReplaceAllString(text, ""), -1) {
		elsewhere[id]++
	}
	for _, id := range sortedKeys(withheld) {
		if elsewhere[id] > 1 {
			bad("%s is withheld and is named outside its row", id)
		}
	}

	if v, ok := header("Withheld"); !ok {
		bad("no header line \"- Withheld: ...\"")
	} else {
		count, _, _ := strings.Cut(v, " ")
		if n, err := strconv.Atoi(strings.TrimRight(count, ",.")); err != nil || n != len(withheld) {
			bad("Withheld: %q does not start with the number of withheld rows, %d", v, len(withheld))
		}
		if len(withheld) > 0 && !strings.Contains(v, "until the advisory") {
			bad("Withheld: %q does not say until when (\"until the advisory ...\")", v)
		}
	}

	// The status of the identifiers says how each proof was checked.
	columns, rows = tableOf(text, "ID", "Status")
	check := -1
	for i, h := range columns {
		if h == "Proof checked" {
			check = i
		}
	}
	if check < 0 {
		bad("the status table has no column \"Proof checked\"")
	} else {
		for _, r := range rows {
			if check >= len(r) || !proofCheckSet[r[check]] {
				bad("%s: Proof checked is not one of run without the control, read, not runnable here", r[0])
			}
		}
	}

	// The questions whose answer is a withheld finding have no row; their number is said once,
	// for all the areas together.
	said := len(leftOutRE.FindAllString(sections["What was attacked"], -1))
	switch {
	case len(withheld) > 0 && said != 1:
		bad("What was attacked says %d times how many questions were left out, want one line \"Questions left out until the advisories: N\"", said)
	case len(withheld) == 0 && said > 0:
		bad("What was attacked says that questions were left out, and no finding is withheld")
	}

	// While a finding is withheld nothing says where it is: the questions and the limits are public lists, so a table
	// that lacks some of them, or an exposure with a word of its own, would tell.
	if len(withheld) > 0 {
		attacked := sections["What was attacked"]
		if n := len(totalsRE.FindAllString(attacked, -1)); n != 1 {
			bad("What was attacked says the totals of all the areas %d times, want one line \"Totals, for all the areas together: ...\"", n)
		}
		if titles, _ := sectionsOf(attacked, "###"); len(titles) > 0 || strings.Contains(attacked, "|") {
			bad("What was attacked has a heading or a table while a finding is withheld: no table by area until the advisories")
		}
		for n := 1; n <= assessedAreas; n++ {
			area := "A" + strconv.Itoa(n)
			if !regexp.MustCompile(`(?m)^(- ` + area + ` [^\d]*|` + area + `, .* was not assessed\.)$`).MatchString(attacked) {
				bad("What was attacked does not list %s, or gives figures for it", area)
			}
		}
		if _, table := tableOf(text, "Question", "Result"); len(table) > 0 {
			bad("a table of questions while a finding is withheld: no table by area until the advisories")
		}
		if _, table := tableOf(text, "Limit", "This assessment"); len(table) > 0 {
			bad("a table of the limits of sprint 10.5 while a finding is withheld")
		}
		words := map[string]bool{}
		_, exposures := tableOf(text, "Exposure", "Where")
		for _, r := range exposures {
			words[r[len(r)-1]] = true
		}
		if len(words) != 1 {
			bad("the residual exposures have %d words for what was found, want one word for all while a finding is withheld", len(words))
		}
		return problems
	}

	// One table for each area; an area with a question that was not tried is named in Not assessed.
	areaTitles, areas := sectionsOf(sections["What was attacked"], "###")
	for n := 1; n <= assessedAreas; n++ {
		area := "A" + strconv.Itoa(n)
		var table [][]string
		for _, title := range areaTitles {
			if first, _, _ := strings.Cut(title, " "); strings.TrimRight(first, ".:,") == area {
				_, table = tableOf(areas[title], "Question", "Result")
			}
		}
		if len(table) == 0 {
			bad("What was attacked: no heading \"### %s ...\" with a table | Question | Result | ... |", area)
			continue
		}
		for _, r := range table {
			if len(r) < 3 || emptyCell(r[2]) {
				bad("%s: the row %q does not say how, which finding or why", area, r)
				continue
			}
			switch r[1] {
			case "held":
			case "broken":
				named := findingRE.FindAllString(r[2], -1)
				if len(named) == 0 {
					bad("%s: %q is broken and names no finding", area, r[0])
				}
				for _, id := range named {
					if !known[id] {
						bad("%s: %q is broken by %s, which has no row (broken)", area, r[0], id)
					}
				}
			case "not tried":
				if !regexp.MustCompile(`\b` + area + `\b`).MatchString(sections["Not assessed"]) {
					bad("%s has a question that was not tried and is not named in Not assessed", area)
				}
			default:
				bad("%s: the result %q is not one of held, broken, not tried", area, r[1])
			}
		}
	}
	return problems
}

// linkProblems says whether a document says who made the assessment and links the limitation of
// its record.
func linkProblems(doc, text, record string) (problems []string) {
	if !strings.Contains(oneLine(text), reviewerPhrase) {
		problems = append(problems, fmt.Sprintf("does not say %q", reviewerPhrase))
	}
	for _, m := range mdLinkRE.FindAllStringSubmatch(text, -1) {
		if file, anchor, _ := strings.Cut(m[1], "#"); anchor == "limitation" && path.Join(path.Dir(doc), file) == record {
			return problems
		}
	}
	return append(problems, fmt.Sprintf("does not link %s#limitation", record))
}
