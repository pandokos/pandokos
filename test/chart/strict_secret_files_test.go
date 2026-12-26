//go:build chart

package chart

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

// The chart mounts every secret 0440 and asks the process to refuse a secret file that others can access; the
// values of the user can turn that off.
func TestStrictSecretFiles(t *testing.T) {
	t.Parallel()
	strictOf := func(o Object) (any, bool) {
		var doc map[string]any
		unmarshalConfig(t, o, &doc)
		v := at(doc, "security", "strict_secret_files")
		return v, v != nil
	}
	for _, f := range ciFiles {
		t.Run(f, func(t *testing.T) {
			objs := Render(t, f)
			if v, _ := strictOf(find(t, objs, "ConfigMap", "pandokos-config")); v != true {
				t.Errorf("security.strict_secret_files = %v, want true", v)
			}
			pods := append(of(objs, "Deployment"), of(objs, "Job")...)
			n := 0
			for _, o := range pods {
				for _, v := range list(podSpec(o), "volumes") {
					if str(v, "secret", "secretName") == "" {
						continue
					}
					n++
					if mode, ok := num(v, "secret", "defaultMode"); !ok || mode != 0o440 {
						t.Errorf("%s: volume %s has mode %o, want 440", o.Name, str(v, "name"), mode)
					}
				}
			}
			if n == 0 {
				t.Fatal("no Secret volume was rendered")
			}
		})
	}

	t.Run("the user's key wins", func(t *testing.T) {
		objs := Render(t, "split.yaml", "config.security.strict_secret_files=false")
		if v, _ := strictOf(find(t, objs, "ConfigMap", "pandokos-config")); v != false {
			t.Errorf("security.strict_secret_files = %v, want false", v)
		}
	})
}

// unmarshalConfig reads the configuration file of a ConfigMap.
func unmarshalConfig(tb testing.TB, o Object, into *map[string]any) {
	tb.Helper()
	if err := yaml.Unmarshal([]byte(str(o.Doc, "data", "config.yaml")), into); err != nil {
		tb.Fatalf("config.yaml: %v", err)
	}
}
