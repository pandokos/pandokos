package cbadmin_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
)

// T-1671: access names resolve to service accounts of the tenant; an unknown name and all with names are refused;
// duplicates are one; deleting an account removes it from the list; another tenant's account is unknown.
func TestAccess(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	other := worldOn(t, w.api)
	w.serviceAccount(t, "agent-b")
	idA := w.serviceAccount(t, "agent-a")
	other.serviceAccount(t, "stranger")
	c := w.create(t, body("crm", obj{"access": obj{"all": false, "service_accounts": []string{"agent-b", "agent-a"}}}))
	if !slices.Equal(c.Access.ServiceAccounts, []string{"agent-a", "agent-b"}) || c.Access.All {
		t.Errorf("access: %+v", c.Access)
	}
	before := w.api.SnapshotTenant(t, w.tid)
	for what, access := range map[string]obj{
		"an unknown name":          {"all": false, "service_accounts": []string{"agent-a", "nobody-here"}},
		"another tenant's account": {"all": false, "service_accounts": []string{"stranger"}},
		"all with names":           {"all": true, "service_accounts": []string{"agent-a"}},
	} {
		for op, r := range map[string]*apitest.Response{
			"create": w.do(t, "POST", w.path(), body("x", obj{"access": access})),
			"update": w.do(t, "PATCH", w.path("crm"), obj{"access": access}),
		} {
			refused(t, op+" with "+what, r, 400, "invalid_request")
			if !strings.Contains(strings.Join(fields(r), " "), "access") {
				t.Errorf("%s with %s: the fields are %v", op, what, fields(r))
			}
		}
	}
	if w.api.SnapshotTenant(t, w.tid) != before {
		t.Error("a refused access list wrote something")
	}
	// Duplicates are one, or refused as the schema says (unique items): never stored twice.
	r := w.do(t, "PATCH", w.path("crm"), obj{"access": obj{"all": false, "service_accounts": []string{"agent-a", "agent-a"}}})
	if r.Status == 200 {
		if got := ok(t, r, 200); !slices.Equal(got.Access.ServiceAccounts, []string{"agent-a"}) {
			t.Errorf("duplicates: %v", got.Access.ServiceAccounts)
		}
	} else {
		refused(t, "duplicates", r, 400, "invalid_request")
	}
	w.patch(t, "crm", obj{"access": obj{"all": false, "service_accounts": []string{"agent-a", "agent-b"}}})
	// The API disables a service account and has no operation that deletes one: the row is deleted as the erasure
	// of a history or of a tenant does it.
	if _, err := w.api.Super(t).Exec(t.Context(), `DELETE FROM pandokos.service_account WHERE id = $1::uuid`, idA); err != nil {
		t.Fatalf("delete the account: %v", err)
	}
	if got := w.get(t, "crm"); !slices.Equal(got.Access.ServiceAccounts, []string{"agent-b"}) {
		t.Errorf("after the deletion of an account: %v", got.Access.ServiceAccounts)
	}
}

