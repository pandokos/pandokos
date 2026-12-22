---
id: SPRINT-15.3
title: Renewing credentials
epic: EPIC-15
release: v0.6
status: in-progress
design: frozen 2026-12-22
---

# Sprint 15.3 — Renewing credentials

- Epic: [15 — Credential broker](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Scope: the epic file, section 15.3; the accepted
  [kernel and modules proposal](../../../proposals/kernel-and-modules-high-level-design.md) (§9.1, §11.3); the
  requirement BRK-10 with BRK-02, BRK-04 to BRK-08, VLT-06, VLT-14, AUD-01 and TEN-08;
  [sprint 15.1](../15.1-connections/sprint.md) (§5, §11 to §13) and [sprint 15.2](../15.2-the-brokered-call/sprint.md)
  (§5, §8, §11 to §13). "§n of 15.1" and "§n of 15.2" refer to those documents; "§n" alone refers to this one.
- Protocol: RFC 6749 (the two grants, the refresh), RFC 7636 (PKCE), RFC 9700 (security practice), RFC 9207 (`iss`),
  RFC 6750 (the bearer header), RFC 7009 (revocation, not built). The behaviour of two
  large providers was checked on their public pages on 2026-12-22 (§12).
- Risk class: **high** (the broker writes credentials itself, from several replicas; a new unauthenticated entry that
  a browser reaches; tenant secrets sent to a token address chosen by the tenant; the first event type of a second
  module)
- Decisions implemented: ADR 0020, 0038, 0055, 0062, 0063, 0070, 0072, 0081, 0082, 0088, 0098, 0099
- Decision records changed: **new ADR 0100** (credentials that renew themselves: the two grants, the consent and its
  return, renewal, the state of a connection); **amendments** of ADR 0098 (two scheme types, the discard in two
  classes), 0099 (two codes, the return of the consent under `/-/`, what a `401` of the API does), 0020 (two codes),
  0038 (the token address), 0055 and 0063 (two lines), 0062 (two instruments), 0072 (a type of a second module; the
  list of types is no longer in the database), 0081 (what the gateway role seals and writes), 0082 (L-24, fourth
  amendment), 0088 (a module's migration writes the event log and the audit log through definer functions). Texts
  in plan.md, part E.

## 1. Outcome

After this sprint a connection can hold a credential that expires, and Pandokos renews it.

- **Two more scheme types.** `oauth2_client_credentials`: the client identifier and secret are enough.
  `oauth2_authorization_code`: a person consents once at the provider and Pandokos keeps the refresh token. Both
  present `Authorization: Bearer <access token>` and nothing else (§5.1).
- **The consent.** A caller with `connection:rotate` starts it through the administration API and receives the
  address at the provider to send the person's browser to. The provider sends the browser back to one address of
  Pandokos on the data plane, `/-/oauth/callback`; Pandokos exchanges the code, seals the tokens and sends the
  browser to the return address the caller gave (§5.4, §5.5). The person needs no Pandokos account.
- **Renewal.** A call that finds the access token missing or about to expire renews it first: one renewal at a time
  for a connection, across replicas, with no database connection held while the provider is awaited. A refresh
  token the provider replaces is stored in the commit that stores the new access token (§5.6).
- **A readable state.** `status` gains `consent_required` and `renewal_failing`; calls are refused with
  `409 consent_required` or `502 renewal_failed`; the event `io.pandokos.connection.renewal_failed.v1` is written
  when the provider refuses the grant (§5.7, §5.8).
- **Never read back.** Client secret, refresh token and access token are sealed in the module's key domain; no
  operation returns them and no log, span, metric, audit row or event holds them (§5.2, §6).
- **No new process and no job.** The gateway role renews on demand and serves the return of the consent; the
  administration role starts and revokes; the worker only erases and moves.

## 2. Scope

### In scope

1. The two scheme types with their members, their validation and the discard rule in two classes (§5.1, §5.3).
2. Migration `0031_renewing_credentials.sql` in the module's directory: columns of `connection`, the tables
   `connection_grant` and `connection_consent`, their functions (§5.2).
3. Kernel migration `0032_event_types.sql`: the closed list of event types leaves the database (§5.8).
4. The package `internal/modules/credentialbroker/oauth`: the protocol, with no database (§5.6, §5.9).
5. Two operations of the administration API, the members of the representation, the CLI, the declarative member
   (§5.4, §5.7, §5.10).
6. In `call`: the renewal in the resolver, the mark of a refused token, the handler of the return (§5.5, §5.6).
7. Two configuration keys, two metrics, two log lines, one event type, three audit actions (§5.8, §5.11, §5.12).
8. The minimum of the lifecycle for the two tables (§5.10).
9. ADR 0100, the amendments, the guide and the references (plan part E).

### Not in scope

- Revocation at the provider (RFC 7009); public clients; client authentication by signed assertion or by
  certificate; the device grant, the password grant, token exchange; discovery of the provider's metadata; OpenID
  Connect (no ID token is read: Pandokos does not learn who consented).
- Extra parameters of the token request (`audience`, `resource`); a private mark for the token address distinct
  from the connection's; presentation of the token anywhere but `Authorization: Bearer`.
- A credential of the organization or of the platform shared by connections (after 1.0, epic file).
- Replaying a call the API answered `401` (§5.6); a job that renews connections nobody calls.
- The kind of the tenant export, the check of a bundle's sealed values, the oversight of an organization, the proofs
  against a real authorization server, the user documentation (15.4).

## 3. Requirements claimed

| ID | Meaning (from [the requirements](../../../../docs/requirements/README.md)) | Claimed here |
|---|---|---|
| BRK-10 | "A connection can hold a credential that expires and that Pandokos renews (OAuth 2.0: the grant in which a person of the tenant consents once, and the grant with the client's own credentials). What renewal needs … is kept under BRK-02 and never read back. Renewal is serialized per connection across replicas, and a refresh token the provider replaces is stored before the old one is discarded. A connection whose renewal fails has a state the tenant admin can read, its calls are refused with a stable code, and an event tells the tenant. The provider's authorization and token addresses are reached through the egress guard (BRK-05)" | In full, with the residual of §5.6 for a process that stops between the provider's answer and the commit, and with the reading of §12 for the authorization address |
| BRK-02, VLT-06 | Sealed in the module's domain, bound to tenant, record and key version; opened by the data plane only | For what the broker obtains (§5.2) |
| BRK-04, BRK-05, BRK-06 | Injection, the egress rules, stable codes | For the access token, the token address, two codes (§5.1, §5.6, §5.9) |
| BRK-07, AUD-01, VLT-14 | Changes audited; no secret in any output; canaries | §5.8, §5.12, T-1804 |
| BRK-08 | Managed through the administration API and the declarative kind, without secrets | §5.4, §5.10 |
| TEN-08 | Another tenant's resource answers as one that does not exist | The two operations; the return of the consent (§5.5) |

## 4. Repository layout

```text
internal/modules/credentialbroker/
  oauth/                                    NEW: authorization address, token request, answer, classes; no database
  events/                                   NEW: the schema of the module's event type
  connection/connection.go                  two scheme types, endpoint addresses, scopes, parameters, the status
  cbadmin/consent.go                        NEW: startConnectionConsent, revokeConnectionConsent
  cbadmin/connections.go, view.go           the members, the discard in two classes, the grant in the view
  call/renew.go  call/callback.go           NEW: renewal with its lease; the return of the consent
  call/resolve.go  call/handler.go          the grant in the read; two codes; the mark after a 401; the dispatch
  migrations/sql/0031_renewing_credentials.sql   NEW
  queries/sql/grants.sql                    NEW
  module.go, lifecycle.go                   Tables() has six; EventTypes(); the move knows the two tables
internal/kernel/store/migrations/sql/0032_event_types.sql   NEW (kernel)
api/openapi/admin.v1.yaml                   two operations, the scheme members, ConnectionGrant, two statuses, one type
internal/config/broker.go                   two keys under credential-broker.oauth
internal/telemetry/broker.go                M88, M89
internal/cli/connections.go                 consent, revoke-consent, the flags of the members
cmd/pandokos/serve_broker.go, modules.go    the wiring of the renewal and of the return; the redirect address
test/fakeidp/                               the refresh and client-credentials grants, with their switches
test/probe/sql/0031_probe.sql               -> 0033_probe.sql
test/isolation/spec.go, lint.go             the two tables, the definer functions; L-24 amended
docs/adr/0100-…md, docs/operations/connections.md, the references, docs/architecture/ownership.yaml
```

## 5. Architecture

### 5.1 The two scheme types

The list stays closed: five types.

| `scheme.type` | Members | The admin-written secret | What the broker obtains | Presented as |
|---|---|---|---|---|
| `oauth2_client_credentials` | `token_url`, `client_id`, `client_auth`, `scopes` | the client secret | an access token | `Authorization: Bearer <access token>` |
| `oauth2_authorization_code` | the same, and `authorization_url`, `authorization_params` | the client secret | a refresh token and an access token, by a person's consent | the same |

- **Bearer only.** RFC 6750's header is the one presentation. A `token_type` other than `bearer` (any case; a
  missing one is read as bearer) is an answer the broker cannot use. The resolver hands the handler a connection of
  type `bearer` whose secret is the access token: injection, the removal of inbound credentials and the echo filter
  of 15.2 apply unchanged.
- **`token_url`, `authorization_url`.** Canonical as the base address (§5.4 of 15.1: `https`, `http` only when the
  connection is private; no user information, query, fragment or percent-encoding; the same host rules), except
  that a trailing slash is kept (some servers require it). Fixed query parameters of an authorization address go in
  `authorization_params`.
- **`client_id`**: 1 to 512 bytes, `0x20` to `0x7E`. Not a secret: it is shown, audited and sent to the browser.
- **`client_auth`**: `basic` (default; RFC 6749 §2.3.1, identifier and secret form-encoded before the base64) or
  `post` (both in the body). Never both in one request. The secret is required: a connection of these types
  without it is `no_credential`. Public clients are not served.
- **`scopes`**: up to 64 values of 1 to 255 bytes from `0x21`, `0x23`–`0x5B`, `0x5D`–`0x7E` (RFC 6749 §3.3), no
  repetition; may be empty, and then no `scope` parameter is sent. Sent joined by one space, in the stored order.
- **`authorization_params`**: a map of up to 16 extra parameters of the authorization address
  (`access_type: offline`, `prompt: consent`, `audience`, …). Names match `^[a-z][a-z0-9_.]{0,63}$`; values are 1
  to 255 bytes `0x20`–`0x7E`. Refused names, a closed list: those Pandokos sets (`response_type`, `client_id`,
  `redirect_uri`, `scope`, `state`, `code_challenge`, `code_challenge_method`) and those that would move the answer
  or carry a secret (`response_mode`, `request`, `request_uri`, `nonce`, `client_secret`, `code`, `code_verifier`,
  `grant_type`, `refresh_token`). A free map because providers differ in exactly these names; a closed list of
  accepted names would be a list of providers.
- **The secret** (`PUT …/credential`): 1 to 8192 bytes `0x20`–`0x7E`, no space at either end.
- **Tokens the provider returns** are checked like a `bearer` secret before anything is stored (1 to 8192 bytes
  `0x20`–`0x7E`, RFC 6749 appendix A): a token with a control byte never reaches a header.
- A member that does not belong to the type is refused, as in 15.1.

### 5.2 Data model

```sql
ALTER TABLE pandokos.connection ADD COLUMN
    token_url text, authorization_url text, client_id text, client_auth text,
    scopes text[] NOT NULL DEFAULT '{}', authorization_params jsonb NOT NULL DEFAULT '{}',
    settings_version integer NOT NULL DEFAULT 1;      -- set by the database only (§5.3)

CREATE TABLE pandokos.connection_grant (              -- what the broker obtained for a connection; one row each
    tenant_id uuid NOT NULL, connection_id uuid NOT NULL,
    settings_version integer NOT NULL,                -- the settings the row was obtained for
    key_version integer,
    refresh_id uuid, refresh_sealed bytea,            -- a new record at every write
    access_id uuid,  access_sealed bytea,
    access_obtained_at timestamptz, access_expires_at timestamptz,   -- NULL: the provider gave no lifetime
    scope text NOT NULL DEFAULT '',                   -- as the provider granted it; '' when it said nothing
    consented_at timestamptz,
    failure text NOT NULL DEFAULT '', failed_at timestamptz, failures integer NOT NULL DEFAULT 0, retry_at timestamptz,
    lease_token uuid, lease_until timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now()
);  -- primary key (tenant_id, connection_id); foreign key to connection, cascading

CREATE TABLE pandokos.connection_consent (            -- a consent that was started; one row per connection
    tenant_id uuid NOT NULL, connection_id uuid NOT NULL,
    id uuid NOT NULL,                                 -- the record the sealed verifier is bound to
    settings_version integer NOT NULL,
    state_hash bytea NOT NULL,                        -- SHA-256 of the state; unique
    key_version integer NOT NULL, verifier_sealed bytea NOT NULL,
    return_url text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);  -- primary key (tenant_id, connection_id); foreign key to connection, cascading
```

Both tables are tenant-scoped with forced row-level security, `tenant_isolation` and `tenant_open`, as the tables
of 15.1. The full SQL is in plan part C1.

| Role | `connection` (new columns) | `connection_grant` | `connection_consent` |
|---|---|---|---|
| `pandokos_admin` | insert and update of the six members; never `settings_version` | select of every column **but the two sealed ones**; update of `failure`, `failed_at`, `failures`, `retry_at`; delete | select of every column **but `verifier_sealed`**; insert; delete |
| `pandokos_gateway` | select | select, insert, update, delete | none; `connection_consent_take` |
| `pandokos_worker` | as today | none (the cascade) | none (the cascade) |

- **The client secret stays where 15.1 put it** (`connection_credential`, written by the administration, unchanged).
  The same value in many connections, of one tenant or of many, is so many sealed copies, each under its tenant's
  data key; an installation-wide secret is not built (O-6).
- **The access token is stored**, sealed, not kept in memory only: one renewal then serves every replica, a provider
  sees one token request per lifetime and not one per replica, and a replaced refresh token is used once (§5.6).
  The cost is one seal per renewal and one unseal per cache miss.
- **The gateway role seals.** It is new for that role and nothing forbids it: every role holds the key-encryption
  key (ADR 0081, decision 12), VLT-06 limits who decrypts, and `vault.Sealer.Seal` reads the tenant's data key with
  the grant the role already has. The role cannot create a data key (no insert on `tenant_data_key`): it never
  needs to, because a grant exists only where a client secret was sealed first. Same key domain as the client
  secret, each value under its own record.
- **`connection_consent_take(p_state_hash bytea)`**, a definer function the gateway role may execute: deletes the
  row with that hash and returns it with whether its tenant is active. It is the one statement of the module that
  runs outside a tenant's session: the return of a consent arrives with a state and nothing else. It reaches a row
  only by the hash of 32 random bytes.
- **`connection_consent_record(…)`**, a definer function the gateway role may execute in a tenant's session: one row
  of the tenant's audit log, actor `anonymous` (§5.12). The gateway role has no insert there; the kernel's
  `record_token_auth_failure` is the precedent.
- **Notifications.** `notify_vault` on `connection_grant` after insert, delete and an update of `access_id`,
  `refresh_id` or `failure`: a renewal by one replica reaches the caches of the others (§5.8 of 15.2). Taking a
  lease notifies nothing.
- **Migration.** `0031`, `compatible-from 27`: every object it changes was created above schema 27, and a binary of
  v0.5 touches none of them. The creation of connections still waits for the completed upgrade (§5.10 of 15.1), so
  no row of the new tables exists while a process of v0.5 runs. With the kernel's `0032` the probe's migration
  becomes `0033`.

### 5.3 The settings of a connection, their version and the discard

15.1 binds a stored credential to its destination: a person who may edit a connection must not send a secret
where it was not written for. Three secrets now travel: the client secret and the refresh token go to the token
address; the access token, and every later one, goes to the base address.

| A change of | Client secret | Grant (refresh and access token) and a started consent |
|---|---|---|
| `base_url`, `private`, `scheme.type`, `header_name`, `username`, `token_url`, `client_id`, `client_auth` | discarded | discarded |
| `authorization_url`, `scopes`, `authorization_params` | kept | discarded |
| `description`, `enabled`, `access` | kept | kept |
| Writing or replacing the client secret | — | kept; the record of a failure is cleared |
| Revoking the client secret | — | discarded |

- The first row is 15.1's rule with the three members that say where the client secret goes. The base address is
  in it for the grant too: an editor who moved it would receive every access token the stored consent can mint.
- The second row holds what cannot move a secret but changes what the consent was given for. After a change of
  `scopes` a connection of type `oauth2_authorization_code` is `consent_required`: the person consents to the new
  scopes, and nothing keeps working with the old ones unseen. One of type `oauth2_client_credentials` asks for a
  new token at the next call.
- Replacing the client secret keeps the consent: a provider's rotation of a client secret does not invalidate its
  refresh tokens, and losing every consent at each rotation would make rotation something nobody does.

**How it holds across roles.** The gateway role writes grants and cannot lock a connection (it has no update on
it), so the lock of 15.1's insert trigger is not available to it. A counter is:

- `connection.settings_version` grows by one, in the trigger that guards the row, at every change of a member of
  the first two rows. No role is granted the column.
- A trigger after that update deletes the connection's rows of `connection_grant` and `connection_consent`.
- Every row of the two tables carries the version it was obtained for. The read of a call joins on equal versions;
  the statement that stores tokens writes only where the versions are equal; a row of another version (an insert
  that raced the change) holds no token, is read as absent and is deleted by the next renewal.
- For `connection_credential` the guard of 15.1 stays, extended to `token_url`, `client_id` and `client_auth`: the
  database refuses those changes while a client secret is stored, and the handler deletes it first.

### 5.4 Starting a consent

`POST /v1/tenants/{tenant}/connections/{connection}/consent` (`startConnectionConsent`, permission
`connection:rotate`: the consent writes the credential by another way). Body `{"return_url": "…"}`, optional.

1. The connection is locked. Refused with `409 invalid_state`: a type other than `oauth2_authorization_code`; no
   client secret; an installation in which the return is not served (`credential-broker.call.enabled` false, or
   `credential-broker.oauth.public_origin` empty). The message says which.
2. **State**: 32 random bytes in unpadded base64url (43 characters); the row keeps its SHA-256. **Verifier** (RFC
   7636): 32 random bytes in the same form, sealed in the module's domain under a new record. It is stored, not
   derived from the state: the state crosses the browser and the provider, the verifier must not be computable
   from what they see.
3. The row of `connection_consent` replaces the connection's earlier one (a started consent that was not finished
   is void), with the settings version, the return address and `expires_at` ten minutes ahead.
