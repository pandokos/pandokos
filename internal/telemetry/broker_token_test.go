package telemetry_test

import (
	"context"
	"slices"
	"testing"
	"time"
)

// T-1806: M88, the duration of a token request: its name and unit, and the two attributes with the values of closed
// lists.
func TestTokenRequestMetric(t *testing.T) {
	r := newRig(t, nil)
	outcomes := []string{"ok", "invalid_client", "refused", "status", "unreachable", "answer", "egress"}
	for _, o := range outcomes {
		r.m.TokenRequest(context.Background(), "client_credentials", o, 100*time.Millisecond)
	}
	r.m.TokenRequest(context.Background(), "zz-grant", "zz-outcome", time.Second)

	s := r.collect()
	const name = "pandokos.broker.token.duration"
	m, ok := s.Series[name]
	if !ok {
		t.Fatalf("%s is not exported", name)
	}
	if m.Unit != "s" {
		t.Errorf("unit %q, want s", m.Unit)
	}
	for _, o := range outcomes {
		if got := s.total(t, name, map[string]string{"pandokos.broker.grant": "client_credentials", "pandokos.broker.token.outcome": o}); got != 1 {
			t.Errorf("%v requests with the outcome %s, want 1", got, o)
		}
	}
	if got := s.total(t, name, map[string]string{"pandokos.broker.grant": "_OTHER", "pandokos.broker.token.outcome": "_OTHER"}); got != 1 {
		t.Errorf("%v requests outside the lists, want 1", got)
	}
	for _, p := range s.points(t, name) {
		if len(p.Attrs) != 2 || !slices.Contains(append(outcomes, "_OTHER"), p.Attrs["pandokos.broker.token.outcome"]) {
			t.Errorf("a point has %v", p.Attrs)
		}
	}
}
