//go:build chart

package chart

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// secretNamesOf returns every Secret name given in a values file of ci/ (the "secret:" and "secretName:"
// values), the canaries of the canary test.
func secretNamesOf(tb testing.TB, file string) []string {
	tb.Helper()
	b, err := os.ReadFile(filepath.Join(Dir(tb), "ci", file))
	if err != nil {
		tb.Fatal(err)
	}
	var doc any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		tb.Fatal(err)
	}
	var names []string
	var walk func(v any, key string)
	walk = func(v any, key string) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				walk(e, k)
			}
		case []any:
			for _, e := range x {
				walk(e, key)
			}
		case string:
			if (key == "secret" || key == "secretName") && x != "" && !slices.Contains(names, x) {
				names = append(names, x)
			}
		}
	}
	walk(doc, "")
	return names
}

// TestRenderedObjects is T-1268: the table of section 5.10 for split and single, no object of kind Secret, the
// canary values (Secret names) given in ci/ appear only where a Secret is referred to, and checksum/config.
func TestRenderedObjects(t *testing.T) {
	t.Parallel()
	t.Run("split", func(t *testing.T) {
		t.Parallel()
		objs := Render(t, "split.yaml")
		find(t, objs, "ConfigMap", "pandokos-config")
		deps := deployments(objs)
		if len(deps) != 3 {
			t.Fatalf("Deployments: %s, want gateway, admin and worker", describe(of(objs, "Deployment")))
		}
		for _, role := range []string{"gateway", "admin", "worker"} {
			d, ok := deps["pandokos-"+role]
			if !ok {
				t.Fatalf("no Deployment pandokos-%s", role)
			}
			var args []string
			for _, a := range list(container0(t, d), "args") {
				args = append(args, a.(string))
			}
			if want := []string{"serve", "--role", role}; !slices.Equal(args, want) {
				t.Errorf("%s: args %v, want %v", role, args, want)
			}
		}
		for _, svc := range []string{"pandokos-inference", "pandokos-admin"} {
			s := find(t, objs, "Service", svc)
			if v := str(s.Doc, "spec", "sessionAffinity"); v != "None" {
				t.Errorf("%s: sessionAffinity %q, want None", svc, v)
			}
			if typ := str(s.Doc, "spec", "type"); typ != "ClusterIP" {
				t.Errorf("%s: type %q, want ClusterIP", svc, typ)
			}
		}
		if n := len(of(objs, "Service")); n != 2 {
			t.Errorf("%d Services, want two: none for the worker or for the health port", n)
		}
		for _, o := range of(objs, "Service") {
			for _, p := range list(o.Doc, "spec", "ports") {
				if n, _ := num(p, "port"); n == 8082 {
					t.Errorf("%s exposes the health port", o.Name)
				}
			}
		}
		find(t, objs, "Job", "pandokos-migrate")
		find(t, objs, "ServiceAccount", "pandokos")
		if sa := find(t, objs, "ServiceAccount", "pandokos"); sa.Doc["automountServiceAccountToken"] == true {
			t.Error("the service account mounts its token")
		}
		if n := len(of(objs, "Ingress")); n != 0 {
			t.Errorf("%d Ingress objects with the default values, want none", n)
		}
		if n := len(of(objs, "ServiceMonitor")); n != 0 {
			t.Errorf("%d ServiceMonitor objects with the default values, want none", n)
		}
	})

	t.Run("single", func(t *testing.T) {
		t.Parallel()
		objs := Render(t, "single.yaml")
		deps := deployments(objs)
		d, ok := deps["pandokos"]
		if !ok || len(deps) != 1 {
			t.Fatalf("Deployments: %s, want one named pandokos", describe(of(objs, "Deployment")))
		}
		var args []string
		for _, a := range list(container0(t, d), "args") {
			args = append(args, a.(string))
		}
		if !slices.Equal(args, []string{"serve"}) {
			t.Errorf("args %v, want [serve]", args)
		}
		if n, _ := num(d.Doc, "spec", "replicas"); n != 2 {
			t.Errorf("replicas %d, want 2", n)
		}
		find(t, objs, "Service", "pandokos-inference")
		find(t, objs, "Service", "pandokos-admin")
	})

	for _, f := range ciFiles {
		t.Run("no Secret and no canary outside a reference: "+f, func(t *testing.T) {
			t.Parallel()
			objs := Render(t, f)
			if s := of(objs, "Secret"); len(s) > 0 {
				t.Fatalf("the chart rendered a Secret: %s", describe(s))
			}
			for _, name := range secretNamesOf(t, f) {
				for _, o := range objs {
					var walk func(v any, path []string)
					walk = func(v any, path []string) {
						switch x := v.(type) {
						case map[string]any:
							for k, e := range x {
								walk(e, append(path[:len(path):len(path)], k))
							}
						case []any:
							for _, e := range x {
								walk(e, path)
							}
						case string:
							if !strings.Contains(x, name) {
								return
							}
							last, parent := path[len(path)-1], ""
							if len(path) > 1 {
								parent = path[len(path)-2]
							}
							ok := last == "secretName" || (last == "name" && (parent == "secretKeyRef" || parent == "secret" || parent == "bearerTokenSecret" || parent == "volumes" || parent == "volumeMounts" || parent == "spec" || parent == "metadata"))
							if !ok {
								t.Errorf("%s/%s: the Secret name %q is at %s, where no Secret is referred to", o.Kind, o.Name, name, strings.Join(path, "."))
							}
						}
					}
					walk(o.Doc, nil)
				}
			}
		})
	}

	t.Run("checksum/config rolls every Deployment with the ConfigMap", func(t *testing.T) {
		t.Parallel()
		sum := func(objs []Object) map[string]string {
			out := map[string]string{}
			for name, d := range deployments(objs) {
				out[name] = str(d.Doc, "spec", "template", "metadata", "annotations", "checksum/config")
			}
			return out
		}
		a, b := sum(Render(t, "split.yaml")), sum(Render(t, "split.yaml", "config.support.enabled=true"))
		re := regexp.MustCompile(`^[0-9a-f]{64}$`)
		for name, v := range a {
			if !re.MatchString(v) {
				t.Errorf("%s: checksum/config %q, want a SHA-256 in hexadecimal", name, v)
			}
			if v == b[name] {
				t.Errorf("%s: checksum/config does not change with the ConfigMap", name)
			}
		}
		same := sum(Render(t, "split.yaml"))
		for name, v := range a {
			if same[name] != v {
				t.Errorf("%s: checksum/config is not stable between two renders", name)
			}
		}
	})
}

