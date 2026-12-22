package cbadmin_test

// A tenant of an upgraded installation may still have a custom role named connection-user (sprint 15.1,
// section 5.9): T-1698 and T-1699. Its holders receive its permissions beside those of the built-in role of the
// name, so the rule against escalation counts both.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/apitest"
)

// collidingRole writes, as an installation upgraded with it holds it, a custom role of the tenant named
// connection-user: the constraint, which is not validated, is set aside for the insert.
func (w *world) collidingRole(t *testing.T, state, permissions string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := w.api.Super(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var def string
	if err := tx.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'tenant_role_name_not_builtin'`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE pandokos.tenant_role DROP CONSTRAINT tenant_role_name_not_builtin`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO pandokos.tenant_role (tenant_id, name, description, permissions, state)
		VALUES ($1::uuid, 'connection-user', '', $2::text[], $3)`, w.tid, permissions, state); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE pandokos.tenant_role ADD CONSTRAINT tenant_role_name_not_builtin `+def); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// caller returns a key of a new service account that holds the roles and a custom role with the permissions.
func (w *world) caller(t *testing.T, roles []string, permissions ...string) *apitest.Caller {
	t.Helper()
	var sa struct {
		ID string `json:"id"`
	}
	role := w.api.CustomRole(t, w.tid, permissions...)
	r := w.do(t, "POST", "/v1/tenants/"+w.tid+"/service-accounts", obj{"name": apitest.UniqueName("caller"), "roles": append([]string{role}, roles...)})
	if r.Status != 201 {
		t.Fatalf("a caller: %d %s", r.Status, r.Body)
	}
	r.JSON(t, &sa)
	var key struct {
		Secret string `json:"secret"`
	}
	r = w.do(t, "POST", "/v1/tenants/"+w.tid+"/virtual-keys", obj{"service_account_id": sa.ID})
	if r.Status != 201 {
		t.Fatalf("a key: %d %s", r.Status, r.Body)
	}
	r.JSON(t, &key)
	return &apitest.Caller{API: w.api, Key: key.Secret, Name: "caller"}
}

// T-1698: while a custom role of the tenant has the name, active or not, the built-in role is not assigned, by
// anybody; the refusal says why. Another tenant sees no change, and once the custom role is gone it is assigned.
func TestBuiltinRoleShadowedByACustomRole(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"active", "inactive"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			other := worldOn(t, w.api)
			w.collidingRole(t, state, "{audit:read,role:write}")
			base := "/v1/tenants/" + w.tid + "/service-accounts"
			low := w.caller(t, nil, "service_account:write", "connection:use", "virtual_key:write")
			var existing struct {
				ID string `json:"id"`
			}
			r := w.do(t, "POST", base, obj{"name": "existing", "roles": []string{"read-only"}})
			if r.Status != 201 {
				t.Fatalf("a service account: %d %s", r.Status, r.Body)
			}
			r.JSON(t, &existing)
			give := obj{"roles": []string{"read-only", "connection-user"}}
			for what, r := range map[string]*apitest.Response{
				"a low caller":     low.Do(t, "POST", base, obj{"name": "grab", "roles": []string{"connection-user"}}, nil),
				"the owner":        w.do(t, "POST", base, obj{"name": "program", "roles": []string{"connection-user"}}),
				"an update":        w.do(t, "PATCH", base+"/"+existing.ID, give),
				"an update by low": low.Do(t, "PATCH", base+"/"+existing.ID, give, nil),
			} {
				refused(t, what, r, 400, "invalid_request")
				if !strings.Contains(strings.Join(fields(r), " "), "roles") || !strings.Contains(string(r.Body), "custom role") {
					t.Errorf("%s: the refusal does not name roles and the custom role: %s", what, r.Body)
				}
			}
			if r := other.do(t, "POST", "/v1/tenants/"+other.tid+"/service-accounts", obj{"name": "program", "roles": []string{"connection-user"}}); r.Status != 201 {
				t.Errorf("another tenant: %d %s", r.Status, r.Body)
			}
			if _, err := w.api.Super(t).Exec(t.Context(), `DELETE FROM pandokos.tenant_role WHERE tenant_id = $1::uuid AND name = 'connection-user'`, w.tid); err != nil {
				t.Fatal(err)
			}
			if r := w.do(t, "PATCH", base+"/"+existing.ID, give); r.Status != 200 {
				t.Errorf("after the custom role is gone: %d %s", r.Status, r.Body)
			}
		})
	}
}

// T-1699: what a holder of a colliding role holds is the union of the custom row and of the built-in role: who
// lacks either neither takes the role away nor issues a key for the account.
func TestHeldShadowedRoleCountsBoth(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	base := "/v1/tenants/" + w.tid + "/service-accounts"
	var sa struct {
		ID string `json:"id"`
	}
	r := w.do(t, "POST", base, obj{"name": "holder", "roles": []string{"read-only"}})
	if r.Status != 201 {
		t.Fatalf("a service account: %d %s", r.Status, r.Body)
	}
	r.JSON(t, &sa)
	w.collidingRole(t, "active", "{audit:read}")
	if _, err := w.api.Super(t).Exec(t.Context(), `INSERT INTO pandokos.role_assignment (tenant_id, service_account_id, role) VALUES ($1::uuid, $2::uuid, 'connection-user')`, w.tid, sa.ID); err != nil {
		t.Fatal(err)
	}
	// Both hold read-only, which the account keeps: a key for the account needs it too.
	readOnly := []string{"read-only"}
	noCustom := w.caller(t, readOnly, "service_account:write", "virtual_key:write", "connection:use")
	noBuiltin := w.caller(t, readOnly, "service_account:write", "virtual_key:write", "audit:read")
	for what, c := range map[string]*apitest.Caller{"without the permission of the custom role": noCustom, "without that of the built-in role": noBuiltin} {
		refused(t, "removal "+what, c.Do(t, "PATCH", base+"/"+sa.ID, obj{"roles": []string{"read-only"}}, nil), 403, "escalation_refused")
		refused(t, "a key "+what, c.Do(t, "POST", "/v1/tenants/"+w.tid+"/virtual-keys", obj{"service_account_id": sa.ID}, nil), 403, "escalation_refused")
	}
	if r := w.do(t, "PATCH", base+"/"+sa.ID, obj{"roles": []string{"read-only"}}); r.Status != 200 {
		t.Errorf("the owner removes the role: %d %s", r.Status, r.Body)
	}
}
