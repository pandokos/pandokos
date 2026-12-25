//go:build chart

package chart

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// TestSiloValues is T-1336 (sprint 8.3, section 5.13): ci/silo.yaml renders, passes helm lint --strict and the
// value schema, and makes the release a cell that serves one organization: tenancy.pinned_organization is an ID,
// tenancy.cell_name a name, and the release has a database, a store prefix and a key-encryption key of its
// own, none of which is the one of the pool's values file. The pin reaches the configuration of the pods, and
// the release is otherwise the chart as it is (no new object kind).
func TestSiloValues(t *testing.T) {
	t.Parallel()
	silo, pool := Render(t, "silo.yaml"), Render(t, "split.yaml")
	cfg, poolCfg := configOf(t, silo), configOf(t, pool)

	t.Run("the pin", func(t *testing.T) {
		id := str(cfg, "tenancy", "pinned_organization")
		if _, err := tenant.ParseID(id); err != nil {
			t.Errorf("tenancy.pinned_organization is %q: %v", id, err)
		}
		if name := str(cfg, "tenancy", "cell_name"); name == "" {
			t.Error("tenancy.cell_name is empty")
		}
		if got := at(poolCfg, "tenancy", "pinned_organization"); got != nil && got != "" {
			t.Errorf("the pool's values file pins %v", got)
		}
	})

	t.Run("a cell of its own", func(t *testing.T) {
		if str(cfg, "database", "name") == "" || str(cfg, "database", "name") == str(poolCfg, "database", "name") {
			t.Errorf("the silo's database is %q, the pool's %q: a cell has a database of its own", str(cfg, "database", "name"), str(poolCfg, "database", "name"))
		}
		prefix := str(cfg, "limits", "store", "valkey", "key_prefix")
		if prefix == "" || prefix == str(poolCfg, "limits", "store", "valkey", "key_prefix") {
			t.Errorf("the silo's store prefix is %q: a cell has a prefix of its own", prefix)
		}
		kek := func(objs []Object) map[string]bool {
			return secretNames(podSpec(deployments(objs)["pandokos-gateway"]))
		}
		if !kek(silo)["pandokos-kek-acme"] || kek(silo)["pandokos-kek"] {
			t.Errorf("the silo's gateway mounts %v, want a key-encryption key of its own (pandokos-kek-acme) and not the pool's", kek(silo))
		}
	})

	t.Run("the pin is in the pods that serve", func(t *testing.T) {
		if len(of(silo, "ConfigMap")) != len(of(pool, "ConfigMap")) || len(of(silo, "Deployment")) != len(of(pool, "Deployment")) {
			t.Errorf("the silo renders %s, the pool %s: a cell is the same chart", describe(silo), describe(pool))
		}
		for _, name := range []string{"pandokos-gateway", "pandokos-admin", "pandokos-worker"} {
			if _, ok := deployments(silo)[name]; !ok {
				t.Errorf("no Deployment %s in the silo", name)
			}
		}
	})

	t.Run("lint and schema", func(t *testing.T) {
		for _, helm := range []string{"helm", "helm3"} {
			if out, err := run(t, "", nil, helm, "lint", "--strict", Dir(t), "-f", valuesPath(t, "silo.yaml")); err != nil {
				t.Errorf("%s lint --strict: %v\n%s", helm, err, out)
			}
		}
		for name, set := range map[string]string{
			"a pin that is not an ID": "config.tenancy.pinned_organization=acme",
			"an unknown tenancy key":  "config.tenancy.nonsense=1",
		} {
			if err := RenderErr(t, "silo.yaml", set); err == nil {
				t.Errorf("%s: the render succeeded", name)
			}
		}
	})

	// T-2113: a values file of an earlier version that pins a tenant does not render, and the message names
	// the key that replaces it, also when the value is empty.
	t.Run("the removed pin of a tenant", func(t *testing.T) {
		const want = "removed in v1.0.0: set tenancy.pinned_organization to the organization of the tenant"
		for _, set := range []string{"config.tenancy.pinned_tenant=11111111-2222-4333-8444-555555555555", "config.tenancy.pinned_tenant="} {
			for _, helm := range []string{"helm", "helm3"} {
				_, err := template(t, Options{Values: "silo.yaml", Set: []string{set}, Helm: helm})
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%s template --set %s: %v, want %q", helm, set, err, want)
				}
			}
		}
	})
}
