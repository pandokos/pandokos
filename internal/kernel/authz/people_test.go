package authz_test

import (
	"os"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
)

func user(tid tenant.ID, state tenant.State, roles ...string) authz.Principal {
	p := authz.Principal{Kind: authz.KindUser, ID: "user", Name: "ada", SessionID: "session", TenantID: tid, Roles: roles}
	if !tid.IsZero() {
		p.TenantName, p.TenantState = "acme", state
	}
	return p
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

// TestUserPrincipal is T-805: Decide for a user over the whole catalogue and the three scopes.
func TestUserPrincipal(t *testing.T) {
	a, b := id(1), id(2)
	self := []string{authz.IdentityRead, authz.SessionSelf}

	platformAdmin, _ := authz.RoleByName(authz.RolePlatformAdmin)
	tenantAdmin, _ := authz.RoleByName(authz.RoleTenantAdmin)

	cases := []struct {
		name string
		p    authz.Principal
		tid  tenant.ID // the tenant of the target, for a tenant permission
		held []string  // what the principal holds
	}{
		{"platform administrator", user(tenant.ID{}, "", authz.RolePlatformAdmin), tenant.ID{}, append(append([]string{}, platformAdmin.Permissions...), self...)},
		{"user without roles on the platform", user(tenant.ID{}, ""), tenant.ID{}, self},
		{"tenant administrator", user(a, tenant.StateActive, authz.RoleTenantAdmin), a, append(append([]string{}, tenantAdmin.Permissions...), self...)},
		{"member without roles", user(a, tenant.StateActive), a, self},
		{"role of the other scope on a platform user", user(tenant.ID{}, "", authz.RoleTenantAdmin), tenant.ID{}, self},
		{"role of the other scope on a member", user(a, tenant.StateActive, authz.RolePlatformAdmin), a, self},
		{"unknown role", user(a, tenant.StateActive, "ghost"), a, self},
	}
	for _, c := range cases {
		if got := c.p.Effective(); len(got) != len(dedupe(c.held)) {
			t.Errorf("%s: Effective %v, want %v", c.name, got, dedupe(c.held))
		}
		for _, perm := range authz.Catalogue() {
			want := contains(c.held, perm.Name)
			got := authz.Decide(c.p, perm.Name, authz.Target{TenantID: c.tid})
			if perm.Scope == authz.ScopeTenant && c.p.TenantID.IsZero() {
				// A user without a tenant holds no tenant permission: whatever the reason, not allowed.
				if got == authz.Allow {
					t.Errorf("%s: %s allowed to a principal without a tenant", c.name, perm.Name)
				}
				continue
			}
			if want && got != authz.Allow {
				t.Errorf("%s: %s: decision %d, want Allow", c.name, perm.Name, got)
			}
			if !want && got == authz.Allow {
				t.Errorf("%s: %s: allowed", c.name, perm.Name)
			}
		}
	}

	// The tenant rule: another tenant's resources are not found, with or without the permission.
	admin := user(a, tenant.StateActive, authz.RoleTenantAdmin)
	if got := authz.Decide(admin, authz.ServiceAccountRead, authz.Target{TenantID: b}); got != authz.DenyNotFound {
		t.Errorf("tenant administrator on another tenant: %d, want DenyNotFound", got)
	}
	if got := authz.Decide(user(a, tenant.StateActive), authz.ServiceAccountRead, authz.Target{TenantID: b}); got != authz.DenyNotFound {
		t.Errorf("member without roles on another tenant: %d, want DenyNotFound", got)
	}
	if got := authz.Decide(admin, authz.MemberWrite, authz.Target{}); got != authz.Deny {
		t.Errorf("a tenant permission without a target: %d, want Deny", got)
	}
	// The state rule applies as to a service account.
	for _, s := range []tenant.State{tenant.StateProvisioning, tenant.StateSuspended, tenant.StateDeleting, tenant.StateDeleted} {
		if got := authz.Decide(user(a, s, authz.RoleTenantAdmin), authz.MemberRead, authz.Target{TenantID: a}); got != authz.DenyTenantState {
			t.Errorf("tenant in state %s: %d, want DenyTenantState", s, got)
		}
	}
	// The platform scope is not a tenant: a user with a tenant never holds a platform permission.
	if got := authz.Decide(user(a, tenant.StateActive, authz.RolePlatformAdmin, authz.RoleTenantAdmin), authz.UserWrite, authz.Target{}); got != authz.Deny {
		t.Errorf("platform permission for a member: %d, want Deny", got)
	}
	// A principal that is a user of kind user only: the Kind decides.
	if got := authz.Decide(authz.Principal{Kind: authz.Kind("user "), Roles: []string{authz.RolePlatformAdmin}}, authz.UserRead, authz.Target{}); got == authz.Allow {
		t.Error("a made-up kind was allowed")
	}

	// session:self is refused for keys and tokens: they have no session.
	for name, p := range map[string]authz.Principal{
		"platform key":    {Kind: authz.KindPlatform, ID: "k", Roles: []string{authz.RolePlatformAdmin}},
		"service account": sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin, perm.RoleInference}, nil),
		"token":           {Kind: authz.KindServiceAccount, ID: "sa", IssuerID: "issuer", Subject: "subject", TenantID: a, TenantState: tenant.StateActive, Roles: []string{authz.RoleTenantAdmin}},
	} {
		if got := authz.Decide(p, authz.SessionSelf, authz.Target{}); got != authz.Deny {
			t.Errorf("%s: session:self decided %d, want Deny", name, got)
		}
		if contains(p.Effective(), authz.SessionSelf) {
			t.Errorf("%s: Effective holds session:self", name)
		}
	}

	// Keys and tokens decide as before: the matrix of sprint 1.3 for service accounts and platform keys.
	platform := authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{authz.RolePlatformAdmin}}
	if authz.Decide(platform, authz.UserWrite, authz.Target{}) != authz.Allow || authz.Decide(platform, authz.MemberWrite, authz.Target{TenantID: a}) != authz.Deny {
		t.Error("a platform key: user:write is allowed, member:write is not")
	}
	if authz.Decide(sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, nil), authz.MemberWrite, authz.Target{TenantID: a}) != authz.Allow {
		t.Error("a service account with tenant-admin holds member:write")
	}
	if authz.Decide(sa(a, tenant.StateActive, []string{perm.RoleInference}, nil), authz.MemberRead, authz.Target{TenantID: a}) != authz.Deny {
		t.Error("a service account with inference holds member:read")
	}
	if got := authz.Decide(sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, nil), authz.UserRead, authz.Target{}); got != authz.Deny {
		t.Errorf("a service account holds user:read: %d", got)
	}
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// TestPeoplePermissions is T-806.
func TestPeoplePermissions(t *testing.T) {
	want := map[string]authz.Scope{authz.UserRead: authz.ScopePlatform, authz.UserWrite: authz.ScopePlatform, authz.MemberRead: authz.ScopeTenant, authz.MemberWrite: authz.ScopeTenant, authz.SessionSelf: authz.ScopeSelf}
	for name, scope := range want {
		p, ok := authz.Lookup(name)
		if !ok || p.Scope != scope || p.Description == "" {
			t.Errorf("%s: %+v %v, want scope %s", name, p, ok, scope)
		}
	}
	pa, _ := authz.RoleByName(authz.RolePlatformAdmin)
	ta, _ := authz.RoleByName(authz.RoleTenantAdmin)
	inf, _ := authz.RoleByName(perm.RoleInference)
	if pa.Scope != authz.ScopePlatform || ta.Scope != authz.ScopeTenant || inf.Scope != authz.ScopeTenant {
		t.Errorf("role scopes: %s %s %s", pa.Scope, ta.Scope, inf.Scope)
	}
	for _, perm := range []string{authz.UserRead, authz.UserWrite} {
		if !contains(pa.Permissions, perm) || contains(ta.Permissions, perm) || contains(inf.Permissions, perm) {
			t.Errorf("%s: platform-admin only", perm)
		}
	}
	for _, perm := range []string{authz.MemberRead, authz.MemberWrite} {
		if !contains(ta.Permissions, perm) || contains(pa.Permissions, perm) || contains(inf.Permissions, perm) {
			t.Errorf("%s: tenant-admin only", perm)
		}
	}
	if contains(pa.Permissions, authz.SessionSelf) || contains(ta.Permissions, authz.SessionSelf) {
		t.Error("session:self belongs to no role: every user holds it")
	}

	a := id(1)
	platform := authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{authz.RolePlatformAdmin}}
	adminUser := user(tenant.ID{}, "", authz.RolePlatformAdmin)
	tenantAdmin := user(a, tenant.StateActive, authz.RoleTenantAdmin)
	saAdmin := sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, nil)
	withoutOne := func(p authz.Principal, perm string) authz.Principal {
		for _, e := range p.Effective() {
			if e != perm {
				p.Scopes = append(p.Scopes, e)
			}
		}
		if p.Scopes == nil {
			p.Scopes = []string{}
		}
		return p
	}

	// Changed in sprint 4.3 (the rule against escalation): Assignable is gone, and what it decided about
	// the permissions of a role is CanGrant's (T-850); whether a role can be assigned at all (it exists,
	// has the scope, a person can hold it) is decided where it is assigned (T-866).
	for name, c := range map[string]struct {
		p    authz.Principal
		role string
		want bool
	}{
		"platform key grants platform-admin":              {platform, authz.RolePlatformAdmin, true},
		"platform administrator grants platform-admin":    {adminUser, authz.RolePlatformAdmin, true},
		"tenant administrator grants tenant-admin":        {tenantAdmin, authz.RoleTenantAdmin, true},
		"service account grants tenant-admin":             {saAdmin, authz.RoleTenantAdmin, true},
		"tenant administrator grants platform-admin":      {tenantAdmin, authz.RolePlatformAdmin, false},
		"platform key grants tenant-admin":                {platform, authz.RoleTenantAdmin, false},
		"platform key without user:write":                 {withoutOne(platform, authz.UserWrite), authz.RolePlatformAdmin, false},
		"platform administrator without user:read":        {withoutOne(adminUser, authz.UserRead), authz.RolePlatformAdmin, false},
		"platform administrator without tenant:suspend":   {withoutOne(adminUser, authz.TenantSuspend), authz.RolePlatformAdmin, false},
		"tenant administrator without member:write":       {withoutOne(tenantAdmin, authz.MemberWrite), authz.RoleTenantAdmin, false},
		"tenant administrator without virtual_key:revoke": {withoutOne(tenantAdmin, authz.VirtualKeyRevoke), authz.RoleTenantAdmin, false},
		"a principal with no role":                        {user(a, tenant.StateActive), authz.RoleTenantAdmin, false},
		"a principal that is nobody":                      {authz.Principal{}, authz.RolePlatformAdmin, false},
	} {
		role, _ := authz.RoleByName(c.role)
		if got := c.p.CanGrant(role.Permissions); got != c.want {
			t.Errorf("%s: CanGrant of %s = %v, want %v", name, c.role, got, c.want)
		}
	}
}

// TestPermissionsReferenceListsPeople is the part of T-806 that reads the reference page.
func TestPermissionsReferenceListsPeople(t *testing.T) {
	b, err := os.ReadFile("../../../docs/reference/permissions.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	for _, perm := range []string{authz.UserRead, authz.UserWrite, authz.MemberRead, authz.MemberWrite, authz.SessionSelf} {
		p, _ := authz.Lookup(perm)
		row := "| `" + perm + "` | " + string(p.Scope) + " |"
		if !strings.Contains(doc, row) {
			t.Errorf("permissions.md has no row that starts %q", row)
		}
	}
	if len(authz.Catalogue()) != 127 {
		t.Errorf("the catalogue holds %d permissions, want 127 (the 49 of sprint 4.2, the eight of sprint 4.3, metrics:read of sprint 6.1, the two audit permissions of sprint 6.2, the two of sprint 6.3 the five of sprint 6.4 the thirteen that sprint 13.1 adds, less two and plus nineteen of sprint 13.2 and plus nine of sprint 13.3 and plus two of sprint 13.4, twelve of the credential broker three of pseudonymization and three of its policies and one of its text export)", len(authz.Catalogue()))
	}
}
