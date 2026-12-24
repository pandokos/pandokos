package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

type problemSpec struct {
	status        int
	title, detail string
}

// The table of sprint 1.3, section 5.4: a title and a detail that are constants per code.
var problems = map[adminapi.ProblemCode]problemSpec{
	adminapi.ProblemCodeInvalidRequest:       {400, "Invalid request", "The request does not match the API description."},
	adminapi.ProblemCodeUnauthenticated:      {401, "Unauthenticated", "Missing or invalid credential."},
	adminapi.ProblemCodeForbidden:            {403, "Forbidden", "The credential does not allow this operation."},
	adminapi.ProblemCodeTenantSuspended:      {403, "Tenant not active", "The tenant is not active."},
	adminapi.ProblemCodeNotFound:             {404, "Not found", "The resource does not exist."},
	adminapi.ProblemCodeConflict:             {409, "Conflict", "The name is already in use."},
	adminapi.ProblemCodeInvalidState:         {409, "Invalid state", "The resource is in a state that does not allow this operation."},
	adminapi.ProblemCodeRequestTooLarge:      {413, "Request too large", "The request body exceeds 1048576 bytes."},
	adminapi.ProblemCodeUnsupportedMediaType: {415, "Unsupported media type", "The request body must be application/json."},
	adminapi.ProblemCodeInternal:             {500, "Internal error", "Internal error."},
	adminapi.ProblemCodeUnavailable:          {503, "Unavailable", "The request cannot be verified or recorded right now."},

	// Sprint 2.1, section 5.4: the two outcomes of a validation at write time.
	adminapi.ProblemCodeCredentialRejected:    {422, "Credential rejected", "The provider did not accept the credential. Nothing was stored."},
	adminapi.ProblemCodeValidationUnavailable: {502, "Validation unavailable", "The provider could not confirm the credential. Nothing was stored."},

	// Sprint 2.2, section 5.8: the two outcomes of a price import that fails before anything is written.
	adminapi.ProblemCodePriceSourceUnavailable: {502, "Price source unavailable", "The price dataset could not be downloaded. Nothing was imported."},
	adminapi.ProblemCodePriceDatasetInvalid:    {422, "Price dataset invalid", "The price dataset could not be read. Nothing was imported."},

	// Sprint 4.2, section 5.14: sign-in, sessions and idempotency keys.
	adminapi.ProblemCodeTooManyAttempts:         {429, "Too many attempts", "Too many attempts. Try again later."},
	adminapi.ProblemCodePasswordChangeRequired:  {403, "Password change required", "The password must be changed before anything else."},
	adminapi.ProblemCodeCsrfRejected:            {403, "Request rejected", "The request does not come from this site."},
	adminapi.ProblemCodeSignInDisabled:          {403, "Sign-in disabled", "Sign-in is not available here."},
	adminapi.ProblemCodeIdempotencyKeyReused:    {422, "Idempotency key reused", "The Idempotency-Key was used with another request."},
	adminapi.ProblemCodeIdempotencyInProgress:   {409, "Request in progress", "The first request with this Idempotency-Key is still running."},
	adminapi.ProblemCodeIdempotencyResponseLost: {409, "Response lost", "The first request with this Idempotency-Key succeeded and its response was not kept."},

	// Sprint 4.3, section 5.4 and 5.6: the rule against escalation, support actions, assigned roles.
	adminapi.ProblemCodeEscalationRefused: {403, "Escalation refused", "The credential may not give or take a permission it does not hold."},
	adminapi.ProblemCodeSupportDisabled:   {403, "Support actions disabled", "Support actions are switched off."},
	adminapi.ProblemCodeRoleInUse:         {409, "Role in use", "The role is still assigned."},

	// Sprint 8.3, section 5.1: a cell pinned to one tenant creates no other.
	adminapi.ProblemCodeCellPinned: {409, "Cell pinned", "Refused: this cell serves one tenant or one organization only; it creates no organization."},

	// Sprint 13.1, section 5.5: organizations.
	adminapi.ProblemCodeOrganizationSuspended:  {403, "Organization not active", "The organization is not active."},
	adminapi.ProblemCodeTenantLimitReached:     {409, "Tenant limit reached", "The organization has its maximum number of tenants."},
	adminapi.ProblemCodeSuspendedByPlatform:    {409, "Suspended by the platform", "The platform did this; only the platform can undo it."},
	adminapi.ProblemCodeOrganizationHasTenants: {409, "Organization has tenants", "Every tenant of the organization must be deleted or being deleted first."},
	adminapi.ProblemCodeOrganizationState:      {409, "Organization state", "The organization is in a state that does not allow this operation."},
	adminapi.ProblemCodeUpgradePending:         {409, "Upgrade pending", "The upgrade of the installation is not complete."},

	// Sprint 13.3: governance.
	adminapi.ProblemCodeModelNotGranted: {409, "Model not granted", "The organization does not hold the model."},

	// The codes of identity by level (sprint 13.2).
	adminapi.ProblemCodeIdentityAlreadyMapped: {409, "Identity already mapped", "The issuer and subject are already mapped onto an account."},
	adminapi.ProblemCodeIssuerLegacy:          {409, "Issuer legacy", "The issuer belongs to the model of v0.4, which no longer allows this change."},
	adminapi.ProblemCodeIssuerNotConvertible:  {409, "Issuer not convertible", "The issuer cannot become the issuer of an organization."},
	adminapi.ProblemCodeIssuerInUse:           {409, "Issuer in use", "Tenants hold limit rules on identities of this issuer."},

	// The codes of the token vault.
	adminapi.ProblemCodeScopeBusy:               {503, "Scope busy", "The scope is being changed by another request. Repeat the request."},
	adminapi.ProblemCodeScopeRetired:            {409, "Scope retired", "The scope was retired into another. Use the scope named in successor."},
	adminapi.ProblemCodeScopeLimitReached:       {409, "Scope limit reached", "The scope holds its maximum number of values, people or numbers."},
	adminapi.ProblemCodeTenantScopeLimitReached: {409, "Tenant scope limit reached", "The tenant holds its maximum number of scopes."},
	adminapi.ProblemCodeTokensNotRestored:       {409, "Tokens not restored", "Some tokens could not be restored. Nothing was restored."},
	adminapi.ProblemCodeJsonNotPreserved:        {422, "JSON not preserved", "The document could not be kept valid. Nothing was written."},
	adminapi.ProblemCodeRecognizerNotConfigured: {409, "Recognizer not configured", "This installation has no recognizer. Nothing was protected."},
	adminapi.ProblemCodeRecognizerUnavailable:   {503, "Recognizer unavailable", "The recognizer did not answer. Nothing was protected."},
	adminapi.ProblemCodeRecognizerTimeout:       {504, "Recognizer timeout", "The recognizer did not answer in time. Nothing was protected."},
	adminapi.ProblemCodeRecognizerTooLarge:      {413, "Too large for the recognizer", "The texts are too large for the recognizer. Nothing was protected."},

	// The codes of the policies of pseudonymization.
	adminapi.ProblemCodeWeakeningRefused:   {403, "Weakening refused", "The change lowers a protection and needs the permission to weaken. Nothing was changed."},
	adminapi.ProblemCodePolicyInUse:        {409, "Policy in use", "Service accounts are bound to the policy. Bind them to another or clear their bindings first."},
	adminapi.ProblemCodePolicyLimitReached: {409, "Policy limit reached", "The tenant holds its maximum number of policies."},
	adminapi.ProblemCodePolicyUnusable:     {409, "Policy unusable", "The policy of this account cannot be applied. Nothing was protected. Write the policy again."},
}

