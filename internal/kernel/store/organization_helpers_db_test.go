package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// orgEnv is a migrated database with the admin and the worker pools, for the tests of organizations.
type orgEnv struct {
	t      *testing.T
	d      *dbtest.Database
	admin  *store.DB
	worker *store.DB
}

func newOrgEnv(t *testing.T) *orgEnv {
	t.Helper()
	d := dbtest.NewMigrated(t)
	return &orgEnv{t: t, d: d, admin: d.Open(t, store.RoleAdmin), worker: d.Open(t, store.RoleWorker)}
}

// inOrg runs fn in the organization scope of org.
func (e *orgEnv) inOrg(db *store.DB, org organization.ID, fn func(c context.Context, tx store.Tx, q *queries.Queries) error) error {
	e.t.Helper()
	return db.WithOrganization(ctx(e.t), org, func(c context.Context, tx store.Tx) error { return fn(c, tx, queries.New(tx)) })
}

// inPlatform runs fn in the platform scope.
func (e *orgEnv) inPlatform(db *store.DB, fn func(c context.Context, tx store.Tx, q *queries.Queries) error) error {
	e.t.Helper()
	return db.Platform(ctx(e.t), func(c context.Context, tx store.Tx) error { return fn(c, tx, queries.New(tx)) })
}

// createTenant makes an active tenant of the organization through the functions of the organization, as the
// administration API does.
func (e *orgEnv) createTenant(org organization.ID, name string) tenant.ID {
	e.t.Helper()
	var id string
	err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		if id, err = q.CreateOrganizationTenant(c, queries.CreateOrganizationTenantParams{Name: name, TimeZone: "UTC"}); err != nil {
			return err
		}
		_, err = q.SetOrganizationTenantState(c, queries.SetOrganizationTenantStateParams{Tenant: id, ToState: "active"})
		return err
	})
	if err != nil {
		e.t.Fatalf("create tenant %s: %v", name, err)
	}
	tid, err := tenant.ParseID(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return tid
}

// pgErr returns the database error inside err, or nil.
func pgErr(err error) *pgconn.PgError {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe
	}
	return nil
}

// wantDBError fails unless err is a database error with the SQLSTATE and, when constraint is not empty, the
// constraint name.
func wantDBError(t *testing.T, what string, err error, code, constraint string) {
	t.Helper()
	pe := pgErr(err)
	switch {
	case pe == nil:
		t.Errorf("%s: %v, want SQLSTATE %s %s", what, err, code, constraint)
	case pe.Code != code || (constraint != "" && pe.ConstraintName != constraint):
		t.Errorf("%s: SQLSTATE %s constraint %q (%s), want %s %q", what, pe.Code, pe.ConstraintName, pe.Message, code, constraint)
	}
}

// SQLSTATEs the tests of organizations compare with.
const (
	stateInsufficientPrivilege = "42501"
	stateUnique                = "23505"
	stateCheck                 = "23514"
	stateRestrict              = "23001"
	stateNoData                = "P0002"
	statePrerequisite          = "55000"
)
