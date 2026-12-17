//go:build sprint134

package authz_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
)

// TestSigninProviderPermissions is the registry half of T-1626: the two permissions of the sign-in provider of an
// organization are of the organization scope and of the kernel; the administrator holds both, the auditor the read,
// billing and the platform's roles neither; the principals of another organization or of the platform are refused.
func TestSigninProviderPermissions(t *testing.T) {
	const read, write = "organization_signin_provider:read", "organization_signin_provider:write"
	for _, name := range []string{read, write} {
		p, ok := authz.Lookup(name)
		if !ok || p.Scope != authz.ScopeOrganization || p.Owner != "kernel" {
			t.Errorf("%s: found %v, %+v, want the organization scope and the kernel", name, ok, p)
		}
	}
	holds := map[string][2]bool{
		authz.RoleOrganizationAdmin:   {true, true},
		authz.RoleOrganizationAuditor: {true, false},
		authz.RoleOrganizationBilling: {false, false},
	}
	for role, want := range holds {
		r, ok := authz.RoleByName(role)
		if !ok {
			t.Fatalf("no role %s", role)
		}
		if got := [2]bool{slices.Contains(r.Permissions, read), slices.Contains(r.Permissions, write)}; got != want {
			t.Errorf("%s holds (read, write) = %v, want %v", role, got, want)
		}
	}
	for _, r := range authz.Roles() {
		if r.Scope == authz.ScopeOrganization {
			continue
		}
		if slices.Contains(r.Permissions, read) || slices.Contains(r.Permissions, write) {
			t.Errorf("the role %s (scope %s) holds a permission of the sign-in provider of an organization", r.Name, r.Scope)
		}
	}
	if !slices.Contains(authz.OrganizationPermissions(), read) || !slices.Contains(authz.OrganizationPermissions(), write) {
		t.Errorf("OrganizationPermissions lacks the two permissions: %v", authz.OrganizationPermissions())
	}
	own, other := orgID(1), orgID(2)
	admin := orgPrincipal(own, authz.RoleOrganizationAdmin)
	for _, name := range []string{read, write} {
		if got := authz.Decide(admin, name, authz.Target{OrganizationID: own}); got != authz.Allow {
			t.Errorf("%s in the own organization: %v", name, got)
		}
		if got := authz.Decide(admin, name, authz.Target{OrganizationID: other}); got != authz.DenyNotFound {
			t.Errorf("%s in another organization: %v", name, got)
		}
		if got := authz.Decide(orgPrincipal(own, authz.RoleOrganizationBilling), name, authz.Target{OrganizationID: own}); got == authz.Allow {
			t.Errorf("%s for billing: allowed", name)
		}
	}
	if authz.Decide(orgPrincipal(own, authz.RoleOrganizationAuditor), write, authz.Target{OrganizationID: own}) == authz.Allow {
		t.Error("the auditor writes the provider")
	}
}
