package telemetry

import (
	"context"
	"slices"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// The attribute keys of the instruments of pseudonymization. None names a tenant, a scope, a person, a token or a
// label of the kind "other".
const (
	AttrPseudonymizationOperation = "pandokos.pseudonymization.operation"
	AttrPseudonymizationOutcome   = "pandokos.pseudonymization.outcome"
	AttrPseudonymizationKind      = "pandokos.pseudonymization.kind"
	AttrPseudonymizationValue     = "pandokos.pseudonymization.value"
	AttrPseudonymizationToken     = "pandokos.pseudonymization.token" //nolint:gosec // the name of an attribute
	AttrPseudonymizationStage     = "pandokos.pseudonymization.stage"

	AttrPseudonymizationMark    = "pandokos.pseudonymization.mark"
	AttrPseudonymizationVerdict = "pandokos.pseudonymization.verdict"

	AttrPseudonymizationState  = "pandokos.pseudonymization.gateway.state"
	AttrPseudonymizationCode   = "pandokos.pseudonymization.gateway.code"
	AttrPseudonymizationReason = "pandokos.pseudonymization.gateway.reason"

	AttrPseudonymizationExportReason = "pandokos.pseudonymization.export.reason"
)

// The closed values of those attributes, in the order of the metrics reference.
var (
	PseudonymizationOperations = []string{"protect", "restore", "check", "register", "remove", "erase", "retire", "export"}
	PseudonymizationOutcomes   = []string{"ok", "invalid", "refused", "busy", "limit", "error"}
	PseudonymizationKinds      = []string{"name", "address", "place", "email", "phone", "card", "bank_account", "tax_code", "vat",
		"identity_document", "id_code", "date", "organization", "account", "secret", "network_address", "url", "coordinates",
		"vehicle", "text", "other"}
	PseudonymizationValueKinds = []string{"known", "new"}
	PseudonymizationTokenKinds = []string{"restored", "unknown", "incomplete", "near", "nested"}
	PseudonymizationStages     = []string{"known", "custom", "term", "recognizer", "allowed"}
	PseudonymizationMarks      = []string{"known", "similar"}
	PseudonymizationVerdicts   = []string{"name", "misspelled", "not_a_name"}

	// Of the calls of the gateway. The reasons are those of a refusal of the module, and "port" for one that gave
	// none.
	PseudonymizationStates = []string{"none", "protected", "exempt_account", "exempt_model", "refused"}
	PseudonymizationCodes  = []string{"scope_required", "content_not_protectable", "protection_limit", "protection_unavailable",
		"restoration_failed", "invalid_request"}
	PseudonymizationReasons = []string{"policy", "exempt_record", "body", "operation", "kept_at_provider", "unreadable", "scope_name",
		"scope_required", "marker", "searched", "identifier", "document", "value", "successor", "panic", "timeout", "vault",
		"recognizer", "scope_full", "new_values", "text", "internal", "port", "label_reserved", "recognizer_not_configured",
		"recognizer_unavailable", "kind_unknown", "country_required", "language", "country"}

	// Why the text of a protected call was lost: the queue was full, the destination did not take it, the setting
	// could not be read, or the process stopped.
	PseudonymizationExportReasons = []string{"full", "destination", "settings", "stopped"}
)

// ObservePseudonymizationRequest counts an operation of the direct API and records its time (M93 and M94).
func (m *Metrics) ObservePseudonymizationRequest(operation, outcome string, d time.Duration) {
	if m == nil || m.inst == nil {
		return
	}
	attrs := metric.WithAttributes(attribute.String(AttrPseudonymizationOperation, operation),
		attribute.String(AttrPseudonymizationOutcome, outcome))
	m.inst.pseudonymizationRequests.Add(context.Background(), 1, attrs)
	m.inst.pseudonymizationDur.Record(context.Background(), d.Seconds(), attrs)
}

// PseudonymizationValues counts the distinct values of one kind that an answer of protect holds: those its scope
// knew and those it made (M95).
func (m *Metrics) PseudonymizationValues(kind string, known, created int) {
	if m == nil || m.inst == nil {
		return
	}
	for i, n := range []int{known, created} {
		if n > 0 {
			m.inst.pseudonymizationValues.Add(context.Background(), int64(n), metric.WithAttributes(
				attribute.String(AttrPseudonymizationKind, kind), attribute.String(AttrPseudonymizationValue, PseudonymizationValueKinds[i])))
		}
	}
}

// PseudonymizationTokens counts what a restoration found of the tokens of its texts (M96).
func (m *Metrics) PseudonymizationTokens(token string, n int) {
	if m == nil || m.inst == nil || n <= 0 {
		return
	}
	m.inst.pseudonymizationTokens.Add(context.Background(), int64(n), metric.WithAttributes(attribute.String(AttrPseudonymizationToken, token)))
}

// PseudonymizationLockWait records how long a transaction waited for the lock of a scope (M97).
func (m *Metrics) PseudonymizationLockWait(d time.Duration) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.pseudonymizationLockWait.Record(context.Background(), d.Seconds())
}

