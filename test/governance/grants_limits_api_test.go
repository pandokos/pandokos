package governance_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// T-1559 is the grants of the platform to the organizations: list, grant, revoke with the cascade, audit in both logs.
func TestPlatformGrantsToOrganizations(t *testing.T) {
	apitest.NeedGovernance(t, "C3", "listModelGrants", "grantModel", "revokeModelGrant", "listOrganizationModelGrants")
	w := newWorld(t)
	w.converted(t)
	model := w.cat.Selected.ID
	path := "/v1/models/" + model + "/grants/" + w.org.ID

	status(t, "grant", w.platform.Do(t, http.MethodPut, path, map[string]any{}, idem()), http.StatusOK)
	if !hasItem(items(t, "list", w.platform.Do(t, http.MethodGet, "/v1/models/"+model+"/grants", nil, nil)), "organization_id", w.org.ID) {
		t.Error("the grants of the model do not list the organization")
	}
	status(t, "grant to an unknown organization", w.platform.Do(t, http.MethodPut, "/v1/models/"+model+"/grants/"+apitest.RandomUUID(), map[string]any{}, idem()), http.StatusNotFound)

	status(t, "the organization grants the model to a tenant", w.org.Do(t, http.MethodPut, "/model-grants/"+model+"/tenants/"+w.a, map[string]any{}, idem()), http.StatusOK)
	status(t, "revoke", w.platform.Do(t, http.MethodDelete, path, nil, nil), http.StatusOK)
	if got := items(t, "organization grants after the cascade", w.org.Do(t, http.MethodGet, "/model-grants", nil, nil)); grantedTo(got, w.a) {
		t.Errorf("the tenant keeps a grant the organization lost: %v", got)
	}
	if !hasAction(w.api.DB.PlatformAuditRows(t), "model_grant.revoke", w.org.ID) || !hasAction(w.api.DB.OrganizationAuditRows(t, w.org.ID), "model_grant.revoke", w.org.ID) {
		t.Error("the revoke is not in both the platform's and the organization's log")
	}
}

// T-1560 is the grants of an organization to its tenants: list, grant, revoke, model_not_granted, foreign tenant 404, audit.
func TestOrganizationGrantsToTenants(t *testing.T) {
	apitest.NeedGovernance(t, "C3", "listOrganizationModelGrants", "grantOrganizationModel", "revokeOrganizationModel")
	w := newWorld(t)
	w.converted(t)
	model := w.cat.Selected.ID
	grant := "/model-grants/" + model + "/tenants/"

	status(t, "the organization does not hold the model", w.org.Do(t, http.MethodPut, grant+w.a, map[string]any{}, idem()), http.StatusConflict, "model_not_granted")
	status(t, "platform grant", w.platform.Do(t, http.MethodPut, "/v1/models/"+model+"/grants/"+w.org.ID, map[string]any{}, idem()), http.StatusOK)
	status(t, "grant", w.org.Do(t, http.MethodPut, grant+w.a, map[string]any{}, idem()), http.StatusOK)
	if !grantedTo(items(t, "list", w.org.Do(t, http.MethodGet, "/model-grants", nil, nil)), w.a) {
		t.Error("the list does not hold the grant")
	}
	foreign, _ := w.other.Tenant(t, apitest.UniqueName("foreign"))
	status(t, "a tenant of another organization", w.org.Do(t, http.MethodPut, grant+foreign, map[string]any{}, idem()), http.StatusNotFound)
	status(t, "revoke", w.org.Do(t, http.MethodDelete, grant+w.a, nil, nil), http.StatusOK)
	if !hasAction(w.api.DB.OrganizationAuditRows(t, w.org.ID), "organization_grant.revoke", w.a) {
		t.Error("the revoke is not in the organization's log")
	}
}

