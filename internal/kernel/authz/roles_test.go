package authz_test

// The tests of sprint 4.3 for the catalogue, the ten built-in roles, the permissions that come
// from data (custom roles, support actions) and the rule against escalation: T-846 to T-851.

import (
	"bufio"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
)

func names(perms []authz.Permission) []string {
	var out []string
	for _, p := range perms {
		out = append(out, p.Name)
	}
	sort.Strings(out)
	return out
}

func resourceOf(name string) string { return name[:strings.IndexByte(name, ':')] }

// TestCatalogueAdditions is T-846.
func TestCatalogueAdditions(t *testing.T) {
	added := []struct {
		name  string
		scope authz.Scope
	}{
		{"role:read", authz.ScopeTenant}, {"role:write", authz.ScopeTenant}, {"role:delete", authz.ScopeTenant},
		{"support_action:read", authz.ScopeTenant}, {"support_action:end", authz.ScopeTenant}, {"tenant_setting:write", authz.ScopeTenant},
		{"tenant_support:open", authz.ScopePlatform}, {"tenant_support:read", authz.ScopePlatform},
	}
	for _, a := range added {
		p, ok := authz.Lookup(a.name)
		if !ok || p.Scope != a.scope || p.Description == "" {
			t.Errorf("%s: %+v, %v, want scope %s and a description", a.name, p, ok, a.scope)
		}
	}
	count := map[authz.Scope]int{}
	var inTenant, support []authz.Permission
	for _, p := range authz.Catalogue() {
		count[p.Scope]++
		if p.InTenant {
			inTenant = append(inTenant, p)
		}
		if p.Support {
			support = append(support, p)
		}
	}
	if count[authz.ScopeTenant] != 50 || count[authz.ScopePlatform] != 38 || count[authz.ScopeSelf] != 2 || count[authz.ScopeOrganization] != 38 || len(authz.Catalogue()) != 128 {
		t.Errorf("scopes %v (%d permissions), want 50 tenant, 38 platform, 2 self, 38 organization (128)", count, len(authz.Catalogue()))
	}
	wantInTenant := []string{"tenant_connection:read", "tenant_connection:revoke", "tenant_credential:read", "tenant_credential:revoke", "tenant_support:open", "tenant_support:read"}
	if got := names(inTenant); !reflect.DeepEqual(got, wantInTenant) {
		t.Errorf("InTenant is %v, want %v", got, wantInTenant)
	}
	wantSupport := []string{"event_destination:read", "member:read", "member:write", "role:delete", "role:read", "role:write", "service_account:read", "service_account:write",
		"support_action:read", "virtual_key:read", "virtual_key:revoke", "virtual_key:write"}
	if got := names(support); !reflect.DeepEqual(got, wantSupport) {
		t.Errorf("Support is %v, want %v", got, wantSupport)
	}
	if got := authz.SupportPermissions(); !reflect.DeepEqual(got, wantSupport) {
		t.Errorf("SupportPermissions() is %v, want %v", got, wantSupport)
	}
	for _, p := range inTenant {
		if p.Scope != authz.ScopePlatform {
			t.Errorf("%s has InTenant and scope %s", p.Name, p.Scope)
		}
	}
	for _, p := range support {
		if p.Scope != authz.ScopeTenant {
			t.Errorf("%s has Support and scope %s", p.Name, p.Scope)
		}
	}
	// No permission that reads usage, prices, limits, secrets, models or the tenant's settings can
	// be carried by a support action, and no platform permission names such a resource but the two
	// credential-oversight permissions of AZ-08.
	forbidden := map[string]bool{"usage": true, "price_list": true, "limit": true, "credential": true, "model": true,
		"token_issuer": true, "subject_mapping": true, "tenant_setting": true}
	for _, p := range authz.Catalogue() {
		if (p.Support || p.Scope == authz.ScopePlatform) && forbidden[resourceOf(p.Name)] {
			t.Errorf("%s has the resource %s, which a support action or the platform must never reach", p.Name, resourceOf(p.Name))
		}
	}
	if got := authz.TenantPermissions(); len(got) != 50 || !sort.StringsAreSorted(got) {
		t.Errorf("TenantPermissions: %d names, sorted %v", len(got), sort.StringsAreSorted(got))
	}
}

