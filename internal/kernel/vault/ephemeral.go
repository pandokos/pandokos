package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
)

// Ephemeral returns AES-256-GCM with a random nonce under a key of 32 bytes that the caller derives and clears, for
// what a process holds in memory and never stores. A value opens only with the key and the associated data it was
// sealed with; every failure to open is ErrUndecryptable.
func Ephemeral(key []byte) (seal func(plaintext, aad []byte) []byte, open func(sealed, aad []byte) ([]byte, error),
	err error) {
	if len(key) != dataKeyLen {
		return nil, nil, errors.New("vault: a key is 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, errors.New("vault: cipher")
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, nil, errors.New("vault: cipher")
	}
	return func(plaintext, aad []byte) []byte { return aead.Seal(nil, nil, plaintext, aad) },
		func(sealed, aad []byte) ([]byte, error) {
			out, err := aead.Open(nil, nil, sealed, aad)
			if err != nil {
				return nil, ErrUndecryptable
			}
			return out, nil
		}, nil
}
