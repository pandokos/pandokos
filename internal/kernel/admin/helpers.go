package admin

import (
	"errors"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
)

// This file holds the small pure helpers of the kit (kit.go): exported because the handlers of a module
// use them too.

// IsNoRowsErr says whether err is the absence of a row.
func IsNoRowsErr(err error) bool { return errors.Is(err, store.ErrNoRows) }

// FmtTime formats a time in UTC as RFC 3339; a nil time is nil.
func FmtTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

// Change is the {from, to} pair of an audit detail.
func Change(from, to any) map[string]any { return map[string]any{"from": from, "to": to} }

// SameStrings says whether two lists hold the same strings in the same order.
func SameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// SameTime says whether two optional times are both absent or equal.
func SameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// LimitOf returns the page size and the number of rows to ask for.
func LimitOf(n int) (limit int, ask int32) {
	if n < 1 {
		n = 50
	}
	return n, int32(n + 1) //nolint:gosec // limit is at most 200 by the API document
}

// NilIfEmpty is the nullable identifier column a resolved identifier is passed as: no value is NULL.
func NilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// UTCPtr returns the time in UTC, nil when absent.
func UTCPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// NonNil returns s, or an empty list for nil: a list member that is never null.
func NonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// FieldsError turns the field errors that are set into one invalid_request, nil when none is.
func FieldsError(fs ...*adminapi.FieldError) error {
	var out []adminapi.FieldError
	for _, f := range fs {
		if f != nil {
			out = append(out, *f)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return &invalidError{fields: out}
}

// InvalidFields is an invalid_request with the members that are at fault.
func InvalidFields(errs []adminapi.FieldError) error {
	return &invalidError{fields: errs}
}