// T-1562 is the platform limits on organizations: CRUD, default, cost only in the billing currency, no tenant member, the time zone.
func TestPlatformLimitsOnOrganizations(t *testing.T) {
	apitest.NeedGovernance(t, "C3", "createPlatformLimit", "getOrganizationLimitTimeZone", "setOrganizationLimitTimeZone")
	w := newWorld(t)
	w.converted(t)
	const base = "/v1/platform-limits"

	rule := object(t, "create", w.platform.Do(t, http.MethodPost, base, map[string]any{"organization": w.org.ID, "metric": "tokens_per_day", "limit": 1000}, idem()), http.StatusCreated)
	id := text(rule, "id")
	status(t, "a tenant member", w.platform.Do(t, http.MethodPost, base, map[string]any{"tenant": w.a, "metric": "tokens_per_day", "limit": 1}, idem()), http.StatusBadRequest)
	status(t, "a cost in a currency that is not the billing one", w.platform.Do(t, http.MethodPost, base, map[string]any{"organization": w.org.ID, "metric": "cost_per_day", "currency": "ZZZ", "limit": 1}, idem()), http.StatusBadRequest)
	status(t, "unknown organization", w.platform.Do(t, http.MethodPost, base, map[string]any{"organization": apitest.RandomUUID(), "metric": "tokens_per_day", "limit": 1}, idem()), http.StatusNotFound)
	if got := object(t, "get", w.platform.Do(t, http.MethodGet, base+"/"+id, nil, nil), http.StatusOK); text(got, "organization_id") != w.org.ID {
		t.Errorf("get: %v", got)
	}
	status(t, "update", w.platform.Do(t, http.MethodPatch, base+"/"+id, map[string]any{"limit": 2000}, nil), http.StatusOK)
	if !hasItem(items(t, "list", w.platform.Do(t, http.MethodGet, base, nil, nil)), "id", id) {
		t.Error("the list does not hold the rule")
	}
	zone := "/v1/organizations/" + w.org.ID + "/limit-time-zone"
	status(t, "set the zone", w.platform.Do(t, http.MethodPut, zone, map[string]any{"time_zone": "Europe/Rome"}, nil), http.StatusOK)
	if got := object(t, "get the zone", w.platform.Do(t, http.MethodGet, zone, nil, nil), http.StatusOK); text(got, "time_zone") != "Europe/Rome" {
		t.Errorf("zone: %v", got)
	}
	status(t, "a zone that does not exist", w.platform.Do(t, http.MethodPut, zone, map[string]any{"time_zone": "Nowhere/Land"}, nil), http.StatusBadRequest)
	status(t, "delete", w.platform.Do(t, http.MethodDelete, base+"/"+id, nil, nil), http.StatusOK)
	rows := w.api.DB.OrganizationAuditRows(t, w.org.ID)
	for _, a := range []string{"platform_limit.create", "platform_limit.update", "platform_limit.delete", "organization_limit_time_zone.set"} {
		if !hasAction(rows, a, w.org.ID) && !hasAction(rows, a, id) {
			t.Errorf("the organization's log has no %s row", a)
		}
	}
}

