package repo

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestDocumentsOfDataOf0x is T-R285, the part about the documents: the living documents say that release 1.0 reads no
// pseudonymization data of 0.x and how it is removed before the upgrade, the release page names schema 57, links the
// record of the review and gives no figure without the digest it was measured on, and nothing goes on promising a conversion.
func TestDocumentsOfDataOf0x(t *testing.T) {
	const (
		guideFile = "docs/operations/upgrade.md"
		pageFile  = "docs/releases/v1.0.0.md"
		title     = "Pseudonymization data of 0.x"
	)
	heading := func(doc, file, name string) string {
		t.Helper()
		s := section(doc, regexp.MustCompile(`^#+ `+regexp.QuoteMeta(name)+`$`))
		if s == "" {
			t.Errorf("%s has no section %q", file, name)
		}
		return s
	}
	words := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	guide, page := read(t, guideFile), read(t, pageFile)

	t.Run("the removal", func(t *testing.T) {
		removal := heading(guide, guideFile, title)
		// The query is the one the upgrade test runs.
		m := regexp.MustCompile("const heldOf0x = `([^`]+)`").FindStringSubmatch(read(t, "test/upgrade/vault_test.go"))
		if m == nil {
			t.Fatal("test/upgrade/vault_test.go has no query heldOf0x")
		}
		if !strings.Contains(words(removal), words(m[1])) {
			t.Errorf("%s does not give the query of the upgrade test: %s", guideFile, m[1])
		}
		mentionsAll(t, guideFile+", "+title, words(removal), "superuser", "pandokos pseudonymization restore", "Stop the traffic",
			"administrator of that tenant", "403", "pandokos pseudonymization account clear", "pandokos pseudonymization policy delete",
			"pandokos pseudonymization scope list", "--all", "pandokos pseudonymization erase", `"all":true`, "not retired",
			"tenant_suspended", "tenant deletion cancel", "tenant reactivate", "restore of the backup", "schema 56",
			"language", "country", "pseudonymization policy apply", "pseudonymization account bind")
	})

	t.Run("the checklist", func(t *testing.T) {
		list := heading(guide, guideFile, checklistTitle)
		lines := map[byte]string{}
		for _, l := range strings.Split(list, "\n") {
			if m := regexp.MustCompile(`^\| ([A-F])\d+ \|`).FindStringSubmatch(l); m != nil {
				lines[m[1][0]] += l + "\n"
			}
		}
		link := "(#" + anchorOf(title) + ")"
		for _, phase := range []byte{'B', 'E'} {
			if !strings.Contains(lines[phase], link) {
				t.Errorf("no line of phase %c links %q", phase, title)
			}
		}
		mentionsAll(t, guideFile+", phase E", lines['E'], "schema is at version 57", "restore of the backup of E1", "before the gateway")
		if strings.Contains(guide, "schema is at version 56") {
			t.Errorf("%s still ends the upgrade at schema 56", guideFile)
		}
	})

	t.Run("the release page", func(t *testing.T) {
		mentionsAll(t, pageFile+", Read this first", words(heading(page, pageFile, "Read this first")),
			"reads no pseudonymization policy, stored value or token of 0.x", "restore first")
		mentionsAll(t, pageFile, words(page), "schema 57", "upgrade.md#"+anchorOf(title),
			"pseudonymization.recognizer.model_digest", "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_MODEL_DIGEST", "recognizer model changed",
			"](../architecture/threat-model-review-2027-01.md)")
		if regexp.MustCompile(`(schema 44 to|at schema) 56`).MatchString(page) {
			t.Errorf("%s still ends the upgrade at schema 56", pageFile)
		}
		// A declared phone is looked for as written: no form of it is refused.
		for _, doc := range []string{pageFile, guideFile} {
			if text := words(read(t, doc)); strings.Contains(text, "Declare phones with digits") || strings.Contains(text, "declare phones without words") {
				t.Errorf("%s asks for a form of a declared phone, which nothing checks", doc)
			}
		}
		rows := mdTable(heading(page, pageFile, "Recognition"), "What", "Figure", "Who runs it")
		if len(rows) == 0 {
			t.Errorf("%s has no table of figures under Recognition", pageFile)
		}
		for _, r := range rows {
			if len(r) != 3 || r[1] != "not measured" && !strings.Contains(r[1], "sha256:") {
				t.Errorf("%s: a figure with no digest beside it: %v", pageFile, r)
			}
		}
	})

	t.Run("the promise", func(t *testing.T) {
		mentionsAll(t, "docs/reference/stability.md", words(read(t, "docs/reference/stability.md")),
			"Version 2 of the contract", "names of the kinds", "members of a policy", "token written by 1.x")
		for file, want := range map[string]string{
			"docs/adr/0112-what-1-0-keeps-stable.md":                   "contract version 2",
			"docs/adr/0114-kinds-their-levels-language-and-country.md": "no pseudonymization data of 0.x",
		} {
			_, history := withoutSection(read(t, file), "History")
			if !regexp.MustCompile(`(?m)^- \d{4}-\d{2}-\d{2}: .*(\n  .*)*`).MatchString(history) || !strings.Contains(words(history), want) {
				t.Errorf("%s has no dated line that says %q", file, want)
			}
		}
		mentionsAll(t, "README.md", words(read(t, "README.md")), "five languages", "six countries", "measured", "declared")
		mentionsAll(t, "docs/requirements/README.md", read(t, "docs/requirements/README.md"), "**Delivered (sprint 17.4).**")
	})

	t.Run("no conversion is promised", func(t *testing.T) {
		// Records and the pages of earlier releases say what was true on their day.
		living := regexp.MustCompile(`^([^/]+|(docs|deploy|recognizer)/.*)\.md$`)
		dated := regexp.MustCompile(`^docs/(history/|releases/v0\.|architecture/threat-model-review-|operations/restore-drill-)`)
		gone := []string{"upgrade check", "translated at the upgrade", "read as Italian", "<IBAN_"}
		files := tracked(t)
		if !slices.Contains(files, guideFile) {
			t.Fatalf("git does not list %s", guideFile)
		}
		for _, f := range files {
			if !living.MatchString(f) || dated.MatchString(f) {
				continue
			}
			text := words(read(t, f))
			for _, g := range gone {
				if strings.Contains(text, g) {
					t.Errorf("%s says %q", f, g)
				}
			}
		}
	})
}
