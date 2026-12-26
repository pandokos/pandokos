package authz_test

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	brokerperm "github.com/pandokos/pandokos/internal/modules/credentialbroker/perm"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
	psperm "github.com/pandokos/pandokos/internal/modules/pseudonymization/perm"
)

func id(b byte) tenant.ID {
	var i tenant.ID
	i[0], i[6], i[8] = b, 0x70, 0x80
	return i
}

func sa(tid tenant.ID, state tenant.State, roles []string, scopes []string) authz.Principal {
	return authz.Principal{Kind: authz.KindServiceAccount, ID: "sa", TenantID: tid, TenantState: state, Roles: roles, Scopes: scopes}
}

// TestCatalogue is T-201 (changed in sprint 2.1: T-309, twenty permissions in order; changed in
// sprint 2.2: T-382, the five catalogue permissions of section 5.9 appended in order).
func TestCatalogue(t *testing.T) {
	want := []struct {
		name  string
		scope authz.Scope
	}{
		{"identity:read", authz.ScopeSelf},
		{"tenant:read", authz.ScopePlatform},
		{"tenant:suspend", authz.ScopePlatform},
		{"platform_key:read", authz.ScopePlatform},
		{"platform_key:write", authz.ScopePlatform},
		{"platform_key:revoke", authz.ScopePlatform},
		{"metrics:read", authz.ScopePlatform},
		{"service_account:read", authz.ScopeTenant},
		{"service_account:write", authz.ScopeTenant},
		{"virtual_key:read", authz.ScopeTenant},
		{"virtual_key:write", authz.ScopeTenant},
		{"virtual_key:revoke", authz.ScopeTenant},
		{"model:invoke", authz.ScopeTenant},
		{"credential:read", authz.ScopeTenant},
		{"credential:write", authz.ScopeTenant},
		{"credential:rotate", authz.ScopeTenant},
		{"credential:delete", authz.ScopeTenant},
		{"credential:use", authz.ScopeTenant},
		{"tenant_credential:read", authz.ScopePlatform},
		{"tenant_credential:revoke", authz.ScopePlatform},
		{"catalog:read", authz.ScopePlatform},
		{"catalog:write", authz.ScopePlatform},
		{"catalog:price", authz.ScopePlatform},
		{"model:read", authz.ScopeTenant},
		{"model:restrict", authz.ScopeTenant},
		{"usage:read", authz.ScopeTenant},
		{"token_issuer:read", authz.ScopeTenant},
		{"subject_mapping:read", authz.ScopeTenant},
		{"subject_mapping:write", authz.ScopeTenant},
		{"subject_mapping:delete", authz.ScopeTenant},
		{"platform_issuer:read", authz.ScopePlatform},
		{"platform_issuer:write", authz.ScopePlatform},
		{"platform_issuer:delete", authz.ScopePlatform},
		{"limit:read", authz.ScopeTenant},
		{"limit:write", authz.ScopeTenant},
		{"limit:delete", authz.ScopeTenant},
		{"platform_limit:read", authz.ScopePlatform},
		{"platform_limit:write", authz.ScopePlatform},
		{"platform_limit:delete", authz.ScopePlatform},
		{"price_list:read", authz.ScopeTenant},
		{"price_list:write", authz.ScopeTenant},
		{"price_list:delete", authz.ScopeTenant},
		{"user:read", authz.ScopePlatform},
		{"user:write", authz.ScopePlatform},
		{"member:read", authz.ScopeTenant},
		{"member:write", authz.ScopeTenant},
		{"session:self", authz.ScopeSelf},
		{"role:read", authz.ScopeTenant},
		{"role:write", authz.ScopeTenant},
		{"role:delete", authz.ScopeTenant},
		{"support_action:read", authz.ScopeTenant},
		{"support_action:end", authz.ScopeTenant},
		{"tenant_setting:write", authz.ScopeTenant},
		{"tenant_support:open", authz.ScopePlatform},
		{"tenant_support:read", authz.ScopePlatform},
		{"audit:read", authz.ScopeTenant},
		{"platform_audit:read", authz.ScopePlatform},
		{"event_destination:read", authz.ScopeTenant},
		{"event_destination:write", authz.ScopeTenant},
		{"event_destination:delete", authz.ScopeTenant},
		{"event:read", authz.ScopeTenant},
		{"platform_event:read", authz.ScopePlatform},
		{"tenant:delete", authz.ScopePlatform},
		{"kek:read", authz.ScopePlatform},
		{"organization:read", authz.ScopeOrganization},
		{"organization_tenant:read", authz.ScopeOrganization},
		{"organization_tenant:write", authz.ScopeOrganization},
		{"organization_tenant:suspend", authz.ScopeOrganization},
		{"organization_tenant:delete", authz.ScopeOrganization},
		{"organization_key:read", authz.ScopeOrganization},
		{"organization_key:write", authz.ScopeOrganization},
		{"organization_key:revoke", authz.ScopeOrganization},
		{"organization_audit:read", authz.ScopeOrganization},
		{"platform_organization:read", authz.ScopePlatform},
		{"organization:write", authz.ScopePlatform},
		{"organization:suspend", authz.ScopePlatform},
		{"organization:delete", authz.ScopePlatform},
		{"kek:rotate", authz.ScopePlatform},
		{"platform_service_account:read", authz.ScopePlatform},
		{"platform_service_account:write", authz.ScopePlatform},
		{"platform_subject_mapping:read", authz.ScopePlatform},
		{"platform_subject_mapping:write", authz.ScopePlatform},
		{"platform_subject_mapping:delete", authz.ScopePlatform},
		{"organization_service_account:read", authz.ScopeOrganization},
		{"organization_service_account:write", authz.ScopeOrganization},
		{"organization_issuer:read", authz.ScopeOrganization},
		{"organization_issuer:write", authz.ScopeOrganization},
		{"organization_issuer:delete", authz.ScopeOrganization},
		{"organization_subject_mapping:read", authz.ScopeOrganization},
		{"organization_subject_mapping:write", authz.ScopeOrganization},
		{"organization_subject_mapping:delete", authz.ScopeOrganization},
		{"organization_user:read", authz.ScopeOrganization},
		{"organization_user:write", authz.ScopeOrganization},
		{"organization_support:read", authz.ScopeOrganization},
		{"organization_support:open", authz.ScopeOrganization},
		{"organization_credential:read", authz.ScopeOrganization},
		{"organization_credential:revoke", authz.ScopeOrganization},
		{"organization_grant:read", authz.ScopeOrganization},
		{"organization_grant:write", authz.ScopeOrganization},
		{"organization_limit:read", authz.ScopeOrganization},
		{"organization_limit:write", authz.ScopeOrganization},
		{"organization_limit:delete", authz.ScopeOrganization},
		{"organization_usage:read", authz.ScopeOrganization},
		{"platform_usage:read", authz.ScopePlatform},
		{"organization_event:read", authz.ScopeOrganization},
		{"organization_event:write", authz.ScopeOrganization},
		{"organization_signin_provider:read", authz.ScopeOrganization},
		{"organization_signin_provider:write", authz.ScopeOrganization},
		{"connection:read", authz.ScopeTenant},
		{"connection:write", authz.ScopeTenant},
		{"connection:rotate", authz.ScopeTenant},
		{"connection:delete", authz.ScopeTenant},
		{"connection:use", authz.ScopeTenant},
		{"organization_oauth_application:read", authz.ScopeOrganization},
		{"organization_oauth_application:write", authz.ScopeOrganization},
		{"connection_call:read", authz.ScopeTenant},
		{"tenant_connection:read", authz.ScopePlatform},
		{"tenant_connection:revoke", authz.ScopePlatform},
		{"organization_connection:read", authz.ScopeOrganization},
		{"organization_connection:revoke", authz.ScopeOrganization},
		{"pseudonymization:protect", authz.ScopeTenant},
		{"pseudonymization:restore", authz.ScopeTenant},
		{"pseudonymization:manage", authz.ScopeTenant},
		{"pseudonymization_policy:read", authz.ScopeTenant},
		{"pseudonymization_policy:write", authz.ScopeTenant},
		{"pseudonymization_policy:weaken", authz.ScopeTenant},
		{"pseudonymization:export", authz.ScopeTenant},
		{"organization_pseudonymization:manage", authz.ScopeOrganization},
	}
	got := authz.Catalogue()
	if len(got) != 128 {
		t.Fatalf("%d permissions, want 128 (the 62 before sprint 6.4, its five, the thirteen that sprint 13.1 adds, less the two issuer permissions, plus the nineteen of sprint 13.2 the nine of sprint 13.3 and the two of sprint 13.4, the twelve of the credential broker and the four of pseudonymization and the three of its policies and the one of its text export)", len(got))
	}
	re := regexp.MustCompile(`^[a-z_]+:[a-z_]+$`)
	seen := map[string]bool{}
	for i, p := range got {
		if p.Name != want[i].name || p.Scope != want[i].scope {
			t.Errorf("entry %d is %s/%s, want %s/%s", i, p.Name, p.Scope, want[i].name, want[i].scope)
		}
		if !re.MatchString(p.Name) || p.Description == "" || p.Scope == "" {
			t.Errorf("%+v is incomplete", p)
		}
		if seen[p.Name] {
			t.Errorf("%s is listed twice", p.Name)
		}
		seen[p.Name] = true
		l, ok := authz.Lookup(p.Name)
		if !ok || !reflect.DeepEqual(l, p) {
			t.Errorf("Lookup(%s) = %+v, %v", p.Name, l, ok)
		}
	}
	if _, ok := authz.Lookup("nope:nope"); ok {
		t.Error("Lookup found an unknown permission")
	}
	for name, c := range map[string]string{
		"IdentityRead": authz.IdentityRead, "TenantRead": authz.TenantRead, "TenantSuspend": authz.TenantSuspend,
		"PlatformKeyRead": authz.PlatformKeyRead, "PlatformKeyWrite": authz.PlatformKeyWrite, "PlatformKeyRevoke": authz.PlatformKeyRevoke,
		"ServiceAccountRead": authz.ServiceAccountRead, "ServiceAccountWrite": authz.ServiceAccountWrite,
		"VirtualKeyRead": authz.VirtualKeyRead, "VirtualKeyWrite": authz.VirtualKeyWrite, "VirtualKeyRevoke": authz.VirtualKeyRevoke,
		"ModelInvoke":    perm.ModelInvoke,
		"CredentialRead": perm.CredentialRead, "CredentialWrite": perm.CredentialWrite, "CredentialRotate": perm.CredentialRotate,
		"CredentialDelete": perm.CredentialDelete, "CredentialUse": perm.CredentialUse,
		"TenantCredentialRead": perm.TenantCredentialRead, "TenantCredentialRevoke": perm.TenantCredentialRevoke,
		"CatalogRead": perm.CatalogRead, "CatalogWrite": perm.CatalogWrite, "CatalogPrice": perm.CatalogPrice,
		"ModelRead": perm.ModelRead, "ModelRestrict": perm.ModelRestrict, "UsageRead": perm.UsageRead,
	} {
		if _, ok := authz.Lookup(c); !ok {
			t.Errorf("constant %s = %q is not in the catalogue", name, c)
		}
	}
}

