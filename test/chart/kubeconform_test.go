//go:build chart

package chart

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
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

var kubeconformMu sync.Mutex

// kubeconform validates the objects for a version of Kubernetes. The schemas come from the network: they are kept
// under local/, and one run goes at a time, so each is downloaded once and not once for each render, which the server
// answers by refusing. One that did not arrive says nothing of the render: the run is tried again.
func kubeconform(tb testing.TB, objects []byte, version string, args ...string) (string, error) {
	tb.Helper()
	kubeconformMu.Lock()
	defer kubeconformMu.Unlock()
	schemas := filepath.Join(testutil.RepoRoot(tb), "local", "kubeconform")
	if err := os.MkdirAll(schemas, 0o750); err != nil {
		tb.Fatal(err)
	}
	args = append([]string{"-strict", "-summary", "-cache", schemas, "-kubernetes-version", version}, append(args, "-")...)
	res, err := run(tb, "", objects, "kubeconform", args...)
	for wait := 2 * time.Second; err != nil && wait <= 16*time.Second && strings.Contains(res, "failed downloading schema"); wait *= 2 {
		time.Sleep(wait)
		res, err = run(tb, "", objects, "kubeconform", args...)
	}
	return res, err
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
					res, err := kubeconform(t, out, version, "-schema-location", "default",
						"-schema-location", "https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json")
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
