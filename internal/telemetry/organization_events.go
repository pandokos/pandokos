package telemetry

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// AttrOrganizationEventOutcome is how the delivery of an event of an organization ended (M82).
const AttrOrganizationEventOutcome = "outcome"

// OrganizationEventOutcomes are the values of AttrOrganizationEventOutcome: delivered, a failed attempt, and an event
// skipped after the last attempt.
var OrganizationEventOutcomes = []string{"delivered", "failed", "skipped"}

// OrganizationEvent records M82: one attempt to deliver an event of an organization, or its skip.
func (m *Metrics) OrganizationEvent(outcome string) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.organizationEvents.Add(context.Background(), 1, metric.WithAttributes(attribute.String(AttrOrganizationEventOutcome, valueOf(OrganizationEventOutcomes, outcome))))
}
