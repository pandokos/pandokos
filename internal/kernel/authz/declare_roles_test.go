package authz_test

// The tests of roles declared by their owner (sprint 15.1): T-1687, T-1688 and T-1695.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
)

// The roles and permissions are global, so each case declares in a child process (this test binary, with the
// case's name in the environment) and prints what it saw.
const roleCaseVariable = "PANDOKOS_ROLE_CASE"

func tenantRole(name string, order int, also ...string) authz.RoleDecl {
	return authz.RoleDecl{Name: name, Scope: authz.ScopeTenant, Members: true, Description: "a role of the test", Order: order, Also: also}
}

func tenantPermission(roles ...string) authz.Permission {
	return authz.Permission{Name: "probe:one", Scope: authz.ScopeTenant, Rank: 90001, Roles: roles}
}

func declarePermission(owner string, roles ...string) {
	authz.Declare(owner, tenantPermission(roles...))
}

// read reads the catalogue, which checks what was declared.
func read() { authz.Catalogue() }

// refusedDeclarations are what must panic, with words that the panic says.
var refusedDeclarations = map[string]struct {
	want []string
	run  func()
}{
	"a name twice": {[]string{"probe-a", "twice"}, func() {
		authz.DeclareRoles("probe", tenantRole("probe-a", 9001), tenantRole("probe-a", 9002))
	}},
	"a name of the kernel": {[]string{"auditor", "twice"}, func() {
		authz.DeclareRoles("probe", tenantRole("auditor", 9001))
	}},
	"an order twice": {[]string{"order", "9001"}, func() {
		authz.DeclareRoles("probe", tenantRole("probe-a", 9001))
		authz.DeclareRoles("other", tenantRole("other-a", 9001))
	}},
	"an order of the kernel": {[]string{"order", "10"}, func() {
		authz.DeclareRoles("probe", tenantRole("probe-a", 10))
	}},
	"after the roles were read": {[]string{"already read"}, func() {
		authz.Roles()
		authz.DeclareRoles("probe", tenantRole("probe-a", 9001))
	}},
	"after the catalogue was read": {[]string{"already read"}, func() {
		read()
		authz.DeclareRoles("probe", tenantRole("probe-a", 9001))
	}},
	"an undeclared role": {[]string{"probe:one", "no-such-role", "not a built-in role"}, func() {
		declarePermission("probe", "no-such-role")
		read()
	}},
	"a role of another scope": {[]string{"probe:one", "platform-auditor", "scope"}, func() {
		declarePermission("probe", authz.RolePlatformAuditor)
		read()
	}},
	"a derived role": {[]string{"probe:one", "owner", "derives"}, func() {
		declarePermission("probe", authz.RoleOwner)
		read()
	}},
	"a role of another module": {[]string{"probe:one", "probe", "other-a", "other"}, func() {
		authz.DeclareRoles("other", tenantRole("other-a", 9001))
		declarePermission("probe", "other-a")
		read()
	}},
	"a kernel permission that names a module's role": {[]string{"probe:one", "kernel", "probe-a", "probe"}, func() {
		authz.DeclareRoles("probe", tenantRole("probe-a", 9001))
		declarePermission("kernel", "probe-a")
		read()
	}},
	"an unknown Also": {[]string{"probe", "probe-a", "no:thing"}, func() {
		authz.DeclareRoles("probe", tenantRole("probe-a", 9001, "no:thing"))
		read()
	}},
	"an Also that is not the kernel's": {[]string{"probe", "probe-a", "model:invoke"}, func() {
		authz.DeclareRoles("probe", tenantRole("probe-a", 9001, perm.ModelInvoke))
		read()
	}},
	"an Also of another scope": {[]string{"probe", "probe-a", "tenant:read"}, func() {
		authz.DeclareRoles("probe", tenantRole("probe-a", 9001, authz.TenantRead))
		read()
	}},
	"a module's role of the platform": {[]string{"probe-a", "scope tenant"}, func() {
		r := tenantRole("probe-a", 9001)
		r.Scope = authz.ScopePlatform
		authz.DeclareRoles("probe", r)
		read()
	}},
	"the prefix platform-": {[]string{"platform-probe", "reserved"}, func() {
		authz.DeclareRoles("probe", tenantRole("platform-probe", 9001))
		read()
	}},
	"the prefix pandokos-": {[]string{"pandokos-probe", "reserved"}, func() {
		authz.DeclareRoles("probe", tenantRole("pandokos-probe", 9001))
		read()
	}},
}

