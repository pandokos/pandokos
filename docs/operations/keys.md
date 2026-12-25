# Keys, `init` and revocation

Pandokos issues three kinds of key. All are bearer credentials: whoever holds the key acts as its
owner, so keep it in a file with restricted access and never in a command line or a log.

A virtual key is presented in the header of the family being called: `Authorization: Bearer <key>` on `openai` routes; on `anthropic` routes either `Authorization: Bearer <key>` or `X-Api-Key: <key>` (both present must be equal; see the [gateway guide](gateway.md)).

- A **platform key** belongs to a **service account of the platform** and holds its roles (`platform-admin` by default,
  `platform-auditor`). It administers the installation. It has no permission inside a tenant. A key made without naming an
  account, the bootstrap key of `init` included, gets an account of its own, `key-<key id>`, with `platform-admin`; a key
  without an account is refused.
- An **organization key** (`pdk_o…`) belongs to a **service account of one organization** and holds its roles
  (`organization-admin`, `organization-auditor`, `organization-billing`). It administers the organization's tenants, keys,
  accounts, issuers, users and audit log; it has no permission inside a tenant and none of the platform
  ([organizations guide](organizations.md)).
- A **virtual key** belongs to one service account of one tenant. What it may do follows from the
  roles of the service account (`tenant-admin`, `inference`) and from its optional scopes.

## Format

```
pdk_<key id>_<secret><checksum>
```

A key is 81 characters: the prefix `pdk_`, a 17-character key ID (a kind letter, `t` for a virtual
key, `p` for a platform key and `o` for an organization key, then 16 characters), a separator, a 256-bit secret and a CRC-32
checksum, in the lower-case base32 alphabet `a-z2-7`. The key ID is public: it names the key in the
API, in logs and in audit records. Only the SHA-256 of the secret is stored. The expression for
secret scanners is:

```
pdk_[top][a-z2-7]{16}_[a-z2-7]{59}
```

Use it in the secret scanner of your repositories: as a custom pattern in GitHub secret scanning
where your plan offers custom patterns, or as a rule of a scanner run in CI. The Pandokos
repository itself scans its whole history with gitleaks in CI (`make secrets`, rule in
`.gitleaks.toml`); copy that rule if you use gitleaks. A key found in a repository must be
revoked: removing it from the history is not enough. A key is shown once, when it is created;
there is no way to read it back.

## First run

```
pandokos migrate
pandokos init --key-out ./bootstrap.key
pandokos serve &
export PANDOKOS_CLI_KEY_FILE=./bootstrap.key
pandokos platform-key create --key-out ./platform.key      # a key that is not the bootstrap key (its own platform service account)
pandokos organization create acme-org --max-tenants 10 --administrator-key-out ./acme-org.key
PANDOKOS_CLI_KEY_FILE=./acme-org.key pandokos tenant create acme --organization acme-org --admin-key-out ./acme-admin.key
```