4. The answer, `200` with `Cache-Control: no-store`:
   `{"authorization_url": "<authorization_url>?response_type=code&client_id=…&redirect_uri=…&scope=…&state=…&code_challenge=…&code_challenge_method=S256&<authorization_params>", "expires_at": "…"}`.
   No idempotency key is accepted: the answer holds the state, which no record may keep.
5. Audit `connection_consent.start` (§5.12).

- **The redirect address** is `<credential-broker.oauth.public_origin>/-/oauth/callback`: one exact address for an
  installation, the one the tenant registers at the provider. PKCE with `S256` is always sent.
- **`return_url`**: where the browser goes when the consent ends. `https` (or `http` with a loopback host), at most
  2048 bytes, no user information, no fragment; a query is allowed and kept, so the caller can put there what ties
  the return to its own session. Without it the return answers a small JSON document.
- **What the address is.** A capability for one use, valid ten minutes, for one connection at one version of its
  settings: whoever opens it and consents binds their account at the provider to the connection. Pandokos cannot
  know who that is and sets no cookie: the person may have no Pandokos account, and the start is a call between
  servers. The caller gives the address to the person inside its own authenticated session and checks, at the
  return, that the browser that comes back is the one it sent (O-2). At that moment the consent is already stored: a
  caller that finds another browser revokes it (`revokeConnectionConsent`), and the guide says so.

