package recognizer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"syscall"
)

// The errors of a call, compared with errors.Is.
var (
	ErrTooLarge        = errors.New("recognizer: the request is too large")
	ErrTimeout         = errors.New("recognizer: timeout")
	ErrUnavailable     = errors.New("recognizer: unavailable")
	ErrOverloaded      = errors.New("recognizer: overloaded")
	ErrBlocked         = errors.New("recognizer: the address is refused")
	ErrInvalidResponse = errors.New("recognizer: invalid answer")
	ErrContract        = errors.New("recognizer: another major version of the contract")
	ErrModel           = errors.New("recognizer: not the pinned model")
	ErrRefused         = errors.New("recognizer: the question is refused")
	// ErrDigest is an ErrModel of version 2: the digest of the recognizer is not the pinned one.
	ErrDigest = fmt.Errorf("%w: another digest", ErrModel)
)

// outcomes are the words of the errors, for metrics and logs.
var outcomes = []struct {
	err  error
	word string
}{
	{ErrTooLarge, "too_large"},
	{ErrTimeout, "timeout"},
	{ErrUnavailable, "unavailable"},
	{ErrOverloaded, "overloaded"},
	{ErrBlocked, "blocked"},
	{ErrInvalidResponse, "invalid_response"},
	{ErrContract, "contract_mismatch"},
	{ErrDigest, "digest_mismatch"}, // before ErrModel, which it also is
	{ErrModel, "model_mismatch"},
	{ErrRefused, "refused"},
}

// Outcome is the word for the result of a call, as metrics and logs write it.
func Outcome(err error) string {
	if err == nil {
		return "ok"
	}
	for _, o := range outcomes {
		if errors.Is(err, o.err) {
			return o.word
		}
	}
	return "unavailable"
}

// Error is a failed call: one of the errors above, with the HTTP status (0 without an answer) and, for a failure
// of the network, its class. It holds nothing of a request or of an answer body.
type Error struct {
	Err    error
	Status int
	Class  string

	refused bool // an answer 400 with a code that says the question was not accepted
}

// refusals are those codes.
var refusals = map[string]bool{
	"unknown_kind": true, "unknown_language": true, "unknown_country": true, "country_required": true,
	"similar_unavailable": true, "invalid_request": true,
}

func (e *Error) Error() string {
	s := e.Err.Error()
	if e.Status != 0 {
		s += ", status " + strconv.Itoa(e.Status)
	}
	if e.Class != "" {
		s += ", " + e.Class
	}
	return s
}

// Unwrap returns the error of the list above.
func (e *Error) Unwrap() error { return e.Err }

// blockedRefusal is what a refusal of the egress guard offers.
type blockedRefusal interface{ BlockedReason() string }

// networkError is the error of a request or of the reading of its answer. The error of the network itself is
// dropped, never wrapped: it can quote what was received.
func networkError(ctx context.Context, err error, status int) *Error {
	var blocked blockedRefusal
	switch {
	case errors.As(err, &blocked):
		return &Error{Err: ErrBlocked, Status: status}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &Error{Err: ErrTimeout, Status: status}
	case ctx.Err() != nil:
		return &Error{Err: ErrTimeout, Status: status, Class: "cancelled"}
	}
	return &Error{Err: ErrUnavailable, Status: status, Class: class(err)}
}

// class is a word of a closed list for a failure of the network.
func class(err error) string {
	var dns *net.DNSError
	var certificate *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var alert tls.AlertError
	var timeout net.Error
	switch {
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &certificate), errors.As(err, &record), errors.As(err, &alert):
		return "tls"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "reset"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "closed"
	case errors.As(err, &timeout) && timeout.Timeout():
		return "timeout"
	}
	return "other"
}