The platform creates no tenant: it creates an organization and its first administrator (a service account with a key),
and that key creates the tenant. **A key and a token of the same service account do the same things**
([tokens guide](tokens.md#2-who-registers-an-issuer-and-what-a-token-is-mapped-onto)): disabling the account stops both.

With the key of the tenant's administrator the tenant creates its own service accounts and keys:

```
export PANDOKOS_CLI_KEY_FILE=./acme-admin.key
pandokos service-account create --role inference caller
pandokos key create --service-account caller --key-out ./caller.key
```

`pandokos init` runs on the host with the configuration of the installation and the admin database
user. It issues the **bootstrap key**, a platform key that always expires (`--ttl`, 5 minutes to
720 hours, default 24 hours). Without `--key-out` it prints the key once on standard output; with
it the key is written to a new file with mode 0600. A fresh installation accepts nothing until
`init` runs: there are no default credentials. If a usable platform key already exists `init`
refuses; `init --recover` issues a new one when every platform key is lost, and the audit record
says so. The bootstrap key belongs to a new service account `key-<key id>` with `platform-admin`; the audit record
`platform_key.bootstrap` names it, and a platform export lists it.

While a bootstrap key is usable, `serve` logs `bootstrap key active` at start and every hour, every
response to that key carries `X-Pandokos-Warning: bootstrap-key-active`, and the CLI prints a
warning. Create a platform key and revoke the bootstrap key.

## Pinning a key to a provider credential

`pandokos key create --credential ID` (the field `credential_id` of the API) pins the new virtual
key to one provider credential of the tenant. The pin is set when the key is created and cannot be
changed; issue a new key to change it. The rule (decision D-6 of sprint 2.1): a pinned key uses its
credential for that credential's provider, and the tenant's default credential for any other
provider. Nothing ever falls back to another credential: if the pinned credential is disabled or
revoked, calls for its provider fail. Deleting a credential clears the pin of the keys that held it
(the audit row of the deletion says how many in `cleared_pins`). A key without a pin uses the default
credential of each provider.

A credential is opened for a call only when the key holds `credential:use`. A key with `scopes` therefore needs `credential:use` next to
`model:invoke` for the credentials of its tenant ([permissions](../reference/permissions.md)). The
built-in `inference` and `tenant-admin` roles hold both.

## Limiting a key to models

`pandokos key create --model REF` (repeatable; the field `models` of the API) limits the new key to
the listed models. A reference is `provider/name`, for example `--model openai/gpt-4o-mini`; a key
holds 1 to 64 unique references. Every reference must name a model that is visible to the tenant when
the key is created; a reference that is unknown and one that is not visible give the same
`invalid_request` on `models`, so a tenant cannot find out which models other tenants were granted.
The list cannot change afterwards: issue a new key to change it. A key without `--model` has no list
and is limited only by what its tenant may use. Issuing a key with a list needs only
`virtual_key:write`. The model list of a key is one of four conditions of the rule that decides
whether a model may be used ([catalogue guide](catalogue.md)).

The tenant itself can be restricted to a set of models with `pandokos model-restriction set --model
REF` (repeatable) or `--none` (an empty restriction: no model), and released with
`model-restriction clear`; both need `model:restrict`, a permission of the tenant. A restriction
narrows the models the tenant may use; it never widens them. Clearing a restriction that does not
exist is not an error.

## Rotation

A service account can hold several active keys. To rotate: create a second key, deploy it, revoke
the first. Nothing needs a restart.

## How fast a revocation takes effect

| Event | Admin listener | Inference listener |
|---|---|---|
| A virtual key is revoked or expires; a service account is disabled or leaves its validity; a role is removed | the next request | at most `cache.principal_ttl` after the commit (default 30 s; at most 60 s); normally under one second when notifications arrive. Expiry and validity are checked at every request and are exact |
| A tenant is suspended | the next request | the same |
| A platform key is revoked; a platform or organization service account is disabled (a key of it, and a token mapped onto it) | the next request | not accepted there at all |
| A subject mapping is deleted; an issuer of an organization or of the platform is disabled, changed or deleted (tokens, [guide](tokens.md)) | not applicable: tokens are not accepted there | at once where notifications arrive, at most `cache.principal_ttl` otherwise |
| A token expires | not applicable | at `exp` plus `tokens.clock_skew`; one token cannot be revoked earlier |
| The identity provider withdraws a signing key | not applicable | at most `tokens.jwks.refresh_interval` (15 min); at most `tokens.jwks.max_stale` (6 h) while its key endpoint cannot be reached |

A token of a trusted issuer maps to a service account, so disabling the account or removing its role stops tokens as it stops keys. See the [tokens guide](tokens.md) for registrations and mappings.

The inference listener keeps the principal of a key for `cache.principal_ttl`. PostgreSQL
notifications shorten that: the gateway holds one connection that listens for them. A notification
cannot cross a pooler in transaction mode; when `database.address` is such a pooler, set
`database.direct_address` to PostgreSQL itself, or the listener logs `cache invalidation
unavailable` and the bound is the full 30 s. The bound holds with no notification at all, and when the listener loses its connection the principal
cache is not emptied (calls continue from it while the database is stopped); it is emptied when the
listener connects again. A
request that was authenticated before the event is not interrupted: a stream that is running
finishes. The administration API does not cache.

Disabling, revoking, replacing or deleting a provider credential, or moving the default, takes
effect on the administration listener at the next request and on a running gateway within
`cache.credential_ttl` (default 30 s; at most 60 s; see the [vault guide](vault.md)).

Changes to the catalogue, to a model grant or to a tenant's restriction reach the inference listener
within `cache.catalog_ttl` (default 30 s; at most 5 m), normally under a second; the model list of a
key cannot change, so it needs no invalidation.

## What suspension does

Suspending a tenant refuses every key of the tenant, on both listeners, with `tenant_suspended`
(403). No row is deleted; reactivating the tenant restores everything.

## Limits per key

A virtual key can be the subject of a limit rule (requests or tokens per minute, requests in flight), next to the rules of its service account and its tenant; the key ID is what the rule names ([limits guide](limits.md)). Rules are written through the administration API and the CLI.

**Revoking a key deletes its limit rules.** A revoked key can never be used again, so a rule that names
it would do nothing for ever; the database refuses to keep one (a rule is not created for a revoked key,
and a transaction that revokes a key while a rule of it remains fails at commit). `revokeVirtualKey`
deletes the key's rules in the same transaction, under the tenant's rule lock, and writes one
`limit.delete` audit row for each, with the actor that revoked the key, the request ID, the `reason`
when one was given, every field of the rule and, in `detail`, `cause` `key_revoked` and `cause_id` the
key ID. The `virtual_key.revoke` row gains `limit_rules_deleted`, the number of rules. Revoking a key that
is already revoked changes and audits nothing. Disabling a service account deletes no rule: its rules
wait for it to be enabled again.

## Things to know

- The first administrator key of a tenant is created by its organization's administrator and passes
  through that administrator's hands; the tenant can issue a new key and revoke it, and
  both acts are in its audit log. The first administrator key of an organization passes through the platform's.
- A bearer key that is seen can be replayed until it is revoked or expires. Serve both listeners
  with TLS, or terminate TLS in front of them ([TLS](tls.md)). A key is a bearer credential and is never bound to a
  certificate: the sender-constrained mechanism is a token bound to a client certificate
  ([certificate-bound tokens](certificate-bound-tokens.md)).
- Platform administrators have no permission inside a tenant. A tenant that loses its last
  `tenant-admin` key is recovered by a platform administrator under a support action ([roles guide](roles.md#7-recovering-a-tenant-that-lost-its-administrators)).

- The OAuth applications of an organization are managed with a key of a service account of the organization
  (`organization_oauth_application:read` and `:write`), or by its people; a change of one is in the organization's
  audit log ([connections guide](connections.md#2b-oauth-applications-of-an-organization)).
