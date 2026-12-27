package gateway

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
)

// notAdmitted answers a request that the ledger has no room for. A full buffer is a state of the instance: 503. A tenant
// that holds its share has too many requests in flight, and the instance serves the others: 429, which no proxy in front
// takes for a failure of the instance.
func (h *Handler) notAdmitted(st *reqState, err error) {
	if errors.Is(err, usage.ErrTenantShare) {
		st.ledgerRefusal = "tenant_share"
		st.sw.Header().Set("Retry-After", unavailableRetryAfter)
		h.fail(st, family.CodeRateLimited)
		return
	}
	st.ledgerRefusal = "full"
	h.fail(st, family.CodeUnavailable)
}

// outcomeOf applies the table of sprint.md section 5.5, first match wins. logOutcome is the
// outcome of the request log line.
func outcomeOf(st *reqState, logOutcome string) usage.Outcome {
	switch st.errCode {
	case "":
	case family.CodeTenantSuspended, family.CodeForbidden, family.CodeModelNotAllowed, family.CodeEndpointNotSupported,
		family.CodeNoCredential, family.CodeInvalidRequest, family.CodeRequestTooLarge,
		family.CodeScopeRequired, family.CodeContentNotProtectable, family.CodeProtectionLimit:
		return usage.OutcomeRejectedPolicy
	case family.CodeRateLimited, family.CodeQuotaExceeded, family.CodeNoPrice:
		return usage.OutcomeRejectedLimit
	case family.CodeRequestTimeout, family.CodeUpstreamTimeout:
		return usage.OutcomeTimeout
	case family.CodeUpstreamUnreachable:
		return usage.OutcomeUpstreamError
	default: // unavailable, internal
		return usage.OutcomeInternalError
	}
	switch logOutcome {
	case "client_error", "client_cancelled", "shutdown_aborted":
		return usage.OutcomeCancelled
	case "timeout":
		return usage.OutcomeTimeout
	case "upstream_aborted":
		return usage.OutcomeUpstreamError
	case "pandokos_error":
		return usage.OutcomeInternalError
	}
	if st.upstreamStatus >= 400 {
		return usage.OutcomeUpstreamError
	}
	return usage.OutcomeOK
}

// providerUsage reads the usage of the answer through the family's readers, each call guarded
// against a panic. parts says which totals the provider reported; gaveUp says that a reader
// could not make sense of the answer, and then nothing it saw is used.
func (h *Handler) providerUsage(st *reqState) (u family.Usage, parts family.Parts, gaveUp bool) {
	switch {
	case st.restored != nil:
		u, parts, gaveUp = st.restored.usage, st.restored.parts, st.restored.unread
	case st.streamBody != nil:
		r := st.streamBody.reader
		h.soft(st, func() { st.deltas, st.text = r.Deltas(), r.Text() })
		h.soft(st, func() { u, parts = r.Usage() })
		h.soft(st, func() { gaveUp = r.Failed() })
		// A reader that gave up cannot vouch for what it saw afterwards.
		gaveUp = gaveUp || st.readerAbandoned
	case st.teeBody != nil:
		var ok bool
		h.soft(st, func() { u, ok, gaveUp = st.teeBody.usage() })
		if ok {
			parts = family.PartsAll
		}
		gaveUp = gaveUp || st.readerAbandoned
	default:
		return family.Usage{}, 0, false
	}
	if gaveUp {
		return family.Usage{}, 0, true
	}
	return u, parts, false
}

// providerSide keeps of u only the figures of the sides the provider reported, so that a record
// holds no figure on a side whose source is not the provider.
func providerSide(u family.Usage, parts family.Parts) family.Usage {
	if parts&family.PartInput == 0 {
		u.InputTokens, u.CacheReadTokens, u.CacheWriteTokens = 0, 0, 0
	}
	if parts&family.PartOutput == 0 {
		u.OutputTokens, u.ReasoningTokens = 0, 0
	}
	return u
}

// principalKind is the principal_kind of the usage record: "token" when a trusted issuer's token
// authenticated the call, "service_account" for a virtual key.
func principalKind(p *authz.Principal) string {
	if p.IssuerID != "" {
		return "token"
	}
	return "service_account"
}

