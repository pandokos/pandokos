package telemetry

import (
	"context"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// The attributes of the metrics of brokered calls (M84 and M85).
const (
	AttrBrokerOutcome     = "pandokos.broker.outcome"
	AttrBrokerStatusClass = "pandokos.broker.status_class"
	AttrBrokerErrorCode   = "pandokos.error.code"
)

// The closed values of the metrics of brokered calls (sprint 15.2, section 5.10): the methods that are forwarded,
// the outcomes of a call and the codes of an answer made by Pandokos. Anything else is counted as "_OTHER".
var (
	BrokerMethods  = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "PROPFIND", "REPORT"}
	BrokerOutcomes = []string{"ok", "pandokos_error", "client_cancelled", "client_error", "timeout", "upstream_aborted", "shutdown_aborted"}
	BrokerCodes    = []string{"unauthenticated", "invalid_request", "not_found", "tenant_suspended", "forbidden",
		"connection_not_found", "connection_disabled", "no_credential", "request_too_large", "destination_not_allowed",
		"upstream_unreachable", "upstream_timeout", "unavailable", "internal", "renewal_failed", "consent_required"}
)

// The attributes of the metric of token requests (M88).
const (
	AttrBrokerGrant        = "pandokos.broker.grant"
	AttrBrokerTokenOutcome = "pandokos.broker.token.outcome" //nolint:gosec // the name of an attribute, not a credential
)

// AttrBrokerConsentOutcome is the attribute of the metric of the returns of consents (M89).
const AttrBrokerConsentOutcome = "pandokos.broker.consent.outcome"

// BrokerConsentOutcomes are how a return of a consent ends; "invalid_request" is one whose state is not known.
var BrokerConsentOutcomes = []string{"connected", "denied", "provider_error", "expired", "connection_changed",
	"exchange_failed", "unavailable", "invalid_request"}

// The closed values of the metric of token requests: the grants, and "ok" or the class of the failure.
var (
	BrokerGrants        = []string{"client_credentials", "authorization_code", "refresh_token", "revocation"}
	BrokerTokenOutcomes = []string{"ok", "invalid_client", "refused", "status", "unreachable", "answer", "egress",
		"invalid_grant"}
)

// BrokerCall is one brokered call as the metrics see it: no field can hold an identifier of a tenant, a caller, a
// connection or a destination.
type BrokerCall struct {
	Method, Outcome, ErrorCode string
	UpstreamStatus, Echoes     int
	Duration                   time.Duration
}

// statusClass is the class of the status of the external API, "none" when it gave no answer.
func statusClass(status int) string {
	if status >= 200 && status <= 599 {
		return strconv.Itoa(status/100) + "xx"
	}
	return "none"
}

// ObserveBrokerCall records one brokered call (M84, M85 and M87).
func (m *Metrics) ObserveBrokerCall(c BrokerCall) {
	if m == nil || m.inst == nil {
		return
	}
	ctx := context.Background()
	m.inst.brokerDuration.Record(ctx, c.Duration.Seconds(), metric.WithAttributes(
		attribute.String("http.request.method", valueOf(BrokerMethods, c.Method)),
		attribute.String(AttrBrokerOutcome, valueOf(BrokerOutcomes, c.Outcome)),
		attribute.String(AttrBrokerStatusClass, statusClass(c.UpstreamStatus))))
	if c.ErrorCode != "" {
		m.inst.brokerErrors.Add(ctx, 1, metric.WithAttributes(attribute.String(AttrBrokerErrorCode, valueOf(BrokerCodes, c.ErrorCode))))
	}
	if c.Echoes > 0 {
		m.inst.brokerEchoes.Add(ctx, int64(c.Echoes))
	}
}

// BrokerActive moves the count of brokered calls in flight (M86).
func (m *Metrics) BrokerActive(delta int64) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.brokerActive.Add(context.Background(), delta)
}

// TokenRequest records one token request (M88).
func (m *Metrics) TokenRequest(ctx context.Context, grant, outcome string, d time.Duration) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.brokerToken.Record(ctx, d.Seconds(), metric.WithAttributes(
		attribute.String(AttrBrokerGrant, valueOf(BrokerGrants, grant)),
		attribute.String(AttrBrokerTokenOutcome, valueOf(BrokerTokenOutcomes, outcome))))
}

// Consent records how the return of a consent ended (M89).
func (m *Metrics) Consent(ctx context.Context, outcome string) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.brokerConsents.Add(ctx, 1, metric.WithAttributes(attribute.String(AttrBrokerConsentOutcome, valueOf(BrokerConsentOutcomes, outcome))))
}