// TestRoles is T-202 (changed in sprint 2.1: T-309, the three roles with the permissions of
// sprint 2.1, section 5.5; changed in sprint 2.2: T-382, section 5.9: platform-admin gains the
// three platform catalogue permissions, tenant-admin the two tenant ones, inference nothing).
func TestRoles(t *testing.T) {
	platform := []string{authz.IdentityRead, authz.TenantRead, authz.TenantSuspend, authz.PlatformKeyRead, authz.PlatformKeyWrite, authz.PlatformKeyRevoke,
		perm.TenantCredentialRead, perm.TenantCredentialRevoke, perm.CatalogRead, perm.CatalogWrite, perm.CatalogPrice, authz.MetricsRead,
		authz.PlatformIssuerRead, authz.PlatformIssuerWrite, authz.PlatformIssuerDelete, authz.PlatformServiceAccountRead, authz.PlatformServiceAccountWrite, authz.PlatformSubjectMappingRead, authz.PlatformSubjectMappingWrite, authz.PlatformSubjectMappingDelete, perm.PlatformLimitRead, perm.PlatformLimitWrite, perm.PlatformLimitDelete, perm.PlatformUsageRead, authz.UserRead, authz.UserWrite,
		authz.TenantSupportOpen, authz.TenantSupportRead, authz.PlatformAuditRead, authz.TenantDelete, authz.KEKRead, authz.PlatformEventRead,
		authz.OrganizationDelete, authz.OrganizationSuspend, authz.OrganizationWrite, authz.PlatformOrganizationRead, authz.KEKRotate,
		"tenant_connection:read", "tenant_connection:revoke"}
	tenantAll := []string{psperm.Export, psperm.Protect, psperm.Restore, psperm.Manage, psperm.PolicyRead, psperm.PolicyWrite, psperm.PolicyWeaken, authz.IdentityRead, authz.ServiceAccountRead, authz.ServiceAccountWrite, authz.MemberRead, authz.MemberWrite, authz.VirtualKeyRead, authz.VirtualKeyWrite, authz.VirtualKeyRevoke, perm.ModelInvoke,
		perm.CredentialRead, perm.CredentialWrite, perm.CredentialRotate, perm.CredentialDelete, perm.CredentialUse, perm.ModelRead, perm.ModelRestrict, perm.UsageRead,
		authz.TokenIssuerRead, authz.SubjectMappingRead, authz.SubjectMappingWrite, authz.SubjectMappingDelete, perm.LimitRead, perm.LimitWrite, perm.LimitDelete,
		perm.PriceListRead, perm.PriceListWrite, perm.PriceListDelete,
		authz.RoleRead, authz.RoleWrite, authz.RoleDelete, authz.SupportActionRead, perm.TenantSettingWrite, authz.AuditRead,
		authz.EventDestinationRead, authz.EventDestinationWrite, authz.EventDestinationDelete, authz.EventRead,
		brokerperm.Read, brokerperm.Write, brokerperm.Rotate, brokerperm.Delete, brokerperm.Use, "connection_call:read"}
	want := []struct {
		name  string
		scope authz.Scope
		perm  []string
	}{
		{authz.RolePlatformAdmin, authz.ScopePlatform, platform},
		{authz.RoleTenantAdmin, authz.ScopeTenant, tenantAll},
		{perm.RoleInference, authz.ScopeTenant, []string{perm.ModelInvoke, perm.CredentialUse}},
	}
	roles := authz.Roles()
	if len(roles) != 16 {
		t.Fatalf("%d roles, want 16 (the three of sprint 1.3, the seven of sprint 4.3, the three of sprint 13.1, connection-user, pseudonymization-user and platform-metrics)", len(roles))
	}
	byName := map[string]authz.Role{}
	for _, r := range roles {
		byName[r.Name] = r
	}
	for _, w := range want {
		r := byName[w.name]
		exp := append([]string(nil), w.perm...)
		sort.Strings(exp)
		if r.Name != w.name || r.Scope != w.scope || !reflect.DeepEqual(r.Permissions, exp) || r.Description == "" {
			t.Errorf("role %s = %+v, want %s %s %v", w.name, r, w.name, w.scope, exp)
		}
		for _, p := range r.Permissions {
			perm, ok := authz.Lookup(p)
			if !ok {
				t.Errorf("%s: %s is not in the catalogue", r.Name, p)
				continue
			}
			switch {
			case r.Scope == authz.ScopePlatform && perm.Scope == authz.ScopeTenant:
				t.Errorf("%s holds the tenant permission %s", r.Name, p)
			case r.Scope == authz.ScopeTenant && perm.Scope == authz.ScopePlatform:
				t.Errorf("%s holds the platform permission %s", r.Name, p)
			}
		}
		got, ok := authz.RoleByName(w.name)
		if !ok || !reflect.DeepEqual(got, r) {
			t.Errorf("RoleByName(%s) = %+v, %v", w.name, got, ok)
		}
	}
	if _, ok := authz.RoleByName("ghost"); ok {
		t.Error("RoleByName found a role that does not exist")
	}
	// The returned slices are copies.
	for i := range roles {
		switch roles[i].Name {
		case perm.RoleInference:
			roles[i].Permissions[0] = "changed:changed"
		case authz.RolePlatformAdmin:
			roles[i].Name = "changed"
		}
	}
	again := authz.Roles()
	if byNameOf(again, perm.RoleInference).Permissions[0] != perm.CredentialUse || byNameOf(again, authz.RolePlatformAdmin).Name != authz.RolePlatformAdmin {
		t.Error("changing a returned slice changed the next call")
	}
}

