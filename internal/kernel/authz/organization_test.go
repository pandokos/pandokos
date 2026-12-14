// The tests of the organization scope of the registry (T-1437 to T-1440).
package authz_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// orgID returns an organization ID that differs from the others for another n.
func orgID(n byte) organization.ID { return organization.ID{n} }

func orgPrincipal(id organization.ID, roles ...string) authz.Principal {
	return authz.Principal{Kind: authz.KindServiceAccount, ID: "k", OrganizationID: id, OrganizationState: organization.StateActive, Roles: roles}
}

// T-1437 is the registry: the fourteen permissions of sprint 13.1 (nine of the organization scope, five of the
// platform's) with scope and rank, ranks unique, tenant:write absent.
func TestOrganizationPermissions(t *testing.T) {
	want := []struct {
		name  string
		scope authz.Scope
		rank  int
	}{
		{"organization:read", authz.ScopeOrganization, 680}, {"organization_tenant:read", authz.ScopeOrganization, 690},
		{"organization_tenant:write", authz.ScopeOrganization, 700}, {"organization_tenant:suspend", authz.ScopeOrganization, 710},
		{"organization_tenant:delete", authz.ScopeOrganization, 720}, {"organization_key:read", authz.ScopeOrganization, 730},
		{"organization_key:write", authz.ScopeOrganization, 740}, {"organization_key:revoke", authz.ScopeOrganization, 750},
		{"organization_audit:read", authz.ScopeOrganization, 760}, {"platform_organization:read", authz.ScopePlatform, 770},
		{"organization:write", authz.ScopePlatform, 780}, {"organization:suspend", authz.ScopePlatform, 790},
		{"organization:delete", authz.ScopePlatform, 800}, {"kek:rotate", authz.ScopePlatform, 810},
	}
	for _, w := range want {
		p, ok := authz.Lookup(w.name)
		if !ok || p.Scope != w.scope || p.Rank != w.rank || p.Owner != "kernel" {
			t.Errorf("%s: found %v, %+v, want scope %s rank %d owner kernel", w.name, ok, p, w.scope, w.rank)
		}
	}
	ranks := map[int]string{}
	for _, p := range authz.Catalogue() {
		if other, dup := ranks[p.Rank]; dup {
			t.Errorf("%s and %s have the rank %d", p.Name, other, p.Rank)
		}
		ranks[p.Rank] = p.Name
	}
	if _, found := authz.Lookup("tenant:write"); found {
		t.Error("tenant:write exists")
	}
}

// T-1438 is Decide for an organization principal: own organization allowed, another organization not found, a
// tenant permission and a platform permission denied; the platform and tenant principals hold no organization
// permission; a non-active organization is denied.
func TestDecideOrganization(t *testing.T) {
	a, b := orgID(1), orgID(2)
	admin := orgPrincipal(a, authz.RoleOrganizationAdmin)
	if got := authz.Decide(admin, authz.OrganizationTenantWrite, authz.Target{OrganizationID: a}); got != authz.Allow {
		t.Errorf("own organization: %v", got)
	}
	if got := authz.Decide(admin, authz.OrganizationTenantWrite, authz.Target{OrganizationID: b}); got != authz.DenyNotFound {
		t.Errorf("other organization: %v", got)
	}
	if got := authz.Decide(admin, authz.TenantRead, authz.Target{}); got != authz.Deny {
		t.Errorf("platform permission: %v", got)
	}
	if got := authz.Decide(admin, authz.ServiceAccountRead, authz.Target{}); got != authz.Deny {
		t.Errorf("tenant permission: %v", got)
	}
	platform := authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{authz.RolePlatformAdmin}}
	if got := authz.Decide(platform, authz.OrganizationTenantWrite, authz.Target{OrganizationID: a}); got != authz.Deny {
		t.Errorf("platform principal: %v", got)
	}
	suspended := admin
	suspended.OrganizationState = organization.StateSuspended
	if got := authz.Decide(suspended, authz.OrganizationTenantWrite, authz.Target{OrganizationID: a}); got != authz.DenyOrganizationState {
		t.Errorf("suspended organization writes: %v", got)
	}
	if got := authz.Decide(suspended, authz.OrganizationTenantRead, authz.Target{OrganizationID: a}); got != authz.Allow {
		t.Errorf("suspended organization reads: %v", got)
	}
	tenantAdmin := authz.Principal{Kind: authz.KindServiceAccount, ID: "sa", TenantID: tenant.ID{1}, TenantState: tenant.StateActive, Roles: []string{authz.RoleOwner}}
	if got := authz.Decide(tenantAdmin, authz.OrganizationTenantRead, authz.Target{OrganizationID: a}); got != authz.Deny {
		t.Errorf("tenant principal: %v", got)
	}
}

// T-1439 is CanGrant for organization roles: an auditor-only principal cannot give organization-admin.
func TestCanGrantOrganization(t *testing.T) {
	auditor := orgPrincipal(orgID(3), authz.RoleOrganizationAuditor)
	admin, _ := authz.RoleByName(authz.RoleOrganizationAdmin)
	if auditor.CanGrant(admin.Permissions) {
		t.Error("an auditor gives organization-admin")
	}
	if !orgPrincipal(orgID(3), authz.RoleOrganizationAdmin).CanGrant(admin.Permissions) {
		t.Error("an administrator cannot give organization-admin")
	}
}

// T-1440 is that every operation declares a permission and every permission of sprint 13.1 (nine of the organization scope
// and five of the platform's) is used by an operation.
func TestOperationsUseOrganizationPermissions(t *testing.T) {
	used := map[string]bool{}
	for _, op := range adminapi.Operations {
		if op.Permission == "" && !op.Public {
			t.Errorf("%s declares no permission", op.ID)
		}
		used[op.Permission] = true
	}
	platform := map[string]bool{authz.PlatformOrganizationRead: true, authz.OrganizationWrite: true, authz.OrganizationSuspend: true,
		authz.OrganizationDelete: true, authz.KEKRotate: true}
	for _, p := range authz.Catalogue() {
		if (p.Scope == authz.ScopeOrganization || platform[p.Name]) && !used[p.Name] {
			t.Errorf("%s is used by no operation", p.Name)
		}
	}
}

// An organization's service account reads its own identity, as the users of the organization do; it has no session,
// and it holds no other permission of a tenant (sprint 13.2).
func TestOrganizationAccountHoldsIdentityRead(t *testing.T) {
	p := orgPrincipal(orgID(4), authz.RoleOrganizationAuditor)
	if got := authz.Decide(p, authz.IdentityRead, authz.Target{}); got != authz.Allow {
		t.Errorf("identity:read of an organization's account: %v", got)
	}
	if got := authz.Decide(p, authz.SessionSelf, authz.Target{}); got != authz.Deny {
		t.Errorf("session:self of an organization's account: %v", got)
	}
	if got := authz.Decide(p, authz.MemberRead, authz.Target{TenantID: tenant.ID{1}}); got != authz.Deny {
		t.Errorf("member:read of an organization's account: %v", got)
	}
}
