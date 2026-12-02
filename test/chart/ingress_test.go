//go:build chart

package chart

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

// configOf returns the decoded config.yaml of the ConfigMap of the release.
func configOf(tb testing.TB, objs []Object) map[string]any {
	tb.Helper()
	cm := find(tb, objs, "ConfigMap", "pandokos-config")
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(str(cm.Doc, "data", "config.yaml")), &doc); err != nil {
		tb.Fatalf("config.yaml: %v", err)
	}
	return doc
}

// TestIngress is T-1274 (section 5.10): two independent objects, off by default, class, annotations, hosts and
// TLS passed through, and auth.public_origin derived from the first host of the administration Ingress.
func TestIngress(t *testing.T) {
	t.Parallel()
	t.Run("off by default", func(t *testing.T) {
		if n := len(of(Render(t, "split.yaml"), "Ingress")); n != 0 {
			t.Errorf("%d Ingress objects by default", n)
		}
		if got := at(configOf(t, Render(t, "split.yaml")), "auth", "public_origin"); got != nil {
			t.Errorf("auth.public_origin %v with no Ingress to derive it from", got)
		}
	})
	t.Run("two independent objects", func(t *testing.T) {
		objs := Render(t, "ingress.yaml")
		in, ad := find(t, objs, "Ingress", "pandokos-inference"), find(t, objs, "Ingress", "pandokos-admin")
		for _, c := range []struct {
			o       Object
			host    string
			service string
			port    int
			secret  string
		}{
			{in, "api.example.test", "pandokos-inference", 8080, "pandokos-ingress-inference"},
			{ad, "admin.example.test", "pandokos-admin", 8081, "pandokos-ingress-admin"},
		} {
			if str(c.o.Doc, "spec", "ingressClassName") != "traefik" {
				t.Errorf("%s: class %q", c.o.Name, str(c.o.Doc, "spec", "ingressClassName"))
			}
			if str(c.o.Doc, "spec", "rules", 0, "host") != c.host {
				t.Errorf("%s: host %q, want %s", c.o.Name, str(c.o.Doc, "spec", "rules", 0, "host"), c.host)
			}
			backend := at(c.o.Doc, "spec", "rules", 0, "http", "paths", 0, "backend", "service")
			if str(backend, "name") != c.service {
				t.Errorf("%s: backend %q, want %s", c.o.Name, str(backend, "name"), c.service)
			}
			if n, _ := num(backend, "port", "number"); n != c.port {
				t.Errorf("%s: backend port %d, want %d", c.o.Name, n, c.port)
			}
			if str(c.o.Doc, "spec", "tls", 0, "secretName") != c.secret {
				t.Errorf("%s: tls secret %q, want %s", c.o.Name, str(c.o.Doc, "spec", "tls", 0, "secretName"), c.secret)
			}
		}
		// Each object has its own hosts: no rule of one is in the other.
		if str(in.Doc, "spec", "rules", 0, "host") == str(ad.Doc, "spec", "rules", 0, "host") {
			t.Error("the two Ingress objects have the same host")
		}
	})
	t.Run("one alone", func(t *testing.T) {
		objs := Render(t, "split.yaml", "ingress.admin.enabled=true", "ingress.admin.hosts[0].host=admin.only.test", "ingress.admin.hosts[0].paths[0].path=/", "ingress.admin.hosts[0].paths[0].pathType=Prefix")
		if len(of(objs, "Ingress")) != 1 {
			t.Fatalf("%s, want the administration Ingress alone", describe(of(objs, "Ingress")))
		}
		find(t, objs, "Ingress", "pandokos-admin")
	})
	t.Run("annotations pass through", func(t *testing.T) {
		objs := Render(t, "ingress.yaml", `ingress.admin.annotations.example\.io/buffering=off`, `ingress.inference.annotations.example\.io/timeout=1h`)
		if str(find(t, objs, "Ingress", "pandokos-admin").Doc, "metadata", "annotations", "example.io/buffering") != "off" {
			t.Error("the administration annotation did not pass through")
		}
		if str(find(t, objs, "Ingress", "pandokos-inference").Doc, "metadata", "annotations", "example.io/timeout") != "1h" {
			t.Error("the inference annotation did not pass through")
		}
		if v := str(find(t, objs, "Ingress", "pandokos-admin").Doc, "metadata", "annotations", "example.io/timeout"); v != "" {
			t.Errorf("an annotation of the inference Ingress is on the administration one: %q", v)
		}
	})
	t.Run("the public origin is derived and the user's wins", func(t *testing.T) {
		if got := str(configOf(t, Render(t, "ingress.yaml")), "auth", "public_origin"); got != "https://admin.example.test" {
			t.Errorf("auth.public_origin %q, want https://admin.example.test", got)
		}
		if got := str(configOf(t, Render(t, "ingress.yaml", "config.auth.public_origin=https://console.example.test")), "auth", "public_origin"); got != "https://console.example.test" {
			t.Errorf("auth.public_origin %q, want the configured https://console.example.test", got)
		}
	})
	t.Run("plaintext on the administration listener only without TLS", func(t *testing.T) {
		with := configOf(t, Render(t, "split.yaml"))
		if at(with, "listeners", "admin", "allow_plaintext") == true {
			t.Error("allow_plaintext with an administration TLS Secret")
		}
		without := configOf(t, Render(t, "split.yaml", "tls.admin.secret="))
		if at(without, "listeners", "admin", "allow_plaintext") != true {
			t.Errorf("allow_plaintext %v without an administration TLS Secret, want true (TLS ends at the ingress)", at(without, "listeners", "admin", "allow_plaintext"))
		}
	})
}
