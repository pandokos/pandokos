package vault

import "errors"

// Ephemeral returns AES-256-GCM with a random nonce under a key of 32 bytes that the caller derives and clears, for
// what a process holds in memory and never stores. A value opens only with the key and the associated data it was
// sealed with; every failure to open is ErrUndecryptable.
func Ephemeral(key []byte) (seal func(plaintext, aad []byte) []byte, open func(sealed, aad []byte) ([]byte, error),
	err error) {
	return nil, nil, errors.New("vault: to be written")
}
