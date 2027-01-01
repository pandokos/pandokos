package gateway

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// The protection of the personal data of a call (ADR 0105; design of sprint 16.4). The gateway knows where the
// step is and what each outcome makes of the call; the port knows the values.

// The headers of protection: four the caller sends, which are not forwarded, and two it is answered with.
const (
	headerScope       = "X-Pandokos-Scope"
	headerMarker      = "X-Pandokos-Marker"
	headerLanguage    = "X-Pandokos-Language"
	headerCountry     = "X-Pandokos-Country"
	headerProtection  = "X-Pandokos-Protection"
	headerNotRestored = "X-Pandokos-Tokens-Not-Restored"
)

// protectionRefused is the state of a call that protection did not let through.
const protectionRefused ProtectionState = "refused"

type treatment uint8

// What a policy makes of an operation. No row lets an operation pass as it is.
const (
	treatProtect treatment = iota + 1
	treatRefuse
)

// treatments has a row for each operation of every family; one without is refused.
var treatments = map[string]treatment{
	"chat.completions":      treatProtect,
	"responses":             treatProtect,
	"embeddings":            treatProtect,
	"messages":              treatProtect,
	"messages.count_tokens": treatProtect,
}

// textless are the operations whose answer holds no text: it is not restored.
var textless = map[string]bool{"embeddings": true, "messages.count_tokens": true}

// protect asks the port how the call is treated and returns the request to forward: for a protected call the one
// read from the protected body, which is made here once and is the only one the call has from there on. It answers and returns false when the call must not be forwarded.
func (h *Handler) protect(st *reqState, r *http.Request, parsed family.Request) (family.Request, bool) {
	read, readErr := parsed.Texts()
	call := ProtectedCall{
		Principal: *st.principal, RequestID: st.id, Provider: st.target.Provider, Model: st.target.Model,
		Operation: st.op.Name, Stream: parsed.Stream(),
		// A header given twice is joined, which is no name of a scope, language or country: it is not for the
		// gateway to choose one.
		Scope: strings.Join(r.Header.Values(headerScope), ","), Marker: strings.Join(r.Header.Values(headerMarker), ","),
		Language: strings.Join(r.Header.Values(headerLanguage), ","), Country: strings.Join(r.Header.Values(headerCountry), ","),
		Texts: read.Texts, Unreadable: read.Unreadable, KeptAtProvider: read.KeptAtProvider, Reasoning: read.Reasoning,
		Searched: read.Searched, Identifiers: read.Identifiers, Fallbacks: read.Fallbacks,
		Unprotectable: readErr != nil || treatments[st.op.Name] != treatProtect,
	}
	r.Header.Del(headerScope)
	r.Header.Del(headerMarker)
	r.Header.Del(headerLanguage)
	r.Header.Del(headerCountry)
	// The metadata headers reach the usage record: their values are searched, and never changed.
	for _, key := range slices.Sorted(maps.Keys(st.metadata)) {
		call.Metadata = append(call.Metadata, st.metadata[key])
	}

	began := st.now()
	p, err := h.protector.Begin(r.Context(), call)
	st.beginTime = st.now().Sub(began)
	if err == nil {
		st.protection = p
		if p != nil {
			switch p.State() {
			case ProtectionNone, ProtectionProtected, ProtectionExemptAccount, ProtectionExemptModel:
				st.metadataSearched = true
			}
		}
	}
	if r.Context().Err() != nil {
		panic(http.ErrAbortHandler) // the caller is gone, or the server is being forced down
	}
	if err != nil {
		code, member, reason := family.CodeProtectionUnavailable, "", "port"
		var refusal *ProtectionRefusal
		if errors.As(err, &refusal) && refusalCode(refusal.Code) {
			code, member, reason = refusal.Code, refusal.Member, refusal.Reason
		}
		h.refuseProtection(st, code, member, reason)
		return nil, false
	}
	if p == nil {
		h.refuseProtection(st, family.CodeProtectionUnavailable, "", "port")
		return nil, false
	}

	state := p.State()
	switch state {
	case ProtectionNone:
		st.protectionState = state
		return parsed, true
	case ProtectionExemptAccount, ProtectionExemptModel:
		h.protectedAs(st, state)
		return parsed, true
	case ProtectionProtected:
		if call.Unprotectable {
			break
		}
		protected, err := parsed.WithTexts(p.Texts())
		if err != nil {
			break
		}
		next, err := st.adapter.ParseRequest(st.op, protected, r.Header)
		if err != nil {
			break
		}
		h.protectedAs(st, state)
		h.exportRequest(st, call.Texts, p.Texts())
		return next, true
	default:
		h.refuseProtection(st, family.CodeProtectionUnavailable, "", "port")
		return nil, false
	}
	h.refuseProtection(st, family.CodeContentNotProtectable, "", "body")
	return nil, false
}

