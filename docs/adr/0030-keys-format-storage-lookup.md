# 0030. Keys: format, storage, lookup, platform keys, revocation bound

- Status: accepted
- Date: 2026-11-12

Refines [ADR 0005](0005-data-plane-authentication.md), [ADR 0004](0004-postgresql-and-rls.md) and [ADR 0003](0003-single-binary-with-roles.md).

## Context

IAM-03 asks for a key that is shown once, stored as a hash, identified by a non-secret ID and recognizable by scanners. Forced row-level security binds the owner, so a definer function cannot read `virtual_key` before a tenant is known. Revocation must take effect within a documented bound on the data plane, where principals are cached.

## Decision

The key is `pdk_<key id>_<secret><checksum>`, 81 characters of lower-case base32: a 17-character key ID with a kind letter, a 256-bit secret, a CRC-32 checksum; only the SHA-256 of the secret is stored. The lookup function reads a directory of (key ID, tenant) and returns the tenant only; everything else is read in that tenant's session. Platform keys are their own global table and carry their role; there is no platform account. The admin API does not cache principals; the gateway does, for `cache.principal_ttl` (default 30 s, at most 60 s), invalidated by PostgreSQL notifications received on one dedicated direct connection that proves itself with probes sent from a second connection; the lifetime is the guarantee. `init` connects as the admin database user, not as the owner.


The bound on revocation, per event:

| Event | Admin listener | Inference listener |
|---|---|---|
| A virtual key is revoked or expires; a service account is disabled or leaves its validity; a role is removed | the next request | at most `cache.principal_ttl` after the commit (default 30 s; cannot be configured above 60 s); normally under one second when notifications arrive. Expiry and validity are checked at every request and are exact |
| A tenant is suspended | the next request | the same |
| A platform key is revoked | the next request | not accepted there at all |

## Consequences

Two round trips on a cache miss; behind a transaction pooler the listener needs `database.direct_address`; `init` needs the admin database password on the host.

## Alternatives considered

The tenant ID inside the key (no directory, longer key, tenant visible in the key); a policy for the owner on `virtual_key`; one key table with a nullable tenant; a cache on the admin API.

## History

- 2026-11: sprint 2.1 adds the payload `vault:<tenant>`, which the principal cache ignores.
- 2026-11: sprint 2.2 adds the payloads `catalog` and `catalog:<tenant>`, which the principal cache ignores.
- 2026-11: sprint 3.2: the notification listener no longer empties the caches when its connection is lost, only when it connects again, so that calls continue from the caches while the database is stopped; the bound on revocation stays the cache lifetimes (`cache.principal_ttl`, at most 60 s).
- 2026-11: sprint 4.1: a credential that does not start with `pdk_` may be a token of a trusted issuer ([ADR 0045](0045-trusted-token-issuers.md)); it is never retried as a key, and a value that starts with `pdk_` is never tried as a token. The notification payload `issuers` (a platform-level registration or its tenant list changed) is ignored by the key cache, the vault opener and the catalogue cache, and drops the registration and token-principal caches.
- 2026-11-18: recorded as accepted by the maintainer.
- 2026-11-22: sprint 4.3: the cached principal holds the permissions of the active custom roles of the key's service account; `tenant_role` sends the tenant's cache notification on every change ([ADR 0060](0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md)).
- 2026-12-01: sprint 8.1 proves the bound on revocation on three instances behind a load balancer: a key revoked through one instance is refused by all of them within the cache lifetimes, with notifications and with one instance that cannot hear ([ADR 0079](0079-replicas-behind-a-load-balancer.md)).
- 2026-12-26: the two caches of the token path (the registration of an issuer, the principal of a subject) keep no result of a read that an invalidation overtook, as the cache of keys does, and calls that need the same entry share one read.
- 2026-12-26: a cost of the rule above, stated: a cache knows that something changed while it was reading, not for whom. While one tenant or organization makes changes without a pause, a read of another that was under way is answered and may not be kept, so the calls of the others read the database more often. It holds for the caches of keys, tokens, limits, access to the catalogue, credentials and connections. What is in a cache stays, and no call is judged on an older state.
- 2026-12-26: `organization:<id>` says that the organization itself, its key or its OAuth applications changed. It drops the identities of tokens that belong to the organization, its cached key and the connections that use one of its applications; the caches of keys, catalogue, limit rules, provider credentials and pseudonymization ignore it, because a change that reaches a tenant sends `tenant:<id>` as well. A payload that a cache does not know still empties it, and one test compares the payloads that the migrations and the code send with what each cache does.
- 2026-12-26: a change is told to the caches of whom it is about (migrations `0049` and `0052`). An issuer of an organization, or an identity mapped onto one of its accounts, sends `organization:<id>`, and an identity mapped onto an account of a tenant `tenant:<id>`: `issuers` is left to the issuers of the platform and their mappings. The registration of an issuer belongs in the cache to its organization, so `organization:<id>` drops it, and a token of a disabled issuer is refused there before its principal is looked up. The ceilings and the time zone of an organization send `limits:<tenant>` for each of its tenants: `limits` is left to what holds for every organization. The two caches of the token path drop every refusal at each `tenant:<id>` and `organization:<id>`, because a refusal is nobody's and an identity that was unknown may be mapped now; the cost is one more read of a refused token. One bound to know: a token that names several audiences, and that a later issuer of another organization makes ambiguous, is refused when `cache.principal_ttl` ends at the latest.
