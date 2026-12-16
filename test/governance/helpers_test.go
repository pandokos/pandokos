// Package governance_test holds the API tests of sprint 13.3. They skip, through apitest.NeedGovernance, until the part that adds
// their operations has landed; with PANDOKOS_STRICT_13_3=1 they run and fail for the missing operation. They follow the
// document of part C3.
package governance_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

func status(t *testing.T, what string, r *apitest.Response, want int, code ...string) {
	t.Helper()
	if r.Status != want {
		t.Errorf("%s: status %d (%s), want %d\n%s", what, r.Status, r.Problem(), want, r.Body)
		return
	}
	if len(code) > 0 && r.Problem() != code[0] {
		t.Errorf("%s: problem %q, want %q", what, r.Problem(), code[0])
	}
}

func object(t *testing.T, what string, r *apitest.Response, want int) map[string]any {
	t.Helper()
	if r.Status != want {
		t.Fatalf("%s: status %d (%s), want %d\n%s", what, r.Status, r.Problem(), want, r.Body)
	}
	var m map[string]any
	r.JSON(t, &m)
	return m
}

func text(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func items(t *testing.T, what string, r *apitest.Response) []map[string]any {
	t.Helper()
	m := object(t, what, r, http.StatusOK)
	raw, _ := m["items"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, v := range raw {
		o, _ := v.(map[string]any)
		out = append(out, o)
	}
	return out
}

// grantedTo reports whether a model of the organization's grants is granted to the tenant.
func grantedTo(list []map[string]any, tenantID string) bool {
	for _, o := range list {
		tenants, _ := o["tenants"].([]any)
		for _, v := range tenants {
			if m, _ := v.(map[string]any); text(m, "tenant_id") == tenantID {
				return true
			}
		}
	}
	return false
}

func hasItem(list []map[string]any, key, value string) bool {
	for _, o := range list {
		if text(o, key) == value {
			return true
		}
	}
	return false
}

func idem() http.Header { return http.Header{"Idempotency-Key": {apitest.UniqueName("idem")}} }

// world is an organization with two tenants, its administrator, an organization that is not its own and the platform.
type world struct {
	api      *apitest.API
	org      *apitest.Organization
	other    *apitest.Organization
	a, b     string // the tenants of org
	keyA     string
	platform *apitest.Caller
	cat      apitest.Catalogue
}

func newWorld(t *testing.T) *world {
	t.Helper()
	api, org := apitest.NewOrganization(t)
	w := &world{api: api, org: org, platform: api.PlatformCaller(), cat: api.Catalog(t)}
	w.other = api.Organization(t, apitest.UniqueName("other"), 10)
	w.a, w.keyA = org.Tenant(t, apitest.UniqueName("ta"))
	w.b, _ = org.Tenant(t, apitest.UniqueName("tb"))
	return w
}

// converted completes the upgrade and converts governance, as `pandokos upgrade complete` does, after which the writes of governance work.
func (w *world) converted(t *testing.T) {
	t.Helper()
	w.api.DB.CompleteUpgrade(t)
	w.api.DB.ConvertGovernance(t)
}

// hasAction reports whether a row of the log has the action and names the id.
func hasAction(rows []dbtest.AuditRow, action, id string) bool {
	for _, r := range rows {
		if r.Action == action && strings.Contains(r.Raw, id) {
			return true
		}
	}
	return false
}

func tenantID(t *testing.T, s string) tenant.ID {
	t.Helper()
	id, err := tenant.ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
