package gateway

import (
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// The export of the text of a protected call to the destination of its tenant (ADR 0106). The gateway copies the
// text the provider was sent and the text it answered, before any value is put back; what happens to the copy is
// none of the call.

// maxExportedAnswerBytes bounds what is kept of one answer for the export.
const maxExportedAnswerBytes = 1 << 20

// TextExporter takes the copies. A nil TextExporter exports nothing.
type TextExporter interface {
	// Wants is false when the tenant is known to export nothing: no copy is made then. It never blocks.
	Wants(id tenant.ID) bool
	// Export takes the copy of one call. It never blocks and keeps nothing of the call but what it is given.
	Export(c ExportedCall)
}

// ExportedCall is the copy of one protected call. It holds no value that was put back into the answer.
type ExportedCall struct {
	Tenant                     tenant.ID
	Operation, Provider, Model string
	// TraceID and ParentSpanID are those of the caller's traceparent; zero when it sent none.
	TraceID      [16]byte
	ParentSpanID [8]byte
	Start, End   time.Time
	Request      []family.Text // the texts of the request as sent, with their roles
	Answer       []family.Text // what the model wrote, with the tokens it wrote
	Cut          bool          // the answer was over the bound
}

// exportRequest keeps the protected texts of a call that will be exported.
func (h *Handler) exportRequest(st *reqState, read []family.Text, sent []string) {
	if h.exporter == nil || !h.exporter.Wants(st.principal.TenantID) {
		return
	}
	// sent holds a text for each of read, in the same order. One that read does not account for is not exported.
	var texts []family.Text
	for i, value := range sent {
		if i >= len(read) || read[i].NotExported {
			continue
		}
		texts = append(texts, family.Text{Value: strings.Clone(value), Role: strings.Clone(read[i].Role)})
	}
	st.export = &ExportedCall{Tenant: st.principal.TenantID, Request: texts}
}

// exportedAnswer is what collects the answer of a call that will be exported; nil for any other.
func (h *Handler) exportedAnswer(st *reqState) *family.AnswerTexts {
	if st.export == nil || textless[st.op.Name] {
		return nil
	}
	st.answerTexts = family.NewAnswerTexts(st.op.Name, maxExportedAnswerBytes, newExportFraming())
	return st.answerTexts
}

// collect runs the collection of an answer. It is none of the call: a panic drops what was collected, and only
// that. The value of the panic may hold text and is not logged.
func (h *Handler) collect(st *reqState, call func()) {
	defer func() {
		if recover() != nil {
			st.answerTexts = nil
			if st.streamBody != nil {
				st.streamBody.texts = nil
			}
			h.logger.Error("export of a call failed", "request_id", st.id)
		}
	}()
	call()
}

// sendExport hands the copy over once the call has ended, if the provider was sent its text.
func (h *Handler) sendExport(st *reqState) {
	call := st.export
	if call == nil || st.protectionState != ProtectionProtected || !st.answered && st.upstreamErr != "timeout" {
		return
	}
	st.export = nil
	defer func() {
		if recover() != nil {
			h.logger.Error("export of a call failed", "request_id", st.id)
		}
	}()
	call.Operation, call.Provider, call.Model = st.op.GenAI, st.provider, strings.Clone(st.target.Model)
	if st.callerSpan.IsValid() {
		call.TraceID, call.ParentSpanID = st.callerSpan.TraceID(), st.callerSpan.SpanID()
	}
	call.Start, call.End = st.forwardAt, st.now()
	if st.answerTexts != nil {
		call.Answer, call.Cut = st.answerTexts.Texts()
		call.Answer = slices.Clip(call.Answer)
	}
	h.exporter.Export(*call)
}

// callerSpanOf is the span the caller said the call is part of; the zero value when it said none.
func callerSpanOf(sc trace.SpanContext) trace.SpanContext {
	if !sc.IsValid() || !sc.IsRemote() {
		return trace.SpanContext{}
	}
	return sc
}
