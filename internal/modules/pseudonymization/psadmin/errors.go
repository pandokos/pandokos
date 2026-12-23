package psadmin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// The refusals of the storage.
var (
	// ErrNotFound is a scope that does not exist.
	ErrNotFound = errors.New("psadmin: no such scope")
	// ErrBusy is a lock that was not obtained, or a read or a set of locks repeated too often.
	ErrBusy = errors.New("psadmin: the scope is busy")
	// ErrChanged is a scope that changed under a call, which is to be computed again from the read.
	ErrChanged = errors.New("psadmin: the scope changed")
	// ErrTenantLimit is a tenant that has all the scopes it may have.
	ErrTenantLimit = errors.New("psadmin: too many scopes")
)

// RetiredError is a change of a retired scope. Successor is the name of the scope to use instead.
type RetiredError struct{ Successor string }

func (*RetiredError) Error() string { return "psadmin: the scope is retired" }

// RepeatedError is a write that a unique constraint refused.
type RepeatedError struct{ Constraint string }

func (*RepeatedError) Error() string { return "psadmin: a unique constraint refused a write" }

// UnreadableError is a stored value that does not open: Cause is "authentication" or "binding".
type UnreadableError struct{ Cause string }

func (*UnreadableError) Error() string { return "psadmin: a stored value does not open" }

func refusal(status int, code adminapi.ProblemCode, fields ...adminapi.FieldError) *adminapi.RequestError {
	return &adminapi.RequestError{Status: status, Code: code, Fields: fields}
}

func invalid(field, message string) *adminapi.RequestError {
	return refusal(http.StatusBadRequest, adminapi.ProblemCodeInvalidRequest, adminapi.FieldError{Field: field, Message: message})
}

func invalidState(field, message string) *adminapi.RequestError {
	return refusal(http.StatusConflict, adminapi.ProblemCodeInvalidState, adminapi.FieldError{Field: field, Message: message})
}

func busy() *adminapi.RequestError {
	return refusal(http.StatusServiceUnavailable, adminapi.ProblemCodeScopeBusy)
}

func unavailable() *adminapi.RequestError {
	return refusal(http.StatusServiceUnavailable, adminapi.ProblemCodeUnavailable)
}

func retired(successor string) *adminapi.RequestError {
	r := refusal(http.StatusConflict, adminapi.ProblemCodeScopeRetired)
	r.Successor = successor
	return r
}

func textField(i int) string { return "texts[" + strconv.Itoa(i) + "]" }

var detectStatus = map[adminapi.ProblemCode]int{
	adminapi.ProblemCodeRecognizerNotConfigured: http.StatusConflict,
	adminapi.ProblemCodeRecognizerUnavailable:   http.StatusServiceUnavailable,
	adminapi.ProblemCodeRecognizerTimeout:       http.StatusGatewayTimeout,
	adminapi.ProblemCodeRecognizerTooLarge:      http.StatusRequestEntityTooLarge,
}

// problemOf turns an error of the rules or of the storage into the answer of the API. An error it does not know
// stays as it is.
func problemOf(err error) error {
	var de *detect.Error
	var se *scope.Error
	var re *RetiredError
	switch {
	case errors.As(err, &de):
		return refusal(detectStatus[adminapi.ProblemCode(de.Code)], adminapi.ProblemCode(de.Code))
	case errors.As(err, &se) && se.Code == string(adminapi.ProblemCodeInvalidRequest):
		return invalid(se.Field, "is not accepted by the rules of a scope")
	case errors.As(err, &se) && se.Code == string(adminapi.ProblemCodeScopeLimitReached):
		return refusal(http.StatusConflict, adminapi.ProblemCodeScopeLimitReached)
	case errors.As(err, &re):
		return retired(re.Successor)
	case errors.Is(err, ErrNotFound):
		return admin.ErrNotFound
	case errors.Is(err, ErrBusy), errors.Is(err, ErrChanged):
		return busy()
	case errors.Is(err, ErrTenantLimit):
		return refusal(http.StatusConflict, adminapi.ProblemCodeTenantScopeLimitReached)
	}
	return err
}
