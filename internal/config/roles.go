package config

import "errors"

// Role is one of the three things a Pandokos process can be (sprint 8.2, section 5.1).
type Role string

// The roles of a process.
const (
	RoleGateway Role = "gateway"
	RoleAdmin   Role = "admin"
	RoleWorker  Role = "worker"
)

// Roles is the set of roles of one process. The zero value is all three.
type Roles struct{}

// errRolesNotImplemented marks the declarations that part C of sprint 8.2 fills in.
var errRolesNotImplemented = errors.New("config: roles are not implemented")

// ParseRoles parses the value of --role: a comma-separated list of gateway, admin and worker.
func ParseRoles(_ string) (Roles, error) { return Roles{}, errRolesNotImplemented }

// Has reports whether the set contains r.
func (r Roles) Has(Role) bool { return false }

// String gives the roles as gateway,admin,worker, in that order, without repetition.
func (r Roles) String() string { return "" }
