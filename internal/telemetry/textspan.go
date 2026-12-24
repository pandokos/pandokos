package telemetry

import (
	"crypto/rand"
	"strings"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

// The spans that hold text for a destination of a tenant are written here and nowhere near the telemetry of the
// operator: no provider, no exporter, no resource and no environment variable of it takes part (ADR 0106).

// TextSpan is one span with events that hold text.
type TextSpan struct {
	TraceID      [16]byte // zero starts a trace of its own
	ParentSpanID [8]byte  // zero for none
	Name         string
	Start, End   time.Time
	Attributes   []TextAttribute
	Events       []TextEvent
}

// TextEvent is one event of a span.
type TextEvent struct {
	Name       string
	Time       time.Time
	Attributes []TextAttribute
}

// TextAttribute is one attribute with a string value.
type TextAttribute struct{ Key, Value string }

// EncodeTextSpans writes spans as the body of an OTLP trace export request, in protobuf.
func EncodeTextSpans(spans []TextSpan) ([]byte, error) {
	out := make([]*tracepb.Span, len(spans))
	for i, s := range spans {
		span := &tracepb.Span{
			TraceId: s.TraceID[:], SpanId: make([]byte, 8), Name: s.Name, Kind: tracepb.Span_SPAN_KIND_CLIENT,
			StartTimeUnixNano: nanos(s.Start), EndTimeUnixNano: nanos(s.End), Attributes: textAttributes(s.Attributes),
		}
		if _, err := rand.Read(span.SpanId); err != nil {
			return nil, err
		}
		if s.TraceID == [16]byte{} {
			span.TraceId = make([]byte, 16)
			if _, err := rand.Read(span.TraceId); err != nil {
				return nil, err
			}
		} else if s.ParentSpanID != [8]byte{} {
			span.ParentSpanId = s.ParentSpanID[:]
		}
		for _, e := range s.Events {
			span.Events = append(span.Events, &tracepb.Span_Event{Name: e.Name, TimeUnixNano: nanos(e.Time),
				Attributes: textAttributes(e.Attributes)})
		}
		out[i] = span
	}
	return proto.Marshal(&coltracepb.ExportTraceServiceRequest{ResourceSpans: []*tracepb.ResourceSpans{{
		Resource:   &resourcepb.Resource{Attributes: textAttributes([]TextAttribute{{"service.name", serviceName}})},
		ScopeSpans: []*tracepb.ScopeSpans{{Scope: &commonpb.InstrumentationScope{Name: "github.com/pandokos/pandokos/export"}, Spans: out}},
	}}})
}

func nanos(t time.Time) uint64 {
	if n := t.UnixNano(); !t.IsZero() && n > 0 {
		return uint64(n)
	}
	return 0
}

func textAttributes(attrs []TextAttribute) []*commonpb.KeyValue {
	out := make([]*commonpb.KeyValue, len(attrs))
	for i, a := range attrs {
		// A string of protobuf must be UTF-8: one that is not would lose the whole request.
		out[i] = &commonpb.KeyValue{Key: a.Key, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{
			StringValue: strings.ToValidUTF8(a.Value, "�")}}}
	}
	return out
}
