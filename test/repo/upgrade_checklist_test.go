package repo

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// checklistTitle is the section of the upgrade guide that an operator of v0.7 starts from.
const checklistTitle = "The upgrade to v1.0.0, step by step"

var (
	rePhase    = regexp.MustCompile(`^#+ ([A-Z])\. \S`)
	reLinkItem = regexp.MustCompile(`\]\([^)\s]+\)`)
)

// anchorOf is the anchor that GitHub gives to a heading: lower case, a dash for each space, and nothing but letters,
// digits, dashes and underscores.
func anchorOf(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(strings.TrimLeft(heading, "#"))) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		}
	}
	return b.String()
}

// checklistProblems compares the checklist of an upgrade guide with the release page whose file is named: the
// phases are A to F, once each and in this order; each has a line, and each line says what to do, who does it and where
// the detail is; and every section of the breaking changes of the page is linked.
func checklistProblems(guide, page, pageFile string) []string {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	list := section(guide, regexp.MustCompile(`^#+ `+regexp.QuoteMeta(checklistTitle)+`$`))
	if list == "" {
		return []string{"no section " + checklistTitle}
	}

	phases, lines := "", map[string]int{}
	for _, line := range strings.Split(list, "\n") {
		if m := rePhase.FindStringSubmatch(line); m != nil {
			phases += m[1]
			continue
		}
		if phases == "" || !strings.HasPrefix(line, "| ") {
			continue
		}
		phase := phases[len(phases)-1:]
		cells := docTableCells(line)
		if len(cells) == 0 || !regexp.MustCompile(`^`+phase+`\d+$`).MatchString(strings.TrimSpace(cells[0])) {
			if len(cells) > 0 && regexp.MustCompile(`^[A-Z]\d+$`).MatchString(strings.TrimSpace(cells[0])) {
				add("the line %s stands in phase %s", strings.TrimSpace(cells[0]), phase)
			}
			continue // the heading of the table
		}
		lines[phase]++
		if len(cells) != 4 || strings.TrimSpace(cells[1]) == "" || strings.TrimSpace(cells[2]) == "" || !reLinkItem.MatchString(cells[3]) {
			add("the line %s does not have an action, who does it and a link to the detail", strings.TrimSpace(cells[0]))
		}
	}
	if phases != "ABCDEF" {
		add("the phases are %q, want ABCDEF", phases)
	}
	for _, p := range "ABCDEF" {
		if lines[string(p)] == 0 {
			add("phase %c has no line", p)
		}
	}

	breaking := section(page, regexp.MustCompile(`^## Breaking changes`))
	sections := regexp.MustCompile(`(?m)^### (.+)$`).FindAllStringSubmatch(breaking, -1)
	if len(sections) == 0 {
		add("%s has no section of breaking changes", pageFile)
	}
	for _, s := range sections {
		if link := "(../releases/" + pageFile + "#" + anchorOf(s[1]) + ")"; !strings.Contains(list, link) {
			add("no line links the section %q of the release page: %s", s[1], link)
		}
	}
	return problems
}

// pageOfV1 is the file of the release page of v1.0.0: the draft until the page is final.
func pageOfV1(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"v1.0.0.md", "v1.0.0-draft.md"} {
		if _, err := os.Stat(filepath.Join(root(t), "docs", "releases", name)); err == nil {
			return name
		}
	}
	t.Fatal("docs/releases has no page of v1.0.0")
	return ""
}

