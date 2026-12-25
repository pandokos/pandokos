package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestOrganizationAdoption is T-1402: adoption is idempotent, a name that is taken gets the last eight
// characters of the tenant's identifier, and two calls at once create one organization per tenant.
func TestOrganizationAdoption(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	a, b, dup := e.d.SeedTenantBare(t, "adopt-a"), e.d.SeedTenantBare(t, "adopt-b"), e.d.SeedTenantBare(t, "adopt-dup")
	gone := e.d.SeedTenantBare(t, "adopt-gone")
	e.d.SuperExecReplica(t, "delete", `UPDATE pandokos.tenant SET state = 'deleted' WHERE id = $1::uuid`, gone.String())
	e.d.NewOrganizationNamed(t, "adopt-dup", 5) // an organization with the name of a tenant

	var wg sync.WaitGroup
	counts := make([]int32, 2)
	errs := make([]error, 2)
	for i, db := range []*store.DB{e.admin, e.worker} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.inPlatform(db, func(c context.Context, _ store.Tx, q *queries.Queries) error {
				var err error
				counts[i], err = q.AdoptTenants(c)
				return err
			})
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("adoption %d: %v", i, err)
		}
	}
	if counts[0]+counts[1] != 3 {
		t.Errorf("the two calls created %d and %d organizations, want 3 in all", counts[0], counts[1])
	}
	for _, tid := range []string{a.String(), b.String(), dup.String()} {
		var n int
		if err := super.QueryRow(ctx(t), `SELECT count(*) FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, tid).Scan(&n); err != nil || n != 1 {
			t.Errorf("tenant %s has %d links, %v, want 1", tid, n, err)
		}
	}
	var n int
	if err := super.QueryRow(ctx(t), `SELECT count(*) FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, gone.String()).Scan(&n); err != nil || n != 0 {
		t.Errorf("the deleted tenant has %d links, %v, want none", n, err)
	}
	var name string
	if err := super.QueryRow(ctx(t), `SELECT o.name FROM pandokos.organization o JOIN pandokos.organization_tenant l ON l.organization_id = o.id WHERE l.tenant_id = $1::uuid`, dup.String()).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if want := "adopt-dup-" + dup.String()[28:]; name != want {
		t.Errorf("the organization of the tenant with a taken name is %q, want %q", name, want)
	}
	if err := super.QueryRow(ctx(t), `SELECT o.name FROM pandokos.organization o JOIN pandokos.organization_tenant l ON l.organization_id = o.id WHERE l.tenant_id = $1::uuid`, a.String()).Scan(&name); err != nil || name != "adopt-a" {
		t.Errorf("the organization of the first tenant is %q, %v", name, err)
	}
	if err := super.QueryRow(ctx(t), `SELECT count(*) FROM pandokos.organization_audit_event WHERE action = 'organization.adopt' AND seq = 1`).Scan(&n); err != nil || n != 3 {
		t.Errorf("%d adoption rows at sequence 1, %v, want 3", n, err)
	}
	// Idempotent: a third call, and a call after a new tenant appears, creates only what is missing.
	for round, want := range []int32{0, 1, 0} {
		if round == 1 {
			e.d.SeedTenantBare(t, "adopt-late")
		}
		var got int32
		if err := e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			got, err = q.AdoptTenants(c)
			return err
		}); err != nil || got != want {
			t.Errorf("call %d: %d organizations, %v, want %d", round+3, got, err, want)
		}
	}
	var orgs, linked int
	if err := super.QueryRow(ctx(t), `SELECT (SELECT count(*) FROM pandokos.organization), (SELECT count(DISTINCT organization_id) FROM pandokos.organization_tenant)`).Scan(&orgs, &linked); err != nil {
		t.Fatal(err)
	}
	if orgs != 5 || linked != 4 { // the four tenants' own organizations and the one that was there
		t.Errorf("%d organizations and %d linked, want 5 and 4", orgs, linked)
	}
}