### 5.5 The return of a consent

**Where.** `GET /-/oauth/callback` on the inference listener, served by the gateway role when
`credential-broker.call.enabled` is true. Not on the administration listener, and the reason is not reachability
(either listener may be private, and the operator publishes this one path in both cases): exchanging the code
needs the client secret in clear, and the administration role cannot read a sealed credential (D-4 of 15.1). The
data plane is the one place that opens credentials. The handler of brokered calls hands a request whose raw target
is `/-/oauth/callback` or starts with `/-/oauth/callback?` to the return's handler before step 1 of §5.2 of 15.2;
any other target under `/-/oauth` is the `404 not_found` of today.

**What it accepts.** `GET` only (`405` otherwise); a raw query of at most 4096 bytes; `state` exactly once, 43
characters of base64url; `code` at most once, 1 to 2048 bytes `0x20`–`0x7E`; `error` at most once.
`error_description`, `error_uri`, `iss` and anything else are ignored and never stored, logged or returned.
Anything outside this is `400 invalid_request` in the problem shape of 15.2, with no read of the database.

**The steps.**

| # | Step | Outcome when it stops here |
|---|---|---|
| 1 | A request ID; one of 16 places for returns in flight | `503 unavailable`, `Retry-After: 1` |
| 2 | The form of the request | `400 invalid_request` |
| 3 | `connection_consent_take(SHA-256(state))`: the row, deleted | `400 invalid_request` (`unknown_state`): no row. **Never a redirect** |
| 4 | The row: not expired; the tenant active | `expired`; `unavailable` |
| 5 | `error` present, or no `code` | `denied` for `access_denied`, else `provider_error` |
| 6 | In the tenant's session: the connection at the row's settings version, its client secret and the verifier, opened | `connection_changed`; `unavailable` |
| 7 | The token request (`grant_type=authorization_code`, the code, the redirect address, the verifier), through the transport of the connection's class, within `oauth.token_timeout`, with no database connection held | `exchange_failed` |
| 8 | In one transaction of the tenant: the tokens sealed and stored where the settings version is still the row's, replacing the grant and any lease on it; the audit row | `connection_changed`; `unavailable` |
| 9 | `connected` | |

From step 4 on the row is known and the answer goes to its return address: `303` to `return_url` with the
parameters `consent=connected` or `consent=failed&error=<outcome>` set on its query (the six outcomes of the table
are the closed list). Without a return address: `200` with `{"status": "connected"}`, or `{"status": "failed",
"error": "<outcome>"}` with the status `400` (`503` for `unavailable`). Every answer has `Cache-Control: no-store`,
`Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff` and `Content-Security-Policy: default-src 'none';
frame-ancestors 'none'`. Every step from 4 on writes the audit row of §5.12.

- **Single use.** The row is deleted by the statement that finds it. A second request with the same state, or the
  same one sent twice at once, finds nothing. A failure after step 3 costs a new start: the provider's code is
  short-lived and single-use anyway.
- **An answer without a refresh token** (a provider that gives one only when asked, or never) is `connected`: the
  access token is stored and the view says `renewable: false`. When that token expires the connection is
  `consent_required`. The guide names the parameters that large providers need for a refresh token. A second
  consent that brings none replaces the first all the same: the two may be of different accounts, and tokens of two
  accounts are never mixed. So the guide says to ask for a refresh token at every consent (`prompt=consent`).
- **A failed consent leaves the stored grant as it is**: a working connection is not broken by a person who closes
  the provider's page.
- **Not a brokered call**: no row of `connection_call`, none of the places of `call.max_concurrent`.

**Threats of this entry**, and what answers each (the tests follow the list):

| Threat | Answer |
|---|---|
| Forging a return (CSRF): binding an account of the attacker's to a tenant's connection | The state is 256 random bits, kept hashed, valid once and ten minutes. To use it an attacker needs the authorization address of that start, and a code issued for its challenge: both are the caller's to protect. **Residual:** whoever obtains that address in time decides the account (§5.4, O-2) |
| A consent address handed to another person | Same residual, stated in the guide and in ADR 0100. Pandokos binds the consent to tenant, connection and settings version, never to a person |
| Open redirect | The browser is redirected only for a state that exists, only to the address an authenticated holder of `connection:rotate` stored with it (audited by host), after a complete round at the provider. An unknown state is never redirected |
| Mix-up (RFC 9700 §4.4): a code of an honest provider sent to an attacker's token address | The code goes only to the token address of the connection the state belongs to. An attacker who starts a consent of their own and points a victim at an honest provider with a client identifier they know receives the code at their own token address, and cannot redeem it: only confidential clients are served, and the client secret is not theirs to send. `iss` is therefore not checked, and no `issuer` member exists |
| Replay of a return | Single use of the state; single use of the code at the provider |
| Reflection | Nothing of the request is in any answer; `error` is mapped to two constants |
| Flood | The form is checked before the database; one indexed delete per well-formed request; 16 at a time; a token request is made only for a state that exists |
| The return as a way to reach an address | The token address was stored by an administrator and is reached through the egress guard (§5.9) |

### 5.6 Renewal

**When.** On demand, in the resolver of a call, and nowhere else. A connection nobody calls is not renewed; no job
exists (O-7). A token is renewed when it is missing, when `now ≥ access_expires_at − margin`, or when it was
marked refused. The margin is 60 seconds, or half the token's lifetime when that is shorter. A token without a
known lifetime (`expires_in` missing) is used until the API refuses it.

**The read of a call** is one statement: the connection, its client secret and its grant at the connection's
settings version. Access, `enabled` and the client secret are checked as in 15.2; then:

| The grant | Result |
|---|---|
| A usable access token | Opened; the connection is ready |
| None usable; type `oauth2_authorization_code` and no refresh token | `ErrConsentRequired` (and, when a token just expired, the failure `expired` is recorded once, which writes the event) |
| None usable; `retry_at` in the future | `ErrRenewalFailed` with the time left |
| Otherwise | A renewal |

**One renewal at a time.**

1. In the process: one renewal per tenant and connection; the calls that arrive meanwhile wait for it and take its
   result. They hold their place of `call.max_concurrent` and no database connection.
2. Across replicas: a **lease** on the grant's row, the mechanism of the kernel's event relay. One statement in the
   tenant's session deletes a row of another settings version, then inserts the row or takes it, where
   `lease_until` is null or past: `lease_token` a new UUID, `lease_until = now() + oauth.token_timeout + 20 s`, on
   the database's clock. The transaction ends there.
3. A replica that does not get the lease reads the grant again every 250 ms until it holds a usable token (it uses
   it), the lease is free (it tries to take it) or `oauth.token_timeout + 5 s` passed (`ErrRenewalFailed`, one
   second).
