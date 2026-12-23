---
id: SPRINT-15.3
title: Renewing credentials
epic: EPIC-15
release: v0.6
status: done
design: frozen 2026-12-22
---

# Sprint 15.3 — Renewing credentials

- Epic: [15 — Credential broker](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Scope: the epic file, section 15.3; the accepted
  [kernel and modules proposal](../../../../planning/proposals/kernel-and-modules-high-level-design.md) (§9.1, §11.3); the
  requirement BRK-10 with BRK-02, BRK-04 to BRK-08, VLT-06, VLT-14, AUD-01, TEN-08, ORG-02 and ORG-06;
  [sprint 15.1](../15.1-connections/sprint.md), [sprint 15.2](../15.2-the-brokered-call/sprint.md) and sprint 13.4
  (§11). "§n of 15.1" and "§n of 15.2" refer to those documents; "§n" alone refers to this one.
- Protocol: RFC 6749 (the two grants, the refresh), RFC 7636 (PKCE), RFC 9700 (security practice), RFC 6750 (the
  bearer header), RFC 7009 (revocation). The behaviour of two large providers was checked on their public pages on
  2026-12-22 (§12).
- Risk class: **high** (the broker writes credentials itself, from several replicas; a new unauthenticated entry
  that a browser reaches; a secret of an organization opened in the session of a tenant; the first secret of an
  organization that a module owns; the first event type of a second module)
- Delivery: **two pull requests of this one sprint** (§2). In this document **[1]** marks what the first delivers
  and **[2]** what the second delivers; nothing marked [2] is on `main` after the first.
- Decisions implemented: ADR 0020, 0038, 0055, 0062, 0063, 0070, 0072, 0081, 0082, 0088, 0090, 0094, 0098, 0099
- Decision records changed: **new ADR 0100** (credentials that renew themselves); **amendments** of ADR 0098,
  0099, 0020, 0038, 0055, 0062, 0063, 0072, 0081, 0082, 0088, 0090 and 0094. Texts in plan.md, parts 1E and 2E.

## 1. Outcome

After this sprint a connection can hold a credential that expires, and Pandokos renews it.

- **Two more scheme types** (§5.1). `oauth2_client_credentials` [1] is the tenant's own: client identifier,
  secret, token address and scopes are in the connection, as a static credential is.
  `oauth2_authorization_code` [2] uses an **OAuth application of the tenant's organization**: a person consents
  once at the provider and Pandokos keeps the refresh token.
- **OAuth applications** [2]. An organization registers, by name, the applications it has at external services.
  An application holds everything that is the same for every tenant: **the base address of the API**, the
  authorization, token and revocation addresses, the client identifier and sealed secret, the scopes, the
  provider's extra parameters. A connection of the second type **names an application and holds nothing else**
  but its own name, description, `enabled` and access list: no tenant sets an address, a scope or a secret
  (§5.3).
- **The consent** [2] is started through the administration API, returns to `/-/oauth/callback` on the data
  plane, and needs no Pandokos account of the person (§5.5, §5.6). **Revoking** it, or deleting its connection,
  ends the use of the tokens at the commit and then tells the external service (RFC 7009), never awaited.
- **Renewal** [1] is on demand, one at a time for a connection across replicas, with no database connection held
  while the provider is awaited and no call kept waiting while the stored token is valid (§5.7).
- **A readable state**: two values of `status`, two codes of a call, one event of the tenant, and a mark on an
  application whose client was refused (§5.8, §5.9). No secret is ever read back or written to any output.
- **No new process**: the gateway role renews, serves the return and sends revocations; the administration
  manages, starts and revokes; the worker erases, moves, seals again and runs one small job (§5.11).

## 2. Scope

### In scope, by pull request

**The first** (branch `sprint/credential-s3`): client credentials, renewal, states, the event.

1. The scheme type `oauth2_client_credentials`, its validation and what a change discards (§5.1, §5.4).
2. Kernel migration `0031_event_types.sql`: the closed list of event types leaves the database (§5.9).
3. Module migration `0032_renewing_credentials.sql`: columns of `connection`, the table `connection_grant`, the
   event's trigger.
4. The package `oauth` (the client-credentials request, the answer, the classes); the renewal in the resolver;
   the mark of a refused token; the status `renewal_failing`, the code `renewal_failed`; one configuration key,
   M88, one log line, one event type.
5. ADR 0100 with the decisions of this half, the amendments it needs, the guide for client credentials.

**The second** (branch `sprint/credential-s3b`, from `main` after the merge of the first): applications, consent,
return, refresh, revocation.

6. Kernel migration `0033_organization_secrets.sql` with its code in the vault, the key rotation and the move (a
   secret of an organization that a module owns, §5.2).
7. Module migration `0034_oauth_applications.sql`: `organization_oauth_application`, `connection_consent`,
   `connection_revocation`, the columns the grant and the connection gain, the functions.
8. The scheme type `oauth2_authorization_code`; the package `application`; seven operations of the
   administration API (four of an organization's applications, one list for a tenant, two of the consent), two
   permissions of the organization scope, the CLI, the declarative member.
9. In `call`: the refresh, the handler of the return, the sender of revocations; the worker's job; the status
   `consent_required` and its code; one configuration key, M89.
10. The lifecycle of what is new (§5.11); ADR 0100 completed, the remaining amendments, the guide, the references.

### Not in scope

- Public clients; client authentication by signed assertion or by certificate; the device grant, the password
  grant, token exchange; discovery of the provider's metadata; OpenID Connect (no ID token is read: Pandokos does
  not learn who consented).
- Extra parameters of the token request (`audience`, `resource`); presentation of the token anywhere but
  `Authorization: Bearer`; an application of the platform; an application for the client-credentials grant;
  revocation at the service for the client-credentials grant.
- **An application that only some tenants of its organization may use**, and an application "of a customer": an
  application is for every tenant of its organization (§12, decision 15).
- An application on a private network: every address of an application is public (§5.10).
- Credentials supplied by the organization and shared with tenants (after 1.0, epic file): an application is not
  one (§5.3).
- Replaying a call the API answered `401`; a job that renews connections nobody calls.
- The declarative member of an organization for its applications; an organization's view of the connections that
  use an application; the kind of the tenant export; the proofs against a real authorization server; the user
  documentation (15.4).

## 3. Requirements claimed

BRK-10 is claimed when the second pull request merges; the first delivers its client-credentials part.

| ID | Meaning (from [the requirements](../../../requirements/README.md)) | Claimed here |
|---|---|---|
| BRK-10 | A connection can hold a credential that expires and that Pandokos renews, by the two OAuth 2.0 grants; kept under BRK-02, never read back; renewal serialized across replicas; a readable state, a stable code and an event when it fails; the addresses through the egress guard | In full, with the residual of §5.7 for a process that stops between the provider's answer and the commit, with the reading of §12 for the authorization address, and with the client of the first grant registered by the organization (the wording proposed for the requirement is in plan part 2E) |
| BRK-02, VLT-06 | Sealed, bound to its owner, its record and a key version; opened by the data plane only | For what the broker obtains (the tenant's domain) and for the application's secret (the organization's key) (§5.2) |
| BRK-04, BRK-05, BRK-06 | Injection, the egress rules, stable codes | For the access token, the token and revocation addresses, two codes |
| BRK-07, AUD-01, VLT-14 | Changes audited; no secret in any output; canaries | §5.9, §5.13, T-1804 |
| BRK-08 | Managed through the administration API and the declarative kind, without secrets | §5.5, §5.11 |
| TEN-08, ORG-06 | Another tenant's or organization's resource answers as one that does not exist; an organization session reads nothing of a tenant | The operations; the return of the consent; what a tenant reads of its organization's applications (§5.3) |

## 4. Repository layout

In the module: the new packages `oauth` and `events` [1] and `application` [2]; `call/renew.go` [1],
`call/callback.go` and `call/revoke.go` [2]; `cbadmin/applications.go` and `cbadmin/consent.go` [2]; migrations
0032 [1] and 0034 [2]; `queries/sql/grants.sql` [1] and `applications.sql` [2]. In the kernel: migrations 0031
[1] and 0033 [2], `vault/orgrecord.go` and the lists of the rotation and of the move [2], L-24 in the lint [1].
The probe `test/probe/sql/0031_probe.sql` becomes 0033 [1], then 0035 [2]. Plan.md has the files part by part.

## 5. Architecture

### 5.1 The two scheme types

The list stays closed: four types after the first pull request, five after the second.

| `scheme.type` | Whose client | Members a tenant writes | Secret written by | What the broker obtains |
|---|---|---|---|---|
| `oauth2_client_credentials` [1] | The tenant's | `base_url`, `private`, `token_url`, `client_id`, `client_auth`, `scopes` | The tenant: `PUT …/credential`, as in 15.1 | An access token |
| `oauth2_authorization_code` [2] | An application of the tenant's organization | `application` (its name) and nothing else | The organization, on the application | A refresh token and an access token, by a person's consent |

- **Why they differ.** With the client-credentials grant the client's identifier and secret are the whole
  credential: whoever holds them has the access. An application of the organization used that way would give
  every tenant the same access, which is the shared credential the epic excludes. With the authorization-code
  grant the client says *which application is asking*; what opens data is the consent of a person, kept per
  connection. So the first stays a credential of the tenant, as `bearer` is, and the second names an application.
- **Bearer only.** RFC 6750's header is the one presentation. A `token_type` other than `bearer` (any case; a
  missing one is read as bearer) is an answer the broker cannot use. The resolver hands the handler a connection
  of type `bearer` whose secret is the access token: injection, the removal of inbound credentials and the echo
  filter of 15.2 apply unchanged.
- **`token_url`** (of a connection [1] or of an application [2]), **`authorization_url`** and **`revocation_url`**
  (of an application; the last is optional). Canonical as the base address (§5.4 of 15.1: no user information,
  query, fragment or percent-encoding; the same host rules), except that a trailing slash is kept. A connection's
  `token_url` is `https`, or `http` when the connection is private. An application's addresses are `https`, and
  those Pandokos dials are public (§5.10).
- **`client_id`**: 1 to 512 bytes, `0x20` to `0x7E`. Not a secret: it is shown, audited and sent to the browser.
- **`client_auth`**: `basic` (default; RFC 6749 §2.3.1, identifier and secret form-encoded before the base64) or
  `post` (both in the body). Never both in one request.
- **`scopes`** (of a client-credentials connection, or of an application): up to 64 values of 1 to 255 bytes from
  `0x21`, `0x23`–`0x5B`, `0x5D`–`0x7E` (RFC 6749 §3.3), no repetition; may be empty, and then no `scope`
  parameter is sent. They are a **set**: the same values in another order are no change, for the discard of §5.4
  (the database's trigger included), the audit record and a declarative plan. The token request sends them in the
  stored order.
- **`authorization_params`** [2], of an application: a map of up to 16 extra parameters of the authorization
  address (`access_type: offline`, `prompt: consent`, …), the provider's own ways. Names match
  `^[a-z][a-z0-9_.]{0,63}$`; values are 1 to 255 bytes `0x20`–`0x7E`. Refused names, a closed list: those
  Pandokos sets (`response_type`, `client_id`, `redirect_uri`, `scope`, `state`, `code_challenge`,
  `code_challenge_method`) and those that would move the answer or carry a secret (`response_mode`, `request`,
  `request_uri`, `nonce`, `client_secret`, `code`, `code_verifier`, `grant_type`, `refresh_token`).
- **A client secret**, the tenant's or the application's: 1 to 8192 bytes `0x20`–`0x7E`, no space at either end.
  **Tokens the provider returns** are checked the same way before anything is stored (RFC 6749 appendix A): a
  token with a control byte never reaches a header.
- A member that does not belong to the type is refused, as in 15.1. For `oauth2_authorization_code` that is
  every member of `scheme` but `application`, and also `base_url` and `private: true`: each is `400` with its
  field. `PUT` and `DELETE …/credential` on that type are `409 invalid_state`: it has no secret of its own.

### 5.2 A secret of an organization that a module owns (kernel) [2]

The application's secret is the organization's, so it is sealed under the organization's key, in the form `0x04`
of ADR 0090, as the secret of the sign-in provider and of the event webhook are. Those two are tables of the
kernel, and the kernel names them in six places: `organization_kek_retire` (a key version that still seals one is
not retired), `organization_erase`, the pass that seals again after a rotation (`vault/rewrap.go`), the list the
move checks and wraps again (`move/rewrap.go`), the columns of the move's connection and the recovery script.
Since epic 14 the kernel names no module. So the kernel gains one table that every module uses, and names that:

```sql
CREATE TABLE pandokos.organization_secret (       -- kernel migration 0033
    organization_id uuid NOT NULL, id uuid NOT NULL,
    purpose text NOT NULL,                        -- '<module>/<purpose>', kebab case; data, as a vault domain is
    sealed bytea NOT NULL, key_version integer NOT NULL,   -- references organization_kek
    set_at timestamptz NOT NULL DEFAULT now(), resealed_at timestamptz
);  -- primary key (organization_id, id); organization-scoped: the policy organization_isolation
```

- **Sealing.** The form and the key are ADR 0090's, unchanged. The associated data binds the record: the purpose
  given to the existing form is `<purpose>#<id>`, so the sealed value of one application does not open as
  another's. The record's `id` is chosen by the module; the broker uses the application's own id, and a new
  secret replaces the sealed value in place.
- **Grants.** The administration, in the organization's session: insert, delete, update of the sealed pair,
  select of every column but `sealed`. The worker: select, and the update of the pass that seals again. The
  gateway role: nothing on the table, and `tenant_organization_secret(p_id uuid, p_purpose text)`, a definer
  function for the session of a tenant that returns the sealed pair of one record **of the tenant's own
  organization and of that purpose**, as `tenant_organization_kek` returns its key. With both, the gateway role
  opens the secret; it already holds that key in memory to unwrap the tenant's data keys, so it learns no key it
  did not have.
- **Code**, in `vault`: `PutOrganizationSecret` (organization session), `OpenTenantOrganizationSecret` (tenant
  session), `ResealOrganizationSecrets` (the worker's pass, with the audit row the two existing passes write).
- **The six places** gain this one table: the two functions are replaced with one more condition and one more
  delete; the move carries it as a record and checks and wraps its rows with the purpose read from the row; the
  recovery script says that these secrets are lost with the key and written again by the organization.
- The two secrets the kernel already has stay where they are.

### 5.3 OAuth applications of an organization [2]

```sql
CREATE TABLE pandokos.organization_oauth_application (     -- module migration 0034; organization-scoped
    organization_id uuid NOT NULL,
    id uuid NOT NULL,                                      -- also the record of its secret; cascades from it
    name text NOT NULL,                                    -- unique in the organization; the form of a connection's name
    description text NOT NULL DEFAULT '',
    base_url text NOT NULL,                                -- THE base address of the API: one per application
    authorization_url text NOT NULL, token_url text NOT NULL, revocation_url text,
    client_id text NOT NULL, client_auth text NOT NULL DEFAULT 'basic',
    scopes text[] NOT NULL DEFAULT '{}',
    authorization_params jsonb NOT NULL DEFAULT '{}',
    enabled boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1,                    -- set by the database only
    client_refused_at timestamptz,                         -- set and cleared by the data plane only
    created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
```

**One application is one API, with one set of scopes, for every tenant of the organization.** The organization
registered the application at the external service; it also says which endpoint the application calls and what
it asks of a person. An organization has several applications because it uses several services, endpoints or
sets of scopes, never because one is "for a customer": a tenant that wants a registration of its own at the
provider wants to operate as an organization, and is given its own organization (§12, decision 15).

**Managed by the organization.** `/v1/organizations/{organization}/oauth-applications`: list, get, `PUT {name}`
(creates or replaces), `DELETE {name}`. Permissions `organization_oauth_application:read` (rank 1170; also the
organization's auditor) and `organization_oauth_application:write` (rank 1180), of the organization scope,
declared by the module; the organization's administrator holds them as it holds every permission of its scope. A
platform principal is refused, as on every route of an organization. The pattern is the sign-in provider's:
`client_secret` is a write-only member of the `PUT`, required when the application is created and never
returned; the view has `secret_set_at`.

- **`version`** grows, in the trigger that guards the row, when `base_url`, `authorization_url`, `token_url`,
  `revocation_url`, `client_id` or `scopes` change: the application is then another client, another destination,
  or asks something a person did not consent to. Such a change **voids every consent given through the
  application**, in every tenant, with no write in any tenant: a grant carries the version it was obtained at and
  is read only while the versions are equal (§5.4). The change is carried out at once, and the answer
  and the audit row say `consents_voided: true` (decision 16); the guide names these members before it says how
  to change them. `client_auth`, the parameters, the description, `enabled` and a new
  secret keep the version: a provider's rotation of a client secret does not end its refresh tokens.
- **A change of where the secret is sent** (`token_url`, `revocation_url`, `client_id`) must also carry the
  secret again (`400` on `client_secret` otherwise): the stored one was written for the old addresses, and
  whoever may write an application must not be able to learn a secret it did not write.
- **`enabled: false`** is the organization's stop: no consent starts, no token is asked and no call passes. It
  reaches the calls **within seconds**: the change notifies the gateways (§5.4), and `cache.credential_ttl` is
  the bound when a notification is lost. The connections read `no_credential`; **the consents are kept**, and
  enabling restores them.
- **Deletion** is refused while a connection of any tenant names the application (`409 invalid_state`, with a
  message that names no tenant; the foreign key of `connection` restricts). The organization disables it
  instead; who uses it is the oversight of 15.4.
- **Before the upgrade is complete** the `PUT` answers `409 upgrade_pending`, the gate of §5.10 of 15.1.

**What a tenant reads.** `GET /v1/tenants/{tenant}/oauth-applications` (permission `connection:read`): the name,
the description, the base address, the scopes and `enabled` of **every** application of its organization: enough
to choose one and to tell a person what will be asked. Not the client identifier, the other addresses or the
parameters. In the database a tenant's session reads an application through two definer functions bound to the
organization of the session's tenant, as `tenant_organization_id()` is: `tenant_oauth_applications()` (that
list, for the administration role) and `tenant_oauth_application(p_id)` (the members a call, a consent, a
renewal and a revocation need, for the administration and the gateway roles). No role reads the table in a
tenant's session, and an organization's session reads no connection (ORG-06).

**Why an application is not a credential supplied by the organization.** The epic leaves "credentials supplied
by the organization or the platform and shared with tenants" for after 1.0: a secret that by itself opens an
external account. An application opens nothing. It says who asks; the data opened is that of the person who
consents, the consent is one per connection, and no tenant uses another's. What the tenants share is the
organization's name on the provider's consent page.

**What a tenant's administrator can still do with it**, all of which the organization accepts by having the
tenant:

- Ask a person to consent, under the organization's name, to the application's scopes. That is the purpose; used
  on a person it should not ask, it is phishing with the organization's name. It is audited in the tenant's log
  (start and completion); the stop is `enabled`.
- Cause the provider to act against the application by abusing a consent that was truly given, which would reach
  every tenant. The audit log names the tenant.
- End, by revoking its own consent, the authorization of the same person in another connection of the same
  application, at a provider that revokes per person and application (§5.5): the organization chooses whether
  its application has a revocation address.

It can no longer receive a raw access token: the destination of the calls is the application's.

**What the organization can do to its tenants.** It owns the application, and at the provider it already holds
its secret. Through Pandokos it could point `base_url`, `token_url` or `revocation_url` at a server of its own to
receive tokens: each such change voids every grant (so it receives none that exists), is audited in the organization's log, and from then on the tokens of new consents go where the
organization says, which is what registering an application means.

### 5.4 The data of a connection, and what a change discards

```sql
ALTER TABLE pandokos.connection ADD COLUMN                -- module migration 0032 [1]
    token_url text, client_id text, client_auth text,     -- oauth2_client_credentials only
    scopes text[] NOT NULL DEFAULT '{}',                  -- oauth2_client_credentials only
    settings_version integer NOT NULL DEFAULT 1;          -- set by the database only
ALTER TABLE pandokos.connection                           -- module migration 0034 [2]
    ADD COLUMN application_id uuid,                       -- oauth2_authorization_code only; references the application, restricting
    ALTER COLUMN base_url DROP NOT NULL;                  -- NULL for that type, and only for it; it is never private

CREATE TABLE pandokos.connection_grant (                  -- what the broker obtained for a connection; one row each [1]
    tenant_id uuid NOT NULL, connection_id uuid NOT NULL,
    settings_version integer NOT NULL,                    -- the settings the row was obtained for
    application_version integer,                          -- [2] and the application's version; NULL without one
    key_version integer,
    refresh_id uuid, refresh_sealed bytea,                -- [2] a new record at every write
    access_id uuid,  access_sealed bytea,
    access_obtained_at timestamptz, access_expires_at timestamptz,   -- NULL: the provider gave no lifetime
    scope text NOT NULL DEFAULT '',                       -- as the provider granted it; '' when it said nothing
    consented_at timestamptz,                             -- [2]
    failure text NOT NULL DEFAULT '', failed_at timestamptz, failures integer NOT NULL DEFAULT 0, retry_at timestamptz,
    lease_token uuid, lease_until timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now()
);  -- primary key (tenant_id, connection_id); foreign key to connection, cascading

CREATE TABLE pandokos.connection_consent (                -- a consent that was started; one row per connection [2]
    tenant_id uuid NOT NULL, connection_id uuid NOT NULL,
    id uuid NOT NULL,                                     -- the record the sealed verifier is bound to
    settings_version integer NOT NULL, application_version integer NOT NULL,
    state_hash bytea NOT NULL,                            -- SHA-256 of the state; unique
    key_version integer NOT NULL, verifier_sealed bytea NOT NULL,
    redirect_uri text NOT NULL,                           -- the one sent to the provider, sent again in the exchange
    return_url text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);  -- primary key (tenant_id, connection_id); foreign key to connection, cascading

CREATE TABLE pandokos.connection_revocation (             -- a revoked token still to be told to the service (§5.5) [2]
    tenant_id uuid NOT NULL, id uuid NOT NULL,
    connection_id uuid NOT NULL, connection_name text NOT NULL,   -- no foreign key: the connection may be gone
    application_id uuid NOT NULL, application_version integer NOT NULL,   -- cascades from the application
    key_version integer NOT NULL, token_id uuid NOT NULL, token_sealed bytea NOT NULL, refresh boolean NOT NULL,
    attempts integer NOT NULL DEFAULT 0, next_at timestamptz NOT NULL DEFAULT now(), lease_until timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);  -- primary key (tenant_id, id)
```

The three tables are tenant-scoped with forced row-level security, `tenant_isolation` and `tenant_open`. The
full SQL is in plan parts 1C2 and 2C2. The first pull request creates `connection_grant` without the three
columns marked [2]; the second adds them.

| Role | `connection` (new columns) | `connection_grant` | `connection_consent` [2] | `connection_revocation` [2] | `organization_oauth_application` [2] |
|---|---|---|---|---|---|
| `pandokos_admin` | insert and update of the members; never `settings_version` | select of every column **but the sealed ones**; update of the four failure columns; delete | select of every column **but `verifier_sealed`**; insert; delete | delete, and select of no sealed column; `connection_grant_revoke` | in the organization's session: select, insert, update of the members, delete; never `version`, `client_refused_at`. In a tenant's session: the two functions of §5.3 |
| `pandokos_gateway` | select | select, insert, update, delete | select and delete, in the tenant's session (the return) | select, update of the attempt columns, delete; `connection_revocation_take`, `connection_revocation_finish` | none; `tenant_oauth_application` and `oauth_application_client` |
| `pandokos_worker` | as today | none (the cascade); `connection_hygiene` | none (the cascade) | delete (the eraser); `connection_hygiene` | select (the move) |

- **The tenant's client secret** (client credentials) stays in `connection_credential`, written by the
  administration, unchanged from 15.1.
- **The access token is stored**, sealed, not kept in memory only: one renewal then serves every replica, a
  provider sees one token request per lifetime and not one per replica, and a replaced refresh token is used once.
- **The gateway role seals** what the broker obtains, in the tenant's domain of 15.1, each value under its own
  record. It is new for that role and nothing forbids it: every role holds the key-encryption key (ADR 0081,
  decision 12) and VLT-06 limits who decrypts. The role cannot create a tenant's data key, and
  `vault.Sealer.Seal` creates one only when it is missing: the first write of a client secret, or the start of a
  consent (which seals the verifier), comes first, so the key exists before the gateway role seals for that
  tenant.
- **The definer functions of the module** [2], each bound to what its caller may reach, with typed arguments,
  listed in the schema lint (L-22); their signatures are in plan part 2C2:
  - gateway, no session: `connection_revocation_take` (leases **one** due row of an active tenant for a fixed
    ninety seconds). A return needs none: the state names its tenant (§5.6);
  - gateway, a tenant's session: `connection_consent_record` (the audit row of a completed consent, built by
    the function from an outcome of the closed list; the kernel's `record_token_auth_failure` is the
    precedent), `connection_revocation_finish` (deletes a queued row and writes its audit row, in one
    statement), `oauth_application_client` (sets or clears `client_refused_at`, §5.8);
  - administration, a tenant's session: `connection_grant_revoke` (§5.5);
  - worker, no session: `connection_hygiene` (§5.11).
- **What a compromised gateway role could do with them**, accepted: write a completion row with a true outcome
  that did not happen, in the log of a tenant whose session it opens; mark an application refused; and, by
  changing `failure` on a grant it may write anyway, cause events `renewal_failed`. It can already open every
  credential of the tenants it serves.
- **Notifications.** `notify_vault` (`vault:<tenant>`) fires when a row of `connection_grant` is deleted,
  when its tokens are dropped [2] and when another consent replaces the grant [2]: a revocation or a refusal by one replica reaches the caches of the others
  (§5.8 of 15.2). **A renewal notifies nothing**: the entries of the other replicas end at the renewal time
  anyway. An application notifies `organization:<id>` (the kernel's `notify_organization`) when `enabled` or
  `version` changes or the row is deleted: the resolver drops what it holds on that payload.

**What a change discards.**

| A change of | The grant and a started consent | The tenant's client secret (client credentials) |
|---|---|---|
| Client credentials: `base_url`, `private`, the scheme's type, `token_url`, `client_id`, `client_auth` (and `header_name`, `username` of the static types) | discarded | discarded |
| Client credentials: `scopes` | discarded | kept |
| Authorization code [2]: the scheme's type, `application` | discarded | — |
| `description`, `enabled`, `access` | kept | kept |
| Writing or replacing the tenant's client secret | kept; the record of a failure is cleared | — |
| Revoking it | discarded | — |
| The application's `version` (§5.3) [2] | void, in every tenant | — |

- A grant is bound to everything it was obtained for. For a connection that names an application there is
  nothing a tenant can change but which application it names: the price is a new consent, and the answer says so
  (`grant_discarded`).
- **How it holds across roles.** The gateway role writes grants and cannot lock a connection, so a counter does:
  `connection.settings_version` grows by one, in the trigger that guards the row, at every change of the first
  three rows; a trigger then deletes the connection's grant and started consent. Both carry the connection's
  version and the application's; the read of a call joins on both; a statement that stores tokens writes only on
  a row of the versions its tokens were obtained for. A row of another version holds nothing that is read; it is
  removed by the next renewal or consent, or by the worker's job (§5.11).
- For `connection_credential` the guard of 15.1 stays, extended to `token_url`, `client_id` and `client_auth`,
  in both of its functions: the one that refuses the change while a secret is stored, and the one that refuses a
  secret written while the destination was changing.

### 5.5 Starting and revoking a consent [2]

`POST /v1/tenants/{tenant}/connections/{connection}/consent` (`startConnectionConsent`, permission
`connection:rotate`: the consent writes the credential by another way). Body `{"return_url": "…"}`, optional.

1. The connection is locked and its application read. Refused with `409 invalid_state`: a type other than
   `oauth2_authorization_code`; an application that is disabled; an installation without
   `credential-broker.oauth.public_origin`. The message says which.
2. **State**: the tenant's identifier (16 bytes) followed by 32 random bytes, as one unpadded base64url string
   of 64 characters; the row keeps the SHA-256 of the whole string. The identifier lets the return work in one
   tenant only; it is opaque and opens nothing. **Verifier** (RFC
   7636): 32 random bytes in unpadded base64url (43 characters), sealed in the tenant's domain under a new record. It is stored, not
   derived from the state: the state crosses the browser and the provider.
3. The row of `connection_consent` replaces the connection's earlier one (a started consent that was not
   finished is void), with the two versions, the redirect address, the return address and `expires_at` ten
   minutes ahead of the database's clock. The tenant's queued revocations **for the same application** are deleted (below).
4. The answer, `200` with `Cache-Control: no-store`:
   `{"authorization_url": "<the application's>?response_type=code&client_id=…&redirect_uri=…&scope=…&state=…&code_challenge=…&code_challenge_method=S256&<the application's parameters>", "expires_at": "…"}`.
   No idempotency key is accepted: the answer holds the state, which no record may keep.
5. Audit `connection_consent.start` (§5.13).

- **The redirect address** is `<credential-broker.oauth.public_origin>/-/oauth/callback`: one exact address for
  an installation, which the organization registers at the provider once for its application. The administration
  computes it, stores it with the started consent, and the return sends the stored value in the exchange: the
  gateway role needs no key for it, and the two can never differ. PKCE with `S256` is always sent.
- **`return_url`**: where the browser goes when the consent ends. `https` (or `http` with a loopback host), at
  most 2048 bytes, no user information, no fragment; a query is allowed and kept, so the caller can put there
  what ties the return to its own session. Without it the return answers a small JSON document.
- **What the address is.** A capability for one use, valid ten minutes, for one connection at one version:
  whoever opens it and consents binds their account at the provider to the connection. Pandokos cannot know who
  that is and sets no cookie: the person may have no Pandokos account, and the start is a call between servers.
  The caller gives the address to the person inside its own authenticated session and checks, at the return,
  that the browser that comes back is the one it sent. The guide gives the three steps, and says to revoke when
  the check fails.

**Revoking.** `DELETE …/consent` (`revokeConnectionConsent`, permission `connection:delete`) deletes the grant
and a started consent; `409 invalid_state` when there is neither, and on a connection of another type. The
connection stops being usable at that commit: the row is gone and the notification empties the caches. The
answer and the audit row have `service_revocation`: `queued`, `not_configured` (the application has no
`revocation_url`: the copy in Pandokos is destroyed and the service is not told) or `nothing_to_revoke`.

**Telling the service (RFC 7009).** The administration cannot open a token, and the answer must not wait for
the service. So the transaction that revokes **moves** the sealed token: `connection_grant_revoke`, a definer
function the administration executes, deletes the grant and the started consent and, when the application has a
revocation address and the grant holds a token at the current versions, inserts one row of
`connection_revocation` with the sealed refresh token (the access token when there is no refresh token), still
under its record. The gateway role sends it:

- A job of every process with the gateway role, every 15 seconds, takes due rows **one at a time**
  (`connection_revocation_take`, which skips locked rows and leases the row for ninety seconds, longer than the
  longest request), and for each, in its tenant's session: opens the token and the application's secret, and
  sends `POST <revocation_url>` with `token`, `token_type_hint` and the client's authentication, through the
  public transport of the egress guard, within `oauth.token_timeout`, following no redirect. A disabled
  application still sends: revoking is not using.
- **Outcome.** `200`: `revoked`. Any other status that is not `429` or `5xx`: `refused`, not tried again.
  Otherwise it is tried again: **three attempts**, one and four minutes after the first, then `gave_up`. A row
  that cannot be sent (the application's version changed, it has no revocation address any more, the token or
  the secret does not open) is `gave_up` at once.
- **A sender acts on a row only while it holds the lease it took.** Putting a row back and ending it are
  statements on that lease (`lease_until`), so a sender that stalled past it counts no attempt and ends nothing
  for the sender that took the row next, and the number of attempts never passes three.
- **Every ending deletes the row** and writes the audit row `connection_consent.revoke_service` with the outcome
  and the number of attempts (`connection_revocation_finish`); each request has the log line `token request`
  and is counted by M88.
- **Three endings write no audit row**, and the earlier row `connection_consent.revoke` with `queued` is then
  the whole record: the erasure of the tenant; the deletion of the application (the cascade); and the worker's
  job, which deletes any row older than fifteen minutes whatever the state of its tenant (§5.11). The last
  happens only when no sender took the row: the gateways do not serve the broker, or the tenant was suspended.
- **Which events send it.**

| Event | Told to the service? |
|---|---|
| `revokeConnectionConsent` | Yes |
| Deleting the connection | Yes: the handler calls the same function before the delete |
| A new consent that replaces a working one | **No.** At some large providers a revocation ends the whole authorization of that person for that application, the new one included |
| A change of settings that discards the grant (§5.4) | No: a new consent usually follows at once, of the same person, and a revocation would race it. Who wants the old one ended revokes first |
| A change of the application's version; an application disabled | No: the version voids without a write in any tenant, and the old client may be gone |
| Deleting the tenant | No: its data key is destroyed with every token, and nothing of a deleted tenant is opened to send it. The guide says to revoke before deleting |

- **A late revocation must not end a newer consent.** A provider that revokes per person and application would
  end, with an old token, the consent that the same person has just given again. So a consent, when it starts
  and again when it completes, deletes the tenant's queued rows for the same application, whichever connection
  they came from (a connection deleted and created again under the same name included); and the queue lives
  five minutes. **Residual:** a request already in flight when the new consent completes.
- **A revocation during a refresh that replaces the refresh token** sends the token stored at that moment, which
  the provider may already have replaced. **Residual:** whether that ends the authorization is the provider's.
- **What a revocation may end elsewhere.** At such a provider, one connection's revocation ends every other
  consent of that person to the same application, in the same tenant or in another one. The guide says it, and
  the organization decides by setting `revocation_url` or leaving it out.

### 5.6 The return of a consent [2]

**Where.** `GET /-/oauth/callback` on the inference listener, served by the gateway role when
`credential-broker.call.enabled` is true. Not on the administration listener: exchanging the code needs the
application's secret in clear, and the data plane is the one place that opens credentials (D-4 of 15.1). The
handler of brokered calls hands a request whose raw target is `/-/oauth/callback` or starts with
`/-/oauth/callback?` to the return's handler before step 1 of §5.2 of 15.2; any other target under `/-/oauth` is
the `404 not_found` of today.

**What it accepts.** `GET` only (`405` otherwise); a raw query of at most 4096 bytes; `state` exactly once, 64
characters of canonical unpadded base64url that decode to a non-zero tenant identifier and 32 bytes; `code` at most once, 1 to 2048 bytes `0x20`–`0x7E`; `error` at most once.
`error_description`, `error_uri`, `iss` and anything else are ignored and never stored, logged or returned.
Anything outside this is `400 invalid_request` in the problem shape of 15.2, with no read of the database.

| # | Step | Outcome when it stops here |
|---|---|---|
| 1 | A request ID; one of 16 places for returns in flight | `503 unavailable`, `Retry-After: 1` |
| 2 | The form of the request | `400 invalid_request` |
| 3 | In the session of the tenant the state names, where that tenant exists and is active: the row with `SHA-256(state)`, deleted by one statement on its index, which also reads the grant as it is | `400 invalid_request`: no tenant, a tenant that is not active, or no row, all one answer. **Never a redirect**. A database that is away: `503 unavailable`, the state not spent |
| 4 | The row: not expired | `expired` |
| 5 | `error` present, or no `code` | `denied` for `access_denied`, else `provider_error` |
| 6 | In the tenant's session: the connection and its application at the row's two versions, the application enabled; its secret and the verifier, opened | `connection_changed`; `unavailable` |
| 7 | The token request (`grant_type=authorization_code`, the code, the row's redirect address, the verifier) to the application's token address, within `oauth.token_timeout`, with no database connection held | `exchange_failed` |
| 8 | In one transaction of the tenant: the tokens sealed and stored, tagged with the row's two versions, where the connection is still at the row's settings version, replacing the grant and any lease on it, where the grant was neither revoked nor written by another consent since step 3; the tenant's queued revocations for the application deleted; the audit row | `connection_changed`; `unavailable` |
| 9 | `connected` | |

From step 4 on the row is known and the answer goes to its return address: `303` to `return_url` with the
parameters `consent=connected` or `consent=failed&error=<outcome>` added to its query, the caller's own
parameters kept as given (any named `consent` or `error` are replaced) (the six outcomes of the
table are the closed list). Without a return address: `200` with `{"status": "connected"}`, or `{"status":
"failed", "error": "<outcome>", "detail": "this return cannot be sent again: start the consent again"}` with the status `400` (`503` for `unavailable`, with no `Retry-After`: the state is spent). Every answer has
`Cache-Control: no-store`, `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff` and
`Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`. Every step from 4 on writes the audit row
of §5.13.

- **Single use.** The row is deleted by the statement that finds it. A second request with the same state, or
  the same one sent twice at once, finds nothing. A failure after step 3 costs a new start: the provider's code
  is short-lived and single-use anyway.
- **The application's version is not read again in step 8.** The grant is stored with the version of the start;
  if the organization changed the application meanwhile, the row is of an old version and is read as absent.
- **An answer without a refresh token** (a provider that gives one only when asked, or never) is `connected`:
  the access token is stored and the view says `renewable: false`. When that token expires the connection is
  `consent_required`. A second consent that brings none replaces the first all the same: the two may be of
  different accounts, and tokens of two accounts are never mixed. So the guide tells the organization to put in
  the application the parameters that make its provider give a refresh token at every consent.
- **A failed consent leaves the stored grant as it is**: a working connection is not broken by a person who
  closes the provider's page.
- **`invalid_client` in step 7** marks the application (§5.8); a completed consent clears the mark.
- **Not a brokered call**: no row of `connection_call`, none of the places of `call.max_concurrent`.

**Threats of this entry**, and what answers each (the tests follow the list):

| Threat | Answer |
|---|---|
| Forging a return (CSRF): binding an account of the attacker's to a tenant's connection | The state holds 256 random bits, kept hashed, valid once and ten minutes. To use it an attacker needs the authorization address of that start, and a code issued for its challenge: both are the caller's to protect. **Residual:** whoever obtains that address in time decides the account (§5.5) |
| Open redirect | The browser is redirected only for a state that exists, only to the address an authenticated holder of `connection:rotate` stored with it (audited by host), after a complete round at the provider. An unknown state is never redirected. **Residual:** a return address on `http://` loopback sends the person's browser to its own machine |
| Mix-up (RFC 9700 §4.4); a code, a token or a client secret sent to an address an attacker chose | Gone with the application: no tenant sets any address. A code goes only to the token address of the application the state's connection names, at the version it was started at. `iss` is therefore not checked |
| A tenant using the application against a person | §5.3: audited, stopped by `enabled`; the residual is stated |
| The state names the tenant | The provider, and whoever sees the address in the browser, learn an internal identifier: it authorizes nothing, and a state with another identifier finds nothing. An identifier that is of no active tenant gets the answer of an unknown state |
| Replay of a return | Single use of the state; single use of the code at the provider |
| Reflection | Nothing of the request is in any answer; `error` is mapped to two constants |
| Flood | The form is checked before the database; one primary-key read and one indexed delete per well-formed request; 16 at a time; a token request is made only for a state that an authenticated administrator created. **Residual:** the 16 places are of the process, so an organization with a slow token endpoint and a tenant holding 16 states delays the returns of the others for `oauth.token_timeout` |

### 5.7 Renewal

**When** [1]. On demand, in the resolver of a call, and nowhere else. A connection nobody calls is not renewed;
no job exists. A token is renewed when it is missing, when `now ≥ access_expires_at − margin`, or when it was
marked refused. The margin is 60 seconds, or half the token's lifetime when that is shorter. A token without a
known lifetime (`expires_in` missing) is used until the API refuses it. Every one of these decisions is taken on
the **database's clock**: the read returns `now()` with the row.

**The read of a call** is one statement: the connection, its client secret or its application (through the
function of §5.3 [2], which also gives the base address), and its grant at the current versions. Access,
`enabled` and the client secret (or the application being enabled) are checked as in 15.2; then:

| The grant | Result |
|---|---|
| An access token before its margin | Opened; the connection is ready |
| An access token inside its margin, not yet expired | One caller renews (below); **every other caller uses the stored token** |
| None valid; type `oauth2_authorization_code` and no refresh token [2] | `ErrConsentRequired` (and, when a token just expired, the failure `expired` is recorded once, which writes the event) |
| None valid; `retry_at` in the future | `ErrRenewalFailed` with the time left |
| None valid otherwise | A renewal, which this call waits for |

**One renewal at a time** [1].

1. In the process: one renewal per tenant and connection. A call that finds one in flight uses the stored token
   while it is valid, and otherwise waits for the result, holding its place of `call.max_concurrent` and no
   database connection.
2. Across replicas: a **lease** on the grant's row, the mechanism of the kernel's event relay. One short
   transaction in the tenant's session deletes a row of other versions than the current ones, read in that
   statement, then inserts the row or takes it where `lease_until` is null or past: `lease_token` a new UUID,
   `lease_until = now() + oauth.token_timeout + 20 s`.
3. A caller that does not get the lease uses the stored token while it is valid. With none valid it reads the
   grant again every 250 ms until it holds a valid token (it uses it), the lease is free (it tries to take it)
   or `oauth.token_timeout + 5 s` passed (`ErrRenewalFailed`, one second).
   While another holds the lease and the stored token is valid, a call does not try for it. A resolver that
   cannot renew takes no lease, and one is built with the token client, the sealer and the timeout together or with
   none of them. A renewal that ends without a token serves the stored one only if it is valid still at that
   moment. What a renewal reads for its callers has a time of its own, for it runs apart from them.
4. The holder opens the client secret (the tenant's, or the application's through the kernel's function of §5.2
   [2]) and sends **one** token request, to the connection's token address (`grant_type=client_credentials` with
   the scopes) or to the application's (`grant_type=refresh_token` with the refresh token and no `scope` [2]),
   bounded by `oauth.token_timeout` **from the moment the lease is taken**. No database connection is held.
5. **Settle**, one transaction on a context of its own (a few seconds, inside the lease's twenty of slack,
   whatever happened to the caller's): the new access token sealed and, when the answer has a refresh token,
   that one sealed too [2], each under a new record; then one update **where the row still holds the records
   that were used** (the access record, and the refresh record) at the versions they were obtained for; where no
   access record existed yet, it is fenced by the lease as well, since an empty record names nothing. It sets
   the tokens, the expiry and the scope, and clears the failure and the lease. The replaced refresh token ceases
   to exist in the statement that stores its successor. An answer without a refresh token keeps the stored one.
6. A settle that fails is tried again, three times within two seconds, with the tokens in memory. An update
   that changes no row (the tokens were replaced by another holder, the settings changed, the grant was revoked)
   discards the result. The update also writes only while **the client secret that was used is still the stored one**,
   and so does the record of a failure: the statement runs behind the lock of the grant's row, so that it sees a
   secret written meanwhile. For an application the secret is named by `secret_version` of the application, which
   every write of the secret grows: a refusal obtained with an earlier secret is recorded neither on the grant nor
   on the application. A holder whose result is not taken gives its lease back and resolves again, with the
   secret stored now.

The fence of step 5 is the records, not the lease (but for a first token, which replaces none): a holder that stalled past its lease and comes back with a
token the provider has already made the only valid one still stores it, and the replica that took over, whose
request the provider refused, changes nothing.

**Failures.** The token endpoint's answer is classed (closed list; `error_description` is never read):

| Class | When | Effect |
|---|---|---|
| `invalid_grant` [2] | A refresh or an exchange answered `400` or `401` with `error: invalid_grant` | For a refresh: the refresh token and the access token are **deleted**, where the refresh record is still the one that was sent; the connection is `consent_required` |
| `invalid_client` | `401`, or `error` `invalid_client` or `unauthorized_client` | Kept; tried again after the backoff |
| `refused` | Any other `4xx` but `429` (for client credentials, `invalid_grant` too); a `200` with `error` and no token | The same |
| `status` | `429`, `5xx`, `3xx` (no redirect is followed), any other status | The same |
| `unreachable` | No connection, TLS failure, timeout | The same |
| `answer` | A body over 64 KiB, not a JSON object, no `access_token`, a token that breaks §5.1, a `token_type` that is not bearer | The same |
| `egress` | The egress guard refused the address | The same |

**A client secret that the key service does not open** is no failure of the provider: the call is answered
`503 unavailable`, as 15.2 answers a key outage, nothing is recorded on the row, no backoff runs, the status does
not change and the lease is given back.

The failure is recorded on the row by the holder of the lease (`failure`, `failed_at`, `failures`, `retry_at`)
and the lease is released. `retry_at` is `now() + min(5 s × 2^(failures−1), 5 min)`: until then no replica sends
a request for that connection, and its calls are refused at once when no token is valid. A success clears the
record. So a provider that is down costs one request per connection per backoff step, and a refused client heals
by itself within five minutes of being repaired; writing the tenant's client secret again clears the record at
once. `invalid_grant`, `invalid_client` and `refused` write the event (§5.9); the others, which pass by
themselves, do not. `invalid_client` on a request made with an application's secret also marks the application
(§5.8) [2].

**The process stops between the provider's answer and the commit.** There is no transaction with the provider.
What limits the damage: the window is one seal and one update; the settle has its own context and is retried;
the lease outlives the longest request by twenty seconds. **Residual, stated in ADR 0100:** if the process dies
in that window and the provider replaces refresh tokens on use without grace, the stored refresh token is the
old one and the next renewal is `invalid_grant`: a person consents again.

**A `401` of the external API** [1]. Bodies are streamed and nothing is sent twice (§5.7 of 15.2), so the call
is not replayed. The answer is returned as it is. Then, when the connection's token is renewable (client
credentials, or a refresh token is stored) and was obtained at least 60 seconds ago, the broker marks it refused
(`access_expires_at = now()`, where `access_id` is still the one that was used): the next call renews first. The
60 seconds stop an API that answers `401` for another reason from causing a token request per call. Any `401`
counts, with or without `WWW-Authenticate: Bearer error="invalid_token"`. A token that is not renewable is never
marked. **Residual:** such a token without a known lifetime, ended by the provider, leaves the connection
`ready` with every call answered `401` and no event. The guide says a client may send its call again once after
a `401`. A token too young is not marked and stays cached; one that
another instance already marked or replaced is dropped from the cache of the instance that saw the `401`.

**Attribution.** A renewal uses the client secret before the row of `connection_call` of the call that asked for
it is written (step 6 before step 7 of §5.2 of 15.2), and a call refused there has no row. The record of 15.2 is
of calls to the API; a token request is counted by M88, has its log line by request ID and is seen by the tenant
as `renewed_at`.

### 5.8 States, codes and the view

`status`, computed, in this order: `disabled`; `no_credential` (client credentials: no client secret;
authorization code: the application is disabled); `consent_required` [2] (type `oauth2_authorization_code`, no
refresh token and no valid access token, at the current versions); `renewal_failing` [1] (the grant records a
failure other than `invalid_grant` and `expired`); `ready`. A connection of type `oauth2_client_credentials`
that was never called is `ready`: its first call obtains the token.

| `status` | What a person does |
|---|---|
| `consent_required` | Starts a consent: none was ever given, it was revoked, the provider refused or ended it, or the organization changed its application |
| `renewal_failing` | Reads `grant.failure.class`. `invalid_client` on a connection that names an application is **the organization's** to repair; on a client-credentials connection it is the tenant's own client. `refused` is for the provider's console; the other classes pass, or name an address the installation does not reach |

The representation of a connection of type `oauth2_authorization_code` has `scheme.application` (the name),
`base_url` (the application's, read-only) and `private: false`. Every renewing connection has, when a row of
`connection_grant` exists at the current versions:

```json
"grant": { "consented_at": "…", "scopes": ["…"], "renewable": true, "renewed_at": "…",
           "access_token_expires_at": "…", "failure": {"class": "invalid_client", "at": "…", "retry_at": "…"} }
```

`scopes` is what the provider said it granted (empty when it said nothing: then as asked). Every member but
`renewable` is absent when unknown; `consented_at` is of the second type only. Readable with `connection:read`.

**The organization learns that its client was refused** from the application itself [2]: when a request made
with an application's secret is answered `invalid_client`, the gateway role sets `client_refused_at` on the
application; the next renewal or consent that succeeds with it clears the mark (`oauth_application_client`, a
definer function bound to the organization of the session's tenant, called only when the mark must change). The
view of the application shows it. No event of the organization is written.

Codes of a brokered call, added to §5.6 of 15.2 (M85 has fifteen after the first pull request, sixteen after
the second):

| Code | Status | When |
|---|---|---|
| `renewal_failed` [1] | 502 | No token is valid and none could be obtained: the provider refused, failed, or was not reached; `Retry-After` has the seconds to the next attempt (1 to 300) |
| `consent_required` [2] | 409 | The connection needs a consent |

Both answer in step 6, before the record of the call; nothing is forwarded. A disabled application answers the
code of 15.2 for a connection without credential. An account the connection does not admit still gets
`404 connection_not_found`: access is checked first.

### 5.9 The event [1]

`io.pandokos.connection.renewal_failed.v1`, the first type of the module, in the tenant's log, delivered and
exported as every type of a tenant (ADR 0070 to 0072). Subject: the connection's ID. Data:

```json
{ "connection_id": "…", "connection_name": "…", "grant": "authorization_code", "application": "…",
  "reason": "invalid_grant", "consent_required": true, "failed_at": "…" }
```

After the first pull request `grant` is `client_credentials` and `reason` is `invalid_client` or `refused`. The
second adds the grant `authorization_code`, the reasons `invalid_grant` and `expired`, `application` (the name,
when the connection names one) and `consent_required` (true for those two reasons): additions to a type that no
release has yet published. No address, no scope, no secret.

- **Written by the database**, as every event (T-R81): a definer trigger on `connection_grant`, after an update
  in which `failure` becomes one of those values and differs from what it was. One event per passage; the
  retries of a refused client write none; a success clears `failure`, so the next refusal writes again.
- A grant that became void because the organization changed its application writes no event: nothing fails until
  the next call, which answers `409 consent_required`, and `status` says so at once.
- **What the module's first type found in the kernel.** The types a destination may name are a closed list in
  three places: the modules' declarations, which the handler validates against (`checkEventTypes`); the
  enumeration `EventType` of the API document; and a check of `event_destination` in migration 0017 that names
  the three types of `llm-gateway`. The third would refuse the new type. **Kernel migration
  `0031_event_types.sql`** replaces that check by its form (at most 16 names, each of the shape of an event
  type): the list is the modules' data and the handler's validation, and a later module's type needs no kernel
  migration. It rolls: a binary of v0.5 writes only the three names it knows, which pass; its administration
  refuses to update a destination that already names the new type, which `upgrade.md` says. L-24 gains its
  fourth amendment, for this one constraint by name. The enumeration of the API document gains the value.
- An organization's log does not get the event: its types are the kernel's facts about the organization (ADR
  0094). A back office of many tenants registers a destination in each, or reads `status`.

### 5.10 The addresses Pandokos dials, and the egress

- **A connection's token address** (client credentials) [1] is reached by the transport of the connection's
  class (§5.7 of 15.2): public addresses, the operator's proxy included, or the listed networks for a private
  connection. One mark for the base address and the token address.
- **Every address of an application** [2] — the base address of the API, the token address, the revocation
  address — is of the public class: an application has no private mark, and a connection that names one is never
  private. An API or an authorization server inside a private network is not served through an application; it
  belongs with the proposal on private networks.
- **An authorization address is never dialled by Pandokos**: the person's browser goes there. Its form is
  checked and nothing else.
- **A hostile or broken endpoint** (a tenant chose it for its own client; an organization for its application):
  no redirect is followed; the whole exchange ends at `oauth.token_timeout`; at most 64 KiB of the answer is
  read; the transport does not decompress and the request says `Accept-Encoding: identity`; a token answer must
  be one JSON object; `expires_in` is a number or a string of digits, read as seconds, bounded to one year, and
  anything else is "no lifetime"; the tokens are checked byte by byte (§5.1); the `error` member is compared
  with three known words and otherwise ignored; of a revocation's answer only the status is read; nothing of a
  body is logged, stored or returned.
- **Pools** are the transports' of 15.2, shared with calls. Behind the operator's proxy the requirement of D-16
  of 15.2 covers these addresses too.

### 5.11 Declarative members, CLI, lifecycle

- **Declarative.** An entry of a tenant's `connections` takes the new members of `scheme`; for the second type
  that is `application` by name, with no `base_url`. No secret has a place in it. The export lists `connection
  <name>: credential` and `connection <name>: consent` as left out. A plan never proposes an update that would
  discard what a person must give again, a client secret [1] or a consent [2]: it is a conflict line and makes no
  call. A change of the scopes alone of a client-credentials connection is an update, with or without a token
  obtained: the secret is kept and the next call obtains a token again. An organization's document has no
  member for applications yet (15.4).
- **CLI.** `create` and `update` of a connection take the members [1]. `pandokos connection consent <name>
  [--return-url]`, `connection revoke-consent <name>`, `connection applications`; `pandokos organization
  oauth-application list|get|set|delete` (the secret read from a file or the standard input, as the sign-in
  provider's) [2].
- **Deletion of a tenant.** The grant and the started consent go with their connection by the cascade; the
  eraser of 15.1 also deletes the tenant's queued revocations, unsent. Nothing of the application changes.
- **Deletion of an organization.** `organization_erase` runs when every tenant is erased, so no connection names
  an application; it deletes the organization's rows of `organization_secret`, and the applications go by the
  cascade from their secret.
- **The worker's job** [2], every five minutes, one definer function (`connection_hygiene`): it deletes the
  queued revocations older than fifteen minutes, whatever the state of their tenant, and the grants whose
  application is no longer at their version. So a revoked token is never kept beyond fifteen minutes, and a
  refresh token voided by the organization does not stay sealed in a connection nobody calls. It writes no
  audit row and sends nothing.
- **Move of an organization between cells.** `organization_secret` (the kernel's inventory) and
  `organization_oauth_application` (the module's part) are records, exported before and imported before the
  tenants' connections; the bundle's check opens the secrets and wraps them for the destination as it does the
  kernel's two. `connection_grant` is a record of the tenant, order 67: tenants are suspended for the whole move
  (ADR 0085), so no renewal changes it. `connection_consent` and `connection_revocation` are excluded and
  deleted at release. **After a move the consents are valid** (a refresh token is bound to the client, not to
  the redirect address) **and the redirect address is the destination cell's**: the organization registers it at
  the provider, once per application, before the next consent there.

### 5.12 Configuration, log, traces, metrics

| Key | Variable | Type | Default | Bounds |
|---|---|---|---|---|
| `credential-broker.oauth.token_timeout` [1] | `PANDOKOS_CREDENTIAL_BROKER_OAUTH_TOKEN_TIMEOUT` | duration | `10s` | 1 s to 60 s |
| `credential-broker.oauth.public_origin` [2] | `…_OAUTH_PUBLIC_ORIGIN` | URL | empty | `https://host[:port]`, or `http://` with a loopback host; the rule of `auth.public_origin` |

Both of scope installation, read by `serve`. The origin is the one at which browsers reach the data plane; it is
read by the administration role, which builds the redirect address. No default and no fallback to
`auth.public_origin`: the address is registered at providers, and an origin that changes by itself breaks every
later consent. Fixed, not keys: the margin (60 s), the life of a started consent (10 min), the backoff (5 s to 5
min), the returns in flight (16), the age before a `401` marks a token (60 s), the sender's period (15 s), its
three attempts, the fifteen minutes and the period of the worker's job.

Nothing below names a tenant, an organization, an account, a connection, an application, a host, a path, a scope
or a client identifier (ADR 0055).

- **`token request`** (info; warning when the outcome is not `ok`): `request_id`, `trace_id`, `grant`
  (`client_credentials` [1]; `authorization_code`, `refresh_token`, `revocation` [2]), `outcome` (`ok` or a
  class of §5.7), `status`, `duration_ms`, `settled`, and `rotated` [2]. `brokered call` gains no key: its `error_code`
  has the two codes. `egress blocked` is the guard's. The return of a consent has no line of its own: M89 counts
  it and the audit log records it.
- **Spans.** A token request is a client span named `POST` with `http.request.method` only, child of the span of
  the call or of the return. The return has a server span named `GET /-/oauth/callback` with the constant path;
  the query is never an attribute.

| ID | Instrument | Type, unit | Attributes (closed values) |
|---|---|---|---|
| M88 [1] | `pandokos.broker.token.duration` | histogram, `s` | `pandokos.broker.grant` (one value, then four), `pandokos.broker.token.outcome` (`ok` and the classes: six, then seven) |
| M89 [2] | `pandokos.broker.consents` | counter, `{consent}` | `pandokos.broker.consent.outcome` (`connected`, the six of §5.6, `invalid_request`; a return refused for lack of a place counts as `unavailable`) |

### 5.13 Audit

Resource type `connection` (the tenant's log) or `organization_oauth_application` (the organization's).

| Action | Log | Written by | Detail |
|---|---|---|---|
| `connection_consent.start` [2] | tenant | The administration, in the transaction | name, application, `return_host` (the host only), `expires_at` |
| `connection_consent.complete` [2] | tenant | The gateway role through `connection_consent_record`, actor `anonymous`, outcome `success` or `failure` | name, `outcome` (§5.6), `renewable` and the granted scopes on success |
| `connection_consent.revoke` [2] | tenant | The administration | name, `consented_at`, `service_revocation` |
| `connection_consent.revoke_service` [2] | tenant | The gateway role through `connection_revocation_finish`, actor `host` | name, `outcome` (§5.5), `attempts` |
| `organization_oauth_application.create`, `.update`, `.delete` [2] | organization | The administration | name, the members (none is a secret), `secret_changed`, `consents_voided` |

`connection.update`, `connection_credential.write` and `.revoke` gain `grant_discarded` when true [1];
`connection.delete` gains `grant_discarded` [1] and `service_revocation` [2]. The pass that seals an
organization's secrets again writes the row the kernel's two passes write. A renewal is not audited: it is not a
change somebody made. What the provider did to a grant is the event of §5.9.

## 6. Isolation, permissions, security

- Five tables in the isolation harness with their fixtures: `connection_grant` [1]; `connection_consent`,
  `connection_revocation`, `organization_oauth_application` and the kernel's `organization_secret` [2], the last
  two in the organization scope (L-25), with the matrix of §5.2 and §5.4. The definer functions are in the list
  of the schema lint (L-22).
- The administration role cannot read a sealed token, the sealed verifier or an organization's sealed secret,
  and moves a token to the queue of revocations without reading it; the gateway role cannot read a started
  consent but by the hash of its state, and cannot list an organization's applications.
- Where secrets exist in clear: the request bodies that write a client secret; the state, once, in the answer of
  the start; in the gateway role, the client secret, the refresh token and the verifier for the time of one
  request, and the access token in the resolver's cache. Each is a `secret.Secret` up to the function that
  writes the request or the header.
- **Canaries** (T-1804): both client secrets, refresh token before and after a replacement and when revoked,
  access token, code, state, verifier, and a provider's hostile `error_description`.

## 7. Test infrastructure and CI

- **`test/fakeidp` fits and is extended**, with no change of what its existing tests see: at `/token` the grant
  `client_credentials` [1] and `refresh_token` [2]; a revocation endpoint (RFC 7009) with its own faults [2];
  switches for the lifetime (a number, a string, absent) and the granted scope [1], for replacing the refresh
  token on use, revoking a grant and an answer without a refresh token [2], and the existing ones (status, body,
  delay, redirect). It serves TLS under its own authority on loopback.
- **Reaching it.** A client-credentials connection of the tests is private, with `127.0.0.0/8` listed and
  `upstream.tls.ca_file` set, as in 15.2. An application's addresses are public, so the tests of the second
  pull request reach the fake provider and the fake API through `testutil.ConnectProxy` and the operator key
  `upstream.proxy.url`, under host names: with a proxy the public class may dial what the proxy reaches. No
  switch is added for tests.
- **Time.** The decisions are on the database's clock, so a test moves time by rewriting, as the owner, the
  timestamps of the rows (`access_expires_at`, `access_obtained_at`, `lease_until`, `retry_at`, `next_at`,
  `expires_at`, `created_at`); no clock is injected into the return or the sender. "A holder that never
  settles" is a held provider (`fakeidp.TokenDelay`) with `lease_until` moved back; "a settle that fails" is a
  sealer of the test that fails a given number of times (the resolver takes the one method it calls).
- The return's tests drive the provider's `Authorize` as the browser. `test/instance` runs both grants through
  the real listeners. The sender is driven by its tests one pass at a time.
- No new CI job, container or dependency. `make test-upgrade` runs v0.5.0 on schema 32, then 34.

## 8. Decisions

Each is argued in the section named.

| # | Decision | § |
|---|---|---|
| D-1 | Two scheme types; the list of five stays closed | 5.1 |
| D-2 | The access token is presented as `Authorization: Bearer` only, handed to the handler as a `bearer` credential | 5.1 |
| D-3 | The client-credentials client is the tenant's, in the connection. The authorization-code client is an OAuth application of the tenant's organization; applications exist at that level only. Confidential clients only | 5.1 |
| D-4 | An application holds everything a tenant must not choose: the one base address, the three addresses, the client, the sealed secret, the scopes, the parameters. A connection of that type names it and holds name, description, `enabled`, access | 5.3 |
| D-5 | Several applications per organization, for several services, endpoints or sets of scopes; each is for every tenant. Two permissions of the organization scope; the secret is write-only | 5.3 |
| D-6 | The kernel gains `organization_secret`, known by name to the rotation, the erasure and the move; it names no table of a module | 5.2 |
| D-7 | A tenant's session reaches its organization's applications and their secret only through definer functions bound to its own organization | 5.2, 5.3 |
| D-8 | An application's `version` grows with its six members and voids the consents of every tenant with no write in any; the answer of the `PUT` says it; a change of where the secret is sent carries it again; a new secret keeps the consents | 5.3 |
| D-9 | An application in use is not deleted; disabling stops its calls within seconds and keeps the consents. A tenant reads name, description, base address, scopes, `enabled` | 5.3 |
| D-10 | `connection_grant` holds what the broker obtained; the access token is stored sealed; the gateway role seals | 5.4 |
| D-11 | A change of what a grant was obtained for discards it; `connection.settings_version`, set by the database, enforces it across roles | 5.4 |
| D-12 | `startConnectionConsent` with `connection:rotate`; no idempotency key; no new permission of a tenant | 5.5 |
| D-13 | State kept as a hash; verifier random and sealed; PKCE `S256`; ten minutes, one use, replaced by the next start | 5.5 |
| D-14 | Pandokos binds a consent to tenant, connection and versions and to no person; the caller binds the browser | 5.5 |
| D-15 | The return is `GET /-/oauth/callback` on the inference listener, by the gateway role | 5.6 |
| D-16 | The redirect address is the configured origin plus that path, built by the administration, stored with the started consent; no default | 5.5 |
| D-17 | `return_url` is optional, per start; a redirect only for a known state | 5.5, 5.6 |
| D-18 | `iss` is not checked: no tenant chooses an address | 5.6 |
| D-19 | An answer without a refresh token is a consent that worked | 5.6 |
| D-20 | Renewal on demand, at a margin of 60 s or half the lifetime, on the database's clock; no job | 5.7 |
| D-21 | One renewal at a time: shared in the process, a lease across replicas, no database connection while the provider is awaited; only the holder waits while the stored token is valid | 5.7 |
| D-22 | The settle is one update fenced by the records that were used and the versions, on its own context, retried; the residual is stated | 5.7 |
| D-23 | Seven failure classes; `invalid_grant` on a refresh deletes the tokens; the others are tried again after a backoff of 5 s to 5 min on the row | 5.7 |
| D-24 | A `401` of the API is returned unchanged and marks a renewable token of at least 60 s; nothing is replayed | 5.7 |
| D-25 | `expires_in` missing or unreadable: the token is used until the API refuses it | 5.7 |
| D-26 | Two statuses, two codes; a disabled application reads `no_credential` | 5.8 |
| D-27 | One event type of the tenant, written by a trigger, always; a refused client is also marked on the application, cleared by the next success; no event of the organization | 5.8, 5.9 |
| D-28 | Kernel migration 0031 replaces the list of event types by a check of form; L-24 is amended | 5.9 |
| D-29 | The audit actions; the gateway role writes its two through definer functions with typed arguments; renewals are not audited | 5.13 |
| D-30 | An explicit revocation and the deletion of a connection tell the service from a queue: one row at a time, three attempts in five minutes, the row destroyed in every case; nothing else tells; a consent empties the queue of its application | 5.5 |
| D-31 | Every address of an application is public; a client-credentials token address follows the connection's mark; an authorization address is never dialled | 5.10 |
| D-32 | The cache ends at the renewal time; a grant deleted or emptied notifies the tenant's caches, a renewal nothing, an application disabled or changed the organization's | 5.4 |
| D-33 | Two pull requests: migrations 0031 and 0032 with the probe at 0033, then 0033 and 0034 with the probe at 0035; all `compatible-from 27` | 2 |
| D-34 | Grants and applications move as records; started consents and queued revocations stay with the cell; one job of the worker removes old revocations and void grants | 5.11 |
| D-35 | Two configuration keys; M88 and M89; one log line | 5.12 |

## 9. Tests

IDs continue after T-1749 and T-R164. "unit" needs nothing; "idp" = the fake provider, no database; "db" =
PostgreSQL (with the fake provider where a token is asked); "api" = administration API with database; "pipe" =
the handler with fakes; "inst" = a whole instance. The last column is the pull request. **A test marked "1, 2"
is written in the first with its client-credentials cases and gains cases in the second; the second changes no
assertion of the first** but the counted values that plan.md lists per half. T-1811 is not used.

### New tests

| ID | Kind | What it proves | |
|---|---|---|---|
| T-1750 | unit | Scheme types: the closed list; the members each new type requires and refuses; the default of `client_auth`; `client_id` bounds. Second: the authorization-code type refuses every member but `application`, `base_url` and `private` included | 1, 2 |
| T-1751 | unit | Endpoint addresses: accepted and canonical forms (a trailing slash kept); each refusal (query, fragment, user information, encoding, `http` without the mark, a host read as an address); `CheckAddress` on a token address; no error quotes the input | 1 |
| T-1752 | unit | `scopes`: bytes, count, length, repetition, empty. Second: an application's members: the base address (form of 15.1, `https`, public), the three addresses (`CheckAddress` on those dialled only), `authorization_params` (pattern, every refused name in any case, values, more than 16); `VersionChanged` and `SecretMoved` member by member | 1, 2 |
| T-1753 | unit | A client secret and a provider's token: length, bytes outside `0x20`–`0x7E`, CR and LF, spaces at the ends; no message holds the value | 1 |
| T-1754 | unit | `StatusOf`: the order of §5.8; an expired token, one without lifetime, each failure class. Second: `consent_required`, a disabled application | 1, 2 |
| T-1755 | unit | The discard: each member alone and combined gives the row of §5.4; another spelling of a value is no change; `Scheme.Equal`. Second: the application's name | 1, 2 |
| T-1756 | unit | Fuzz: `FuzzEndpointURL` (an accepted input is a fixed point without query or user information), `FuzzTokenAnswer` (no panic; accepted tokens pass §5.1, the lifetime is within the bound); seeds run as tests | 1 |
| T-1757 | unit | The authorization address: each parameter once, the redirect address exact, no `scope` for none, the challenge is `S256` of the verifier, the application's parameters appended; the state is 64 characters that hold the tenant and never repeat, the verifier 43 | 2 |
| T-1758 | idp | The token request: the form exactly, `Content-Type`, `Accept`, `Accept-Encoding: identity`; `basic` form-encoded, `post` in the body, never both; no redirect followed. Second: the refresh (no `scope`) and the exchange | 1, 2 |
| T-1759 | unit | The answer: `expires_in` as number, digit string, absent, negative, fraction, beyond a year; `token_type` any case, absent, other; `scope`; a token with a control byte or too long; a body too large, not JSON, an array, compressed; a `200` with `error`. Second: with and without a refresh token | 1, 2 |
| T-1760 | idp | Classes: the table of §5.7 by status and by `error` (client credentials: `invalid_grant` is `refused`), timeout, refused connection, untrusted certificate, refusal of the guard; `error_description` is in no error text (canary). Second: `invalid_grant` of a refresh and of an exchange | 1, 2 |
| T-1761 | db | Migration 0032, then 0034: columns and every constraint (members per type, addresses, `client_auth`, scopes for client credentials only; second: the application for its type only, which has no `base_url` and is not private); `compatible-from 27`; L-24 and the schema lint clean; `migrations.sum` current | 1, 2 |
| T-1762 | db | `settings_version` grows for each member of the first two rows of §5.4 (second: and `application_id`) and nothing else; no role sets it; the change deletes the grant (second: and the started consent, queueing no revocation); both guards of the client secret cover `token_url`, `client_id`, `client_auth` and allow `scopes`; a secret written while the token address changes is refused | 1, 2 |
| T-1763 | db | The tenant tables (`connection_grant`; second: the other two and the added columns): isolation per role, the matrix of §5.4 by column, the constraints, `tenant_open`, the cascade from the connection, which a queued revocation survives | 1, 2 |
| T-1764 | db | The take of a started consent: returns the row once and deletes it; nothing for another hash, in another tenant's session or with none; reports expired and the grant as it is; the gateway may select and delete, not update | 2 |
| T-1765 | db | `connection_consent_record`: one audit row of the session's tenant, actor `anonymous`, the name read from the connection; refuses an unknown outcome, a malformed request ID, a connection of another tenant; the log's chain verifies | 2 |
| T-1766 | db | The event trigger: each reason writes one event that validates against the schema; the same reason again, and the passing classes, write none; after a success the next refusal writes again; no address or scope in the data. Second: the application's name, `consent_required` | 1, 2 |
| T-1767 | db | Kernel migration 0031: a destination names the new type and the three old ones; a malformed name, a null, seventeen names are refused; `compatible-from 27`; L-24 as amended is clean and still refuses the same replacement of another constraint, in two statements, or without the bound | 1 |
| T-1768 | api | Create, get, update: canonical members, defaults, `status`; each refusal of §5.1 is `400` with its field and writes nothing. Second: a connection names an application; the view has the name and the application's base address; an unknown name and another organization's are the same `400`; `base_url`, `private: true` or a client member on that type is `400`; `…/credential` on it is `409` | 1, 2 |
| T-1769 | api | The discard through the API: each member of the first two rows of §5.4 removes the grant, said in answer and audit; the client's members remove the secret too, `scopes` does not; the scopes in another order, `description`, `enabled`, `access` remove nothing. Second: naming another application removes grant and started consent | 1, 2 |
| T-1770 | api | Writing the client secret keeps the grant and clears a failure; revoking it removes the grant. Second: `revokeConnectionConsent` removes grant and started consent, answers the three values of `service_revocation`, is `409` with neither and on a client-credentials connection, is audited | 1, 2 |
| T-1771 | api | `startConnectionConsent`: the address (parsed) has the application's members and scopes; `expires_at`; `no-store`; the row has the state's hash, the two versions, the redirect address and a sealed verifier whose challenge is in the address; a second start voids the first; each refusal of §5.5 step 1 and of `return_url` writes nothing | 2 |
| T-1772 | api | The consent operations and the tenant's list of applications: role matrix, a key limited by scopes, across tenants (`404`), a suspended tenant, one being deleted; organization and platform keys reach none | 2 |
| T-1773 | api | The view: `grant` after a renewal and each failure class; absent for static types and after a discard; the `status` filter of the list; no sealed column reachable by the admin role. Second: after a consent, without a refresh token, absent after a change of the application's version | 1, 2 |
| T-1774 | api | Audit: the rows of §5.13, each in its log; reads and refusals write none. Second: only the host of the return address | 1, 2 |
| T-1775 | api | Declarative: a document with the type validates, plans, applies; the export has the members and the left-out line; an update that would discard a client secret is a conflict and makes no call; a change of the scopes is an update, with or without a token obtained, and their order is no change. Second: the second type, without `base_url` | 1, 2 |
| T-1776 | unit | CLI: the flags of the members; second: the commands of §5.11; every operation has a command | 1, 2 |
| T-1777 | db | Client credentials: the first `Resolve` makes one token request, stores the token sealed, returns a `bearer` connection; the second makes none; nor does another resolver on the same database | 1 |
| T-1778 | db | When (timestamps moved): no renewal before the margin, one at it; half the lifetime for a short token; no renewal by time without a lifetime | 1 |
| T-1779 | db | Refresh: the request goes to the application's token address with its client and the stored refresh token; a replaced one is stored under a new record in the same update as the access token, and the old record opens nothing; without one in the answer the stored one stays | 2 |
| T-1780 | db | One at a time: fifty concurrent `Resolve` with no valid token make one request; two resolvers racing make one; **inside the margin, with a held provider, every other call returns the stored token at once**; with a pool of one connection and a slow provider other statements run; no goroutine left; race detector clean | 1 |
| T-1781 | db | The lease: a holder that never settles is replaced after `lease_until`; a failed settle is tried again and succeeds; a caller's context ending before the provider answers does not stop the settle | 1 |
| T-1782 | db | The fence and the residual: a holder back after its lease with a replaced refresh token stores it, and the replica that took over and was refused changes nothing; a result never settled leaves the old refresh token, and without grace at the provider the next renewal is `invalid_grant` and the connection `consent_required` | 2 |
| T-1783 | db | Failures: each class keeps the token, gives `ErrRenewalFailed` with the time left once none is valid, follows the backoff to its cap (timestamps moved); within it no resolver sends a request; a success clears the record. Second: `invalid_grant` on a refresh deletes both tokens: `ErrConsentRequired` | 1, 2 |
| T-1784 | db | Settings changed while a token request is in flight: nothing obtained for the old settings is ever returned; a lease row left at the old version is removed by the next renewal, which succeeds | 1 |
| T-1785 | db | The mark: `Refused` on a renewable token of 60 s or more makes the next `Resolve` renew; a younger one is left alone; one already replaced does not touch its successor, and leaves the cache of an instance that still kept it (second: and one not renewable) | 1, 2 |
| T-1786 | db | The cache: an entry ends at the earlier of the lifetime and the renewal time; a lease and a renewal notify nothing; revoking the client secret on one instance reaches another within two seconds. Second: so do a revoked consent and tokens dropped by `invalid_grant` | 1, 2 |
| T-1787 | db | A grant without a refresh token whose access token expired: `ErrConsentRequired`, the failure `expired` recorded once | 2 |
| T-1788 | db | The gateway role seals: what it stored opens with the module's unsealer under its record and no other | 1 |
| T-1789 | pipe | A call through the type: the API receives `Authorization: Bearer <access token>`, never the caller's; an echo of the token is removed; `502 renewal_failed` with `Retry-After`, in the problem shape, at its step, with no record and nothing forwarded. Second: `409 consent_required` likewise | 1, 2 |
| T-1790 | pipe | A `401` of the API reaches the caller unchanged (status, `WWW-Authenticate`, body, no `X-Pandokos-Error`) and `Refused` is called once with the grant used; no other status calls it; a streamed body is unaffected | 1 |
| T-1791 | pipe | Waiting, with no valid token: calls arriving during a slow renewal are served after it with one request; when it fails all get `502`; a caller that leaves frees its place | 1 |
| T-1792 | pipe | The dispatch: `/-/oauth/callback` with and without a query reaches the return without a Pandokos credential; `/-/oauth/x`, `/-/oauth/callback/x` and an encoded spelling are `404`; another method is `405`; without a return handler `404`; brokered calls unchanged | 2 |
| T-1793 | db | A consent end to end, the fake provider as browser: the exchange has the code, the stored redirect address, the verifier of the challenge, the application's client authentication; the grant holds both tokens sealed, the two versions, the scope, `consented_at`; `303` to the return address with `consent=connected` and its query kept; without one `200` and the JSON; the audit row; `status: ready`; a call reaches the application's base address | 2 |
| T-1794 | db | Binding: the same return twice, and twice at once, stores once; a replaced start's state is unknown; an expired one is `expired`; changed settings or application version, or a disabled application, are `connection_changed`; a deleted connection is an unknown state; a suspended tenant, a tenant that does not exist and another tenant's identifier in the state are an unknown state; two tenants with one connection name on one application never cross | 2 |
| T-1795 | db | The provider's side: `error=access_denied` is `denied` with no token request; another `error` or no `code` is `provider_error`; a refused, unreachable or unusable exchange is `exchange_failed`; an earlier grant is untouched by each; each writes its audit row with `failure` | 2 |
| T-1796 | pipe | The form: a query too long, `state` or `code` repeated, a state of another length, alphabet or encoding, or with a zero tenant, a code with a control byte: `400` with no statement run; an unknown state is `400`, never a redirect; the four headers on every answer; nothing of the request in any answer; `iss` changes nothing | 2 |
| T-1797 | pipe | The cap: with sixteen returns held by a slow provider the next is `503` at once; no place of `call.max_concurrent` is taken; the goroutines return | 2 |
| T-1798 | db | An exchange without a refresh token: `connected`, `renewable: false`, `consent_required` once the access token expired; a second such consent replaces the first | 2 |
| T-1799 | db | A new consent replaces a working grant and sends nothing to the revocation address; its start and its completion each delete the tenant's queued revocations for the application (a deleted connection's included) and none of another application or tenant; a renewal in flight discards its result | 2 |
| T-1800 | pipe | The addresses: a token address that is not private and resolves to loopback fails with `egress`, nothing dialled, `egress blocked` logged; a private one in the list passes; no redirect followed; a slow body ends at the timeout; an endless body is cut at the limit. Second: an application's base, token and revocation addresses use the public transport, through `CONNECT` with a proxy | 1, 2 |
| T-1801 | inst | On the composition: a client-credentials connection, a call arriving with the token, a short lifetime renewed unnoticed, a refused client: `502`, `status`, the event exported and delivered to a destination naming its type. Second: an application, a connection naming it, the consent through the real listeners; a grant revoked at the provider: `409 consent_required`; a consent revoked in Pandokos reaches the provider's revocation endpoint | 1, 2 |
| T-1802 | inst | Two instances, one database, concurrent calls, a provider that replaces refresh tokens: one request per lifetime, no `invalid_grant`, both use the new token; a queued revocation is sent once | 2 |
| T-1803 | inst | The switches: with `call.enabled` false the return is the gateway's `404` and no sender runs; with the origin empty the start is `409`; a process without the gateway role serves no return and sends nothing | 2 |
| T-1804 | inst | **Canary.** The tenant's client secret, the access token (second: the application's secret, the refresh token before and after a replacement and when revoked, code, state, verifier) and a hostile `error_description`, through successes and every failure of §5.5 to §5.7: in no answer of either listener (but the state in the start's address, asserted as the one place), log line, span, metric text, audit row, event, idempotency record, or text of any table but the sealed columns (`apitest.Snapshot`) | 1, 2 |
| T-1805 | pipe | No tenant or organization data in telemetry: distinctive tenant, organization, connection, application, client identifier, scopes, hosts and return address are in no log, span or metric (an error of the key service, which may name the organization, is not logged); the keys of `token request` are the list of §5.12 | 1, 2 |
| T-1806 | unit | Metrics: names, units, attributes of M88 (second: M89), values from the closed lists; the codes of M85 | 1, 2 |
| T-1807 | unit | Configuration: `token_timeout` (second: `public_origin` and its rule): variable, default, bounds, scope | 1, 2 |
| T-1808 | db | Lifecycle of a tenant: the deleter leaves nothing in the module's tables, sends nothing, changes no application; T-1593 holds; the move carries `connection_grant` unchanged, order 67, and its tokens open at the destination; second: `connection_consent` and `connection_revocation` are not in the bundle and are gone at release | 1, 2 |
| T-1809 | upgrade | The previous release on the new schema: its gateway and administration work; it lists a destination naming the new type and delivers the other types to it; second: no application can be created until the upgrade is complete | 1, 2 |
| T-1810 | unit | The event type: the module declares one; its schema names it and is valid; `module.Check` passes; the API document's enumeration has it | 1 |
| T-1812 | db | Kernel migration 0033: `organization_secret` with constraints, policy, grants; isolation in the organization scope; the administration cannot select `sealed`; the gateway role reads nothing; `compatible-from 27` | 2 |
| T-1813 | db | `PutOrganizationSecret` and the opening: a value opens under its organization, purpose and record and no other (sealed bytes moved to another record do not open); replacing sets `set_at`; without an active key it is refused | 2 |
| T-1814 | db | `tenant_organization_secret`, `OpenTenantOrganizationSecret`: in a tenant's session a record of its organization opens; another organization's, another purpose, an unknown one, and a call outside a tenant's session give nothing or are refused; gateway role only; the same with a transit key (the kernel's double) | 2 |
| T-1815 | db | Rotation: the worker's pass seals the rows again and writes the organization's audit row; the old version is retired only when none is left under it; a secret replaced during the pass waits for the next | 2 |
| T-1816 | db | Erasure of an organization whose tenants had connections naming its applications: its secrets are deleted before its keys, its applications with them; another organization's are untouched | 2 |
| T-1817 | db | Move of an organization: the bundle has `organization_secret` and the applications before the connections; the check opens every secret and fails on a damaged one; at the destination the secret opens and a connection resolves and renews with the grant that travelled; the source keeps nothing after release; T-1593 holds | 2 |
| T-1818 | db | The application's table: constraints, isolation in the organization scope, the matrix of §5.4; `version` grows with the six members of §5.3 and nothing else; no role sets it; `client_refused_at` changes only through `oauth_application_client` | 2 |
| T-1819 | api | The four operations: create (the secret required); replace without the secret (kept) and with it (`secret_set_at` moves); a version member changed answers `consents_voided: true`, any other change `false`; `token_url`, `revocation_url` or `client_id` changed without the secret is `400`; no read returns the secret; each refusal of §5.1 is `400` with its field; an address not public is refused; `409 upgrade_pending`; an organization without a key gets one | 2 |
| T-1820 | api | The four operations: the role matrix of the organization scope (administrator; auditor reads; billing nothing), a key limited by scopes, across organizations (`404`), a suspended organization; a tenant's principal and a platform principal are `403` | 2 |
| T-1821 | api | The tenant's list: name, description, base address, scopes, `enabled` of every application of its organization, of no other, and nothing else | 2 |
| T-1822 | db | In a tenant's session: `tenant_oauth_applications` (administration only) and `tenant_oauth_application` return only the organization's; the table reads nothing; a connection inserted with, or updated to, another organization's application is refused; an organization's session reads no connection, grant, consent or revocation | 2 |
| T-1823 | db | A change of the application's version (each of the six members): two tenants' grants read as absent at the next `Resolve` with no row of any tenant written; a renewal in flight stores nothing that is read; a started consent is `connection_changed`; a queued revocation ends `gave_up` unsent; a new secret, `client_auth` or the parameters keep every grant | 2 |
| T-1824 | db | `enabled: false`: no consent starts, no token request is made, the connections read `no_credential`, a second instance refuses their calls within two seconds; enabling restores them with their grants | 2 |
| T-1825 | api | Deletion: `409 invalid_state` while a connection of any tenant names the application, saying nothing of tenants; accepted after, and the secret's row is gone | 2 |
| T-1826 | db | A refused client: `invalid_client` on a renewal, an exchange or a revocation sets `client_refused_at` once; the tenant's event has the reason and the application's name; the connection is `renewal_failing`; the next success clears the mark; nothing of another organization changes | 2 |
| T-1827 | db | Two tenants on one application consent with different accounts: each call carries its own token; revoking, discarding or failing one changes nothing of the other | 2 |
| T-1828 | db | `connection_grant_revoke`: in one transaction grant and started consent are gone and one row holds the sealed refresh token under its record (the access token without one); `not_configured` and `nothing_to_revoke` queue nothing; the administration cannot read the sealed column; `Resolve` after the commit is `ErrConsentRequired` on every instance | 2 |
| T-1829 | db | The sender: `token`, `token_type_hint` and the application's client authentication, to the revocation address; a `200` deletes the row and writes `revoked` in one statement; the fake provider then refuses the token; a disabled application still sends | 2 |
| T-1830 | db | Attempts: `503`, `429` and an unreachable service are tried again at the steps of §5.5 (timestamps moved), three times, then `gave_up`; `400` or `401` is `refused` at once (`invalid_client` marks the application); a token that does not open, an application without its revocation address: `gave_up`; **after each ending the row does not exist** | 2 |
| T-1831 | db | Two senders on one database send each row once; a sender that dies holding a lease is replaced after it; a sender that stalls past its lease counts and ends nothing; with a service that never answers a second sender still sends the other rows in time | 2 |
| T-1832 | api | Deleting a connection with a consent queues the revocation, sent after the connection is gone, with its name in the audit row; one of another type or without a grant queues nothing | 2 |
| T-1833 | db | What sends nothing: a change of settings, a replaced consent, a failed consent, the tenant's erasure (queued rows deleted unsent), the application's deletion (the cascade, no audit row), `invalid_grant` | 2 |
| T-1834 | db | The worker's job: a queued revocation older than fifteen minutes is deleted, for an active and a suspended tenant, unsent and unaudited, and a younger one stays; a grant whose application changed version is deleted, one at the current version stays; worker only | 2 |

| ID | Kind | What it proves | |
|---|---|---|---|
| T-R165 | repo | Under the module, `Reveal` is called by `connection.CheckSecret`, the injecting function of `call` and the functions of `oauth` that write a request (second: and a challenge); `vault.NewUnsealer` is named by `call` only, `vault.NewSealer` by `Register` and `call`; `oauth` (second: and `application`) import neither the store nor the vault | 1, 2 |
| T-R166 | repo | The lists in the code are those of ADR 0100 and of the guide, name for name: scheme types, failure classes, statuses, codes; second: refused parameter names, outcomes of a return and of a revocation | 1, 2 |
| T-R167 | repo | The ownership map has the new packages and the module's tables (second: `organization_secret` under the kernel); the module's statements name its tables, `tenant` and the kernel's functions only; its definer functions are in the lint's list; nothing under `internal/kernel` names the module or its tables; migration 0031 names no event type | 1, 2 |
| T-R168 | repo | The record: ADR 0100 exists, is in the index, names BRK-10 and the decisions of its half (first: D-20 to D-25, D-28; second: also D-3, D-4, D-6, D-8, D-14, D-15, D-30); the amended ADRs name it; the references have what the half added; the guide has the states (second: the applications, the consent, the revocation); second: the epic file is corrected (§12) | 1, 2 |
| T-R169 | repo | The kernel's lists of an organization's sealed values (retire, erase, the pass, the move's list, the recovery script) all name `organization_secret`; a table referencing `organization_kek` that none of them names fails | 2 |

### Changed tests of earlier sprints

The counted values are in plan.md, "Expected values by half".

| Test | Change |
|---|---|
| T-1648, T-1650 | The list of types and of statuses; `Status` is `StatusOf` |
| T-1653, the role golden, the permission reference | Second: seven permissions of the module, two of the organization scope |
| T-1654, T-R152, T-R153, T-R163 | The module's tables, query files, event type and packages |
| T-1655, T-R154, the tests of merged migrations | Where the list ends and the probe's number |
| T-1656, T-1657 | The spec has the new tables, columns and definer functions |
| T-1660, T-1669, T-1700 | The guard and the discard cover `token_url`, `client_id`, `client_auth`; T-1700 holds with the replaced functions |
| T-1684, T-1685, T-1593, T-1610's like for the broker | The eraser and the move with the new tables; second: the module's part has an organization table |
| T-R156, T-R161 | T-R165 is this test, extended |
| T-1746, T-R162, T-R164 | The number of codes |
| The kernel's tests of `organization_kek_retire`, `organization_erase`, the rewrap pass and the move's secrets | Second: hold with the replaced bodies; gain the cases of T-1815 to T-1817 |
| The tests that list event types (`test/repo/events_test.go`), log lines, instruments, configuration keys, problem codes, operations, statuses, audit actions | Extended by the new entries of the half, never loosened |
| The tests of L-24 (`test/isolation/lint_rolling_test.go`) | Gain the cases of the fourth amendment |

### Requirement coverage

| Requirement | Tests |
|---|---|
| BRK-10: the two grants | T-1750 to T-1760, T-1768, T-1777, T-1793, T-1801 |
| BRK-10: kept under BRK-02, never read back | T-1763, T-1773, T-1779, T-1788, T-1813, T-1814, T-1819, T-1828, T-1804 |
| BRK-10: serialized across replicas; the replaced refresh token | T-1779 to T-1782, T-1784, T-1799, T-1802 |
| BRK-10: a readable state, a stable code, an event | T-1754, T-1766, T-1773, T-1783, T-1787, T-1789, T-1826, T-1801 |
| BRK-10, BRK-05: the addresses and the egress guard | T-1751, T-1752, T-1800 |
| The application of an organization and its isolation (TEN-08, ORG-06) | T-1818 to T-1827 |
| The secret of an organization that a module owns | T-1812 to T-1817, T-R169 |
| The return | T-1764, T-1771, T-1792 to T-1798, T-1803 |
| The revocation | T-1770, T-1799, T-1828 to T-1834 |
| BRK-07, AUD-01, VLT-14 | T-1765, T-1774, T-1804, T-1805 |
| BRK-08 | T-1768 to T-1776 |
| Lifecycle invariants | T-1762, T-1808, T-1815 to T-1817, T-1834 |

## 10. Definition of done for this sprint

For each pull request:

- Every test of §9 of its half passes, with the first-half cases of those marked "1, 2"; `make check
  generate-check secrets` pass; `make test-upgrade` passes from v0.5.0; the CI-only suites are green.
- Its tables are in the isolation harness; its operations are in the cross-tenant or cross-organization test and
  the role matrix; the canary T-1804 and the fuzz seeds pass.
- `llm-gateway` has no changed non-test file; no released migration changed; the kernel changed in migration
  0031 and the lint (first), in migration 0033, the vault, the rotation and the move (second), and in nothing
  that names the module.
- ADR 0100 and the amendments of the half are merged with status `proposed`; the guide, the references and the
  ownership map are current; the OpenAPI document and the generated code agree.
- **After the first, nothing of the second is on `main`**: no stub, constant, column, permission, key, value of
  a closed list or sentence of a document that only the second uses (plan part 1F checks it).

At the second: the epic file is corrected (§12) and §13 "As built" is written.

## 11. Consequences for later sprints

- **15.4 (lifecycle and proof).** Gains: the grant's metadata in the export kind of a connection; the check of a
  tenant bundle's sealed values covers `connection_grant`; the proofs against a real authorization server for
  both grants and for the revocation; the user documentation; the organization's declarative member for
  applications; the organization's view of the connections that use an application, with the oversight already
  planned (permission ranks from 1190).
- **Epic 10.** The threat model gains the return of the consent (§5.6), the addresses Pandokos dials (§5.10) and
  what a tenant can do with its organization's application (§5.3); the two fuzz targets join the continuous
  fuzzing; the residuals of §5.5 to §5.7. Issue 189 gains: a module's migration writes the kernel's
  `audit_event` and `outbox_event` through definer functions of its own; the kernel's two secrets of an
  organization could move to `organization_secret`, and its six lists become one.
- **Epic 16 and later modules.** An event type is a schema file and a trigger in the module's migration. A
  secret of an organization is a row of `organization_secret` with the module's purpose and a foreign key to it:
  nothing of the kernel changes. This replaces what sprint 13.4 (§11) said.
- **After 1.0, only on a need:** an application on a private network; extra parameters of the token request; a
  job that renews unused connections; an event of the organization; an application of the platform; a revocation
  for a change of settings or at the deletion of a tenant.

## 12. Risks and open points

### What was verified in the code

- The administration role cannot read `connection_credential.sealed` (migration 0028), and nothing of the
  module's administration holds an unsealer.
- **In 0028** the trigger `connection_guard` (before insert or update) runs the kernel's `pandokos.row_guard()`;
  the module's function `pandokos.connection_guard()` is behind the trigger `connection_destination` (before
  update only); `connection_credential_parent()` compares five columns seen and held. `base_url` is `NOT NULL`,
  and its two checks pass a null.
- **The organization's key in a tenant's session.** `tenant_organization_kek(p_version)` (migration 0021) is a
  definer function the three roles execute in a tenant's session; the keyring unwraps a tenant's data key with
  it. `OpenOrganizationSecret` reads the key through the organization's session instead, so opening a secret of
  the organization for a tenant needs the new function and a new method, and no new key material.
- **The form of an organization's secret** (`vault/orgsecret.go`): `0x04`, the version, AES-256-GCM; the
  associated data has the organization, a purpose and the version, and **no record**: hence `<purpose>#<id>`.
  The kernel's handlers call `EnsureOrganizationKey` in a platform transaction before they seal
  (`admin/organization_events.go`).
- **The six places** of §5.2 were read; in `move/rewrap.go` the entry of `organizationSecrets` has column
  positions and a **constant** purpose, so it needs two more positions; the columns go in `checkColumns`
  (`move/conn.go`).
- **A platform principal does not reach an organization's routes**: `decideOrganization` denies when the
  principal has no organization (`authz/authz.go`). A handler opens the organization's session with
  `db.WithOrganization` after checking that the path names the caller's own organization; the gateway's helper
  for that is private, so the module writes its own; the audit row is `audit.RecordOrganization`.
- **The isolation lint.** L-11 fires only for a reference to a tenant-scoped table, so the foreign key from
  `connection` to the application has no finding; L-25 wants the organization tables listed; L-24 treats what
  migrations above `compatible-from` created as new, so the module's migrations may change the tables and
  functions of 0028 and 0030; `widensCheck` covers `col IN (…)` only, not the check of 0017.
- **Caches.** `notify_vault` sends `vault:<tenant>`; `notify_organization('<column>')` (migration 0021) sends
  `organization:<id>`; the resolver of 15.2 drops a tenant's entries on the first and everything on a payload it
  does not know, the second included. `cache.credential_ttl` is 30 s by default, 60 s at most.
- **The egress.** With `upstream.proxy.url` set the public class may dial a private address through the proxy,
  and a host name passes `CheckAddress`; today's instance tests of the broker use private connections only.
- `vault.Sealer` seals under the tenant's one data key version and also returns a fingerprint and a hint, which
  a grant does not keep. The gateway role reads `tenant_data_key` and cannot insert it.
- No role may insert into `outbox_event`: events are written by definer triggers (migration 0017, T-R81). The
  gateway role cannot insert into `audit_event`; `record_token_auth_failure` (migration 0022) is how it audits.
- v0.5.0 is schema 27 and knows no table of the broker; the module's gate is `UpgradeCompleted`.
- Two large providers, on their public pages (2026-12-22): one gives a refresh token only with a parameter and
  only at the first consent, unless the consent is asked again; its refresh tokens end after 7 days while the
  application is in test mode, after six months without use, and beyond 100 per account and client; an ended
  one is `invalid_grant`. The other needs a scope for it, returns a new refresh token at every renewal and keeps
  the old one valid. Both take the client secret in the body, give `expires_in` as a number, and may grant
  scopes other than those asked.

**Not verified:** RFC 7009 and what each provider's revocation ends were not read again; what the caches of
other modules do on `organization:<id>` (the payload is the kernel's own, sent today when an organization's
state or keys change).

### In the epic file, in 13.4, in 15.1 and in 15.2

- The epic and BRK-10 say the authorization address is "reached through the egress guard". Pandokos never dials
  it: the browser does. Part 2E corrects the epic's wording.
- The epic says renewal happens "on the provider's refusal of an expired one" (the call cannot be replayed: the
  token is renewed for the calls that follow, D-24), that the event tells "that a new consent is needed" (it
  also tells that the client was refused), and that connections "belong to a tenant" with nothing of an
  organization in the module. Part 2E corrects the three.
- 13.4, §11, planned a line per module secret in the kernel's functions and in the rewrap pass:
  `organization_secret` replaces that plan (D-6).
- 15.1 said a connection always has a base address of its own, and that the module "has no organization-scoped
  table and no secret of an organization"; its §5.8 and D-16 left the module's first event type to this sprint
  without seeing that the list of types is also a check of the database.
- 15.2, D-22, says no credential is used for a call that has no row. A renewal uses a client secret before the
  row of the call that asked for it (§5.7, "Attribution"). Its §5.6 announced "the code" of a failed renewal:
  there are two.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | A replaced refresh token is lost and a person must consent again | The lease, the fenced settle, the retry (T-1779 to T-1782, T-1802); one window, stated |
| R-2 | The authorization address of a start reaches the wrong person | Ten minutes, one use; the caller binds it; the audit rows; the revocation |
| R-3 | The return is an unauthenticated entry on the data plane | The form first; a redirect only for a known state; sixteen at a time; the operator publishes one path |
| R-4 | An endpoint attacks the process or the network | §5.10; T-1759, T-1800 |
| R-5 | The second pull request changes the kernel's vault, rotation and move | Reviewed alone; its own tests (T-1812 to T-1817, T-R169) |
| R-6 | A secret of an organization is opened in a tenant's session | One definer function bound to the session's tenant and a purpose; T-1814, T-1822 |
| R-7 | A wrong secret on an application fails every tenant that uses it | `client_refused_at`; one request per connection per backoff step; one object to repair |
| R-8 | An organization ends every consent without meaning to | The guide names the members before the change; the answer and the audit row say it. Accepted by the maintainer (decision 16) |
| R-9 | A revocation ends more than was asked, arrives after a new consent, or is not delivered | A consent empties the queue of its application; five minutes; the copy in Pandokos is destroyed in every case; the audit log; the guide |
| R-10 | Every tenant of an organization sees and may use each of its applications | The model (decision 15): two customers kept apart at a provider are two organizations |

### The decisions, as tracked

What the maintainer was asked, what he decided and why. All on 2026-12-22 (17 and 18 before the second half started).

| # | Question | Decision |
|---|---|---|
| 1 | Which listener receives the return of a consent? | The data plane, `/-/oauth/callback`: the exchange opens a secret |
| 2 | What binds the browser that returns to the person who was meant to consent? | The caller does, Pandokos nothing; the guide gives the three steps and says to revoke on a mismatch |
| 3 | May the caller choose where the browser goes after the return? | Yes, per start |
| 4 | A permission of a tenant for the consent? | No: `connection:rotate` starts, `connection:delete` revokes |
| 5 | Which changes discard what? | One rule for what the broker obtained, 15.1's for the tenant's own secret (D-11) |
| 6 | Whose is the client of the authorization-code grant? | **Changed by the maintainer: the organization's, and only the organization's**, several per organization; client credentials stay the tenant's (note below) |
| 7 | Renewal on demand only, or also by a job? | On demand only |
| 8 | What happens at a `401` of the API? | Returned as it is, the token marked, no replay |
| 9 | Revocation at the service when a consent is revoked? | **Changed by the maintainer: yes** (note below) |
| 10 | One pull request? | Two, of this one sprint number |
| 11 | An application that connections name: delete it? | Refused; disabling is the stop. Calls are refused within seconds, the consents are kept, the message lists no tenant |
| 12 | Does an application bound the base addresses of its connections? | **Changed by the maintainer: it holds the base address itself** (note below) |
| 13 | Where are the scopes? | **In the application**, as a consequence of 12: the connection names the application and has an access list |
| 14 | Who is told that a renewal failed? | The tenant, always, by its event; the organization sees `client_refused_at` on its application, cleared by the next success. No event of the organization |
| 15 | May an application be limited to some tenants of its organization? | **No** (note below) |
| 16 | Must a change that ends every consent of an application be confirmed by the caller (`void_consents`)? | **No**, against the proposal: it is carried out at once and the answer says it |
| 17 | What does a tenant read of its organization's applications? | The name, the description, `enabled`, the base address and the scopes, as designed (D-9) |
| 18 | Is the automatic cleaning of what is left behind done by the worker, as designed (§5.11)? | Yes, as designed |

Decided by the design and its review, without a question to the maintainer: a private API is not served through
an application, and an application has no private mark; the kernel's check of event types is replaced, not
extended (D-28); the token request takes no extra parameter; a module's secret of an organization is a row of a
kernel table (D-6); applications enter the organization's declarative document in 15.4; the explicit revocation
and the deletion of a connection tell the service, and nothing else does; the gateway role sends revocations,
from a queue.

**Decision 6.** The first draft kept the client identifier, its secret and the two addresses in each connection,
and asked whether the same secret copied into many tenants' connections was acceptable. The maintainer's answer:
it is the wrong place. The application is registered at the external service by the **organization**, because
that is where one identifies which organization or service the tenants are using; not by each tenant, and not by
the platform. Verified: every tenant has exactly one organization and never changes it; the gateway role already
reaches its tenant's organization key in a tenant's session; a module may own organization tables and
permissions. Why it holds: a rotation of the client secret is one write; the redirect address is registered once
per application; and what the organization holds is an identity, which opens no data without a person's consent.

**Decision 9.** The first draft destroyed the copy in Pandokos and left the authorization at the service. The
maintainer asked that the service be told too, without the revocation ever waiting for it or failing because of
it, and that a consent replaced by a new one never revoke the old one, since some providers then end the new one
as well. What follows from the roles: the administration cannot open a token, so the transaction hands the
sealed token to a queue and the data plane sends it. The review shortened the queue to five minutes and made a
new consent empty it, for the same reason.

**Decisions 12 and 13.** The draft proposed that an application might list the base addresses its connections
may use. The maintainer did not see why the tenant should choose at all: the organization was given the duty to
register the application at the provider, so it also registers the endpoint to call — the endpoint itself, not a
list of allowed ones. It is not the tenant's to decide the endpoint. The scopes follow by the same reasoning.
What it removes: a tenant can no longer point a consented token at a server of its own, the discard rules of the
second type shrink to one line, and the mix-up threats leave the tenant's reach entirely. What it costs: one
application per endpoint and set of scopes, and a change of either ends every consent.

**Decision 15.** The review found that any tenant can see and use every application of its organization, and
proposed an optional list of tenants on the application. The maintainer refused the list: an application is
always for all the tenants. A tenant that wants such a privilege of its own wants in truth to operate as an
organization, and that is not admitted inside one: it is given its own organization. So this is the model and
not a residual; several applications of one organization are for several services or sets of scopes, and the
guide says that every tenant of the organization sees their names.

### The requirement

BRK-10 is not edited by the sprint. The wording **proposed to the maintainer**, for its first sentence: "… (OAuth 2.0:
the grant in which a person consents once, through an application that the tenant's organization registers; and the
grant with the tenant's own client credentials)", and at the end: "Revoking a consent destroys it in Pandokos and tells
the provider where the application says how". Accepted on 2026-12-23, with the authorization address corrected: the
person's browser opens it.

## 13. As built

### The first half: client credentials

Built as §5 designs it (kernel migrations `0031` and `0032` with the module's), with these differences.

| # | What is different | Why |
|---|---|---|
| 1 | The schema of the event is `events/connection.renewal_failed.v1.schema.json`; `0031` refuses an empty type | The form of the other schema files; an empty string is no type |
| 2 | The observer of the token client returns a function that reports `request_id` and whether the result was settled | The line `token request` is written when both are known |
| 3 | A result that is not stored is not used: the row is resolved once more, then `renewal_failed` | A token obtained before a change of settings may belong to settings that are no longer valid |
| 4 | A first token is fenced by the lease too, and every result by the client secret that was used | An empty record names nothing to compare |
| 5 | A client secret that the key service does not open is `503 unavailable` with no failure recorded and the lease given back | A key outage is not a failure of the provider |
| 6 | A change of scopes alone is a declarative `update`, not a conflict, and the scopes compare as a set | A plan refuses only what would discard what a person must give again |
| 7 | A renewal that ends without a token serves the stored one only if it is valid at that moment; a resolver without the token client, sealer and timeout takes no lease | A token that ended during the wait must not be presented |
| 8 | A refused token that another instance already marked or replaced is dropped from the cache of the instance that saw the `401`; a mark that changed no row drops nothing | With several instances the stale entry stayed until it expired |
| 9 | A token obtained but not storable is `503 unavailable`, then `502` until the lease ends | §5.7 says nothing of the calls in between |

### The second half: applications of an organization, consent, revocation

Built as §5 designs it (kernel migration `0033`, module migration `0034`, seven operations, two permissions, the
return on the inference listener, the sender of revocations and the worker's job), with these differences.

| # | What is different | Why |
|---|---|---|
| 1 | The return stores nothing (`connection_changed`) when the grant was revoked, or written by another consent, since the statement that took the consent, which also reads the grant (§5.5 fenced only the settings and the application's version) | A return already taken when the tenant revoked stored a new grant: a revocation must end what it answered for |
| 2 | With **no** earlier grant, a revocation during the exchange still answers `409 invalid_state` and the consent completes | There is nothing to revoke and nothing to compare. Accepted and documented; a stop from outside the tenant is left to 15.4 |
| 3 | `SettleGrant`, `FailGrant` and `DropGrantTokens` are also fenced on the application's version | A change of the application voids the grant: a result obtained before it must neither be stored nor mark or delete anything |
| 4 | A queued revocation is attempted again no sooner than 1 and then 4 minutes after it was queued | The steps of 1 and 3 minutes of the plan could not satisfy the frozen test |
| 5 | A key service or a database that does not open a queued token counts as an attempt; a record that cannot be decrypted is `gave_up` at once | A row must end: the first may pass, the second cannot |
| 6 | The interface of the applications has a method that returns the client secret | A module may not call `OpenSecret` (T-R143) |
| 7 | The worker has one job of the module, and there are 89 instruments | T-1686 counts them |
| 8 | A token request's report says whether the refresh token was replaced, and a revocation answered `200` writes its `token request` line too | Without it a successful revocation left no line |
| 9 | The hygiene job runs every 5 minutes and drops revocations older than 15 | As §5.11 has it |
| 10 | The log reference and the failure reference gained rows | The design's table of the configuration said no new line; the lines of the return, of the revocations and of the job are needed to operate them |
| 11 | The revocation functions go through the tenants one scope at a time, the list of the tenants with applications is an invoker function, and the guard of a connection's application checks only inside a tenant's scope | The schema lint refuses a policy for the owner on tenant tables (L-09); an import writes with no tenant scope |
| 12 | A refresh that keeps its refresh token seals it again when the data key of the new access token is another | One `key_version` covers both sealed values |
| 13 | The state carries the tenant's identifier and the return takes the consent in that tenant's session, with `SELECT` and `DELETE` on `connection_consent` for the gateway role and no definer function; a suspended tenant gets the answer of an unknown state | The function looped over every tenant for a request that nobody authenticates |
| 14 | An application has `secret_version`, which the administration grows with each write of the secret; the records of a refusal and of a success are fenced on it | A refusal obtained with the old secret marked the application after a rotation |
| 15 | The sender puts back and ends a queued row only on the lease it took | A stalled sender counted and ended for the next one, and could pass three attempts |
| 16 | No `Retry-After` on a return whose state is spent; the JSON answer says to start the consent again. The caller's return query is kept as given | A retry of the return cannot work |
| 17 | `expires_at` of a started consent is on the database's clock; a replaced consent notifies the other instances; the opening of the verifier and of the queued token is bounded; an error of the key service is not logged on the return | Review of the second half |

Residuals, all in ADR 0100, found while building:

- **A holder back after its lease** stores its result only before the other instance processes `invalid_grant` for the
  replaced refresh token; in the other order both tokens are dropped and a person consents again (T-1782).
- **The revocation during a first consent** of row 2.
- **A revocation during a refresh that replaces the refresh token** tells the provider of the replaced one (§5.5).
- A consent that starts or completes deletes the tenant's queued revocations for the application **with no audit row**:
  §5.5 lists three endings without one, this is a fourth.

The walk over the tenants that stays is in background work only. Measured on one organization with an application and
1000 tenants, on the development machine, with nothing due: `connection_revocation_take` (each gateway, every 15
seconds) 29 to 44 ms, `connection_hygiene` (the worker, every 5 minutes) 27 to 29 ms; the take of a consent, the
whole transaction, about 1 ms. The two grow with the number of tenants of organizations with an application.
