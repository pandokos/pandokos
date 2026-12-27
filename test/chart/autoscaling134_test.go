//go:build chart

package chart

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func helmName() string {
	if h := os.Getenv("PANDOKOS_CHART_HELM"); h != "" {
		return h
	}
	return "helm"
}

var (
	configChecksum = regexp.MustCompile(`checksum/config: [0-9a-f]{64}`)
	chartLabel     = regexp.MustCompile(`helm\.sh/chart: pandokos-\S+`)
)

const strictSecretFilesBlock = "    security:\n      strict_secret_files: true\n"

const sharedRangeException = "              - 100.64.0.0/10\n"

// TestAutoscalerOffIsTheChartOfBefore is T-1639: with the autoscaler off (the default) the rendered output is byte for
// byte the one of the chart before sprint 13.4, for the values files that stand for a pool, a single process and a
// silo, with each Helm of the suite (testdata/before-13.4 holds what that chart rendered).
func TestAutoscalerOffIsTheChartOfBefore(t *testing.T) {
	t.Parallel()
	for _, values := range []string{"split", "single", "silo"} {
		t.Run(values, func(t *testing.T) {
			t.Parallel()
			want, err := os.ReadFile(filepath.Join("testdata", "before-13.4", values+"."+helmName()+".yaml"))
			if err != nil {
				t.Fatal(err)
			}
			for name, set := range map[string][]string{"by default": nil, "off explicitly": {"gateway.autoscaling.enabled=false"}} {
				// The image of then: the chart now has the version of the release.
				set = append(set, "image.tag=0.7.0")
				got, err := template(t, Options{Values: values + ".yaml", Set: set})
				if err != nil {
					t.Fatalf("%s: helm template: %v", name, err)
				}
				old, rendered := string(want), string(got)
				// The chart now asks for strict secret files: that block of the configuration, and with it the checksum
				// of the configuration, differ in every render.
				if !strings.Contains(rendered, strictSecretFilesBlock) {
					t.Fatalf("%s: the render of %s does not turn strict secret files on", name, values)
				}
				// The internet rule now excepts the shared range of carriers too: one line in each policy that has the rule.
				if !strings.Contains(rendered, sharedRangeException) {
					t.Fatalf("%s: the internet rule of %s does not except 100.64.0.0/10", name, values)
				}
				rendered = strings.ReplaceAll(rendered, sharedRangeException, "")
				rendered = configChecksum.ReplaceAllString(strings.ReplaceAll(rendered, strictSecretFilesBlock, ""), "checksum/config: -")
				old = configChecksum.ReplaceAllString(old, "checksum/config: -")
				// The label with the version of the chart, in both.
				rendered = chartLabel.ReplaceAllString(rendered, "helm.sh/chart: -")
				old = chartLabel.ReplaceAllString(old, "helm.sh/chart: -")
				if values == "silo" {
					// The silo's values file of then pinned a tenant and today's pins an organization (v1.0.0): that
					// line, and with it the checksum of the configuration, are the only differences.
					old = strings.ReplaceAll(old, "pinned_tenant:", "pinned_organization:")
				}
				if rendered != old {
					t.Errorf("%s: the render of %s is not the chart of before the sprint", name, values)
				}
			}
		})
	}
}

var onWithCPU = []string{"gateway.autoscaling.enabled=true", "gateway.resources.requests.cpu=500m"}

