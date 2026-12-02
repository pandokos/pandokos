package config

import (
	"fmt"
	"strings"
)

// Role is one of the three things a Pandokos process can be (sprint 8.2, section 5.1).
type Role string

// The roles of a process.
const (
	RoleGateway Role = "gateway"
	RoleAdmin   Role = "admin"
	RoleWorker  Role = "worker"
)

// allRoles is the canonical order of the roles.
var allRoles = []Role{RoleGateway, RoleAdmin, RoleWorker}

// Roles is the set of roles of one process. The zero value is all three.
type Roles struct{ set uint8 }

func bit(r Role) uint8 {
	switch r {
	case RoleGateway:
		return 1
	case RoleAdmin:
		return 2
	case RoleWorker:
		return 4
	}
	return 0
}

// ParseRoles parses the value of --role: a comma-separated list of gateway, admin and worker. Order and
// repetition do not matter; an empty list or an unknown name is an error.
func ParseRoles(s string) (Roles, error) {
	var set uint8
	for _, p := range strings.Split(s, ",") {
		name := strings.TrimSpace(p)
		b := bit(Role(name))
		if b == 0 {
			return Roles{}, fmt.Errorf("unknown role %q: gateway, admin or worker", name)
		}
		set |= b
	}
	return Roles{set: set}, nil
}

// Has reports whether the set contains r.
func (r Roles) Has(role Role) bool {
	if r.set == 0 {
		return bit(role) != 0
	}
	return r.set&bit(role) != 0
}

// String gives the roles as gateway,admin,worker, in that order, without repetition.
func (r Roles) String() string {
	var out []string
	for _, role := range r.List() {
		out = append(out, string(role))
	}
	return strings.Join(out, ",")
}

// List returns the roles in canonical order.
func (r Roles) List() []Role {
	var out []Role
	for _, role := range allRoles {
		if r.Has(role) {
			out = append(out, role)
		}
	}
	return out
}

// usesStore reports whether the process connects to the counter store.
func (r Roles) usesStore() bool { return r.Has(RoleGateway) || r.Has(RoleWorker) }
