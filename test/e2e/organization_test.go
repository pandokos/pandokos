package e2e

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/fakeprovider"
)

// tenantFor creates a tenant the way the product does since sprint 13.1: the platform creates an organization
// (as the signed-in platform user does), and the key of the organization's administrator creates the tenant.
func (p *proc) tenantFor(t *testing.T, platform *apitest.Browser, name string) adminapi.OrganizationTenantCreated {
	t.Helper()
	org := get[adminapi.OrganizationCreated](t, platform.Do(t, "POST", "/v1/organizations", map[string]any{"name": name + "-org", "max_tenants": 1}, nil), 201)
	hdr := http.Header{"Authorization": {"Bearer " + org.AdministratorKey.Key}}
	return get[adminapi.OrganizationTenantCreated](t, p.browser().Do(t, "POST", "/v1/organizations/"+org.Organization.ID+"/tenants", map[string]any{"name": name}, hdr), 201)
}

// TestOrganizationDeletesItsTenant is the end of T-1451 and T-1456: the key of an organization requests the deletion
// of a tenant it made, the worker completes it, and the organization's log, which records it, is exported and verified
// offline; the platform key reads none of that log.
func TestOrganizationDeletesItsTenant(t *testing.T) {
	t.Parallel()
	up := fakeprovider.New(t)
	p := startBinary(t, opts{level: "info", up: up, gracePeriod: "0s", deletionInterval: "10s"})
	boot := p.bootstrap(t)
	id, _ := p.newTenant(t, boot, "org-doomed")
	v, ok := orgOfTenant.Load(id)
	if !ok {
		t.Fatalf("tenant %s was not made by an organization", id)
	}
	orgKey := v.([2]string)[1]
	tid, err := tenant.ParseID(id)
	if err != nil {
		t.Fatal(err)
	}

	if out := p.mustCLI(t, orgKey, "tenant", "list"); !strings.Contains(out, id) {
		t.Errorf("tenant list with an organization key:\n%s", out)
	}
	out := p.mustCLI(t, orgKey, "tenant", "delete", id, "--reason", "end of contract", "--confirm-name", "org-doomed")
	if !strings.Contains(out, "scheduled") {
		t.Errorf("tenant delete printed:\n%s", out)
	}
	if code, _, errs := p.cli(t, orgKey, "tenant", "delete", id, "--reason", "again", "--confirm-name", "not-the-name"); code == 0 || !strings.Contains(errs, "confirm_name") {
		t.Errorf("a wrong confirmation: exit %d, stderr %q", code, errs)
	}
	waitDeleted(t, p.db, tid)
	if got := p.mustCLI(t, orgKey, "tenant", "get", id); !strings.Contains(got, "deleted") {
		t.Errorf("tenant get after the deletion:\n%s", got)
	}

	// The log of the organization holds the request, verifies through the server and offline, and a changed line does not.
	if got := p.mustCLI(t, orgKey, "organization", "audit", "list", "--action", "tenant.delete_request"); !strings.Contains(got, "tenant.delete_request") {
		t.Errorf("organization audit list:\n%s", got)
	}
	if got := p.mustCLI(t, orgKey, "audit", "verify"); !strings.HasPrefix(got, "verified ") {
		t.Errorf("audit verify with an organization key: %s", got)
	}
	oid := cliJSON(t, p, orgKey, "organization", "get")["id"].(string)
	export := filepath.Join(t.TempDir(), "organization.ndjson")
	p.mustCLI(t, orgKey, "organization", "audit", "export", "--out", export)
	if got := p.mustCLI(t, orgKey, "audit", "verify", "--file", export, "--organization", oid); !strings.HasPrefix(got, "verified ") {
		t.Errorf("offline verification: %s", got)
	}
	raw, err := os.ReadFile(export)
	if err != nil {
		t.Fatal(err)
	}
	tampered := filepath.Join(t.TempDir(), "tampered.ndjson")
	if err := os.WriteFile(tampered, []byte(strings.Replace(string(raw), "tenant.create", "tenant.creatE", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, got, errs := p.cli(t, orgKey, "audit", "verify", "--file", tampered, "--organization", oid); code != 1 {
		t.Errorf("a changed export: exit %d\n%s\n%s", code, got, errs)
	}
	if code, _, _ := p.cli(t, boot, "organization", "audit", "list", "--organization", oid); code == 0 {
		t.Error("the platform key reads the log of an organization")
	}
	if code := p.stop(t); code != 0 {
		t.Fatalf("exit code %d", code)
	}
}
