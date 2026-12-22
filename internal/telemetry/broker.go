package telemetry

import "time"

// BrokerCall is one brokered call as the metrics see it: no field can hold an identifier of a tenant, a caller, a
// connection or a destination.
type BrokerCall struct {
	Method, Outcome, ErrorCode string
	UpstreamStatus, Echoes     int
	Duration                   time.Duration
}

// ObserveBrokerCall records one brokered call.
func (m *Metrics) ObserveBrokerCall(BrokerCall) {}

// BrokerActive moves the count of brokered calls in flight.
func (m *Metrics) BrokerActive(int64) {}
