package authz_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
)

// TestIssuerPermissions is T-591: the nine permissions of sprint 4.1 with their scopes, who holds
// them, and that a principal that came from a token decides like one that came from a key.
func TestIssuerPermissions(t *testing.T) {
	want := []struct {
		name  string
		scope authz.Scope
	}{
		{authz.TokenIssuerRead, authz.ScopeTenant}, {authz.TokenIssuerWrite, authz.ScopeTenant}, {authz.TokenIssuerDelete, authz.ScopeTenant},
		{authz.SubjectMappingRead, authz.ScopeTenant}, {authz.SubjectMappingWrite, authz.ScopeTenant}, {authz.SubjectMappingDelete, authz.ScopeTenant},
		{authz.PlatformIssuerRead, authz.ScopePlatform}, {authz.PlatformIssuerWrite, authz.ScopePlatform}, {authz.PlatformIssuerDelete, authz.ScopePlatform},
	}
	names := map[string]string{
		authz.TokenIssuerRead: "token_issuer:read", authz.TokenIssuerWrite: "token_issuer:write", authz.TokenIssuerDelete: "token_issuer:delete",
		authz.SubjectMappingRead: "subject_mapping:read", authz.SubjectMappingWrite: "subject_mapping:write", authz.SubjectMappingDelete: "subject_mapping:delete",
		authz.PlatformIssuerRead: "platform_issuer:read", authz.PlatformIssuerWrite: "platform_issuer:write", authz.PlatformIssuerDelete: "platform_issuer:delete",
	}

	t.Run("nine permissions with their scopes, after usage:read, in this order", func(t *testing.T) {
		cat := authz.Catalogue()
		first := -1
		for i, p := range cat {
			if p.Name == perm.UsageRead {
				first = i + 1
			}
		}
		if first < 0 || len(cat) < first+9 {
			t.Fatalf("%d permissions, usage:read at %d: the nine do not follow it", len(cat), first)
		}
		for i, w := range want {
			p := cat[first+i]
			if p.Name != names[w.name] || p.Scope != w.scope || p.Description == "" {
				t.Errorf("entry %d is %+v, want %s with scope %s and a description", first+i, p, names[w.name], w.scope)
			}
			if got, ok := authz.Lookup(names[w.name]); !ok || got.Scope != w.scope {
				t.Errorf("Lookup(%s) = %+v %v", names[w.name], got, ok)
			}
		}
	})

	t.Run("the descriptions say what the permission gives", func(t *testing.T) {
		p, _ := authz.Lookup(authz.SubjectMappingWrite)
		if !strings.Contains(strings.ToLower(p.Description), "service account") || !strings.Contains(strings.ToLower(p.Description), "all its roles") {
			t.Errorf("subject_mapping:write says %q: it must say that it gives a token subject all the roles of a service account", p.Description)
		}
		d, _ := authz.Lookup(authz.PlatformIssuerDelete)
		if !strings.Contains(d.Description, "tenant list") || !strings.Contains(d.Description, "subject mappings") {
			t.Errorf("platform_issuer:delete says %q", d.Description)
		}
	})

	t.Run("who holds them", func(t *testing.T) {
		roles := map[string]authz.Role{}
		for _, r := range authz.Roles() {
			roles[r.Name] = r
		}
		has := func(role string, perm string) bool {
			for _, p := range roles[role].Permissions {
				if p == perm {
					return true
				}
			}
			return false
		}
		for _, w := range want {
			tenantAdmin, platformAdmin, inference := has(authz.RoleTenantAdmin, w.name), has(authz.RolePlatformAdmin, w.name), has(authz.RoleInference, w.name)
			switch w.scope {
			case authz.ScopeTenant:
				if !tenantAdmin || platformAdmin || inference {
					t.Errorf("%s: tenant-admin %v, platform-admin %v, inference %v, want true, false, false", w.name, tenantAdmin, platformAdmin, inference)
				}
			case authz.ScopePlatform:
				if tenantAdmin || !platformAdmin || inference {
					t.Errorf("%s: tenant-admin %v, platform-admin %v, inference %v, want false, true, false", w.name, tenantAdmin, platformAdmin, inference)
				}
			}
		}
		if n := len(roles); n != 13 {
			t.Errorf("%d built-in roles: sprint 13.1 makes thirteen", n)
		}
	})

	t.Run("a token principal decides as a service account", func(t *testing.T) {
		a, b := id(1), id(2)
		token := sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, nil)
		token.KeyID, token.IssuerID, token.Subject = "0192f0f0-0000-7000-8000-0000000000c1", "0192f0f0-0000-7000-8000-0000000000a1", "workload"
		key := sa(a, tenant.StateActive, []string{authz.RoleTenantAdmin}, nil)
		for _, w := range want {
			tgt := authz.Target{}
			if w.scope == authz.ScopeTenant {
				tgt = authz.Target{TenantID: a}
			}
			if authz.Decide(token, names[w.name], tgt) != authz.Decide(key, names[w.name], tgt) {
				t.Errorf("%s: a token principal and a key principal decide differently", names[w.name])
			}
		}
		if authz.Decide(token, names[authz.TokenIssuerRead], authz.Target{TenantID: a}) != authz.Allow {
			t.Error("a tenant-admin token principal cannot read its issuers")
		}
		if authz.Decide(token, names[authz.TokenIssuerRead], authz.Target{TenantID: b}) != authz.DenyNotFound {
			t.Error("another tenant's issuers are not a 404")
		}
		if authz.Decide(token, names[authz.PlatformIssuerRead], authz.Target{}) != authz.Deny {
			t.Error("a tenant principal reads platform issuers")
		}
		inference := sa(a, tenant.StateActive, []string{authz.RoleInference}, nil)
		inference.IssuerID, inference.Subject = token.IssuerID, token.Subject
		for _, w := range want {
			if authz.Decide(inference, names[w.name], authz.Target{TenantID: a}) == authz.Allow {
				t.Errorf("an inference principal holds %s", names[w.name])
			}
		}
		if authz.Decide(inference, perm.ModelInvoke, authz.Target{TenantID: a}) != authz.Allow {
			t.Error("a token principal with the role inference cannot invoke a model")
		}
		// A suspended tenant is a decision, not an authentication failure.
		suspended := sa(a, tenant.StateSuspended, []string{authz.RoleInference}, nil)
		suspended.IssuerID = token.IssuerID
		if got := authz.Decide(suspended, perm.ModelInvoke, authz.Target{TenantID: a}); got != authz.DenyTenantState {
			t.Errorf("a token principal of a suspended tenant: %v, want DenyTenantState", got)
		}
		// A token principal has no scope list and no model list: Effective is the union of its roles.
		if eff := inference.Effective(); len(eff) != 2 {
			t.Errorf("effective permissions of a token principal with the role inference: %v", eff)
		}
	})

	t.Run("the permission reference lists them", func(t *testing.T) {
		root := repoRoot(t)
		b, err := os.ReadFile(filepath.Join(root, "docs", "reference", "permissions.md"))
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		for _, w := range want {
			var line string
			for _, l := range strings.Split(text, "\n") {
				if strings.Contains(l, names[w.name]) {
					line = l
					break
				}
			}
			if line == "" || !strings.Contains(line, string(w.scope)) {
				t.Errorf("permissions.md has no line with %s and its scope %s", names[w.name], w.scope)
			}
		}
		for _, l := range strings.Split(text, "\n") {
			if strings.Contains(l, "subject_mapping:write") && !strings.Contains(strings.ToLower(l), "virtual_key:write") && !strings.Contains(strings.ToLower(l), "all its roles") && !strings.Contains(strings.ToLower(l), "as sensitive") {
				t.Errorf("permissions.md does not say that subject_mapping:write is as sensitive as virtual_key:write: %q", l)
			}
		}
	})
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if b, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil && strings.Contains(string(b), "module github.com/pandokos/pandokos\n") {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("the repository root was not found")
		}
		dir = parent
	}
}
