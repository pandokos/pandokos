//go:build kind

package kind

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/traffic"
)

// TestChartRollingUpgradeWithTraffic is T-1280: traffic through the ingress with streams, helm upgrade to the
// next image: the job migrates under traffic and the Deployments roll; no call is partial, a server error,
// draining or unanswered; the old pods logged the schema ahead (their logs are followed from before the upgrade,
// the pods being gone when it returns); a quota admits exactly its value. Streams are those of the timed model,
// as in T-1263.
func TestChartRollingUpgradeWithTraffic(t *testing.T) {
	s := newSite(t)
	values := s.values("split", inferenceValues)
	s.install(values)
	s.initAndCatalogue(release + "-admin")
	free, quota := s.tenant("free"), s.tenant("quota")
	const admitted = 12
	s.cli(quota.Admin, "limit", "create", "--tenant", quota.ID, "--metric", "requests_per_day", "--limit", fmt.Sprint(admitted))
	s.cli(free.Admin, "limit", "create", "--tenant", free.ID, "--metric", "requests_per_minute", "--limit", "100000")

	tr := s.traffic()
	tr.Start(
		traffic.Client{Tenant: "free", Key: free.Key, Model: fakeprovider.ModelBasic, Slow: fakeprovider.ModelTimed, Clients: 4, Think: 100 * time.Millisecond},
		traffic.Client{Tenant: "quota", Key: quota.Key, Model: fakeprovider.ModelBasic, Slow: fakeprovider.ModelTimed, Clients: 1, Think: time.Second},
	)
	WaitFor(t, 90*time.Second, "complete calls before the upgrade", func() bool { return completes(tr.Outcomes()) >= 20 })

	out, err := s.upgrade(values, "PANDOKOS_TEST_IMAGE_NEXT")
	if err != nil {
		t.Fatalf("helm upgrade to the next image: %v\n%s", err, out)
	}
	WaitFor(t, 90*time.Second, "the quota to be spent", func() bool {
		for _, o := range tr.Outcomes() {
			if o.Tenant == "quota" && o.Class == traffic.Quota {
				return true
			}
		}
		return false
	})
	time.Sleep(time.Second)
	outcomes := traffic.Correlate(tr.Stop(), s.fake)

	var okQuota int
	for _, o := range outcomes {
		switch o.Class {
		case traffic.Partial, traffic.ServerError, traffic.Draining, traffic.NoAnswer, traffic.Other:
			t.Errorf("call %s of %s: class %s, status %d, error %q", o.ID, o.Tenant, o.Class, o.Status, o.Error)
		}
		if o.Tenant == "quota" && o.Class == traffic.Complete {
			okQuota++
		}
	}
	if okQuota != admitted {
		t.Errorf("the quota admitted %d calls, want exactly %d", okQuota, admitted)
	}
	logs := string(s.logs())
	if !strings.Contains(logs, "schema ahead of this binary") {
		t.Errorf("no pod logged \"schema ahead of this binary\": the old pods did not see the new schema")
	}
	if strings.Contains(logs, "migration refused") {
		t.Errorf("a pod logged \"migration refused\" on a rolling upgrade")
	}
	s.canaries.Scan(t, "pod logs", s.logs())
}

func completes(o []traffic.Outcome) int {
	n := 0
	for _, x := range o {
		if x.Class == traffic.Complete {
			n++
		}
	}
	return n
}
