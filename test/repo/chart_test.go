package repo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// jobBlock returns the text of one job of a workflow (from "  name:" to the next job), or "" without it.
func jobText(workflow, name string) string {
	lines := strings.Split(workflow, "\n")
	var out []string
	in := false
	for _, l := range lines {
		if strings.HasPrefix(l, "  ") && !strings.HasPrefix(l, "   ") && strings.HasSuffix(strings.TrimRight(l, " "), ":") && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			in = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(l), ":")) == name
		} else if !strings.HasPrefix(l, " ") && strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "#") {
			in = false
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// lockEntries reads test/kind/tools.lock into name -> value.
func lockEntries(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, l := range strings.Split(read(t, "test/kind/tools.lock"), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			t.Errorf("tools.lock: line %q is not name=value", l)
			continue
		}
		out[k] = v
	}
	return out
}

// schemaNode follows $ref into $defs.
func schemaNode(defs map[string]any, n map[string]any) map[string]any {
	if ref, ok := n["$ref"].(string); ok {
		if d, ok := defs[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any); ok {
			return d
		}
	}
	return n
}

// TestChartFiles is T-R110: Chart.yaml (API v2, kubeVersion, no dependency); the schema closes every level it
// should; no template names the kind Secret; ci/ has the listed cases.
func TestChartFiles(t *testing.T) {
	dir := "deploy/helm/pandokos"
	t.Run("Chart.yaml", func(t *testing.T) {
		var c map[string]any
		if err := yaml.Unmarshal([]byte(read(t, dir+"/Chart.yaml")), &c); err != nil {
			t.Fatal(err)
		}
		if c["apiVersion"] != "v2" || c["name"] != "pandokos" || c["type"] != "application" {
			t.Errorf("apiVersion %v, name %v, type %v; want v2, pandokos, application", c["apiVersion"], c["name"], c["type"])
		}
		if kv, _ := c["kubeVersion"].(string); kv != ">=1.35.0-0" {
			t.Errorf("kubeVersion %q, want \">=1.35.0-0\"", kv)
		}
		if _, ok := c["dependencies"]; ok {
			t.Error("Chart.yaml has dependencies: PostgreSQL, Valkey and the rest are the operator's")
		}
		if c["version"] == nil || c["appVersion"] == nil {
			t.Error("Chart.yaml needs version and appVersion")
		}
		if _, err := os.Stat(filepath.Join(root(t), dir, "crds")); err == nil {
			t.Error("the chart has a crds directory: no CRD")
		}
	})

	t.Run("the schema closes every level it should", func(t *testing.T) {
		var s map[string]any
		if err := json.Unmarshal([]byte(read(t, dir+"/values.schema.json")), &s); err != nil {
			t.Fatal(err)
		}
		defs, _ := s["$defs"].(map[string]any)
		closed := func(path string, n map[string]any) {
			n = schemaNode(defs, n)
			if n["type"] != "object" {
				t.Errorf("%s: type %v, want object", path, n["type"])
				return
			}
			if ap, ok := n["additionalProperties"]; !ok || ap != false {
				t.Errorf("%s: additionalProperties %v, want false", path, ap)
			}
		}
		closed("(root)", s)
		props, _ := s["properties"].(map[string]any)
		for _, p := range []string{"image", "gateway", "admin", "worker", "single", "database", "kek", "counterStore", "tls", "auth", "telemetry",
			"service", "ingress", "migration", "shutdown", "startup", "networkPolicy", "podDisruptionBudget", "serviceAccount"} {
			n, ok := props[p].(map[string]any)
			if !ok {
				t.Errorf("the schema has no property %s", p)
				continue
			}
			closed(p, n)
		}
		// Nested levels.
		sub := func(path ...string) map[string]any {
			n := s
			for _, p := range path {
				n = schemaNode(defs, n)
				pr, _ := n["properties"].(map[string]any)
				next, ok := pr[p].(map[string]any)
				if !ok {
					t.Errorf("the schema has no %s", strings.Join(path, "."))
					return nil
				}
				n = next
			}
			return n
		}
		for _, path := range [][]string{{"database", "passwords"}, {"database", "passwords", "gateway"}, {"database", "passwords", "owner"}, {"database", "ca"},
			{"kek", "local"}, {"kek", "transit"}, {"kek", "transit", "approle"}, {"counterStore", "password"}, {"tls", "inference"},
			{"telemetry", "scrapeToken"}, {"telemetry", "serviceMonitor"}, {"service", "inference"}, {"ingress", "inference"}, {"ingress", "admin"},
			{"networkPolicy", "egress"}, {"networkPolicy", "egress", "internet"}} {
			if n := sub(path...); n != nil {
				closed(strings.Join(path, "."), n)
			}
		}
		// config stays open: Pandokos validates it.
		if cfg := schemaNode(defs, sub("config")); cfg != nil && cfg["additionalProperties"] == false {
			t.Error("config is closed: the chart must not validate what Pandokos validates")
		}
	})

	t.Run("no template names the kind Secret and the objects of the table exist", func(t *testing.T) {
		files, err := filepath.Glob(filepath.Join(root(t), dir, "templates", "*"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no template: %v", err)
		}
		reSecret := regexp.MustCompile(`(?mi)^\s*kind:\s*["']?Secret(List)?["']?\s*$`)
		kinds := map[string]bool{}
		reKind := regexp.MustCompile(`(?m)^kind:\s*(\w+)`)
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if reSecret.Match(b) {
				t.Errorf("%s names kind Secret: the chart never renders a Secret", filepath.Base(f))
			}
			for _, m := range reKind.FindAllStringSubmatch(string(b), -1) {
				kinds[m[1]] = true
			}
		}
		for _, k := range []string{"ConfigMap", "Deployment", "Service", "Ingress", "Job", "NetworkPolicy", "PodDisruptionBudget", "ServiceAccount", "ServiceMonitor"} {
			if !kinds[k] {
				t.Errorf("no template of kind %s", k)
			}
		}
	})

	t.Run("ci has the listed cases", func(t *testing.T) {
		files, _ := filepath.Glob(filepath.Join(root(t), dir, "ci", "*.yaml"))
		var got []string
		for _, f := range files {
			got = append(got, filepath.Base(f))
		}
		sort.Strings(got)
		want := []string{"bound-tokens.yaml", "ingress.yaml", "no-policies.yaml", "recognizer.yaml", "silo.yaml", "single.yaml", "split.yaml", "transit.yaml", "valkey-sentinel.yaml"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("ci/ holds %v, want %v", got, want)
		}
		for _, f := range files {
			var v map[string]any
			if err := yaml.Unmarshal([]byte(read(t, dir+"/ci/"+filepath.Base(f))), &v); err != nil {
				t.Errorf("%s: %v", filepath.Base(f), err)
			}
		}
	})

	t.Run("the default values match the schema's top level", func(t *testing.T) {
		var v, s map[string]any
		if err := yaml.Unmarshal([]byte(read(t, dir+"/values.yaml")), &v); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(read(t, dir+"/values.schema.json")), &s); err != nil {
			t.Fatal(err)
		}
		props, _ := s["properties"].(map[string]any)
		for k := range v {
			if _, ok := props[k]; !ok {
				t.Errorf("values.yaml has %s, which the schema does not know", k)
			}
		}
	})
}

