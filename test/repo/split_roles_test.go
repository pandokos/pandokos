package repo

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestSplitRoleDocuments is T-R115: ADR 0081 to 0083; the Kubernetes guide's sections; the deployment guide's
// fourth configuration; the failure reference's section with tests that exist; requirements, roadmap, epic and
// threat model rows.
func TestSplitRoleDocuments(t *testing.T) {
	for _, n := range []string{"0081", "0082", "0083"} {
		files, _ := filepath.Glob(filepath.Join(root(t), "docs", "adr", n+"-*.md"))
		if len(files) != 1 {
			t.Errorf("want one ADR %s, found %v", n, files)
			continue
		}
		adr := read(t, "docs/adr/"+filepath.Base(files[0]))
		// The sprint proposed the ADRs; the maintainer accepted them after the review (plan E3), for v0.4.0.
		if !regexp.MustCompile(`(?m)^- Status: accepted$`).MatchString(adr) {
			t.Errorf("ADR %s has no status line %q", n, "- Status: accepted")
		}
		if !strings.Contains(read(t, "docs/adr/README.md"), n) {
			t.Errorf("docs/adr/README.md does not list ADR %s", n)
		}
	}

	t.Run("the Kubernetes guide", func(t *testing.T) {
		guide := read(t, "docs/operations/kubernetes.md")
		var headings []string
		for _, l := range strings.Split(guide, "\n") {
			if strings.HasPrefix(l, "## ") {
				headings = append(headings, strings.ToLower(l))
			}
		}
		all := strings.Join(headings, "\n")
		for _, topic := range []string{"install", "secret", "ingress", "network polic", "upgrad", "maint", "version"} {
			if !strings.Contains(all, topic) {
				t.Errorf("the guide has no section about %q; headings: %v", topic, headings)
			}
		}
		for _, want := range []string{"kubectl exec", "init", "helm upgrade", "helm rollback", "values.schema.json", "pandokos_limits_workers"} {
			if !strings.Contains(guide, want) {
				t.Errorf("the guide does not mention %q", want)
			}
		}
	})

	t.Run("the deployment guide's fourth configuration", func(t *testing.T) {
		guide := read(t, "docs/operations/deployment.md")
		var n int
		var kube bool
		for _, l := range strings.Split(guide, "\n") {
			if strings.HasPrefix(l, "## ") {
				n++
				if n == 4 && strings.Contains(strings.ToLower(l), "kubernetes") {
					kube = true
				}
			}
		}
		if !kube {
			t.Error("the fourth section of the deployment guide is not about Kubernetes")
		}
		if !strings.Contains(guide, "kubernetes.md") {
			t.Error("the deployment guide does not link the Kubernetes guide")
		}
	})

	t.Run("the failure reference's section has tests that exist", func(t *testing.T) {
		ref := read(t, "docs/reference/failure-behaviour.md")
		i := regexp.MustCompile(`(?mi)^## .*(separate roles|split roles|roles)`).FindStringIndex(ref)
		if i == nil {
			t.Fatal("the failure reference has no section about separate roles")
		}
		sec := ref[i[0]:]
		if j := regexp.MustCompile(`(?m)^## `).FindStringIndex(sec[3:]); j != nil {
			sec = sec[:j[0]+3]
		}
		for _, want := range []string{"no worker is running", "waiting for a worker", "schema ahead of this binary"} {
			if !strings.Contains(sec, want) {
				t.Errorf("the section does not describe %q", want)
			}
		}
		ids := regexp.MustCompile(`T-12\d\d`).FindAllString(sec, -1)
		if len(ids) == 0 {
			t.Error("the section names no test")
		}
		sources := map[string]bool{}
		_ = filepath.WalkDir(root(t), func(p string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() && (d.Name() == "local" || d.Name() == ".git" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if err == nil && !d.IsDir() && strings.HasSuffix(p, "_test.go") {
				if b, rerr := os.ReadFile(p); rerr == nil {
					for _, id := range regexp.MustCompile(`T-12\d\d`).FindAllString(string(b), -1) {
						sources[id] = true
					}
				}
			}
			return nil
		})
		for _, id := range ids {
			if !sources[id] {
				t.Errorf("the failure reference names %s, which no test file mentions", id)
			}
		}
	})

	t.Run("requirements, roadmap, epic and threat model", func(t *testing.T) {
		req := read(t, "docs/requirements/README.md")
		for _, id := range []string{"OPS-04", "OPS-05"} {
			row := regexp.MustCompile(`(?m)^\| ` + id + ` \|.*$`).FindString(req)
			if !strings.Contains(row, "tested (sprint 8.2)") {
				t.Errorf("the requirements row %s does not say \"tested (sprint 8.2)\": %q", id, row)
			}
		}
		if row := regexp.MustCompile(`(?m)^\| 8\.2 \|.*$`).FindString(read(t, "planning/roadmap.md")); !strings.HasSuffix(strings.TrimSpace(row), "| done |") {
			t.Errorf("the roadmap row of 8.2 is not done: %q", row)
		}
		if epic := read(t, "planning/epics/08-scale-out/epic.md"); !strings.Contains(epic, "Delivered by [sprint 8.2]") {
			t.Error("the epic file does not say \"Delivered by [sprint 8.2]\"")
		}
		sm := read(t, "docs/architecture/security-model.md")
		for _, id := range []string{"TB-10", "TM-66", "TM-67", "TM-68", "TM-69", "TM-70"} {
			if !strings.Contains(sm, id) {
				t.Errorf("the security model has no row %s", id)
			}
		}
	})
}

// TestRoleWiringImports is T-R116: serve_gateway.go imports no administration package and serve_admin.go no
// gateway package (ADR 0003's import rule, extended to the wiring).
func TestRoleWiringImports(t *testing.T) {
	const mod = "github.com/pandokos/pandokos/internal/"
	admin := []string{"kernel/admin", "kernel/adminapi", "modules/llmgateway/reports", "kernel/declare", "kernel/tenantexport", "cli"}
	gateway := []string{"modules/llmgateway/gateway", "modules/llmgateway/resolver", "modules/llmgateway/family"}
	check := func(file string, banned []string) {
		path := filepath.Join(root(t), "cmd", "pandokos", file)
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("%s: %v", file, err)
			return
		}
		if len(f.Imports) == 0 {
			t.Errorf("%s imports nothing: it does not wire a role", file)
		}
		for _, im := range f.Imports {
			p := strings.Trim(im.Path.Value, `"`)
			for _, b := range banned {
				if p == mod+b || strings.HasPrefix(p, mod+b+"/") {
					t.Errorf("%s imports %s", file, p)
				}
			}
		}
	}
	check("serve_gateway.go", admin)
	check("serve_admin.go", gateway)
	if _, err := os.Stat(filepath.Join(root(t), "cmd", "pandokos", "serve_worker.go")); err != nil {
		t.Errorf("serve_worker.go: %v", err)
	}
}
