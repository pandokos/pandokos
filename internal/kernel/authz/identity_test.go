// The tests of the permissions of identity by level (sprint 13.2): T-1488 and T-1497. They read permissions by name,
// so that they build before part C1 adds the constants and fail until it adds the permissions.
package authz_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
)

// identityPermissions is the table of section 5.2: name, scope, rank and the roles that hold it.
var identityPermissions = []struct {
	name  string
	scope authz.Scope
	rank  int
	roles []string
}{
	{"platform_service_account:read", authz.ScopePlatform, 820, []string{"platform-admin", "platform-auditor"}},
	{"platform_service_account:write", authz.ScopePlatform, 830, []string{"platform-admin"}},
	{"platform_subject_mapping:read", authz.ScopePlatform, 840, []string{"platform-admin", "platform-auditor"}},
	{"platform_subject_mapping:write", authz.ScopePlatform, 850, []string{"platform-admin"}},
	{"platform_subject_mapping:delete", authz.ScopePlatform, 860, []string{"platform-admin"}},
	{"organization_service_account:read", authz.ScopeOrganization, 870, []string{"organization-admin", "organization-auditor"}},
	{"organization_service_account:write", authz.ScopeOrganization, 880, []string{"organization-admin"}},
	{"organization_issuer:read", authz.ScopeOrganization, 890, []string{"organization-admin", "organization-auditor"}},
	{"organization_issuer:write", authz.ScopeOrganization, 900, []string{"organization-admin"}},
	{"organization_issuer:delete", authz.ScopeOrganization, 910, []string{"organization-admin"}},
	{"organization_subject_mapping:read", authz.ScopeOrganization, 920, []string{"organization-admin", "organization-auditor"}},
	{"organization_subject_mapping:write", authz.ScopeOrganization, 930, []string{"organization-admin"}},
	{"organization_subject_mapping:delete", authz.ScopeOrganization, 940, []string{"organization-admin"}},
	{"organization_user:read", authz.ScopeOrganization, 950, []string{"organization-admin", "organization-auditor"}},
	{"organization_user:write", authz.ScopeOrganization, 960, []string{"organization-admin"}},
	{"organization_support:read", authz.ScopeOrganization, 970, []string{"organization-admin", "organization-auditor"}},
	{"organization_support:open", authz.ScopeOrganization, 980, []string{"organization-admin"}},
}

// T-1488 is the registry: the seventeen permissions with scope and rank, ranks unique, token_issuer:write and
// token_issuer:delete absent, the roles that hold each, every operation declares a permission and every permission is
// used by an operation.
func TestIdentityPermissions(t *testing.T) {
	for _, w := range identityPermissions {
		p, ok := authz.Lookup(w.name)
		if !ok || p.Scope != w.scope || p.Rank != w.rank || p.Owner != "kernel" {
			t.Errorf("%s: found %v, %+v, want scope %s rank %d owner kernel", w.name, ok, p, w.scope, w.rank)
			continue
		}
		for _, role := range []string{"platform-admin", "platform-auditor", "organization-admin", "organization-auditor"} {
			r, found := authz.RoleByName(role)
			if !found {
				t.Fatalf("role %s is missing", role)
			}
			if got, want := slices.Contains(r.Permissions, w.name), slices.Contains(w.roles, role); got != want {
				t.Errorf("%s held by %s: %v, want %v", w.name, role, got, want)
			}
		}
		for _, role := range []string{"owner", "admin", "operator", "viewer"} {
			if r, found := authz.RoleByName(role); found && slices.Contains(r.Permissions, w.name) {
				t.Errorf("the tenant role %s holds %s", role, w.name)
			}
		}
	}
	ranks := map[int]string{}
	for _, p := range authz.Catalogue() {
		if other, dup := ranks[p.Rank]; dup && p.Rank != 0 {
			t.Errorf("%s and %s have the rank %d", p.Name, other, p.Rank)
		}
		ranks[p.Rank] = p.Name
	}
	for _, gone := range []string{"token_issuer:write", "token_issuer:delete"} {
		if _, found := authz.Lookup(gone); found {
			t.Errorf("%s exists", gone)
		}
		for _, r := range authz.Roles() {
			if slices.Contains(r.Permissions, gone) {
				t.Errorf("the role %s holds %s", r.Name, gone)
			}
		}
	}
	used := map[string]bool{}
	for _, op := range adminapi.Operations {
		if op.Permission == "" && !op.Public {
			t.Errorf("%s declares no permission", op.ID)
		}
		used[op.Permission] = true
	}
	notOfTheAPI := map[string]bool{"metrics:read": true, "model:invoke": true, "credential:use": true, "connection:use": true,
		// Asked by the handlers beside pseudonymization_policy:write, when a change protects less.
		"pseudonymization_policy:weaken": true}
	for _, p := range authz.Catalogue() {
		if p.Scope != authz.ScopeSelf && !notOfTheAPI[p.Name] && !used[p.Name] {
			t.Errorf("%s is used by no operation", p.Name)
		}
	}
	for _, w := range identityPermissions {
		if !used[w.name] {
			t.Errorf("%s is used by no operation", w.name)
		}
	}
}