4. The holder opens the client secret and the refresh token and sends **one** token request
   (`grant_type=refresh_token` with the refresh token and no `scope`, or `grant_type=client_credentials` with the
   scopes), bounded by `oauth.token_timeout` for the whole exchange. No database connection is held.
5. **Settle**, one transaction: the new access token sealed and, when the answer has a refresh token, that one
   sealed too, each under a new record; then one update where `lease_token` is still the holder's and the settings
   version still the connection's, which sets both, the expiry, the scope, clears the failure and the lease. The
   replaced refresh token ceases to exist in the statement that stores its successor. An answer without a refresh
   token keeps the stored one.
6. A settle that fails is tried again, three times within two seconds, with the tokens in memory. An update that
   changes no row (the lease was taken over, the settings changed, the grant was revoked) discards the result.

**Failures.** The token endpoint's answer is classed (closed list; `error_description` is never read):

| Class | When | Effect |
|---|---|---|
| `invalid_grant` | `400` or `401` with `error: invalid_grant` | For a refresh: the refresh token and the access token are **deleted**; the connection is `consent_required`. For client credentials: as `refused` |
| `invalid_client` | `401`, or `error` `invalid_client` or `unauthorized_client` | Kept; tried again after the backoff |
| `refused` | Any other `4xx` but `429`; a `200` with `error` and no token | The same |
| `status` | `429`, `5xx`, `3xx` (no redirect is followed), any other status | The same |
| `unreachable` | No connection, TLS failure, timeout | The same |
| `answer` | A body over 64 KiB, not a JSON object, no `access_token`, a token that breaks §5.1, a `token_type` that is not bearer | The same |
| `egress` | The egress guard refused the address | The same |

The failure is recorded on the row by the holder of the lease (`failure`, `failed_at`, `failures`, `retry_at`) and
the lease is released. `retry_at` is `now() + min(5 s × 2^(failures−1), 5 min)`: until then no replica sends a
request for that connection and its calls are refused at once. A success clears the record. So a provider that is
down costs one request per connection per backoff step, and a refused client heals by itself within five minutes
of being repaired at the provider; writing the client secret again clears the record at once. The first three
classes write the event (§5.8); the others, which pass by themselves, do not.

**The process stops between the provider's answer and the commit.** There is no transaction with the provider.
What limits the damage: the window is one seal and one update; the settle is retried; the lease outlives the
longest request by twenty seconds, so no second replica asks while the first may still settle. **Residual, stated
in ADR 0100:** if the process dies in that window, or stops for longer than the lease, and the provider replaces
refresh tokens on use without grace, the stored refresh token is the old one and the next renewal is
`invalid_grant`: a person consents again.

**A `401` of the external API.** Bodies are streamed and nothing is sent twice (§5.7 of 15.2), so the call is not
replayed. The answer is returned as it is, as any answer of the API. Then, when the connection's token is
renewable (client credentials, or a refresh token is stored) and was obtained at least 60 seconds ago, the broker
marks it refused (`access_expires_at = now()`, where `access_id` is still the one that was used): the next call
renews first. The 60 seconds stop an API that answers `401` for another reason from causing a token request per
call. Any `401` counts, with or without `WWW-Authenticate: Bearer error="invalid_token"`: large APIs do not send
it reliably. A token that is not renewable is never marked: its `401` reaches the caller and nothing changes. The
guide says a client may send its call again once after a `401`.

**Attribution.** A renewal uses the client secret and the refresh token before the row of `connection_call` of the
call that asked for it is written (step 6 before step 7 of §5.2 of 15.2), and a call refused there has no row. The
record of 15.2 is of calls to the API; a token request is counted by M88, has its log line by request ID and is
seen by the tenant as `renewed_at`.

### 5.7 States, codes and the view

`status`, computed, in this order: `disabled`; `no_credential` (no admin-written secret); `consent_required` (type
`oauth2_authorization_code`, no refresh token and no usable access token); `renewal_failing` (the grant records a
failure other than `invalid_grant` and `expired`); `ready`. A connection of type `oauth2_client_credentials` that
was never called is `ready`: its first call obtains the token.

| `status` | What a person does |
|---|---|
| `consent_required` | Starts a consent: none was ever given, or the provider refused or ended the one that was |
| `renewal_failing` | Reads `grant.failure.class`: `invalid_client` and `refused` are for the provider's console or the client secret; the other classes pass, or name an address the installation does not reach |

The representation gains, when a row of `connection_grant` exists at the current settings:

```json
"grant": { "consented_at": "…", "scopes": ["…"], "renewable": true, "renewed_at": "…",
           "access_token_expires_at": "…", "failure": {"class": "invalid_client", "at": "…", "retry_at": "…"} }
```

`scopes` is what the provider said it granted (empty when it said nothing: then as asked). Every member but
`renewable` is absent when unknown. Readable with `connection:read`, as the rest.

Codes of a brokered call, added to §5.6 of 15.2 (M85 has sixteen):

| Code | Status | When |
|---|---|---|
| `consent_required` | 409 | The connection needs a consent |
| `renewal_failed` | 502 | The token could not be renewed: the provider refused, failed, or was not reached; `Retry-After` has the seconds to the next attempt (1 to 300) |

Both answer in step 6, before the record of the call; nothing is forwarded. An account the connection does not
admit still gets `404 connection_not_found`: access is checked first.

### 5.8 The event

`io.pandokos.connection.renewal_failed.v1`, the first type of the module, in the tenant's log, delivered and
exported as every type of a tenant (ADR 0070 to 0072). Subject: the connection's ID. Data:

```json
{ "connection_id": "…", "connection_name": "…", "grant": "authorization_code",
  "reason": "invalid_grant", "consent_required": true, "failed_at": "…" }
```

`reason` is `invalid_grant`, `invalid_client`, `refused` or `expired`; `consent_required` is true for the first
and the last on a connection of type `oauth2_authorization_code`. No address, no scope, no secret.

- **Written by the database**, as every event (T-R81): a definer trigger on `connection_grant`, after an update in
  which `failure` becomes one of the four values and differs from what it was. One event per passage; the retries of
  a refused client write none; a success clears `failure`, so the next refusal writes again.
- **What the module's first type found in the kernel.** The types a destination may name are a closed list in
  three places: the modules' declarations, which the handler validates against (`checkEventTypes`); the enumeration
  `EventType` of the API document; and a check of `event_destination` in migration 0017 that names the three types
  of `llm-gateway`. The third would refuse the new type. **Kernel migration `0032_event_types.sql`** replaces that
  check by its form (at most 16 names, each of the shape of an event type): the list is the modules' data and the
  handler's validation, and a later module's type needs no kernel migration. It rolls: a binary of v0.5 writes
  only the three names it knows, which pass. L-24 gains its fourth amendment, for this one constraint by name. The
  enumeration of the API document gains the value (a list of the document, held equal to the declarations by a
  repository test).
- An organization's log does not get the event: its types are facts about the organization (ADR 0094). A back
  office of many tenants registers a destination in each, by the declarative document, or reads `status` (O-10).

### 5.9 The token address and the egress

- **Reached through the egress guard**, by the transport of the connection's class (§5.7 of 15.2): public
  addresses for a connection that is not private, the operator's proxy included; the listed networks for a private
  one. One mark for the base address and the token address (O-9). The check is on the address dialled.
- **The authorization address is never dialled by Pandokos**: the person's browser goes there. Its form is checked
  and nothing else.
- **A hostile or broken token endpoint** (the tenant chose it): no redirect is followed; the whole exchange ends at
  `oauth.token_timeout`; at most 64 KiB of the answer is read; the transport does not decompress and the request
  says `Accept-Encoding: identity`; the answer must be one JSON object; `expires_in` is a number or a string of
  digits, read as seconds, bounded to one year, and anything else is "no lifetime"; the tokens are checked byte
  by byte (§5.1); the `error` member is compared with three known words and otherwise ignored; nothing of the body
  is logged, stored or returned.
- **Pools** are the transports' of 15.2, shared with calls. Token requests are not counted by
  `call.max_concurrent` beyond the call that waits for them.
- **Behind the operator's proxy** the requirement of D-16 of 15.2 covers the token address too.

### 5.10 Declarative member, CLI, lifecycle

- **Declarative.** An entry of `connections` takes the new members of `scheme`; no secret has a place in it. The
  export lists, per connection, `connection <name>: credential` and `connection <name>: consent` as left out. A plan
  never proposes an update that would discard a client secret or a grant: it is a conflict line and makes no call.
- **CLI.** `pandokos connection consent <name> [--return-url]` prints the authorization address and its expiry;
  `pandokos connection revoke-consent <name>`; `create` and `update` take the members.
