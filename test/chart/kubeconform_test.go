//go:build chart

package chart

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var reSummary = regexp.MustCompile(`Summary: (\d+) resources? found`)

func mustAtoi(tb testing.TB, s string) int {
	tb.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		tb.Fatal(err)
	}
	return n
}

// TestKubeconform is T-1267: every render is valid, strictly, for the oldest and the newest supported version
// of Kubernetes (1.35 and 1.37, section 5.11). The custom resource of the ServiceMonitor is checked against the
// catalogue of custom resource schemas.
func TestKubeconform(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"1.35.0", "1.37.0"} {
		for _, f := range ciFiles {
			for _, upgrade := range []bool{false, true} {
				name := version + " " + f
				if upgrade {
					name += " upgrade"
				}
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					out, err := template(t, Options{Values: f, Upgrade: upgrade})
					if err != nil {
						t.Fatalf("helm template: %v", err)
					}
					check := func() (string, error) {
						return run(t, "", out, "kubeconform", "-strict", "-summary", "-kubernetes-version", version,
							"-schema-location", "default",
							"-schema-location", "https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json", "-")
					}
					res, err := check()
					// The schemas come from the network: one that did not arrive says nothing of the render.
					for wait := 2 * time.Second; err != nil && wait <= 8*time.Second && strings.Contains(res, "failed downloading schema"); wait *= 2 {
						time.Sleep(wait)
						res, err = check()
					}
					if err != nil {
						t.Fatalf("kubeconform: %v\n%s", err, res)
					}
					// An empty render is valid and proves nothing: the summary must count the objects.
					m := reSummary.FindStringSubmatch(res)
					if m == nil || mustAtoi(t, m[1]) < 8 {
						t.Fatalf("kubeconform checked too few resources (want at least 8: the workloads, services, policies and the job):\n%s", res)
					}
				})
			}
		}
	}
}
