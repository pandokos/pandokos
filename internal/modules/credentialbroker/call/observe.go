package call

import "time"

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
