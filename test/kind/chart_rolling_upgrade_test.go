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
// the pods being gone when it returns); a quota admits exactly its value. The streams of the timed model last
// 400 ms and may all end before a pod is told to stop, so one more client calls the gated model, as in
// TestUpgradeWithTraffic (CI item C of test/upgrade): its stream is held at the provider, in flight when helm
// upgrade starts (the chart is installed with one gateway replica, so that the old pod holding it is the one that
// terminates; with two, Traefik would put it on either), and released once the first old gateway pod is terminating, the readiness delay and 2 s later,
// inside the drain deadline: that stream must end whole (the exit criterion: no stream that ends within the
// drain deadline is dropped).
func TestChartRollingUpgradeWithTraffic(t *testing.T) {
	s := newSite(t)
	values := s.values("split", inferenceValues+"gateway: {replicas: 1}\nshutdown:\n  readinessDelay: "+readinessDelay.String()+"\n")
	s.install(values)
	s.initAndCatalogue(release + "-admin")
	free, quota := s.tenant("free"), s.tenant("quota")
	const admitted = 12
	s.cli(quota.Admin, "limit", "create", "--tenant", quota.ID, "--metric", "requests_per_day", "--limit", fmt.Sprint(admitted))
	s.cli(free.Admin, "limit", "create", "--tenant", free.ID, "--metric", "requests_per_minute", "--limit", "100000")

	gated := s.tenant("gated")
	s.cli(gated.Admin, "limit", "create", "--tenant", gated.ID, "--metric", "requests_per_minute", "--limit", "100000")
	t.Cleanup(s.fake.Release) // a failed test must not leave a stream held at the provider

	tr := s.traffic()
	// The gated stream waits at the provider through the migration and the rollout, longer than the default timeout.
	tr.HTTP.Timeout = 5 * time.Minute
	tr.Start(
		traffic.Client{Tenant: "gated", Key: gated.Key, Model: fakeprovider.ModelBasic, Slow: fakeprovider.ModelGatedStream, Clients: 1, Think: 100 * time.Millisecond},
		traffic.Client{Tenant: "free", Key: free.Key, Model: fakeprovider.ModelBasic, Slow: fakeprovider.ModelTimed, Clients: 4, Think: 100 * time.Millisecond},
		traffic.Client{Tenant: "quota", Key: quota.Key, Model: fakeprovider.ModelBasic, Slow: fakeprovider.ModelTimed, Clients: 1, Think: time.Second},
	)
	WaitFor(t, 90*time.Second, "complete calls before the upgrade", func() bool { return completes(tr.Outcomes()) >= 20 })

	WaitFor(t, 30*time.Second, "a stream in flight at the provider", func() bool { return s.fake.InFlight() > 0 })
	oldGateways := s.pods(gatewaySelector)
	launched := time.Now()

	type upgraded struct {
		out string
		err error
	}
	done := make(chan upgraded, 1)
	go func() {
		out, err := s.upgrade(values, "PANDOKOS_TEST_IMAGE_NEXT")
		done <- upgraded{out, err}
	}()
	// The first old gateway pod to terminate: the stream held at the provider is let go once its readiness delay
	// has passed and 2 s more, so that it ends inside the drain deadline (30 s by default) of that pod.
	WaitFor(t, 8*time.Minute, "an old gateway pod to be deleted", func() bool {
		select {
		case u := <-done:
			done <- u
			return true // the upgrade ended: no pod can be waited for any longer
		default:
		}
		return s.anyTerminating(oldGateways)
	})
	time.Sleep(readinessDelay + 2*time.Second)
	released := time.Now()
	s.fake.Release()
	if u := <-done; u.err != nil {
		t.Fatalf("helm upgrade to the next image: %v\n%s", u.err, u.out)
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

	var okQuota, gatedWhole int
	for _, o := range outcomes {
		if o.Tenant == "gated" && o.Kind == traffic.Stream && o.Started.Before(launched) {
			// Held at the provider when helm upgrade was launched: in flight on the one old gateway pod.
			if o.Class != traffic.Complete {
				t.Errorf("gated stream %s, in flight when the upgrade was launched, ended %s (status %d, error %q)", o.ID, o.Class, o.Status, o.Error)
			} else if o.Ended.After(released) {
				gatedWhole++
			}
		}
		switch o.Class {
		case traffic.Partial, traffic.ServerError, traffic.Draining, traffic.NoAnswer, traffic.Other:
			t.Errorf("call %s of %s: class %s, status %d, error %q", o.ID, o.Tenant, o.Class, o.Status, o.Error)
		}
		if o.Tenant == "quota" && o.Class == traffic.Complete {
			okQuota++
		}
	}
	if gatedWhole == 0 {
		t.Errorf("no stream held at the provider through the rollout ended whole after its release: the rolling upgrade dropped it")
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

// readinessDelay is the chart's shutdown.readinessDelay, set in the values of the test so that the wait for it
// below is the one the pods use.
const readinessDelay = 10 * time.Second

// gatewaySelector selects the pods of the gateway role of the release.
const gatewaySelector = "app.kubernetes.io/instance=" + release + ",app.kubernetes.io/component=gateway"

// anyTerminating tells whether one of the pods (by name) is terminating or gone.
func (s *site) anyTerminating(names []string) bool {
	out, err := s.c.run("", "kubectl", "get", "pods", "-n", s.ns, "-l", gatewaySelector,
		"-o", `jsonpath={range .items[*]}{.metadata.name}={.metadata.deletionTimestamp}{"\n"}{end}`)
	if err != nil {
		return false
	}
	live := map[string]bool{}
	for _, l := range strings.Fields(out) {
		name, ts, _ := strings.Cut(l, "=")
		live[name] = ts == ""
	}
	for _, n := range names {
		if !live[n] {
			return true
		}
	}
	return false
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
