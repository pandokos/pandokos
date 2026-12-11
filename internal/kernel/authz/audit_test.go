package authz_test

import (
	"reflect"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
)

// TestAuditPermissions is T-943: audit:read (tenant scope, no support attribute) and
// platform_audit:read (platform scope, no attribute), and the roles that hold them.
func TestAuditPermissions(t *testing.T) {
	holders := func(perm string) []string {
		var out []string
		for _, r := range authz.Roles() {
			for _, p := range r.Permissions {
				if p == perm {
					out = append(out, r.Name)
				}
			}
		}
		return out
	}

	p, ok := authz.Lookup(authz.AuditRead)
	if !ok || authz.AuditRead != "audit:read" {
		t.Fatalf("audit:read is not in the catalogue: %+v %v", p, ok)
	}
	if p.Scope != authz.ScopeTenant || p.InTenant || p.Support || p.Description == "" {
		t.Errorf("audit:read is %+v, want a tenant permission with a description and not Support", p)
	}
	if want := []string{authz.RoleOwner, authz.RoleTenantAdmin, authz.RoleAuditor}; !equalSets(holders(authz.AuditRead), want) {
		t.Errorf("the roles holding audit:read are %v, want %v", holders(authz.AuditRead), want)
	}

	pp, ok := authz.Lookup(authz.PlatformAuditRead)
	if !ok || authz.PlatformAuditRead != "platform_audit:read" {
		t.Fatalf("platform_audit:read is not in the catalogue: %+v %v", pp, ok)
	}
	if pp.Scope != authz.ScopePlatform || pp.InTenant || pp.Support || pp.Description == "" {
		t.Errorf("platform_audit:read is %+v, want a platform permission with a description and no attribute", pp)
	}
	if want := []string{authz.RolePlatformAdmin, authz.RolePlatformAuditor}; !equalSets(holders(authz.PlatformAuditRead), want) {
		t.Errorf("the roles holding platform_audit:read are %v, want %v", holders(authz.PlatformAuditRead), want)
	}

	a := id(1)
	for _, role := range []string{authz.RoleOwner, authz.RoleTenantAdmin, authz.RoleAuditor} {
		if d := authz.Decide(sa(a, tenant.StateActive, []string{role}, nil), authz.AuditRead, authz.Target{TenantID: a}); d != authz.Allow {
			t.Errorf("%s: audit:read is %v, want Allow", role, d)
		}
	}
	for _, role := range []string{authz.RoleReadOnly, authz.RoleUsageViewer, authz.RoleDeveloper, authz.RoleCredentialManager, authz.RoleInference} {
		if d := authz.Decide(sa(a, tenant.StateActive, []string{role}, nil), authz.AuditRead, authz.Target{TenantID: a}); d == authz.Allow {
			t.Errorf("%s may read the audit log", role)
		}
	}
	// A tenant principal never holds a platform permission, and the other way round.
	for _, r := range authz.Roles() {
		if r.Scope == authz.ScopeTenant {
			if d := authz.Decide(sa(a, tenant.StateActive, []string{r.Name}, nil), authz.PlatformAuditRead, authz.Target{}); d == authz.Allow {
				t.Errorf("the tenant role %s reads the platform audit log", r.Name)
			}
		}
	}
	for _, role := range []string{authz.RolePlatformAdmin, authz.RolePlatformAuditor} {
		if d := authz.Decide(authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{role}}, authz.PlatformAuditRead, authz.Target{}); d != authz.Allow {
			t.Errorf("%s: platform_audit:read is %v, want Allow", role, d)
		}
		if d := authz.Decide(authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{role}}, authz.AuditRead, authz.Target{TenantID: a}); d == authz.Allow {
			t.Errorf("%s reads a tenant's audit log without a support action", role)
		}
	}
	scoped := authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{authz.RolePlatformAdmin}, Scopes: []string{perm.CatalogRead}}
	if d := authz.Decide(scoped, authz.PlatformAuditRead, authz.Target{}); d == authz.Allow {
		t.Errorf("a platform key scoped to catalog:read reads the platform audit log: %v", d)
	}

	// The permissions a support action may carry are the eleven of sprint 4.3 and, of sprint 6.4,
	// event_destination:read (the export of events is usage data and stays out).
	support := authz.SupportPermissions()
	if len(support) != 12 {
		t.Errorf("SupportPermissions() has %d names, want the eleven of sprint 4.3 and event_destination:read: %v", len(support), support)
	}
	for _, s := range support {
		if s == authz.EventRead || s == authz.EventDestinationWrite || s == authz.EventDestinationDelete || s == authz.PlatformEventRead {
			t.Errorf("SupportPermissions() holds %s", s)
		}
	}
	for _, s := range support {
		if s == authz.AuditRead || s == authz.PlatformAuditRead {
			t.Errorf("SupportPermissions() holds %s", s)
		}
	}
	if !reflect.DeepEqual(support, sortedCopy(support)) {
		t.Error("SupportPermissions() is not sorted")
	}
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
