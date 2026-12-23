package telemetry_test

// The metrics of brokered calls, M84 to M87 (sprint 15.2, section 5.10): T-1746 (with the codes of T-1806).

import (
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/telemetry"
)

func TestBrokerMetrics(t *testing.T) {
	r := newRig(t, nil)
	call := func(method, outcome, code string, upstream, echoes int) {
		r.m.ObserveBrokerCall(telemetry.BrokerCall{Method: method, Outcome: outcome, ErrorCode: code, UpstreamStatus: upstream,
			Echoes: echoes, Duration: 100 * time.Millisecond})
	}
	methods := []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "PROPFIND", "REPORT"}
	for _, m := range methods {
		call(m, "ok", "", 204, 0)
	}
	call("PROPPATCH", "pandokos_error", "invalid_request", 0, 0)
	call("zz-method", "pandokos_error", "invalid_request", 0, 0)
	for _, status := range []int{200, 302, 404, 503} {
		call("GET", "ok", "", status, 0)
	}
	codes := []string{"unauthenticated", "invalid_request", "not_found", "tenant_suspended", "forbidden", "connection_not_found",
		"connection_disabled", "no_credential", "request_too_large", "destination_not_allowed", "upstream_unreachable",
		"upstream_timeout", "unavailable", "internal", "renewal_failed", "consent_required"}
	for _, c := range codes {
		call("POST", "pandokos_error", c, 0, 0)
	}
	outcomes := []string{"ok", "pandokos_error", "client_cancelled", "client_error", "timeout", "upstream_aborted", "shutdown_aborted"}
	for _, o := range outcomes {
		call("PUT", o, "", 200, 0)
	}
	call("GET", "zz-outcome", "zz-code", 7, 2)
	call("GET", "ok", "", 200, 3)
	r.m.BrokerActive(1)
	r.m.BrokerActive(1)
	r.m.BrokerActive(1)
	r.m.BrokerActive(-1)

	s := r.collect()
	const duration, errors, active, echo = "pandokos.broker.call.duration", "pandokos.broker.errors", "pandokos.broker.calls.active", "pandokos.broker.echo_removed"
	for name, unit := range map[string]string{duration: "s", errors: "{call}", active: "{call}", echo: "{header}"} {
		m, ok := s.Series[name]
		if !ok {
			t.Errorf("%s is not exported", name)
		} else if m.Unit != unit {
			t.Errorf("%s: unit %q, want %q", name, m.Unit, unit)
		}
	}
	for _, m := range methods {
		if len(s.find(t, duration, map[string]string{"http.request.method": m})) == 0 {
			t.Errorf("no call of %s", m)
		}
	}
	if got := s.total(t, duration, map[string]string{"http.request.method": "_OTHER"}); got != 2 {
		t.Errorf("%v calls of another method, want 2", got)
	}
	for _, class := range []string{"2xx", "3xx", "4xx", "5xx", "none"} {
		if len(s.find(t, duration, map[string]string{"pandokos.broker.status_class": class})) == 0 {
			t.Errorf("no call of class %s", class)
		}
	}
	for _, p := range s.points(t, duration) {
		if !slices.Contains(append(methods, "_OTHER"), p.Attrs["http.request.method"]) ||
			!slices.Contains([]string{"2xx", "3xx", "4xx", "5xx", "none"}, p.Attrs["pandokos.broker.status_class"]) ||
			p.Attrs["pandokos.broker.outcome"] == "zz-outcome" || len(p.Attrs) != 3 {
			t.Errorf("a point of the duration has %v", p.Attrs)
		}
	}
	for _, o := range outcomes {
		if len(s.find(t, duration, map[string]string{"pandokos.broker.outcome": o})) == 0 {
			t.Errorf("no call with the outcome %s", o)
		}
	}
	for _, c := range codes {
		if len(s.find(t, errors, map[string]string{"pandokos.error.code": c})) == 0 {
			t.Errorf("no error %s", c)
		}
	}
	for _, p := range s.points(t, errors) {
		if code := p.Attrs["pandokos.error.code"]; code != "_OTHER" && !slices.Contains(codes, code) || len(p.Attrs) != 1 {
			t.Errorf("a point of the errors has %v", p.Attrs)
		}
	}
	// 15 codes, two more refused methods and one unknown code; a call without a code is no error.
	if got := s.total(t, errors, nil); got != float64(len(codes)+3) {
		t.Errorf("%v errors, want %d", got, len(codes)+3)
	}
	if got := s.total(t, active, nil); got != 2 {
		t.Errorf("%v calls in flight, want 2", got)
	}
	if got := s.total(t, echo, nil); got != 5 {
		t.Errorf("%v headers removed, want 5", got)
	}
}
