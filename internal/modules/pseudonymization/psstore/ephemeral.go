package psstore

import "github.com/pandokos/pandokos/internal/kernel/vault"

// SealInMemory seals and opens what the module holds in memory and never stores: vault.Ephemeral, for the packages
// of the module that do not see the vault.
func SealInMemory(key []byte) (seal func(plaintext, aad []byte) []byte,
	open func(sealed, aad []byte) ([]byte, error), err error) {
	return vault.Ephemeral(key)
}
