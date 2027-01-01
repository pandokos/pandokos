// Package family holds what is common to all API families: the normalized usage and the
// error codes of the inference side.
package family

import (
	"bytes"
	"encoding/json"
	"strconv"
)

// Usage is the normalized form of ADR 0010. InputTokens includes CacheReadTokens and
// CacheWriteTokens; OutputTokens includes ReasoningTokens.
type Usage struct {
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	ReasoningTokens  int64
	Extra            map[string]int64 // provider-specific categories, non-zero entries only; nil if none
	Reported         map[string]int64 // the provider's own counters, keyed by path; nil if none
}

// FlattenUsage returns the integer members of a provider's usage object keyed by their path
// with dots, bounded as sprint 3.2 section 5.2 says; everything else in the object is dropped.
// It returns nil when nothing is kept.
func FlattenUsage(usageObject []byte) map[string]int64 {
	dec := json.NewDecoder(bytes.NewReader(usageObject))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	out := map[string]int64{}
	if err := flattenObject(dec, "", 1, out); err != nil || len(out) == 0 {
		return nil
	}
	return out
}

const (
	maxReportedEntries = 32
	maxReportedDepth   = 3
	maxReportedKey     = 64
)

// flattenObject reads the members of an object whose opening brace was consumed. It stops, without
// error, when the map holds maxReportedEntries entries.
func flattenObject(dec *json.Decoder, prefix string, depth int, out map[string]int64) error {
	for dec.More() {
		if len(out) >= maxReportedEntries {
			return nil
		}
		keyTok, err := dec.Token()
		if err != nil {
			return err
		}
		name, _ := keyTok.(string)
		key := name
		if prefix != "" {
			key = prefix + "." + name
		}
		usable := name != "" && validReportedKey(key)
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch v := tok.(type) {
		case json.Number:
			if n, err := strconv.ParseInt(string(v), 10, 64); err == nil && n >= 0 && usable {
				out[key] = n
			}
		case json.Delim:
			if v == '{' && depth < maxReportedDepth && usable {
				if err := flattenObject(dec, key, depth+1, out); err != nil {
					return err
				}
				if len(out) >= maxReportedEntries {
					return nil
				}
				continue
			}
			if err := skipValue(dec, v); err != nil {
				return err
			}
		}
	}
	_, err := dec.Token() // the closing brace
	return err
}

// skipValue consumes the rest of the object or array whose opening delimiter was read.
func skipValue(dec *json.Decoder, open json.Delim) error {
	if open != '{' && open != '[' {
		return nil
	}
	for level := 1; level > 0; {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '{' || d == '[' {
				level++
			} else {
				level--
			}
		}
	}
	return nil
}

func validReportedKey(k string) bool {
	if len(k) < 1 || len(k) > maxReportedKey {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_', c == '.':
		default:
			return false
		}
	}
	return true
}

// Evidence is what the gateway measured about a request whose provider reported no usage.
type Evidence struct {
	RequestBytes, ResponseBytes int64
	Deltas, Text                int64 // of a stream: its content events, and the bytes of their text
	Stream                      bool
}

// ErrorCode is a stable code of ADR 0020.
type ErrorCode string

// The codes the inference side can raise (ADR 0020 and its amendment).
const (
	CodeUnauthenticated      ErrorCode = "unauthenticated"        // 401
	CodeEndpointNotSupported ErrorCode = "endpoint_not_supported" // 404
	CodeRequestTooLarge      ErrorCode = "request_too_large"      // 413
	CodeUpstreamUnreachable  ErrorCode = "upstream_unreachable"   // 502
	CodeUpstreamTimeout      ErrorCode = "upstream_timeout"       // 504
	CodeInternal             ErrorCode = "internal"               // 500
	CodeForbidden            ErrorCode = "forbidden"              // 403
	CodeTenantSuspended      ErrorCode = "tenant_suspended"       // 403
	CodeUnavailable          ErrorCode = "unavailable"            // 503
	CodeModelNotAllowed      ErrorCode = "model_not_allowed"      // 403
	CodeNoCredential         ErrorCode = "no_credential"          //nolint:gosec // 409; an error code, not a credential
	CodeInvalidRequest       ErrorCode = "invalid_request"        // 400
	CodeRequestTimeout       ErrorCode = "request_timeout"        // 408
	CodeRateLimited          ErrorCode = "rate_limited"           // 429
	CodeQuotaExceeded        ErrorCode = "quota_exceeded"         // 429
	CodeNoPrice              ErrorCode = "no_price"               // 409

	// The codes of a call whose personal data must be protected.
	CodeScopeRequired         ErrorCode = "scope_required"          // 400
	CodeContentNotProtectable ErrorCode = "content_not_protectable" // 422
	CodeProtectionLimit       ErrorCode = "protection_limit"        // 413
	CodeProtectionUnavailable ErrorCode = "protection_unavailable"  // 503
	CodeRestorationFailed     ErrorCode = "restoration_failed"      // 502
)

