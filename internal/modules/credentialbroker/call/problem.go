package call

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// The headers Pandokos adds: the code of an answer it made itself, and the ID of the request.
const (
	HeaderError     = "X-Pandokos-Error"
	HeaderRequestID = "X-Pandokos-Request-Id"
)

// HeaderHop is on every request that is forwarded, with hopMark as its value. A brokered call that arrives with it,
// whatever its value, was sent by a Pandokos: it is refused, so a connection that points back is not a chain of calls.
const (
	HeaderHop = "X-Pandokos-Hop"
	hopMark   = "1"
)

// The codes of an answer made by Pandokos.
const (
	CodeUnauthenticated       = "unauthenticated"
	CodeInvalidRequest        = "invalid_request"
	CodeNotFound              = "not_found"
	CodeTenantSuspended       = "tenant_suspended"
	CodeForbidden             = "forbidden"
	CodeConnectionNotFound    = "connection_not_found"
	CodeConnectionDisabled    = "connection_disabled"
	CodeNoCredential          = "no_credential" //nolint:gosec // a code of the error contract, not a credential
	CodeRequestTooLarge       = "request_too_large"
	CodeDestinationNotAllowed = "destination_not_allowed"
	CodeUpstreamUnreachable   = "upstream_unreachable"
	CodeUpstreamTimeout       = "upstream_timeout"
	CodeUnavailable           = "unavailable"
	CodeRenewalFailed         = "renewal_failed"
	CodeInternal              = "internal"
)

// CodeConsentRequired is the code of a call through a connection that needs a consent.
const CodeConsentRequired = "consent_required"

// titles are the constant titles of the problems: nothing of a request, of an error or of an answer is in them.
var titles = map[string]string{
	CodeUnauthenticated:       "Unauthenticated",
	CodeInvalidRequest:        "The request target or path is not accepted",
	CodeNotFound:              "Not found",
	CodeTenantSuspended:       "The tenant is not active",
	CodeForbidden:             "Forbidden",
	CodeConnectionNotFound:    "No such connection",
	CodeConnectionDisabled:    "The connection is disabled",
	CodeNoCredential:          "The connection has no credential",
	CodeRequestTooLarge:       "The request body is too large",
	CodeDestinationNotAllowed: "The destination is not allowed",
	CodeUpstreamUnreachable:   "The external API could not be reached",
	CodeUpstreamTimeout:       "The external API did not answer in time",
	CodeUnavailable:           "Unavailable",
	CodeRenewalFailed:         "The credential of the connection could not be renewed",
	CodeConsentRequired:       "The connection needs a consent",
	CodeInternal:              "Internal error",
}

// problem writes an answer made by Pandokos: the code in the header, the problem of the administration API as the
// body (none for HEAD). The write stays in the server's buffer until the handler returns.
func problem(st *state, status int, code string) {
	st.errCode = code
	title := titles[code]
	if status == http.StatusMethodNotAllowed {
		title = "Method not allowed"
	}
	body, err := json.Marshal(map[string]any{
		"type": "urn:pandokos:problem:" + code, "title": title, "status": status, "code": code, "request_id": st.id,
	})
	if err != nil {
		body = []byte(`{"code":"internal"}`)
	}
	body = append(body, '\n')
	h := st.sw.Header()
	h.Set(HeaderError, code)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "application/problem+json")
	if status == http.StatusUnauthorized {
		h.Set("WWW-Authenticate", "Bearer")
	}
	if st.rawMethod != http.MethodHead {
		h.Set("Content-Length", strconv.Itoa(len(body)))
	}
	st.sw.WriteHeader(status)
	if st.rawMethod != http.MethodHead {
		_, _ = st.sw.Write(body)
	}
}

// retry answers 503 and says when to come back.
func retry(st *state, after string) {
	st.sw.Header().Set("Retry-After", after)
	problem(st, http.StatusServiceUnavailable, CodeUnavailable)
}

// statusWriter records the status written to the caller, drops interim answers and sets the request ID.
type statusWriter struct {
	http.ResponseWriter
	requestID string
	code      int
}

// WriteHeader drops informational (1xx) answers: nothing of them is filtered. The request ID is set again before
// the final status, because the proxy clears the header map after an interim answer.
func (w *statusWriter) WriteHeader(code int) {
	if code < http.StatusOK {
		return
	}
	if w.code == 0 {
		w.code = code
		w.ResponseWriter.Header().Set(HeaderRequestID, w.requestID)
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.code == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

// Unwrap lets http.ResponseController reach the real writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