type goldenLine struct {
	scope       authz.Scope
	members     bool
	permissions []string
}

// readGolden parses the golden file without any helper of the package under test.
func readGolden(t *testing.T) (order []string, lines map[string]goldenLine) {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "roles.golden"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lines = map[string]goldenLine{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		cols := strings.Split(sc.Text(), "\t")
		if len(cols) != 4 || (cols[1] != "tenant" && cols[1] != "platform" && cols[1] != "organization") || (cols[2] != "yes" && cols[2] != "no") {
			t.Fatalf("roles.golden: malformed line %q", sc.Text())
		}
		perms := strings.Fields(cols[3])
		if !sort.StringsAreSorted(perms) {
			t.Errorf("roles.golden: the permissions of %s are not sorted", cols[0])
		}
		if _, dup := lines[cols[0]]; dup {
			t.Fatalf("roles.golden: %s twice", cols[0])
		}
		order = append(order, cols[0])
		lines[cols[0]] = goldenLine{authz.Scope(cols[1]), cols[2] == "yes", perms}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return order, lines
}

// diff returns what is in a and not in b.
func diff(a, b []string) []string {
	in := map[string]bool{}
	for _, s := range b {
		in[s] = true
	}
	var out []string
	for _, s := range a {
		if !in[s] {
			out = append(out, s)
		}
	}
	return out
}

// TestBuiltinRolesGolden is T-847.
func TestBuiltinRolesGolden(t *testing.T) {
	order, golden := readGolden(t)
	roles := authz.Roles()
	if len(roles) != 16 || len(order) != 16 {
		t.Fatalf("%d roles and %d golden lines, want sixteen of each", len(roles), len(order))
	}
	for i, r := range roles {
		if r.Name != order[i] {
			t.Errorf("role %d is %s, the golden file has %s there", i, r.Name, order[i])
		}
		g, ok := golden[r.Name]
		if !ok {
			t.Errorf("role %s is not in the golden file", r.Name)
			continue
		}
		if r.Scope != g.scope || r.Members != g.members {
			t.Errorf("%s: scope %s members %v, the golden file says %s %v", r.Name, r.Scope, r.Members, g.scope, g.members)
		}
		if extra := diff(r.Permissions, g.permissions); len(extra) > 0 {
			t.Errorf("%s holds %v, which the golden file does not give it", r.Name, extra)
		}
		if missing := diff(g.permissions, r.Permissions); len(missing) > 0 {
			t.Errorf("%s lacks %v, which the golden file gives it", r.Name, missing)
		}
	}
	var members []string
	for _, r := range roles {
		if !r.Members {
			members = append(members, r.Name)
		}
	}
	if !reflect.DeepEqual(members, []string{perm.RoleInference, authz.RolePlatformMetrics, authz.RoleOrganizationAdmin, authz.RoleOrganizationAuditor, authz.RoleOrganizationBilling, "connection-user", "pseudonymization-user"}) {
		t.Errorf("the roles a person cannot hold are %v, want inference, platform-metrics, the three of an organization, connection-user and pseudonymization-user", members)
	}

	// By construction: the golden file is checked against the catalogue, not against itself.
	owner := append([]string{authz.IdentityRead}, authz.TenantPermissions()...)
	sort.Strings(owner)
	if !reflect.DeepEqual(golden[authz.RoleOwner].permissions, owner) {
		t.Errorf("owner (golden) is not every tenant permission and identity:read: %v", diff(owner, golden[authz.RoleOwner].permissions))
	}
	var admin []string
	for _, p := range golden[authz.RoleOwner].permissions {
		if p != authz.SupportActionEnd {
			admin = append(admin, p)
		}
	}
	if !reflect.DeepEqual(golden[authz.RoleTenantAdmin].permissions, admin) {
		t.Errorf("tenant-admin (golden) is not owner without support_action:end")
	}
	readOnly := []string{authz.IdentityRead}
	for _, p := range authz.TenantPermissions() {
		if strings.HasSuffix(p, ":read") && p != authz.AuditRead {
			readOnly = append(readOnly, p)
		}
	}
	sort.Strings(readOnly)
	if !reflect.DeepEqual(golden[authz.RoleReadOnly].permissions, readOnly) || len(readOnly) != 18 {
		t.Errorf("read-only (golden) is %v, want every tenant permission that ends in :read and identity:read (%v)", golden[authz.RoleReadOnly].permissions, readOnly)
	}
	for _, g := range []string{authz.RoleOwner, authz.RoleTenantAdmin, authz.RoleReadOnly} {
		if r, _ := authz.RoleByName(g); !reflect.DeepEqual(r.Permissions, golden[g].permissions) {
			t.Errorf("%s in code is %v", g, r.Permissions)
		}
	}
	// No platform role holds a tenant permission and the reverse.
	for name, g := range golden {
		for _, p := range g.permissions {
			perm, ok := authz.Lookup(p)
			switch {
			case !ok:
				t.Errorf("%s holds %s, which is not in the catalogue", name, p)
			case perm.Scope == authz.ScopeSelf && p != authz.IdentityRead:
				t.Errorf("%s holds the self permission %s", name, p)
			case g.scope == authz.ScopePlatform && perm.Scope == authz.ScopeTenant, g.scope == authz.ScopeTenant && perm.Scope == authz.ScopePlatform:
				t.Errorf("%s (%s) holds the %s permission %s", name, g.scope, perm.Scope, p)
			}
		}
		// inference, connection-user, pseudonymization-user and platform-metrics are the roles of programs without identity:read; the roles of an
		// organization hold the permissions of its scope and nothing else (§5.4).
		if !contains(g.permissions, authz.IdentityRead) && name != perm.RoleInference && name != "connection-user" && name != "pseudonymization-user" && name != authz.RolePlatformMetrics && g.scope != authz.ScopeOrganization {
			t.Errorf("%s lacks identity:read", name)
		}
	}
}

// TestEffectiveGranted is T-848 (the Effective test of sprint 1.3 keeps its name, T-204).
func TestEffectiveGranted(t *testing.T) {
	a := id(1)
	support := []string{authz.MemberRead, authz.MemberWrite, authz.ServiceAccountRead}
	cases := []struct {
		name string
		p    authz.Principal
		want []string
	}{
		{"granted counts for a service account with a tenant role", authz.Principal{Kind: authz.KindServiceAccount, TenantID: a, TenantState: tenant.StateActive, Roles: []string{perm.RoleInference}, Granted: []string{authz.MemberRead}},
			[]string{perm.CredentialUse, authz.MemberRead, perm.ModelInvoke}},
		{"granted counts for a member", authz.Principal{Kind: authz.KindUser, TenantID: a, TenantState: tenant.StateActive, Roles: []string{perm.RoleUsageViewer, "custom"}, Granted: []string{authz.RoleRead}},
			[]string{authz.EventRead, authz.IdentityRead, perm.LimitRead, perm.ModelRead, perm.PriceListRead, authz.RoleRead, authz.SessionSelf, perm.UsageRead}},
		{"granted does not count for a platform principal", authz.Principal{Kind: authz.KindPlatform, Roles: []string{authz.RolePlatformAuditor}, Granted: []string{authz.MemberRead, authz.RoleRead}},
			[]string{perm.CatalogRead, authz.IdentityRead, authz.KEKRead, authz.MetricsRead, authz.PlatformAuditRead, authz.PlatformEventRead, authz.PlatformIssuerRead, authz.PlatformKeyRead, perm.PlatformLimitRead, perm.PlatformUsageRead, authz.PlatformOrganizationRead, authz.PlatformServiceAccountRead, authz.PlatformSubjectMappingRead, authz.TenantRead, "tenant_connection:read", authz.TenantSupportRead, authz.UserRead}},
		{"granted does not count for a platform user", authz.Principal{Kind: authz.KindUser, Roles: []string{authz.RolePlatformAuditor}, Granted: []string{authz.MemberRead}},
			[]string{perm.CatalogRead, authz.IdentityRead, authz.KEKRead, authz.MetricsRead, authz.PlatformAuditRead, authz.PlatformEventRead, authz.PlatformIssuerRead, authz.PlatformKeyRead, perm.PlatformLimitRead, perm.PlatformUsageRead, authz.PlatformOrganizationRead, authz.PlatformServiceAccountRead, authz.PlatformSubjectMappingRead, authz.SessionSelf, authz.TenantRead, "tenant_connection:read", authz.TenantSupportRead, authz.UserRead}},
		{"a principal without tenant roles gets nothing from granted", authz.Principal{Kind: authz.KindServiceAccount, TenantID: a, Roles: nil, Granted: []string{authz.MemberRead}}, nil},
		{"an unknown name, a platform and a self permission are dropped", authz.Principal{Kind: authz.KindServiceAccount, TenantID: a, Roles: []string{perm.RoleInference},
			Granted: []string{"ghost:thing", authz.TenantRead, authz.IdentityRead, authz.SessionSelf, "not-a-permission", authz.MemberRead}},
			[]string{perm.CredentialUse, authz.MemberRead, perm.ModelInvoke}},
		{"the scope list intersects granted", authz.Principal{Kind: authz.KindServiceAccount, TenantID: a, Roles: []string{perm.RoleInference}, Granted: []string{authz.MemberRead, authz.RoleRead}, Scopes: []string{authz.RoleRead, perm.ModelInvoke, authz.TenantRead}},
			[]string{perm.ModelInvoke, authz.RoleRead}},
		{"an empty scope list restricts to nothing", authz.Principal{Kind: authz.KindServiceAccount, TenantID: a, Roles: []string{perm.RoleInference}, Granted: []string{authz.MemberRead}, Scopes: []string{}}, nil},
		{"a user holds the two self permissions whatever it has", authz.Principal{Kind: authz.KindUser, TenantID: a, Granted: []string{authz.MemberRead}},
			[]string{authz.IdentityRead, authz.SessionSelf}},
		{"a support principal holds granted and the Support attribute, and nothing from Roles", authz.Principal{Kind: authz.KindPlatform, ID: "k", TenantID: a, SupportActionID: "act", Roles: []string{authz.RoleTenantAdmin, authz.RolePlatformAdmin},
			Granted: append([]string{perm.UsageRead, perm.CredentialRead, authz.TenantRead, perm.TenantSettingWrite, authz.SupportActionEnd}, support...)},
			[]string{authz.MemberRead, authz.MemberWrite, authz.ServiceAccountRead}},
		{"a support principal of a user adds the self permissions", authz.Principal{Kind: authz.KindUser, ID: "u", TenantID: a, SupportActionID: "act", Roles: []string{authz.RoleOwner},
			Granted: append([]string{perm.UsageRead}, support...)},
			[]string{authz.IdentityRead, authz.MemberRead, authz.MemberWrite, authz.ServiceAccountRead, authz.SessionSelf}},
		{"a support principal is limited by the scope list", authz.Principal{Kind: authz.KindPlatform, ID: "k", TenantID: a, SupportActionID: "act", Granted: support, Scopes: []string{authz.MemberRead, perm.UsageRead}},
			[]string{authz.MemberRead}},
		{"a support principal with nothing granted holds nothing", authz.Principal{Kind: authz.KindPlatform, ID: "k", TenantID: a, SupportActionID: "act", Roles: []string{authz.RoleOwner}}, nil},
	}
	for _, c := range cases {
		got := c.p.Effective()
		if len(got) == 0 && len(c.want) == 0 {
			continue
		}
		want := append([]string(nil), c.want...)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %v\nwant %v", c.name, got, want)
		}
	}
}