// acceptedDeclarations are what must not panic; each returns what it saw, line by line.
var acceptedDeclarations = map[string]func() []string{
	"order": func() []string {
		authz.DeclareRoles("probe", tenantRole("probe-b", 9002), tenantRole("probe-a", 9001, authz.EventRead))
		authz.DeclareRoles("other", tenantRole("other-a", 9003))
		roles := authz.Roles()
		var last, mine []string
		for _, r := range roles[len(roles)-3:] {
			last = append(last, r.Name+" "+r.Owner)
		}
		for _, r := range authz.RolesOf("probe") {
			mine = append(mine, r.Name+" "+strings.Join(r.Permissions, ","))
		}
		return []string{strings.Join(last, ";"), strings.Join(mine, ";")}
	},
	"a valid set": func() []string {
		r := tenantRole("probe-a", 9001, authz.EventRead)
		r.Members = false
		authz.DeclareRoles("probe", r)
		declarePermission("probe", "probe-a", authz.RoleAuditor)
		read()
		a, _ := authz.RoleByName("probe-a")
		auditor, _ := authz.RoleByName(authz.RoleAuditor)
		return []string{strings.Join(a.Permissions, ","), fmt.Sprint(slices.Contains(auditor.Permissions, "probe:one"))}
	},
}

// TestDeclareRolesChild is the child of the two tests below; it does nothing when run by itself.
func TestDeclareRolesChild(t *testing.T) {
	name := os.Getenv(roleCaseVariable)
	if c, ok := refusedDeclarations[name]; ok {
		msg := func() (msg string) {
			defer func() {
				if r := recover(); r != nil {
					msg = fmt.Sprint(r)
				}
			}()
			c.run()
			return ""
		}()
		if msg != "" {
			fmt.Fprintln(os.Stdout, "role-result: panic "+msg)
		}
		return
	}
	if run, ok := acceptedDeclarations[name]; ok {
		for _, line := range run() {
			fmt.Fprintln(os.Stdout, "role-result: "+line)
		}
		return
	}
	t.Skip("child of the tests of DeclareRoles")
}

func runRoleCase(t *testing.T, name string) []string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestDeclareRolesChild$")
	cmd.Env = append(os.Environ(), roleCaseVariable+"="+name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the child failed: %v\n%s", err, out)
	}
	var lines []string
	for _, l := range strings.Split(string(out), "\n") {
		if rest, ok := strings.CutPrefix(l, "role-result: "); ok {
			lines = append(lines, rest)
		}
	}
	return lines
}

// TestDeclareRoles is T-1687: roles come out by Order whatever the order of declaration, RolesOf returns an
// owner's roles, and DeclareRoles panics for a name or an order declared twice and after the first read.
func TestDeclareRoles(t *testing.T) {
	t.Parallel()
	got := runRoleCase(t, "order")
	want := []string{"probe-a probe;probe-b probe;other-a other", "probe-a event:read,identity:read;probe-b identity:read"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the child saw %q, want %q", got, want)
	}
	for _, name := range []string{"a name twice", "a name of the kernel", "an order twice", "an order of the kernel", "after the roles were read", "after the catalogue was read"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refusedRoleCase(t, name)
		})
	}
}

func refusedRoleCase(t *testing.T, name string) {
	t.Helper()
	got := runRoleCase(t, name)
	if len(got) != 1 || !strings.HasPrefix(got[0], "panic ") {
		t.Fatalf("the child reported %q, want a panic", got)
	}
	for _, w := range refusedDeclarations[name].want {
		if !strings.Contains(got[0], w) {
			t.Errorf("the panic %q does not say %q", got[0], w)
		}
	}
}

// TestRolesCheckedAtFirstRead is T-1688: each reference that the first read refuses, and a valid set.
func TestRolesCheckedAtFirstRead(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"an undeclared role", "a role of another scope", "a derived role", "a role of another module",
		"a kernel permission that names a module's role", "an unknown Also", "an Also that is not the kernel's",
		"an Also of another scope", "a module's role of the platform", "the prefix platform-", "the prefix pandokos-"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refusedRoleCase(t, name)
		})
	}
	t.Run("a valid set", func(t *testing.T) {
		t.Parallel()
		got := runRoleCase(t, "a valid set")
		if want := []string{"event:read,probe:one", "true"}; !reflect.DeepEqual(got, want) {
			t.Errorf("the child saw %q, want %q", got, want)
		}
	})
}

