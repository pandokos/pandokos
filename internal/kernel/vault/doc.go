// Package vault keeps the keys of Pandokos and seals and opens values for the packages that keep
// them. It defines the key provider that wraps and unwraps data keys, the envelope that seals a
// value under the data key of its tenant, the Sealer used by the administration plane, and the
// Unsealer, with its bounded cache of data keys, that opens what the Sealer sealed.
//
// The key-encryption key never reaches the database: a data key is stored wrapped and a value is
// stored sealed, so a dump of the database holds no usable secret (ADR 0008). The package sits
// below both planes and imports neither of them; it is the only package that may import
// crypto/aes, crypto/cipher and crypto/hkdf (ADR 0033, enforced by the linter).
//
// A secret is never logged, never returned to a caller of the administration API and never
// part of an error: only its fingerprint and hint are shown.
package vault
