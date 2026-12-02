//go:build chart

package chart

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testcert"
)

const mountPrefix = "/run/pandokos/secrets/"

// TestConfigAccepted is T-1276: the config.yaml of every file of ci/ passes "pandokos config check --role" for
// each role (every role for the single topology), with dummy files at the mounted paths: the mount prefix is
// replaced by a directory of the test.
func TestConfigAccepted(t *testing.T) {
	t.Parallel()
	bin := instance.Build(t)
	for _, f := range ciFiles {
		t.Run(f, func(t *testing.T) {
			t.Parallel()
			objs := Render(t, f)
			cm := find(t, objs, "ConfigMap", "pandokos-config")
			dir := t.TempDir()
			caFile, certFile, keyFile := testcert.Files(t, []string{"localhost"}, nil)
			var doc any
			if err := yaml.Unmarshal([]byte(str(cm.Doc, "data", "config.yaml")), &doc); err != nil {
				t.Fatal(err)
			}
			var walk func(v any, key string) any
			walk = func(v any, key string) any {
				switch x := v.(type) {
				case map[string]any:
					for k, e := range x {
						x[k] = walk(e, k)
					}
					return x
				case []any:
					for i, e := range x {
						x[i] = walk(e, key)
					}
					return x
				case string:
					rest, ok := strings.CutPrefix(x, mountPrefix)
					if !ok {
						return x
					}
					path := filepath.Join(dir, rest)
					if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
						t.Fatal(err)
					}
					// What the file is, from the key that names it.
					var content []byte
					switch {
					case strings.HasSuffix(key, "cert_file"):
						content = mustRead(t, certFile)
					case key == "key_file" && strings.Contains(rest, "tls"):
						content = mustRead(t, keyFile)
					case strings.HasSuffix(key, "ca_file"):
						content = mustRead(t, caFile)
					case key == "key_file" || key == "unwrap_key_files":
						content = []byte(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")) + "\n")
					default:
						content = []byte("dummy-secret-value-0123456789abcdef0123456789\n")
					}
					if err := os.WriteFile(path, content, 0o600); err != nil {
						t.Fatal(err)
					}
					return path
				}
				return v
			}
			rendered, err := yaml.Marshal(walk(doc, ""))
			if err != nil {
				t.Fatal(err)
			}
			cfg := filepath.Join(dir, "config.yaml")
			if err := os.WriteFile(cfg, rendered, 0o600); err != nil {
				t.Fatal(err)
			}
			roles := []string{"gateway", "admin", "worker"}
			if f == "single.yaml" {
				roles = append(roles, "gateway,admin,worker")
			}
			for _, role := range roles {
				code, out, errs := bin.Run(t, nil, "config", "check", "--config", cfg, "--role", role)
				if code != 0 {
					t.Errorf("config check --role %s: exit %d\n%s%s", role, code, out, errs)
				}
			}
		})
	}
}

func mustRead(tb testing.TB, path string) []byte {
	tb.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	return b
}
