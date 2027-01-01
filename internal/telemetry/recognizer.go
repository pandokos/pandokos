package telemetry

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// AttrRecognizerOutcome is how a request to the recognizer ended.
const AttrRecognizerOutcome = "pandokos.recognizer.outcome"

// RecognizerOutcomes are the values of pandokos.recognizer.outcome, in the order of the metrics reference.
var RecognizerOutcomes = []string{"ok", "too_large", "timeout", "unavailable", "overloaded", "blocked", "invalid_response", "contract_mismatch", "digest_mismatch", "refused"}

// RecognizerStats is the recognizer (M90). Nothing in it names an address or a model. M91 and M92 are recorded
// as they happen, with ObserveRecognizerRequest.
type RecognizerStats struct {
	Up bool // the last probe passed
}

// ObserveRecognizerRequest counts a request to the recognizer and records its time (M91 and M92).
func (m *Metrics) ObserveRecognizerRequest(outcome string, d time.Duration) {
	if m == nil || m.inst == nil {
		return
	}
	attrs := metric.WithAttributes(attribute.String(AttrRecognizerOutcome, outcome))
	m.inst.recognizerRequests.Add(context.Background(), 1, attrs)
	m.inst.recognizerDur.Record(context.Background(), d.Seconds(), attrs)
}