// TestUpgradeChecklist is T-R268: the checklist of the upgrade guide links every section of the breaking changes of the
// release page, and its phases are in the order A to F.
func TestUpgradeChecklist(t *testing.T) {
	name := pageOfV1(t)
	for _, p := range checklistProblems(read(t, "docs/operations/upgrade.md"), read(t, "docs/releases/"+name), name) {
		t.Error(p)
	}

	page := "# R\n\n## Breaking changes compared with v0\n\n### Model calls\n\n### Rows, kept for `24` months\n\n## Other\n\n### Not breaking\n"
	var good strings.Builder
	good.WriteString("## 4. X\n\n### " + checklistTitle + "\n\n")
	for _, p := range "ABCDEF" {
		fmt.Fprintf(&good, "#### %c. Phase\n\n| | What | Who | Detail |\n|---|---|---|---|\n| %c1 | Do it. | operator | [calls](../releases/p.md#model-calls), [rows](../releases/p.md#rows-kept-for-24-months) |\n\n", p, p)
	}
	good.WriteString("### Next\n\n[late](../releases/p.md#late)\n")
	if got := checklistProblems(good.String(), page, "p.md"); len(got) != 0 {
		t.Fatalf("a good checklist has problems: %q", got)
	}
	for name, c := range map[string]struct {
		guide, page, want string
	}{
		"a new section of the page": {good.String(), strings.Replace(page, "### Model calls", "### Model calls\n\n### Late", 1), `"Late"`},
		"another file of the page":  {strings.ReplaceAll(good.String(), "p.md#", "old.md#"), page, `"Model calls"`},
		"two phases exchanged":      {strings.NewReplacer("#### B.", "#### C.", "#### C.", "#### B.").Replace(good.String()), page, `"ACBDEF"`},
		"a phase without a line":    {strings.Replace(good.String(), "| D1 |", "| |", 1), page, "phase D has no line"},
		"a line in another phase":   {strings.Replace(good.String(), "| D1 |", "| E9 |", 1), page, "E9 stands in phase D"},
		"a line without a link": {strings.Replace(good.String(), "| E1 | Do it. | operator | [calls](../releases/p.md#model-calls), [rows](../releases/p.md#rows-kept-for-24-months) |",
			"| E1 | Do it. | operator | see the page |", 1), page, "the line E1"},
		"a line for nobody":           {strings.Replace(good.String(), "| F1 | Do it. | operator |", "| F1 | Do it. | |", 1), page, "the line F1"},
		"no checklist":                {strings.ReplaceAll(good.String(), checklistTitle, "Another"), page, "no section"},
		"a page without its sections": {good.String(), "# R\n", "no section of breaking changes"},
	} {
		if got := strings.Join(checklistProblems(c.guide, c.page, "p.md"), "\n"); !strings.Contains(got, c.want) {
			t.Errorf("%s: the problems are %q, want one that says %q", name, got, c.want)
		}
	}
}

// promiseLinks are the documents that name the stability promise and leave its content to its page.
var promiseLinks = []string{"docs/operations/upgrade.md", "CONTRIBUTING.md", "SECURITY.md", "README.md", "deploy/helm/pandokos/README.md"}

var (
	reSupportWord = regexp.MustCompile(`(?i)\b(support(s|ed)?|maintained|corrections?|end of life)\b`)
	reHowLong     = regexp.MustCompile(`(?i)\b(\d+|one|two|three|six|nine|twelve|thirty|sixty|ninety) (more )?(days?|weeks?|months?|years?)\b|\bonly the (latest|newest) minor|\blatest minor( version)? (is|gets)\b|\buntil the next minor\b`)
	reSentenceEnd = regexp.MustCompile(`[.:;]\s|\n\s*\n|\n\s*[-*|#]|\n\s*\d+\. `)
)

// ownPromises returns the sentences of a document that say for how long a version is supported.
func ownPromises(doc string) []string {
	var found []string
	for _, s := range reSentenceEnd.Split(doc, -1) {
		s = strings.Join(strings.Fields(s), " ")
		if reSupportWord.MatchString(s) && reHowLong.MatchString(s) {
			found = append(found, s)
		}
	}
	return found
}

// TestStabilityPromiseHasOnePlace is T-R270: the five documents link the page of the promise, and none of them says for
// how long a version is supported in words of its own.
func TestStabilityPromiseHasOnePlace(t *testing.T) {
	const promise = "docs/reference/stability.md"
	if len(ownPromises(read(t, promise))) == 0 {
		t.Errorf("%s does not say for how long a version is supported", promise)
	}
	for _, doc := range promiseLinks {
		t.Run(doc, func(t *testing.T) {
			text := read(t, doc)
			rel, err := filepath.Rel(filepath.Dir(doc), promise)
			if err != nil {
				t.Fatal(err)
			}
			// The chart's page is also read outside the repository, where only an absolute link leads somewhere.
			absolute := regexp.MustCompile(`\]\(https://github\.com/pandokos/pandokos/blob/[^)/]+/` + regexp.QuoteMeta(promise) + `[)#]`)
			if !strings.Contains(text, "]("+rel+")") && !strings.Contains(text, "]("+rel+"#") && !absolute.MatchString(text) {
				t.Errorf("%s does not link %s", doc, promise)
			}
			for _, s := range ownPromises(text) {
				t.Errorf("%s says for how long a version is supported: %q", doc, s)
			}
		})
	}

	for _, s := range []string{
		"Before 1.0, minor versions may break, and only the latest minor version is supported.",
		"The minor before it gets corrections of security for 90 days.",
		"Text.\n\n- A version is supported\n  for six months.",
		"The latest minor is supported",
	} {
		if len(ownPromises(s)) != 1 {
			t.Errorf("not seen as a period of support: %q", s)
		}
	}
	for _, s := range []string{
		"If a fix needs longer than 90 days, the reporter is told why.",
		"The supported upgrade is from any patch of the previous minor. Rows are kept for 24 months.",
		"Every major from 16 to 19 is supported",
	} {
		if got := ownPromises(s); len(got) != 0 {
			t.Errorf("seen as a period of support: %q", got)
		}
	}
}
