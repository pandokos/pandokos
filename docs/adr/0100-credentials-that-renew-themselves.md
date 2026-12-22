# 0100. Credentials that renew themselves: the client-credentials grant, renewal on demand and what a tenant sees

- Status: proposed
- Date: 2026-12-22

This record is written in two steps. The first, below, is the credential that the broker obtains with the client
credentials of a tenant. The grant that needs a person's consent follows and extends this record.

Amends [ADR 0020](0020-error-contract.md), [ADR 0038](0038-egress-guard-upstream-tls-and-proxy.md), [ADR 0055](0055-operational-telemetry-holds-no-tenant-data.md), [ADR 0062](0062-metrics-instruments-attributes-cardinality-and-scrape.md), [ADR 0063](0063-the-log-redaction-and-the-log-reference.md), [ADR 0072](0072-event-types-the-envelope-the-external-reference-and-platform-events.md), [ADR 0081](0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md), [ADR 0082](0082-rolling-minor-upgrades-the-mechanism.md), [ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), [ADR 0098](0098-connections-of-the-credential-broker.md), [ADR 0099](0099-the-brokered-call.md).
Requirement BRK-10. Design: [sprint 15.3](../../planning/epics/15-credential-broker/15.3-renewing-credentials/sprint.md),
whose decision numbers are cited below. The guide is [connections](../operations/connections.md).

## Context

[ADR 0098](0098-connections-of-the-credential-broker.md) keeps a static credential per connection and
[ADR 0099](0099-the-brokered-call.md) uses it. Many APIs accept only an access token that expires, obtained from a
token endpoint with OAuth 2.0 (BRK-10). A program that calls such an API through Pandokos must still hold no
credential, the tenant must be told when one can no longer be obtained, and a provider that is down must not be
asked once per call or once per replica.

## Decision

1. **A fourth scheme, `oauth2_client_credentials`** (D-1 to D-3). The list stays closed: `api_key_header`,
   `bearer`, `basic` and `oauth2_client_credentials`. The client is the tenant's: the connection holds the token
   address (`token_url`), the client identifier, the way the client presents itself (`client_auth`: `basic`, the
   default, or `post`) and the scopes, and its credential is the client secret, written and never read back as any
   other. The access token is presented as `Authorization: Bearer` only, so injection, the removal of inbound
   credentials and the echo filter of ADR 0099 apply unchanged; a `token_type` other than `bearer` is an answer
   the broker cannot use. *Refused:* one client of the organization or of the platform for this grant, because the
   identifier and the secret are then the whole credential and every tenant would get the same access.
2. **What the broker obtains is stored apart** (D-10), in `connection_grant`, one row per connection: the sealed
   access token, when it was obtained and when it expires, the granted scopes, the record of a failure and the lease
   of a renewal. The token is sealed in the module's key domain under a record of its own, by the gateway role; the
   administration role cannot select it. *Refused:* a token kept in memory only, which makes every replica and every
   restart ask the provider again.
3. **A change of what a token was obtained for discards it** (D-11). `base_url`, `private`, any member of the scheme,
   the scopes included, discard the grant; all of them but the scopes also discard the client secret, as ADR 0098
   decides for a destination. The scopes are a set: their order alone changes nothing. A declarative plan refuses
   only a change that would discard what a person must give again, the client secret: a change of the scopes is an
   ordinary update. Revoking the client secret discards the grant; writing it keeps the token and clears
   the record of a failure. The database enforces the rule across roles: `connection.settings_version`, which no role
   writes, grows with each such change, a trigger deletes the grant, every read of a grant joins on the version and
   the gateway stores a result only on a row of the version it asked for. *Refused:* a lock of the connection by the
   gateway, which holds no privilege to write it.
4. **Renewal on demand** (D-20), in the resolver of a call and nowhere else: when no token is stored, when the
   database's clock reached `access_expires_at` less 60 seconds, or half the lifetime for a token that lives under
   two minutes, or when the token was marked refused. *Refused:* a job that renews every connection, which keeps
   asking for connections that nobody calls.
5. **One renewal at a time** (D-21). Calls of one process share it; across replicas the grant's row holds a lease of
   `oauth.token_timeout` plus 20 s, taken in one short transaction. No database connection is held while the provider
   is awaited. While the stored token is valid only the holder waits, and every other call uses that token; with none
   valid, the others read the row again until a token, a failure or the token timeout plus five seconds. *Refused:* a
   lock held for the exchange, which ties a connection of the pool to the provider's speed.
6. **The result is stored by one fenced update** (D-22), on a context of its own, tried three times. It writes only
   on a row that still holds the access record that was used, at the settings version asked for; a first token used
   none, so it is fenced by the lease as well. It writes only while the client secret that was used is the stored one,
   and the record of a failure has the same rule; both run behind the lock of the row, so that a secret written
   meanwhile is seen. A holder that stalled, or whose row or secret was replaced meanwhile, changes nothing, gives its
   lease back and its token is not used: the row is resolved once more. *Refused:* a fence on the lease alone, which
   would lose the only valid token of a holder that stalled past it, once the provider replaces tokens on use.