func byNameOf(roles []authz.Role, name string) authz.Role {
	for _, r := range roles {
		if r.Name == name {
			return r
		}
	}
	return authz.Role{}
}

// TestDecide is T-203.
func TestDecide(t *testing.T) {
	a, b := id(1), id(2)
	admin := []string{authz.RoleTenantAdmin}
	platform := authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{authz.RolePlatformAdmin}}
	cases := []struct {
		name string
		p    authz.Principal
		perm string
		tgt  authz.Target
		want authz.Decision
	}{
		{"unknown permission", platform, "nope:nope", authz.Target{}, authz.Deny},
		{"unknown permission, tenant admin", sa(a, tenant.StateActive, admin, nil), "tenant:destroy", authz.Target{TenantID: a}, authz.Deny},
		{"platform permission, platform principal", platform, authz.TenantRead, authz.Target{}, authz.Allow},
		{"platform permission, platform principal ignores the target", platform, authz.TenantSuspend, authz.Target{TenantID: b}, authz.Allow},
		{"platform permission, tenant principal", sa(a, tenant.StateActive, admin, nil), authz.TenantRead, authz.Target{}, authz.Deny},
		{"platform permission without the role", authz.Principal{Kind: authz.KindPlatform}, authz.TenantRead, authz.Target{}, authz.Deny},
		{"platform permission with an unknown role", authz.Principal{Kind: authz.KindPlatform, Roles: []string{"root"}}, authz.TenantRead, authz.Target{}, authz.Deny},
		{"tenant permission, platform principal", platform, authz.ServiceAccountRead, authz.Target{TenantID: a}, authz.Deny},
		{"tenant permission, platform principal, no target", platform, perm.ModelInvoke, authz.Target{}, authz.Deny},
		{"zero tenant principal", sa(tenant.ID{}, tenant.StateActive, admin, nil), authz.ServiceAccountRead, authz.Target{TenantID: a}, authz.Deny},
		{"zero tenant principal, self", sa(tenant.ID{}, tenant.StateActive, admin, nil), authz.IdentityRead, authz.Target{}, authz.Deny},
		{"zero target", sa(a, tenant.StateActive, admin, nil), authz.ServiceAccountRead, authz.Target{}, authz.Deny},
		{"other tenant, with the permission", sa(a, tenant.StateActive, admin, nil), authz.ServiceAccountRead, authz.Target{TenantID: b}, authz.DenyNotFound},
		{"other tenant, without the permission", sa(a, tenant.StateActive, []string{perm.RoleInference}, nil), authz.ServiceAccountRead, authz.Target{TenantID: b}, authz.DenyNotFound},
		{"own tenant, with the permission", sa(a, tenant.StateActive, admin, nil), authz.ServiceAccountRead, authz.Target{TenantID: a}, authz.Allow},
		{"own tenant, without the permission", sa(a, tenant.StateActive, []string{perm.RoleInference}, nil), authz.ServiceAccountRead, authz.Target{TenantID: a}, authz.Deny},
		{"inference role invokes", sa(a, tenant.StateActive, []string{perm.RoleInference}, nil), perm.ModelInvoke, authz.Target{TenantID: a}, authz.Allow},
		{"scopes exclude the permission", sa(a, tenant.StateActive, admin, []string{authz.VirtualKeyRead}), perm.ModelInvoke, authz.Target{TenantID: a}, authz.Deny},
		{"scopes include the permission", sa(a, tenant.StateActive, admin, []string{authz.VirtualKeyRead}), authz.VirtualKeyRead, authz.Target{TenantID: a}, authz.Allow},
		{"credential permission, tenant admin", sa(a, tenant.StateActive, admin, nil), perm.CredentialRotate, authz.Target{TenantID: a}, authz.Allow},
		{"credential permission, other tenant", sa(a, tenant.StateActive, admin, nil), perm.CredentialRead, authz.Target{TenantID: b}, authz.DenyNotFound},
		{"credential use, inference", sa(a, tenant.StateActive, []string{perm.RoleInference}, nil), perm.CredentialUse, authz.Target{TenantID: a}, authz.Allow},
		{"credential read, inference", sa(a, tenant.StateActive, []string{perm.RoleInference}, nil), perm.CredentialRead, authz.Target{TenantID: a}, authz.Deny},
		{"credential use, scoped to model:invoke only", sa(a, tenant.StateActive, []string{perm.RoleInference}, []string{perm.ModelInvoke}), perm.CredentialUse, authz.Target{TenantID: a}, authz.Deny},
		{"credential permission, platform principal", platform, perm.CredentialRead, authz.Target{TenantID: a}, authz.Deny},
		{"tenant credential permission, platform principal", platform, perm.TenantCredentialRevoke, authz.Target{}, authz.Allow},
		{"tenant credential permission, tenant admin", sa(a, tenant.StateActive, admin, nil), perm.TenantCredentialRead, authz.Target{}, authz.Deny},
		{"catalogue write, platform principal", platform, perm.CatalogWrite, authz.Target{}, authz.Allow},
		{"catalogue price, platform principal", platform, perm.CatalogPrice, authz.Target{TenantID: a}, authz.Allow},
		{"catalogue read, tenant admin", sa(a, tenant.StateActive, admin, nil), perm.CatalogRead, authz.Target{}, authz.Deny},
		{"catalogue write, tenant admin, own tenant", sa(a, tenant.StateActive, admin, nil), perm.CatalogWrite, authz.Target{TenantID: a}, authz.Deny},
		{"model read, tenant admin", sa(a, tenant.StateActive, admin, nil), perm.ModelRead, authz.Target{TenantID: a}, authz.Allow},
		{"model restrict, tenant admin", sa(a, tenant.StateActive, admin, nil), perm.ModelRestrict, authz.Target{TenantID: a}, authz.Allow},
		{"model restrict, other tenant", sa(a, tenant.StateActive, admin, nil), perm.ModelRestrict, authz.Target{TenantID: b}, authz.DenyNotFound},
		{"model read, inference", sa(a, tenant.StateActive, []string{perm.RoleInference}, nil), perm.ModelRead, authz.Target{TenantID: a}, authz.Deny},
		{"model restrict, scoped to model:read", sa(a, tenant.StateActive, admin, []string{perm.ModelRead}), perm.ModelRestrict, authz.Target{TenantID: a}, authz.Deny},
		{"model read, platform principal", platform, perm.ModelRead, authz.Target{TenantID: a}, authz.Deny},
		{"model restrict, suspended tenant", sa(a, tenant.StateSuspended, admin, nil), perm.ModelRestrict, authz.Target{TenantID: a}, authz.DenyTenantState},
		{"self permission", sa(a, tenant.StateActive, admin, nil), authz.IdentityRead, authz.Target{}, authz.Allow},
		{"self permission without the role", sa(a, tenant.StateActive, nil, nil), authz.IdentityRead, authz.Target{}, authz.Deny},
		{"self permission, platform", platform, authz.IdentityRead, authz.Target{}, authz.Allow},
		{"self permission, scopes exclude it", sa(a, tenant.StateActive, admin, []string{authz.VirtualKeyRead}), authz.IdentityRead, authz.Target{}, authz.Deny},
	}
	for _, s := range []tenant.State{tenant.StateProvisioning, tenant.StateSuspended, tenant.StateDeleting, tenant.StateDeleted} {
		cases = append(cases,
			struct {
				name string
				p    authz.Principal
				perm string
				tgt  authz.Target
				want authz.Decision
			}{"state " + string(s), sa(a, s, admin, nil), authz.ServiceAccountRead, authz.Target{TenantID: a}, authz.DenyTenantState},
			struct {
				name string
				p    authz.Principal
				perm string
				tgt  authz.Target
				want authz.Decision
			}{"state " + string(s) + ", self", sa(a, s, admin, nil), authz.IdentityRead, authz.Target{}, authz.DenyTenantState},
			struct {
				name string
				p    authz.Principal
				perm string
				tgt  authz.Target
				want authz.Decision
			}{"state " + string(s) + ", other tenant", sa(a, s, admin, nil), authz.ServiceAccountRead, authz.Target{TenantID: b}, authz.DenyTenantState},
		)
	}
	for _, c := range cases {
		if got := authz.Decide(c.p, c.perm, c.tgt); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
	if authz.Deny != 0 {
		t.Error("the zero value of Decision must be Deny")
	}
}