// TestDecideSupport is T-849: Decide over the whole catalogue for the support principals of both kinds.
func TestDecideSupport(t *testing.T) {
	a, b := id(1), id(2)
	granted := []string{authz.MemberRead, authz.MemberWrite, authz.ServiceAccountRead, authz.VirtualKeyWrite, authz.RoleRead, perm.UsageRead, perm.CredentialRead, perm.TenantSettingWrite}
	holds := map[string]bool{authz.MemberRead: true, authz.MemberWrite: true, authz.ServiceAccountRead: true, authz.VirtualKeyWrite: true, authz.RoleRead: true} // granted and Support
	mk := func(kind authz.Kind, state tenant.State) authz.Principal {
		return authz.Principal{Kind: kind, ID: "x", TenantID: a, TenantName: "acme", TenantState: state, SupportActionID: "act", Granted: granted,
			Roles: []string{authz.RolePlatformAdmin, authz.RoleOwner}}
	}
	for _, kind := range []authz.Kind{authz.KindPlatform, authz.KindUser} {
		for _, perm := range authz.Catalogue() {
			// Own tenant, active.
			p := mk(kind, tenant.StateActive)
			want := authz.Deny
			switch {
			case perm.Scope == authz.ScopeTenant && holds[perm.Name]:
				want = authz.Allow
			case perm.Scope == authz.ScopeSelf && kind == authz.KindUser:
				want = authz.Allow
			}
			if got := authz.Decide(p, perm.Name, authz.Target{TenantID: a}); got != want {
				t.Errorf("%s, own tenant, %s: %d, want %d", kind, perm.Name, got, want)
			}
			// Another tenant: a tenant permission is 404 (whatever the action holds), the rest as before.
			other := authz.Deny
			switch {
			case perm.Scope == authz.ScopeTenant:
				other = authz.DenyNotFound
			case perm.Scope == authz.ScopeSelf && kind == authz.KindUser:
				other = authz.Allow
			}
			if got := authz.Decide(p, perm.Name, authz.Target{TenantID: b}); got != other {
				t.Errorf("%s, another tenant, %s: %d, want %d", kind, perm.Name, got, other)
			}
			// A suspended tenant: every permission that would reach it is tenant_suspended.
			if got := authz.Decide(mk(kind, tenant.StateSuspended), perm.Name, authz.Target{TenantID: a}); perm.Scope == authz.ScopePlatform || perm.Scope == authz.ScopeOrganization {
				if got != authz.Deny {
					t.Errorf("%s, suspended, %s: %d, want deny", kind, perm.Name, got)
				}
			} else if got != authz.DenyTenantState {
				t.Errorf("%s, suspended, %s: %d, want tenant_suspended", kind, perm.Name, got)
			}
			// No platform permission is ever allowed to a principal that has a tenant.
			if perm.Scope == authz.ScopePlatform {
				for _, tgt := range []authz.Target{{}, {TenantID: a}, {TenantID: b}} {
					if authz.Decide(p, perm.Name, tgt) == authz.Allow {
						t.Errorf("%s with an action is allowed the platform permission %s", kind, perm.Name)
					}
				}
			}
		}
	}
	// A permission outside the action is refused even when the principal's roles would hold it.
	if got := authz.Decide(mk(authz.KindPlatform, tenant.StateActive), perm.ModelInvoke, authz.Target{TenantID: a}); got != authz.Deny {
		t.Errorf("model:invoke under an action that does not list it: %d", got)
	}
	// A platform key without an action is denied for every tenant permission, as before.
	bare := authz.Principal{Kind: authz.KindPlatform, ID: "x", Roles: []string{authz.RolePlatformAdmin}}
	for _, perm := range authz.Catalogue() {
		if perm.Scope == authz.ScopeTenant && authz.Decide(bare, perm.Name, authz.Target{TenantID: a}) != authz.Deny {
			t.Errorf("a platform key without an action is allowed %s", perm.Name)
		}
	}
	// The tenant of the action is the principal's: a key with an action but no tenant set is denied.
	noTenant := authz.Principal{Kind: authz.KindPlatform, ID: "x", SupportActionID: "act", Granted: granted}
	if got := authz.Decide(noTenant, authz.MemberRead, authz.Target{TenantID: a}); got != authz.Deny {
		t.Errorf("an action without a tenant: %d", got)
	}
}

