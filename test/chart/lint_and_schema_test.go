//go:build chart

package chart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLintAndSchema is T-1266: "helm lint --strict" passes with every file of ci/, with Helm 4 and with Helm 3,
// and the schema of the values refuses a table of wrong values.
func TestLintAndSchema(t *testing.T) {
	t.Parallel()
	for _, helm := range []string{"helm", "helm3"} {
		for _, f := range ciFiles {
			t.Run(helm+" lint "+f, func(t *testing.T) {
				t.Parallel()
				out, err := run(t, "", nil, helm, "lint", "--strict", Dir(t), "-f", valuesPath(t, f))
				if err != nil {
					t.Fatalf("helm lint --strict: %v\n%s", err, out)
				}
			})
		}
	}
	for _, f := range ciFiles {
		t.Run("the chart renders its objects with "+f, func(t *testing.T) {
			t.Parallel()
			// A lint of a chart without templates proves nothing: each file must render the workloads.
			objs := Render(t, f)
			if len(of(objs, "Deployment")) == 0 || len(of(objs, "ConfigMap")) == 0 || len(of(objs, "Service")) == 0 {
				t.Fatalf("%s renders %s: no workload, configuration or service", f, describe(objs))
			}
		})
	}
	wrong := []struct{ name, set string }{
		{"an unknown topology", "topology=triple"},
		{"a negative replica count", "gateway.replicas=-1"},
		{"replicas that are not a number", "gateway.replicas=many"},
		{"an unknown pull policy", "image.pullPolicy=Sometimes"},
		{"a digest that is not one", "image.digest=sha256:abc"},
		{"an unknown top-level key", "extra=1"},
		{"an unknown key inside a component", "worker.nonsense=1"},
		{"a service of an unknown type", "service.inference.type=Magic"},
		{"a network policy switch that is not a boolean", "networkPolicy.enabled=maybe"},
		{"a rolling-only flag that is not a boolean", "migration.rollingOnly=sometimes"},
		{"a readiness delay that is not a duration", "shutdown.readinessDelay=soon"},
		{"a startup allowance of zero", "startup.allowanceSeconds=0"},
		{"a database password without a secret name", "database.passwords.gateway.secret="},
		{"an unknown key of a database password", "database.passwords.gateway.file=x"},
		{"a pod disruption budget that is not a boolean", "podDisruptionBudget.enabled=2"},
	}
	for _, c := range wrong {
		t.Run("the schema refuses "+c.name, func(t *testing.T) {
			t.Parallel()
			for _, helm := range []string{"helm", "helm3"} {
				_, err := template(t, Options{Values: "split.yaml", Set: []string{c.set}, Helm: helm})
				if err == nil {
					t.Errorf("%s rendered with --set %s", helm, c.set)
				} else if !strings.Contains(err.Error(), "values") && !strings.Contains(err.Error(), "schema") && !strings.Contains(err.Error(), "invalid") {
					t.Logf("%s: the refusal does not name the values or the schema: %.200s", helm, err)
				}
			}
		})
	}
}

// TestEgressRulesNameTheirDestinations: every egress rule of the values names at least one destination, and a member
// that a rule, a peer or a port does not have is refused with its path, in all seven lists.
func TestEgressRulesNameTheirDestinations(t *testing.T) {
	t.Parallel()
	const peer = "{ipBlock: {cidr: 10.20.0.0/24}}"
	lists := []string{"database", "counterStore", "keyService", "collector", "extra.gateway", "extra.admin", "extra.worker"}
	// values writes a file that gives one list one rule.
	values := func(t *testing.T, list, rule string) string {
		inner := list + ": [" + rule + "]"
		if role, ok := strings.CutPrefix(list, "extra."); ok {
			inner = "extra: {" + role + ": [" + rule + "]}"
		}
		file := filepath.Join(t.TempDir(), "values.yaml")
		if err := os.WriteFile(file, []byte("networkPolicy: {egress: {"+inner+"}}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	for _, c := range []struct {
		name, rule string
		refused    bool
	}{
		{"a destination and a port", "{to: [" + peer + "], ports: [5432]}", false},
		{"a destination and a port with its protocol", "{to: [" + peer + "], ports: [{port: 5432, protocol: TCP}]}", false},
		{"a destination and a range of ports", "{to: [{namespaceSelector: {}, podSelector: {matchLabels: {app: db}}}], ports: [{port: 5432, endPort: 5440}]}", false},
		{"every address written out", "{to: [{ipBlock: {cidr: 0.0.0.0/0}}], ports: [5432]}", false},
		{"every port of a destination", "{to: [" + peer + "]}", false},
		{"no destination", "{ports: [5432]}", true},
		{"an empty list of destinations", "{to: [], ports: [5432]}", true},
		{"destinations that are null", "{to: null, ports: [5432]}", true},
		{"a destination that names nothing", "{to: [{}], ports: [5432]}", true},
		{"a misspelled list of destinations", "{too: [" + peer + "], ports: [5432]}", true},
		{"a misspelled selector of a destination", "{to: [{namespaceSelector: {}, podSelectors: {matchLabels: {app: db}}}], ports: [5432]}", true},
		{"a misspelled list of ports", "{to: [" + peer + "], port: [5432]}", true},
		{"an empty list of ports", "{to: [" + peer + "], ports: []}", true},
		{"a misspelled member of a port", "{to: [" + peer + "], ports: [{prot: 5432}]}", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, helm := range []string{"helm", "helm3"} {
				for _, list := range lists {
					_, err := template(t, Options{Values: "split.yaml", More: values(t, list, c.rule), Helm: helm})
					switch {
					case !c.refused && err != nil:
						t.Errorf("%s refuses egress.%s %s: %v", helm, list, c.rule, err)
					case c.refused && err == nil:
						t.Errorf("%s renders egress.%s %s", helm, list, c.rule)
					case c.refused && !strings.Contains(err.Error(), "/networkPolicy/egress/"+strings.ReplaceAll(list, ".", "/")):
						t.Errorf("%s: the refusal of egress.%s does not name it: %v", helm, list, err)
					}
				}
			}
		})
	}
}
