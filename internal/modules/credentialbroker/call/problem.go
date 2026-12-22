package call

// The headers Pandokos adds: the code of an answer it made itself, and the ID of the request.
const (
	HeaderError     = "X-Pandokos-Error"
	HeaderRequestID = "X-Pandokos-Request-Id"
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
	CodeInternal              = "internal"
)