// Status returns the HTTP status of the code.
func (c ErrorCode) Status() int {
	switch c {
	case CodeUnauthenticated:
		return 401
	case CodeEndpointNotSupported:
		return 404
	case CodeRequestTooLarge, CodeProtectionLimit:
		return 413
	case CodeUpstreamUnreachable, CodeRestorationFailed:
		return 502
	case CodeUpstreamTimeout:
		return 504
	case CodeForbidden, CodeTenantSuspended, CodeModelNotAllowed:
		return 403
	case CodeNoCredential, CodeNoPrice:
		return 409
	case CodeInvalidRequest, CodeScopeRequired:
		return 400
	case CodeContentNotProtectable:
		return 422
	case CodeRequestTimeout:
		return 408
	case CodeRateLimited, CodeQuotaExceeded:
		return 429
	case CodeUnavailable, CodeProtectionUnavailable:
		return 503
	default:
		return 500
	}
}

// Message returns the fixed message of the code. It never contains detail of the failure.
func (c ErrorCode) Message() string {
	switch c {
	case CodeUnauthenticated:
		return "Pandokos: missing or invalid credential."
	case CodeEndpointNotSupported:
		return "Pandokos: this endpoint is not supported."
	case CodeRequestTooLarge:
		return "Pandokos: the request body exceeds the configured limit."
	case CodeUpstreamUnreachable:
		return "Pandokos: the provider could not be reached."
	case CodeUpstreamTimeout:
		return "Pandokos: the provider did not answer in time."
	case CodeForbidden:
		return "Pandokos: the credential does not allow this operation."
	case CodeTenantSuspended:
		return "Pandokos: the tenant is not active."
	case CodeUnavailable:
		return "Pandokos: the request cannot be verified right now."
	case CodeModelNotAllowed:
		return "Pandokos: the model is not available to this credential."
	case CodeNoCredential:
		return "Pandokos: no usable provider credential for this provider."
	case CodeInvalidRequest:
		return `Pandokos: the request is not accepted: its body must be a JSON object with one string member "model" and must not ask for background processing or let another model answer, and each header must have a value that is accepted.`
	case CodeRequestTimeout:
		return "Pandokos: the request body was not received in time."
	case CodeRateLimited:
		return "Pandokos: a rate limit of Pandokos was reached; retry after the time given in Retry-After."
	case CodeQuotaExceeded:
		return "Pandokos: a quota or budget of Pandokos was reached; it resets at the time given in Retry-After."
	case CodeNoPrice:
		return "Pandokos: a budget applies to this call and the model has no price the budget can be measured with."
	case CodeScopeRequired:
		return "Pandokos: this call needs a scope: send it again with the header X-Pandokos-Scope, an identifier of your own, without personal data, for the conversation or the person it is about."
	case CodeContentNotProtectable:
		return "Pandokos: the request holds content that cannot be protected."
	case CodeProtectionLimit:
		return "Pandokos: the request is over a limit of the protection of personal data."
	case CodeProtectionUnavailable:
		return "Pandokos: the request cannot be protected right now; retry later."
	case CodeRestorationFailed:
		return "Pandokos: the answer of the provider cannot be restored."
	default:
		return "Pandokos: internal error."
	}
}

// MessageOtherAddress is the message of CodeNoCredential when the tenant has a credential and it is for another address
// than the provider's.
const MessageOtherAddress = "Pandokos: the stored credential of this provider was entered for another address than the provider has now; replace the credential to use the provider at its new address."

// MessageAbout is Message followed by the member of the request that it is about, named as the table of the
// family writes it and never by the caller; Message alone when member is "".
func (c ErrorCode) MessageAbout(member string) string {
	if member == "" {
		return c.Message()
	}
	return c.Message() + " The member is " + member + "."
}

// RetryAfter is the value of the header Retry-After that an error of the code carries whoever writes it, ""
// for none.
func (c ErrorCode) RetryAfter() string {
	if c == CodeProtectionUnavailable {
		return "5"
	}
	return ""
}

// Headers set on every error raised by Pandokos.
const (
	HeaderError     = "X-Pandokos-Error"
	HeaderRequestID = "X-Pandokos-Request-Id"
	// HeaderMetadataDropped tells the caller how many metadata headers were not kept.
	HeaderMetadataDropped = "X-Pandokos-Metadata-Dropped"
)

// Headers set on a refusal because a limit was reached (sprint 5.1 section 5.8). They name a
// subject kind, never an identifier.
const (
	HeaderLimitSubject   = "X-Pandokos-Limit-Subject"
	HeaderLimitMetric    = "X-Pandokos-Limit-Metric"
	HeaderLimit          = "X-Pandokos-Limit"
	HeaderLimitRemaining = "X-Pandokos-Limit-Remaining"
	HeaderLimitReset     = "X-Pandokos-Limit-Reset"
	// HeaderLimitCurrency names the currency of a budget; HeaderLimitScope says how narrow the
	// rule is: all, provider or model (sprint 5.2 section 5.8).
	HeaderLimitCurrency = "X-Pandokos-Limit-Currency"
	HeaderLimitScope    = "X-Pandokos-Limit-Scope"
	// HeaderLimitLevel names the level of the rule that refused: platform, organization or tenant.
	HeaderLimitLevel = "X-Pandokos-Limit-Level"
)
