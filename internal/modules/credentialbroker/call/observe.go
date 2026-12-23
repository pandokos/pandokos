package call

// What the operator sees of a call (sprint 15.2, section 5.10): one line, two spans, one observation. Nothing names
// a tenant, an account, a key, a connection, a host, a path or a query (ADR 0055).

import (
	"context"
	"fmt"
	"net/http"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// Observation is what a call tells the metrics: no field can hold an identifier of a tenant, a caller, a
// connection or a destination.
type Observation struct {
	Method, Outcome, ErrorCode string
	UpstreamStatus, Echoes     int
	Duration                   time.Duration
}

// Metrics receives the observations of brokered calls.
type Metrics interface {
	Observe(o Observation)
	Active(delta int64)
}

// The outcomes of a call, those of the gateway.
const (
	outcomeOK       = "ok"
	outcomePandokos = "pandokos_error"
	outcomeClient   = "client_error"
	outcomeGone     = "client_cancelled"
	outcomeShutdown = "shutdown_aborted"
	outcomeTimeout  = "timeout"
	outcomeAborted  = "upstream_aborted"
)

// The attributes of the two spans.
const (
	attrMethod = "http.request.method"
	attrPath   = "url.path"
	attrScheme = "url.scheme"
)

// methodLabel is a method that is forwarded, or "_OTHER".
func methodLabel(m string) string {
	if forwarded(m) {
		return m
	}
	return "_OTHER"
}

func attributeMethod(m string) attribute.KeyValue { return attribute.String(attrMethod, m) }

// startServerSpan starts the span of an authenticated call, child of the caller's trace context.
func (h *Handler) startServerSpan(r *http.Request, st *state) context.Context {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	ctx := propagation.TraceContext{}.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
	ctx, st.server = h.tracer.Start(ctx, st.method+" /-/connections/{connection}", trace.WithTimestamp(st.start),
		trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(attribute.String(attrMethod, st.method),
			attribute.String(attrPath, "/-/connections"), attribute.String(attrScheme, scheme)))
	if id := st.server.SpanContext().TraceID(); id.IsValid() {
		st.traceID = id.String()
	}
	return ctx
}

// measure calls the metrics port: a failure of it does not reach the caller, and leaves the slot to be freed.
func (h *Handler) measure(id string, f func(Metrics)) {
	defer func() {
		if rec := recover(); rec != nil {
			h.log.Error("panic recovered", "request_id", id, "panic_type", fmt.Sprintf("%T", rec), "stack", string(debug.Stack()))
		}
	}()
	if h.metrics != nil {
		f(h.metrics)
	}
}

// report ends the spans, writes the line and tells the metrics.
func (h *Handler) report(st *state, outcome string) {
	failed := outcome == outcomePandokos || outcome == outcomeTimeout || outcome == outcomeAborted
	for _, s := range []trace.Span{st.client, st.server} {
		if s == nil {
			continue
		}
		if failed {
			s.SetStatus(codes.Error, "")
		}
		s.End()
	}
	duration := h.now().Sub(st.start)
	attrs := []any{"request_id", st.id, "method", st.method, "status", st.sw.code, "outcome", outcome,
		"duration_ms", duration.Milliseconds()}
	for _, a := range []struct {
		key, value string
	}{{"trace_id", st.traceID}, {"error_code", st.errCode}, {"refusal", st.refusal}, {"upstream_error", st.upstreamErr},
		{"egress_reason", st.egressReason}} {
		if a.value != "" {
			attrs = append(attrs, a.key, a.value)
		}
	}
	if st.upstreamStatus != 0 {
		attrs = append(attrs, "upstream_status", st.upstreamStatus, "ttfb_ms", st.ttfb.Milliseconds())
	}
	if st.echoes != 0 {
		attrs = append(attrs, "echo_removed", st.echoes)
	}
	h.log.Info("brokered call", attrs...)
	h.measure(st.id, func(m Metrics) {
		m.Observe(Observation{Method: st.method, Outcome: outcome, ErrorCode: st.errCode,
			UpstreamStatus: st.upstreamStatus, Echoes: st.echoes, Duration: duration})
	})
}