// The errors of the handlers and of the hooks; the Error hook turns each into a problem.
var (
	errUnauthenticated = errors.New("admin: unauthenticated")
	// ErrNotFound, ErrConflict and ErrInvalidState are the answers of a handler that found no resource,
	// found one in the way, or found it in a state that does not allow the operation.
	ErrNotFound     = errors.New("admin: not found")
	ErrConflict     = errors.New("admin: conflict")
	ErrInvalidState = errors.New("admin: invalid state")
	// ErrIdentityMapped is an identity that is already mapped onto an account: one identity, one account.
	ErrIdentityMapped    = errors.New("admin: the identity is already mapped")
	errForbidden         = errors.New("admin: forbidden")
	errTenantState       = errors.New("admin: tenant not active")
	errOrganizationState = errors.New("admin: organization not active")
	// errOrganizationDeleting is a deletion of a tenant that cannot be cancelled: its organization is being deleted.
	errOrganizationDeleting = errors.New("admin: the organization is being deleted")
	// errUpgradePending is an operation that needs the upgrade to organizations to be complete (D-4).
	errUpgradePending = errors.New("admin: the upgrade to organizations is not complete")
	// errIssuerInUse is the deletion of an organization issuer whose identities tenant limit rules name.
	errIssuerInUse = errors.New("admin: tenants hold limit rules on identities of the issuer")

	// The errors of sprint 4.3.
	errEscalation      = errors.New("admin: escalation refused")
	errSupportDisabled = errors.New("admin: support actions are disabled")
	errRoleInUse       = errors.New("admin: the role is in use")

	// errCellPinned is the creation, on a pinned cell, of an organization, or of a tenant on a cell pinned to a tenant (sprint 8.3, 13.4).
	errCellPinned = errors.New("admin: this cell is pinned")

	// The errors of the hook for sessions (sprint 4.2, sections 5.3 and 5.7).
	errCSRF           = errors.New("admin: request rejected as forged")
	errSignInDisabled = errors.New("admin: sign-in is not available")
	errMustChange     = errors.New("admin: the password must be changed first")
)

