package e2e

import (
	"net/http"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
)

// tenantFor creates a tenant the way the product does since sprint 13.1: the platform creates an organization
// (as the signed-in platform user does), and the key of the organization's administrator creates the tenant.
func (p *proc) tenantFor(t *testing.T, platform *apitest.Browser, name string) adminapi.OrganizationTenantCreated {
	t.Helper()
	org := get[adminapi.OrganizationCreated](t, platform.Do(t, "POST", "/v1/organizations", map[string]any{"name": name + "-org", "max_tenants": 1}, nil), 201)
	hdr := http.Header{"Authorization": {"Bearer " + org.AdministratorKey.Key}}
	return get[adminapi.OrganizationTenantCreated](t, p.browser().Do(t, "POST", "/v1/organizations/"+org.Organization.ID+"/tenants", map[string]any{"name": name}, hdr), 201)
}
