package governance_test

import (
	"net/http"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// The cross-organization and no-escalation cases of the grants and ceilings (part C4), over the routes that T-1575 probes without data:
// here the rules and grants exist.

func TestCeilingsOfOneOrganizationAreNotReachedByAnother(t *testing.T) {
	apitest.NeedGovernance(t, "C4", "createOrganizationLimit", "getOrganizationLimit", "updateOrganizationLimit", "deleteOrganizationLimit", "grantOrganizationModel")
	w := newWorld(t)
	w.converted(t)
	rule := object(t, "create", w.org.Do(t, http.MethodPost, "/limits", map[string]any{"tenant": w.a, "metric": "requests_per_day", "limit": 50}, idem()), http.StatusCreated)
	id := text(rule, "id")
	model := w.cat.Selected.ID
	status(t, "platform grant", w.platform.Do(t, http.MethodPut, "/v1/models/"+model+"/grants/"+w.org.ID, map[string]any{}, idem()), http.StatusOK)
	status(t, "grant", w.org.Do(t, http.MethodPut, "/model-grants/"+model+"/tenants/"+w.a, map[string]any{}, idem()), http.StatusOK)

	// By the id of the rule through the caller's own path: the rule is not found, as one that does not exist.
	status(t, "get through its own path", w.other.Do(t, http.MethodGet, "/limits/"+id, nil, nil), http.StatusNotFound)
	status(t, "update through its own path", w.other.Do(t, http.MethodPatch, "/limits/"+id, map[string]any{"limit": 1}, nil), http.StatusNotFound)
	status(t, "delete through its own path", w.other.Do(t, http.MethodDelete, "/limits/"+id, nil, nil), http.StatusNotFound)
	// Through the path of the organization that holds it.
	status(t, "get through the path of another", w.other.Admin.Do(t, http.MethodGet, w.org.Path("/limits/"+id), nil, nil), http.StatusNotFound)
	status(t, "delete through the path of another", w.other.Admin.Do(t, http.MethodDelete, w.org.Path("/limits/"+id), nil, nil), http.StatusNotFound)
	if hasItem(items(t, "list of the other", w.other.Do(t, http.MethodGet, "/limits", nil, nil)), "id", id) {
		t.Error("another organization lists the ceiling")
	}
	if grantedTo(items(t, "grants of the other", w.other.Do(t, http.MethodGet, "/model-grants", nil, nil)), w.a) {
		t.Error("another organization lists the grant of a tenant that is not its own")
	}
	status(t, "revoke a grant of a tenant that is not its own", w.other.Do(t, http.MethodDelete, "/model-grants/"+model+"/tenants/"+w.a, nil, nil), http.StatusNotFound)
	if got := object(t, "get", w.org.Do(t, http.MethodGet, "/limits/"+id, nil, nil), http.StatusOK); text(got, "tenant_id") != w.a {
		t.Errorf("the ceiling changed: %v", got)
	}
	if !grantedTo(items(t, "grants", w.org.Do(t, http.MethodGet, "/model-grants", nil, nil)), w.a) {
		t.Error("the grant was removed")
	}
	if hasAction(w.api.DB.OrganizationAuditRows(t, w.other.ID), "organization_limit.create", id) || hasAction(w.api.DB.OrganizationAuditRows(t, w.other.ID), "organization_grant.grant", w.a) {
		t.Error("the other organization's log holds a row of this one's writes")
	}
}

func TestEachLevelWritesOnlyBelowItself(t *testing.T) {
	apitest.NeedGovernance(t, "C4", "createPlatformLimit", "createOrganizationLimit", "grantModel", "grantOrganizationModel", "setOrganizationLimitTimeZone")
	w := newWorld(t)
	w.converted(t)
	model := w.cat.Selected.ID
	status(t, "an organization writes a platform ceiling", w.org.Admin.Do(t, http.MethodPost, "/v1/platform-limits", map[string]any{"organization": w.org.ID, "metric": "tokens_per_day", "limit": 1}, idem()), http.StatusForbidden)
	status(t, "an organization grants itself a model", w.org.Admin.Do(t, http.MethodPut, "/v1/models/"+model+"/grants/"+w.org.ID, map[string]any{}, idem()), http.StatusForbidden)
	status(t, "an organization sets its time zone", w.org.Admin.Do(t, http.MethodPut, w.org.Path("/limit-time-zone"), map[string]any{"time_zone": "UTC"}, nil), http.StatusForbidden)
	status(t, "the platform writes an organization's ceiling", w.platform.Do(t, http.MethodPost, w.org.Path("/limits"), map[string]any{"metric": "tokens_per_day", "limit": 1}, idem()), http.StatusForbidden)
	status(t, "the platform grants a tenant", w.platform.Do(t, http.MethodPut, w.org.Path("/model-grants/"+model+"/tenants/"+w.a), map[string]any{}, idem()), http.StatusForbidden)
	owner := w.api.Owner(t, w.a)
	status(t, "a tenant writes its organization's ceiling", owner.Do(t, http.MethodPost, w.org.Path("/limits"), map[string]any{"tenant": w.a, "metric": "tokens_per_day", "limit": 1}, idem()), http.StatusForbidden)
	status(t, "a tenant grants itself a model", owner.Do(t, http.MethodPut, w.org.Path("/model-grants/"+model+"/tenants/"+w.a), map[string]any{}, idem()), http.StatusForbidden)
	foreign, _ := w.other.Tenant(t, apitest.UniqueName("foreign"))
	status(t, "the ceilings of a tenant of another organization", owner.Do(t, http.MethodGet, "/v1/tenants/"+foreign+"/organization-limits", nil, nil), http.StatusNotFound)
}
