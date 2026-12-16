package telemetry_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/telemetry"
)

// T-1557 is the metrics of governance: the level of a refusal takes the three values, no instrument has an organization or
// tenant attribute (OBS-07), and M82 counts the events of an organization by outcome.
func TestGovernanceMetrics(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	var reqs []telemetry.Request
	for _, level := range []string{"platform", "organization", "tenant"} {
		q := chatRequest("model-a")
		q.Forwarded, q.Status = false, 429
		q.Refusal = &telemetry.RefusalObservation{Code: "rate_limited", Metric: "requests_per_minute", Level: level, SubjectKind: "tenant", Scope: "all"}
		reqs = append(reqs, q)
	}
	snap := r.observe(reqs...)
	for _, level := range []string{"platform", "organization", "tenant"} {
		if n := snap.total(t, "pandokos.limits.refusals", map[string]string{"pandokos.limit.level": level}); n != 1 {
			t.Errorf("refusals at level %s: %v, want 1", level, n)
		}
	}

	var m82 *telemetry.InstrumentSpec
	for _, s := range telemetry.Catalogue() {
		s := s
		for _, a := range s.Attributes {
			if strings.Contains(a, "organization") || strings.Contains(a, "tenant") {
				t.Errorf("%s has the attribute %s: no metric carries an organization or a tenant (OBS-07)", s.Name, a)
			}
		}
		if s.PrometheusName == "pandokos_organization_events_total" {
			m82 = &s
		}
	}
	if m82 == nil {
		t.Fatal("M82 pandokos_organization_events_total is not in the catalogue")
	}
	if m82.Kind != "C" && !strings.EqualFold(m82.Kind, "counter") {
		t.Errorf("M82 is a %s, want a counter", m82.Kind)
	}
	if len(m82.Attributes) != 1 || !strings.Contains(m82.Attributes[0], "outcome") {
		t.Errorf("M82 attributes %v, want the outcome only", m82.Attributes)
	}
}
