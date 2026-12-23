# Sprint 15.3 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. This plan adds the contracts (signatures, SQL, keys) and the
  order of work; where the two disagree, sprint.md wins and the disagreement is reported.
- **Two halves, two pull requests.** The first half is parts 1A to 1F on the branch `sprint/credential-s3`. The
  second half is parts 2A to 2F on the branch `sprint/credential-s3b`, which the orchestrator creates from `main`
  after the first is merged. Each part is run by an agent that reads sprint.md, this file and the rules below,
  and nothing of an earlier conversation.
- In sprint.md **[1]** and **[2]** say which half delivers what. **The first half puts on `main` nothing that
  only the second uses**: no stub, constant, column, permission, configuration key, value of a closed list or
  sentence of a document.
- The names of objects of earlier migrations were read in 0017, 0021 to 0023, 0027, 0028 and 0030 (§12); read
  them there again before replacing them.

## Rules for the implementer

The orchestrator's rules for every agent apply as they are: commits signed and signed off in the maintainer's
name with no other trailer and no mention of a tool; no push, branch, merge or rebase; the secret scan (values
built at run time, never an allowlist entry); English, generic, no integrator or provider named, the guide
included; which tests to run while working and before closing a part; never the tests of
`internal/modules/llmgateway/limits`; a clean tree and a short report with the deviations. For this sprint:

1. **Tests first.** Part B of a half writes every test of §9 of that half, confirms each fails for the right
   reason, and commits them alone. Later parts never weaken, skip or delete one; a test that turns out wrong is
   corrected in a commit of its own that says why.
2. **No stop.** Where this plan is silent or wrong: verify in the code, take the most conservative resolution
   that keeps the guarantees of sprint.md, continue, and declare the deviation.
3. The whole suite, `make test-upgrade` and `make vuln` run once per half, in part F. After a change of a
   number or a list, `grep` for the old value under `test/` and in `*_test.go`: tests behind a build tag run in
   CI only. `make generate` after a change of a query file, of the API document or of an event schema; `make
   migrations-sum` after a change of a migration.
4. No non-test file under `internal/modules/llmgateway` changes. Nothing under `internal/kernel` names the
   module or one of its tables.

## Expected values by half

Every counted assertion, new or of an earlier sprint, takes the value of its half. Part 1B writes the middle
column, part 2B the last; these and the added cases of the tests marked "1, 2" are the only assertions the
second half changes.

| What (tests) | On `main` today | After the first half | After the second half |
|---|---|---|---|
| Scheme types (T-1648, T-1750) | 3 | 4 | 5 |
| Statuses (T-1650, T-1754, T-1773) | 3 | 4: `renewal_failing` | 5: `consent_required` |
| Codes of a brokered call, M85 (T-1746, T-1806, T-R162, T-R164) | 14 | 15: `renewal_failed` | 16: `consent_required` |
| Failure classes, `oauth.Classes` (T-1760, T-R166) | — | 6 | 7: `invalid_grant` |
| Values of `connection_grant.failure` besides `''` | — | 6 (the classes) | 8: `invalid_grant`, `expired` |
| Reasons of the event (T-1766) | — | 2: `invalid_client`, `refused` | 4 |
| Grants of M88 and of `token request` (T-1806) | — | 1: `client_credentials` | 4 |
| Permissions of the module (T-1653) | 5 | 5 | 7 |
| Tables of the module, `Tables()` (T-1654, T-R167) | 4 | 5 | 8 |
| Query files of the module | 2 | 3 | 4 |
| Packages of the module added | — | `oauth`, `events` | `application` |
| Event types of the module; of the binary | 0; 3 | 1; 4 | 1; 4 |
| Last migration; the probe (T-1655, T-R154) | 30; 31 | 32; 33 | 34; 35 |
| Migrations added | — | kernel 0031, module 0032 | kernel 0033, module 0034 |
| Schema of `make test-upgrade` | 30 | 32 | 34 |
| Operations of the administration API added | — | 0 | 7 |
| Configuration keys; instruments; log lines added | — | `token_timeout`; M88; `token request` | `public_origin`; M89; none |
| Tables added to the isolation harness | — | `connection_grant` | `connection_consent`, `connection_revocation`, `organization_oauth_application`, `organization_secret` |
| Audit actions added | — | none (`grant_discarded` in four details) | the seven of §5.13 |

---

# First half — client credentials, renewal, states, the event

## Part 1A — The skeleton, reduced to this half

The skeleton is commit `47636f3`, written for the first draft with stubs of both grants. This part is one commit
that removes what belongs to the second half; the suite is as green as before it.

- **Leaves:**
  - `call/callback.go` (the whole file), `Options.Callback` in `call/handler.go`, `ErrConsentRequired` in
    `call/resolve.go`, `CodeConsentRequired` in `call/problem.go`.
  - `oauth`: `GrantAuthorizationCode`, `GrantRefreshToken`, `ClassInvalidGrant`, `NewState`, `HashState`,
    `NewVerifier`, `Challenge`, `AuthorizeRequest`, `AuthorizeURL`, `(*Client).Exchange`, `(*Client).Refresh`,
    `Tokens.Refresh`.
  - `connection`: `TypeOAuth2AuthorizationCode`, `RefusedParams`, `CheckAuthorizationParams`, the fields
    `Scheme.AuthorizationURL` and `Scheme.AuthorizationParams`, `Grant.HasRefresh`, `Grant.ConsentedAt`.
  - `cbadmin.ConsentOptions` and `Options.Consent`; `Options.RedirectURI` of the module and its use in
    `Register`; the line of `test/apitest/apitest.go` that sets it.
  - `config`: `CredentialBrokerOAuth.PublicOrigin`, `CredentialBroker.RedirectURI()`. `telemetry`:
    `(*Metrics).Consent`.
- **Stays:** everything else of the skeleton: the client-credentials stubs of `oauth` with six classes,
  `events`, the scheme's members and functions of `connection`, `RenewalError`, `CodeRenewalFailed`, the
  resolver's options and `Refused`, `TokenTimeout`, `TokenRequest`, the ownership entries.
- Commit: `credential-broker: the skeleton keeps the client-credentials half`.

**Run:** `./internal/modules/credentialbroker/... ./internal/config/ ./internal/telemetry/ ./internal/server/
./test/apitest/... ./cmd/...`.

## Part 1B — Tests of the first half (written first, failing, committed alone)

Every test of §9 marked 1, and the first-half cases of those marked "1, 2", with its ID in the comment above
the function; the changed tests of earlier sprints at the values of "after the first half". A test that already
passes on the skeleton is wrong or proves nothing: report it.

The stash "s3 part B interrupted" holds tests of the first draft for `connection` and `oauth` (T-1750 to T-1760, with the fuzz seeds) and the fake provider's new grants
(`test/fakeidp/grants.go`): take from it, after reading each test against its row of §9 as it is now, what
concerns client credentials. Do not drop the stash: `oauth/authorize_test.go` and the fake provider's refresh
and revocation are for part 2B.

Each test goes next to what it tests: `connection/oauth_test.go`, `oauth/token_test.go`,
`migrations/renewing_test.go`, `cbadmin/oauth_test.go`, `call/renew_test.go`, `call/handler_oauth_test.go`,
`test/instance/broker_oauth_test.go`, `test/repo/broker_oauth_test.go`; the kernel's in
`internal/kernel/store/migrations` and `test/isolation`.

- **`test/fakeidp`** gains: at `/token` the grant `client_credentials`; the fields `ExpiresIn any` (a number, a
  string, `nil` for absent) and `GrantedScope string`; the method `TokenRequests() []url.Values` (the forms
  received, with the `Authorization` header as a pseudo-member) and `Reset()`. Its existing tests pass unchanged.
- "Another replica" is a second resolver on the same database. A slow or held provider is `fakeidp.TokenDelay`.
  Time is moved as §7 says: by updating the row's timestamps as the owner. The failing sealer of T-1781 is a
  type of the test.
- T-1804 builds its canaries at run time and searches with the helpers of T-1743. T-R166 reads the lists from
  the code and looks each up in `docs/adr/0100-*.md` and `docs/operations/connections.md`.
- Commit: `credential-broker: the tests of the client-credentials grant and of renewal`.

**Run:** the packages of the table compile (`go vet`), and each new test fails with "not implemented", a
missing relation or a wrong value, not with a compile error or a panic.

## Part 1C — Implementation

### 1C1. Kernel: the event types a destination names (migration 0031)

**`internal/kernel/store/migrations/sql/0031_event_types.sql`**, the kernel's header form (as 0029),
`compatible-from 27`, one statement:

```sql
ALTER TABLE pandokos.event_destination
    DROP CONSTRAINT event_destination_event_types_valid,
    ADD CONSTRAINT event_destination_event_types_valid CHECK (
        cardinality(event_types) <= 16 AND array_position(event_types, NULL) IS NULL
        AND array_to_string(event_types, ' ') ~ '^(io\.pandokos\.[a-z][a-z_]*(\.[a-z][a-z_]*)+\.v[1-9][0-9]?( |$))*$');
```

The comment says why: the list of types is the modules' declaration, validated by the administration. A like
check on the organization's webhook table lists the kernel's own types and stays.

**L-24, fourth amendment** (`test/isolation/lint.go`, next to `widensCheck`): one `ALTER TABLE` that drops and
adds the constraint named `event_destination_event_types_valid` is allowed below `compatible-from` when the new
definition contains `cardinality(event_types) <= 16` and no `<@`. By name, as `widensReservedNames`.