// TestCanGrant is T-850.
func TestCanGrant(t *testing.T) {
	a := id(1)
	admin := authz.Principal{Kind: authz.KindServiceAccount, TenantID: a, TenantState: tenant.StateActive, Roles: []string{authz.RoleTenantAdmin}}
	custom := authz.Principal{Kind: authz.KindServiceAccount, TenantID: a, TenantState: tenant.StateActive, Roles: []string{perm.RoleInference, "reader"}, Granted: []string{authz.MemberRead, authz.RoleWrite}}
	scoped := authz.Principal{Kind: authz.KindServiceAccount, TenantID: a, TenantState: tenant.StateActive, Roles: []string{authz.RoleOwner}, Scopes: []string{authz.MemberRead, authz.RoleRead}}
	platform := authz.Principal{Kind: authz.KindPlatform, ID: "k", Roles: []string{authz.RolePlatformAdmin}}
	auditor := authz.Principal{Kind: authz.KindPlatform, ID: "k", Roles: []string{authz.RolePlatformAuditor}}
	support := authz.Principal{Kind: authz.KindPlatform, ID: "k", TenantID: a, SupportActionID: "act", Roles: []string{authz.RolePlatformAdmin}, Granted: []string{authz.MemberWrite}}
	supportUser := authz.Principal{Kind: authz.KindUser, ID: "u", TenantID: a, SupportActionID: "act", Granted: []string{authz.MemberWrite}}
	cases := []struct {
		name string
		p    authz.Principal
		set  []string
		want bool
	}{
		{"an empty set", admin, nil, true},
		{"a subset", admin, []string{authz.MemberRead, perm.UsageRead, perm.CredentialWrite}, true},
		{"one missing permission", admin, []string{authz.MemberRead, authz.SupportActionEnd}, false},
		{"the owner holds it", authz.Principal{Kind: authz.KindServiceAccount, TenantID: a, Roles: []string{authz.RoleOwner}}, []string{authz.SupportActionEnd}, true},
		{"an unknown name", admin, []string{"ghost:thing"}, false},
		{"a custom role's permissions", custom, []string{authz.MemberRead, authz.RoleWrite, perm.ModelInvoke}, true},
		{"a custom role's permissions, one more", custom, []string{authz.MemberRead, authz.RoleWrite, perm.UsageRead}, false},
		{"a scoped key inside its scopes", scoped, []string{authz.MemberRead, authz.RoleRead}, true},
		{"a scoped key outside its scopes", scoped, []string{authz.MemberRead, authz.MemberWrite}, false},
		{"self permissions are ignored", admin, []string{authz.IdentityRead, authz.SessionSelf, authz.MemberRead}, true},
		{"self permissions alone", authz.Principal{Kind: authz.KindServiceAccount, TenantID: a}, []string{authz.IdentityRead, authz.SessionSelf}, true},
		{"a platform administrator, a platform permission", platform, []string{authz.TenantRead, authz.TenantSupportOpen}, true},
		{"a platform auditor, a platform permission it lacks", auditor, []string{authz.TenantRead, authz.TenantSupportOpen}, false},
		{"a tenant principal, a platform permission", admin, []string{authz.TenantRead}, false},
		{"a platform principal, a tenant permission", platform, []string{authz.MemberRead}, false},
		{"a support principal grants any tenant set", support, []string{perm.UsageRead, perm.CredentialWrite, authz.SupportActionEnd, authz.MemberRead}, true},
		{"a support principal of a user grants any tenant set", supportUser, []string{perm.UsageRead, authz.SupportActionEnd}, true},
		{"a support principal grants no platform permission", support, []string{authz.TenantRead}, false},
		{"a support principal grants no platform permission among tenant ones", support, []string{authz.MemberRead, authz.PlatformKeyWrite}, false},
		{"a support principal and an unknown name", support, []string{"ghost:thing"}, false},
	}
	for _, c := range cases {
		if got := c.p.CanGrant(c.set); got != c.want {
			t.Errorf("%s: CanGrant(%v) = %v, want %v", c.name, c.set, got, c.want)
		}
	}

	// The property: for a principal without a support action, CanGrant is true exactly when every
	// named permission that is not a self permission is in Effective().
	seed := rand.Int63() //nolint:gosec // a test seed, logged
	t.Logf("seed %d", seed)
	rng := rand.New(rand.NewSource(seed)) //nolint:gosec // a test generator
	all := authz.Catalogue()
	roleNames := []string{authz.RoleOwner, authz.RoleTenantAdmin, authz.RoleCredentialManager, perm.RoleUsageViewer, authz.RoleAuditor, authz.RoleDeveloper, perm.RoleInference, authz.RoleReadOnly, authz.RolePlatformAdmin, authz.RolePlatformAuditor, "ghost"}
	pick := func(n int, from func() string) []string {
		var out []string
		for i := rng.Intn(n + 1); i > 0; i-- {
			out = append(out, from())
		}
		return out
	}
	permName := func() string {
		if rng.Intn(20) == 0 {
			return "ghost:thing"
		}
		return all[rng.Intn(len(all))].Name
	}
	for i := 0; i < 3000; i++ {
		p := authz.Principal{Roles: pick(3, func() string { return roleNames[rng.Intn(len(roleNames))] }), Granted: pick(5, permName)}
		switch rng.Intn(3) {
		case 0:
			p.Kind = authz.KindPlatform
		case 1:
			p.Kind, p.TenantID = authz.KindServiceAccount, a
		default:
			p.Kind = authz.KindUser
			if rng.Intn(2) == 0 {
				p.TenantID = a
			}
		}
		if rng.Intn(3) == 0 {
			p.Scopes = pick(8, permName)
			if p.Scopes == nil {
				p.Scopes = []string{}
			}
		}
		// Bias the set towards what the principal holds so that both outcomes are common.
		set := pick(4, permName)
		if eff := p.Effective(); len(eff) > 0 && rng.Intn(2) == 0 {
			set = pick(4, func() string { return eff[rng.Intn(len(eff))] })
		}
		want := true
		held := map[string]bool{}
		for _, e := range p.Effective() {
			held[e] = true
		}
		for _, name := range set {
			perm, ok := authz.Lookup(name)
			if !ok || (perm.Scope != authz.ScopeSelf && !held[name]) {
				want = false
			}
		}
		if got := p.CanGrant(set); got != want {
			t.Fatalf("CanGrant(%v) = %v for %+v (effective %v), want %v", set, got, p, p.Effective(), want)
		}
	}
}

