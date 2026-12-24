package call_test

// What the operator sees of a call (sprint 15.2, section 5.10): T-1744 and T-1745.

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// renderSpan is everything a span says.
func renderSpan(s sdktrace.ReadOnlySpan) string {
	var b strings.Builder
	fmt.Fprintln(&b, s.Name(), s.Status().Description, s.InstrumentationScope().Name)
	for _, a := range s.Attributes() {
		fmt.Fprintln(&b, a.Key, a.Value.String())
	}
	for _, e := range s.Events() {
		fmt.Fprintln(&b, e.Name, e.Attributes)
	}
	return b.String()
}

// T-1744: with a distinctive tenant, account, key, connection, host, path and query, none of them is in the log, the
// spans or the metrics, and the line has the keys of the design only.
func TestNoTenantData(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	tid, err := tenant.ParseID("0192f0f0-1234-7abc-8def-0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	p := caller()
	p.TenantID, p.TenantName, p.Name, p.ID, p.KeyID = tid, "zz-tenant-name", "zz-account-name", "0192f0f0-9999-7000-8000-0000000000ff", "zz-key-id"
	b.auth.set(b.key, p)
	_, port, _ := net.SplitHostPort(api.srv.Listener.Addr().String())
	r := b.resolved("zz-connection", connection.Scheme{Type: connection.SchemeBearer}, b.secret)
	r.Base = &url.URL{Scheme: "http", Host: "localhost:" + port, Path: "/zz-base"}
	b.conns.set("zz-connection", conn{resolved: r})
	for _, target := range []string{"/-/connections/zz-connection/zz-path?zz-query=zz-value", "/-/connections/zz-absent/zz-path"} {
		a := b.do(t, "POST", target, "zz-body")
		if a.Status != 200 && a.Status != 404 {
			t.Fatalf("%s: %d", target, a.Status)
		}
	}
	api.reply(500, nil, "zz-answer")
	apiAnswer(t, "500", b.do(t, "GET", "/-/connections/zz-connection/zz-path", ""), 500)

	observed, _ := b.metrics.snapshot()
	places := map[string]string{"the log": b.logs.String(), "the metrics": fmt.Sprintf("%+v", observed)}
	for _, s := range b.spans.Ended() {
		places["the spans"] += renderSpan(s)
	}
	if len(observed) != 3 || places["the spans"] == "" {
		t.Errorf("%d observations and the spans %q", len(observed), places["the spans"])
	}
	for place, text := range places {
		for _, needle := range []string{tid.String(), "zz-", "0192f0f0-9999", "localhost", ":" + port, "0192f0f0-0000-7000-8000-0000000000c1", b.secret, b.key} {
			if strings.Contains(text, needle) {
				t.Errorf("%s holds %q:\n%s", place, needle, text)
			}
		}
	}
	lines := b.logs.Find(t, "brokered call")
	if len(lines) != 3 {
		t.Fatalf("%d lines, want 3", len(lines))
	}
	allowed := []string{"time", "level", "msg", "request_id", "trace_id", "method", "status", "outcome", "error_code", "refusal",
		"duration_ms", "upstream_status", "ttfb_ms", "upstream_error", "egress_reason", "echo_removed"}
	for _, l := range lines {
		for k := range l {
			if !slices.Contains(allowed, k) {
				t.Errorf("the line has the key %s", k)
			}
		}
		for _, k := range []string{"request_id", "trace_id", "method", "status", "outcome", "duration_ms"} {
			if l[k] == nil || l[k] == "" {
				t.Errorf("the line has no %s: %v", k, l)
			}
		}
		if l["level"] != "INFO" {
			t.Errorf("the line is at %v", l["level"])
		}
	}
	ok := lines[0]
	if ok["method"] != "POST" || ok["status"] != float64(200) || ok["outcome"] != "ok" || ok["upstream_status"] != float64(200) || ok["ttfb_ms"] == nil {
		t.Errorf("the line of a success: %v", ok)
	}
}

// spansOf returns the server span and the client span of one call.
func spansOf(t *testing.T, b *broker, from int) (server, clientSpan sdktrace.ReadOnlySpan) {
	t.Helper()
	all := b.spans.Ended()[from:]
	for _, s := range all {
		switch s.SpanKind() {
		case trace.SpanKindServer:
			server = s
		case trace.SpanKindClient:
			clientSpan = s
		}
	}
	if len(all) != 2 || server == nil || clientSpan == nil {
		t.Fatalf("%d spans, want a server and a client span", len(all))
	}
	return server, clientSpan
}

func attributes(s sdktrace.ReadOnlySpan) map[string]string {
	m := map[string]string{}
	for _, a := range s.Attributes() {
		m[string(a.Key)] = a.Value.String()
	}
	return m
}

// T-1745: a server span and a client span with the attributes of the design only; the caller's trace context is the
// parent and is never sent; with propagation the API gets the client span's.
func TestSpans(t *testing.T) {
	t.Parallel()
	const trace1, parent = "0af7651916cd43dd8448eb211c80319c", "b7ad6b7169203331"
	header := http.Header{"Traceparent": {"00-" + trace1 + "-" + parent + "-01"}, "Tracestate": {"caller=1"}, "Baggage": {"a=b"}}
	for _, propagate := range []bool{false, true} {
		api := newAPI(t)
		b := newBroker(t, api, func(o *call.Options) { o.PropagateTrace = propagate })
		a := b.do(t, "PUT", "/-/connections/crm/a?b=1", "x", header)
		apiAnswer(t, "spans", a, 200)
		server, cl := spansOf(t, b, 0)
		if server.Name() != "PUT /-/connections/{connection}" || cl.Name() != "PUT" {
			t.Errorf("the names %q and %q", server.Name(), cl.Name())
		}
		want := map[string]string{"http.request.method": "PUT", "url.path": "/-/connections", "url.scheme": "http"}
		if got := attributes(server); !mapsEqual(got, want) {
			t.Errorf("the server span has %v, want %v", got, want)
		}
		if got := attributes(cl); !mapsEqual(got, map[string]string{"http.request.method": "PUT"}) {
			t.Errorf("the client span has %v", got)
		}
		if server.SpanContext().TraceID().String() != trace1 || server.Parent().SpanID().String() != parent || !server.Parent().IsRemote() {
			t.Errorf("the server span's parent is %v", server.Parent())
		}
		if cl.Parent().SpanID() != server.SpanContext().SpanID() || cl.SpanContext().TraceID() != server.SpanContext().TraceID() {
			t.Error("the client span is not the child of the server span")
		}
		if server.Status().Code == codes.Error || cl.Status().Code == codes.Error {
			t.Error("a success has the status Error")
		}
		got := api.last(t).Header
		if got.Get("Baggage") != "" || got.Get("Tracestate") != "" && !propagate {
			t.Errorf("the API got the caller's context: %v", got)
		}
		sent := ""
		if propagate {
			sent = "00-" + trace1 + "-" + cl.SpanContext().SpanID().String() + "-01"
		}
		if got.Get("Traceparent") != sent {
			t.Errorf("propagate %v: the API got traceparent %q, want %q", propagate, got.Get("Traceparent"), sent)
		}
		if l := b.line(t); l["trace_id"] != trace1 {
			t.Errorf("the line's trace_id %v", l["trace_id"])
		}
	}

	// The status is Error for an answer of Pandokos after the spans started, a timeout and an abort.
	api := newAPI(t)
	b := newBroker(t, api, func(o *call.Options) { o.Timeout = 50 * time.Millisecond })
	stop := make(chan struct{})
	defer close(stop)
	for name, script := range map[string]func(w http.ResponseWriter, r *http.Request){
		"a timeout": func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-stop:
			case <-r.Context().Done():
			}
		},
		"an abort": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "10")
			_, _ = io.WriteString(w, "a")
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		},
	} {
		api.script(script)
		from := len(b.spans.Ended())
		resp, err := client.Do(b.request(context.Background(), t, "GET", "/-/connections/crm", nil))
		if err != nil {
			t.Fatal(err)
		}
		_ = read(resp)
		b.finished(t, 1)
		server, cl := spansOf(t, b, from)
		if server.Status().Code != codes.Error || cl.Status().Code != codes.Error {
			t.Errorf("%s: the status is %v and %v", name, server.Status(), cl.Status())
		}
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// brokenMetrics is a port that fails in the only way it can.
type brokenMetrics struct{}

func (brokenMetrics) Observe(call.Observation) { panic("test: the metrics are broken") }
func (brokenMetrics) Active(int64)             { panic("test: the metrics are broken") }

// T-1746, the port: a failure of the metrics does not reach the caller.
func TestMetricsPortFailure(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api, func(o *call.Options) { o.Metrics, o.MaxConcurrent = brokenMetrics{}, 1 })
	for range 2 { // the slot is free after the first
		a := b.get(t, "")
		apiAnswer(t, "success", a, 200)
		ownAnswer(t, "refusal", b.do(t, "GET", "/-/connections/absent", ""), 404, call.CodeConnectionNotFound)
	}
}
