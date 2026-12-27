# 0100. Credentials that renew themselves: the two OAuth 2.0 grants, renewal on demand and what a tenant sees

- Status: accepted
- Date: 2026-12-22

Amends [ADR 0020](0020-error-contract.md), [ADR 0038](0038-egress-guard-upstream-tls-and-proxy.md), [ADR 0055](0055-operational-telemetry-holds-no-tenant-data.md), [ADR 0062](0062-metrics-instruments-attributes-cardinality-and-scrape.md), [ADR 0063](0063-the-log-redaction-and-the-log-reference.md), [ADR 0072](0072-event-types-the-envelope-the-external-reference-and-platform-events.md), [ADR 0081](0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md), [ADR 0082](0082-rolling-minor-upgrades-the-mechanism.md), [ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), [ADR 0090](0090-a-key-encryption-key-per-organization.md), [ADR 0094](0094-the-event-log-and-the-webhook-of-an-organization.md), [ADR 0098](0098-connections-of-the-credential-broker.md), [ADR 0099](0099-the-brokered-call.md).
Requirement BRK-10. Design: [sprint 15.3](../../planning/epics/15-credential-broker/15.3-renewing-credentials/sprint.md),
whose decision numbers are cited below. The guide is [connections](../operations/connections.md).

## Context

[ADR 0098](0098-connections-of-the-credential-broker.md) keeps a static credential per connection and
[ADR 0099](0099-the-brokered-call.md) uses it. Many APIs accept only an access token that expires, obtained from a
token endpoint with OAuth 2.0 (BRK-10): with the client's own credentials, or after a person consented once at the
provider. A program that calls such an API through Pandokos must still hold no credential, the tenant must be told
when one can no longer be obtained, and a provider that is down must not be asked once per call or once per replica.
The client of the second grant is registered at the provider by somebody, and a consent comes back in a browser that
has no Pandokos credential.

## Decision

1. **Two more schemes** (D-1 to D-3). The list stays closed, at five: `api_key_header`, `bearer`, `basic`,
   `oauth2_client_credentials` and `oauth2_authorization_code` (points 13 to 24). With client credentials the
   client is the tenant's: the connection holds the token address (`token_url`), the client identifier, the way the client presents itself (`client_auth`: `basic`, the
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
   decides for a destination. For a connection of an application the two members are its scheme and `application`:
   naming another discards the grant and a started consent. The scopes are a set: their order alone changes nothing. A declarative plan refuses
   only a change that would discard what a person must give again, the client secret or a consent: a change of the
   scopes of a client-credentials connection is an ordinary update. Revoking the client secret discards the grant; writing it keeps the token and clears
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
7. **Failures** (D-23) are classed from a closed list, and `error_description` is never read: `invalid_grant` (a
   refresh or an exchange answered `400` or `401` with that error; the refresh token and the access token are
   deleted, where the refresh token is still the one that was sent, and nothing is retried), `invalid_client` (a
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
9. **What a tenant sees** (D-26, D-27). A connection's `status` is `disabled`, `no_credential` (no client secret;
   for a connection of an application, the application is disabled), `consent_required` (for a connection of an application: no refresh token and no
   valid access token), `renewal_failing` (its grant records a failure other than `invalid_grant` and `expired`)
   or `ready`, the first that applies. It shows the grant: scopes, when it was renewed, when the token expires, the
   failure and, after a consent, when it was given. A call with no valid token and none obtainable is answered,
   before its record is written, `502 renewal_failed` with a `Retry-After`, or `409 consent_required`. The event
   `io.pandokos.connection.renewal_failed.v1` is written by a trigger of the module when the recorded class changes to
   `invalid_client`, `refused`, `invalid_grant` or `expired` (an access token without a refresh token that ended),
   the four that nobody's waiting repairs. The organization learns that the provider refuses its client from the
   application itself (`client_refused_at`, set by the gateway role at an `invalid_client` and cleared by the next
   renewal or consent that succeeds); no event of the organization is written. *Refused:* an event for every
   failure, which floods the log while a provider is down.