// TestOrganizationTenantLink is T-1409: the identifiers of a link never change, a link is never deleted or
// truncated, and a tenant never gets a second link.
func TestOrganizationTenantLink(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	orgA, orgB := dbtest.NewOrganization(t, e.d), dbtest.NewOrganization(t, e.d)
	a := e.d.SeedOrganizationTenant(t, orgA, "link-a")
	b := e.d.SeedOrganizationTenant(t, orgB, "link-b")
	owner := e.d.Connect(t, "owner")
	exec := func(sql string, args ...any) error {
		_, err := owner.Exec(ctx(t), sql, args...)
		return err
	}
	wantDBError(t, "another organization", exec(`UPDATE pandokos.organization_tenant SET organization_id = $1::uuid WHERE tenant_id = $2::uuid`, orgB.String(), a.String()), stateCheck, "organization_tenant_immutable")
	wantDBError(t, "another tenant", exec(`UPDATE pandokos.organization_tenant SET tenant_id = $1::uuid WHERE tenant_id = $2::uuid`, b.String(), a.String()), stateCheck, "organization_tenant_immutable")
	wantDBError(t, "delete", exec(`DELETE FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, a.String()), stateRestrict, "")
	if err := exec(`TRUNCATE pandokos.organization_tenant`); err == nil {
		t.Error("truncate accepted")
	}
	wantDBError(t, "a second link in the same organization", exec(`INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) VALUES ($1::uuid, $2::uuid)`, a.String(), orgA.String()), stateUnique, "organization_tenant_pkey")
	wantDBError(t, "a second link in another organization", exec(`INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) VALUES ($1::uuid, $2::uuid)`, a.String(), orgB.String()), stateUnique, "organization_tenant_pkey")
	if err := exec(`UPDATE pandokos.organization_tenant SET organization_suspended_at = now() WHERE tenant_id = $1::uuid`, a.String()); err != nil {
		t.Errorf("the one column that may change: %v", err)
	}
	// The runtime roles hold no write but the suspension mark, and only in the platform scope.
	err := e.inPlatform(e.admin, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		_, err := tx.Exec(c, `DELETE FROM pandokos.organization_tenant`)
		return err
	})
	wantDBError(t, "delete as the admin role", err, stateInsufficientPrivilege, "")
	err = e.inPlatform(e.admin, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		_, err := tx.Exec(c, `UPDATE pandokos.organization_tenant SET organization_id = $1::uuid`, orgB.String())
		return err
	})
	wantDBError(t, "the organization changed by the admin role", err, stateInsufficientPrivilege, "")
}

// TestOrganizationStates is T-1410: the transitions of an organization are the ones of organization.CanTransition,
// a deleted organization cannot change, a row is never deleted, a name is unique among the organizations that are
// not deleted (and free again after), and no runtime role updates the state.
func TestOrganizationStates(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	owner := e.d.Connect(t, "owner")
	exec := func(sql string, args ...any) error {
		_, err := owner.Exec(ctx(t), sql, args...)
		return err
	}
	path := map[organization.State][]organization.State{
		organization.StateActive:    nil,
		organization.StateSuspended: {organization.StateSuspended},
		organization.StateDeleting:  {organization.StateDeleting},
		organization.StateDeleted:   {organization.StateDeleting, organization.StateDeleted},
	}
	n := 0
	for _, from := range organization.States() {
		for _, to := range organization.States() {
			n++
			name := fmt.Sprintf("trans-%d", n)
			var id string
			if err := owner.QueryRow(ctx(t), `INSERT INTO pandokos.organization (name, max_tenants) VALUES ($1, 1) RETURNING id::text`, name).Scan(&id); err != nil {
				t.Fatal(err)
			}
			for _, step := range path[from] {
				if err := exec(`UPDATE pandokos.organization SET state = $1 WHERE id = $2::uuid`, string(step), id); err != nil {
					t.Fatalf("reach %s: %v", from, err)
				}
			}
			err := exec(`UPDATE pandokos.organization SET state = $1 WHERE id = $2::uuid`, string(to), id)
			switch ok := from == to && from != organization.StateDeleted || organization.CanTransition(from, to); {
			case ok && err != nil:
				t.Errorf("%s to %s refused: %v", from, to, err)
			case !ok && err == nil:
				t.Errorf("%s to %s accepted", from, to)
			case !ok:
				wantDBError(t, string(from)+" to "+string(to), err, stateCheck, "")
			}
		}
	}
	// A deleted organization keeps its row and cannot change; its name is free again.
	var id string
	if err := owner.QueryRow(ctx(t), `INSERT INTO pandokos.organization (name, max_tenants) VALUES ('reuse-me', 1) RETURNING id::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	wantDBError(t, "a second organization with the name", exec(`INSERT INTO pandokos.organization (name, max_tenants) VALUES ('reuse-me', 1)`), stateUnique, "organization_name_key")
	wantDBError(t, "delete", exec(`DELETE FROM pandokos.organization WHERE id = $1::uuid`, id), stateRestrict, "")
	wantDBError(t, "id changed", exec(`UPDATE pandokos.organization SET id = pandokos.uuid_v7() WHERE id = $1::uuid`, id), stateCheck, "")
	wantDBError(t, "created in another state", exec(`INSERT INTO pandokos.organization (name, max_tenants, state) VALUES ('born-suspended', 1, 'suspended')`), stateCheck, "")
	wantDBError(t, "a bad name", exec(`INSERT INTO pandokos.organization (name, max_tenants) VALUES ('Bad_Name', 1)`), stateCheck, "organization_name_format")
	wantDBError(t, "a bad currency", exec(`INSERT INTO pandokos.organization (name, max_tenants, billing_currency) VALUES ('bad-currency', 1, 'eur')`), stateCheck, "organization_billing_currency_format")
	wantDBError(t, "too many tenants", exec(`INSERT INTO pandokos.organization (name, max_tenants) VALUES ('too-many', 100001)`), stateCheck, "organization_max_tenants_range")
	for _, s := range []string{"deleting", "deleted"} {
		if err := exec(`UPDATE pandokos.organization SET state = $1 WHERE id = $2::uuid`, s, id); err != nil {
			t.Fatal(err)
		}
	}
	wantDBError(t, "a change of a deleted organization", exec(`UPDATE pandokos.organization SET display_name = 'x' WHERE id = $1::uuid`, id), stateCheck, "")
	if err := exec(`INSERT INTO pandokos.organization (name, max_tenants) VALUES ('reuse-me', 1)`); err != nil {
		t.Errorf("the name of a deleted organization is not free: %v", err)
	}
	// No runtime role updates the state, and the platform scope writes the rest.
	live := dbtest.NewOrganization(t, e.d)
	for _, role := range []*store.DB{e.admin} {
		err := e.inPlatform(role, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			_, err := tx.Exec(c, `UPDATE pandokos.organization SET state = 'suspended' WHERE id = $1::uuid`, live.String())
			return err
		})
		wantDBError(t, "state updated by the admin role", err, stateInsufficientPrivilege, "")
	}
	err := e.inPlatform(e.worker, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		_, err := tx.Exec(c, `UPDATE pandokos.organization SET display_name = 'x' WHERE id = $1::uuid`, live.String())
		return err
	})
	wantDBError(t, "a change by the worker role", err, stateInsufficientPrivilege, "")
	err = e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		o, err := q.UpdateOrganization(c, queries.UpdateOrganizationParams{ID: live.String(), SetDisplayName: true, DisplayName: "Live", SetMaxTenants: true, MaxTenants: 7})
		if err == nil && (o.DisplayName != "Live" || o.MaxTenants != 7 || o.State != "active") {
			t.Errorf("update: %+v", o)
		}
		return err
	})
	if err != nil {
		t.Errorf("a change by the admin role in the platform scope: %v", err)
	}
}

