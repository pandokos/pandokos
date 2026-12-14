package telemetry

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// AttrIdentityKind is the kind of what stays in the model of v0.4 (M80).
const AttrIdentityKind = "kind"

// IdentityKinds are the values of kind of M80: what the upgrade to identity by level leaves in the model of v0.4
// (the kinds of what the database lists as legacy: platform issuers that list tenants, identities mapped in several
// tenants, issuers of tenants not yet mirrored, users that are not split, federated members).
var IdentityKinds = []string{"platform_issuer", "identity", "tenant_issuer", "user", "federated_users"}

// IdentityLegacy records M80: how many entries of a kind stay in the model of v0.4, as the last pass of the job
// for organizations counted them. A kind outside IdentityKinds is counted as "_OTHER".
func (m *Metrics) IdentityLegacy(kind string, n int64) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.identityLegacy.Record(context.Background(), n, metric.WithAttributes(attribute.String(AttrIdentityKind, valueOf(IdentityKinds, kind))))
}

// LegacyToken records M81: one token served by the path of v0.4, with the tenant claim.
func (m *Metrics) LegacyToken() {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.legacyTokens.Add(context.Background(), 1)
}
