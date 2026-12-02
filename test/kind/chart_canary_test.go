//go:build kind

package kind

import (
	"strings"
	"testing"
)

// TestChartCanary is T-1283: after the smoke and a rolling upgrade no canary (a password, the key-encryption
// key, the scrape token, a private key, a platform or inference key, a provider credential) is in any pod log,
// event, helm get values, helm get manifest or job log. A scan that looked at nothing fails.
func TestChartCanary(t *testing.T) {
	s := newSite(t)
	values := s.values("split", inferenceValues)
	s.install(values)
	s.smoke([]string{release + "-gateway", release + "-admin", release + "-worker"}, release+"-gateway", release+"-admin", true)
	if out, err := s.upgrade(values, "PANDOKOS_TEST_IMAGE_NEXT"); err != nil {
		t.Fatalf("helm upgrade: %v\n%s", err, out)
	}

	get := func(args ...string) []byte {
		out, err := s.c.Helm(args...)
		if err != nil {
			t.Fatalf("helm %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return []byte(out)
	}
	events, _ := s.c.run("", "kubectl", "get", "events", "-n", s.ns, "-o", "yaml")
	jobLog, _ := s.c.run("", "kubectl", "logs", "-n", s.ns, "job/"+release+"-migrate", "--tail=-1")
	before := s.canaries.Scanned()
	s.canaries.Scan(t, "pod logs", s.logs())
	s.canaries.Scan(t, "events", []byte(events))
	s.canaries.Scan(t, "helm get values", get("get", "values", release, "-n", s.ns, "--all"))
	s.canaries.Scan(t, "helm get manifest", get("get", "manifest", release, "-n", s.ns))
	s.canaries.Scan(t, "migration job log", []byte(jobLog))
	if s.canaries.Scanned() <= before {
		t.Error("the canary scans looked at nothing")
	}
	if len(s.secrets) < 8 {
		t.Errorf("only %d canaries were made; the scan is too thin", len(s.secrets))
	}
}