7. **Failures** (D-23) are classed from a closed list, and `error_description` is never read: `invalid_client` (a
   `401`, or the error `invalid_client` or `unauthorized_client`), `refused` (another `4xx` but `429`, or a `200`
   with an error and no token), `status` (`429`, `5xx`, a redirect or any other status), `unreachable` (no
   connection, a TLS failure, a timeout), `answer` (a `200` that is not
   a usable token) and `egress` (the guard refused the address). The class is recorded on the row and no replica
   asks again before `retry_at`, 5 s doubled at each consecutive failure, at most 5 minutes; a success clears the
   record. A client secret that the key service does not open is not of this list: the call is `503 unavailable`, as
   in any key outage, and nothing is recorded. *Refused:* an immediate retry, which turns a provider that is down into one request per call.
8. **A `401` of the external API** (D-24) is returned as it is and nothing is sent twice. A renewable token that was
   obtained at least 60 seconds earlier is marked expired, so that a following call renews it. *Refused:* replaying
   the call, which needs the body to be held. A token answer without a usable `expires_in` (D-25) is used until the
   API refuses it.
9. **What a tenant sees** (D-26, D-27). A connection's `status` is `ready`, `no_credential`, `disabled` or
   `renewal_failing` (its grant records a failure), and it shows the grant: scopes, when it was renewed, when the
   token expires and the failure. A call with no valid token and none obtainable is answered `502` with the code
   `renewal_failed` and a `Retry-After`, before its record is written. The event
   `io.pandokos.connection.renewal_failed.v1` is written by a trigger of the module when the recorded class changes to
   `invalid_client` or `refused`, the two that nobody's waiting repairs. *Refused:* an event for every failure, which
   floods the log while a provider is down.
10. **The event types a destination may name** (D-28) are the declarations of the modules. The database check of
    migration `0017`, which listed three names, is replaced (kernel migration `0031`) by a check of their form and
    number; the administration validates that the type exists. *Refused:* a longer list, which every module's next
    type would have to change.
11. **The token address** (D-31) is reached with the transport of the connection's class: public addresses, the
    operator's proxy included, or the listed private networks when the connection is private. It is validated as a
    base address is, but keeps a trailing slash. No redirect is followed, the exchange ends at
    `oauth.token_timeout` and at most 64 KiB of the answer are read. *Refused:* a separate mark for the token address,
    which lets a connection that is not private reach inside.
12. **The cache** (D-32). A ready connection is kept until `cache.credential_ttl` or the renewal time of its token,
    whichever comes first; a grant that is deleted notifies `vault:<tenant>`, a renewal notifies nothing. *Refused:*
    a notification at each renewal, which empties every tenant's caches in every instance for nothing.

The lists, name for name. Scheme types: `api_key_header`, `bearer`, `basic`, `oauth2_client_credentials`. Failure
classes: `invalid_client`, `refused`, `status`, `unreachable`, `answer`, `egress`. Statuses: `ready`,
`no_credential`, `disabled`, `renewal_failing`. Codes of a brokered call, fifteen: `unauthenticated`,
`invalid_request`, `not_found`, `tenant_suspended`, `forbidden`, `connection_not_found`, `connection_disabled`,
`no_credential`, `request_too_large`, `destination_not_allowed`, `upstream_unreachable`, `upstream_timeout`,
`unavailable`, `internal`, `renewal_failed`.

## Consequences

- **The process can stop between the provider's answer and the commit**: there is no transaction with the provider.
  The next holder asks for another token, which a client-credentials grant always allows.
- **A renewal has no row of `connection_call`.** It uses the client secret before the record of the call that asked
  for it, and a call refused there has none. A token request is counted (M88), has its line `token request` and is
  seen by the tenant as `renewed_at`.
- **A token without a known lifetime that the provider ends** is renewed only after the API answered `401`, so one
  call fails at least.
- A mark reaches the cache of the instance that saw the `401`; another instance may present the old token until its
  cache entry ends, at most `cache.credential_ttl`, or until it sees a `401` for it in turn.
- A token request that is in flight when the client secret is replaced is not interrupted: it reaches the provider,
  and its result is neither recorded nor stored.
- The gateway role writes `connection_grant` and seals with the tenant's data key, which the write of the client
  secret has created. It can cause the event by writing a failure; it can already open every credential of the
  tenants it serves.
- The gateway processes must reach the token addresses; behind a proxy the requirement of
  [ADR 0099](0099-the-brokered-call.md) covers them.

## Alternatives considered

Those of each decision. **The tenant obtaining tokens itself** and writing them as a `bearer` credential leaves the
client secret in the tenant's program, which is what the broker exists to avoid.