// T-1672: a credential-manager keeps connections and credentials and cannot admit anybody: any access other than
// nobody is escalation_refused, with nothing written and no audit row; an administrator may. The same holds for
// giving an account the role connection-user.
func TestAccessIsAGrant(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serviceAccount(t, "agent")
	manager := w.api.AsRole(t, w.tid, "credential-manager")
	admin := w.api.AsRole(t, w.tid, "tenant-admin")
	nobody := obj{"all": false, "service_accounts": []string{}}
	ok(t, manager.Do(t, "POST", w.path(), body("crm", obj{"access": nobody}), nil), 201)
	ok(t, manager.Do(t, "PATCH", w.path("crm"), obj{"description": "kept", "access": nobody}, nil), 200)
	before, n := w.api.SnapshotTenant(t, w.tid), len(w.audit(t))
	for what, access := range map[string]obj{"all": {"all": true, "service_accounts": []string{}}, "one": {"all": false, "service_accounts": []string{"agent"}}} {
		refused(t, "create with "+what, manager.Do(t, "POST", w.path(), body("x", obj{"access": access}), nil), 403, "escalation_refused")
		refused(t, "update with "+what, manager.Do(t, "PATCH", w.path("crm"), obj{"description": "not this", "access": access}, nil), 403, "escalation_refused")
	}
	if rows := w.audit(t); len(rows) != n {
		t.Errorf("a refused grant wrote %v", actions(rows[n:]))
	}
	if after := w.api.SnapshotTenant(t, w.tid); strings.Contains(after, "not this") || after == "" || len(before) == 0 || w.get(t, "crm").Access.All {
		t.Error("a refused grant wrote something")
	}
	if got := ok(t, admin.Do(t, "PATCH", w.path("crm"), obj{"access": obj{"all": false, "service_accounts": []string{"agent"}}}, nil), 200); len(got.Access.ServiceAccounts) != 1 {
		t.Errorf("an administrator: %+v", got.Access)
	}

	// A credential-manager that may also write service accounts cannot give the role of use.
	writer := w.api.CustomRole(t, w.tid, "service_account:write")
	var sa struct {
		ID string `json:"id"`
	}
	r := w.do(t, "POST", "/v1/tenants/"+w.tid+"/service-accounts", obj{"name": "manager-writer", "roles": []string{"credential-manager", writer}})
	if r.Status != 201 {
		t.Fatalf("a service account: %d %s", r.Status, r.Body)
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
	granting := &apitest.Caller{API: w.api, Key: key.Secret, Name: "manager-writer"}
	accounts := "/v1/tenants/" + w.tid + "/service-accounts"
	refused(t, "a credential-manager assigns connection-user", granting.Do(t, "POST", accounts, obj{"name": "grab", "roles": []string{"connection-user"}}, nil), 403, "escalation_refused")
	if r := admin.Do(t, "POST", accounts, obj{"name": "program", "roles": []string{"connection-user"}}, nil); r.Status != 201 {
		t.Errorf("an administrator assigns connection-user: %d %s", r.Status, r.Body)
	}
}

type operation struct {
	name, method, permission string
	path                     func(w *world) string
	body                     any
	status                   int // when allowed
}

// operations are the seven, against the connection "crm", which holds a credential.
func operations() []operation {
	return []operation{
		{"listConnections", "GET", "connection:read", func(w *world) string { return w.path() }, nil, 200},
		{"createConnection", "POST", "connection:write", func(w *world) string { return w.path() }, body("new"), 201},
		{"getConnection", "GET", "connection:read", func(w *world) string { return w.path("crm") }, nil, 200},
		{"updateConnection", "PATCH", "connection:write", func(w *world) string { return w.path("crm") }, obj{"description": "x"}, 200},
		{"writeConnectionCredential", "PUT", "connection:rotate", func(w *world) string { return w.path("crm", "credential") }, obj{"secret": "value-of-the-role-matrix-0001"}, 200},
		{"revokeConnectionCredential", "DELETE", "connection:delete", func(w *world) string { return w.path("crm", "credential") }, nil, 200},
		{"deleteConnection", "DELETE", "connection:delete", func(w *world) string { return w.path("crm") }, nil, 200},
	}
}

// rolePermissions is the table of section 5.6, by built-in role.
var rolePermissions = map[string][]string{
	"owner":              {"connection:read", "connection:write", "connection:rotate", "connection:delete"},
	"tenant-admin":       {"connection:read", "connection:write", "connection:rotate", "connection:delete"},
	"credential-manager": {"connection:read", "connection:write", "connection:rotate", "connection:delete"},
	"read-only":          {"connection:read"},
	"auditor":            {"connection:read"},
	"developer":          {"connection:read"},
	"inference":          {},
	"connection-user":    {},
}

// T-1673: each of the seven operations against every built-in role of a tenant and against a key limited by
// scopes. A refused call writes nothing.
func TestRoleMatrix(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	callers := map[string]struct {
		caller *apitest.Caller
		holds  []string
	}{}
	for role, holds := range rolePermissions {
		c := w.api.Owner(t, w.tid)
		if role != "owner" {
			c = w.api.AsRole(t, w.tid, role)
		}
		callers[role] = struct {
			caller *apitest.Caller
			holds  []string
		}{c, holds}
	}
	// A key of an owner limited to reading.
	var sa struct {
		ID string `json:"id"`
	}
	created := w.do(t, "POST", "/v1/tenants/"+w.tid+"/service-accounts", obj{"name": "scoped", "roles": []string{"tenant-admin"}})
	if created.Status != 201 {
		t.Fatalf("a service account: %d %s", created.Status, created.Body)
	}
	created.JSON(t, &sa)
	var key struct {
		Secret string `json:"secret"`
	}
	r := w.do(t, "POST", "/v1/tenants/"+w.tid+"/virtual-keys", obj{"service_account_id": sa.ID, "scopes": []string{"connection:read"}})
	if r.Status != 201 {
		t.Fatalf("a scoped key: %d %s", r.Status, r.Body)
	}
	r.JSON(t, &key)
	callers["scoped key"] = struct {
		caller *apitest.Caller
		holds  []string
	}{&apitest.Caller{API: w.api, Key: key.Secret, Name: "scoped key"}, []string{"connection:read"}}

	reset := func() {
		t.Helper()
		if r := w.do(t, "GET", w.path("crm"), nil); r.Status == 404 {
			w.create(t, body("crm"))
		}
		w.write(t, "crm", "value-of-the-role-matrix-0000")
		if r := w.do(t, "GET", w.path("new"), nil); r.Status == 200 {
			ok(t, w.do(t, "DELETE", w.path("new"), nil), 200)
		}
	}
	for name, c := range callers {
		for _, op := range operations() {
			reset()
			n := len(w.audit(t))
			r := c.caller.Do(t, op.method, op.path(w), op.body, nil)
			if slices.Contains(c.holds, op.permission) {
				if r.Status != op.status {
					t.Errorf("%s %s: %d, want %d\n%s", name, op.name, r.Status, op.status, r.Body)
				}
				continue
			}
			refused(t, name+" "+op.name, r, 403, "forbidden")
			if len(w.audit(t)) != n {
				t.Errorf("%s %s: a refused call wrote an audit row", name, op.name)
			}
		}
	}
}

// T-1674: every operation with another tenant in the path, and with the name of another tenant's connection,
// answers the 404 of a missing one; organization and platform keys reach no connection.
func TestCrossTenant(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	other := worldOn(t, w.api)
	w.create(t, body("crm"))
	w.write(t, "crm", "value-of-the-first-tenant-0001")
	other.create(t, body("only-theirs"))
	org := w.api.Organization(t, apitest.UniqueName("org"), 100)
	before := w.api.SnapshotTenant(t, w.tid)
	missing := w.do(t, "GET", w.path("absent"), nil)
	refused(t, "a missing connection", missing, 404, "not_found")
	same := func(what string, r *apitest.Response) {
		t.Helper()
		refused(t, what, r, 404, "not_found")
		if problemText(r) != problemText(missing) {
			t.Errorf("%s: the body differs from that of a missing connection: %s", what, r.Body)
		}
	}
	for _, op := range operations() {
		same("another tenant's path "+op.name, other.api.Do(t, op.method, op.path(w), other.owner, op.body, nil))
		for who, key := range map[string]string{"platform": w.api.PlatformKey(), "organization": org.CallerWith(t, "organization-admin").Key} {
			r := w.api.Do(t, op.method, op.path(w), key, op.body, nil)
			if r.Status != http.StatusNotFound && r.Status != http.StatusForbidden {
				t.Errorf("%s %s: %d %s", who, op.name, r.Status, r.Body)
			}
		}
		if strings.Contains(op.path(w), "/crm") {
			// The other tenant has no "crm": the name of the first one's is a missing connection to it.
			same("the name of another tenant's connection "+op.name, other.do(t, op.method, op.path(other), op.body))
		}
	}
	if w.api.SnapshotTenant(t, w.tid) != before {
		t.Error("a call of somebody else changed the tenant")
	}
}

// problemText is a problem without its request identifier.
func problemText(r *apitest.Response) string {
	var p map[string]any
	_ = json.Unmarshal(r.Body, &p)
	delete(p, "request_id")
	return fmt.Sprint(p)
}

// T-1675: a suspended tenant answers none of its own calls, reads included, as for every tenant resource; a tenant
// being deleted takes no write.
func TestTenantState(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.create(t, body("crm"))
	w.write(t, "crm", "value-of-the-tenant-state-0001")
	if _, err := w.api.SuspendTenant(t, w.api.PlatformKey(), w.tid); err != nil {
		t.Fatal(err)
	}
	before := w.api.SnapshotTenant(t, w.tid)
	for _, op := range operations() {
		r := w.do(t, op.method, op.path(w), op.body)
		refused(t, op.name+" of a suspended tenant", r, 403, "tenant_suspended")
	}
	if w.api.SnapshotTenant(t, w.tid) != before {
		t.Error("a write of a suspended tenant stored something")
	}

	deleting := worldOn(t, w.api)
	deleting.create(t, body("crm"))
	deleting.write(t, "crm", "value-of-the-tenant-state-0002")
	id, err := tenant.ParseID(deleting.tid)
	if err != nil {
		t.Fatal(err)
	}
	w.api.DB.BeginDeletion(t, id)
	before = w.api.SnapshotTenant(t, deleting.tid)
	for _, op := range operations() {
		if op.method == "GET" {
			continue
		}
		if r := deleting.do(t, op.method, op.path(deleting), op.body); r.Status < 400 || r.Status >= 500 {
			t.Errorf("%s of a tenant being deleted: %d %s", op.name, r.Status, r.Body)
		}
	}
	if w.api.SnapshotTenant(t, deleting.tid) != before {
		t.Error("a write of a tenant being deleted stored something")
	}
}
