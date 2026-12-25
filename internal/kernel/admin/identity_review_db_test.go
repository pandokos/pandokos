package admin_test

import (
	"net/http"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// A tenant mapping deleted twice is deleted and audited once, the second is not found.
func TestTenantMappingDeletedTwice(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationIssuer", "deleteSubjectMapping")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "twice")
	issuer := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	m := apitest.NewSubjectMapping(t, tid, issuer, "workload", tenantAccount(t, api, tid))
	owner := api.Owner(t, tid)
	status(t, "delete", owner.Do(t, http.MethodDelete, "/v1/tenants/"+tid+"/subject-mappings/"+m.ID, nil, nil), http.StatusOK)
	status(t, "delete again", owner.Do(t, http.MethodDelete, "/v1/tenants/"+tid+"/subject-mappings/"+m.ID, nil, nil), http.StatusNotFound)
	if n := api.DB.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = 'subject_mapping.delete'`, tid); n != 1 {
		t.Errorf("%d audit rows for two deletes, want 1", n)
	}
}

// A service account named like an ID is found by name when no account has that ID; an unknown filter value lists
// nothing and is not an error.
func TestMappingAccountNamedLikeAnID(t *testing.T) {
	apitest.Need(t, "C5", "listSubjectMappings")
	api, org := apitest.NewOrganization(t)
	tid, _ := org.Tenant(t, "uuid-name")
	issuer := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	owner := api.Owner(t, tid)
	name := apitest.RandomUUID()
	acct := object(t, "account", owner.Do(t, http.MethodPost, "/v1/tenants/"+tid+"/service-accounts", map[string]any{"name": name, "roles": []string{"inference"}}, newIdem()), http.StatusCreated)
	m := apitest.NewSubjectMapping(t, tid, issuer, "workload", text(acct, "id"))
	list := items(t, "list by the name that looks like an ID", owner.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/subject-mappings?service_account="+name, nil, nil))
	if !hasItem(list, "id", m.ID) {
		t.Errorf("the account named %s is not found by name: %v", name, list)
	}
	if list := items(t, "list by an unknown account", owner.Do(t, http.MethodGet, "/v1/tenants/"+tid+"/subject-mappings?service_account="+apitest.RandomUUID(), nil, nil)); len(list) != 0 {
		t.Errorf("an unknown account lists %v", list)
	}
}

// The issuers of an organization are counted by the database, not by reading every mapping.
func TestOrganizationIssuerMappingsCount(t *testing.T) {
	apitest.Need(t, "C5", "listOrganizationIssuers", "createOrganizationSubjectMapping")
	_, org := apitest.NewOrganization(t)
	a := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	b := apitest.NewOrganizationIssuer(t, org, apitest.IssuerOptions{})
	acct, _ := apitest.NewOrganizationServiceAccount(t, org, "organization-auditor")
	for _, subject := range []string{"one", "two"} {
		object(t, "create", org.Do(t, http.MethodPost, "/subject-mappings", map[string]any{"issuer": a.ID, "subject": subject, "service_account": acct.ID}, newIdem()), http.StatusCreated)
	}
	for _, c := range []struct {
		id   string
		want float64
	}{{a.ID, 2}, {b.ID, 0}} {
		if got := object(t, "get", org.Do(t, http.MethodGet, "/token-issuers/"+c.id, nil, nil), http.StatusOK); got["mappings"] != c.want {
			t.Errorf("issuer %s counts %v mappings, want %v", c.id, got["mappings"], c.want)
		}
	}
	for _, it := range items(t, "list", org.Do(t, http.MethodGet, "/token-issuers", nil, nil)) {
		if it["id"] == a.ID && it["mappings"] != float64(2) {
			t.Errorf("the list counts %v mappings, want 2", it["mappings"])
		}
	}
}
