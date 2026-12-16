package migrations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

func gctx(t testing.TB) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return c
}

// world is a migrated database with two organizations: org holds the tenants a and b, other holds the tenant c.
type world struct {
	t                      *testing.T
	d                      *dbtest.Database
	gateway, admin, worker *store.DB
	org, other             organization.ID
	a, b, c                tenant.ID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := dbtest.NewMigrated(t)
	w := &world{t: t, d: d, gateway: d.Open(t, store.RoleGateway), admin: d.Open(t, store.RoleAdmin), worker: d.Open(t, store.RoleWorker)}
	w.org, w.other = dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	d.SeedOrganizationKEK(t, w.org)
	d.SeedOrganizationKEK(t, w.other)
	w.a = d.SeedOrganizationTenant(t, w.org, "gov-a")
	w.b = d.SeedOrganizationTenant(t, w.org, "gov-b")
	w.c = d.SeedOrganizationTenant(t, w.other, "gov-c")
	return w
}

// each run of the helpers below is one transaction in the scope the name says, on the pool of the role.
func (w *world) inTenant(db *store.DB, id tenant.ID, fn func(c context.Context, tx store.Tx) error) error {
	w.t.Helper()
	return db.WithTenant(gctx(w.t), id, fn)
}

func (w *world) inOrg(org organization.ID, fn func(c context.Context, tx store.Tx) error) error {
	w.t.Helper()
	return w.admin.WithOrganization(gctx(w.t), org, fn)
}

func (w *world) inPlatform(db *store.DB, fn func(c context.Context, tx store.Tx) error) error {
	w.t.Helper()
	return db.Platform(gctx(w.t), fn)
}

func (w *world) inNoScope(db *store.DB, fn func(c context.Context, tx store.Tx) error) error {
	w.t.Helper()
	return db.Unscoped(gctx(w.t), fn)
}

// count runs a count in the session fn opens.
func count(t testing.TB, tx store.Tx, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(gctx(t), sql, args...).Scan(&n); err != nil {
		t.Errorf("%v\n%s", err, sql)
		return -1
	}
	return n
}

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func constraint(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.ConstraintName
	}
	return ""
}

// wantState fails unless err is a database error with the SQLSTATE and, when constraint is not empty, the constraint.
func wantState(t testing.TB, what string, err error, code, name string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: no error, want %s %s", what, code, name)
		return
	}
	if got := sqlState(err); got != code || (name != "" && constraint(err) != name) {
		t.Errorf("%s: %v (state %q, constraint %q), want %s %s", what, err, got, constraint(err), code, name)
	}
}
