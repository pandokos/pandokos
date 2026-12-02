//go:build chart

package chart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// managedKeys are the keys the chart manages and refuses in config (section 5.10).
var managedKeys = []string{
	"database.gateway.password_file", "database.admin.password_file", "database.worker.password_file", "database.owner.password_file",
	"database.tls.ca_file",
	"vault.kek.local.key_file", "vault.kek.local.unwrap_key_files",
	"vault.kek.transit.auth.token_file", "vault.kek.transit.auth.approle.role_id_file", "vault.kek.transit.auth.approle.secret_id_file", "vault.kek.transit.tls.ca_file",
	"limits.store.valkey.password_file", "limits.store.valkey.sentinel.password_file", "limits.store.valkey.tls.ca_file",
	"listeners.inference.tls.cert_file", "listeners.inference.tls.key_file", "listeners.admin.tls.cert_file", "listeners.admin.tls.key_file",
	"auth.oidc.client_secret_file", "telemetry.otlp.headers_file", "listeners.health.metrics_token_file",
	"listeners.inference.address", "listeners.admin.address", "listeners.health.address",
	"shutdown.readiness_delay",
}

// TestManagedKeys is T-1275: each managed key set in config fails the render with "config.<key> is set by the
// chart", and each exists in the configuration reference.
func TestManagedKeys(t *testing.T) {
	t.Parallel()
	for _, key := range managedKeys {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			err := RenderErr(t, "split.yaml", "config."+key+"=x")
			if want := "config." + key + " is set by the chart"; !strings.Contains(err.Error(), want) {
				t.Errorf("the render failed with %q, want it to say %q", err, want)
			}
		})
	}
	t.Run("a key the chart does not manage passes through", func(t *testing.T) {
		objs := Render(t, "split.yaml", "config.support.enabled=true", "config.telemetry.metrics.prometheus=true")
		if got := at(configOf(t, objs), "telemetry", "metrics", "prometheus"); got != true {
			t.Errorf("telemetry.metrics.prometheus %v, want true: the user's config is passed unchanged", got)
		}
	})
	t.Run("each managed key is in the configuration reference", func(t *testing.T) {
		b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "operations", "configuration.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range managedKeys {
			if !strings.Contains(string(b), "`"+key+"`") {
				t.Errorf("%s is managed by the chart and not in docs/operations/configuration.md", key)
			}
		}
	})
}
