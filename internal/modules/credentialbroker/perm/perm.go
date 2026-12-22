// Package perm declares the permissions of the credential broker to the kernel's catalogue.
package perm

import "github.com/pandokos/pandokos/internal/kernel/authz"

// All returns the permissions of the module: none yet.
func All() []authz.Permission { return nil }
