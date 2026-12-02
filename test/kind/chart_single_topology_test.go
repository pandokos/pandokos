//go:build kind

package kind

import (
	"testing"
)

// TestChartSingleTopology is T-1279: the smoke of T-1278 with topology single and two replicas.
func TestChartSingleTopology(t *testing.T) {
	s := newSite(t)
	s.install(s.values("single", "single: {replicas: 2}\n"+inferenceValues))
	s.smoke([]string{release}, release, release, false)
	s.canaries.Scan(t, "pod logs", s.logs())
}
