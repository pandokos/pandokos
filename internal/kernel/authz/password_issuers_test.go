package authz_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
)

// The users of the platform and of an organization have no rule that expires a pending password when they gain a
// role. That is safe only while whoever can give such a user a password holds everything such a user can get: one
// built-in role of the scope may issue it, and that role holds every permission of the scope.
func TestOneRoleIssuesPasswordsOfPlatformAndOrganizationUsers(t *testing.T) {
	const why = "a pending password of a user of this scope would let its issuer take what the user gains later: " +
		"apply the invalidation of pending passwords to the scope (account.InvalidatePending) before changing this"
	for _, c := range []struct {
		permission, role string
		scope            authz.Scope
	}{
		{authz.UserWrite, authz.RolePlatformAdmin, authz.ScopePlatform},
		{authz.OrganizationUserWrite, authz.RoleOrganizationAdmin, authz.ScopeOrganization},
	} {
		var holders []string
		for _, r := range authz.Roles() {
			if slices.Contains(r.Permissions, c.permission) {
				holders = append(holders, r.Name)
			}
		}
		if !slices.Equal(holders, []string{c.role}) {
			t.Errorf("%s is held by %v, want %s alone: %s", c.permission, holders, c.role, why)
		}
		role, ok := authz.RoleByName(c.role)
		if !ok {
			t.Fatalf("no role %s", c.role)
		}
		for _, p := range authz.Catalogue() {
			if p.Scope == c.scope && !slices.Contains(role.Permissions, p.Name) {
				t.Errorf("%s does not hold %s: %s", c.role, p.Name, why)
			}
		}
	}
}
