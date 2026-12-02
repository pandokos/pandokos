//go:build kind

package kind

import (
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/traffic"
)

// TestChartRefusesNonRollingMigration is T-1281: helm upgrade to the incompatible image fails at the hook; no
// pod was replaced; the traffic saw nothing.
func TestChartRefusesNonRollingMigration(t *testing.T) {
	s := newSite(t)
	values := s.values("split", inferenceValues)
	s.install(values)
	s.initAndCatalogue(release + "-admin")
	tn := s.tenant("a")

	before := s.c.Kubectl("get", "pods", "-n", s.ns, "-l", "app.kubernetes.io/instance="+release, "-o", "jsonpath={range .items[*]}{.metadata.uid} {end}")
	tr := s.traffic()
	tr.Start(traffic.Client{Tenant: "a", Key: tn.Key, Model: fakeprovider.ModelBasic, Clients: 3, Think: 100 * time.Millisecond})
	WaitFor(t, 60*time.Second, "complete calls before the upgrade", func() bool { return completes(tr.Outcomes()) >= 10 })

	out, err := s.upgrade(values, "PANDOKOS_TEST_IMAGE_NEXT_INCOMPATIBLE")
	if err == nil {
		t.Fatalf("helm upgrade to the incompatible image succeeded:\n%s", out)
	}
	jobLog, _ := s.c.run("", "kubectl", "logs", "-n", s.ns, "job/"+release+"-migrate", "--tail=-1")
	if !strings.Contains(jobLog, "migration refused") && !strings.Contains(out, "migration refused") {
		t.Errorf("neither the migration Job's log nor helm's output carries \"migration refused\":\n%s\n%s", jobLog, out)
	}
	time.Sleep(2 * time.Second)
	outcomes := tr.Stop()
	after := s.c.Kubectl("get", "pods", "-n", s.ns, "-l", "app.kubernetes.io/instance="+release, "-o", "jsonpath={range .items[*]}{.metadata.uid} {end}")
	if !sameSet(strings.Fields(before), strings.Fields(after)) {
		t.Errorf("the pods changed: before %q, after %q", before, after)
	}
	for _, o := range outcomes {
		if o.Class != traffic.Complete {
			t.Errorf("call %s: class %s, status %d, error %q: the refused upgrade must be invisible to traffic", o.ID, o.Class, o.Status, o.Error)
		}
	}
	s.canaries.Scan(t, "pod logs", s.logs())
}

// sameSet reports whether a and b hold the same strings.
func sameSet(a, b []string) bool {
	m := map[string]int{}
	for _, x := range a {
		m[x]++
	}
	for _, x := range b {
		m[x]--
	}
	for _, n := range m {
		if n != 0 {
			return false
		}
	}
	return true
}
