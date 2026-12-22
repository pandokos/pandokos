package authz

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Role is a built-in role. Roles are defined in code and immutable (AZ-03).
type Role struct {
	Name        string
	Scope       Scope    // ScopePlatform, ScopeOrganization or ScopeTenant: where a principal holds it
	Members     bool     // a person can hold it
	Permissions []string // sorted
	Description string
	Owner       string `json:"-"`
}

// RoleDecl is a built-in role as its owner declares it. What the role holds is not written here: it holds the
// permissions that name it (Permission.Roles), those in Also, and identity:read when a person can hold it. The
// roles that derive what they hold from scope and name are the kernel's and are computed.
type RoleDecl struct {
	Name        string
	Scope       Scope
	Members     bool // a person can hold it
	Description string
	Order       int      // position in Roles(); unique in the binary
	Also        []string // permissions of the kernel the role holds besides those that name it
}

type declaredRole struct {
	RoleDecl
	owner string
}

// DeclareRoles adds the roles of an owner, "kernel" or the name of a module. It is called from the init
// function of the package that declares its permissions, and panics when the roles were already read, or a
// name or an order is declared twice. What a role refers to, and what refers to it, is checked at the first
// read: packages initialize in an order that the kernel does not control.
func DeclareRoles(owner string, rs ...RoleDecl) {
	declMu.Lock()
	defer declMu.Unlock()
	if readDone {
		panic("authz: DeclareRoles after the roles were already read")
	}
	if owner == "" {
		panic("authz: DeclareRoles without an owner")
	}
	for _, r := range rs {
		for _, q := range declaredRoles {
			if q.Name == r.Name {
				panic(fmt.Sprintf("authz: role %q declared twice (%s and %s)", r.Name, q.owner, owner))
			}
			if q.Order == r.Order {
				panic(fmt.Sprintf("authz: order %d declared twice (role %q of %s and role %q of %s)", r.Order, q.Name, q.owner, r.Name, owner))
			}
		}
		r.Also = slices.Clone(r.Also)
		declaredRoles = append(declaredRoles, declaredRole{r, owner})
	}
}

// RolesOf returns the built-in roles that an owner declared, in order.
func RolesOf(owner string) []Role {
	return slices.DeleteFunc(Roles(), func(r Role) bool { return r.Owner != owner })
}

// The names of the built-in roles.
const (
	RolePlatformAdmin = "platform-admin"
	RoleTenantAdmin   = "tenant-admin"
	RoleInference     = "inference"

	RoleOwner             = "owner"
	RoleCredentialManager = "credential-manager" //nolint:gosec // a role name, not a credential
	RoleUsageViewer       = "usage-viewer"
	RoleAuditor           = "auditor"
	RoleDeveloper         = "developer"
	RoleReadOnly          = "read-only"
	RolePlatformAuditor   = "platform-auditor"

	RoleOrganizationAdmin   = "organization-admin"
	RoleOrganizationAuditor = "organization-auditor"
	RoleOrganizationBilling = "organization-billing"
)

// ownerOnly lists the tenant permissions that tenant-admin does not hold: they are kept for owners.
var ownerOnly = []string{SupportActionEnd}

// notReadOnly lists the permissions that end in :read and that read-only does not hold: the log
// holds price rates and budget amounts (ADR 0065).
var notReadOnly = []string{AuditRead}

func sorted(names ...string) []string {
	out := append([]string(nil), names...)
	sort.Strings(out)
	return out
}

func withIdentity(names ...string) []string {
	return sorted(append([]string{IdentityRead}, names...)...)
}

// namesOf returns the sorted names of the permissions that keep.
func namesOf(perms []Permission, keep func(Permission) bool) []string {
	var out []string
	for _, p := range perms {
		if keep(p) {
			out = append(out, p.Name)
		}
	}
	sort.Strings(out)
	return out
}

// permissionsOf returns the sorted names of the permissions of the catalogue that keep.
func permissionsOf(keep func(Permission) bool) []string { return namesOf(catalogue(), keep) }

// TenantPermissions returns the names of the permissions of scope tenant, sorted.
func TenantPermissions() []string {
	return permissionsOf(func(p Permission) bool { return p.Scope == ScopeTenant })
}

// SupportPermissions returns the names of the permissions that a support action may carry, sorted.
func SupportPermissions() []string {
	return permissionsOf(func(p Permission) bool { return p.Support })
}

// OrganizationPermissions returns the names of the permissions of scope organization, sorted.
func OrganizationPermissions() []string {
	return permissionsOf(func(p Permission) bool { return p.Scope == ScopeOrganization })
}

// Roles returns the built-in roles, in the order of their declarations; the slices are copies.
func Roles() []Role {
	out := append([]Role(nil), built().roles...)
	for i := range out {
		out[i].Permissions = append([]string(nil), out[i].Permissions...)
	}
	return out
}

