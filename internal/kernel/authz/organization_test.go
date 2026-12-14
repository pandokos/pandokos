//go:build sprint131c1

// The tests of the organization scope of the registry (T-1437 to T-1440) need the permissions and the principal
// of part C1 of sprint 13.1, which deletes the build constraint above and adapts the names it chooses.
package authz_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
)

func orgPrincipal(id organization.ID, roles ...string) authz.Principal {
	return authz.Principal{Kind: authz.KindOrganizationKey, ID: "k", OrganizationID: id, OrganizationState: organization.StateActive, Roles: roles}
}

// T-1437 is the registry: the fourteen permissions of the organization scope with scope and rank, ranks unique,
// tenant:write absent.
func TestOrganizationPermissions(t *testing.T) {
	var n int
	ranks := map[int]string{}
	for _, p := range authz.Catalogue() {
		if p.Scope != authz.ScopeOrganization {
			continue
		}
		n++
		if other, dup := ranks[p.Rank]; dup {
			t.Errorf("%s and %s have the rank %d", p.Name, other, p.Rank)
		}
		ranks[p.Rank] = p.Name
	}
	if n != 14 {
		t.Errorf("%d permissions of the organization scope, want 14", n)
	}
	if _, found := authz.Lookup("tenant:write"); found {
		t.Error("tenant:write exists")
	}
}

// T-1438 is Decide for an organization principal: own organization allowed, another organization not found, a
// tenant permission and a platform permission denied; the platform and tenant principals hold no organization
// permission; a non-active organization is denied.
func TestDecideOrganization(t *testing.T) {
	a, b := organization.NewID(), organization.NewID()
	admin := orgPrincipal(a, authz.RoleOrganizationAdmin)
	if got := authz.Decide(admin, authz.OrganizationTenantCreate, authz.Target{OrganizationID: a}); got != authz.Allow {
		t.Errorf("own organization: %v", got)
	}
	if got := authz.Decide(admin, authz.OrganizationTenantCreate, authz.Target{OrganizationID: b}); got != authz.DenyNotFound {
		t.Errorf("other organization: %v", got)
	}
	if got := authz.Decide(admin, authz.TenantRead, authz.Target{}); got != authz.Deny {
		t.Errorf("platform permission: %v", got)
	}
	if got := authz.Decide(admin, authz.ServiceAccountRead, authz.Target{}); got != authz.Deny {
		t.Errorf("tenant permission: %v", got)
	}
	platform := authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{authz.RolePlatformAdmin}}
	if got := authz.Decide(platform, authz.OrganizationTenantCreate, authz.Target{OrganizationID: a}); got != authz.Deny {
		t.Errorf("platform principal: %v", got)
	}
	suspended := admin
	suspended.OrganizationState = organization.StateSuspended
	if got := authz.Decide(suspended, authz.OrganizationTenantCreate, authz.Target{OrganizationID: a}); got != authz.Deny {
		t.Errorf("suspended organization writes: %v", got)
	}
}

// T-1439 is CanGrant for organization roles: an auditor-only principal cannot give organization-admin.
func TestCanGrantOrganization(t *testing.T) {
	auditor := orgPrincipal(organization.NewID(), authz.RoleOrganizationAuditor)
	if authz.CanGrant(auditor, []string{authz.RoleOrganizationAdmin}) {
		t.Error("an auditor gives organization-admin")
	}
}

// T-1440 is that every operation declares a permission and every permission of the organization scope is used
// by an operation.
func TestOperationsUseOrganizationPermissions(t *testing.T) {
	used := map[string]bool{}
	for _, op := range adminapi.Operations {
		if op.Permission == "" && !op.Public {
			t.Errorf("%s declares no permission", op.ID)
		}
		used[op.Permission] = true
	}
	for _, p := range authz.Catalogue() {
		if p.Scope == authz.ScopeOrganization && !used[p.Name] && !strings.HasPrefix(p.Name, "session:") {
			t.Errorf("%s is used by no operation", p.Name)
		}
	}
}
