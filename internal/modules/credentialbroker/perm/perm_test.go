package perm_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/perm"
)

// holders are the built-in roles of each permission, section 5.6: owner and tenant-admin hold all of them,
// read-only the reads.
var holders = []struct {
	name  string
	rank  int
	roles []string
}{
	{"connection:read", 1120, []string{"owner", "tenant-admin", "read-only", "credential-manager", "auditor", "developer"}},
	{"connection:write", 1130, []string{"owner", "tenant-admin", "credential-manager"}},
	{"connection:rotate", 1140, []string{"owner", "tenant-admin", "credential-manager"}},
	{"connection:delete", 1150, []string{"owner", "tenant-admin", "credential-manager"}},
	{"connection:use", 1160, []string{"owner", "tenant-admin", "connection-user"}},
}

// T-1653: twelve permissions with owner credential-broker and their ranks, five of the scope tenant of 15.1 and
// 15.2 (the others in TestApplicationPermissions and TestRecordAndOversightPermissions); the built-in roles of
// section 5.6 exactly; no organization key, platform key or platform user is allowed any of them.
func TestConnectionPermissions(t *testing.T) {
	var names []string
	for _, p := range perm.All() {
		names = append(names, p.Name)
	}
	if want := []string{"connection:read", "connection:write", "connection:rotate", "connection:delete", "connection:use",
		"organization_oauth_application:read", "organization_oauth_application:write",
		"connection_call:read", "tenant_connection:read", "tenant_connection:revoke", "organization_connection:read", "organization_connection:revoke"}; !slices.Equal(names, want) {
		t.Errorf("perm.All() is %v, want %v", names, want)
	}

	var tid tenant.ID
	tid[0], tid[6], tid[8] = 1, 0x70, 0x80
	var oid organization.ID
	oid[0], oid[6], oid[8] = 2, 0x70, 0x80

	for _, w := range holders {
		p, ok := authz.Lookup(w.name)
		if !ok {
			t.Errorf("%s is not registered", w.name)
			continue
		}
		if p.Owner != "credential-broker" || p.Scope != authz.ScopeTenant || p.Rank != w.rank || p.Description == "" {
			t.Errorf("%s: owner %q, scope %s, rank %d; want credential-broker, tenant, %d", w.name, p.Owner, p.Scope, p.Rank, w.rank)
		}
		var got []string
		for _, r := range authz.Roles() {
			if slices.Contains(r.Permissions, w.name) {
				got = append(got, r.Name)
			}
		}
		slices.Sort(got)
		want := slices.Clone(w.roles)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s is held by %v, want %v", w.name, got, want)
		}

		// Even a principal that lists every role is refused when it is not of the tenant.
		all := []string{"owner", "tenant-admin", "platform-admin", "organization-admin", "connection-user"}
		for name, pr := range map[string]authz.Principal{
			"an organization key": {Kind: authz.KindServiceAccount, ID: "k", OrganizationID: oid, OrganizationState: organization.StateActive, Roles: all},
			"a platform key":      {Kind: authz.KindPlatform, ID: "k", Roles: all},
			"a platform user":     {Kind: authz.KindUser, ID: "u", Roles: all},
		} {
			if d := authz.Decide(pr, w.name, authz.Target{TenantID: tid}); d == authz.Allow {
				t.Errorf("Decide allows %s to %s", w.name, name)
			}
		}
		// The same permission is allowed to the tenant's own owner: the refusals above are not vacuous.
		own := authz.Principal{Kind: authz.KindServiceAccount, ID: "sa", TenantID: tid, TenantState: tenant.StateActive, Roles: []string{"owner"}}
		if d := authz.Decide(own, w.name, authz.Target{TenantID: tid}); d != authz.Allow {
			t.Errorf("Decide refuses %s to the owner of the tenant: %v", w.name, d)
		}
	}
}

// T-1690: connection-user is the broker's role of a tenant, not for people, the last of the roles, and holds
// connection:use and nothing else.
func TestConnectionUserRole(t *testing.T) {
	roles := authz.Roles()
	last := roles[len(roles)-1]
	if last.Name != "connection-user" {
		t.Fatalf("the last role is %s, want connection-user", last.Name)
	}
	if last.Owner != "credential-broker" || last.Scope != authz.ScopeTenant || last.Members || last.Description == "" {
		t.Errorf("connection-user: owner %q, scope %s, members %v, description %q", last.Owner, last.Scope, last.Members, last.Description)
	}
	if !slices.Equal(last.Permissions, []string{"connection:use"}) {
		t.Errorf("connection-user holds %v, want connection:use only", last.Permissions)
	}
}

// T-1653, second half: the permissions of the organization's applications, held by its built-in roles.
func TestApplicationPermissions(t *testing.T) {
	for _, w := range []struct {
		name  string
		rank  int
		roles []string
	}{
		{"organization_oauth_application:read", 1170, []string{"organization-admin", "organization-auditor"}},
		{"organization_oauth_application:write", 1180, []string{"organization-admin"}},
	} {
		p, ok := authz.Lookup(w.name)
		if !ok {
			t.Errorf("%s is not registered", w.name)
			continue
		}
		if p.Owner != "credential-broker" || p.Scope != authz.ScopeOrganization || p.Rank != w.rank || p.Description == "" {
			t.Errorf("%s: owner %q, scope %s, rank %d", w.name, p.Owner, p.Scope, p.Rank)
		}
		var got []string
		for _, r := range authz.Roles() {
			if slices.Contains(r.Permissions, w.name) {
				got = append(got, r.Name)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, w.roles) {
			t.Errorf("%s is held by %v, want %v", w.name, got, w.roles)
		}
	}
}

// The permission of the records of calls and the four of the oversight (sprint 15.4, section 5.8): their scopes,
// ranks and built-in roles; the platform's two read or change one tenant, and none gives the use of a connection.
func TestRecordAndOversightPermissions(t *testing.T) {
	for _, w := range []struct {
		name     string
		scope    authz.Scope
		inTenant bool
		rank     int
		roles    []string
	}{
		{"connection_call:read", authz.ScopeTenant, false, 1190, []string{"auditor", "credential-manager", "owner", "read-only", "tenant-admin"}},
		{"tenant_connection:read", authz.ScopePlatform, true, 1200, []string{"platform-admin", "platform-auditor"}},
		{"tenant_connection:revoke", authz.ScopePlatform, true, 1210, []string{"platform-admin"}},
		{"organization_connection:read", authz.ScopeOrganization, false, 1220, []string{"organization-admin", "organization-auditor"}},
		{"organization_connection:revoke", authz.ScopeOrganization, false, 1230, []string{"organization-admin"}},
	} {
		p, ok := authz.Lookup(w.name)
		if !ok {
			t.Errorf("%s is not registered", w.name)
			continue
		}
		if p.Owner != "credential-broker" || p.Scope != w.scope || p.InTenant != w.inTenant || p.Rank != w.rank || p.Description == "" {
			t.Errorf("%s: owner %q, scope %s, in tenant %v, rank %d", w.name, p.Owner, p.Scope, p.InTenant, p.Rank)
		}
		var got []string
		for _, r := range authz.Roles() {
			if slices.Contains(r.Permissions, w.name) {
				got = append(got, r.Name)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, w.roles) {
			t.Errorf("%s is held by %v, want %v", w.name, got, w.roles)
		}
	}
	for _, r := range authz.Roles() {
		if r.Scope != authz.ScopeTenant && slices.Contains(r.Permissions, "connection:use") {
			t.Errorf("the %s role %s holds connection:use", r.Scope, r.Name)
		}
	}
}