// PseudonymizationRetention counts the entries of the vault that were removed because no call used them (M98).
func (m *Metrics) PseudonymizationRetention(entries int) {
	if m == nil || m.inst == nil || entries <= 0 {
		return
	}
	m.inst.pseudonymizationRetained.Add(context.Background(), int64(entries))
}

// PseudonymizationFindings counts what the stages of one answer of protect found and what its allow list left (M99).
// A stage that is not one of the closed values is not counted.
func (m *Metrics) PseudonymizationFindings(stages map[string]int, allowed int) {
	if m == nil || m.inst == nil {
		return
	}
	for _, stage := range PseudonymizationStages {
		n := stages[stage]
		if stage == "allowed" {
			n = allowed
		}
		if n > 0 {
			m.inst.pseudonymizationFindings.Add(context.Background(), int64(n), metric.WithAttributes(attribute.String(AttrPseudonymizationStage, stage)))
		}
	}
}

// PseudonymizationVerdict counts a word that the recognizer was asked about, by why it was asked and what it was
// judged (M115).
func (m *Metrics) PseudonymizationVerdict(mark, verdict string) {
	if m == nil || m.inst == nil || !slices.Contains(PseudonymizationMarks, mark) ||
		!slices.Contains(PseudonymizationVerdicts, verdict) {
		return
	}
	m.inst.pseudonymizationVerdicts.Add(context.Background(), 1, metric.WithAttributes(
		attribute.String(AttrPseudonymizationMark, mark), attribute.String(AttrPseudonymizationVerdict, verdict)))
}

// PseudonymizationCall is what is measured of one call of the gateway that reached protection. It holds counts and
// words of closed lists: no tenant, no scope and no text.
type PseudonymizationCall struct {
	State                                        string
	Code, Reason                                 string // of a refusal
	Begin                                        time.Duration
	Stream                                       bool
	ValuesProtected, Restored, NotRestored, Held int
	Record                                       string // of a restoration: written, failed or "" for none
	StreamError                                  bool
}

var (
	closedStates  = set(PseudonymizationStates...)
	closedReasons = set(PseudonymizationReasons...)
	closedCodes   = set(PseudonymizationCodes...)
)

// ObservePseudonymizationCall records a call of the gateway (M100 to M105, M107 and M108).
func (m *Metrics) ObservePseudonymizationCall(c PseudonymizationCall) {
	if m == nil || m.inst == nil {
		return
	}
	in, ctx := m.inst, context.Background()
	in.gatewayCalls.Add(ctx, 1, metric.WithAttributes(attribute.String(AttrPseudonymizationState, closedRequired(closedStates, c.State))))
	in.gatewayBegin.Record(ctx, c.Begin.Seconds())
	switch c.State {
	case "refused":
		in.gatewayRefusals.Add(ctx, 1, metric.WithAttributes(
			attribute.String(AttrPseudonymizationCode, closedRequired(closedCodes, c.Code)),
			attribute.String(AttrPseudonymizationReason, closedRequired(closedReasons, c.Reason))))
	case "protected":
		in.gatewayValues.Add(ctx, int64(c.ValuesProtected))
		for _, t := range [...]struct {
			token string
			n     int
		}{{"restored", c.Restored}, {"left", c.NotRestored}} {
			if t.n > 0 {
				in.gatewayTokens.Add(ctx, int64(t.n), metric.WithAttributes(attribute.String(AttrPseudonymizationToken, t.token)))
			}
		}
		if c.Record != "" {
			in.gatewayRecords.Add(ctx, 1, metric.WithAttributes(attribute.String("pandokos.result", c.Record)))
		}
		if c.Stream {
			in.gatewayHeld.Record(ctx, float64(c.Held))
		}
		if c.StreamError {
			in.gatewayStreamErrors.Add(ctx, 1)
		}
	}
}

// PseudonymizationRecognizerCache counts the texts of protected calls whose answer of the recognizer was
// remembered and those it was asked for (M106).
func (m *Metrics) PseudonymizationRecognizerCache(hits, misses int) {
	if m == nil || m.inst == nil {
		return
	}
	for _, c := range [...]struct {
		result string
		n      int
	}{{"hit", hits}, {"miss", misses}} {
		if c.n > 0 {
			m.inst.gatewayCache.Add(context.Background(), int64(c.n), metric.WithAttributes(attribute.String("pandokos.result", c.result)))
		}
	}
}

var closedExportReasons = set(PseudonymizationExportReasons...)

// ObservePseudonymizationExport counts protected calls whose text was to be exported: taken by the destination
// when reason is empty (M109), else lost for that reason (M110).
func (m *Metrics) ObservePseudonymizationExport(reason string, calls int) {
	if m == nil || m.inst == nil || calls <= 0 {
		return
	}
	if reason == "" {
		m.inst.exportCalls.Add(context.Background(), int64(calls))
		return
	}
	m.inst.exportDropped.Add(context.Background(), int64(calls), metric.WithAttributes(
		attribute.String(AttrPseudonymizationExportReason, closedRequired(closedExportReasons, reason))))
}
