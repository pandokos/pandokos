//go:build kind

package kind

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestChartUpgradeThatDoesNotRoll is T-2713: the previous release, its chart and the image that
// test/upgrade/PREVIOUS pins by digest, upgraded to this tree as the Kubernetes guide says for a minor that does
// not roll (docs/operations/kubernetes.md, "Upgrading"): helm upgrade is refused and changes no pod; then the
// Deployments are scaled to zero and helm upgrade runs with migration.rollingOnly=false. Afterwards every
// Deployment has its replicas, they are ready, and a call with a key made before the upgrade is served.
func TestChartUpgradeThatDoesNotRoll(t *testing.T) {
	started := time.Now()
	defer func() {
		t.Logf("the upgrade that does not roll, cluster included: %s", time.Since(started).Round(time.Second))
	}()
	oldChart, pinned := previousRelease(t)
	s := newSite(t)
	values := s.values("split", inferenceValues)
	oldImage, err := s.c.loadPinned(pinned)
	if err != nil {
		t.Fatalf("the image of the previous release: %v", err)
	}
	s.c.Load(os.Getenv("PANDOKOS_TEST_IMAGE"))
	repo, tag, _ := strings.Cut(oldImage, ":")
	if out, err := s.c.Helm(append([]string{"install", release, oldChart, "-n", s.ns, "-f", values, "--wait", "--timeout", "8m",
		"--set", "image.repository=" + repo, "--set", "image.tag=" + tag}, verbose...)...); err != nil {
		t.Fatalf("helm install of the previous release: %v\n%s", err, out)
	}
	s.initAndCatalogue(release + "-admin")
	tn := s.tenant("a")
	s.answers(tn)

	// The steps before the upgrade, while the previous release serves.
	pandokos := func(args ...string) string {
		t.Helper()
		return s.c.Kubectl(append([]string{"exec", "-n", s.ns, "deploy/" + release + "-admin", "--", "/pandokos"}, args...)...)
	}
	pandokos("upgrade", "complete")
	if out := pandokos("upgrade", "status"); !strings.Contains(out, "completed upgrade: schema version 44") {
		t.Fatalf("upgrade status of the previous release:\n%s", out)
	}

	deployments := func(field string) string {
		return s.c.Kubectl("get", "deployment", "-n", s.ns, "-l", "app.kubernetes.io/instance="+release,
			"-o", `jsonpath={range .items[*]}{.metadata.name}=`+field+` {end}`)
	}
	uids := func() []string {
		return strings.Fields(s.c.Kubectl("get", "pods", "-n", s.ns, "-l", "app.kubernetes.io/instance="+release, "-o", "jsonpath={.items[*].metadata.uid}"))
	}
	wanted, before := deployments("{.spec.replicas}"), uids()

	// The upgrade as for a rolling minor is refused, and no pod changes.
	out, err := s.upgrade(values, "PANDOKOS_TEST_IMAGE")
	if err == nil {
		t.Fatalf("helm upgrade with the rolling-only job succeeded:\n%s", out)
	}
	jobLog, _ := s.c.run("", "kubectl", "logs", "-n", s.ns, "job/"+release+"-migrate", "--tail=-1")
	if !strings.Contains(jobLog, "migration refused") && !strings.Contains(out, "migration refused") {
		t.Errorf("neither the migration Job's log nor helm's output says \"migration refused\":\n%s\n%s", jobLog, out)
	}
	if after := uids(); !sameSet(before, after) {
		t.Errorf("the refused upgrade changed the pods: %q, then %q", before, after)
	}
	s.answers(tn)

	// Stop, migrate, start.
	s.c.Kubectl("-n", s.ns, "scale", "deployment", "--selector", "app.kubernetes.io/instance="+release, "--replicas=0")
	out, err = s.upgrade(values, "PANDOKOS_TEST_IMAGE", "--set", "migration.rollingOnly=false")
	if err != nil {
		t.Fatalf("helm upgrade with migration.rollingOnly=false: %v\n%s", err, out)
	}
	if got := deployments("{.spec.replicas}"); got != wanted {
		t.Errorf("replicas after the upgrade: %s, want %s", got, wanted)
	}
	for _, d := range strings.Fields(wanted) {
		name, _, _ := strings.Cut(d, "=")
		s.c.Kubectl("rollout", "status", "deployment/"+name, "-n", s.ns, "--timeout=240s")
	}
	if got := deployments("{.status.readyReplicas}"); got != wanted {
		t.Errorf("ready replicas after the upgrade: %s, want %s", got, wanted)
	}
	pandokos("upgrade", "complete")
	if out := pandokos("upgrade", "status"); strings.Contains(out, "completed upgrade: schema version 44") {
		t.Errorf("upgrade status after upgrade complete still names the previous schema:\n%s", out)
	}
	s.answers(tn)
	s.canaries.Scan(t, "pod logs", s.logs())
}

// answers waits for a call of the tenant through the ingress to be served.
func (s *site) answers(tn *fixture.Tenant) {
	s.t.Helper()
	client, base := s.ingressClient()
	WaitFor(s.t, 90*time.Second, "a call to be served through the ingress", func() bool {
		req, err := http.NewRequest(http.MethodPost, base+"/openai/v1/chat/completions",
			strings.NewReader(`{"model":"fake-basic","messages":[{"role":"user","content":"call"}]}`))
		if err != nil {
			s.t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tn.Key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode == http.StatusOK
	})
}

// previousRelease returns the chart of the previous release, as its commit holds it, and the image that
// test/upgrade/PREVIOUS pins by digest.
func previousRelease(t *testing.T) (chart, image string) {
	t.Helper()
	root := testutil.RepoRoot(t)
	b, err := os.ReadFile(filepath.Join(root, "test", "upgrade", "PREVIOUS"))
	if err != nil {
		t.Fatal(err)
	}
	pin := map[string]string{}
	for _, line := range strings.Fields(string(b)) {
		k, v, _ := strings.Cut(line, "=")
		pin[k] = v
	}
	dir := t.TempDir()
	run := func(name string, args ...string) ([]byte, error) {
		cmd := exec.Command(name, args...)
		cmd.Dir = root
		return cmd.CombinedOutput()
	}
	if _, err := run("git", "cat-file", "-e", pin["commit"]+"^{commit}"); err != nil { // a shallow checkout
		if out, err := run("git", "fetch", "--quiet", "--depth=1", "origin", pin["commit"]); err != nil {
			t.Fatalf("git fetch of the previous release: %v\n%s", err, out)
		}
	}
	archive := filepath.Join(dir, "chart.tar")
	if out, err := run("git", "archive", "--output", archive, pin["commit"], "deploy/helm/pandokos"); err != nil {
		t.Fatalf("git archive of the previous chart: %v\n%s", err, out)
	}
	if out, err := run("tar", "-x", "-f", archive, "-C", dir); err != nil {
		t.Fatalf("tar: %v\n%s", err, out)
	}
	return filepath.Join(dir, "deploy", "helm", "pandokos"), pin["image"]
}
