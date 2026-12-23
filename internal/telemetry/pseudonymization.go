package telemetry

import "context"

// PseudonymizationRetention counts the entries of the vault that were removed because no call used them (M98).
func (m *Metrics) PseudonymizationRetention(entries int) {
	if m == nil || m.inst == nil || entries <= 0 {
		return
	}
	m.inst.pseudonymizationRetained.Add(context.Background(), int64(entries))
}
