package store

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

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