// TestEffective is T-204.
func TestEffective(t *testing.T) {
	cases := []struct {
		name string
		p    authz.Principal
		want []string
	}{
		{"union of roles", sa(id(1), tenant.StateActive, []string{perm.RoleInference, authz.RoleTenantAdmin}, nil),
			[]string{authz.AuditRead, brokerperm.Delete, brokerperm.Read, brokerperm.Rotate, brokerperm.Use, brokerperm.Write, brokerperm.CallRead, perm.CredentialDelete, perm.CredentialRead, perm.CredentialRotate, perm.CredentialUse, perm.CredentialWrite, authz.EventRead, authz.EventDestinationDelete, authz.EventDestinationRead, authz.EventDestinationWrite, authz.IdentityRead, perm.LimitDelete, perm.LimitRead, perm.LimitWrite, authz.MemberRead, authz.MemberWrite, perm.ModelInvoke,
				perm.ModelRead, perm.ModelRestrict, perm.PriceListDelete, perm.PriceListRead, perm.PriceListWrite, psperm.Export, psperm.Manage, psperm.Protect, psperm.Restore, psperm.PolicyRead, psperm.PolicyWeaken, psperm.PolicyWrite, authz.RoleDelete, authz.RoleRead, authz.RoleWrite, authz.ServiceAccountRead, authz.ServiceAccountWrite, authz.SubjectMappingDelete, authz.SubjectMappingRead, authz.SubjectMappingWrite,
				authz.SupportActionRead, perm.TenantSettingWrite,
				authz.TokenIssuerRead, perm.UsageRead, authz.VirtualKeyRead, authz.VirtualKeyRevoke, authz.VirtualKeyWrite}},
		{"scopes intersect", sa(id(1), tenant.StateActive, []string{authz.RoleTenantAdmin}, []string{authz.VirtualKeyRead, "tenant:read", perm.ModelInvoke}),
			[]string{perm.ModelInvoke, authz.VirtualKeyRead}},
		{"unknown role", sa(id(1), tenant.StateActive, []string{"ghost"}, nil), nil},
		{"role of the other kind", sa(id(1), tenant.StateActive, []string{authz.RolePlatformAdmin}, nil), nil},
		{"platform role on a platform principal", authz.Principal{Kind: authz.KindPlatform, Roles: []string{authz.RolePlatformAdmin, perm.RoleInference}},
			[]string{perm.CatalogPrice, perm.CatalogRead, perm.CatalogWrite, authz.IdentityRead, authz.KEKRead, authz.KEKRotate, authz.MetricsRead,
				authz.OrganizationDelete, authz.OrganizationSuspend, authz.OrganizationWrite, authz.PlatformAuditRead, authz.PlatformEventRead,
				authz.PlatformIssuerDelete, authz.PlatformIssuerRead, authz.PlatformIssuerWrite, authz.PlatformKeyRead, authz.PlatformKeyRevoke, authz.PlatformKeyWrite,
				perm.PlatformLimitDelete, perm.PlatformLimitRead, perm.PlatformLimitWrite, authz.PlatformOrganizationRead, authz.PlatformServiceAccountRead, authz.PlatformServiceAccountWrite, authz.PlatformSubjectMappingDelete, authz.PlatformSubjectMappingRead, authz.PlatformSubjectMappingWrite, perm.PlatformUsageRead,
				authz.TenantDelete, authz.TenantRead, authz.TenantSuspend, brokerperm.TenantConnectionRead, brokerperm.TenantConnectionRevoke, perm.TenantCredentialRead, perm.TenantCredentialRevoke, authz.TenantSupportOpen, authz.TenantSupportRead, authz.UserRead, authz.UserWrite}},
		{"nil scopes are no restriction", sa(id(1), tenant.StateActive, []string{perm.RoleInference}, nil), []string{perm.CredentialUse, perm.ModelInvoke}},
		{"empty scopes are a restriction to nothing", sa(id(1), tenant.StateActive, []string{perm.RoleInference}, []string{}), nil},
		{"duplicate roles", sa(id(1), tenant.StateActive, []string{perm.RoleInference, perm.RoleInference}, nil), []string{perm.CredentialUse, perm.ModelInvoke}},
	}
	for _, c := range cases {
		got := c.p.Effective()
		if len(got) == 0 && len(c.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestContext(t *testing.T) {
	if _, ok := authz.FromContext(context.Background()); ok {
		t.Error("an empty context holds a principal")
	}
	p := sa(id(1), tenant.StateActive, []string{perm.RoleInference}, nil)
	got, ok := authz.FromContext(authz.WithPrincipal(context.Background(), p))
	if !ok || !reflect.DeepEqual(got, p) {
		t.Errorf("FromContext = %+v, %v", got, ok)
	}
	if errors.Is(authz.ErrUnauthenticated, authz.ErrUnavailable) || authz.ErrUnauthenticated.Error() == "" || authz.ErrUnavailable.Error() == "" {
		t.Error("the two errors must be distinct")
	}
}

// TestUsageRead is T-548: usage:read is in the catalogue at tenant scope with its text, tenant-admin
// holds it and no other role does, and Decide treats it as any tenant permission.
func TestUsageRead(t *testing.T) {
	p, ok := authz.Lookup(perm.UsageRead)
	if !ok || p.Name != "usage:read" || perm.UsageRead != "usage:read" || p.Scope != authz.ScopeTenant || p.Description != "Listing the tenant's usage records" {
		t.Fatalf("usage:read: %+v %v", p, ok)
	}
	count := 0
	for _, c := range authz.Catalogue() {
		if c.Name == perm.UsageRead {
			count++
		}
	}
	if count != 1 {
		t.Errorf("usage:read is listed %d times", count)
	}
	holders := map[string]bool{}
	for _, r := range authz.Roles() {
		for _, name := range r.Permissions {
			if name == perm.UsageRead {
				holders[r.Name] = true
			}
		}
	}
	// Sprint 4.3: the roles that read usage are the owner, the administrator, the usage viewer, the
	// developer and the read-only role (sprint 4.3, section 5.2).
	wantHolders := map[string]bool{authz.RoleOwner: true, authz.RoleTenantAdmin: true, perm.RoleUsageViewer: true, authz.RoleDeveloper: true, authz.RoleReadOnly: true}
	if !reflect.DeepEqual(holders, wantHolders) {
		t.Errorf("usage:read is held by %v, want %v", holders, wantHolders)
	}

	a, b := id(1), id(2)
	for _, c := range []struct {
		name string
		p    authz.Principal
		tgt  authz.Target
		want authz.Decision
	}{
		{"tenant admin, own tenant", sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, nil), authz.Target{TenantID: a}, authz.Allow},
		{"tenant admin, another tenant", sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, nil), authz.Target{TenantID: b}, authz.DenyNotFound},
		{"tenant admin, suspended", sa(a, tenant.StateSuspended, []string{authz.RoleTenantAdmin}, nil), authz.Target{TenantID: a}, authz.DenyTenantState},
		{"inference", sa(a, tenant.StateActive, []string{perm.RoleInference}, nil), authz.Target{TenantID: a}, authz.Deny},
		{"platform admin", authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{authz.RolePlatformAdmin}}, authz.Target{TenantID: a}, authz.Deny},
		{"a key scoped to model:read", sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, []string{perm.ModelRead}), authz.Target{TenantID: a}, authz.Deny},
		{"a key scoped to usage:read", sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, []string{perm.UsageRead}), authz.Target{TenantID: a}, authz.Allow},
	} {
		if got := authz.Decide(c.p, perm.UsageRead, c.tgt); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestLimitPermissions is T-683: the six permissions of sprint 5.2 with their scopes, the two roles
// that hold them, and the role inference unchanged.
func TestLimitPermissions(t *testing.T) {
	tenantPerms := []string{perm.LimitRead, perm.LimitWrite, perm.LimitDelete}
	platformPerms := []string{perm.PlatformLimitRead, perm.PlatformLimitWrite, perm.PlatformLimitDelete}
	for name, scope := range map[string]authz.Scope{
		"limit:read": authz.ScopeTenant, "limit:write": authz.ScopeTenant, "limit:delete": authz.ScopeTenant,
		"platform_limit:read": authz.ScopePlatform, "platform_limit:write": authz.ScopePlatform, "platform_limit:delete": authz.ScopePlatform,
	} {
		p, ok := authz.Lookup(name)
		if !ok || p.Scope != scope || p.Description == "" {
			t.Errorf("%s: %+v %v, want scope %s and a description", name, p, ok, scope)
		}
	}
	for _, c := range []struct {
		role string
		has  []string
		not  []string
	}{
		{authz.RoleTenantAdmin, tenantPerms, platformPerms},
		{authz.RolePlatformAdmin, platformPerms, tenantPerms},
		{perm.RoleInference, nil, append(append([]string(nil), tenantPerms...), platformPerms...)},
	} {
		r, ok := authz.RoleByName(c.role)
		if !ok {
			t.Fatalf("no role %s", c.role)
		}
		held := map[string]bool{}
		for _, p := range r.Permissions {
			held[p] = true
		}
		for _, p := range c.has {
			if !held[p] {
				t.Errorf("%s lacks %s", c.role, p)
			}
		}
		for _, p := range c.not {
			if held[p] {
				t.Errorf("%s holds %s", c.role, p)
			}
		}
	}
	if r, _ := authz.RoleByName(perm.RoleInference); !reflect.DeepEqual(r.Permissions, []string{perm.CredentialUse, perm.ModelInvoke}) {
		t.Errorf("inference holds %v, want credential:use and model:invoke only", r.Permissions)
	}

	a, b := id(1), id(2)
	admin := sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, nil)
	platform := authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{authz.RolePlatformAdmin}}
	for _, p := range tenantPerms {
		if d := authz.Decide(admin, p, authz.Target{TenantID: a}); d != authz.Allow {
			t.Errorf("tenant admin, %s, own tenant: %v", p, d)
		}
		if d := authz.Decide(admin, p, authz.Target{TenantID: b}); d != authz.DenyNotFound {
			t.Errorf("tenant admin, %s, another tenant: %v", p, d)
		}
		if d := authz.Decide(platform, p, authz.Target{TenantID: a}); d != authz.Deny {
			t.Errorf("platform admin, %s: %v, want a refusal", p, d)
		}
		if d := authz.Decide(sa(a, tenant.StateActive, []string{perm.RoleInference}, nil), p, authz.Target{TenantID: a}); d != authz.Deny {
			t.Errorf("inference, %s: %v", p, d)
		}
		if d := authz.Decide(sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, []string{authz.VirtualKeyRead}), p, authz.Target{TenantID: a}); d != authz.Deny {
			t.Errorf("a key scoped without %s: %v", p, d)
		}
	}
	for _, p := range platformPerms {
		if d := authz.Decide(platform, p, authz.Target{}); d != authz.Allow {
			t.Errorf("platform admin, %s: %v", p, d)
		}
		if d := authz.Decide(admin, p, authz.Target{TenantID: a}); d != authz.Deny {
			t.Errorf("tenant admin, %s: %v, want a refusal", p, d)
		}
	}
}