// TestKubernetesGuideNamesTheProxies: the Kubernetes guide, the values and the example of the administration Ingress name
// listeners.admin.trusted_proxies, which the operator sets and the chart does not derive.
func TestKubernetesGuideNamesTheProxies(t *testing.T) {
	guide := read(t, "docs/operations/kubernetes.md")
	row := regexp.MustCompile(`(?m)^\| 8 \|.*$`).FindString(guide)
	if !strings.Contains(row, "`config.listeners.admin.trusted_proxies`") {
		t.Errorf("the row of requirement 8 does not name the setting: %q", row)
	}
	_, section, ok := strings.Cut(guide, "**The administration entry point.**")
	if section, _, _ = strings.Cut(section, "\n\n**Certificate-bound tokens.**"); !ok || !strings.Contains(section, "`config.listeners.admin.trusted_proxies`") ||
		!strings.Contains(section, "externalTrafficPolicy") {
		t.Error("the administration entry point does not say which proxies to trust, and that the controller must see the client's address")
	}
	for _, f := range []string{"values.yaml", "ci/ingress.yaml"} {
		if !strings.Contains(read(t, "deploy/helm/pandokos/"+f), "trusted_proxies") {
			t.Errorf("%s does not name trusted_proxies", f)
		}
	}
}

// TestKeyEncryptionKeyPerRole: the guide, the values and the template say how the values of a role meet the common ones:
// field by field, so a common secret of another kind stays mounted.
func TestKeyEncryptionKeyPerRole(t *testing.T) {
	for _, f := range []string{"docs/operations/kubernetes.md", "deploy/helm/pandokos/values.yaml", "deploy/helm/pandokos/templates/_secrets.tpl"} {
		text := strings.Join(strings.Fields(strings.ReplaceAll(read(t, f), " # ", " ")), " ")
		for _, want := range []string{"field by field", "a common secret of another kind stays mounted"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not say %q of kek.perRole", f, want)
			}
		}
	}
}