// refusalCode reports whether a refusal of Begin may carry the code; the gateway writes no other.
func refusalCode(c family.ErrorCode) bool {
	switch c {
	case family.CodeScopeRequired, family.CodeContentNotProtectable, family.CodeProtectionLimit,
		family.CodeProtectionUnavailable, family.CodeRestorationFailed, family.CodeInvalidRequest:
		return true
	}
	return false
}

// protectedAs keeps the state of a call that a policy applies to and tells the caller.
func (h *Handler) protectedAs(st *reqState, state ProtectionState) {
	st.protectionState = state
	st.sw.Header().Set(headerProtection, strings.ReplaceAll(string(state), "_", "-"))
}

// refuseProtection answers a call that must not be forwarded. What it was refused for can be a value of a
// metadata header, so the record of the call keeps none of them.
func (h *Handler) refuseProtection(st *reqState, code family.ErrorCode, member, reason string) {
	st.protectionState, st.protectionReason = protectionRefused, reason
	st.metadataDropped += len(st.metadata)
	st.metadata = map[string]string{}
	metadataHeader(st.sw.Header(), st.metadataDropped)
	st.adapter.WriteRefusal(st.sw, code, member)
	st.errCode = code
}

// withholdMetadata drops the metadata of a call that ends before protection has searched their values, unless no
// policy applies to the account: a value of a header can be one that a policy protects.
func (h *Handler) withholdMetadata(st *reqState) {
	if st.metadataSearched || len(st.metadata) == 0 || !h.mayProtect(st) {
		return
	}
	st.metadataDropped += len(st.metadata)
	st.metadata = map[string]string{}
}

// mayProtect asks the port whether a policy may apply. The call has ended: its context is not the one to ask
// with. A port that cannot answer leaves it that one may.
func (h *Handler) mayProtect(st *reqState) (may bool) {
	may = true
	defer func() { _ = recover() }() // the value may hold anything: it is dropped, and one may apply
	// Its read does not belong to the admission of the call: what that stage has left says nothing about it.
	ctx, cancel := context.WithTimeout(lookup.Start(context.WithoutCancel(st.callerCx)), mayProtectTimeout)
	defer cancel()
	return h.protector.MayProtect(ctx, *st.principal)
}

const mayProtectTimeout = 2 * time.Second

// endProtection records what was restored for the call. The port is told once, on whatever path the call ends.
func (h *Handler) endProtection(st *reqState, delivered bool) (err error) {
	if st.protection == nil || st.protectionEnded {
		return nil
	}
	st.protectionEnded = true
	defer func() {
		if recover() != nil {
			err = errors.New("gateway: protection panicked")
		}
		if err != nil {
			st.unaudited = true
			// Neither the error nor the value of a panic is logged: they are of code that holds the values.
			h.logger.Error("restoration not audited", "request_id", st.id)
		}
	}()
	// The end of the request cancels its context, and does not take the record with it.
	err = st.protection.End(context.WithoutCancel(st.callerCx), delivered)
	st.protectionReport = st.protection.Report()
	return err
}

// bytesSent are the bytes of the body the provider was sent, when protection made it; else the caller's, which
// an estimate has always read.
func (st *reqState) bytesSent() int64 {
	if st.sentBytes > 0 {
		return int64(st.sentBytes)
	}
	return int64(st.requestBytes)
}

// bytesProvided are the bytes of the answer as the provider wrote it.
func (st *reqState) bytesProvided() int64 {
	switch {
	case st.restored != nil:
		return st.restored.provided
	case st.streamBody != nil && st.streamBody.restorer != nil:
		return st.streamBody.provided
	}
	return st.responseBytes()
}