// TestPriceListPermissions is T-753: the three permissions of sprint 5.4 have tenant scope and their
// texts; tenant-admin holds them; platform-admin and inference hold none.
func TestPriceListPermissions(t *testing.T) {
	want := map[string]string{
		perm.PriceListRead:   "Reading the tenant's price lists and their versions, and the tenant's active currency",
		perm.PriceListWrite:  "Adding a price version to one of the tenant's price lists",
		perm.PriceListDelete: "Removing a price version of the tenant's lists that has not started",
	}
	for name, text := range want {
		p, ok := authz.Lookup(name)
		if !ok || p.Scope != authz.ScopeTenant || p.Description != text {
			t.Errorf("%s: %+v (found %v), want tenant scope and %q", name, p, ok, text)
		}
	}
	for _, r := range authz.Roles() {
		held := 0
		for _, perm := range r.Permissions {
			if _, ok := want[perm]; ok {
				held++
			}
		}
		switch r.Name {
		case authz.RoleTenantAdmin, authz.RoleOwner:
			if held != 3 {
				t.Errorf("%s holds %d of the three", r.Name, held)
			}
		case perm.RoleUsageViewer, authz.RoleReadOnly:
			if held != 1 {
				t.Errorf("%s holds %d price list permissions, want price_list:read", r.Name, held)
			}
		default:
			if held != 0 {
				t.Errorf("%s holds %d price list permissions", r.Name, held)
			}
		}
	}
}