// TestImageByDigest is the proof of the supply-chain note of the threat model review of December 2026: with
// image.digest set, every container of every Deployment and of the migration job names the image by that digest
// and by no tag; without it, by the tag of the chart's appVersion.
func TestImageByDigest(t *testing.T) {
	t.Parallel()
	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	appVersion := regexp.MustCompile(`(?m)^appVersion: "?([0-9.]+)"?$`).FindSubmatch(mustRead(t, filepath.Join(Dir(t), "Chart.yaml")))
	if appVersion == nil {
		t.Fatal("Chart.yaml has no appVersion")
	}
	images := func(objs []Object) []string {
		var out []string
		for _, kind := range []string{"Deployment", "Job"} {
			for _, o := range of(objs, kind) {
				for _, c := range containers(podSpec(o)) {
					out = append(out, o.Name+" "+str(c, "image"))
				}
			}
		}
		return out
	}
	for _, values := range []string{"split.yaml", "single.yaml"} {
		got := images(Render(t, values, "image.digest="+digest))
		if len(got) < 2 {
			t.Fatalf("%s: %d containers", values, len(got))
		}
		for _, g := range got {
			if !strings.HasSuffix(g, " ghcr.io/pandokos/pandokos@"+digest) {
				t.Errorf("%s with a digest: %s", values, g)
			}
		}
		for _, g := range images(Render(t, values)) {
			if !strings.HasSuffix(g, " ghcr.io/pandokos/pandokos:"+string(appVersion[1])) {
				t.Errorf("%s without a digest: %s", values, g)
			}
		}
	}
}