// certificateBound is the certificate_bound of the usage record: whether the token of the request was bound to
// the certificate of its connection, for a request authenticated by a token; nil for a key.
func certificateBound(p *authz.Principal) *bool {
	if p.IssuerID == "" {
		return nil
	}
	bound := p.CertificateBound
	return &bound
}

// recordOf builds the usage record of an admitted request: what was measured, never content.
func (h *Handler) recordOf(st *reqState, logOutcome string) usage.Record {
	p := st.principal
	r := usage.Record{
		ID:               st.recordID,
		TenantID:         p.TenantID,
		StartedAt:        st.start.UTC(),
		RequestID:        st.id,
		TraceID:          st.traceID,
		PrincipalKind:    principalKind(p),
		PrincipalID:      p.ID,
		KeyID:            p.KeyID,
		CertificateBound: certificateBound(p),
		Provider:         st.provider,
		APIFamily:        st.family,
		Operation:        st.op.Name,
		Outcome:          outcomeOf(st, logOutcome),
		ErrorCode:        string(st.errCode),
		InputSource:      usage.SourceNone,
		OutputSource:     usage.SourceNone,
		CostStatus:       "none",
		LimitState:       string(st.limitState),
		Protection:       string(st.protectionState),
		Metadata:         st.metadata,

		MetadataDropped: st.metadataDropped,
	}
	if st.opened {
		r.CredentialID = st.credentialID
	}
	if st.resolved {
		r.Endpoint, r.Model, r.ModelID, r.UpstreamModel = st.target.Endpoint, st.target.Model, st.target.ModelID, st.target.UpstreamModel
	}
	if st.streamKnown {
		stream := st.stream
		r.Stream = &stream
	}
	if st.bodyRead {
		n := int64(st.requestBytes)
		r.RequestBytes = &n
	}
	// A status the table cannot hold (Go accepts any three digits) is recorded as no status;
	// the call itself is still forwarded and logged with what the provider sent.
	if st.upstreamStatus >= 100 && st.upstreamStatus <= 599 {
		r.UpstreamStatus = st.upstreamStatus
	}
	if d, ok := st.ttfb(); ok {
		r.TTFB = &d
	}
	if st.answered {
		n := st.responseBytes()
		r.ResponseBytes = &n
	}

	// Usage and its sources (section 5.4): only a 2xx answer carries any, and a call that its caller left while the
	// provider was working on it is estimated; an operation without usage has none at all.
	switch {
	case st.op.NoUsage:
	case logOutcome == "client_cancelled" && !st.answered && st.sent.Load():
		h.estimateUnanswered(st, &r)
	case st.answered && st.upstreamStatus >= 200 && st.upstreamStatus < 300:
		u, parts, gaveUp := h.providerUsage(st)
		st.readerFailed = st.readerFailed || gaveUp
		r.InputSource, r.OutputSource = usage.SourceEstimated, usage.SourceEstimated
		if parts&family.PartInput != 0 {
			r.InputSource = usage.SourceProvider
		}
		if parts&family.PartOutput != 0 {
			r.OutputSource = usage.SourceProvider
		}
		st.costUsage = family.Usage{}
		if parts != 0 {
			r.Usage = providerSide(u, parts)
			st.costUsage = r.Usage
		}
		if parts != family.PartsAll {
			evidence := family.Evidence{
				RequestBytes: st.bytesSent(), ResponseBytes: st.bytesProvided(),
				Deltas: st.deltas, Text: st.text, Stream: st.streamBody != nil,
			}
			e := st.adapter.EstimateUsage(st.op, evidence)
			if r.InputSource == usage.SourceEstimated {
				r.Estimated.InputTokens = e.InputTokens
				st.costUsage.InputTokens = e.InputTokens
			}
			if r.OutputSource == usage.SourceEstimated {
				if logOutcome == "client_cancelled" && st.streamBody == nil && !st.plainEnded {
					// What the provider had made of a plain answer that its caller left is not known, as before its header.
					e.OutputTokens = max(e.OutputTokens, h.leftOutput(st))
				}
				r.Estimated.OutputTokens = e.OutputTokens
				st.costUsage.OutputTokens = e.OutputTokens
			}
		}
	}

	// Cost: the price in force when the request started.
	if r.InputSource != usage.SourceNone {
		r.Cost = st.target.PriceList().Cost(st.costUsage, st.start)
		if r.Cost.Known && !usage.CostFits(r.Cost.Amount) {
			// An amount the column cannot hold: the figures are not credible.
			r.Cost = pricing.Cost{Reason: pricing.ReasonInconsistentUsage, Currency: r.Cost.Currency, VersionID: r.Cost.VersionID, Source: r.Cost.Source}
		}
		r.CostStatus = "unknown"
		if r.Cost.Known {
			r.CostStatus = "known"
		}
	}
	r.Duration = st.now().Sub(st.start)
	st.protectionCounts(&r)
	return r
}

