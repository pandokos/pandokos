# 0033. Vault: formats, derived keys, key identifiers, caches

- Status: accepted
- Date: 2026-11-13

Refines [ADR 0008](0008-vault-envelope-encryption.md) and [ADR 0030](0030-keys-format-storage-lookup.md).

## Context

ADR 0008 fixes envelope encryption with AES-256-GCM, a per-tenant data key and a pluggable
key-encryption key. Building it needs exact byte formats, a way to tell key versions apart, a
fingerprint that does not help an attacker who holds the database, and numbers for the caches.

## Decision

1. Sealed values are `0x01 ‖ nonce(12) ‖ ciphertext ‖ tag(16)` with a random nonce per seal
   (`cipher.NewGCMWithRandomNonce`). A key seals far fewer than 2^32 values.
2. The data key is a 32-byte root. HKDF-SHA-256 derives an encryption key (`info`
   `pandokos/vault/v1/credential-encryption`) and a fingerprint key
   (`pandokos/vault/v1/credential-fingerprint`).
3. Associated data are a versioned label, a zero byte and fixed-length fields: for a wrapped
   data key the tenant ID and the data key version; for a credential the tenant ID, the
   credential ID and the data key version. The version of the key-encryption key is stored
   next to the wrapped data key and bound to nothing else, so re-wrapping leaves credentials
   untouched.
4. The fingerprint is the first 16 bytes of HMAC-SHA-256 under the fingerprint key; the hint
   is the last four characters, withheld for secrets shorter than 16 characters.
5. `KeyProvider` has `Wrap`, `Unwrap`, `Available` and `Name`. The local provider reads one
   base64 line of 32 bytes; the version identifier is derived from the key (`local-` and 16
   hexadecimal characters of a SHA-256). Versions are registered in the global table `kek_version`
   by activation at start, have a state, and `serve` refuses to start when an active or retiring one
   is not available ([ADR 0068](0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md)).
6. The gateway caches opened credentials for `cache.credential_ttl` (30 s, at most 60 s) and
   derived data keys for `cache.data_key_ttl` (5 m, at most 15 m), each bounded to 10 000
   entries, invalidated by the payload `vault:<tenant>` on the notification channel of ADR
   0030. The lifetime is the guarantee; notifications shorten it.

## Consequences

A change of algorithm is a new format byte and a new label. A wrong key file stops the
process at start with the missing version named. A revoked credential can be used for up to
the credential lifetime; a removed data key for up to the sum of both. Fingerprints of one
secret differ between tenants and cannot be compared across them.

## Alternatives considered

A counter nonce (needs durable state per key); the data key used directly for both purposes
(one key, two primitives); an unkeyed or globally keyed hash as fingerprint (offline guessing,
cross-tenant correlation); operator-chosen version labels (a label can be attached to the
wrong file); no registry of versions (a wrong file would fail tenant by tenant).

## History

- 2026-11-18: recorded as accepted by the maintainer.
- 2026-11-23: sprint 6.3 amends point 5: versions are registered by activation at start (`kek_activate`), not when a data key is wrapped, and have a state (`active`, `retiring`, `retired`); `serve` needs the active and the retiring ones ([ADR 0068](0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md)).
- 2026-11-23: sprint 6.4 amends the vault's scope: it seals a second kind of object, a webhook signing secret, under the tenant's data key with associated data of its own ([ADR 0071](0071-webhook-destinations-signature-secrets-and-egress.md)).
- 2026-11-24: sprint 12.1 amends point 5: an external provider's identifier is computed by the service from the key (an HMAC under the key version, prefixed by the provider's name), and a wrapped key of the transit provider has the format `0x02` ([ADR 0073](0073-the-transit-key-provider.md)).
- 2026-12-11: sprint 14.2 moves the package: the key machinery, the envelope and the sealed-value library are internal/kernel/vault, still the only package that uses the encryption libraries; the opener's choice and cache of provider credentials and the validator are internal/modules/llmgateway/credentials ([ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), decision 7). No format changes.
- 2026-12-11: sprint 14.3 adds key domains: the labels of this record are those of the domains `llm-gateway/provider-credentials` and `kernel/webhook-secret`; new domains derive their labels by the rule of [ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), decision 10. No format changes.
- 2026-12-14: sprint 13.1 adds the organization form of a wrapped data key (`0x03`, associated data v2) and the wrapped organization key; the formats above are read for ever ([ADR 0090](0090-a-key-encryption-key-per-organization.md)).
- 2026-12-23: sprint 16.2 adds the key domain `pseudonymization/token-vault` and `SealMany`, which seals many values with one use of the data key, in the same format ([ADR 0103](0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md)). No format changes.