// TestSupportedKubernetes is T-R111: ADR 0083, the guide, kubeVersion, the CI matrix and the lock name the same
// minors; the node images are pinned by digest.
func TestSupportedKubernetes(t *testing.T) {
	lock := lockEntries(t)
	reNode := regexp.MustCompile(`^kindest/node:v(1\.\d+)\.\d+@sha256:[0-9a-f]{64}$`)
	oldest, newest := reNode.FindStringSubmatch(lock["node.oldest"]), reNode.FindStringSubmatch(lock["node.newest"])
	if oldest == nil || newest == nil {
		t.Fatalf("the node images must be kindest/node:vX.Y.Z@sha256:<digest>: oldest %q, newest %q", lock["node.oldest"], lock["node.newest"])
	}
	if oldest[1] != "1.35" || newest[1] != "1.37" {
		t.Errorf("the lock tests minors %s and %s, want 1.35 and 1.37 (ADR 0083)", oldest[1], newest[1])
	}
	adrs, _ := filepath.Glob(filepath.Join(root(t), "docs", "adr", "0083-*.md"))
	if len(adrs) != 1 {
		t.Fatalf("want one ADR 0083, found %v", adrs)
	}
	adr := read(t, "docs/adr/"+filepath.Base(adrs[0]))
	guide := read(t, "docs/operations/kubernetes.md")
	for name, doc := range map[string]string{"ADR 0083": adr, "docs/operations/kubernetes.md": guide} {
		for _, minor := range []string{"1.35", "1.36", "1.37"} {
			if !strings.Contains(doc, minor) {
				t.Errorf("%s does not name Kubernetes %s", name, minor)
			}
		}
	}
	var c map[string]any
	if err := yaml.Unmarshal([]byte(read(t, "deploy/helm/pandokos/Chart.yaml")), &c); err != nil {
		t.Fatal(err)
	}
	if kv, _ := c["kubeVersion"].(string); !strings.Contains(kv, "1.35") {
		t.Errorf("kubeVersion %q does not start at the oldest supported minor 1.35", kv)
	}
	kubectl := regexp.MustCompile(`^v1\.(\d+)\.\d+$`).FindStringSubmatch(lock["kubectl"])
	if kubectl == nil || kubectl[1] != "37" {
		t.Errorf("kubectl %q: want a 1.37 release (the newest supported minor)", lock["kubectl"])
	}
	ci := workflows(t)["ci.yml"]
	kind := jobText(ci, "kind")
	if kind == "" {
		t.Fatal("ci.yml has no job kind")
	}
	for _, leg := range []string{"oldest", "newest"} {
		if !strings.Contains(kind, leg) {
			t.Errorf("the kind job's matrix has no %s leg", leg)
		}
	}
	if !strings.Contains(read(t, "Makefile"), "K8S") {
		t.Error("the Makefile's test-kind has no K8S variable")
	}
}