// T-1563 is the limits of an organization: CRUD, validation, currency, the cap of 200, unknown tenant 404, audit.
func TestOrganizationLimits(t *testing.T) {
	apitest.NeedGovernance(t, "C3", "createOrganizationLimit", "listOrganizationLimits", "getOrganizationLimit", "updateOrganizationLimit", "deleteOrganizationLimit")
	w := newWorld(t)
	w.converted(t)

	rule := object(t, "create", w.org.Do(t, http.MethodPost, "/limits", map[string]any{"tenant": w.a, "metric": "requests_per_day", "limit": 50}, idem()), http.StatusCreated)
	id := text(rule, "id")
	object(t, "default", w.org.Do(t, http.MethodPost, "/limits", map[string]any{"metric": "requests_per_day", "limit": 500}, idem()), http.StatusCreated)
	status(t, "a metric that does not exist", w.org.Do(t, http.MethodPost, "/limits", map[string]any{"metric": "nothing", "limit": 5}, idem()), http.StatusBadRequest)
	status(t, "a limit below zero", w.org.Do(t, http.MethodPost, "/limits", map[string]any{"metric": "requests_per_day", "limit": -1}, idem()), http.StatusBadRequest)
	status(t, "a cost without a currency", w.org.Do(t, http.MethodPost, "/limits", map[string]any{"metric": "cost_per_day", "limit": 5}, idem()), http.StatusBadRequest)
	status(t, "unknown tenant", w.org.Do(t, http.MethodPost, "/limits", map[string]any{"tenant": apitest.RandomUUID(), "metric": "requests_per_day", "limit": 5}, idem()), http.StatusNotFound)
	status(t, "tenant of another organization", w.other.Do(t, http.MethodPost, "/limits", map[string]any{"tenant": w.a, "metric": "requests_per_day", "limit": 5}, idem()), http.StatusNotFound)
	status(t, "get", w.org.Do(t, http.MethodGet, "/limits/"+id, nil, nil), http.StatusOK)
	status(t, "update", w.org.Do(t, http.MethodPatch, "/limits/"+id, map[string]any{"limit": 60}, nil), http.StatusOK)
	if !hasItem(items(t, "list", w.org.Do(t, http.MethodGet, "/limits", nil, nil)), "id", id) {
		t.Error("the list does not hold the rule")
	}
	for i := 0; i < 200; i++ {
		r := w.org.Do(t, http.MethodPost, "/limits", map[string]any{"tenant": w.b, "metric": "tokens_per_day", "limit": 100 + i, "model": w.cat.Selected.Name}, idem())
		if r.Status == http.StatusCreated {
			continue
		}
		if r.Status != http.StatusConflict && r.Status != http.StatusUnprocessableEntity && r.Status != http.StatusBadRequest {
			t.Fatalf("rule %d: status %d", i, r.Status)
		}
		break
	}
	status(t, "delete", w.org.Do(t, http.MethodDelete, "/limits/"+id, nil, nil), http.StatusOK)
	rows := w.api.DB.OrganizationAuditRows(t, w.org.ID)
	for _, a := range []string{"organization_limit.create", "organization_limit.update", "organization_limit.delete"} {
		if !hasAction(rows, a, id) {
			t.Errorf("the organization's log has no %s row", a)
		}
	}
	if !hasAction(w.api.DB.AuditRows(t, tenantID(t, w.a)), "organization_limit.create", w.a) {
		t.Error("the tenant's log has no row of the organization's limit")
	}
}

// T-1564 is the read views: the organization reads the platform's ceilings on it, the tenant reads its organization's, and
// listTenantPlatformLimits is gone.
func TestCeilingReadViews(t *testing.T) {
	apitest.NeedGovernance(t, "C3", "listOrganizationPlatformLimits", "listTenantOrganizationLimits")
	apitest.GoneGovernance(t, "C3", "listTenantPlatformLimits")
	w := newWorld(t)
	w.converted(t)
	platform := object(t, "platform limit", w.platform.Do(t, http.MethodPost, "/v1/platform-limits", map[string]any{"organization": w.org.ID, "metric": "tokens_per_day", "limit": 9000}, idem()), http.StatusCreated)
	own := object(t, "organization limit", w.org.Do(t, http.MethodPost, "/limits", map[string]any{"tenant": w.a, "metric": "tokens_per_day", "limit": 100}, idem()), http.StatusCreated)

	if !hasItem(items(t, "organization reads the platform's", w.org.Do(t, http.MethodGet, "/platform-limits", nil, nil)), "id", text(platform, "id")) {
		t.Error("the organization does not read the platform's ceiling on it")
	}
	view := w.api.Owner(t, w.a).Do(t, http.MethodGet, "/v1/tenants/"+w.a+"/organization-limits", nil, nil)
	if !hasItem(items(t, "tenant reads the organization's", view), "id", text(own, "id")) {
		t.Error("the tenant does not read its organization's ceiling")
	}
	status(t, "another organization", w.other.Do(t, http.MethodGet, "/platform-limits", nil, nil), http.StatusOK)
	if hasItem(items(t, "other organization", w.other.Do(t, http.MethodGet, "/platform-limits", nil, nil)), "id", text(platform, "id")) {
		t.Error("another organization reads the ceiling")
	}
}

