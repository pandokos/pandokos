//go:build chart

package chart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

const requestCertKey = "listeners.inference.tls.request_client_certificate"

// requestsCertificate is the configured value of the key in the ConfigMap of the release (nil when not set).
func requestsCertificate(tb testing.TB, objs []Object) any {
	tb.Helper()
	return at(configOf(tb, objs), "listeners", "inference", "tls", "request_client_certificate")
}

// TestRequestClientCertificate is T-1361 (sprint 8.4, section 5.8): tls.inference.requestClientCertificate sets
// listeners.inference.tls.request_client_certificate in the configuration of the gateway and single pods (the
// migration job's own configuration does not carry it) and adds no volume and no Secret; the schema refuses
// true without tls.inference.secret and a value that is no boolean; the key inside config is refused with the
// value that sets it named; tls.inference.clientCA is no longer a value (refused as unknown, with or without
// content); ci/bound-tokens.yaml renders, and ci/mtls.yaml is gone.
func TestRequestClientCertificate(t *testing.T) {
	t.Parallel()

	t.Run("off by default", func(t *testing.T) {
		for _, f := range []string{"split.yaml", "single.yaml"} {
			if v := requestsCertificate(t, Render(t, f)); v != nil && v != false {
				t.Errorf("%s: the key is %v without the value", f, v)
			}
		}
	})

	t.Run("on: the key is set where the listener is", func(t *testing.T) {
		for _, c := range []struct{ values, deployment string }{{"split.yaml", "pandokos-gateway"}, {"single.yaml", "pandokos"}} {
			objs := Render(t, c.values, "tls.inference.requestClientCertificate=true")
			if v := requestsCertificate(t, objs); v != true {
				t.Errorf("%s: %s is %v, want true", c.values, requestCertKey, v)
			}
			plain := Render(t, c.values)
			// Nothing else is added: the authorities are data, not files.
			spec, base := podSpec(deployments(objs)[c.deployment]), podSpec(deployments(plain)[c.deployment])
			if len(list(spec, "volumes")) != len(list(base, "volumes")) || len(containers(spec)) != len(containers(base)) {
				t.Errorf("%s: the value adds a volume or a container to %s", c.values, c.deployment)
			}
			for _, c := range containers(spec) {
				for _, m := range list(c, "volumeMounts") {
					if strings.Contains(str(m, "name"), "client-ca") {
						t.Errorf("a client authority volume is mounted: %v", m)
					}
				}
			}
			for _, o := range objs {
				if o.Kind == "Secret" {
					t.Errorf("the value renders a Secret: %s", o.Name)
				}
			}
		}
		// The job that migrates never listens: its configuration does not carry the key.
		objs := Render(t, "split.yaml", "tls.inference.requestClientCertificate=true")
		var cfg map[string]any
		for _, o := range objs {
			if o.Kind == "ConfigMap" && o.Name == "pandokos-migrate-config" {
				if strings.Contains(str(o.Doc, "data", "config.yaml"), "request_client_certificate") {
					t.Error("the configuration of the migration job carries the key")
				}
				cfg = o.Doc
			}
		}
		if cfg == nil {
			t.Error("no ConfigMap of the migration job: the test looked at nothing")
		}
	})

	t.Run("the schema and the managed key refuse what is wrong", func(t *testing.T) {
		Render(t, "split.yaml", "tls.inference.requestClientCertificate=true") // the control: valid, renders
		for name, set := range map[string][]string{
			"true without the listener's own certificate": {"tls.inference.secret=", "tls.inference.requestClientCertificate=true"},
			"not a boolean":                  {"tls.inference.requestClientCertificate=maybe"},
			"a string true":                  {"tls.inference.requestClientCertificate=\"true\""},
			"clientCA with a Secret":         {"tls.inference.clientCA.secret=pandokos-client-ca"},
			"clientCA with a ConfigMap":      {"tls.inference.clientCA.configMap=pandokos-client-ca"},
			"clientCA alongside the boolean": {"tls.inference.requestClientCertificate=true", "tls.inference.clientCA.secret=a"},
		} {
			if err := RenderErr(t, "split.yaml", set...); err == nil {
				t.Errorf("%s: the render succeeded", name)
			}
		}
		err := RenderErr(t, "split.yaml", "config.listeners.inference.tls.request_client_certificate=true")
		if err == nil || !strings.Contains(err.Error(), requestCertKey) || !strings.Contains(err.Error(), "tls.inference.requestClientCertificate") {
			t.Errorf("the key inside config is refused with %v, want the key and the value that sets it named", err)
		}
		// false needs nothing.
		Render(t, "split.yaml", "tls.inference.secret=", "tls.inference.requestClientCertificate=false")
	})

	t.Run("the chart holds no certificate", func(t *testing.T) {
		out, err := template(t, Options{Values: "split.yaml", Set: []string{"tls.inference.requestClientCertificate=true"}})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "BEGIN CERTIFICATE") || strings.Contains(string(out), "PRIVATE KEY") {
			t.Error("the rendered chart holds PEM material")
		}
	})

	t.Run("the values file of the tests", func(t *testing.T) {
		root := filepath.Join(testutil.RepoRoot(t), "deploy", "helm", "pandokos", "ci")
		if _, err := os.Stat(filepath.Join(root, "mtls.yaml")); err == nil {
			t.Error("ci/mtls.yaml is still there: it is ci/bound-tokens.yaml now")
		}
		if _, err := os.Stat(filepath.Join(root, "bound-tokens.yaml")); err != nil {
			t.Fatalf("ci/bound-tokens.yaml: %v", err)
		}
		objs := Render(t, "bound-tokens.yaml")
		if v := requestsCertificate(t, objs); v != true {
			t.Errorf("ci/bound-tokens.yaml: %s is %v, want true", requestCertKey, v)
		}
	})
}
