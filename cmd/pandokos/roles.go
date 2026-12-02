package main

import (
	"flag"

	"github.com/pandokos/pandokos/internal/config"
)

// roleFlag is the value of --role: a list of roles that the flag may repeat (sprint 8.2, section 5.1).
type roleFlag struct {
	roles config.Roles
	given bool
}

func (f *roleFlag) String() string {
	if f == nil || !f.given {
		return ""
	}
	return f.roles.String()
}

// Set adds the roles of one occurrence of the flag.
func (f *roleFlag) Set(v string) error {
	r, err := config.ParseRoles(v)
	if err != nil {
		return err
	}
	if f.given {
		r, _ = config.ParseRoles(f.roles.String() + "," + r.String())
	}
	f.roles, f.given = r, true
	return nil
}

// addRoleFlag declares --role on fs. The zero Roles (the flag not given) has the three roles.
func addRoleFlag(fs *flag.FlagSet) *roleFlag {
	f := &roleFlag{}
	fs.Var(f, "role", "roles of this process: a comma-separated list of gateway, admin and worker; may be repeated (default: all three)")
	return f
}