**The probe**: `git mv test/probe/sql/0031_probe.sql test/probe/sql/0033_probe.sql`; the number in
`internal/kernel/module/migrations_test.go` and wherever `grep -rn '0031_probe\|, 31\b' test internal` finds it.
`make migrations-sum`.

- Commit: `kernel: the event types a destination names are the modules' declaration`.

**Run:** `./internal/kernel/store/... ./internal/kernel/module/ ./internal/kernel/admin/ ./test/isolation/`.
Green: T-1767.

### 1C2. Module migration 0032, the statements, the lifecycle

**`internal/modules/credentialbroker/migrations/sql/0032_renewing_credentials.sql`**, header as 0030 with
`compatible-from 27`. In order:

```sql
ALTER TABLE pandokos.connection
    ADD COLUMN token_url text, ADD COLUMN client_id text, ADD COLUMN client_auth text,
    ADD COLUMN scopes text[] NOT NULL DEFAULT '{}',
    ADD COLUMN settings_version integer NOT NULL DEFAULT 1,
    DROP CONSTRAINT connection_scheme_valid,
    ADD CONSTRAINT connection_scheme_valid CHECK (scheme IN ('api_key_header', 'bearer', 'basic',
        'oauth2_client_credentials')),
    DROP CONSTRAINT connection_scheme_members,
    ADD CONSTRAINT connection_scheme_members CHECK (
        (header_name IS NOT NULL) = (scheme = 'api_key_header') AND (username IS NOT NULL) = (scheme = 'basic')
        AND (token_url IS NOT NULL) = (scheme = 'oauth2_client_credentials')
        AND (client_id IS NOT NULL) = (scheme = 'oauth2_client_credentials')
        AND (client_auth IS NOT NULL) = (scheme = 'oauth2_client_credentials')
        AND (scheme = 'oauth2_client_credentials' OR cardinality(scopes) = 0)),
    ADD CONSTRAINT connection_oauth_valid CHECK (
        (client_auth IS NULL OR client_auth IN ('basic', 'post'))
        AND (client_id IS NULL OR (octet_length(client_id) BETWEEN 1 AND 512 AND client_id ~ '^[\x20-\x7e]+$'))
        AND (token_url IS NULL OR (octet_length(token_url) <= 2048 AND token_url ~ '^https?://[^?#@\s]+$'
                                   AND (private OR token_url LIKE 'https://%')))
        AND cardinality(scopes) <= 64 AND array_position(scopes, NULL) IS NULL);
GRANT INSERT (token_url, client_id, client_auth, scopes), UPDATE (token_url, client_id, client_auth, scopes)
   ON pandokos.connection TO pandokos_admin;
```

The fine validation is the Go code's; the checks are the floor.

**The two guards of 0028**, replaced with `CREATE OR REPLACE`, keeping what they do:

