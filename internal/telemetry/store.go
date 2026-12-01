package telemetry

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// The attribute keys of the counter store instruments (M63, M64 and M66; sprint 8.1, section 5.19).
const (
	// AttrStoreOperation is what a call to the counter store did.
	AttrStoreOperation = "pandokos.store.operation"
	// AttrStoreMode is the mode towards the counter store that was entered.
	AttrStoreMode = "pandokos.store.mode"
)

// The closed values of the attributes of the counter store instruments, in the order of the metrics reference.
var (
	// StoreOperations are the values of pandokos.store.operation.
	StoreOperations = []string{"reserve", "settle", "release", "load", "fold", "rebase", "heartbeat", "sweep"}
	// StoreResults are the values of pandokos.result of M63.
	StoreResults = []string{"ok", "timeout", "unavailable", "error"}
	// StoreModes are the values of pandokos.store.mode.
	StoreModes = []string{"shared", "unreachable"}
	// StoreDeferredResults are the values of pandokos.result of M70.
	StoreDeferredResults = []string{"sent", "dropped"}
)

// storeBounds are the boundaries of the duration of a call to the counter store: a call that works takes
// milliseconds, and one that does not is cut at the timeout (100 ms by default), so the boundaries of the
// other durations would put everything in their first bucket.
var storeBounds = []float64{0.0005, 0.001, 0.002, 0.004, 0.008, 0.016, 0.032, 0.064, 0.128, 0.256, 0.512, 1.024, 2.048}

// StoreStats is the shared counter store (M65, M68, M69 and M71). Nothing in it names a tenant or a key. The
// calls, their durations, the changes of mode and of generation and the deferred settles (M63, M64, M66, M67
// and M70) are recorded as they happen, with the ObserveStore methods.
type StoreStats struct {
	Degraded         bool          // the breaker is open (M65)
	Members          int64         // live instances at the last heartbeat (M68)
	ClockSkew        time.Duration // this instance's clock minus the store's (M69)
	SettingsMismatch int64         // installation settings that differ from another live instance (M71)
}

// valueOf returns v when it is one of the closed values, else "_OTHER": no value outside the list is an
// attribute.
func valueOf(list []string, v string) string {
	for _, x := range list {
		if x == v {
			return v
		}
	}
	return "_OTHER"
}

// ObserveStoreCall records one call to the counter store (M63 and M64).
func (m *Metrics) ObserveStoreCall(operation, result string, d time.Duration) {
	if m == nil || m.inst == nil {
		return
	}
	op := valueOf(StoreOperations, operation)
	m.inst.storeCalls.Add(context.Background(), 1, metric.WithAttributes(attribute.String(AttrStoreOperation, op), attribute.String("pandokos.result", valueOf(StoreResults, result))))
	m.inst.storeDur.Record(context.Background(), d.Seconds(), metric.WithAttributes(attribute.String(AttrStoreOperation, op)))
}

// ObserveStoreMode records a change of the mode towards the counter store (M66): to is shared or unreachable.
func (m *Metrics) ObserveStoreMode(to string) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.storeModes.Add(context.Background(), 1, metric.WithAttributes(attribute.String(AttrStoreMode, valueOf(StoreModes, to))))
}

// ObserveStoreGeneration records that the counter store lost its data (M67).
func (m *Metrics) ObserveStoreGeneration() {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.storeGen.Add(context.Background(), 1)
}

// ObserveStoreDeferred records a settle or release deferred during an outage that was sent or dropped (M70).
func (m *Metrics) ObserveStoreDeferred(result string) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.storeDeferred.Add(context.Background(), 1, metric.WithAttributes(attribute.String("pandokos.result", valueOf(StoreDeferredResults, result))))
}
