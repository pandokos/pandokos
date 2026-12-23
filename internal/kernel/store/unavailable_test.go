package store

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// TestIsDeadlock is that only the state of a deadlock is one, wrapped or not.
func TestIsDeadlock(t *testing.T) {
	t.Parallel()
	if !IsDeadlock(fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "40P01"})) {
		t.Error("40P01 is a deadlock")
	}
	if IsDeadlock(nil) || IsDeadlock(errors.New("plain")) || IsDeadlock(&pgconn.PgError{Code: "40001"}) {
		t.Error("another error is read as a deadlock")
	}
}

// TestIsUnavailableNamedRefusal is that a function's refusal with SQLSTATE 55000 and a constraint name (the
// functions of an organization) is not a database that is out of reach.
func TestIsUnavailableNamedRefusal(t *testing.T) {
	t.Parallel()
	if !IsUnavailable(&pgconn.PgError{Code: "55000"}) {
		t.Error("55000 without a constraint is the database not accepting connections")
	}
	if IsUnavailable(&pgconn.PgError{Code: "55000", ConstraintName: "organization_state"}) {
		t.Error("a named refusal is not unavailability")
	}
}