- **Deletion.** The two tables go with their connection by the cascade; the eraser of 15.1 is unchanged.
- **Move.** `connection_grant` is a record, order 67: the tenant is suspended from before the export until after
  the import (ADR 0085), so no renewal changes it meanwhile, and the sealed tokens open at the destination because
  the data key travels. `connection_consent` is excluded and deleted at release: ten minutes of state of a cell.
  **After a move the consent is valid** (a refresh token is bound to the client, not to the redirect address) **and
  the redirect address is the destination cell's**: it is registered at the provider before the next consent
  there. The move guide says so.
- **15.4** keeps: the export kind with the grant's metadata, the check of a bundle's sealed values (grants
  included), the proofs against a real authorization server, the oversight of an organization.

### 5.11 Configuration, log, traces, metrics

| Key | Variable | Type | Default | Bounds |
|---|---|---|---|---|
| `credential-broker.oauth.public_origin` | `PANDOKOS_CREDENTIAL_BROKER_OAUTH_PUBLIC_ORIGIN` | URL | empty | `https://host[:port]`, or `http://` with a loopback host; the rule of `auth.public_origin` |
| `credential-broker.oauth.token_timeout` | `…_OAUTH_TOKEN_TIMEOUT` | duration | `10s` | 1 s to 60 s |

Both of scope installation, read by `serve`. No default for the origin and no fallback to `auth.public_origin`:
the address is registered at providers, and an origin that changes by itself breaks every later consent. Fixed, not
keys: the margin (60 s), the life of a started consent (10 min), the backoff (5 s to 5 min), the returns in
flight (16), the age before a `401` marks a token (60 s).

Nothing below names a tenant, an account, a connection, a host, a path, a scope or a client identifier (ADR 0055).

- **`token request`** (info; warning when the class is not `ok`): `request_id`, `trace_id`, `grant`
  (`authorization_code`, `refresh_token`, `client_credentials`), `outcome` (`ok` or a class of §5.6), `status`,
  `duration_ms`, `rotated`, `settled`. **`consent returned`** (info): `request_id`, `outcome` (the six of §5.5,
  `connected`, `unknown_state`, `invalid_request`, `busy`), `duration_ms`. `brokered call` gains no key: its
  `error_code` has the two codes. `egress blocked` is the guard's.
- **Spans.** A token request is a client span named `POST` with `http.request.method` only, child of the span of
  the call or of the return. The return has a server span named `GET /-/oauth/callback` with the constant path;
  the query is never an attribute.

| ID | Instrument | Type, unit | Attributes (closed values) |
|---|---|---|---|
| M88 | `pandokos.broker.token.duration` | histogram, `s` | `pandokos.broker.grant` (3), `pandokos.broker.token.outcome` (`ok` and the seven classes) |
| M89 | `pandokos.broker.consents` | counter, `{consent}` | `pandokos.broker.consent.outcome` (the ten of the line) |

### 5.12 Audit

One row of the tenant's log each; resource type `connection`, resource the connection's ID.

| Action | Written by | Detail |
|---|---|---|
| `connection_consent.start` | The administration, in the transaction | name, `return_host` (the host only), `expires_at` |
| `connection_consent.complete` | The gateway role through `connection_consent_record`, actor `anonymous`, outcome `success` or `failure` | name, `outcome` (§5.5), `renewable` and the granted scopes on success |
| `connection_consent.revoke` | The administration | name, `consented_at` |

`connection.update`, `connection_credential.write` and `.revoke` gain `grant_discarded` when true; the scheme in a
detail has the new members (none is a secret). A renewal is not audited: it is not a change somebody made, and one
row an hour per connection would be traffic. What the provider did to a grant is the event of §5.8.

## 6. Isolation, permissions, security

- Two tables in the isolation harness with their fixtures and the matrix of §5.2; the new definer functions in
  the list of the schema lint (L-22).
- **Permissions: none is new.** `connection:rotate` starts a consent, `connection:delete` revokes one,
  `connection:read` reads the state. Starting a consent lets its holder bind an account at the provider, which is
  what writing a bearer token already lets them do.
- The administration role cannot read the sealed tokens or the sealed verifier; the gateway role cannot read a
  started consent but by the hash of its state.
- Where secrets exist in clear: the request body of `PUT …/credential` (15.1); the state, once, in the answer of
  the start; in the gateway role, the client secret, the refresh token and the verifier for the time of one token
  request, and the access token in the resolver's cache. Each is a `secret.Secret` up to the function that writes
  the token request or the header.
- The threat lists the tests follow: §5.5 (the return), §5.9 (the token address), §5.3 (a redirected secret), §5.6
  (a lost refresh token).
- **Canaries** (T-1804): client secret, refresh token before and after a replacement, access token, code, state,
  verifier, and a provider's hostile `error_description`.

## 7. Test infrastructure and CI

- **`test/fakeidp` fits and is extended**, with no change of what its existing tests see: the grants
  `refresh_token` and `client_credentials` at `/token`; switches for replacing the refresh token on use, revoking a
  grant, the lifetime (a number, a string, absent), the granted scope, an answer without a refresh token, and the
  existing ones (status, body, delay, redirect). It serves TLS under its own authority on loopback: connections of
  the tests are private with `127.0.0.0/8` listed and `upstream.tls.ca_file` set, as in 15.2.
- The resolver's tests take a clock and the fake provider; the return's tests drive the provider's `Authorize` as
  the browser. `test/instance` runs both grants through the real listeners.
- No new CI job, container or dependency. `make test-upgrade` runs v0.5.0 on schema 32.

## 8. Decisions

| # | Decision |
|---|---|
| D-1 | Two scheme types, `oauth2_client_credentials` and `oauth2_authorization_code`; the list of five stays closed |
| D-2 | The access token is presented as `Authorization: Bearer` only; the resolver hands it to the handler as a `bearer` credential |
| D-3 | Members: `token_url`, `client_id`, `client_auth` (`basic`, `post`), `scopes`; and `authorization_url`, `authorization_params` for the consent. Confidential clients only |
| D-4 | `authorization_params` is a free map with a closed list of refused names; the token request takes no extra parameter |
| D-5 | The endpoint addresses follow the base address's rules and keep a trailing slash; the token address is dialled through the transport of the connection's class; the authorization address is never dialled |
| D-6 | The client secret is the admin-written credential of 15.1; one sealed copy per connection; no installation-wide secret |
| D-7 | `connection_grant` holds what the broker obtained, one row per connection; `connection_consent` holds a started consent, one row per connection |
| D-8 | The access token is stored sealed; the gateway role seals, in the domain of the client secret |
| D-9 | The discard has two classes (§5.3): what can move a secret discards everything; `authorization_url`, `scopes` and `authorization_params` discard the grant and keep the client secret; replacing the client secret keeps the grant |
| D-10 | `connection.settings_version`, set by the database, binds grants and started consents to the settings they were obtained for |
| D-11 | A consent is started by `startConnectionConsent` with `connection:rotate`; it returns the authorization address; no idempotency key |
| D-12 | The state is 32 random bytes kept as a hash; the verifier is random, sealed, never derived from the state; PKCE `S256` always |
| D-13 | A started consent lives ten minutes, is used once and is replaced by the next start |
| D-14 | Pandokos binds a consent to tenant, connection and settings version and to no person; no cookie. The caller binds the browser |
| D-15 | The return is `GET /-/oauth/callback` on the inference listener, by the gateway role, because the exchange opens the client secret |
| D-16 | The redirect address is `credential-broker.oauth.public_origin` + `/-/oauth/callback`; no default, no fallback |
| D-17 | `return_url` is optional, per start, `https`, stored with the consent; the browser is redirected only for a known state; without it the answer is JSON |
| D-18 | `iss` is not checked and no issuer is configured: a code never leaves for another token address than its connection's, and no public client is served |
| D-19 | An answer without a refresh token is a consent that worked; the view says `renewable: false` |
| D-20 | Renewal is on demand in the resolver, at a margin of 60 s or half the lifetime; no job |
| D-21 | One renewal at a time: in the process by sharing, across replicas by a lease on the grant's row; no database connection while the provider is awaited |
| D-22 | The settle stores the access token and a replaced refresh token in one update, fenced by the lease token and the settings version; it is retried; the residual of a process that dies in between is stated |
| D-23 | Failures have seven classes; `invalid_grant` on a refresh deletes the tokens; every other class is tried again after a backoff of 5 s to 5 min recorded on the row |
| D-24 | A `401` of the API is returned unchanged and marks a renewable token of at least 60 s as refused; nothing is replayed |
| D-25 | `expires_in` missing or unreadable means no known lifetime: the token is used until the API refuses it |
| D-26 | `status` gains `consent_required` and `renewal_failing`; a call gains `409 consent_required` and `502 renewal_failed` with `Retry-After` |
| D-27 | One event type, `io.pandokos.connection.renewal_failed.v1`, written by a trigger on a refusal of the grant; none for failures that pass |
| D-28 | Kernel migration 0032 replaces the list of event types in `event_destination` by a check of form; L-24 is amended for that constraint |
| D-29 | Three audit actions; the completion is written by the gateway role through a definer function, actor `anonymous`; renewals are not audited |
| D-30 | No revocation at the provider |
| D-31 | No new permission |
| D-32 | The cache of 15.2 holds the access token until the earlier of `cache.credential_ttl` and the renewal time; changes of a grant notify `vault:<tenant>` |
| D-33 | Migration 0031 in the module's directory and 0032 in the kernel's, both `compatible-from 27`; the probe's becomes 0033 |
| D-34 | `connection_grant` moves as a record, `connection_consent` stays with the cell; both are erased by the cascade |
| D-35 | Two configuration keys; two instruments, M88 and M89; two log lines |