// buildRoles checks the references between the permissions and the roles, and computes what each role
// holds. It panics on a defect of the declarations.
func buildRoles(perms []Permission, decls []declaredRole) []Role {
	checkRoles(perms, decls)
	slices.SortFunc(decls, func(a, b declaredRole) int { return cmp.Compare(a.Order, b.Order) })
	scoped := func(s Scope) []string { return namesOf(perms, func(p Permission) bool { return p.Scope == s }) }
	reads := func(names []string) []string {
		return slices.DeleteFunc(names, func(n string) bool { return !strings.HasSuffix(n, ":read") || slices.Contains(notReadOnly, n) })
	}
	out := make([]Role, 0, len(decls))
	for _, d := range decls {
		var held []string
		switch d.Name {
		case RoleOwner:
			held = withIdentity(scoped(ScopeTenant)...)
		case RoleTenantAdmin:
			held = withIdentity(slices.DeleteFunc(scoped(ScopeTenant), func(n string) bool { return slices.Contains(ownerOnly, n) })...)
		case RoleReadOnly:
			held = withIdentity(reads(scoped(ScopeTenant))...)
		case RolePlatformAdmin:
			held = withIdentity(scoped(ScopePlatform)...)
		case RoleOrganizationAdmin:
			held = scoped(ScopeOrganization)
		case RoleOrganizationAuditor:
			held = reads(scoped(ScopeOrganization))
		default:
			held = namesOf(perms, func(p Permission) bool { return slices.Contains(p.Roles, d.Name) })
			held = append(held, d.Also...)
			if d.Members {
				held = append(held, IdentityRead)
			}
			sort.Strings(held)
			held = slices.Compact(held)
		}
		out = append(out, Role{Name: d.Name, Scope: d.Scope, Members: d.Members, Permissions: held, Description: d.Description, Owner: d.owner})
	}
	return out
}

// checkRoles panics when a permission names a role it may not name, or a role's declaration refers to what it
// may not: a permission names a role of the kernel or of its own owner, of its scope, that does not derive what
// it holds; the role of a module is of scope tenant and has no reserved prefix; Also lists permissions of the
// kernel of the role's scope.
func checkRoles(perms []Permission, decls []declaredRole) {
	roles := map[string]declaredRole{}
	for _, d := range decls {
		roles[d.Name] = d
	}
	kernel := map[string]Scope{}
	for _, p := range perms {
		if p.Owner == kernelOwner {
			kernel[p.Name] = p.Scope
		}
		for _, name := range p.Roles {
			r, ok := roles[name]
			switch {
			case !ok:
				panic(fmt.Sprintf("authz: permission %q of %s names %q, which is not a built-in role", p.Name, p.Owner, name))
			case r.Scope != p.Scope:
				panic(fmt.Sprintf("authz: permission %q of %s is of scope %s and role %q of scope %s", p.Name, p.Owner, p.Scope, name, r.Scope))
			case slices.Contains(derived, name):
				panic(fmt.Sprintf("authz: permission %q of %s names the role %q, which derives its permissions", p.Name, p.Owner, name))
			case r.owner != kernelOwner && r.owner != p.Owner:
				panic(fmt.Sprintf("authz: permission %q of %s names the role %q of %s: a permission names a role of the kernel or of its own owner", p.Name, p.Owner, name, r.owner))
			}
		}
	}
	for _, d := range decls {
		if d.owner != kernelOwner {
			if d.Scope != ScopeTenant {
				panic(fmt.Sprintf("authz: role %q of %s is of scope %s: the role of a module is of scope tenant", d.Name, d.owner, d.Scope))
			}
			if strings.HasPrefix(d.Name, "platform-") || strings.HasPrefix(d.Name, "pandokos-") {
				panic(fmt.Sprintf("authz: role %q of %s has a reserved prefix", d.Name, d.owner))
			}
		}
		for _, name := range d.Also {
			if scope, ok := kernel[name]; !ok || scope != d.Scope {
				panic(fmt.Sprintf("authz: role %q of %s lists %q in Also, which is not a permission of the kernel of scope %s", d.Name, d.owner, name, d.Scope))
			}
		}
	}
}

// RoleByName returns the built-in role with the given name.
func RoleByName(name string) (Role, bool) {
	for _, r := range Roles() {
		if r.Name == name {
			return r, true
		}
	}
	return Role{}, false
}

// CheckCustom normalizes the permissions of a custom role: sorted, without duplicates. offender
// is the first name, in the order given, that is not a permission of scope tenant.
func CheckCustom(permissions []string) (normalized []string, offender string) {
	seen := map[string]bool{}
	for _, name := range permissions {
		if p, ok := Lookup(name); !ok || p.Scope != ScopeTenant {
			return nil, name
		}
		if !seen[name] {
			seen[name] = true
			normalized = append(normalized, name)
		}
	}
	sort.Strings(normalized)
	return normalized, ""
}