// TestOrganizationTenantFunctions is T-1411: an organization creates tenants up to its maximum, a deleted tenant
// frees a place, a tenant of another organization is refused as an unknown one in every function, a name used
// twice is a unique violation, and an update changes what it names.
func TestOrganizationTenantFunctions(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org := e.d.NewOrganizationNamed(t, "fn-org", 2)
	other := dbtest.NewOrganization(t, e.d)
	foreign := e.d.SeedOrganizationTenant(t, other, "fn-foreign")

	one := e.createTenant(org, "fn-one")
	two := e.createTenant(org, "fn-two")
	create := func(name string) error {
		return e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			_, err := q.CreateOrganizationTenant(c, queries.CreateOrganizationTenantParams{Name: name, TimeZone: "UTC"})
			return err
		})
	}
	wantDBError(t, "a third tenant", create("fn-three"), stateCheck, "organization_max_tenants")
	// A tenant that is not deleted counts; one that is deleted does not.
	e.d.CompleteDeletion(t, one)
	if err := create("fn-three"); err != nil {
		t.Errorf("a place freed by a deleted tenant: %v", err)
	}
	wantDBError(t, "a tenant over the maximum again", create("fn-four"), stateCheck, "organization_max_tenants")
	roomy := e.d.NewOrganizationNamed(t, "fn-roomy", 5)
	e.createTenant(roomy, "fn-taken")
	err := e.inOrg(e.admin, roomy, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.CreateOrganizationTenant(c, queries.CreateOrganizationTenantParams{Name: "fn-taken", TimeZone: "UTC"})
		return err
	})
	wantDBError(t, "a name already used", err, stateUnique, "")

	// Update: the name, the display name and the external reference.
	err = e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		if err := q.UpdateOrganizationTenant(c, queries.UpdateOrganizationTenantParams{Tenant: two.String(), Name: ptr("fn-two-renamed"), DisplayName: ptr("Two"), ExternalReference: ptr("crm-2")}); err != nil {
			return err
		}
		rows, err := q.ListOrganizationTenants(c, queries.ListOrganizationTenantsParams{Tenant: ptr(two.String()), PageSize: 10})
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return fmt.Errorf("list: %d rows", len(rows))
		}
		if r := rows[0]; r.Name != "fn-two-renamed" || r.DisplayName != "Two" || r.ExternalReference != "crm-2" || r.State != "active" || r.SuspendedBy != "" {
			t.Errorf("after the update: %+v", r)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// The tenant of another organization, and one that does not exist, are the same unknown tenant everywhere.
	missing := "0192f0f0-5555-7000-8000-0000000000aa"
	calls := map[string]func(c context.Context, q *queries.Queries, tid string) error{
		"update": func(c context.Context, q *queries.Queries, tid string) error {
			return q.UpdateOrganizationTenant(c, queries.UpdateOrganizationTenantParams{Tenant: tid, Name: ptr("nope")})
		},
		"set state": func(c context.Context, q *queries.Queries, tid string) error {
			_, err := q.SetOrganizationTenantState(c, queries.SetOrganizationTenantStateParams{Tenant: tid, ToState: "suspended"})
			return err
		},
		"request deletion": func(c context.Context, q *queries.Queries, tid string) error {
			_, err := q.RequestOrganizationTenantDeletion(c, queries.RequestOrganizationTenantDeletionParams{
				Tenant: tid, Reason: "r", ByType: "service_account", ByID: "i", ByName: "n", RequestID: "q", Grace: store.Interval(0)})
			return err
		},
		"cancel deletion": func(c context.Context, q *queries.Queries, tid string) error {
			_, err := q.CancelOrganizationTenantDeletion(c, tid)
			return err
		},
	}
	for name, call := range calls {
		for _, tid := range []string{foreign.String(), missing} {
			err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error { return call(c, q, tid) })
			wantDBError(t, name+" of "+tid, err, stateNoData, "organization_tenant_unknown")
		}
	}
	err = e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		rows, err := q.ListOrganizationTenants(c, queries.ListOrganizationTenantsParams{Tenant: ptr(foreign.String()), PageSize: 10})
		if err != nil || len(rows) != 0 {
			t.Errorf("listing the tenant of another organization: %d rows, %v, want none", len(rows), err)
		}
		all, err := q.ListOrganizationTenants(c, queries.ListOrganizationTenantsParams{PageSize: 10})
		for _, r := range all {
			if r.ID == foreign.String() {
				t.Errorf("the list holds the tenant of another organization")
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// What an organization that is not active cannot do.
	if err := e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.SetOrganizationState(c, queries.SetOrganizationStateParams{Organization: org.String(), ToState: "suspended"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wantDBError(t, "a tenant created by a suspended organization", create("fn-late"), statePrerequisite, "organization_active")
}

func ptr[T any](v T) *T { return &v }

// tenantState reads the state of a tenant as the superuser.
func tenantState(t *testing.T, conn *pgx.Conn, id string) (state string, changed, own *string) {
	t.Helper()
	var s string
	var c, o *string
	err := conn.QueryRow(ctx(t), `SELECT t.state, t.state_changed_at::text, l.organization_suspended_at::text FROM pandokos.tenant t
		LEFT JOIN pandokos.organization_tenant l ON l.tenant_id = t.id WHERE t.id = $1::uuid`, id).Scan(&s, &c, &o)
	if err != nil {
		t.Fatal(err)
	}
	return s, c, o
}

// TestOrganizationSuspensionBy is T-1412: a tenant that its organization suspended is reactivated by it; one
// that the platform suspended is refused with tenant_suspended_by_platform; the platform takes over a suspension
// of the organization (it clears the mark) and then the organization cannot reactivate.
func TestOrganizationSuspensionBy(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org := dbtest.NewOrganization(t, e.d)
	super := e.d.Super(t)
	byOrg, byPlatform, taken := e.createTenant(org, "by-org"), e.createTenant(org, "by-platform"), e.createTenant(org, "by-taken-over")
	setState := func(id fmt.Stringer, to string) (string, error) {
		var prev string
		err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			prev, err = q.SetOrganizationTenantState(c, queries.SetOrganizationTenantStateParams{Tenant: id.String(), ToState: to})
			return err
		})
		return prev, err
	}
	suspendedBy := func(id fmt.Stringer) string {
		var by string
		_ = e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			rows, err := q.ListOrganizationTenants(c, queries.ListOrganizationTenantsParams{Tenant: ptr(id.String()), PageSize: 1})
			if err == nil && len(rows) == 1 {
				by = rows[0].SuspendedBy
			}
			return err
		})
		return by
	}
	// The organization suspends and reactivates its own suspension.
	if prev, err := setState(byOrg, "suspended"); err != nil || prev != "active" {
		t.Fatalf("suspend: previous %q, %v", prev, err)
	}
	if got := suspendedBy(byOrg); got != "organization" {
		t.Errorf("suspended by %q, want organization", got)
	}
	if s, c, o := tenantState(t, super, byOrg.String()); s != "suspended" || c == nil || o == nil || *c != *o {
		t.Errorf("state %s, state_changed_at %v, organization_suspended_at %v: the two times must be equal", s, c, o)
	}
	if prev, err := setState(byOrg, "suspended"); err != nil || prev != "suspended" {
		t.Errorf("suspend again: previous %q, %v, want the state it had", prev, err)
	}
	if prev, err := setState(byOrg, "active"); err != nil || prev != "suspended" {
		t.Errorf("reactivate: previous %q, %v", prev, err)
	}
	if s, _, o := tenantState(t, super, byOrg.String()); s != "active" || o != nil {
		t.Errorf("after the reactivation: %s, mark %v", s, o)
	}
	// The platform suspends: the organization cannot take it back.
	if err := e.inPlatform(e.admin, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		_, err := tx.Exec(c, `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, byPlatform.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := suspendedBy(byPlatform); got != "platform" {
		t.Errorf("suspended by %q, want platform", got)
	}
	_, err := setState(byPlatform, "active")
	wantDBError(t, "reactivation of the platform's suspension", err, statePrerequisite, "tenant_suspended_by_platform")
	// The platform takes over a suspension of the organization.
	if _, err := setState(taken, "suspended"); err != nil {
		t.Fatal(err)
	}
	if err := e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		n, err := q.ClearOrganizationSuspension(c, taken.String())
		if err == nil && n != 1 {
			t.Errorf("ClearOrganizationSuspension changed %d rows, want 1", n)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := suspendedBy(taken); got != "platform" {
		t.Errorf("after the take-over: suspended by %q, want platform", got)
	}
	_, err = setState(taken, "active")
	wantDBError(t, "reactivation after the take-over", err, statePrerequisite, "tenant_suspended_by_platform")
	// The platform reactivates anything.
	if err := e.inPlatform(e.admin, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		_, err := tx.Exec(c, `UPDATE pandokos.tenant SET state = 'active' WHERE id = ANY($1::uuid[])`, []string{byPlatform.String(), taken.String()})
		return err
	}); err != nil {
		t.Errorf("the platform's reactivation: %v", err)
	}
	// A transition that does not exist.
	_, err = setState(byOrg, "deleted")
	wantDBError(t, "state deleted", err, statePrerequisite, "organization_tenant_state")
}

// TestOrganizationSuspensionStale is T-1413: a v0.4 instance changes the state of a tenant with a plain UPDATE
// and knows nothing of the column organization_suspended_at. When it suspends again a tenant that its organization
// had suspended and reactivated, or reactivates and suspends one, the suspension stops being the organization's:
// the two times differ and the organization cannot reactivate it.
func TestOrganizationSuspensionStale(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org := dbtest.NewOrganization(t, e.d)
	tid := e.createTenant(org, "stale")
	super := e.d.Super(t)
	suspend := func() {
		if _, err := super.Exec(ctx(t), `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, tid.String()); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.SetOrganizationTenantState(c, queries.SetOrganizationTenantStateParams{Tenant: tid.String(), ToState: "suspended"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// v0.4 reactivates and suspends it again: nothing of the organization's mark was cleared.
	if _, err := super.Exec(ctx(t), `UPDATE pandokos.tenant SET state = 'active' WHERE id = $1::uuid`, tid.String()); err != nil {
		t.Fatal(err)
	}
	suspend()
	s, c, o := tenantState(t, super, tid.String())
	if s != "suspended" || c == nil || o == nil || *c == *o {
		t.Fatalf("state %s, state_changed_at %v, mark %v: the times must differ", s, c, o)
	}
	err := e.inOrg(e.admin, org, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		rows, err := q.ListOrganizationTenants(ctx, queries.ListOrganizationTenantsParams{Tenant: ptr(tid.String()), PageSize: 1})
		if err == nil && (len(rows) != 1 || rows[0].SuspendedBy != "platform") {
			t.Errorf("rows %+v: the suspension must read as the platform's", rows)
		}
		_, err = q.SetOrganizationTenantState(ctx, queries.SetOrganizationTenantStateParams{Tenant: tid.String(), ToState: "active"})
		return err
	})
	wantDBError(t, "reactivation of a stale suspension", err, statePrerequisite, "tenant_suspended_by_platform")
}

// TestOrganizationSuspensionCascade is T-1414: suspending an organization suspends its active tenants and
// reactivating it restores exactly those; a tenant that was suspended before, and one with a deletion request,
// stay suspended; the organization writes nothing while it is suspended, and the function is idempotent.
func TestOrganizationSuspensionCascade(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org := dbtest.NewOrganization(t, e.d)
	other := dbtest.NewOrganization(t, e.d)
	super := e.d.Super(t)
	t1, t2 := e.createTenant(org, "casc-1"), e.createTenant(org, "casc-2")
	early, deleting := e.createTenant(org, "casc-early"), e.createTenant(org, "casc-deleting")
	foreign := e.createTenant(other, "casc-foreign")
	if err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		if _, err := q.SetOrganizationTenantState(c, queries.SetOrganizationTenantStateParams{Tenant: early.String(), ToState: "suspended"}); err != nil {
			return err
		}
		_, err := q.RequestOrganizationTenantDeletion(c, queries.RequestOrganizationTenantDeletionParams{
			Tenant: deleting.String(), Reason: "test", ByType: "service_account", ByID: "okey", ByName: "n", RequestID: "req", Grace: store.Interval(24 * 3600 * 1e9)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	state := func(id fmt.Stringer) string { s, _, _ := tenantState(t, super, id.String()); return s }
	if got := state(deleting); got != "suspended" {
		t.Fatalf("a tenant with a deletion request is %s, want suspended", got)
	}
	setOrg := func(to string) int32 {
		var n int32
		if err := e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			n, err = q.SetOrganizationState(c, queries.SetOrganizationStateParams{Organization: org.String(), ToState: to})
			return err
		}); err != nil {
			t.Fatalf("%s: %v", to, err)
		}
		return n
	}
	if n := setOrg("suspended"); n != 2 {
		t.Errorf("the suspension changed %d tenants, want 2", n)
	}
	for _, id := range []fmt.Stringer{t1, t2, early, deleting} {
		if got := state(id); got != "suspended" {
			t.Errorf("tenant %v is %s after the suspension of its organization", id, got)
		}
	}
	if got := state(foreign); got != "active" {
		t.Errorf("a tenant of another organization is %s, want active", got)
	}
	if n := setOrg("suspended"); n != 0 {
		t.Errorf("a second suspension changed %d tenants, want 0", n)
	}
	// Reads work, a write is refused by the organization's functions (the API maps it to organization_suspended).
	err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		if rows, err := q.ListOrganizationTenants(c, queries.ListOrganizationTenantsParams{PageSize: 10}); err != nil || len(rows) != 4 {
			t.Errorf("reading while suspended: %d rows, %v", len(rows), err)
		}
		_, err := q.SetOrganizationTenantState(c, queries.SetOrganizationTenantStateParams{Tenant: t1.String(), ToState: "active"})
		return err
	})
	wantDBError(t, "a write by a suspended organization", err, statePrerequisite, "organization_active")
	if n := setOrg("active"); n != 2 {
		t.Errorf("the reactivation changed %d tenants, want 2 (the two that its suspension suspended)", n)
	}
	for id, want := range map[fmt.Stringer]string{t1: "active", t2: "active", early: "suspended", deleting: "suspended"} {
		if got := state(id); got != want {
			t.Errorf("tenant %v is %s after the reactivation, want %s", id, got, want)
		}
	}
}

