package telemetry

import "context"

// UpgradePending records M78: 1 while the schema is newer than the upgrade the operator declared complete, 0 after
// (sprint 13.1, section 5.1). The process says it at start and when it learns that the upgrade is complete.
func (m *Metrics) UpgradePending(pending bool) {
	if m == nil || m.inst == nil {
		return
	}
	var v int64
	if pending {
		v = 1
	}
	m.inst.upgradePending.Record(context.Background(), v)
}

// OrganizationKeysPending records M83: the live organization keys that are not in the form the configuration asks
// for, as the last pass of the worker's re-wrap job counted them.
func (m *Metrics) OrganizationKeysPending(n int64) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.organizationKeysPending.Record(context.Background(), n)
}

// InstallationDataKeys records M79: the data keys not yet wrapped by an organization key, as the last pass of the
// worker's re-wrap job counted them.
func (m *Metrics) InstallationDataKeys(n int64) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.installationDEK.Record(context.Background(), n)
}
