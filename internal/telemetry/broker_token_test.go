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
	outcomes := []string{"ok", "invalid_client", "refused", "status", "unreachable", "answer", "egress", "invalid_grant"}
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

// T-1806, second half: M88 has the four grants; M89 counts the returns of a consent by their outcome, one of a
// closed list.
func TestConsentMetric(t *testing.T) {
	r := newRig(t, nil)
	grants := []string{"client_credentials", "authorization_code", "refresh_token", "revocation"}
	for _, g := range grants {
		r.m.TokenRequest(context.Background(), g, "ok", time.Millisecond)
	}
	outcomes := []string{"connected", "denied", "provider_error", "expired", "connection_changed", "exchange_failed", "unavailable", "invalid_request"}
	for _, o := range outcomes {
		r.m.Consent(context.Background(), o)
	}
	r.m.Consent(context.Background(), "zz-outcome")

	s := r.collect()
	for _, g := range grants {
		if got := s.total(t, "pandokos.broker.token.duration", map[string]string{"pandokos.broker.grant": g, "pandokos.broker.token.outcome": "ok"}); got != 1 {
			t.Errorf("%v requests of the grant %s, want 1", got, g)
		}
	}
	const name = "pandokos.broker.consents"
	m, ok := s.Series[name]
	if !ok {
		t.Fatalf("%s is not exported", name)
	}
	if m.Unit != "{consent}" {
		t.Errorf("unit %q, want {consent}", m.Unit)
	}
	for _, o := range append(outcomes, "_OTHER") {
		if got := s.total(t, name, map[string]string{"pandokos.broker.consent.outcome": o}); got != 1 {
			t.Errorf("%v returns with the outcome %s, want 1", got, o)
		}
	}
}