// TestSettingDescriptions: the time zone and the active currency are set with tenant_setting:write
// (D-1), so the descriptions of limit:write and price_list:write do not offer them.
func TestSettingDescriptions(t *testing.T) {
	for _, name := range []string{perm.LimitWrite, perm.PriceListWrite} {
		p, _ := authz.Lookup(name)
		for _, word := range []string{"time zone", "currency"} {
			if strings.Contains(p.Description, word) {
				t.Errorf("%s: %q names the %s, which tenant_setting:write sets", name, p.Description, word)
			}
		}
	}
	p, _ := authz.Lookup(perm.TenantSettingWrite)
	for _, word := range []string{"time zone", "currency"} {
		if !strings.Contains(p.Description, word) {
			t.Errorf("%s: %q does not name the %s", perm.TenantSettingWrite, p.Description, word)
		}
	}
}

// TestMetricsPermission is T-926: metrics:read is a platform permission without attributes, held by
// platform-admin, platform-auditor and platform-metrics only, the last of which holds nothing else; a tenant principal of any role is refused; a platform key
// can be scoped to it.
func TestMetricsPermission(t *testing.T) {
	p, ok := authz.Lookup(authz.MetricsRead)
	if !ok || authz.MetricsRead != "metrics:read" {
		t.Fatalf("metrics:read is not in the catalogue: %+v %v", p, ok)
	}
	if p.Scope != authz.ScopePlatform || p.InTenant || p.Support || p.Description == "" {
		t.Errorf("metrics:read is %+v, want a platform permission with a description and no attribute", p)
	}

	var holders []string
	for _, r := range authz.Roles() {
		for _, perm := range r.Permissions {
			if perm == authz.MetricsRead {
				holders = append(holders, r.Name)
			}
		}
	}
	if want := []string{authz.RolePlatformAdmin, authz.RolePlatformAuditor, authz.RolePlatformMetrics}; !equalSets(holders, want) {
		t.Errorf("the roles holding metrics:read are %v, want %v only", holders, want)
	}

	a := id(1)
	for _, r := range authz.Roles() {
		if r.Scope != authz.ScopeTenant {
			continue
		}
		if d := authz.Decide(sa(a, tenant.StateActive, []string{r.Name}, nil), authz.MetricsRead, authz.Target{}); d == authz.Allow {
			t.Errorf("a tenant principal with the role %s may read the metrics", r.Name)
		}
		if d := authz.Decide(sa(a, tenant.StateActive, []string{r.Name}, nil), authz.MetricsRead, authz.Target{TenantID: a}); d == authz.Allow {
			t.Errorf("a tenant principal with the role %s may read the metrics of its tenant", r.Name)
		}
	}
	scraper := authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{authz.RolePlatformMetrics}}
	for _, other := range authz.Catalogue() {
		for _, target := range []authz.Target{{}, {TenantID: a}} {
			if other.Name != authz.MetricsRead && authz.Decide(scraper, other.Name, target) == authz.Allow {
				t.Errorf("platform-metrics may do %s", other.Name)
			}
		}
	}
	for _, role := range []string{authz.RolePlatformAdmin, authz.RolePlatformAuditor, authz.RolePlatformMetrics} {
		if d := authz.Decide(authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{role}}, authz.MetricsRead, authz.Target{}); d != authz.Allow {
			t.Errorf("%s: %v, want Allow", role, d)
		}
	}
	if d := authz.Decide(authz.Principal{Kind: authz.KindPlatform, ID: "p"}, authz.MetricsRead, authz.Target{}); d == authz.Allow {
		t.Error("a platform principal without a role may read the metrics")
	}

	// A platform key scoped to the permission alone holds it; scoped to another, it does not.
	admin := authz.Principal{Kind: authz.KindPlatform, ID: "p", Roles: []string{authz.RolePlatformAdmin}}
	scoped := admin
	scoped.Scopes = []string{authz.MetricsRead}
	if d := authz.Decide(scoped, authz.MetricsRead, authz.Target{}); d != authz.Allow {
		t.Errorf("a key scoped to metrics:read: %v", d)
	}
	if d := authz.Decide(scoped, authz.TenantRead, authz.Target{}); d == authz.Allow {
		t.Errorf("a key scoped to metrics:read reads tenants: %v", d)
	}
	other := admin
	other.Scopes = []string{perm.CatalogRead}
	if d := authz.Decide(other, authz.MetricsRead, authz.Target{}); d == authz.Allow {
		t.Errorf("a key scoped to catalog:read reads the metrics: %v", d)
	}
}

func equalSets(a, b []string) bool {
	x, y := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	return reflect.DeepEqual(x, y)
}
