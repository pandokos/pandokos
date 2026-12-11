//go:build contract

package repo

import "github.com/pandokos/pandokos/internal/kernel/adminapi"

// contractOperationOwners maps each operation of adminapi.Operations to its owner.
func contractOperationOwners() map[string]string {
	out := map[string]string{}
	for _, op := range adminapi.Operations {
		out[op.ID] = op.Owner
	}
	return out
}
