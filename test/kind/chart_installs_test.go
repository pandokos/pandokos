//go:build kind

package kind

import (
	"testing"
)

// TestChartInstalls is T-1278: helm install --wait with topology split; init by exec; a tenant, a credential, a
// key; a plain and a streamed call through the ingress; a scrape with the token; the evidence of a worker's job.
func TestChartInstalls(t *testing.T) {
	s := newSite(t)
	s.install(s.values("split", inferenceValues))
	s.smoke([]string{release + "-gateway", release + "-admin", release + "-worker"}, release+"-gateway", release+"-admin", true)
	s.canaries.Scan(t, "pod logs", s.logs())
}