// estimateUnanswered fills the usage of a call that the caller left after the whole request was sent and before the
// provider answered. The headers of a plain answer come when it is complete, so its whole output may have been
// made (leftOutput); those of a stream come before its first event.
func (h *Handler) estimateUnanswered(st *reqState, r *usage.Record) {
	r.InputSource, r.OutputSource = usage.SourceEstimated, usage.SourceEstimated
	r.Estimated.InputTokens = st.adapter.EstimateUsage(st.op, family.Evidence{RequestBytes: st.bytesSent()}).InputTokens
	if !st.stream {
		r.Estimated.OutputTokens = h.leftOutput(st)
	}
	st.costUsage = family.Usage{InputTokens: r.Estimated.InputTokens, OutputTokens: r.Estimated.OutputTokens}
}

// leftOutput is the output that is settled for a plain answer that its caller left: what was reserved. When the catalogue
// has no maximum for the model, nothing but the caller's word bounds that, and a caller can ask for any number and leave:
// it is then at most the installation's default for each choice.
func (h *Handler) leftOutput(st *reqState) int64 {
	output := h.requestEstimate(st).OutputTokens
	if st.target.MaxOutputTokens == 0 {
		output = min(output, h.defaultOut*max(st.bound.Choices, 1))
	}
	return output
}

// minimalRecord is what is recorded when building the record failed: attribution and an
// internal error, nothing measured.
func (st *reqState) minimalRecord() usage.Record {
	p := st.principal
	id := st.recordID
	if id == "" {
		id = usage.NewID(st.start)
	}
	return usage.Record{
		ID: id, TenantID: p.TenantID, StartedAt: st.start.UTC(), RequestID: st.id, TraceID: st.traceID,
		PrincipalKind: principalKind(p), PrincipalID: p.ID, KeyID: p.KeyID, CertificateBound: certificateBound(p),
		Provider: st.provider, APIFamily: st.family, Operation: st.op.Name,
		Outcome: usage.OutcomeInternalError, ErrorCode: string(family.CodeInternal),
		InputSource: usage.SourceNone, OutputSource: usage.SourceNone, CostStatus: "none",
		LimitState: string(st.limitState), Duration: st.now().Sub(st.start),
	}
}

// safeRecordOf builds the record and falls back to the minimal one when that panics.
func (h *Handler) safeRecordOf(st *reqState, logOutcome string) (r usage.Record) {
	defer func() {
		if v := recover(); v != nil {
			h.logger.Error("usage record failed", "request_id", st.id, "panic_type", fmt.Sprintf("%T", v))
			r = st.minimalRecord()
		}
	}()
	return h.recordOf(st, logOutcome)
}

// finishRecord runs when an admitted request ends: it builds the record, ends the client span,
// hands the record over and ends the server span, in that order.
func (h *Handler) finishRecord(st *reqState, logOutcome string) {
	h.withholdMetadata(st)
	r := h.safeRecordOf(st, logOutcome)
	st.rec = &r
	st.endClient(&r)
	h.recorder.Record(r)
	st.endServer(&r)
}

// metadataHeader sets the count of dropped metadata entries on the response.
func metadataHeader(w http.Header, dropped int) {
	if dropped > 0 {
		w.Set(family.HeaderMetadataDropped, fmt.Sprint(dropped))
		return
	}
	w.Del(family.HeaderMetadataDropped)
}

// protectionCounts fills what a protected call counts in its record.
func (st *reqState) protectionCounts(r *usage.Record) {
	if st.protectionState != ProtectionProtected {
		return
	}
	p := st.protectionReport
	r.ValuesProtected, r.TokensRestored, r.TokensNotRestored = &p.ValuesProtected, &p.TokensRestored, &p.TokensNotRestored
	if audited := !st.unaudited; st.unaudited || p.TokensRestored > 0 {
		r.RestorationAudited = &audited
	}
}