// FuzzEffective is T-851.
func FuzzEffective(f *testing.F) {
	f.Add("tenant-admin,inference", "member:read,role:write", "", byte(1), true, false, false)
	f.Add("platform-admin", "member:read", "tenant:read,member:read", byte(0), false, true, false)
	f.Add("owner,ghost", "tenant:read,identity:read,ghost", "", byte(2), true, false, true)
	f.Add("", "", "", byte(2), false, true, false)
	f.Add("read-only,platform-auditor", "usage:read,support_action:end", "usage:read", byte(0), true, true, true)
	f.Fuzz(func(t *testing.T, roles, granted, scopes string, kind byte, hasTenant, hasScopes, support bool) {
		p := authz.Principal{Roles: strings.Split(roles, ","), Granted: strings.Split(granted, ",")}
		if hasScopes {
			p.Scopes = strings.Split(scopes, ",")
		}
		switch kind % 3 {
		case 0:
			p.Kind = authz.KindPlatform
		case 1:
			p.Kind = authz.KindServiceAccount
			hasTenant = true // a service account always belongs to a tenant
		default:
			p.Kind = authz.KindUser
		}
		if p.Kind == authz.KindPlatform && !support {
			hasTenant = false // a platform key has a tenant only under a support action
		}
		if hasTenant {
			p.TenantID = id(7)
		}
		if support && p.Kind != authz.KindServiceAccount && hasTenant {
			p.SupportActionID = "act"
		}
		got := p.Effective()
		if !sort.StringsAreSorted(got) {
			t.Fatalf("not sorted: %v", got)
		}
		for i, name := range got {
			perm, ok := authz.Lookup(name)
			if !ok {
				t.Fatalf("%q is not in the catalogue", name)
			}
			if i > 0 && got[i-1] == name {
				t.Fatalf("%q twice", name)
			}
			if hasTenant && perm.Scope == authz.ScopePlatform {
				t.Fatalf("a principal with a tenant holds the platform permission %s: %+v", name, p)
			}
			if !hasTenant && perm.Scope == authz.ScopeTenant {
				t.Fatalf("a principal without a tenant holds the tenant permission %s: %+v", name, p)
			}
			if p.SupportActionID != "" && perm.Scope == authz.ScopeTenant && !perm.Support {
				t.Fatalf("a support principal holds %s, which has no Support attribute", name)
			}
		}
	})
}