// TestOrganizationTenantCreateConcurrent is T-1411 under load: creations at once by one organization with room
// for two succeed twice and are refused organization_max_tenants otherwise, and none of them deadlocks (the
// function takes the lock of the organization row once, for update, before it counts).
func TestOrganizationTenantCreateConcurrent(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org := e.d.NewOrganizationNamed(t, "conc-org", 2)
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
				_, err := q.CreateOrganizationTenant(c, queries.CreateOrganizationTenantParams{Name: fmt.Sprintf("conc-%d", i), TimeZone: "UTC"})
				return err
			})
		}()
	}
	wg.Wait()
	ok := 0
	for i, err := range errs {
		if err == nil {
			ok++
			continue
		}
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.ConstraintName != "organization_max_tenants" {
			t.Errorf("creation %d: %v, want organization_max_tenants", i, err)
		}
	}
	if ok != 2 {
		t.Errorf("%d creations succeeded, want 2", ok)
	}
}

// TestOrganizationRowLockLetsTheAuditLogThrough is issue 199: while a transaction holds the row of an organization (the
// creation of a tenant, a change of its state, a rotation of its key), another writes the organization's audit log.
// The writer holds the head of the chain, which the first needs at its end: waiting for the first would deadlock.
// What has to run one at a time still waits.
func TestOrganizationRowLockLetsTheAuditLogThrough(t *testing.T) {
	t.Parallel()
	const lockNotAvailable = "55P03"
	create := func(name string) func(e *orgEnv, org organization.ID, then func(c context.Context, tx store.Tx) error) error {
		return func(e *orgEnv, org organization.ID, then func(c context.Context, tx store.Tx) error) error {
			return e.inOrg(e.admin, org, func(c context.Context, tx store.Tx, q *queries.Queries) error {
				if _, err := tx.Exec(c, `SET LOCAL lock_timeout = '1s'`); err != nil {
					return err
				}
				if _, err := q.CreateOrganizationTenant(c, queries.CreateOrganizationTenantParams{Name: name, TimeZone: "UTC"}); err != nil {
					return err
				}
				return then(c, tx)
			})
		}
	}
	for name, hold := range map[string]func(e *orgEnv, org organization.ID, then func(c context.Context, tx store.Tx) error) error{
		"the creation of a tenant": create("lock-first"),
		"a change of the state": func(e *orgEnv, org organization.ID, then func(c context.Context, tx store.Tx) error) error {
			return e.inPlatform(e.admin, func(c context.Context, tx store.Tx, q *queries.Queries) error {
				if _, err := q.SetOrganizationState(c, queries.SetOrganizationStateParams{Organization: org.String(), ToState: "suspended"}); err != nil {
					return err
				}
				return then(c, tx)
			})
		},
		"a rotation of the key": func(e *orgEnv, org organization.ID, then func(c context.Context, tx store.Tx) error) error {
			return e.inPlatform(e.admin, func(c context.Context, tx store.Tx, q *queries.Queries) error {
				if _, err := q.LockOrganization(c, org.String()); err != nil {
					return err
				}
				return then(c, tx)
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newOrgEnv(t)
			org := dbtest.NewOrganization(t, e.d)
			nothing := func(context.Context, store.Tx) error { return nil }
			if err := hold(e, org, func(context.Context, store.Tx) error {
				err := e.inOrg(e.admin, org, func(c context.Context, tx store.Tx, q *queries.Queries) error {
					if _, err := tx.Exec(c, `SET LOCAL lock_timeout = '1s'`); err != nil {
						return err
					}
					return q.InsertOrganizationAuditEvent(c, queries.InsertOrganizationAuditEventParams{
						OrganizationID: org.String(), ActorType: "service_account", ActorName: "test", KeyID: "o", Action: "test.lock",
						ResourceType: "organization", ResourceID: org.String(), Outcome: "success", Detail: "{}"})
				})
				if err != nil {
					t.Errorf("an audit row while the organization is held: %v", err)
				}
				wantDBError(t, "the creation of a tenant while the organization is held", create("lock-second")(e, org, nothing), lockNotAvailable, "")
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestOrganizationCancelsDeletionOfItsUsers is issue 198: the deletion that a user of the organization requested is the
// organization's, and one that a user of the platform requested is not, though both are recorded as a user; neither is
// that of a user of another organization, or of one that became a user of the organization after the request.
func TestOrganizationCancelsDeletionOfItsUsers(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org, other := dbtest.NewOrganization(t, e.d), dbtest.NewOrganization(t, e.d)
	own, foreign, late := e.d.SeedOrganizationUser(t, org, "own.user"), e.d.SeedOrganizationUser(t, other, "other.user"), e.d.SeedOrganizationUser(t, org, "late.user")
	platform := e.d.PlatformUser(t, "platform.user", []string{"platform-admin"})
	e.d.SuperExecReplica(t, "a user made later", `UPDATE pandokos.organization_user SET created_at = now() + interval '1 hour' WHERE user_id = $1::uuid`, late.ID)
	for name, c := range map[string]struct {
		by        string
		cancelled bool
	}{"own": {own.ID, true}, "foreign": {foreign.ID, false}, "late": {late.ID, false}, "platform": {platform.ID, false}} {
		id := e.createTenant(org, "cancel-"+name)
		if err := e.inPlatform(e.admin, func(c2 context.Context, _ store.Tx, q *queries.Queries) error {
			if _, err := q.SetTenantState(c2, queries.SetTenantStateParams{ID: id.String(), State: "suspended"}); err != nil {
				return err
			}
			_, err := q.InsertTenantDeletion(c2, queries.InsertTenantDeletionParams{TenantID: id.String(), Reason: "r",
				RequestedByType: "user", RequestedByID: c.by, RequestedByName: "n", RequestID: "q", Grace: store.Interval(24 * time.Hour)})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var done bool
		err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			done, err = q.CancelOrganizationTenantDeletion(c, id.String())
			return err
		})
		if c.cancelled {
			if err != nil || !done {
				t.Errorf("%s: cancelled %v, %v", name, done, err)
			}
			continue
		}
		wantDBError(t, name, err, statePrerequisite, "tenant_suspended_by_platform")
		if n := e.d.Count(t, "SELECT count(*)::int FROM pandokos.tenant_deletion WHERE tenant_id = '"+id.String()+"'"); n != 1 {
			t.Errorf("%s: the request was removed: %d rows", name, n)
		}
	}
}

// TestOrganizationCancelPlatformDeletion: an organization cancels the deletion it requested, never one that the
// platform requested.
func TestOrganizationCancelPlatformDeletion(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org := dbtest.NewOrganization(t, e.d)
	own, platform := e.createTenant(org, "cancel-own"), e.createTenant(org, "cancel-platform")
	if err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.RequestOrganizationTenantDeletion(c, queries.RequestOrganizationTenantDeletionParams{
			Tenant: own.String(), Reason: "r", ByType: "service_account", ByID: "i", ByName: "n", RequestID: "q", Grace: store.Interval(24 * time.Hour)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		if _, err := q.SetTenantState(c, queries.SetTenantStateParams{ID: platform.String(), State: "suspended"}); err != nil {
			return err
		}
		_, err := q.InsertTenantDeletion(c, queries.InsertTenantDeletionParams{TenantID: platform.String(), Reason: "r",
			RequestedByType: "platform", RequestedByID: "p", RequestedByName: "p", RequestID: "q", Grace: store.Interval(24 * time.Hour)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	cancel := func(id tenant.ID) (bool, error) {
		var done bool
		err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			done, err = q.CancelOrganizationTenantDeletion(c, id.String())
			return err
		})
		return done, err
	}
	_, err := cancel(platform)
	wantDBError(t, "the cancel of the platform's deletion", err, statePrerequisite, "tenant_suspended_by_platform")
	if n := e.d.Count(t, "SELECT count(*)::int FROM pandokos.tenant_deletion WHERE tenant_id = '"+platform.String()+"'"); n != 1 {
		t.Errorf("the platform's request was removed: %d rows", n)
	}
	if done, err := cancel(own); err != nil || !done {
		t.Errorf("the cancel of its own request: %v, %v", done, err)
	}
}

// TestBindOrganizationTenantOnce: the tenant of a transaction in the organization scope is bound once.
func TestBindOrganizationTenantOnce(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org := dbtest.NewOrganization(t, e.d)
	a, b := e.d.SeedOrganizationTenant(t, org, "bind-a"), e.d.SeedOrganizationTenant(t, org, "bind-b")
	err := e.inOrg(e.admin, org, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		if err := store.BindOrganizationTenant(c, tx, a); err != nil {
			return fmt.Errorf("the first bind: %w", err)
		}
		return store.BindOrganizationTenant(c, tx, b)
	})
	if !errors.Is(err, store.ErrTenantAlreadyBound) {
		t.Errorf("a second bind: %v, want ErrTenantAlreadyBound", err)
	}
}

// TestBindOrganizationTenantForeign: a tenant of another organization is refused and the transaction is left
// without a tenant, so that a later bind of its own tenant still works.
func TestBindOrganizationTenantForeign(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org, other := dbtest.NewOrganization(t, e.d), dbtest.NewOrganization(t, e.d)
	own, foreign := e.d.SeedOrganizationTenant(t, org, "bind-own"), e.d.SeedOrganizationTenant(t, other, "bind-foreign")
	err := e.inOrg(e.admin, org, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		if err := store.BindOrganizationTenant(c, tx, foreign); !errors.Is(err, store.ErrNotInOrganization) {
			return fmt.Errorf("the bind of a foreign tenant: %w, want ErrNotInOrganization", err)
		}
		return store.BindOrganizationTenant(c, tx, own)
	})
	if err != nil {
		t.Error(err)
	}
}

// TestOrganizationOnPinnedCell is the store's half of T-1459: on a cell pinned to a tenant WithOrganization serves
// the organization of that tenant and refuses any other with ErrTenantNotPinned, before a statement is sent; an
// organization of a tenant that is not linked is refused too (a pinned tenant without organization has none to serve).
func TestOrganizationOnPinnedCell(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	mine, other := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	pinned := d.SeedOrganizationTenant(t, mine, "pin-mine")
	var refusals []string
	db := openPinned(t, d, store.RoleAdmin, tenant.PinTo(pinned), func(g string) { refusals = append(refusals, g) })
	run := func(org organization.ID) (called bool, err error) {
		err = db.WithOrganization(ctx(t), org, func(context.Context, store.Tx) error { called = true; return nil })
		return called, err
	}
	if called, err := run(mine); err != nil || !called {
		t.Errorf("the organization of the pinned tenant: called %v, %v", called, err)
	}
	if called, err := run(other); !errors.Is(err, store.ErrTenantNotPinned) || called {
		t.Errorf("another organization: called %v, %v", called, err)
	}
	if len(refusals) != 1 || refusals[0] != "store" {
		t.Errorf("OnPinRefusal calls: %v, want one with the guard store", refusals)
	}
	loose := openPinned(t, d, store.RoleAdmin, tenant.PinTo(d.SeedTenantBare(t, "pin-unlinked")), nil)
	if err := loose.WithOrganization(ctx(t), mine, func(context.Context, store.Tx) error { return nil }); !errors.Is(err, store.ErrTenantNotPinned) {
		t.Errorf("a pinned tenant without organization: %v", err)
	}
}
