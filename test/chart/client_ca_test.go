//go:build chart

package chart

import (
	"strings"
	"testing"
)

const clientCAKey = "listeners.inference.tls.client_ca_file"

// clientCAPath is the configured path of the client authorities in the ConfigMap, or "".
func clientCAPath(tb testing.TB, objs []Object) string {
	tb.Helper()
	return str(configOf(tb, objs), "listeners", "inference", "tls", "client_ca_file")
}

// mountOf returns the volume that the first container of the pod mounts at a directory that holds path, and the
// directory, read-only or not; "" when there is none.
func mountOf(spec map[string]any, path string) (volume map[string]any, mount map[string]any) {
	for _, c := range containers(spec) {
		for _, m := range list(c, "volumeMounts") {
			dir := strings.TrimSuffix(str(m, "mountPath"), "/")
			if dir != "" && (path == dir || strings.HasPrefix(path, dir+"/")) {
				for _, v := range list(spec, "volumes") {
					if str(v, "name") == str(m, "name") {
						mm, _ := m.(map[string]any)
						vv, _ := v.(map[string]any)
						return vv, mm
					}
				}
			}
		}
	}
	return nil, nil
}

// TestClientCAMount is T-1335 (sprint 8.3, section 5.13): tls.inference.clientCA names a Secret or a ConfigMap that
// is mounted read-only in the gateway pods (and in the single pod) and in no other pod, its path is the value of
// listeners.inference.tls.client_ca_file, the key is ca.crt unless the value says otherwise, the schema refuses it
// without the listener's own certificate and with both sources, the key of the configuration is managed (refused
// inside config), and no certificate or key is in what the chart renders.
func TestClientCAMount(t *testing.T) {
	t.Parallel()

	t.Run("a Secret is mounted in the gateway pods only", func(t *testing.T) {
		objs := Render(t, "split.yaml", "tls.inference.clientCA.secret=pandokos-client-ca")
		deps := deployments(objs)
		path := clientCAPath(t, objs)
		if !strings.HasPrefix(path, mountPrefixForTest) || !strings.HasSuffix(path, "/ca.crt") {
			t.Fatalf("%s is %q, want a path under %s that ends in /ca.crt", clientCAKey, path, mountPrefixForTest)
		}
		vol, mount := mountOf(podSpec(deps["pandokos-gateway"]), path)
		if vol == nil || str(vol, "secret", "secretName") != "pandokos-client-ca" || mount["readOnly"] != true {
			t.Errorf("the gateway pod does not mount the Secret read-only at the path: volume %v, mount %v", vol, mount)
		}
		for _, name := range []string{"pandokos-admin", "pandokos-worker"} {
			if secretNames(podSpec(deps[name]))["pandokos-client-ca"] {
				t.Errorf("%s mounts the client authorities, which only the inference listener reads", name)
			}
		}
		if secretNames(podSpec(find(t, objs, "Job", "pandokos-migrate")))["pandokos-client-ca"] {
			t.Error("the migration job mounts the client authorities")
		}
		// Without the value, nothing is mounted and nothing is configured.
		plain := Render(t, "split.yaml")
		if clientCAPath(t, plain) != "" || secretNames(podSpec(deployments(plain)["pandokos-gateway"]))["pandokos-client-ca"] {
			t.Error("the client authorities are configured or mounted without the value")
		}
	})

	t.Run("the key and a ConfigMap", func(t *testing.T) {
		objs := Render(t, "split.yaml", "tls.inference.clientCA.configMap=pandokos-client-ca", "tls.inference.clientCA.key=bundle.pem")
		path := clientCAPath(t, objs)
		if !strings.HasSuffix(path, "/bundle.pem") {
			t.Errorf("%s is %q, want the key bundle.pem", clientCAKey, path)
		}
		vol, mount := mountOf(podSpec(deployments(objs)["pandokos-gateway"]), path)
		if vol == nil || str(vol, "configMap", "name") != "pandokos-client-ca" || mount["readOnly"] != true {
			t.Errorf("the gateway pod does not mount the ConfigMap read-only: volume %v, mount %v", vol, mount)
		}
	})

	t.Run("the single pod mounts it", func(t *testing.T) {
		objs := Render(t, "single.yaml", "tls.inference.clientCA.secret=pandokos-client-ca")
		spec := podSpec(deployments(objs)["pandokos"])
		if vol, _ := mountOf(spec, clientCAPath(t, objs)); vol == nil || str(vol, "secret", "secretName") != "pandokos-client-ca" {
			t.Errorf("the single pod does not mount the Secret at %q", clientCAPath(t, objs))
		}
	})

	t.Run("the value schema and the managed key refuse what is wrong", func(t *testing.T) {
		Render(t, "split.yaml", "tls.inference.clientCA.secret=a") // the control: the same value, valid, renders
		for name, set := range map[string][]string{
			"without the listener's own certificate": {"tls.inference.secret=", "tls.inference.clientCA.secret=pandokos-client-ca"},
			"a Secret and a ConfigMap":               {"tls.inference.clientCA.secret=a", "tls.inference.clientCA.configMap=b"},
			"an unknown member":                      {"tls.inference.clientCA.secret=a", "tls.inference.clientCA.nonsense=1"},
			"a key that is a path":                   {"tls.inference.clientCA.secret=a", "tls.inference.clientCA.key=../x"},
		} {
			if err := RenderErr(t, "split.yaml", set...); err == nil {
				t.Errorf("%s: the render succeeded", name)
			}
		}
		err := RenderErr(t, "split.yaml", "tls.inference.clientCA.secret=pandokos-client-ca", "config.listeners.inference.tls.client_ca_file=/etc/x.pem")
		if err == nil || !strings.Contains(err.Error(), clientCAKey) || !strings.Contains(err.Error(), "tls.inference.clientCA") {
			t.Errorf("the key inside config is refused with %v, want the key and the value that sets it named", err)
		}
	})

	t.Run("the chart holds no certificate", func(t *testing.T) {
		out, err := template(t, Options{Values: "split.yaml", Set: []string{"tls.inference.clientCA.secret=pandokos-client-ca"}})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "BEGIN CERTIFICATE") || strings.Contains(string(out), "PRIVATE KEY") {
			t.Error("the rendered chart holds PEM material: it names Secrets and paths only")
		}
	})
}

// mountPrefixForTest is the directory under which the chart mounts every secret (mountPrefix of the tests that
// are built with the same tag).
const mountPrefixForTest = "/run/pandokos/secrets/"
