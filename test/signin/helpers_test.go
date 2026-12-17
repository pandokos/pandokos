//go:build sprint134

package signin

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
)

// people are the persons of the fake providers: groups of the claim "groups".
var people = map[string]fakeidp.Claims{
	"ada":  {"name": "Ada Lovelace", "email": "ada@example.test", "groups": []string{"admins", "alpha-admins"}},
	"bob":  {"name": "Bob Builder", "email": "bob@example.test", "groups": []string{"auditors"}},
	"carl": {"name": "Carl", "email": "carl@example.test"},
	"dan":  {"name": "Dan", "email": "dan@example.test", "groups": []string{"unmapped"}},
	"eve":  {"name": "Eve", "email": "eve@example.test", "groups": []string{"missing-tenant"}},
}

// rules map the groups of people.
var rules = []string{
	"organization:organization-admin=admins",
	"organization:organization-auditor=auditors",
	"tenant:alpha:tenant-admin=alpha-admins",
	"tenant:nowhere:tenant-admin=missing-tenant",
}

func status(t testing.TB, what string, r *apitest.Response, want int, code ...string) {
	t.Helper()
	if r.Status != want {
		t.Errorf("%s: %d %s, want %d", what, r.Status, r.Body, want)
		return
	}
	if len(code) > 0 && r.Problem() != code[0] {
		t.Errorf("%s: problem %q, want %q (%s)", what, r.Problem(), code[0], r.Body)
	}
}

func object(t testing.TB, what string, r *apitest.Response, want int) map[string]any {
	t.Helper()
	if r.Status != want {
		t.Fatalf("%s: %d %s, want %d", what, r.Status, r.Body, want)
	}
	var m map[string]any
	if err := json.Unmarshal(r.Body, &m); err != nil {
		t.Fatalf("%s: %v\n%s", what, err, r.Body)
	}
	return m
}

func strs(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, e := range list {
		s, _ := e.(string)
		out = append(out, s)
	}
	return out
}

func equal(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }

// users returns the users of the organization by ID.
func users(t testing.TB, org *apitest.Organization) map[string]map[string]any {
	t.Helper()
	list, _ := object(t, "list users", org.Do(t, http.MethodGet, "/users", nil, nil), 200)["items"].([]any)
	out := map[string]map[string]any{}
	for _, e := range list {
		m, _ := e.(map[string]any)
		id, _ := m["id"].(string)
		out[id] = m
	}
	return out
}

// federated returns the users of the organization that sign in through a provider.
func federated(t testing.TB, org *apitest.Organization) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, u := range users(t, org) {
		if u["sign_in"] == "oidc" {
			out = append(out, u)
		}
	}
	return out
}

// orgRoles are the organization roles of a user, read from the database.
func orgRoles(t testing.TB, w *World, userID string) string {
	t.Helper()
	var s string
	w.DB.SuperQueryRow(t, `SELECT COALESCE(array_to_string(roles, ','), '') FROM pandokos.organization_user WHERE user_id = $1::uuid`, &s, userID)
	return s
}

// tenantRoles are the roles of a user in a tenant with their sources: "tenant-admin:idp".
func tenantRoles(t testing.TB, w *World, tenantID, userID string) string {
	t.Helper()
	var s string
	w.DB.SuperQueryRow(t, `SELECT COALESCE(string_agg(role || ':' || source, ',' ORDER BY role), '') FROM pandokos.membership_role WHERE tenant_id = $1::uuid AND user_id = $2::uuid`, &s, tenantID, userID)
	return s
}

// rowsOf returns the rows of the organization's audit log with the action.
func rowsOf(t testing.TB, w *World, orgID string, actions ...string) []dbtest.AuditRow {
	t.Helper()
	var out []dbtest.AuditRow
	for _, r := range w.DB.OrganizationAuditRows(t, orgID) {
		for _, a := range actions {
			if r.Action == a {
				out = append(out, r)
			}
		}
	}
	return out
}

// signInActions are the audit actions of a sign-in of the organization's log: the design names auth.signin, the
// product's existing actions are auth.sign_in and auth.failure.
var signInActions = []string{"auth.signin", "auth.sign_in", "auth.failure"}

func orgOf(t testing.TB, w *World, name string) string {
	t.Helper()
	var id string
	w.DB.SuperQueryRow(t, `SELECT id::text FROM pandokos.organization WHERE name = $1`, &id, name)
	return id
}

type tenantID = tenant.ID

func parseTenant(id string) (tenant.ID, error) { return tenant.ParseID(id) }

// apitestLocalUser makes a local user of the organization and returns its ID.
func apitestLocalUser(t testing.TB, org *apitest.Organization) string {
	t.Helper()
	m := object(t, "create a local user", org.Do(t, http.MethodPost, "/users", map[string]any{"username": apitest.UniqueName("local"), "display_name": "Local", "roles": []string{"organization-auditor"}},
		http.Header{"Idempotency-Key": {apitest.UniqueName("idem")}}), 201)
	u, _ := m["user"].(map[string]any)
	return u["id"].(string)
}

func portOf(idp *fakeidp.Server) string {
	_, port, _ := strings.Cut(idp.Host(), ":")
	return port
}