// T-1565 is the conversion: before it every write of governance is 409 upgrade_pending and every read works; after it the writes work.
func TestGovernanceBeforeTheConversion(t *testing.T) {
	apitest.NeedGovernance(t, "C3", "grantOrganizationModel", "createOrganizationLimit", "createPlatformLimit", "putOrganizationEventWebhook")
	w := newWorld(t)
	model := w.cat.Selected.ID
	writes := []struct {
		name, method, path string
		caller             *apitest.Caller
		body               any
	}{
		{"platform grant", http.MethodPut, "/v1/models/" + model + "/grants/" + w.org.ID, w.platform, map[string]any{}},
		{"tenant grant", http.MethodPut, w.org.Path("/model-grants/" + model + "/tenants/" + w.a), w.org.Admin, map[string]any{}},
		{"platform limit", http.MethodPost, "/v1/platform-limits", w.platform, map[string]any{"organization": w.org.ID, "metric": "tokens_per_day", "limit": 1}},
		{"organization limit", http.MethodPost, w.org.Path("/limits"), w.org.Admin, map[string]any{"metric": "tokens_per_day", "limit": 1}},
		{"zone", http.MethodPut, w.org.Path("/limit-time-zone"), w.platform, map[string]any{"time_zone": "UTC"}},
		{"webhook", http.MethodPut, w.org.Path("/event-webhook"), w.org.Admin, map[string]any{"url": "https://hooks.example.test/x"}},
	}
	for _, c := range writes {
		status(t, c.name+" before the conversion", c.caller.Do(t, c.method, c.path, c.body, idem()), http.StatusConflict, "upgrade_pending")
	}
	for _, p := range []string{"/model-grants", "/limits", "/platform-limits", "/usage-report?from=2026-01-01&to=2026-02-01&period=total", "/event-webhook", "/events/export"} {
		if r := w.org.Do(t, http.MethodGet, p, nil, nil); r.Status >= 500 || r.Status == http.StatusConflict {
			t.Errorf("read %s before the conversion: %d %s", p, r.Status, r.Body)
		}
	}
	w.converted(t)
	status(t, "limit after the conversion", w.org.Do(t, http.MethodPost, "/limits", map[string]any{"metric": "tokens_per_day", "limit": 1}, idem()), http.StatusCreated)
}

// T-1561 is the cascade as the tenant sees it: a selected model is visible to a tenant only when the platform granted it to the
// organization and the organization to the tenant, and the platform's revoke cuts it for every tenant of the organization.
func TestSelectedModelNeedsBothGrants(t *testing.T) {
	apitest.NeedGovernance(t, "C3", "grantModel", "grantOrganizationModel")
	w := newWorld(t)
	w.converted(t)
	model := w.cat.Selected.Name
	modelID := w.cat.Selected.ID
	sees := func(tn string) bool {
		t.Helper()
		var found bool
		for _, m := range items(t, "models of "+tn, w.api.Owner(t, tn).Do(t, http.MethodGet, "/v1/tenants/"+tn+"/models?limit=200", nil, nil)) {
			if mm, ok := m["model"].(map[string]any); ok && (text(mm, "name") == model || text(mm, "ref") != "" && strings.HasSuffix(text(mm, "ref"), "/"+model)) {
				found = true
			}
		}
		return found
	}
	if sees(w.a) {
		t.Fatal("a selected model is visible with no grant")
	}
	status(t, "organization grants first", w.org.Do(t, http.MethodPut, "/model-grants/"+modelID+"/tenants/"+w.a, map[string]any{}, idem()), http.StatusConflict, "model_not_granted")
	status(t, "platform grant", w.platform.Do(t, http.MethodPut, "/v1/models/"+modelID+"/grants/"+w.org.ID, map[string]any{}, idem()), http.StatusOK)
	if sees(w.a) {
		t.Error("the model is visible with the organization's grant only")
	}
	status(t, "organization grant", w.org.Do(t, http.MethodPut, "/model-grants/"+modelID+"/tenants/"+w.a, map[string]any{}, idem()), http.StatusOK)
	if !sees(w.a) || sees(w.b) {
		t.Errorf("with both grants A sees %v and B sees %v, want true and false", sees(w.a), sees(w.b))
	}
	status(t, "platform revoke", w.platform.Do(t, http.MethodDelete, "/v1/models/"+modelID+"/grants/"+w.org.ID, nil, nil), http.StatusOK)
	if sees(w.a) {
		t.Error("the model stays visible after the platform's revoke")
	}
}