## 9. Tests

IDs continue after T-1749 and T-R164. "unit" needs nothing; "idp" = the fake provider, no database; "db" =
PostgreSQL (with the fake provider where a token is asked); "api" = administration API with database; "pipe" = the
handler with fakes; "inst" = a whole instance.

### New tests

| ID | Kind | What it proves |
|---|---|---|
| T-1750 | unit | Scheme types: the closed list of five; for each new type the required members, the refused ones, the default of `client_auth`; `client_id` bounds; a member of another type is refused |
| T-1751 | unit | Endpoint addresses: accepted forms and their canonical form (a trailing slash kept), each refusal (query, fragment, user information, encoding, `http` without the mark, a host a resolver reads as an address); `CheckAddress` on the token address, not on the authorization address; no error quotes the input |
| T-1752 | unit | `scopes` (bytes, count, length, repetition, empty) and `authorization_params` (name pattern, every refused name in any case, value bytes, more than 16) |
| T-1753 | unit | The client secret of the new types and a token of the provider: length, bytes outside `0x20`–`0x7E`, CR and LF, spaces at the ends; no message holds the value |
| T-1754 | unit | `StatusOf`: the table of §5.7 in its order, for each type; a token that expired, one without lifetime, each failure class |
| T-1755 | unit | The discard: for each member, alone and combined, the class of §5.3; another spelling of the same value is no change; `Scheme.Equal` |
| T-1756 | unit | Fuzz targets `FuzzEndpointURL` (an accepted input is a fixed point without query or user information) and `FuzzTokenAnswer` (never panics; an accepted answer has tokens that pass §5.1 and a lifetime within the bound); seeds run as tests |
| T-1757 | unit | The authorization address: each parameter once, the redirect address exact, `scope` absent for none, the challenge is `S256` of the verifier, the extra parameters appended, a parameter already in the stored address is not possible; state and verifier are 43 characters and differ at every call |
| T-1758 | idp | The token request of each grant: the form members exactly, `Content-Type`, `Accept`, `Accept-Encoding: identity`; `basic` with identifier and secret form-encoded, `post` in the body, never both; no `scope` on a refresh; no redirect followed |
| T-1759 | unit | The answer: `expires_in` as a number, a string of digits, absent, negative, a fraction, beyond a year; `token_type` in any case, absent, another; `scope`; with and without a refresh token; a token with a control byte or too long; a body over the limit, not JSON, an array; a `200` with `error`; a compressed body |
| T-1760 | idp | Classes: the table of §5.6 status by status and `error` by `error`, a timeout, a refused connection, an untrusted certificate, a refusal of the guard; `error_description` and `error_uri` are in no error text (canary) |
| T-1761 | db | Migration 0031: the columns, each constraint (members per type, addresses, `client_auth`, scopes, parameters), `compatible-from 27`, L-24 and the schema lint without a finding, `migrations.sum` current |
| T-1762 | db | `settings_version`: grows for each member of the first two rows of §5.3 and for nothing else; no role can set it; the change deletes the grant and the started consent; the guard refuses each member of the first row while a client secret is stored and allows the second row |
| T-1763 | db | The two tables: isolation for each role (the harness); the matrix of §5.2 with the column privileges; the constraints; `tenant_open`; the cascade from the connection |
| T-1764 | db | `connection_consent_take`: returns the row once and deletes it; nothing for another hash; says expired and tenant not active; runs without a tenant's session; only the gateway role executes it; L-22 holds |
| T-1765 | db | `connection_consent_record`: one audit row of the session's tenant with the actor `anonymous`; refuses malformed arguments and a connection that is not the tenant's; the chain of the log verifies |
| T-1766 | db | The event trigger: each of the four reasons writes one event whose document validates against the schema; the same reason again writes none; the passing classes write none; after a success the next refusal writes again; no address or scope in the data |
| T-1767 | db | Kernel migration 0032: a destination may name the new type and the three old ones; a malformed name, a null, seventeen names are refused; `compatible-from 27`; L-24 as amended has no finding, and refuses the same replacement of another constraint, in two statements, or without the bound of sixteen |
| T-1768 | api | Create, get and update of both types: canonical members, defaults, `status` (`no_credential`; with the secret `consent_required` or `ready`); every refusal of §5.1 is `400` with its field and writes nothing |
| T-1769 | api | The discard through the API: each member of the first row removes client secret, grant and started consent and says both in answer and audit; each of the second row removes the grant and the started consent only; `description`, `enabled`, `access` remove nothing |
| T-1770 | api | Writing the client secret keeps the grant and clears a recorded failure; revoking it removes the grant; `revokeConnectionConsent` removes grant and started consent, is `409 invalid_state` when there is neither, and is audited |
| T-1771 | api | `startConnectionConsent`: the members of the address (parsed), `expires_at`, `no-store`; the row holds the hash of the state and a sealed verifier that opens to one whose challenge is in the address; a second start voids the first; the refusals of §5.4 step 1 and of `return_url`, each with nothing written |
| T-1772 | api | The two operations in the role matrix, with a key limited by scopes, across tenants (the `404` of a missing connection), for a suspended tenant and one being deleted; organization and platform keys reach neither |
| T-1773 | api | The view: `grant` after a consent, a renewal, each failure class, without a refresh token; absent for the static types and after a discard; the `status` filter of the list for the five values; no sealed column is reachable by the admin role |
| T-1774 | api | Audit: the rows of §5.12 written by the administration, with the host of the return address only; reads and refusals write none |
| T-1775 | api | Declarative: a document with both types validates, plans and applies; the export has the members and both left-out lines; an update that would discard a client secret or a grant is a conflict and makes no call |
| T-1776 | unit | CLI: `consent` prints address and expiry, `revoke-consent`, the flags of the members; every operation has a command |
| T-1777 | db | Client credentials: the first `Resolve` makes one token request, stores the token sealed and returns a `bearer` connection with it; the second makes none; another resolver on the same database makes none |
| T-1778 | db | When: with a clock, no renewal before the margin and one at it; half the lifetime for a short token; a token without lifetime is not renewed by time |
| T-1779 | db | Refresh: the request carries the stored refresh token; a replaced one is stored under a new record in the same update as the access token and the old record opens nothing; without one in the answer the stored one stays |
| T-1780 | db | One at a time: fifty concurrent `Resolve` in one resolver make one request; two resolvers racing make one, and the second uses what the first stored; with a pool of one connection and a slow provider, other statements run meanwhile |
| T-1781 | db | The lease: a holder that never settles is replaced after `lease_until`; its late settle changes no row and its tokens are discarded; a failed settle is tried again and succeeds |
| T-1782 | db | The residual, as stated: a result that is never settled leaves the old refresh token; with a provider that replaces without grace the next renewal is `invalid_grant` and the connection `consent_required` |
| T-1783 | db | Failures: `invalid_grant` on a refresh deletes both tokens and gives `ErrConsentRequired`; the other classes keep them, give `ErrRenewalFailed` with the time left and follow the backoff to its cap; within it no request is sent by any resolver; a success clears the record |
| T-1784 | db | The fence: settings changed while a token request is in flight: nothing is stored, the row of the old version is read as absent and removed by the next renewal, and no token obtained for the old settings is ever returned |
| T-1785 | db | The mark: `Refused` on a renewable token of 60 s or more makes the next `Resolve` renew; a younger one, one that is not renewable and one already replaced are left alone |
| T-1786 | db | The cache: an entry ends at the earlier of the lifetime and the renewal time; a renewal, a failure and a revocation through one instance reach another within two seconds; taking a lease sends no notification |
| T-1787 | db | A grant without a refresh token whose access token expired: `ErrConsentRequired`, and the failure `expired` recorded once |
| T-1788 | db | The gateway role seals: what it stored opens with the module's unsealer under its record and no other; without a data key it stores nothing and answers unavailable |
| T-1789 | pipe | A call through each new type: the API receives `Authorization: Bearer <access token>` and never the caller's; an echo of the token in a header is removed; `409 consent_required` and `502 renewal_failed` with `Retry-After`, in the problem shape, in their place in the order of steps, with no record and nothing forwarded |
| T-1790 | pipe | A `401` of the API reaches the caller unchanged (status, `WWW-Authenticate`, body, no `X-Pandokos-Error`) and `Refused` is called once with the grant that was used; no other status calls it; a streamed body is not affected |
| T-1791 | pipe | Waiting: calls that arrive during a slow renewal are all served after it with one request; when it fails all get `502`; a caller that leaves while waiting frees its place |
| T-1792 | pipe | The dispatch: `/-/oauth/callback` with and without a query reaches the return without a Pandokos credential; `/-/oauth/x`, `/-/oauth/callback/x` and an encoded spelling are `404 not_found`; another method is `405`; without a return handler it is `404`; brokered calls are unchanged |
| T-1793 | db | A consent end to end with the fake provider as the browser: the token request has the code, the redirect address, the verifier of the challenge and the client's authentication; the grant holds both tokens sealed, the scope and `consented_at`; `303` to the return address with `consent=connected` and its own query kept; without a return address `200` and the JSON; the audit row; `status: ready` |
| T-1794 | db | Binding: the same return twice, and twice at once, stores once; a state of a start that was replaced is unknown; an expired one answers `expired`; settings changed since the start answer `connection_changed`; a deleted connection is an unknown state; a suspended tenant answers `unavailable`; two tenants with connections of one name never cross |
| T-1795 | db | The provider's side: `error=access_denied` is `denied` and no token request is made; another `error`, and no `code`, are `provider_error`; a refused, unreachable or unusable exchange is `exchange_failed`; a grant that was stored before is untouched by each; each writes its audit row with outcome `failure` |
| T-1796 | pipe | The form: a query over the limit, `state` or `code` repeated, a state of another length or alphabet, a code with a control byte: `400` with no statement run; an unknown state is `400` and never a redirect; the four headers on every answer; nothing of `state`, `code`, `error` or `error_description` is in any answer; `iss` changes nothing |
| T-1797 | pipe | The cap: with sixteen returns held by a slow provider the next is `503` at once; no place of `call.max_concurrent` is taken; the goroutines return |
| T-1798 | db | An exchange that returns no refresh token: `connected`, `renewable: false`, and `consent_required` once the access token expired |
| T-1799 | db | A new consent replaces a working grant; a renewal in flight at that moment discards its result |
| T-1800 | pipe | The token address: a connection that is not private and resolves to loopback fails with class `egress`, nothing dialled, `egress blocked` logged; a private one inside the list passes; with a proxy configured a public one leaves through `CONNECT`; a redirect is not followed; a slow body ends at the timeout; a body without end is read to the limit and cut |
| T-1801 | inst | Both grants on the composition: the connection, the secret, the consent through the real listeners, a call that arrives with the token; a short lifetime renewed without the caller noticing; a grant revoked at the provider: `409 consent_required`, `status`, and the event exported and delivered to a destination that names its type |
| T-1802 | inst | Two instances on one database under concurrent calls with a provider that replaces refresh tokens: one request per lifetime, no `invalid_grant`, both use the new token |
| T-1803 | inst | The switches: with `call.enabled` false the return is the gateway's `404` and the start `409`; with the origin empty the start is `409`; a process without the gateway role serves no return |
| T-1804 | inst | **Canary.** Client secret, refresh token (before and after a replacement), access token, code, state, verifier and a hostile `error_description`, through successes and every failure of §5.5 and §5.6: in no answer of either listener (but the state in the address of the start, asserted as the one place), log line, span, metric text, audit row, event, idempotency record, or text of any table but the sealed columns (`apitest.Snapshot`) |
| T-1805 | pipe | No tenant data in operational telemetry: with distinctive tenant, connection, client identifier, scopes, hosts and return address, none is in the log, the spans or the metrics; the keys of the two lines are the lists of §5.11 |
| T-1806 | unit | Metrics: names, units and attributes of M88 and M89, every value from the closed lists; M85 has sixteen codes |
| T-1807 | unit | Configuration: the two keys, their variables, defaults, bounds and scope; the rule of the origin; the redirect address is empty unless `call.enabled` and the origin are set |
| T-1808 | db | Lifecycle: the deleter leaves nothing of a tenant in the two tables; T-1593 holds with six tables; the move carries `connection_grant` unchanged, order 67, and its tokens open at the destination; `connection_consent` is not in the bundle and is gone at release |
| T-1809 | upgrade | The previous release on schema 32: its gateway and administration work; it lists a destination that names the new type and delivers the other types to it |
| T-1810 | unit | The event type: the module declares one; its schema names it and is valid; `module.Check` passes; the enumeration of the API document has it |
| T-1811 | db | Load: two thousand calls over twenty connections whose tokens last one second, sixty-four at a time, two resolvers: the number of token requests is within the lifetimes elapsed, no goroutine is left; clean under the race detector |