func goldenLines(t *testing.T, name string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

// withoutConnections takes the permissions on connections out of a line of a role golden.
func withoutConnections(line string) string {
	cols := strings.Split(line, "\t")
	cols[len(cols)-1] = strings.Join(slices.DeleteFunc(strings.Fields(cols[len(cols)-1]), func(p string) bool {
		return slices.ContainsFunc([]string{"connection:", "connection_call:", "tenant_connection:", "organization_connection:", "organization_oauth_application:", "pseudonymization:", "pseudonymization_policy:", "organization_pseudonymization:"},
			func(prefix string) bool { return strings.HasPrefix(p, prefix) })
	}), " ")
	return strings.Join(cols, "\t")
}

// TestNothingVisibleMoved is T-1695 (KRN-10): the thirteen roles of v0.5 keep their lines (but for the
// permissions on connections), names, order, scopes, members and descriptions, except the description of
// credential-manager; usage-viewer and inference are the gateway's, the other eleven the kernel's.
// testdata/roles.v05.golden is the file of the tag v0.5.0.
func TestNothingVisibleMoved(t *testing.T) {
	t.Parallel()
	was, is := goldenLines(t, "roles.v05.golden"), goldenLines(t, "roles.golden")
	if len(was) != 13 || len(is) != 16 {
		t.Fatalf("%d lines of v0.5 and %d now, want 13 and 16", len(was), len(is))
	}
	// platform-metrics is new and stands beside the other roles of the platform: the ones of v0.5 keep their order.
	is = slices.DeleteFunc(is, func(line string) bool { return strings.HasPrefix(line, "platform-metrics\tplatform\tno\t") })
	for i, w := range was {
		got := withoutConnections(is[i])
		if strings.HasPrefix(w, "inference\t") {
			got = is[i] // inference gains nothing
		}
		if got != w {
			t.Errorf("line %d is\n%s\nv0.5 had\n%s", i+1, got, w)
		}
	}
	if !strings.HasPrefix(is[13], "connection-user\ttenant\tno\t") {
		t.Errorf("the fourteenth line is %q", is[13])
	}

	v05 := []struct {
		name, scope, description string
		members                  bool
	}{
		{"owner", "tenant", "Holds every permission of the tenant, now and when permissions are added", true},
		{"tenant-admin", "tenant", "Administers one tenant day to day: everything but what is kept for owners", true},
		{"credential-manager", "tenant", "Manages the credentials of the tenant", true}, // v0.5: "the provider credentials"
		{"usage-viewer", "tenant", "Reads usage, prices and limits", true},
		{"auditor", "tenant", "Reads how the tenant is configured, who may do what, what the platform did in it, and the tenant's audit log", true},
		{"developer", "tenant", "Issues virtual keys and calls models", true},
		{"inference", "tenant", "Calls models through the inference listener", false},
		{"read-only", "tenant", "Reads everything of the tenant that can be read", true},
		{"platform-admin", "platform", "Administers the installation: tenants and platform keys", true},
		{"platform-auditor", "platform", "Reads the installation: tenants, keys, catalogue, issuers, limits, users, support actions and the platform's audit log", true},
		{"organization-admin", "organization", "Administers one organization: its tenants, its keys and its audit log", false},
		{"organization-auditor", "organization", "Reads everything of the organization that can be read", false},
		{"organization-billing", "organization", "Reads the organization's usage totals and grants; sets the ceilings of its tenants", false},
	}
	roles := slices.DeleteFunc(authz.Roles(), func(r authz.Role) bool { return r.Name == authz.RolePlatformMetrics })
	if len(roles) < len(v05) {
		t.Fatalf("%d roles", len(roles))
	}
	for i, w := range v05 {
		r := roles[i]
		owner := "kernel"
		if w.name == "usage-viewer" || w.name == "inference" {
			owner = "llm-gateway"
		}
		if r.Name != w.name || string(r.Scope) != w.scope || r.Members != w.members || r.Description != w.description || r.Owner != owner {
			t.Errorf("role %d is %s %s members %v owner %q %q; want %s %s %v %q %q", i, r.Name, r.Scope, r.Members, r.Owner, r.Description, w.name, w.scope, w.members, owner, w.description)
		}
	}
}