// TestAutoscalerOn is T-1640: one HorizontalPodAutoscaler for the gateway, no replicas on its deployment, the budget
// from minReplicas; single, an inverted range, a minimum below 1 and a missing CPU request fail with their
// messages; the schema refuses unknown members; kubeconform accepts the render.
func TestAutoscalerOn(t *testing.T) {
	t.Parallel()

	t.Run("one autoscaler for the gateway", func(t *testing.T) {
		objs := Render(t, "split.yaml", onWithCPU...)
		hpas := Find(objs, "HorizontalPodAutoscaler")
		if len(hpas) != 1 || hpas[0].Name != "pandokos-gateway" {
			t.Fatalf("%d autoscalers (%v), want one for the gateway", len(hpas), describe(hpas))
		}
		h := hpas[0]
		if str(h.Doc, "apiVersion") != "autoscaling/v2" {
			t.Errorf("apiVersion %q, want autoscaling/v2", str(h.Doc, "apiVersion"))
		}
		ref := mapAt(h.Doc, "spec", "scaleTargetRef")
		if str(ref, "apiVersion") != "apps/v1" || str(ref, "kind") != "Deployment" || str(ref, "name") != "pandokos-gateway" {
			t.Errorf("the target is %v, want the Deployment pandokos-gateway", ref)
		}
		if lo, _ := num(h.Doc, "spec", "minReplicas"); lo != 2 {
			t.Errorf("minReplicas %d, want the default 2", lo)
		}
		if hi, _ := num(h.Doc, "spec", "maxReplicas"); hi != 6 {
			t.Errorf("maxReplicas %d, want the default 6", hi)
		}
		metrics := list(h.Doc, "spec", "metrics")
		if len(metrics) != 1 || str(metrics[0], "resource", "name") != "cpu" || str(metrics[0], "resource", "target", "type") != "Utilization" {
			t.Fatalf("metrics %v, want a CPU utilization target only", metrics)
		}
		if n, _ := num(metrics[0], "resource", "target", "averageUtilization"); n != 70 {
			t.Errorf("the CPU target is %d, want 70", n)
		}
		if _, set := mapAt(Deployment(t, objs, "pandokos-gateway").Doc, "spec")["replicas"]; set {
			t.Error("the gateway's deployment has replicas: the autoscaler owns them")
		}
		for _, role := range []string{"admin", "worker"} {
			if _, set := mapAt(Deployment(t, objs, "pandokos-"+role).Doc, "spec")["replicas"]; !set {
				t.Errorf("the %s deployment lost its replicas", role)
			}
		}
	})

	t.Run("the memory target and the behavior", func(t *testing.T) {
		objs := Render(t, "split.yaml", append(onWithCPU, "gateway.resources.requests.memory=512Mi", "gateway.autoscaling.targetMemoryUtilizationPercentage=80",
			"gateway.autoscaling.minReplicas=3", "gateway.autoscaling.maxReplicas=9", "gateway.autoscaling.targetCPUUtilizationPercentage=60",
			"gateway.autoscaling.behavior.scaleDown.stabilizationWindowSeconds=300")...)
		h := Find(objs, "HorizontalPodAutoscaler")[0]
		var names []string
		for _, m := range list(h.Doc, "spec", "metrics") {
			names = append(names, str(m, "resource", "name"))
		}
		if strings.Join(names, ",") != "cpu,memory" {
			t.Errorf("metrics %v, want cpu and memory", names)
		}
		if n, _ := num(h.Doc, "spec", "behavior", "scaleDown", "stabilizationWindowSeconds"); n != 300 {
			t.Errorf("the behavior was not passed through: %v", at(h.Doc, "spec", "behavior"))
		}
		if lo, _ := num(h.Doc, "spec", "minReplicas"); lo != 3 {
			t.Errorf("minReplicas %d, want 3", lo)
		}
	})

	t.Run("the budget follows minReplicas", func(t *testing.T) {
		has := func(set ...string) bool {
			for _, o := range Find(Render(t, "split.yaml", append(append([]string{}, onWithCPU...), set...)...), "PodDisruptionBudget") {
				if o.Name == "pandokos-gateway" {
					return true
				}
			}
			return false
		}
		if !has("gateway.replicas=1") {
			t.Error("no budget for the gateway with minReplicas 2 and replicas 1: the budget uses minReplicas, not replicas")
		}
		if has("gateway.autoscaling.minReplicas=1") {
			t.Error("a budget for the gateway with minReplicas 1")
		}
	})

	t.Run("it fails with its message", func(t *testing.T) {
		for name, tc := range map[string]struct {
			values string
			set    []string
			want   string
		}{
			"the single topology":           {"single.yaml", onWithCPU, "single"},
			"an inverted range":             {"split.yaml", append([]string{"gateway.autoscaling.minReplicas=5", "gateway.autoscaling.maxReplicas=3"}, onWithCPU...), "minReplicas"},
			"a minimum below one":           {"split.yaml", append([]string{"gateway.autoscaling.minReplicas=0"}, onWithCPU...), "minReplicas"},
			"no CPU request":                {"split.yaml", []string{"gateway.autoscaling.enabled=true", "gateway.autoscaling.targetCPUUtilizationPercentage=70"}, "requests.cpu"},
			"no target":                     {"split.yaml", []string{"gateway.autoscaling.enabled=true", "gateway.autoscaling.targetCPUUtilizationPercentage=null", "gateway.resources.requests.cpu=500m"}, "needs a target"},
			"an unknown member":             {"split.yaml", append([]string{"gateway.autoscaling.nonsense=1"}, onWithCPU...), "nonsense"},
			"a target that is not a number": {"split.yaml", append([]string{"gateway.autoscaling.targetCPUUtilizationPercentage=high"}, onWithCPU...), "targetCPUUtilizationPercentage"},
		} {
			t.Run(name, func(t *testing.T) {
				err := RenderErr(t, tc.values, tc.set...)
				if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
					t.Errorf("the message %q does not say %q", err, tc.want)
				}
			})
		}
	})

	t.Run("kubeconform accepts it", func(t *testing.T) {
		for _, version := range []string{"1.35.0", "1.37.0"} {
			out, err := template(t, Options{Values: "split.yaml", Set: onWithCPU})
			if err != nil {
				t.Fatalf("helm template: %v", err)
			}
			res, err := kubeconform(t, out, version, "-schema-location", "default")
			if err != nil || !strings.Contains(res, "Invalid: 0, Errors: 0") {
				t.Fatalf("kubeconform %s: %v\n%s", version, err, res)
			}
		}
	})
}
