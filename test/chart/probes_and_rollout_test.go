//go:build chart

package chart

import (
	"strings"
	"testing"
)

// TestProbesAndRollout is T-1270 (section 5.10, "Pods" and "Roll-out"): the probes, the strategy,
// minReadySeconds, the grace period computed from the values, the delay in the ConfigMap and budgets only
// above one replica.
func TestProbesAndRollout(t *testing.T) {
	t.Parallel()
	objs := Render(t, "split.yaml")
	deps := deployments(objs)

	for _, role := range []string{"gateway", "admin", "worker"} {
		t.Run(role+" probes", func(t *testing.T) {
			c := containers(podSpec(deps["pandokos-"+role]))
			if len(c) != 1 {
				t.Fatalf("%d containers, want one", len(c))
			}
			cn := c[0]
			if str(cn, "startupProbe", "httpGet", "path") != "/healthz" || str(cn, "livenessProbe", "httpGet", "path") != "/healthz" || str(cn, "readinessProbe", "httpGet", "path") != "/readyz" {
				t.Errorf("probe paths: startup %q, liveness %q, readiness %q", str(cn, "startupProbe", "httpGet", "path"), str(cn, "livenessProbe", "httpGet", "path"), str(cn, "readinessProbe", "httpGet", "path"))
			}
			for _, p := range []string{"startupProbe", "livenessProbe", "readinessProbe"} {
				if port := at(cn, p, "httpGet", "port"); port != "health" && port != 8082 {
					t.Errorf("%s probes port %v, want health", p, port)
				}
			}
			if n, _ := num(cn, "startupProbe", "periodSeconds"); n != 5 {
				t.Errorf("startupProbe period %d, want 5", n)
			}
			if n, _ := num(cn, "startupProbe", "failureThreshold"); n != 30 {
				t.Errorf("startupProbe failureThreshold %d, want 30 (150 s allowance / 5)", n)
			}
			if n, _ := num(cn, "livenessProbe", "periodSeconds"); n != 10 {
				t.Errorf("livenessProbe period %d, want 10", n)
			}
			if n, _ := num(cn, "livenessProbe", "failureThreshold"); n != 3 {
				t.Errorf("livenessProbe failureThreshold %d, want 3", n)
			}
			if n, _ := num(cn, "readinessProbe", "periodSeconds"); n != 2 {
				t.Errorf("readinessProbe period %d, want 2", n)
			}
			if n, _ := num(cn, "readinessProbe", "failureThreshold"); n != 2 {
				t.Errorf("readinessProbe failureThreshold %d, want 2", n)
			}
			if n, _ := num(cn, "readinessProbe", "successThreshold"); n != 1 {
				t.Errorf("readinessProbe successThreshold %d, want 1", n)
			}
			if at(cn, "lifecycle", "preStop") != nil {
				t.Error("a preStop hook: the image has no shell, the delay is inside the process")
			}
		})
	}

	t.Run("strategy and grace period", func(t *testing.T) {
		for _, role := range []string{"gateway", "admin"} {
			d := deps["pandokos-"+role]
			if str(d.Doc, "spec", "strategy", "type") != "RollingUpdate" {
				t.Errorf("%s: strategy %q", role, str(d.Doc, "spec", "strategy", "type"))
			}
			if n, ok := num(d.Doc, "spec", "strategy", "rollingUpdate", "maxSurge"); !ok || n != 1 {
				t.Errorf("%s: maxSurge %v, want 1", role, at(d.Doc, "spec", "strategy", "rollingUpdate", "maxSurge"))
			}
			if n, ok := num(d.Doc, "spec", "strategy", "rollingUpdate", "maxUnavailable"); !ok || n != 0 {
				t.Errorf("%s: maxUnavailable %v, want 0", role, at(d.Doc, "spec", "strategy", "rollingUpdate", "maxUnavailable"))
			}
			if n, _ := num(d.Doc, "spec", "minReadySeconds"); n != 5 {
				t.Errorf("%s: minReadySeconds %d, want 5", role, n)
			}
			// readiness delay 10 + drain timeout 30 + ledger flush 10 + 10
			if n, _ := num(podSpec(d), "terminationGracePeriodSeconds"); n != 60 {
				t.Errorf("%s: terminationGracePeriodSeconds %d, want 60 with the defaults", role, n)
			}
		}
		w := deps["pandokos-worker"]
		if n, ok := num(w.Doc, "spec", "strategy", "rollingUpdate", "maxSurge"); !ok || n != 1 {
			t.Errorf("worker: maxSurge %v, want 1", at(w.Doc, "spec", "strategy", "rollingUpdate", "maxSurge"))
		}
		if n, ok := num(w.Doc, "spec", "strategy", "rollingUpdate", "maxUnavailable"); !ok || n != 1 {
			t.Errorf("worker: maxUnavailable %v, want 1", at(w.Doc, "spec", "strategy", "rollingUpdate", "maxUnavailable"))
		}
		if n, _ := num(podSpec(w), "terminationGracePeriodSeconds"); n != 31 {
			t.Errorf("worker: terminationGracePeriodSeconds %d, want 31 (flush 10 + jobs 10 + leave 1 + 10)", n)
		}
	})

	t.Run("single topology: recreate when the counters live in the process", func(t *testing.T) {
		// With the memory store an old and a new pod side by side would each count the limits alone.
		strategy := func(o []Object) (string, any) {
			d := deployments(o)["pandokos"]
			return str(d.Doc, "spec", "strategy", "type"), at(d.Doc, "spec", "strategy", "rollingUpdate")
		}
		for _, set := range [][]string{
			{"config.limits.store.kind=memory"},
			{"config.limits=null"},
		} {
			typ, ru := strategy(Render(t, "single.yaml", append([]string{"single.replicas=1"}, set...)...))
			if typ != "Recreate" || ru != nil {
				t.Errorf("%v: strategy %q, rollingUpdate %v, want Recreate alone", set, typ, ru)
			}
		}
		if typ, _ := strategy(Render(t, "single.yaml")); typ != "RollingUpdate" {
			t.Errorf("single with the shared counter store: strategy %q, want RollingUpdate", typ)
		}
	})

	t.Run("the grace period is computed from the values", func(t *testing.T) {
		o := Render(t, "split.yaml", "shutdown.readinessDelay=20s", "config.shutdown.drain_timeout=45s", "config.ledger.shutdown_flush_timeout=15s")
		if n, _ := num(podSpec(deployments(o)["pandokos-gateway"]), "terminationGracePeriodSeconds"); n != 20+45+15+10 {
			t.Errorf("terminationGracePeriodSeconds %d, want %d", n, 20+45+15+10)
		}
		o = Render(t, "split.yaml", "startup.allowanceSeconds=300")
		c := container0(t, deployments(o)["pandokos-gateway"])
		if n, _ := num(c, "startupProbe", "failureThreshold"); n != 60 {
			t.Errorf("startupProbe failureThreshold %d, want 60 for an allowance of 300 s", n)
		}
	})

	t.Run("the delay is in the ConfigMap", func(t *testing.T) {
		cm := find(t, objs, "ConfigMap", "pandokos-config")
		data := str(cm.Doc, "data", "config.yaml")
		if data == "" {
			t.Fatal("the ConfigMap has no config.yaml")
		}
		if !strings.Contains(data, "readiness_delay: 10s") {
			t.Errorf("config.yaml does not hold shutdown.readiness_delay of 10s:\n%s", data)
		}
	})

	t.Run("budgets only above one replica", func(t *testing.T) {
		pdbs := of(objs, "PodDisruptionBudget")
		if len(pdbs) != 1 || pdbs[0].Name != "pandokos-gateway" {
			t.Fatalf("budgets %s, want one for the gateway (two replicas) and none for admin and worker (one)", describe(pdbs))
		}
		if n, ok := num(pdbs[0].Doc, "spec", "maxUnavailable"); !ok || n != 1 {
			t.Errorf("maxUnavailable %v, want 1", at(pdbs[0].Doc, "spec", "maxUnavailable"))
		}
		more := Render(t, "split.yaml", "admin.replicas=2", "worker.replicas=3")
		if n := len(of(more, "PodDisruptionBudget")); n != 3 {
			t.Errorf("%d budgets with every component above one replica, want 3", n)
		}
		off := Render(t, "split.yaml", "podDisruptionBudget.enabled=false")
		if n := len(of(off, "PodDisruptionBudget")); n != 0 {
			t.Errorf("%d budgets with them disabled", n)
		}
		single := Render(t, "single.yaml")
		if n := len(of(single, "PodDisruptionBudget")); n != 1 {
			t.Errorf("%d budgets for two identical pods, want 1", n)
		}
		one := Render(t, "single.yaml", "single.replicas=1")
		if n := len(of(one, "PodDisruptionBudget")); n != 0 {
			t.Errorf("%d budgets for one pod", n)
		}
	})
}
