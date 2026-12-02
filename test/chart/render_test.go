//go:build chart

package chart

import "testing"

// TestToolsAndChart: the harness finds both Helm versions and the chart renders with a values file of ci/.
func TestToolsAndChart(t *testing.T) {
	for _, h := range []string{"helm", "helm3"} {
		RenderWith(t, Options{Values: "split.yaml", Helm: h})
	}
}