- `pandokos.connection_guard()` (the function of the trigger `connection_destination`, before update; the
  trigger named `connection_guard` runs the kernel's `row_guard()` and is not touched):

```sql
    v_secret boolean := (NEW.base_url, NEW.private, NEW.scheme, NEW.header_name, NEW.username, NEW.token_url,
                         NEW.client_id, NEW.client_auth) IS DISTINCT FROM (OLD.base_url, …the same of OLD…);
    v_grant  boolean := v_secret OR NOT (NEW.scopes <@ OLD.scopes AND NEW.scopes @> OLD.scopes);  -- a set
    …  -- the name is immutable, as today
    IF v_secret AND EXISTS (SELECT 1 FROM pandokos.connection_credential c
                             WHERE c.tenant_id = OLD.tenant_id AND c.connection_id = OLD.id) THEN
        RAISE … USING ERRCODE = 'check_violation', CONSTRAINT = 'connection_credential_bound';
    END IF;
    NEW.settings_version := OLD.settings_version + v_grant::integer;            -- whatever the statement set
```

- `pandokos.connection_credential_parent()`: `seen` and `held` read the same eight columns.

No role is granted insert or update of `settings_version`. Then `connection_settings_changed()`, a row trigger
`AFTER UPDATE ON pandokos.connection WHEN (NEW.settings_version <> OLD.settings_version)`: `DELETE FROM
pandokos.connection_grant WHERE tenant_id = NEW.tenant_id AND connection_id = NEW.id`. Only the administration
updates a connection and it holds delete on the grant, so the function is not a definer function.

**`connection_grant`**: the columns of §5.4 that are not marked [2], and

```sql
    PRIMARY KEY (tenant_id, connection_id),
    FOREIGN KEY (tenant_id, connection_id) REFERENCES pandokos.connection (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT connection_grant_access CHECK ((access_id IS NULL) = (access_sealed IS NULL)
        AND (access_id IS NULL) = (access_obtained_at IS NULL) AND (access_id IS NOT NULL OR access_expires_at IS NULL)),
    CONSTRAINT connection_grant_key CHECK ((key_version IS NOT NULL) = (access_id IS NOT NULL)),
    CONSTRAINT connection_grant_failure CHECK (failure IN ('', 'invalid_client', 'refused', 'status',
        'unreachable', 'answer', 'egress') AND (failure = '') = (failed_at IS NULL) AND failures >= 0),
    CONSTRAINT connection_grant_lease CHECK ((lease_token IS NULL) = (lease_until IS NULL)),
    CONSTRAINT connection_grant_scope CHECK (octet_length(scope) <= 16384)
```

Row-level security, `tenant_isolation`, `tenant_open` and the `updated_at` handling as `connection_credential`
in 0028. Grants: `pandokos_gateway` select, insert, update, delete; `pandokos_admin` select of every column but
`access_sealed`, update `(failure, failed_at, failures, retry_at)`, delete.

**The event**: `connection_grant_event()`, a definer function in the L-22 form, trigger `AFTER UPDATE OF failure
ON connection_grant FOR EACH ROW WHEN (NEW.failure IN ('invalid_client', 'refused') AND NEW.failure IS DISTINCT
FROM OLD.failure)`: one `outbox_event` in the form of `limit_event_outbox` of 0017 (the sequence reserved the
same way), type `io.pandokos.connection.renewal_failed.v1`, subject the connection's id, data `connection_id`,
`connection_name`, `grant` (`client_credentials`), `reason`, `failed_at`.

**Notification**: `CREATE TRIGGER connection_grant_notify AFTER DELETE ON pandokos.connection_grant FOR EACH
ROW EXECUTE FUNCTION pandokos.notify_vault()`. Nothing on insert or update.

**`queries/sql/grants.sql`** (every statement in a tenant's session; `make generate`):

| Name | Role | What |
|---|---|---|
| `GetConnectionForCall :one` (replaces 15.2's, in `calls.sql`) | gateway | adds the new columns of `connection`, `LEFT JOIN connection_grant g ON g.connection_id = c.id AND g.settings_version = c.settings_version` with every column of `g` but the lease token, and `now() AS db_now` |
| `DeleteStaleGrant :exec`, `TakeGrantLease :one`, `SettleGrant :execrows` | gateway | below |
| `FailGrant :execrows` | gateway | `failure = $2`, `failed_at = now()`, `failures = failures + 1`, `retry_at = now() + $3::interval`, the lease cleared; `WHERE connection_id = $1 AND lease_token = $4` and the client secret used (`connection_credential.id`) is still stored |
| `LockGrant :exec`, `ReleaseGrantLease :exec` | gateway | the row `FOR UPDATE` before a settle or a fail, in their transaction, so that the next statement sees a secret written meanwhile; the lease cleared `WHERE lease_token` is the holder's, when no row was taken or the secret did not open |
| `RefuseGrantToken :execrows` | gateway | `access_expires_at = now() WHERE connection_id = $1 AND access_id = $2 AND access_obtained_at <= now() - interval '60 seconds'` |
| `DeleteConnectionGrant :execrows`, `ClearGrantFailure :execrows` | admin | revoking the client secret; writing it (`failure = ''`, `failed_at`, `retry_at` null, `failures = 0`) |
| `GetConnectionGrantView :one` | admin | the columns of the view, joined on the settings version, with `now()` |

```sql
-- name: DeleteStaleGrant :exec
DELETE FROM pandokos.connection_grant g USING pandokos.connection c
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid AND c.id = g.connection_id
   AND g.settings_version <> c.settings_version;

-- name: TakeGrantLease :one
INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, lease_token, lease_until)
SELECT c.tenant_id, c.id, c.settings_version, sqlc.arg(lease)::uuid, now() + sqlc.arg(hold)::interval
  FROM pandokos.connection c WHERE c.id = sqlc.arg(connection_id)::uuid
ON CONFLICT (tenant_id, connection_id) DO UPDATE
   SET lease_token = EXCLUDED.lease_token, lease_until = EXCLUDED.lease_until
 WHERE (pandokos.connection_grant.lease_until IS NULL OR pandokos.connection_grant.lease_until <= now())
   AND (pandokos.connection_grant.retry_at IS NULL OR pandokos.connection_grant.retry_at <= now())
RETURNING settings_version, key_version, access_id, failures;

-- name: SettleGrant :execrows
UPDATE pandokos.connection_grant g
   SET key_version = sqlc.arg(key_version), access_id = sqlc.arg(access_id), access_sealed = sqlc.arg(access_sealed),
       access_obtained_at = now(), access_expires_at = now() + sqlc.narg(lifetime)::interval,
       scope = COALESCE(sqlc.narg(scope), g.scope),
       failure = '', failed_at = NULL, failures = 0, retry_at = NULL, lease_token = NULL, lease_until = NULL
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid
   AND g.settings_version = sqlc.arg(settings_version)
   AND g.access_id IS NOT DISTINCT FROM sqlc.narg(used_access_id)::uuid;
```

`DeleteStaleGrant` and `TakeGrantLease` run as **two statements of one transaction**, in that order.
`TakeGrantLease` returns no row when another holder has the lease or the backoff is running; a row whose
`settings_version` is not the one the caller read means the connection changed under it: the caller releases
nothing and resolves once more from the read. The fence of the settle is the access record that was used (null
the first time) and the settings version, not the lease (but for a first token); and the client secret that was
used is still the stored one.

**`connections.sql`**: the `status` CASE of the list and its filter gain `renewal_failing`, by the rules of
§5.8, with a `LEFT JOIN` on the grant at the settings version.

**`module.go`, `lifecycle.go`**: `Tables()` gains `connection_grant`; `EventTypes()` from
`outbox.ReadTypes(events.FS)`; `movedTables` gains `connection_grant` (ClassRecord, order 67). The eraser is
unchanged (the cascade). `test/isolation/spec.go`: the table, the columns, the definer function.
`events/io.pandokos.connection.renewal_failed.v1.schema.json` in the form of the gateway's schemas, with the
members and values of this half; the Makefile's `generate` copies
`internal/modules/credentialbroker/events/*.schema.json` too. `api/openapi/admin.v1.yaml`: `EventType` gains
the value (with it `test/repo/events_test.go`).

- Commit: `credential-broker: what the broker obtains for a connection`.

**Run:** `./internal/kernel/store/... ./test/isolation/ ./internal/modules/credentialbroker/...`. Green:
T-1761 to T-1763, T-1766, T-1810, T-1808.

### 1C3. The scheme, the status, the discard (no I/O)

`connection/connection.go`:

The signatures are the skeleton's, as part 1A left them: `Types` (four, in the order of the API document),
`Scheme{Type, HeaderName, Username, TokenURL, ClientID, ClientAuth, Scopes}` with `OAuth`, `Canonical(private)`
and `Equal`; `CanonicalEndpointURL(raw, private)`; `CheckScopes`; `CheckToken` (a provider's token and a client
secret: the bearer rule of `CheckSecret`); `Discard{Credential, Grant}` and `DiscardOf(oldBase, oldPrivate, old,
newBase, newPrivate, next)`; `Grant{Present, HasAccess, AccessExpiresAt, RenewedAt, FailedAt, RetryAt, Failure,
Scope}` (what the admin role can read of the row); `StatusOf(enabled, hasCredential, schemeType, g)` (the second half adds the database's time, which its consent state needs).

Errors are the package's `*Error` and name the field (`scheme.token_url`, `scheme.scopes[3]`) and never quote
the value. `CanonicalEndpointURL` shares the parsing of `CanonicalBaseURL` and differs in the trailing slash
only. `DiscardOf`: `Grant` for any difference of base, private or scheme; `Credential` for the same but a
difference of `Scopes` alone, taken as a set: another order is no difference. The status constants gain `StatusRenewalFailing`.

- Commit: `credential-broker: the client-credentials scheme type`.

**Run:** `./internal/modules/credentialbroker/connection/`. Green: T-1750 to T-1756 (connection).

### 1C4. The protocol (`oauth`, no database)

The skeleton's signatures, as part 1A left them: `GrantClientCredentials`; the six `Class…` constants and
`Classes`; `MaxAnswer = 64 << 10`; `Endpoint{TokenURL, ClientID, ClientAuth, Secret, Private}` (`Private`
chooses the transport); `Tokens{Access, Lifetime, Scope, HasScope}` (`Lifetime` 0: unknown); `Error{Class,
Status}` whose text is "token request: <class>" and nothing else; `NewClient(public, private, timeout,
observe)`; `(*Client).ClientCredentials(ctx, e, scopes)`; `parseAnswer(status, body)` (T-1759,
`FuzzTokenAnswer`).

- One private `do`: `POST`, `Content-Type: application/x-www-form-urlencoded`, `Accept: application/json`,
  `Accept-Encoding: identity`, no other header; `context.WithTimeout(ctx, c.Timeout)` around request and body;
  the round tripper used directly (no `http.Client`, so no redirect, no cookie jar); the body read through
  `io.LimitReader(MaxAnswer+1)`.
- `basic`: `Authorization: Basic base64(QueryEscape(id) ":" QueryEscape(secret))`; `post`: `client_id` and
  `client_secret` in the form. The form and the header are the two places `Reveal` is called.
- Classes: an error of the guard (`errors.As` to the guard's error type, as `call` does for
  `destination_not_allowed`) is `egress`; any other transport error and a deadline are `unreachable`; then by
  status and `error` as §5.7. A `2xx` other than `200` is `status`. `parseAnswer` decodes into `struct{
  AccessToken, TokenType, Scope, Error string; ExpiresIn json.RawMessage }` with a decoder that refuses trailing
  data; unknown members are ignored. `expires_in`: a JSON integer or a string of 1 to 9 digits, 1 to 31 536 000;
  else unknown. Tokens through `connection.CheckToken`; `scope` kept when at most 16 384 bytes of `0x20`–`0x7E`,
  else dropped (not a failure).
- The span of §5.12 is started here, as the transport's users in `call` do it; `observe` feeds M88 and the log
  line (wired in 1C5).
- Commit: `credential-broker: the token request of the client-credentials grant`.

**Run:** `./internal/modules/credentialbroker/oauth/ ./internal/modules/credentialbroker/connection/`. Green:
T-1756, T-1758 to T-1760.

### 1C5. Client credentials end to end: administration, renewal, the call, the shell

- **API document**: `ConnectionSchemeType` gains `oauth2_client_credentials`; `ConnectionScheme` gains
  `token_url`, `client_id`, `client_auth` (enum), `scopes`; `ConnectionStatus` gains `renewal_failing`;
  `Connection` gains `grant` (`ConnectionGrant` with `scopes`, `renewable`, `renewed_at`,
  `access_token_expires_at`, `failure`; `ConnectionGrantFailure`). `make generate`.
- **`cbadmin`**: create and update read and write the members; the update computes `connection.DiscardOf`,
  deletes the client secret first when `Credential` (as today), and relies on the database for the grant; the
  audit detail says `credential_discarded`, `grant_discarded` (true when a row existed: read before the update);
  the answer shows the discard by the `credential` and the `grant` that are absent from it, as in 15.1. `view.go`: the `grant` member from `GetConnectionGrantView`, the status from
  `connection.StatusOf`. `credential.go`: writing clears the failure; revoking deletes the grant. The
  declarative member and the CLI flags (`--token-url`, `--client-id`, `--client-auth`, `--scope` repeatable);
  the plan's conflict line when `DiscardOf` says `Credential` and the target has a client secret: a change of the
  scopes alone is an update.
- **`call/resolve.go`, `call/renew.go`**:

```go
type RenewalError struct{ Class string; RetryAfter time.Duration }  // errors.As; Error() names the class only

type Sealer interface { // *vault.Sealer; the fingerprint and the hint of the result are not kept
    Seal(ctx context.Context, tx store.Tx, id tenant.ID, record string, plaintext secret.Secret) (vault.Sealed, error)
}
type ResolverOptions struct { /* … of 15.2 … */ OAuth *oauth.Client; Sealer Sealer; TokenTimeout time.Duration }
type Resolved struct { /* … of 15.2 … */ GrantID string; Renewable bool } // GrantID: access_id of the token in Secret
func (r *Resolver) Refused(ctx context.Context, tid tenant.ID, requestID string, v Resolved) // RefuseGrantToken; drops the cache entry when a row was marked; errors logged, never returned
```

  - `Resolve` for the three static types is unchanged. For the renewing type, after the checks of 15.2: the
    table of §5.7, every comparison against `db_now` of the read. A valid token is unsealed and returned as
    `Resolved{Scheme: connection.Scheme{Type: "bearer"}, Secret: token, …}`; the cache entry expires at
    `min(now+ttl, renewAt)` on the process clock, where `renewAt − now` is `(expires − margin) − db_now` and
    margin is `min(60 s, lifetime/2)` with lifetime `access_expires_at − access_obtained_at`. The cache never
    holds a failure: the row's `retry_at` is the memory, read at each call.
  - **Inside the margin** a call tries to become the renewer (the in-process flight, then the lease); if it is
    not, it returns the stored token; while another instance holds the lease it does not try. **With no valid token** it
    joins the flight and waits. After a renewal that gave nothing, the stored token is served only if it is valid
    still. `OAuth`, `Sealer` and `TokenTimeout` are given together or not at all; without them no lease is taken.
  - `renew`: one flight per tenant and connection (`golang.org/x/sync/singleflight` if the module already
    depends on it, else a map of channels; no new dependency), on a context detached from the first caller
    (`context.WithoutCancel`). Inside: the poll of §5.7 step 3 (`pollEvery = 250 ms`, at most `TokenTimeout +
    waitSlack`, `waitSlack = 5 s`); the lease (`hold = TokenTimeout + leaseSlack`, `leaseSlack = 20 s`); the
    request under `context.WithTimeout(detached, TokenTimeout)` **started when the lease is taken**; the settle
    under a context of its own (`settleTimeout = 5 s`, `settleTries = 3`). Each database step is its own short
    transaction in the tenant's session. Other constants: `backoffBase = 5 s`, `backoffMax = 5 min`,
    `marginMax = 60 s`.
  - The backoff passed to `FailGrant` is computed from the `failures` the lease returned. A failure before a
    request is sent (the guard refusing) still takes the lease first: the record needs the row; its class is
    `egress`. A client secret that does not open records nothing: the lease is given back and the call is
    `503 unavailable`.
- **`handler.go`**: `connection()` maps `RenewalError` to `502 renewal_failed` with `Retry-After` (seconds
  rounded up, 1 to 300). `modifyResponse`: when the status is `401` and `Resolved.Renewable`, a call of
  `Refused` with a context of two seconds detached from the request, before the answer's headers are written.
  The code joins the list and the titles.
- **Shell.** `internal/config/broker.go`: the key `credential-broker.oauth.token_timeout` with its check.
  `internal/telemetry/broker.go`: M88 `TokenRequest(ctx, grant, outcome string, d time.Duration)`; M85's list
  has fifteen. `cmd/pandokos/serve_broker.go`: one `oauth.NewClient(guard.Transport(false),
  guard.Within(networks), cfg…TokenTimeout, observe)`; `vault.NewSealer` for the gateway role's pool in the
  module's domain; `observe` writes the log line `token request` and M88.
- Commits: `credential-broker: the client-credentials grant of a connection`;
  `credential-broker: renewal on demand, one at a time across replicas`.

**Run:** `./internal/modules/credentialbroker/... ./internal/server/ ./internal/config/ ./internal/telemetry/
./internal/cli/ ./test/apitest/... ./cmd/...`, `go test -race ./internal/modules/credentialbroker/call/`, and
`./test/instance/ -run Broker`. Green: every test of the first half but T-1809 and T-R168.

## Part 1D — CI, container, chart, upgrade

- No new job, image or dependency. The chart and the compose example gain the key `token_timeout`, commented.
- `test/upgrade`: schema 32; T-1809 (first-half cases).
- The fuzz seeds of T-1756 are in the list CI runs as tests.
- Commit: `credential-broker: the upgrade and the examples for renewing credentials`.

**Run:** `./test/upgrade/ ./test/repo/` (and `helm lint` if the chart's test is local).

## Part 1E — Documents of the first half

- **`docs/adr/0100-credentials-that-renew-themselves.md`**, status `proposed`, in the index. Context (BRK-10;
  what 15.1 and 15.2 left). It says in its first paragraph that it is written in two steps and that the grant
  with a person's consent follows. Decisions, one paragraph each with the alternative refused: the type and
  whose client it is (D-1 to D-3, for client credentials); storage and the discard (D-10, D-11); renewal (D-20
  to D-25); the state, the code, the event (D-26, D-27 for the tenant); the kernel's check of event types
  (D-28); the token address (D-31); the cache (D-32). The lists T-R166 reads, verbatim. **Residuals**: a
  renewal has no row of `connection_call`; a token without lifetime that the provider ends.
- Amendments, each a dated section at the end of its record: 0098 (four types; what a change discards; the
  status has four values), 0099 (fifteen codes; a `401` marks a renewable token; a renewal precedes the record
  of the call), 0020 (one code), 0038 (a token address is a destination chosen by a tenant), 0055 and 0063 (the
  line `token request`, its keys), 0062 (M88), 0072 (a type of a second module; the database checks the form of
  a destination's types, the administration their existence), 0081 (the gateway role seals what the broker
  obtains and writes `connection_grant`), 0082 (L-24, fourth amendment, verbatim from the lint), 0088 (a
  module's migration may write the event log through a definer function of its own, listed in the lint).
- `docs/operations/connections.md`: the client-credentials type; the states and what to do in each; the event
  and how to subscribe; what discards the token; a `401` and one retry by the client. References:
  `configuration.md`, `telemetry.md`, `events.md` and `docs/reference/events` (generated), `audit.md`,
  `declarative.md`, the CLI reference, `upgrade.md` (schema 32; the two migrations roll; an administration of
  v0.5 refuses to update a destination that names the new type).
- `docs/architecture/ownership.yaml`: the module's table, the kernel's migration.
- Commit: `docs: ADR 0100, credentials that renew themselves`.

**Run:** `./test/repo/ ./test/ownership/`, the link and spelling checks of `make check` that concern documents.
Green: T-R168 (first half).

## Part 1F — Verification and the closing run (an agent that wrote none of the parts)

1. For each row of §9 of this half find the test by its ID, read it, and judge whether it proves the row; a
   test that asserts less than its row is a finding. T-1804 is read line by line. T-1780, T-1781 and T-1784 are
   read for real concurrency (two resolvers, a held provider), not for sequential calls.
2. Walk the decisions of this half (D-1 to D-3, D-10, D-11, D-20 to D-28, D-31, D-32): each has code and a
   test. The lists in the code, in ADR 0100 and in the guide are the same.
3. Read migration 0032 against §5.4 by hand: every grant; every `WHERE` of `TakeGrantLease`, `SettleGrant`,
   `FailGrant`, `RefuseGrantToken`; that no statement stores a token without its fence.
4. **Nothing of the second half**: `git diff origin/main | grep -niE 'authorization_code|consent|refresh_|
   oauth_application|revocation|public_origin|organization_secret|M89'` shows only sentences of ADR 0100 that say
   what follows; the expected values are those of the middle column.
5. **The closing run**, once: `go build ./... && go vet ./...`; `golangci-lint run`; `go test` over `go list
   ./... | grep -v llmgateway/limits`, in independent pieces at the same time; `go test -race
   ./internal/modules/credentialbroker/... ./test/fakeidp/`; `go test -run Fuzz
   ./internal/modules/credentialbroker/...`; `make generate-check secrets vuln`; `make test-upgrade`.
6. Search: `Reveal(` under the module outside tests (the functions of T-R165); `error_description` under
   `internal` outside tests (nothing reads it); `git diff origin/main --stat -- internal/modules/llmgateway
   .github/workflows` (no non-test file, no workflow); the diff of `*/migrations/sql/` and `test/probe` (the two
   migrations and the probe's rename only); `credential.?broker|connection_` under `internal/kernel` outside
   tests (nothing the half added); `0031_probe` (nothing).
7. Every commit is signed (`G`) and signed off, with no other trailer; both secret scans print `no leaks found`.
8. Report: findings by severity with file and line; the deviations each part declared, with a judgement. Fix
   nothing: the orchestrator assigns the fixes.

---

# Second half — applications, consent, return, refresh, revocation

On `sprint/credential-s3b`, from `main` with the first half merged.

## Part 2A — Scaffolding (no behaviour)

One commit of stubs, so that the tests of 2B compile; the suite stays green.

- New package `internal/modules/credentialbroker/application`: `Application`, `Canonical`, `VersionChanged`,
  `Purpose`, `RefusedParams` (2C3), returning "not implemented".
- `oauth`: `GrantAuthorizationCode`, `GrantRefreshToken`, `GrantRevocation`, `ClassInvalidGrant`; `NewState`,
  `HashState`, `NewVerifier`, `Challenge`, `AuthorizeRequest`, `AuthorizeURL`, `(*Client).Exchange`, `.Refresh`,
  `.Revoke`; `Tokens.Refresh`.
- `connection`: `TypeOAuth2AuthorizationCode`, `Scheme.Application`, `Grant.HasRefresh`, `Grant.ConsentedAt`,
  `StatusConsentRequired`.
- `call`: `ErrConsentRequired`, `CodeConsentRequired`, `Applications`, `ResolverOptions.Applications`,
  `Options.Callback`, `CallbackOptions`, `NewCallback`, `ConsentOutcomes`, `RevokerOptions`, `NewRevoker`,
  `(*Revoker).Run`, `(*Revoker).Pass`, `RevocationOutcomes`.
- `cbadmin`: `ConsentOptions`, `Options.Consent`, `Options.Keys`; `perm`: the two constants, **not** yet in
  `all` (tests count the catalogue).
- `internal/kernel/vault/orgrecord.go`: the three methods of 2C1 returning "not implemented".
- `config`: `CredentialBrokerOAuth.PublicOrigin`, `CredentialBroker.RedirectURI()`. `telemetry`:
  `(*Metrics).Consent`. The ownership entry of `application`.
- Commit: `credential-broker: the skeleton of the applications and of the consent`.

**Run:** `./internal/modules/credentialbroker/... ./internal/kernel/vault/ ./internal/config/
./internal/telemetry/ ./cmd/...`.

## Part 2B — Tests of the second half (written first, failing, committed alone)

Every test of §9 marked 2, and the second-half cases of those marked "1, 2", added to the functions of the
first half without changing what they assert; the counted values move to the last column.

New files: `application/application_test.go`, `oauth/authorize_test.go`, `migrations/applications_test.go`,
`cbadmin/applications_test.go`, `cbadmin/consent_test.go`, `call/application_test.go`, `call/callback_test.go`,
`call/callback_form_test.go`, `call/revoke_test.go`, `internal/cli/oauth_applications_test.go`, and in the
kernel `vault/orgrecord_test.go` and `store/migrations/organization_secrets_test.go`.

- The stash of part 1B still holds `oauth/authorize_test.go` and the fake provider's refresh grant of the first
  draft: reuse them after reading each against §9, then drop the stash.
- **`test/fakeidp`** gains: at `/token` the grant `refresh_token` (checks the client's authentication and that
  the token is the current one of its grant; a replaced or revoked one answers `400 invalid_grant`); `/revoke`
  (RFC 7009: checks the client, ends the grant of the token, answers `200` also for an unknown token); the
  fields `RotateRefresh bool`, `NoRefresh bool`, `RevokeStatus int`, `RevokeDelay`; the methods `RevokeGrants()`
  and `RevokeRequests() []url.Values`. Its `/authorize` must work without `nonce` and without the scope
  `openid`: check, and relax only that. Its existing tests pass unchanged.
- **An application's addresses are public and the fakes are on loopback** (§7). The package tests start
  `testutil.ConnectProxy`, build the guard with that proxy and the fake's authority, and register the
  application with `https://localhost:<port>/…` addresses for the fake provider and the fake API.
  `test/instance` sets `PANDOKOS_UPSTREAM_PROXY_URL` and `PANDOKOS_UPSTREAM_TLS_CA_FILE` the same way.
- "Another replica" is a second resolver, or a second revoker, on the same database. Time is moved by updating
  timestamps as the owner (`next_at`, `created_at`, `expires_at` of a started consent, `lease_until`).
- The return's tests play the browser: call the start, `GET` the authorization address at the fake provider
  without following redirects (`fakeidp.Authorize`), then send the `Location` it answers to the handler of
  `NewCallback` with `httptest`.
- Fixtures: a helper of the module's tests creates an organization with an active key, an application with its
  secret (through `PutOrganizationSecret`) and a tenant of that organization; the kernel's test helpers for
  organizations are the base.
- Commit: `credential-broker: the tests of the applications, the consent and the revocation`.

**Run:** as 1B.

## Part 2C — Implementation

### 2C1. Kernel: a secret of an organization that a module owns (migration 0033)

**`internal/kernel/store/migrations/sql/0033_organization_secrets.sql`**, `compatible-from 27`; the probe moves
to `0035_probe.sql` (as in 1C1). The table of §5.2 with:

```sql
    CONSTRAINT organization_secret_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_secret_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_secret_key_fkey FOREIGN KEY (organization_id, key_version)
        REFERENCES pandokos.organization_kek (organization_id, version),
    CONSTRAINT organization_secret_purpose_format CHECK (purpose ~ '^[a-z][a-z0-9-]{0,39}/[a-z][a-z0-9-]{0,39}$'),
    CONSTRAINT organization_secret_sealed_length CHECK (octet_length(sealed) BETWEEN 34 AND 8300)
```

- A guard trigger in the form of `organization_signin_provider_guard` (0027): `organization_id`, `id` and
  `purpose` are immutable; `set_at` follows the secret; `resealed_at` is the worker's and moves nothing else.
- Row-level security forced; the owner's policy; `organization_isolation` for the administration and the
  worker, as on `organization_signin_provider`. Grants: `pandokos_admin` select `(organization_id, id, purpose,
  key_version, set_at, resealed_at)`, insert, update `(sealed, key_version)`, delete; `pandokos_worker` select
  and update `(sealed, key_version, resealed_at)`; nothing to `pandokos_gateway`.
- `pandokos.tenant_organization_secret(p_id uuid, p_purpose text) RETURNS TABLE (organization_id uuid,
  key_version integer, sealed bytea)`: definer, L-22 form, the body of `tenant_organization_kek` with the join
  on `organization_secret`, `s.id = p_id AND s.purpose = p_purpose`; raises without a tenant's session; executed
  by `pandokos_gateway` only.
- `CREATE OR REPLACE` of `organization_kek_retire` (the body of 0027 with one more `IF EXISTS …
  organization_secret s WHERE s.organization_id = p_organization AND s.key_version = r.version … CONTINUE`) and
  of `organization_erase` (one more `DELETE FROM pandokos.organization_secret WHERE organization_id =
  p_organization`, with the other two secrets). Copy the bodies from 0027 and change nothing else.

**`internal/kernel/vault/orgrecord.go`**:

```go
// PutOrganizationSecret seals plaintext under the active key of the organization of tx (an organization session)
// and inserts the record, or replaces its sealed value. purpose is "<module>/<purpose>". The organization must
// have an active key (EnsureOrganizationKey, in a transaction of the platform, before).
func (k *Keyring) PutOrganizationSecret(ctx context.Context, tx store.Tx, org organization.ID, purpose, id string, plaintext secret.Secret) error
// OpenTenantOrganizationSecret opens a record, of the purpose given, of the organization of the tenant of tx (a
// tenant session). Errors carry no detail, as the keyring's.
func (k *Keyring) OpenTenantOrganizationSecret(ctx context.Context, tx store.Tx, purpose, id string) (secret.Secret, error)
// ResealOrganizationSecrets seals again the records of the organization of tx that are under another version
// than the active one; guarded by set_at as the two existing passes are. It returns how many it sealed.
func (k *Keyring) ResealOrganizationSecrets(ctx context.Context, tx store.Tx, org organization.ID) (int, error)
```

All three use the existing form through one private pair that takes the key row: the purpose given to
`organizationSecretAAD` is `purpose + "#" + id.String()`. `OpenTenantOrganizationSecret` reads the key with
`TenantOrganizationKEK` (as `UnwrapDataKey` does) and the row with `tenant_organization_secret`.

**The rotation** (`vault/rewrap.go`): a third step next to `resealWebhook` and `resealSigninProvider`, with the
audit row of `resealAudit` (resource type `organization_secret`, the record's id; the purpose in the detail).

**The move** (`internal/kernel/move`): `organization_secret` in the organization's inventory as a record, order
765; in `organizationSecrets` (`rewrap.go`) an entry whose purpose is composed from the row's `purpose` and `id`
columns instead of the constant (the struct gains the two positions); its columns in `checkColumns`
(`conn.go`). `MoveKeys.CheckSecret` already takes any purpose string.

**`deploy/postgres/recover-lost-kek.sql`**: a comment and nothing executable: these secrets are lost with the
key; the modules' objects that reference them fail to open until the organization writes them again.

`test/isolation/spec.go` (`Spec.Organization`), `docs/architecture/ownership.yaml`, `make migrations-sum`,
`make generate`.

- Commit: `kernel: the secrets of an organization that modules own`.

**Run:** `./internal/kernel/... ./test/isolation/ ./test/repo/`. Green: T-1812 to T-1816, T-R169; T-1817 after
2C2.

### 2C2. Module migration 0034, the statements, the lifecycle

**`0034_oauth_applications.sql`**, `compatible-from 27`. In order:

1. **`organization_oauth_application`**: the columns of §5.3, and

```sql
    CONSTRAINT organization_oauth_application_pkey PRIMARY KEY (organization_id, id),
    CONSTRAINT organization_oauth_application_id_key UNIQUE (id),
    CONSTRAINT organization_oauth_application_name_key UNIQUE (organization_id, name),
    CONSTRAINT organization_oauth_application_organization_fkey FOREIGN KEY (organization_id) REFERENCES pandokos.organization (id),
    CONSTRAINT organization_oauth_application_secret_fkey FOREIGN KEY (organization_id, id)
        REFERENCES pandokos.organization_secret (organization_id, id) ON DELETE CASCADE,
    -- name, description as connection's; base_url: connection_base_url_format and 'https://%';
    -- the three addresses '^https://[^?#@\s]+$' and <= 2048; client_id, client_auth, scopes as connection's;
    -- jsonb_typeof(authorization_params) = 'object', its text <= 8192
```

   A guard trigger (before update): `organization_id`, `id`, `name` immutable; `version := OLD.version + 1` when
   `(base_url, authorization_url, token_url, revocation_url, client_id, scopes)` differ, else `OLD.version`;
   `client_refused_at := OLD.client_refused_at`. Row-level security forced, `organization_isolation` as the
   gateway's organization tables. Grants: `pandokos_admin` select, insert and update of the members, delete;
   `pandokos_worker` select. Notifications: `AFTER UPDATE … FOR EACH ROW WHEN (NEW.enabled <> OLD.enabled OR
   NEW.version <> OLD.version)` and `AFTER DELETE`, both `EXECUTE FUNCTION
   pandokos.notify_organization('organization_id')`.
2. **`connection`**:

```sql
ALTER TABLE pandokos.connection
    ADD COLUMN application_id uuid,
    ADD CONSTRAINT connection_application_fkey FOREIGN KEY (application_id)
        REFERENCES pandokos.organization_oauth_application (id),            -- restricting
    ALTER COLUMN base_url DROP NOT NULL,
    DROP CONSTRAINT connection_scheme_valid, ADD CONSTRAINT connection_scheme_valid CHECK (scheme IN (…the four…,
        'oauth2_authorization_code')),
    ADD CONSTRAINT connection_application_members CHECK (
        (scheme = 'oauth2_authorization_code') = (application_id IS NOT NULL)
        AND (scheme = 'oauth2_authorization_code') = (base_url IS NULL)
        AND (scheme <> 'oauth2_authorization_code' OR NOT private));
GRANT INSERT (application_id), UPDATE (application_id) ON pandokos.connection TO pandokos_admin;
```

   - A **new** trigger of the module, `connection_application BEFORE INSERT OR UPDATE OF application_id`, with
     its own function `pandokos.connection_application_guard()` (invoker): when `NEW.application_id` is not null
     and `pandokos.tenant_oauth_applications()` (qualified) does not return it, `check_violation` with the
     constraint name `connection_application_unknown`. The kernel's `row_guard()` is not touched.
   - `connection_guard()` is replaced again: `v_grant` also when `application_id` differs.
     `connection_settings_changed()` also deletes the connection's row of `connection_consent`.
   - Every statement that reads a connection's `base_url` now reads `COALESCE(c.base_url, a.base_url)` with the
     application joined (below), so the generated type stays a string.
3. **`connection_grant`** gains `application_version integer`, `refresh_id uuid`, `refresh_sealed bytea`,
   `consented_at timestamptz`; `connection_grant_refresh CHECK ((refresh_id IS NULL) = (refresh_sealed IS
   NULL))`; `connection_grant_key` becomes `(key_version IS NOT NULL) = (refresh_id IS NOT NULL OR access_id IS
   NOT NULL)`; `connection_grant_failure` gains `'invalid_grant'` and `'expired'`. The administration's select
   gains the new columns but `refresh_sealed`. `connection_grant_event()` is replaced (it adds `application`,
   the name read as the owner, the grant `authorization_code` and `consent_required = scheme =
   'oauth2_authorization_code' AND NEW.failure IN ('invalid_grant', 'expired')`) and its trigger is created
   again for the four reasons. One more notification: `AFTER UPDATE OF access_id … WHEN (NEW.access_id IS NULL
   AND OLD.access_id IS NOT NULL)`, `notify_vault()`.
4. **`connection_consent`** and **`connection_revocation`**: the columns of §5.4. `connection_consent`: `UNIQUE
   (state_hash)`, `UNIQUE (id)`, the cascade from the connection, `octet_length(state_hash) = 32`,
   `octet_length(return_url) <= 2048`, the same for `redirect_uri`. `connection_revocation`: primary key
   `(tenant_id, id)`, foreign keys to `tenant` and to the application (`ON DELETE CASCADE`), `attempts BETWEEN 0
   AND 3`, an index on `next_at`. Both with the policies of a tenant table; grants of §5.4 (the administration
   selects of `connection_revocation` only `tenant_id, id, connection_id, application_id`).
5. **Functions**, each definer in the L-22 form, `REVOKE ALL … FROM PUBLIC`:

```sql
pandokos.tenant_oauth_applications() RETURNS TABLE (id uuid, name text, description text, base_url text,
    scopes text[], enabled boolean)
    -- admin only; the applications of pandokos.tenant_organization_id(); raises without a tenant's session
pandokos.tenant_oauth_application(p_id uuid) RETURNS TABLE (id uuid, name text, enabled boolean, version integer,
    base_url text, authorization_url text, token_url text, revocation_url text, client_id text, client_auth text,
    scopes text[], authorization_params jsonb, client_refused boolean)  -- admin, gateway; the same bound
pandokos.oauth_application_client(p_id uuid, p_refused boolean) RETURNS void   -- gateway, a tenant's session
    -- client_refused_at = now() where it is null (p_refused), or NULL where it is not; the same bound
pandokos.connection_consent_take(p_state_hash bytea) RETURNS TABLE (tenant_id uuid, connection_id uuid, id uuid,
    settings_version integer, application_version integer, key_version integer, verifier_sealed bytea,
    redirect_uri text, return_url text, expired boolean, tenant_active boolean)
    -- gateway, no session; DELETE … RETURNING; raises on a hash that is not 32 bytes. The value of an active
    -- tenant's state: read it in 0001
pandokos.connection_consent_record(p_connection_id uuid, p_request_id text, p_outcome text, p_renewable boolean,
    p_scope text) RETURNS void                                         -- gateway, a tenant's session
    -- action 'connection_consent.complete', actor_type 'anonymous', outcome success for 'connected'; p_outcome
    -- one of the seven; the name read from the connection, which must be the tenant's (RAISE otherwise);
    -- p_scope at most 16384 bytes, split into the detail's array; follow record_token_auth_failure of 0022
    -- column for column, the chain and the check of the request ID included
pandokos.connection_grant_revoke(p_connection_id uuid) RETURNS text    -- admin, a tenant's session
    -- locks the grant; when it holds a token at the current versions and the application has a revocation_url:
    -- INSERT INTO connection_revocation (… token_id, token_sealed, refresh …) from refresh_* (else access_*),
    -- returns 'queued'; else 'not_configured' or 'nothing_to_revoke'. Always deletes the grant and the started
    -- consent. Returns NULL when neither existed or the connection names no application
pandokos.connection_revocation_take() RETURNS TABLE (tenant_id uuid, id uuid)   -- gateway, no session
    -- UPDATE … SET lease_until = now() + interval '90 seconds' WHERE id = (SELECT r.id FROM connection_revocation r
    -- JOIN tenant t … active … WHERE r.next_at <= now() AND (r.lease_until IS NULL OR r.lease_until <= now())
    -- ORDER BY r.next_at LIMIT 1 FOR UPDATE OF r SKIP LOCKED) RETURNING; the form of organization_webhooks_due of 0023
pandokos.connection_revocation_finish(p_id uuid, p_request_id text, p_outcome text) RETURNS void
    -- gateway, a tenant's session; DELETE … RETURNING connection_id, connection_name, attempts, then the audit
    -- row 'connection_consent.revoke_service', actor_type 'host', outcome success for 'revoked'; p_outcome one
    -- of revoked, refused, gave_up; nothing when the row is gone
pandokos.connection_hygiene() RETURNS TABLE (revocations bigint, grants bigint)   -- worker, no session
    -- DELETE FROM connection_revocation WHERE created_at < now() - interval '15 minutes';
    -- DELETE FROM connection_grant g USING connection c, organization_oauth_application a
    --  WHERE c.id = g.connection_id AND a.id = c.application_id AND g.application_version IS DISTINCT FROM a.version
```

6. **`queries/sql/applications.sql`** and changes of `grants.sql`:

| Name | Role, session | What |
|---|---|---|
| `ListOrganizationOAuthApplications`, `GetOrganizationOAuthApplication`, `InsertOrganizationOAuthApplication`, `UpdateOrganizationOAuthApplication` | admin, organization | by name, with `set_at` of the secret's record as `secret_set_at`; never a sealed value |
| `ListTenantOAuthApplications`; `GetTenantOAuthApplication`; `SetOAuthApplicationClient` | admin; admin and gateway; gateway — tenant | the three functions |
| `GetConnectionForCall` (again), and the reads of the administration | gateway, admin | `LEFT JOIN LATERAL pandokos.tenant_oauth_application(c.application_id) a ON true`; the grant joined also on `g.application_version IS NOT DISTINCT FROM a.version`; the base address as above |
| `GetConnectionForConsent :one` | gateway | the same read by `c.id = $1 AND c.settings_version = $2` |
| `DeleteStaleGrant` (again) | gateway | also `OR g.application_version IS DISTINCT FROM (SELECT a.version FROM pandokos.tenant_oauth_application(c.application_id) a)` |
| `TakeGrantLease` (again) | gateway | inserts `application_version` from that same subquery; returns also `application_version`, `refresh_id`, `refresh_sealed` |
| `SettleGrant` (again) | gateway | sets `refresh_id`, `refresh_sealed` by `COALESCE(new, g.…)`; `WHERE` gains `g.application_version IS NOT DISTINCT FROM $` and `g.refresh_id IS NOT DISTINCT FROM $used_refresh_id`. The fences of the first half stay (`LockGrant` first; the lease when no record was used; 0 rows resolves again). The one on the client secret's record applies to client credentials only: an application's secret is replaced under the same record and keeps the consents, so for that type the application's version is the fence, and `FailGrant` is fenced by the lease and the version |
| `DropGrantTokens :execrows` | gateway | `failure = 'invalid_grant'`, `failed_at = now()`, the token columns, `key_version` and the lease null; `WHERE connection_id = $1 AND refresh_id = $2` |
| `ExpireGrant :execrows` | gateway | `failure = 'expired'`, `failed_at = now()`, the access columns and `key_version` null; `WHERE connection_id = $1 AND access_id = $2 AND refresh_id IS NULL` |
| `TakeConnectionConsent`, `RecordConnectionConsent` | gateway | the functions |
| `StoreConsentGrant :execrows` | gateway | `INSERT … SELECT …, $application_version, … FROM pandokos.connection c WHERE c.id = $1 AND c.settings_version = $2 ON CONFLICT (tenant_id, connection_id) DO UPDATE SET` every column from `EXCLUDED`, the failure and the lease cleared, `consented_at = now()` |
| `InsertConnectionConsent`, `DeleteConnectionConsent` | admin | the start replaces: delete then insert |
| `DeleteApplicationRevocations :execrows` | admin, gateway | the session's tenant's rows `WHERE application_id = $1` |
| `RevokeConnectionGrant :one` | admin | the function |
| `TakeConnectionRevocation :one` | gateway, none | the function |
| `GetConnectionRevocation :one`, `RetryConnectionRevocation :execrows` (`attempts + 1`, `next_at`, lease cleared), `FinishConnectionRevocation :exec` | gateway, tenant | by id |
| `EraseTenantConnectionRevocations :execrows` | worker | every row of the session's tenant |
| `ConnectionHygiene :one` | worker, none | the function |

7. **`module.go`, `lifecycle.go`**: `Tables()` eight; the eraser also deletes revocations; the tenant's move
   has `connection_consent` and `connection_revocation` as ClassExcluded (follow how `oidc_login` is declared
   and deleted at release); the module's part gains `OrganizationTables` with `organization_oauth_application`
   (ClassRecord, order 840; the `Export`, `Import`, `Delete`, `Count` of `gwmove/tables.go` with
   `byOrganization`). `perm/perm.go`: the two permissions join `all` (ranks 1170, 1180;
   `organization_oauth_application:read` also for `authz.RoleOrganizationAuditor`). `test/isolation/spec.go`:
   three tables, the functions. The event's schema file gains its members and values.

- Commit: `credential-broker: the OAuth applications of an organization, the consent and the queue of revocations`.

**Run:** `./internal/kernel/store/... ./internal/kernel/move/ ./internal/kernel/authz/ ./test/isolation/
./internal/modules/credentialbroker/...`. Green: T-1761 to T-1766, T-1808, T-1817, T-1818, T-1822, T-1834 (the
function).

### 2C3. The administration: applications

- **`application/application.go`** (no I/O):

```go
const Purpose = "credential-broker/oauth-application"
var RefusedParams []string             // §5.1, lower case
type Application struct {
    Name, Description, BaseURL, AuthorizationURL, TokenURL, RevocationURL, ClientID, ClientAuth string
    Scopes []string
    AuthorizationParams map[string]string
    Enabled bool
}
func (a Application) Canonical() (Application, error)    // *connection.Error with the field
func (a Application) VersionChanged(o Application) bool  // the six members of §5.3
func (a Application) SecretMoved(o Application) bool     // token_url, revocation_url, client_id
```

  `BaseURL` through `connection.CanonicalBaseURL` (`https` only); the addresses through
  `connection.CanonicalEndpointURL(raw, false)`; `BaseURL`, `TokenURL` and `RevocationURL` also through
  `connection.CheckAddress(…, false, nil)` (public only); `Scopes` through `connection.CheckScopes`.
- **API document**: the four operations under `/v1/organizations/{organization}/oauth-applications[/{name}]`
  (`listOrganizationOAuthApplications`, `getOrganizationOAuthApplication`, `putOrganizationOAuthApplication`,
  `deleteOrganizationOAuthApplication`), tag `connections`, with their permissions;
  `OrganizationOAuthApplication` (the members, `secret_set_at`, `client_refused_at`, `created_at`,
  `updated_at`; never the secret, never the version), `OrganizationOAuthApplicationPut` (`client_secret`
  write-only), the answer of the `PUT` with `consents_voided`;
  `listTenantOAuthApplications` (`connection:read`) with `TenantOAuthApplication {name, description, base_url,
  scopes, enabled}`. `make generate`.
- **`cbadmin/applications.go`**: handlers on `*Server`. The organization's session is opened by a helper of the
  package (five lines: the path names the caller's own organization by id or name, else `admin.ErrNotFound`;
  then `DB().WithOrganization`). `Put`: the gate (`upgrade_pending`), `Canonical`, `Keys.EnsureOrganizationKey`
  (before, in its own transaction), then in one transaction: the row locked by name; **created** (the secret
  required, `400` on `client_secret`; a new id; `Keys.PutOrganizationSecret(ctx, tx, org, application.Purpose,
  id, …)`, then the insert) or **replaced** (`VersionChanged` sets `consents_voided` in the
  answer and the audit row;
  `SecretMoved` without the secret is `400`; a secret given is put under the same id; then the update); the
  audit row with `audit.RecordOrganization`. `Delete`: deletes the secret's record, and the application goes by
  the cascade; a foreign-key violation from `connection` is `admin.ErrInvalidState` with a message that names
  no tenant. `ListTenant…` in the tenant's session.
- Commit: `credential-broker: the OAuth applications of an organization`.

**Run:** `./internal/modules/credentialbroker/... ./test/apitest/... ./internal/kernel/admin/
./internal/kernel/authz/`. Green: T-1752, T-1819 to T-1821, T-1825.

### 2C4. The administration: the second type and the consent

- **`connection`**: `Types` has five; `Scheme.Application`; `Canonical` for the type refuses every other
  member; `DiscardOf` and `Equal` compare the name; `StatusOf`: for this type `hasCredential` means "the
  application is enabled", and `consent_required` by §5.8, the database's time being `Grant.Now`. A function `CheckApplicationConnection(baseURL
  *string, private bool) error` for the two members outside `scheme`.
- **API document**: `ConnectionSchemeType` gains the fifth value and `ConnectionScheme` gains `application`;
  `base_url` leaves the required members of the create body (the handler requires it for every other type);
  `ConnectionStatus` gains `consent_required`; `ConnectionGrant` gains `consented_at`; `ConnectionConsentStart
  {return_url?}`, `ConnectionConsent {authorization_url, expires_at}`, `ConnectionConsentRevoked
  {service_revocation}`; `startConnectionConsent` (`POST`, `200`, `connection:rotate`, no idempotency key: mark
  it as the operations that refuse the header are marked) and `revokeConnectionConsent` (`DELETE`, `200`,
  `connection:delete`). `make generate`.
- **`cbadmin/connections.go`, `view.go`**: `scheme.application` is resolved to an id through
  `ListTenantOAuthApplications` (an unknown name is `400` on `scheme.application`); the view returns the name
  and the application's base address. `DeleteConnection` calls `RevokeConnectionGrant` first and reports
  `service_revocation` in the audit detail. `credential.go`: `PUT` and `DELETE …/credential` on this type are
  `invalid_state`.
- **`cbadmin/consent.go`**:

```go
type ConsentOptions struct{ RedirectURI string; TTL time.Duration } // RedirectURI empty: the start answers invalid_state
func (s *Server) StartConnectionConsent(…)   // §5.5, in the order of its steps; DeleteApplicationRevocations in step 3
func (s *Server) RevokeConnectionConsent(…)  // RevokeConnectionGrant; NULL is 409 invalid_state
func CheckReturnURL(raw string) (canonical, host string, err error)
```

  The verifier is sealed with the admin sealer under `id` (a new UUID). The row keeps `state_hash`, the two
  versions and `RedirectURI`; the state is in the answer only, with `Cache-Control: no-store`.
  `config.CredentialBroker.RedirectURI()` is the origin + `/-/oauth/callback`, empty without an origin; the key
  `credential-broker.oauth.public_origin` with its check (`checkPublicOrigin` of `auth.go` is reused: move it
  where both read it; no change of its behaviour).
- **Declarative and CLI**: the tenant's member takes `application`; `internal/cli`: `connection consent`,
  `revoke-consent`, `applications`, `--application`; `organization oauth-application list|get|set|delete` with
  `--client-secret-file` (or the standard input), following the sign-in provider's command. No `--void-consents`
  (decision 16).
- Commit: `credential-broker: connections of an application; starting and revoking a consent`.

**Run:** as 2C3, with `./internal/cli/ ./internal/config/`. Green: T-1750, T-1754, T-1755, T-1768 to T-1776,
T-1828, T-1832 (the queueing).

### 2C5. The data plane: the refresh, the return, the sender

- **`oauth`**: `NewState() (state string, hash
  [32]byte, err error)` (32 random bytes, base64url without padding); `HashState(state string) (hash [32]byte,
  ok bool)` (ok: 43 characters of the alphabet); `NewVerifier() (secret.Secret, error)`; `Challenge(verifier)
  string` (S256); `AuthorizeRequest{AuthorizationURL, ClientID, RedirectURI, State, Challenge string; Scopes
  []string; Params map[string]string}` and `AuthorizeURL(r) string` (the parameters appended in the order of
  their names); `Exchange(ctx, e Endpoint, code, redirectURI string, verifier secret.Secret) (Tokens, error)`;
  `Refresh(ctx, e Endpoint, refresh secret.Secret) (Tokens, error)`; `Revoke(ctx, e Endpoint, revocationURL
  string, token secret.Secret, refresh bool) error` (nil: a `200`; the same `do` with `token` and
  `token_type_hint`; only the status is read; `401` is `invalid_client`, `429` and `5xx` are `status`, any
  other is `refused`). `Tokens.Refresh` is empty when the answer has none. `ClassInvalidGrant` for `Refresh`
  and `Exchange` only: `ClientCredentials` keeps reading it as `refused`.
- **The application in the resolver.**

```go
type Applications interface { // implemented over vault.Keyring in the composition root's wiring
    OpenSecret(ctx context.Context, tx store.Tx, applicationID string) (secret.Secret, error) // ids are strings, as in the module
}
```

  For `oauth2_authorization_code`: `ErrNoCredential` when the application is disabled; `Resolved.Base` is the
  application's and the connection is public; the table of §5.7 with `ErrConsentRequired` and `ExpireGrant`;
  the endpoint of a request is `oauth.Endpoint{TokenURL, ClientID, ClientAuth of the application, Secret:
  opened, Private: false}`; the settle passes the application's version it read with the lease and the refresh
  record it sent. `invalid_grant` runs `DropGrantTokens`. `invalid_client` calls `SetOAuthApplicationClient(id,
  true)`; a success calls it with `false` only when the read said `client_refused`. `Invalidate` needs no
  change: `organization:<id>` already drops everything.
- **`call/callback.go`**:

```go
type CallbackOptions struct {
    DB *store.DB                // the gateway role's, as the resolver's
    Unsealer *vault.Unsealer; Sealer Sealer; Applications Applications; OAuth *oauth.Client
    Logger *slog.Logger; Metrics ConsentMetrics; Invalidate func(tid tenant.ID)
}
var ConsentOutcomes []string    // connected, denied, provider_error, expired, connection_changed, exchange_failed, unavailable
func NewCallback(o CallbackOptions) http.Handler
```

  The steps of §5.6 in order; `const callbackSlots = 16` (a buffered channel, taken without waiting);
  `const maxQuery = 4096`. The query is parsed by hand over `r.URL.RawQuery` split on `&` (a `;` or a repeated
  name is `invalid_request`), values through `url.QueryUnescape`. `TakeConnectionConsent` runs on the pool with
  no session; everything after runs in the session of the row's tenant. The exchange sends the row's
  `redirect_uri`. The redirect: `url.Parse(return_url)`, `Query().Set("consent", …)` and `Set("error", …)`,
  `303`. The answers without a return address are written by hand (`Content-Type: application/json`). Step 8
  is `StoreConsentGrant`, `DeleteApplicationRevocations` and `RecordConnectionConsent` in one transaction, then
  `Invalidate`; on a failure the audit row is in a short transaction of its own, and its failure is logged and
  does not change the answer. M89 at every exit.
- `Handler.ServeHTTP`: first, `if h.callback != nil && isCallback(r.RequestURI)` where `isCallback` is true for
  exactly `/-/oauth/callback` or that followed by `?`. Check that `/-/oauth/callback` (no connection name
  segment) reaches `ServeHTTP` and is not refused earlier by the server's dispatch or the target's parser.
  `connection()` maps `ErrConsentRequired` to `409 consent_required`.
- **`call/revoke.go`**:

```go
type RevokerOptions struct {
    DB *store.DB; Unsealer *vault.Unsealer; Applications Applications; OAuth *oauth.Client
    Logger *slog.Logger; Every time.Duration // 15 s
}
var RevocationOutcomes []string // revoked, refused, gave_up
func NewRevoker(o RevokerOptions) *Revoker
func (r *Revoker) Run(ctx context.Context)               // Pass every o.Every until ctx ends
func (r *Revoker) Pass(ctx context.Context) (int, error) // takes and finishes one row after the other, at most 16
```

  For each row of `TakeConnectionRevocation`, in its tenant's session: `GetConnectionRevocation`, the
  application (`GetTenantOAuthApplication`, disabled or not). `gave_up` at once when the application is of
  another version, has no `revocation_url`, or the token or the secret does not open; else `OAuth.Revoke`.
  Then one transaction: `FinishConnectionRevocation` with the outcome, or `RetryConnectionRevocation` with
  `next_at` from `var revocationSteps = []time.Duration{time.Minute, 3 * time.Minute}` by `attempts`; a third
  failed attempt is `gave_up`. An attempt that will be tried again is logged, not audited. `invalid_client`
  marks the application.
- Commits: `credential-broker: the refresh of a consented grant`; `credential-broker: the return of a
  consent`; `credential-broker: telling the service of a revocation`.

**Run:** `./internal/modules/credentialbroker/... ./internal/server/`, and
`go test -race ./internal/modules/credentialbroker/call/`. Green: T-1757 to T-1760, T-1779, T-1782, T-1783,
T-1785 to T-1787, T-1789, T-1792 to T-1800, T-1823, T-1824, T-1826 to T-1833.

### 2C6. The shell of the second half

- `cmd/pandokos/serve_broker.go`: `Applications` over the keyring (`OpenTenantOrganizationSecret` with
  `application.Purpose`); `call.Options.Callback = call.NewCallback(…)` whenever the brokered call is enabled;
  the revoker started with `p.run(jobGateway, "Connection revocations", revoker.Run)` when `Call.Enabled`, as
  the gateway role's other jobs are. `modules.go`: the module's options gain the redirect address;
  `cbadmin.Options` gains the keyring.
- `module.go`, `Register`: before the check of the admin role, `r.Job(module.RoleWorker, "Connection hygiene",
  …)`: `ConnectionHygiene` on the worker's pool every five minutes, the counts logged when not zero.
- `internal/telemetry/broker.go`: M89 `Consent(ctx, outcome string)`; M85 has sixteen. The reference of the
  configuration and the example file.
- Commit: `credential-broker: the wiring of the applications, the return, the sender and the hygiene`.

**Run:** `./cmd/... ./test/instance/ -run 'Broker'`. Green: T-1801 to T-1807, T-1834, and the repository tests
but T-R168.

## Part 2D — CI, container, chart, upgrade

- No new job, image or dependency. The chart and the compose example gain the key `public_origin`, commented,
  with one line on publishing `/-/oauth/callback` and nothing else of `/-/` to browsers.
- `test/upgrade`: schema 34; T-1809 (the application's gate).
- Commit: `credential-broker: the upgrade and the examples for the consent`.

**Run:** `./test/upgrade/ ./test/repo/`.

## Part 2E — Documents of the second half

- **ADR 0100** is completed: the note on two steps leaves; the decisions gain the application and whose client
  it is (D-3 to D-5, with the maintainer's reasons of §12, decisions 6, 12, 13 and 15); the secrets of an
  organization in the kernel and how a tenant's session reaches them (D-6, D-7); the versions (D-8, D-9); the
  consent (D-12 to D-19); the refresh in D-21 to D-23; the organization's mark (D-27); the audit (D-29); the
  revocation (D-30); the addresses of an application (D-31). The lists T-R166 reads. **Residuals** gain: whoever
  opens the authorization address decides the account; what a tenant can do with its organization's
  application (§5.3); a process that dies between the provider's answer and the commit; a revocation that is
  not delivered, one that ends more than was asked, one in flight when a new consent completes; the places of
  the return are shared by the process; a return address on loopback; what the gateway role's functions allow.
- Amendments, dated: 0098 (five types and statuses; a connection may name an application of the organization
  and then has no base address of its own), 0099 (sixteen codes; `/-/oauth/callback` is the one target under
  `/-/` without a Pandokos credential), 0020 (one more code), 0038 (the addresses of an application are chosen
  by an organization and are public; the authorization address is not dialled), 0062 (M89), 0081 (the gateway
  role opens a secret of the tenant's organization and sends revocations), 0088 (the audit log through definer
  functions of a module), 0090 and 0094 (`organization_secret`: the form unchanged, the record in the
  associated data, the function for a tenant's session, the one name in the six lists).
- `docs/operations/connections.md`. For an organization: registering an application (**one per service,
  endpoint and set of scopes; every tenant of the organization sees its name and may use it; a customer with
  its own registration at the provider is an organization of its own**); the redirect address to register;
  rotating the secret; **what a change of an address or of the scopes ends, said before how to make it**; disabling (within seconds, the consents kept); why deletion is refused;
  `client_refused_at`; the revocation address and what a revocation may end at the provider; the parameters a
  provider needs to give a refresh token at every consent. For a tenant: choosing an application; starting a
  consent and the caller's three steps (give the address inside its own session; at the return check that the
  browser is the one it sent; revoke on a mismatch), ten minutes, one use; the states and whose each is to
  repair; revoking before deleting a tenant or naming another application when the old consent must end at the
  service; refresh tokens that expire. For an operator: publishing the one path; after a move, the redirect
  address. `organizations.md`, `keys.md`, `vault.md`, `organization-move.md`, `tenant-deletion.md`: one
  paragraph each.
- References: `configuration.md`, `telemetry.md`, `events.md` and `docs/reference/events` (generated),
  `audit.md`, `declarative.md`, `upgrade.md` (schema 34), `docs/reference/permissions.md` (generated), the CLI
  reference.
- `planning/epics/15-credential-broker/epic.md`: section 15.3: "the token address is reached through the egress
  guard; the authorization address is opened by the person's browser"; "renewed before it expires, and after
  the external API refused it, for the calls that follow"; "the client of the grant with a person's consent is
  an OAuth application that the tenant's organization registers, with the endpoint it calls and the scopes it
  asks; it identifies who asks and opens no data without that consent, so it is not a credential supplied by
  the organization and shared with tenants, which stays after 1.0". The line on organizations: "connections
  belong to a tenant; OAuth applications belong to an organization". 15.4 gains the items of §11.
- `docs/requirements`: BRK-10 is **not** edited by the implementer. The wording proposed to the maintainer, for
  the first sentence: "… (OAuth 2.0: the grant in which a person consents once, through an application that the
  tenant's organization registers; and the grant with the tenant's own client credentials)", and at the end:
  "Revoking a consent destroys it in Pandokos and tells the provider where the application says how".
- `docs/architecture/ownership.yaml`: the module's tables, the kernel's migration and table. §13 "As built".
- Commit: `docs: ADR 0100, the applications of an organization and the consent`.

**Run:** as 1E. Green: T-R168.

## Part 2F — Verification and the closing run (an agent that wrote none of the parts)

As part 1F, for this half, with these differences:

1. Read also T-1782, T-1799, T-1823 and T-1831 for real concurrency (two resolvers or two senders, a held
   provider).
2. Walk all of §8, the lists of §5.3 and the threat table of §5.6: each line has a test or is a stated residual.
3. Read migrations 0033 and 0034 against §5.2 to §5.4 by hand: every grant; every `WHERE` of the statements of
   2C2; that no statement of the gateway role stores a token without its fence; that `connection_consent_take`
   returns a row by nothing but the hash; that `tenant_organization_secret`, `tenant_oauth_application(s)` and
   `oauth_application_client` reach only the organization of the session's tenant; that every path of the
   sender ends in `connection_revocation_finish` or a retry, and `connection_hygiene` bounds the rest.
4. The check "nothing of the second half" does not apply; the expected values are those of the last column.
5. The closing run adds `./internal/kernel/vault/` to the race run. The searches: the migrations' diff shows
   0033, 0034 and the probe's rename only; `grep -rniE 'credential.?broker|oauth_application|connection_'
   internal/kernel --include=*.go --include=*.sql | grep -v _test` shows nothing the half added; `grep -rn
   '0033_probe' .` shows nothing.
6. The report also says what §13 "As built" must say.