| ID | Kind | What it proves |
|---|---|---|
| T-R165 | repo | Under the module, `Reveal` is called by `connection.CheckSecret`, the injecting function of `call` and the two functions of `oauth` that write a token request and a challenge; `vault.NewUnsealer` is named by `call` only, `vault.NewSealer` by the module's `Register` and by `call`; `oauth` imports neither the store nor the vault |
| T-R166 | repo | The lists in the code are those of ADR 0100 and of the guide, name for name: the scheme types, the refused parameter names, the failure classes, the outcomes of a return, the statuses, the two codes |
| T-R167 | repo | The ownership map has the packages `oauth` and `events` and six tables; the module's statements name its tables and `tenant` only; its definer functions are in the lint's list; no file under `internal/kernel` names the module, and migration 0032 names no event type |
| T-R168 | repo | The record: ADR 0100 exists, is in the index and names BRK-10 and D-9, D-14, D-15, D-22, D-24, D-28; the amended ADRs name it; the references have M88, M89, the two lines, the two keys, the event type, the three audit actions; the guide has the consent and the states; the epic file is corrected (§12) |

### Changed tests of earlier sprints

| Test | Change |
|---|---|
| T-1648, T-1650 | The list of types has five; `Status` is `StatusOf` |
| T-1654, T-R152, T-R153, T-R163 | The module declares six tables, three query files, one event type, two more packages |
| T-1655, T-R154, the tests of merged migrations | The list ends at 32 (the kernel's), the probe at 33 |
| T-1656, T-1657 | The spec has the two tables, the new columns and the new definer functions |
| T-1660, T-1669, T-1700 | The guard and the discard cover `token_url`, `client_id`, `client_auth`; T-1700 holds with the replaced functions |
| T-1684, T-1685 | The eraser and the move with six tables |
| T-R156, T-R161 | T-R165 is this test, extended |
| T-1746, T-R162, T-R164 | Sixteen codes |
| The tests that list event types (`test/repo/events_test.go`), log lines, instruments, configuration keys, problem codes, operations, statuses | Extended by the new entries, never loosened |
| The tests of L-24 (`test/isolation/lint_rolling_test.go`) | Gain the cases of the fourth amendment |

### Requirement coverage

| Requirement | Tests |
|---|---|
| BRK-10: the two grants | T-1750 to T-1760, T-1768, T-1777, T-1793, T-1801 |
| BRK-10: kept under BRK-02, never read back | T-1763, T-1773, T-1779, T-1788, T-1804 |
| BRK-10: serialized across replicas; the replaced refresh token | T-1779 to T-1782, T-1784, T-1799, T-1802, T-1811 |
| BRK-10: a readable state, a stable code, an event | T-1754, T-1766, T-1773, T-1783, T-1787, T-1789, T-1801 |
| BRK-10, BRK-05: the addresses and the egress guard | T-1751, T-1800 |
| The return (not a requirement by itself) | T-1764, T-1771, T-1792 to T-1798, T-1803 |
| BRK-07, AUD-01, VLT-14 | T-1765, T-1774, T-1804, T-1805 |
| BRK-08, TEN-08 | T-1768 to T-1776 |
| Lifecycle invariants | T-1762, T-1808 |

## 10. Definition of done for this sprint

- Every test of §9 passes; `make check generate-check secrets` pass; `make test-upgrade` passes from v0.5.0; the
  CI-only suites are green on the pull request.
- The two tables are in the isolation harness; the two operations are in the cross-tenant test and the role
  matrix; the canary T-1804 and the fuzz seeds pass.
- `llm-gateway` has no changed non-test file; no released migration changed; the kernel changed in migration 0032
  and in nothing that names the module.
- ADR 0100 and the amendments are merged with status `proposed`; the guide, the references and the ownership map
  are current; the OpenAPI document and the generated code agree; the epic file is corrected (§12).
- §13 "As built" is written at closing.

## 11. Consequences for later sprints

- **15.4 (lifecycle and proof).** Gains: the grant's metadata in the export kind of a connection; the check of a
  bundle's sealed values covers `connection_grant`; the proofs against a real authorization server for both grants
  (renewal, a replaced refresh token, a revoked consent), which this sprint does with the fake one; the user
  documentation of the consent, with the parameters large providers need; whether an organization or the platform
  may read the state of a tenant's connection and start a consent in it (ranks from 1180, as planned).
- **Epic 10.** The threat model gains the return of the consent (§5.5) and the token address (§5.9); the two fuzz
  targets join the continuous fuzzing; the residuals of §5.4 (who opens the address) and §5.6 (a process that dies
  between answer and commit). Issue 189 gains: a module's migration writes the kernel's `audit_event` and
  `outbox_event` through definer functions of its own, where a kernel function taking the row would keep the
  shapes in one place.
- **Epic 16 and later modules.** An event type is a schema file and a trigger in the module's migration; no kernel
  migration, since 0032. A module that must audit from the gateway role follows `connection_consent_record`.
- **After 1.0, only on a need:** extra parameters of the token request; a mark for the token address; revocation at
  the provider; a job that renews unused connections; a secret of the organization shared by connections.

## 12. Risks and open points

### What was verified while designing

- The administration role cannot read `connection_credential.sealed` (migration 0028), and nothing of the
  administration holds an unsealer: the exchange of a code cannot run there without undoing D-4 of 15.1.
- The gateway role reads `tenant_data_key` and cannot insert it (migration 0003); `vault.Sealer.Seal` inserts only
  when the key is missing (`sealer.go`), and provisioning and the first client secret create it.
- No role may insert into `outbox_event`: events are written by definer triggers (migration 0017, T-R81). The
  gateway role cannot insert into `audit_event`; `record_token_auth_failure` (migration 0022) is how it audits.
- `event_destination_event_types_valid` (migration 0017) lists the three types of `llm-gateway`; `checkEventTypes`
  validates against the modules' declarations; `EventType` in the API document is an enumeration that a repository
  test compares with a literal list.
- L-24 treats what migrations above `compatible-from` created as new (`LintRollingMigration`), so 0031 may change
  the tables and functions of 0028 and 0030; `widensCheck` covers `col IN (…)` only, not the check of 0017.
- `SELECT … FOR NO KEY UPDATE` needs an update privilege: the insert trigger of 15.1 cannot serve a table the
  gateway role writes. Hence the version (§5.3).
- A tenant is suspended for the whole of a move (ADR 0085), and a suspended tenant makes no brokered call.
- The generator of the administration API answers JSON or a redirect, and its public operations run with the
  administration role: one more reason the return is not there.
- Two large providers, on their public pages (2026-12-22): one gives a refresh token only with `access_type=offline`
  and only at the first consent, unless the consent is asked again; its refresh tokens end after 7 days while the
  application is in test mode, after six months without use, and beyond 100 per account and client; an ended one is
  `invalid_grant`. The other needs the scope `offline_access`, returns a new refresh token at every renewal and keeps
  the old one valid; it recommends PKCE for confidential clients too. Both take the client secret in the body
  (`client_auth: post`), give `expires_in` as a number, and may grant scopes other than those asked.
- `test/fakeidp` has the authorization-code grant with PKCE, both client authentications and the faults of the
  token endpoint; it lacks the refresh and client-credentials grants.
- The kernel's sign-in (`internal/kernel/oidc`) binds the browser with a cookie set at the start. It cannot be
  reused: here the start is not a request of the browser.

### In the epic file, in 15.1 and in 15.2

- The epic and BRK-10 say the authorization address is "reached through the egress guard". Pandokos never dials
  it: the browser does. Part E corrects the epic's wording; the requirement is read as "the addresses Pandokos
  dials".
- The epic says renewal happens "on the provider's refusal of an expired one". It cannot replay the refused call
  (§11 of 15.2): the token is renewed for the calls that follow (D-24).
- The epic says the event tells "that a new consent is needed". It also tells that the client was refused, for
  which no consent helps; `consent_required` in its data says which.
- 15.1, §11, expected a table "that the gateway and worker roles write, so the grants of this sprint stay as they
  are". The worker writes nothing; the administration deletes and clears; `connection` needs grants on its new
  columns; the two functions of 0028 are replaced.
- 15.1, §5.8 and D-16, left the module's first event type to this sprint without seeing that the list of types is
  also a check of the database and an enumeration of the API document.
- 15.2, D-22, says no credential is used for a call that has no row. A renewal uses the client secret before the
  row of the call that asked for it (§5.6, "Attribution").
- 15.2, §5.6, announced "the code" of a failed renewal: there are two.
- The statement of 15.1 that filters the list by `status` computes it in SQL and must know the two new values.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | A replaced refresh token is lost and a person must consent again | The lease, the fenced settle, the retry (T-1779 to T-1782, T-1802); the residual is one window, stated |
| R-2 | The authorization address of a start reaches the wrong person | Ten minutes, one use; the caller's session binds it; the audit rows of start and completion; `revokeConnectionConsent` |
| R-3 | The return is an unauthenticated entry on the data plane | Its form is checked before anything; a redirect only for a known state; sixteen at a time; off with the brokered call; the operator publishes one path |
| R-4 | A tenant's token endpoint attacks the process or the network | The egress guard, no redirect, the timeout, the size limit, the strict answer (§5.9, T-1759, T-1800) |
| R-5 | A provider down makes every call wait | The backoff on the row: one request per step, the other calls refused at once |
| R-6 | Renewals drop the tenant's opened credentials in every cache, the gateway's included, once per lifetime and connection | One read at the next call; the cost of the shared payload of 15.2 |
| R-7 | A provider's behaviour that the design did not foresee (a `200` with an error, a lifetime as a string, no refresh token unless asked) | The answer's table (T-1759), the free map of parameters, the proofs of 15.4 against a real server |
| R-8 | The sprint is large for one pull request | See O-12 |
| R-9 | Replacing the check of event types removes a guard of the database | The handler validates against the declarations, as today; the check keeps count and form; a stored name that no module declares matches no event |

### Open points (raised to the maintainer)

| # | Question | Recommendation |
|---|---|---|
| O-1 | Which listener receives the return of a consent? | **The data plane, `/-/oauth/callback`** (D-15). The exchange needs the client secret in clear, and only the gateway role opens credentials. On the administration listener that role would have to read sealed credentials, which 15.1 excluded on purpose. Either way the operator publishes one path to browsers |
| O-2 | What binds the browser that returns to the person who was meant to consent? | **Nothing in Pandokos; the caller does** (D-14). The address is valid once, for ten minutes; the caller hands it over inside its own session and checks the return against it. The alternative, a first stop at Pandokos that sets a cookie, proves only that one browser made both visits, not whose it is, and adds a second public page |
| O-3 | May the caller choose where the browser goes after the return? | **Yes, per start, `https`** (D-17): chosen by an authenticated holder of `connection:rotate`, stored with the state, used only for that state. A list of allowed origins in the configuration would be one rule for every tenant; no return address at all leaves the person on a JSON page |
| O-4 | A permission of its own for the consent? | **No** (D-31): `connection:rotate` starts, `connection:delete` revokes. The consent is another way to write the credential, and whoever may write a bearer token can already bind an account. A fifth permission can be split off later without breaking a role |
| O-5 | Which changes discard what? | **Two classes** (D-9). 15.1 chose one rule because writing a secret again is cheap; here the price of a discard is a person's consent. So only what can move a secret discards the client secret, and `scopes` discards the consent: the person must agree to the new scopes anyway, and the alternative is a connection that keeps working with scopes nobody sees |
| O-6 | One client of a platform serves many tenants: is the same client secret in many connections acceptable? | **Yes, for now** (D-6): each copy is sealed under its tenant's key; a rotation is one write per connection and keeps every consent. A secret of the installation or of the organization is the shared credential the epic left after 1.0 |
| O-7 | Renewal on demand only, or also by a job? | **On demand only** (D-20). A job would renew connections nobody calls, on the worker, which would then open credentials. The cost: a consent that ended is noticed at the next call, not before |
| O-8 | What happens at a `401` of the API? | **Returned as it is; the token is marked and the next call renews** (D-24). Replaying would mean holding bodies, which 15.2 decided against |
| O-9 | A private API with a public authorization server? | **Not served now** (D-5): one mark per connection, and the list of private networks is provisional. A second mark is a column when the need is real |
| O-10 | Does an organization's log get the event? | **No**: the tenant's log, as every tenant event. A back office subscribes per tenant or reads `status`; it acts in a tenant as a service account of that tenant, as today. What an organization may see of its tenants' connections is 15.4's oversight |
| O-11 | How does a module's event type become one a destination may name? | **Kernel migration 0032 removes the list from the database** (D-28), instead of adding the broker's name to it as 0029 did for the role. The kernel then names no module here, and epic 16 needs nothing |
| O-12 | One pull request? | **Yes.** If it must be cut, the line is the consent: first the client-credentials grant with renewal, states, event and the kernel migration; then the authorization-code grant with the start, the return and the refresh. The second cannot be tested without the first |
| O-13 | Extra parameters of the token request (`audience` for client credentials at some providers)? | **Not now** (D-4): the first need has none. It is a column and a member when a provider that needs it is in front of us |
| O-14 | Revocation at the provider when a consent is deleted? | **No** (D-30): it needs a third address per connection and a decision on its failure. Deleting destroys the tokens in Pandokos; the guide says the person ends the consent at the provider |

**Decided at the baseline (2026-12-22):** O-1 to O-14 are taken as recommended, so that the work can go on; each is to
be validated by the maintainer, and the outcome is written here.

## 13. As built

Written at closing.
