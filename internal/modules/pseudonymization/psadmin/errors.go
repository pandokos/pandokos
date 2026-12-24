package psadmin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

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

func unusable() *adminapi.RequestError {
	return refusal(http.StatusConflict, adminapi.ProblemCodePolicyUnusable)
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
	var re *psstore.RetiredError
	var we *psstore.WeakeningError
	switch {
	case errors.As(err, &we):
		fields := make([]adminapi.FieldError, len(we.Words))
		for i, w := range we.Words {
			fields[i] = adminapi.FieldError{Field: w, Message: "would protect less"}
		}
		return refusal(http.StatusForbidden, adminapi.ProblemCodeWeakeningRefused, fields...)
	case errors.Is(err, psstore.ErrPolicyInUse):
		return refusal(http.StatusConflict, adminapi.ProblemCodePolicyInUse)
	case errors.Is(err, psstore.ErrPolicyLimit):
		return refusal(http.StatusConflict, adminapi.ProblemCodePolicyLimitReached)
	case errors.Is(err, psstore.ErrPolicyUnusable):
		return unusable()
	case errors.Is(err, psstore.ErrContentTooLarge):
		return invalid("terms", "make the content larger than a policy can hold")
	case errors.Is(err, detect.ErrTooMuch):
		return invalid("texts", "are too long for the expressions of the policy, each of their readings counted")
	case errors.As(err, &de):
		return refusal(detectStatus[adminapi.ProblemCode(de.Code)], adminapi.ProblemCode(de.Code))
	case errors.As(err, &se) && se.Code == string(adminapi.ProblemCodeInvalidRequest):
		return invalid(se.Field, "is not accepted by the rules of a scope")
	case errors.As(err, &se) && se.Code == string(adminapi.ProblemCodeScopeLimitReached):
		return refusal(http.StatusConflict, adminapi.ProblemCodeScopeLimitReached)
	case errors.As(err, &re):
		return retired(re.Successor)
	case errors.Is(err, psstore.ErrTenantInactive):
		return refusedInactive()
	case errors.Is(err, psstore.ErrNotFound):
		return admin.ErrNotFound
	case errors.Is(err, psstore.ErrBusy), errors.Is(err, psstore.ErrChanged):
		return busy()
	case errors.Is(err, psstore.ErrUnavailable):
		return unavailable()
	case errors.Is(err, psstore.ErrGroupLimit):
		return refusal(http.StatusConflict, adminapi.ProblemCodeScopeLimitReached)
	case errors.Is(err, psstore.ErrTenantLimit):
		return refusal(http.StatusConflict, adminapi.ProblemCodeTenantScopeLimitReached)
	}
	return err
}
