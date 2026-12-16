// The tests of the permissions and roles of governance (T-1576, sprint 13.3).
package authz_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
)

// T-1576 is the role matrix of governance: the nine permissions with scope, owner and rank, the roles that hold them, none usable in a
// tenant, and organization-billing holding exactly its five. The permissions are read by name so that this file builds before part C1.
func TestGovernancePermissions(t *testing.T) {
	const (
		admin   = "organization-admin"
		auditor = "organization-auditor"
		billing = "organization-billing"
	)
	want := []struct {
		name  string
		scope authz.Scope
		owner string
		rank  int
		roles []string
	}{
		{"organization_grant:read", authz.ScopeOrganization, "llm-gateway", 1010, []string{admin, auditor, billing}},
		{"organization_grant:write", authz.ScopeOrganization, "llm-gateway", 1020, []string{admin}},
		{"organization_limit:read", authz.ScopeOrganization, "llm-gateway", 1030, []string{admin, auditor, billing}},
		{"organization_limit:write", authz.ScopeOrganization, "llm-gateway", 1040, []string{admin, billing}},
		{"organization_limit:delete", authz.ScopeOrganization, "llm-gateway", 1050, []string{admin, billing}},
		{"organization_usage:read", authz.ScopeOrganization, "llm-gateway", 1060, []string{admin, auditor, billing}},
		{"platform_usage:read", authz.ScopePlatform, "llm-gateway", 1070, []string{"platform-admin", "platform-auditor"}},
		{"organization_event:read", authz.ScopeOrganization, "kernel", 1080, []string{admin, auditor}},
		{"organization_event:write", authz.ScopeOrganization, "kernel", 1090, []string{admin}},
	}
	ranks := map[int]string{}
	for _, p := range authz.Catalogue() {
		ranks[p.Rank] = p.Name
	}
	for _, w := range want {
		p, ok := authz.Lookup(w.name)
		if !ok {
			t.Errorf("%s is not registered", w.name)
			continue
		}
		if p.Scope != w.scope || p.Rank != w.rank || p.Owner != w.owner {
			t.Errorf("%s: scope %s, owner %q, rank %d; want %s, %q, %d", w.name, p.Scope, p.Owner, p.Rank, w.scope, w.owner, w.rank)
		}
		if ranks[w.rank] != w.name {
			t.Errorf("the rank %d is held by %q, want %s", w.rank, ranks[w.rank], w.name)
		}
		if slices.Contains(authz.TenantPermissions(), w.name) {
			t.Errorf("%s is usable in a tenant", w.name)
		}
		for _, r := range authz.Roles() {
			held := slices.Contains(r.Permissions, w.name)
			if wantHeld := slices.Contains(w.roles, r.Name); held != wantHeld {
				t.Errorf("%s: role %s holds it %v, want %v", w.name, r.Name, held, wantHeld)
			}
		}
	}

	r, ok := authz.RoleByName(billing)
	if !ok {
		t.Fatalf("no role %s", billing)
	}
	exact := []string{"organization_grant:read", "organization_limit:delete", "organization_limit:read", "organization_limit:write", "organization_usage:read"}
	got := slices.Clone(r.Permissions)
	slices.Sort(got)
	if !slices.Equal(got, exact) {
		t.Errorf("%s holds %v, want exactly %v", billing, got, exact)
	}
}