// TestKindInfra is T-R112: the lock has a version and checksums for every tool; tools.sh verifies; the
// Makefile targets; ci.yml has chart and kind without continue-on-error; no image literal under test/kind.
func TestKindInfra(t *testing.T) {
	lock := lockEntries(t)
	reHex := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, tool := range []string{"helm", "helm3", "kind", "kubectl", "kubeconform"} {
		if !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(lock[tool]) {
			t.Errorf("tools.lock: %s=%q is not a version", tool, lock[tool])
		}
		for _, arch := range []string{"amd64", "arm64"} {
			if !reHex.MatchString(lock[tool+".sha256."+arch]) {
				t.Errorf("tools.lock: %s.sha256.%s=%q is not a SHA-256", tool, arch, lock[tool+".sha256."+arch])
			}
		}
	}
	sh := read(t, "test/kind/tools.sh")
	for _, want := range []string{"sha256sum", "tools.lock", "local/tools"} {
		if !strings.Contains(sh, want) {
			t.Errorf("tools.sh does not mention %s", want)
		}
	}
	if !regexp.MustCompile(`(?m)^\s*(exit 1|die |fail )`).MatchString(sh) && !strings.Contains(sh, "mismatch") {
		t.Error("tools.sh has no refusal on a checksum mismatch")
	}
	mk := read(t, "Makefile")
	for _, target := range []string{"chart-tools", "chart-lint", "test-kind", "next-binary", "next-image"} {
		if !regexp.MustCompile(`(?m)^` + target + `:`).MatchString(mk) {
			t.Errorf("the Makefile has no target %s", target)
		}
	}
	ci := workflows(t)["ci.yml"]
	for _, job := range []string{"chart", "kind"} {
		b := jobText(ci, job)
		if b == "" {
			t.Errorf("ci.yml has no job %s", job)
			continue
		}
		if strings.Contains(b, "continue-on-error") {
			t.Errorf("the job %s has continue-on-error: it gates", job)
		}
	}
	if b := jobText(ci, "chart"); !strings.Contains(b, "chart-lint") || !strings.Contains(b, "tools.sh") && !strings.Contains(b, "chart-tools") {
		t.Error("the chart job does not run make chart-tools and make chart-lint")
	}
	if b := jobText(ci, "kind"); !strings.Contains(b, "test-kind") || !strings.Contains(b, "next-image") {
		t.Error("the kind job does not build the next images and run make test-kind")
	}
	if b := jobText(ci, "upgrade"); !strings.Contains(b, "next-binary") {
		t.Error("the upgrade job does not run make next-binary")
	}

	// No image literal under test/kind: the images come from the Compose files the repository already pins.
	reImage := regexp.MustCompile(`(?i)(\bimage:\s*["']?[a-z0-9.-]+(/[a-z0-9._-]+)*(:[\w.-]+)?(@sha256:[0-9a-f]{64})?["']?\s*$|@sha256:[0-9a-f]{64}|(docker\.io|ghcr\.io|quay\.io|registry\.k8s\.io)/[\w./-]+:[\w.-]+)`)
	err := filepath.WalkDir(filepath.Join(root(t), "test", "kind"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Base(p) == "tools.lock" || filepath.Base(p) == "tools.sh" {
			return err
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		for i, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimSpace(l), "//") || strings.HasPrefix(strings.TrimSpace(l), "#") {
				continue
			}
			if reImage.MatchString(l) && !strings.Contains(l, "%s") && !strings.Contains(l, "image: "+"\" +") {
				rel, _ := filepath.Rel(root(t), p)
				t.Errorf("%s:%d has an image literal: %s", rel, i+1, strings.TrimSpace(l))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestReleasePublishesTheChart: the release packages the chart of the tree with the pinned Helm and the scripts that CI
// runs against a registry of its own, and the guide installs it from where the release puts it.
func TestReleasePublishesTheChart(t *testing.T) {
	release := workflows(t)["release.yml"]
	for job, wants := range map[string][]string{
		"chart":        {"run: make chart-tools", "HELM: local/tools/helm", "package-chart.sh", "push-chart.sh"},
		"verify-chart": {"run: make chart-tools", "HELM: local/tools/helm", "check-chart.sh"},
	} {
		text := jobBlock(t, "release.yml", release, job)
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("the job %s of release.yml does not have %q", job, want)
			}
		}
	}
	ci := jobBlock(t, "ci.yml", workflows(t)["ci.yml"], "chart")
	if !strings.Contains(ci, "sh test/chart/registry.sh") {
		t.Error("the job chart of ci.yml does not publish the chart to a registry of its own (test/chart/registry.sh)")
	}
	for _, bad := range []string{"secrets.", "permissions:", "login"} {
		if strings.Contains(ci, bad) {
			t.Errorf("the job chart of ci.yml has %q: it runs for a fork, with permission to read only", bad)
		}
	}
	rehearsal := read(t, "test/chart/registry.sh")
	for _, script := range []string{"package-chart.sh", "push-chart.sh", "check-chart.sh"} {
		if !strings.Contains(rehearsal, script) {
			t.Errorf("test/chart/registry.sh does not run %s, which the release runs", script)
		}
	}
	var c struct {
		Services map[string]struct{ Ports []string }
	}
	if err := yaml.Unmarshal([]byte(read(t, "test/chart/compose.yaml")), &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Services) != 1 {
		t.Errorf("test/chart/compose.yaml has %d services, want the registry", len(c.Services))
	}
	for name, service := range c.Services {
		for _, p := range service.Ports {
			if !strings.HasPrefix(p, "127.0.0.1:") {
				t.Errorf("the service %s publishes %s: the registry is on the loopback address only", name, p)
			}
		}
	}

	var v map[string]any
	if err := yaml.Unmarshal([]byte(read(t, "deploy/helm/pandokos/Chart.yaml")), &v); err != nil {
		t.Fatal(err)
	}
	if v["version"] != v["appVersion"] {
		t.Errorf("the chart has version %v and appVersion %v: both are the version of the release", v["version"], v["appVersion"])
	}
	guide := read(t, "docs/operations/kubernetes.md")
	for _, want := range []string{"helm install pandokos oci://ghcr.io/pandokos/charts/pandokos@sha256:<digest>", "helm upgrade pandokos oci://ghcr.io/pandokos/charts/pandokos@sha256:<digest>",
		"oci://ghcr.io/pandokos/charts/pandokos --version <version>"} {
		if !strings.Contains(guide, want) {
			t.Errorf("the Kubernetes guide does not have %q", want)
		}
	}
	if strings.Contains(guide, "not published") {
		t.Error("the Kubernetes guide still says that the chart is not published")
	}
	// In the package a relative link leads nowhere.
	for _, m := range regexp.MustCompile(`\]\(([^)]*)\)`).FindAllStringSubmatch(read(t, "deploy/helm/pandokos/README.md"), -1) {
		if !strings.HasPrefix(m[1], "https://") {
			t.Errorf("the README of the chart has the relative link %s", m[1])
		}
	}
}