// T-1497 is Decide and CanGrant for service accounts of the platform and of the organization: an organization
// auditor creates no account with organization-admin, a platform auditor none with platform-admin, an account with no
// role holds nothing, and the account's identifier is carried for audit.
func TestIdentityGrantsOfAccounts(t *testing.T) {
	org := orgID(7)
	auditor := orgPrincipal(org, authz.RoleOrganizationAuditor)
	admin, _ := authz.RoleByName(authz.RoleOrganizationAdmin)
	if auditor.CanGrant(admin.Permissions) {
		t.Error("an organization auditor gives organization-admin")
	}
	if !auditor.CanGrant([]string{"organization_service_account:read"}) {
		t.Error("an organization auditor cannot give what it holds")
	}
	if auditor.CanGrant([]string{"organization_service_account:write"}) {
		t.Error("an organization auditor gives organization_service_account:write")
	}
	if got := authz.Decide(auditor, "organization_service_account:write", authz.Target{OrganizationID: org}); got != authz.Deny {
		t.Errorf("an auditor writes an account: %v", got)
	}
	if got := authz.Decide(auditor, "organization_service_account:read", authz.Target{OrganizationID: org}); got != authz.Allow {
		t.Errorf("an auditor reads accounts: %v", got)
	}
	none := orgPrincipal(org)
	for _, w := range identityPermissions {
		if w.scope == authz.ScopeOrganization {
			if got := authz.Decide(none, w.name, authz.Target{OrganizationID: org}); got == authz.Allow {
				t.Errorf("an account with no role may %s", w.name)
			}
		}
	}
	platformAdmin, _ := authz.RoleByName(authz.RolePlatformAdmin)
	platformAuditor := authz.Principal{Kind: authz.KindPlatform, ID: "account-1", Roles: []string{authz.RolePlatformAuditor}}
	if platformAuditor.CanGrant(platformAdmin.Permissions) {
		t.Error("a platform auditor gives platform-admin")
	}
	if got := authz.Decide(platformAuditor, "platform_service_account:write", authz.Target{}); got != authz.Deny {
		t.Errorf("a platform auditor writes an account: %v", got)
	}
	if got := authz.Decide(platformAuditor, "platform_service_account:read", authz.Target{}); got != authz.Allow {
		t.Errorf("a platform auditor reads accounts: %v", got)
	}
	// An organization principal never holds a platform permission and the reverse.
	if got := authz.Decide(orgPrincipal(org, authz.RoleOrganizationAdmin), "platform_service_account:read", authz.Target{}); got == authz.Allow {
		t.Error("an organization administrator reads platform accounts")
	}
	if got := authz.Decide(platformAuditor, "organization_service_account:read", authz.Target{OrganizationID: org}); got == authz.Allow {
		t.Error("a platform principal reads the accounts of an organization")
	}
}