10. **The event types a destination may name** (D-28) are the declarations of the modules. The database check of
    migration `0017`, which listed three names, is replaced (kernel migration `0031`) by a check of their form and
    number; the administration validates that the type exists. *Refused:* a longer list, which every module's next
    type would have to change.
11. **The addresses** (D-31). The token address of a client-credentials connection is reached with the transport of the connection's class: public addresses, the
    operator's proxy included, or the listed private networks when the connection is private. It is validated as a
    base address is, but keeps a trailing slash. No redirect is followed, the exchange ends at
    `oauth.token_timeout` and at most 64 KiB of the answer are read. *Refused:* a separate mark for the token address,
    which lets a connection that is not private reach inside. Every address of an application that Pandokos dials
    (the base address, the token address, the revocation address) is of the public class; an application has no
    private mark. The authorization address is opened by the person's browser and never dialled.
12. **The cache** (D-32). A ready connection is kept until `cache.credential_ttl` or the renewal time of its token,
    whichever comes first; a grant that is deleted, or whose tokens are dropped, notifies `vault:<tenant>`, a renewal
    notifies nothing; an application that is disabled, deleted or changed in a way that ends the consents notifies
    `organization:<id>`. *Refused:* a notification at each renewal, which empties every tenant's caches in every instance for nothing.