// retryError is a problem that tells the caller when to come back (Retry-After, in whole seconds).
type retryError struct {
	code  adminapi.ProblemCode
	after time.Duration
}

func (e *retryError) Error() string { return "admin: " + string(e.code) }

// invalidError is an invalid_request with the members that are at fault.
type invalidError struct{ fields []adminapi.FieldError }

func (e *invalidError) Error() string { return "admin: invalid request" }

// stateError is an invalid_state with the members that explain it (sprint 5.3, section 5.4).
type stateError struct{ fields []adminapi.FieldError }

func (e *stateError) Error() string { return "admin: invalid state" }

// InvalidState is the error of a request the state of the resource refuses, with the field it concerns.
func InvalidState(field, message string) error {
	return &stateError{fields: []adminapi.FieldError{{Field: field, Message: message}}}
}

// Invalid is the error of a field the request got wrong.
func Invalid(field, message string) error {
	return &invalidError{fields: []adminapi.FieldError{{Field: field, Message: message}}}
}

// statusRecorder remembers the status of a response.
type statusRecorder struct {
	http.ResponseWriter
	status int
	state  *reqState
}

// flush copies the headers and cookies that a handler or the hook added (reqState.header) into the
// response, once, before the status line.
func (r *statusRecorder) flush() {
	if r.state == nil {
		return
	}
	for k, vs := range r.state.header {
		for _, v := range vs {
			r.Header().Add(k, v)
		}
	}
	r.state.header = nil
}

// warn marks every response to the bootstrap key (IAM-14).
func (r *statusRecorder) warn() {
	if r.state != nil && r.state.principal != nil && r.state.principal.Bootstrap {
		r.Header().Set("X-Pandokos-Warning", "bootstrap-key-active")
	}
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
		r.warn()
		r.flush()
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if st := r.state; st != nil && st.capture != nil && !st.captureOverflow {
		if st.capture.Len()+len(p) > maxStoredResponse {
			st.captureOverflow = true
		} else {
			st.capture.Write(p)
		}
	}
	if r.status == 0 {
		r.status = http.StatusOK
		r.warn()
		r.flush()
	}
	return r.ResponseWriter.Write(p)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// writeProblem writes the problem of a code. It is the only function that writes an error
// response of the administration API. successor is written with scope_retired alone.
func writeProblem(w http.ResponseWriter, requestID string, code adminapi.ProblemCode, fields []adminapi.FieldError, successor string) {
	spec, ok := problems[code]
	if !ok {
		code, spec = adminapi.ProblemCodeInternal, problems[adminapi.ProblemCodeInternal]
	}
	p := adminapi.Problem{
		Type: "urn:pandokos:problem:" + string(code), Title: spec.title, Status: spec.status, Code: code,
		Detail: spec.detail, RequestID: requestID, Errors: fields,
	}
	if code == adminapi.ProblemCodeScopeRetired {
		p.Successor = successor
	}
	b, err := json.Marshal(p)
	if err != nil {
		b = []byte(`{"code":"internal"}`)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	if code == adminapi.ProblemCodeUnauthenticated {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	w.WriteHeader(spec.status)
	_, _ = w.Write(append(b, '\n'))
}