13. **The client of the grant with a consent is an OAuth application of the tenant's organization** (D-3, D-4).
    It holds everything that is the same for every tenant: the one base address of the API, the authorization, token
    and revocation addresses, the client identifier and sealed secret, the way the client presents itself, the
    scopes and the provider's extra parameters. A connection of the type names it and holds its name, description,
    `enabled` and access list: no tenant sets an address, a scope or a secret. The application is registered at the
    provider by the organization, because that is where one says which organization or service the tenants use it
    for; it opens no data without a person's consent, so it is not a credential of the organization shared with
    tenants. *Refused:* the client in each connection (the same secret copied into many tenants' connections); a list
    of base addresses the tenant picks from (the endpoint is not the tenant's to choose).
14. **Several applications for an organization, each for every tenant** (D-5), one for each service, endpoint or set
    of scopes. They are managed with two permissions of the organization scope,
    `organization_oauth_application:read` and `organization_oauth_application:write`, and `client_secret` is
    write-only. *Refused:* an application limited to some tenants. A tenant that wants a registration of its own at
    the provider wants to operate as an organization, and is given one.
15. **The application's secret is a secret of the organization that a module owns** (D-6): a row of the kernel's
    `organization_secret` (kernel migration `0033`), sealed in the form of ADR 0090 with the purpose
    `credential-broker/oauth-application` followed by the record in the associated data, so that one record's value
    does not open as another's. The rotation, the retirement of a key version, the erasure of an organization, the
    move and the recovery script name that one table and no module. *Refused:* a table of the module's own in the
    six lists of the kernel.
16. **A tenant's session reaches its organization's applications only through definer functions** bound to the
    organization of the session's tenant (D-7): the list a tenant reads (name, description, base address, scopes,
    `enabled`), the members a call, a consent and a renewal need, and the one record of the secret
    (`tenant_organization_secret`, for the gateway role alone). An organization's session reads no connection.
17. **A version voids consents** (D-8). The database grows an application's `version` when `base_url`,
    `authorization_url`, `token_url`, `revocation_url`, `client_id` or the set of `scopes` change. A grant carries the
    version it was obtained at and is read only while the two are equal, so the change voids every consent in every
    tenant with no write in any. It is carried out at once, and the answer and the audit row say
    `consents_voided`. A change of `token_url`, `revocation_url` or `client_id` must carry the secret again, so that
    nobody who writes an application learns a secret it did not write; a new secret, `client_auth`, the parameters,
    the description and `enabled` keep the consents. *Refused:* a confirmation the caller must send
    (`void_consents`).
18. **Stopping and deleting** (D-9). `enabled: false` stops consents, token requests and calls, within seconds, and
    keeps the consents. An application that a connection of any tenant names is not deleted, and the answer names
    no tenant.
19. **The consent** (D-12 to D-19). `startConnectionConsent` needs `connection:rotate` and takes no idempotency
    key, because the answer holds the state. The state is the tenant's identifier and 32 random bytes, kept hashed
    as a whole, valid once and ten minutes of the database's clock, replaced by the next start. The return reads the
    identifier, works in the session of that tenant only and deletes the started consent by its hash, in one
    indexed statement; a tenant that does not exist or is not active, and a state whose time has passed, give the answer of an unknown state. The
    identifier is opaque and opens nothing. *Refused:* a definer function that looks for the hash tenant by tenant,
    which does that work for a request nobody authenticates. The PKCE verifier (`S256`) is random and sealed, not derived from the state. The
    return is `GET /-/oauth/callback` on the inference listener, served by the gateway role where brokered calls are
    on, because the exchange opens a secret. The redirect address is `credential-broker.oauth.public_origin` plus
    that path, built by the administration, stored with the started consent and sent again in the exchange; there is
    no default. Pandokos binds a consent to the tenant, the connection and two versions and to no person: the
    **caller** gives the address inside its own session and checks, at the return, that the browser is the one it
    sent (D-14). A `return_url` is optional for each start, its query is kept as given, and a browser is redirected only for a state that exists
    (D-15, D-17). `iss` is not checked: no tenant chooses an address. An answer without a refresh token is a consent
    that worked, and replaces the earlier grant: tokens of two accounts are never mixed. A consent that fails leaves
    the stored grant as it is.
20. **The return stores nothing it should not.** It is a fenced write: nothing is stored when the connection's
    settings changed, or when the grant was revoked or written by another consent since the statement that took the
    started consent, which also reads the grant (`connection_changed`). A consent that replaces a grant notifies the
    other instances, so that they drop the earlier access token. An answer whose state is spent carries no
    `Retry-After`: it says to start the consent again.
21. **The refresh** is the renewal of points 4 to 8 with the application's client and no `scope`. The new access
    token and, when the answer has one, the new refresh token are stored by one update fenced by both records that
    were used and by the application's version, which must still be the application's. A refresh token that is kept
    is sealed again when the data key of the access token is another. Records of a failure and the deletion of a
    refused consent have the version fence too. The application's `secret_version` grows with each write of its
    secret, and a refusal or a success of a request made with an earlier secret marks nothing.
22. **The audit** (D-29). `connection_consent.start`, `.complete`, `.revoke` and `.revoke_service` in the tenant's
    log; `organization_oauth_application.create`, `.update` and `.delete` in the organization's. The gateway role
    writes its two through definer functions with typed arguments. A renewal is not audited.
23. **Revocation** (D-30). Revoking a consent, or deleting its connection, destroys the grant and a started consent
    at the commit. When the application has a `revocation_url`, the sealed refresh token (the access token without
    one) moves to `connection_revocation` in the same transaction, without being opened, and the gateway role sends
    it (RFC 7009) from a job that runs every 15 seconds, up to eight rows at a time and two of one organization in all
    the gateways (migration `0053`): three attempts, the second no sooner than one minute and the third no sooner than four minutes after it was queued, then `gave_up`. `200` is
    `revoked`; another answer that is not `429` or `5xx` is `refused`. A sender
    puts a row back or ends it only on the lease it took, so a stalled one counts and ends nothing for the next. Every ending that a sender reaches deletes the
    row and writes the audit row. A consent that starts or completes deletes the tenant's queued revocations for the
    same application, so that a late one does not end the new consent. The worker deletes every five minutes the
    rows older than fifteen minutes, and the grants whose application changed. A change of settings, a replaced
    consent, a change of an application and the deletion of a tenant tell the service nothing. *Refused:* telling
    the service within the request (it would wait on the provider and could fail), and a revocation of the old token
    when a consent is replaced (some providers then end the new one too).
24. **Moves and deletion** (D-33, D-34). Grants, applications and the organization's secrets move as records;
    started consents and queued revocations stay with the cell. After a move the consents are valid and the redirect
    address is the destination cell's.

The lists, name for name. Scheme types: `api_key_header`, `bearer`, `basic`, `oauth2_client_credentials`,
`oauth2_authorization_code`. Failure classes: `invalid_client`, `refused`, `status`, `unreachable`, `answer`,
`egress`, `invalid_grant`; the grant also records `expired`. Statuses: `ready`, `no_credential`, `disabled`,
`renewal_failing`, `consent_required`. Codes of a brokered call, sixteen: `unauthenticated`, `invalid_request`,
`not_found`, `tenant_suspended`, `forbidden`, `connection_not_found`, `connection_disabled`, `no_credential`,
`request_too_large`, `destination_not_allowed`, `upstream_unreachable`, `upstream_timeout`, `unavailable`,
`internal`, `renewal_failed`, `consent_required`. Parameters of an authorization address that an application may not
set: `response_type`, `client_id`, `redirect_uri`, `scope`, `state`, `code_challenge`, `code_challenge_method`,
`response_mode`, `request`, `request_uri`, `nonce`, `client_secret`, `code`, `code_verifier`, `grant_type`,
`refresh_token`. Outcomes of a return: `connected`, `denied`, `provider_error`, `connection_changed`,
`exchange_failed`, `unavailable`. Outcomes of a revocation: `revoked`, `refused`, `gave_up`. What a revocation
answers (`service_revocation`): `queued`, `not_configured`, `nothing_to_revoke`.

## Consequences

- **The process can stop between the provider's answer and the commit**: there is no transaction with the provider.
  A client-credentials grant always allows another token. A refresh of a provider that replaces refresh tokens on use
  without grace then leaves the old token stored: the next renewal is `invalid_grant` and a person consents again.
- **A holder that comes back after its lease** (a provider slower than `oauth.token_timeout` plus 20 s, a paused
  process) stores its result only if it does so before the instance that took over processes the provider's refusal of
  the replaced token. If that `invalid_grant` is processed first, both tokens are deleted, the late result finds
  nothing to replace and a person consents again.
- **A renewal has no row of `connection_call`.** It uses the client secret before the record of the call that asked
  for it, and a call refused there has none. A token request is counted (M88), has its line `token request` and is
  seen by the tenant as `renewed_at`.
- **A token without a known lifetime that the provider ends** is renewed only after the API answered `401`, so one
  call fails at least.
- A mark reaches the cache of the instance that saw the `401`; another instance may present the old token until its
  cache entry ends, at most `cache.credential_ttl`, or until it sees a `401` for it in turn.
- A token request that is in flight when the client secret of a connection is replaced is not interrupted: it reaches
  the provider, and its result is neither recorded nor stored. An application's secret is replaced under the same
  record; its `secret_version` tells the two apart, so a refusal of a request made with the old secret records
  nothing.
- **A revocation during a refresh that replaces the refresh token** tells the provider of the token stored at that
  moment, which it may already have replaced; whether that ends the authorization is the provider's.
- **The take of a queued revocation and the worker's job go through the tenants** of the organizations that have an
  application, one tenant scope at a time, in background work. With 1000 such tenants and nothing due, on the
  development machine: `connection_revocation_take`, which each gateway runs every 15 seconds, 29 to 44 ms
  (22 to 50 ms since migration `0053`);
  `connection_hygiene`, which the worker runs every 5 minutes, 27 to 29 ms. Both grow with that number. Accepted; the options, and when
  to act, are in [issue 200](https://github.com/pandokos/pandokos/issues/200).
- The gateway role writes `connection_grant` and seals with the tenant's data key, which the write of the client
  secret has created. It can cause the event by writing a failure; it can already open every credential of the
  tenants it serves.
- The gateway processes must reach the token and revocation addresses; behind a proxy the requirement of
  [ADR 0099](0099-the-brokered-call.md) covers them.
- **Whoever opens the authorization address decides the account** that the connection is bound to.
- **A revocation during the first consent of a connection** finds nothing: while the code is being exchanged the
  started consent is already spent and no grant exists, so `revokeConnectionConsent` answers `409 invalid_state` and
  the consent then completes. Revoke again once the connection is `ready`. With an earlier grant the revocation
  succeeds and the consent stores nothing.
- **Tokens that a return obtained and did not store** (`connection_changed`, a database that does not take them) are
  dropped without telling the provider.
- **A tenant can use its organization's application** to ask anybody to consent under the organization's name, to
  make the provider act against the application by abusing a consent truly given, and, by revoking, to end at a
  provider that revokes per person and application every consent of that person to it. The organization's stops are
  `enabled` and leaving `revocation_url` out. The organization, which owns the application, can point its addresses
  elsewhere: each such change voids every grant and is audited.
- **A revocation may not be delivered** (three failures, a gateway that does not serve the broker, a suspended or
  erased tenant, the application deleted or changed), **may end more than was asked**, and one already in flight when
  a new consent completes may end it. A consent through an application, by whatever person and connection of the
  tenant, drops the tenant's queued revocations for that application. The rows dropped by a consent, by the worker,
  by the tenant's erasure and by the deletion of the application have no `revoke_service` row in the audit log.
- **A return spends the state first.** A return answered `unavailable` after that (a database or a key service
  that is away) needs a new start.
- **The places of the return are shared by organization**: at most four exchanges of one organization and 64 of all are
  in flight in a process, whatever tenant they are of, and the sixteen places of the process are held only while a
  return is read. While a token endpoint is slow, for up to `oauth.token_timeout`, a return of its own organization may
  be refused: `503` at once, with the state unspent. The numbers are constants. The share is of the organization and not of the
  tenant because an organization makes its own tenants.
- A `return_url` on `http://` loopback sends the person's browser to its own machine.
- A compromised gateway role could, with the definer functions, write a completion row that did not happen in a
  tenant's log or mark an application refused; it can already open every credential of the tenants it serves.

## Alternatives considered

Those of each decision. **The tenant obtaining tokens itself** and writing them as a `bearer` credential leaves the
client secret in the tenant's program, which is what the broker exists to avoid. **The return on the administration
listener** would make the administration role open a secret. **A job that renews and checks every consent** keeps
asking for connections that nobody calls.

## History

- 2026-12-26: sprint 10.2: a return whose ten minutes have passed is answered as one whose state is unknown, without a redirect; `expired` is no outcome of a return any more.
- 2026-12-26: sprint 10.2: revocations are sent several at once, and an organization has at most two on their way (decision 23, migration `0053`).
- 2026-12-26: sprint 10.2: the exchanges of a return have a share for each organization, and a return without a place keeps its state (Consequences).
- 2026-12-23: sprint 15.4 ([ADR 0101](0101-records-export-and-oversight-of-connections.md)) builds what this record left to it: the grant's metadata in the export, the check of the tokens at a move, the organization's declarative member and view of the connections that use an application, and the proofs against a real authorization server. A consent whose return meets a connection stopped from outside stores nothing.
- 2026-12-23: accepted by the maintainer after review, for release v0.6.0.
- 2026-12-26: sprint 10.2: a started consent whose ten minutes have passed is deleted, with its sealed verifier, by the worker's job, within five minutes (migration `0054`). Its return was `400` already.
