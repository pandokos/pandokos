# Sprint 15.3 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. This plan adds the contracts (signatures, SQL, keys) and the
  order of work; where the two disagree, sprint.md wins and the disagreement is reported.
- Branch: `sprint/credential-s3`. Parts run in order, each by an agent that reads sprint.md, this file and the rules
  below, and nothing of an earlier conversation.
- Names of objects of earlier migrations (constraints, functions, triggers) are quoted from memory of 0028 and
  0030: read them there before replacing them.

## Rules for the implementer

1. **Commits.** Every commit is signed off (`git commit -s`) with the identity of the repository's git configuration,
   never changed or overridden, and keeps the signature the configuration asks for: never disable it. A commit message
   says what changed and why, in the style of `git log`; it names no tool and no assistant, and has no trailer but
   `Signed-off-by`. No push, pull request, tag, new branch, merge or rebase: the orchestrator does that. Never touch
   `.github/workflows/release*.yml`.
2. **Tests first.** Part B writes every test of §9, confirms each fails for the right reason, and commits them alone.
   Later parts make them pass and never weaken, skip or delete one. A test that turns out wrong is corrected in a
   commit of its own that says why.
3. **No stop.** Where this plan is silent or wrong: verify in the code, take the most conservative resolution that
   keeps the guarantees of sprint.md, continue, and declare it as a deviation in the final report of the part.
4. **Secrets.** No committed line may be reported by the secret scan: no high-entropy literal next to a name
   containing key, secret, token, auth, api, credential or password; build such values at run time. An entry in
   `.gitleaks.toml` is not a fix. Canary values, states, verifiers and the fake provider's tokens are built at run
   time.
5. **The product is generic.** Name no integrator, customer, provider or other project anywhere, the guide included
   ("a provider that gives a refresh token only when asked"). English, the style of the files around. KISS.
6. **Which tests to run.** While working: the tests of what you change. Before closing a part, once: `go build ./...`,
   `go vet ./...`, `golangci-lint run --new-from-rev origin/main`, the packages listed under "Run" of the part, and
   always `go test ./test/repo/ ./test/ownership/`. A part that touches a migration adds
   `./internal/kernel/store/... ./test/isolation/`; one that touches an API operation adds `./test/apitest/...
   ./internal/cli/`. No `-count=1` unless a test is flaky. The whole suite, `make test-upgrade` and `make vuln` run
   once, in part F. Tests behind a build tag run in CI only: after a change of a number or a list, `grep` for the
   old value under `test/` and in `*_test.go` (the migration number 31, the count of codes 14, of tables 4, of
   scheme types 3, of event types 3). If a change could break something the part did not run, the report says what.
   A clean tree, everything committed, then a short report: commits, results, deviations, what the next part must
   know.
7. `llm-gateway` is not changed: no non-test file under `internal/modules/llmgateway`. The kernel changes in
   migration 0032, in the lint (L-24) and in the lists of the API document; nothing under `internal/kernel` names
   the module.

## Environment

- The test database and Valkey are running: do not run `make db-down` or `make valkey-down`; stop only what you
  started. If they do not answer, the orchestrator's prompt says how to start them.
- Filter test output: `go test ... 2>&1 | grep -E '^(\s*---|FAIL|ok|panic)' | head -100`.
- Do not run the tests of `internal/modules/llmgateway/limits`.
- `make generate` after a change of a query file, of the API document or of an event schema; `make migrations-sum`
  after a change of a migration; stale `local/next*` binaries are rebuilt after the migrations exist.

---

## Part A — Scaffolding (no behaviour)

One commit; the suite is as green as before it.

- `internal/modules/credentialbroker/oauth/`: `doc.go` and the exported names of C3 with bodies that return
  `errors.New("not implemented")`.
- `connection`: the constants `TypeOAuth2ClientCredentials`, `TypeOAuth2AuthorizationCode` (**not** yet in the list
  of types: tests count it), the new fields of `Scheme`, `Scheme.Equal` (compares the three old fields),
  `CanonicalEndpointURL`, `CheckScopes`, `CheckAuthorizationParams`, `RefusedParams`, `Grant`, `StatusOf`,
  `Discard`, `DiscardOf` as stubs. `Scheme` stops being comparable: replace the `!=` of `UpdateConnection` by
  `Equal`.
- `call`: `ErrConsentRequired`, `RenewalError`, `CodeConsentRequired`, `CodeRenewalFailed` (declared, not yet in the
  list of codes), `Options.Callback`, `ResolverOptions.OAuth` and `.TokenTimeout`, `Resolver.Refused` (no-op),
  `CallbackOptions`, `NewCallback` (a handler that answers `501`), `ConsentOutcomes`.
- `events/`: `events.go` with `//go:embed *.schema.json` and one placeholder-free schema file is **not** added yet
  (a declared type changes lists); only the package clause and a comment.
- `internal/config/broker.go`: `CredentialBrokerOAuth` under `CredentialBroker.OAuth`, no key yet.
- `internal/telemetry/broker.go`: the method signatures of C6 with empty bodies.
- `test/fakeidp`: the switches of part B's needs as fields that do nothing yet are **not** scaffolding: they are
  written in part B, with the tests that use them.
- `docs/architecture/ownership.yaml`: the packages `oauth` and `events`.
- Commit: `credential-broker: the skeleton of renewing credentials`.

**Run:** `./internal/modules/credentialbroker/... ./internal/config/ ./internal/telemetry/ ./cmd/...`.

---

## Part B — Tests (written first, failing, committed alone)

Every test of §9, with its ID in the comment above the function. A test that already passes on the skeleton is
wrong or proves nothing: report it.

| Tests | File |
|---|---|
| T-1750 to T-1756 | `connection/oauth_test.go`, `connection/fuzz_test.go`, `oauth/fuzz_test.go` (seeds under `testdata/fuzz`) |
| T-1757 to T-1760 | `oauth/authorize_test.go`, `oauth/token_test.go` |
| T-1761 to T-1766 | `migrations/renewing_test.go`, `test/isolation` (spec and fixtures) |
| T-1767 | `internal/kernel/store/migrations/event_types_test.go`, `test/isolation/lint_rolling_test.go` |
| T-1768 to T-1775 | `cbadmin/oauth_test.go`, `cbadmin/consent_test.go`, `test/apitest` (matrix and cross-tenant rows) |
| T-1776 | `internal/cli/connections_test.go` |
| T-1777 to T-1788, T-1811 | `call/renew_test.go`, `call/renew_load_test.go` |
| T-1789 to T-1792, T-1796, T-1797, T-1800 | `call/handler_oauth_test.go`, `call/callback_form_test.go` |
| T-1793 to T-1795, T-1798, T-1799 | `call/callback_test.go` |
| T-1801 to T-1805 | `test/instance/broker_oauth_test.go`, `test/instance/broker_oauth_canary_test.go` |
| T-1806, T-1807, T-1810 | `internal/telemetry/broker_test.go`, `internal/config/broker_test.go`, `module_test.go` |
| T-1808 | `lifecycle_test.go`, the move's test of the module |
| T-1809 | `test/upgrade` (the script and its test) |
| T-R165 to T-R168 | `test/repo/broker_oauth_test.go` |

Notes:

- **`test/fakeidp`** gains, in this part: at `/token` the grants `refresh_token` (checks the client's
  authentication and that the token is the current one of its grant; a replaced or revoked one answers `400
  invalid_grant`) and `client_credentials`; fields `RotateRefresh bool`, `NoRefresh bool`, `ExpiresIn any` (a
  number, a string, `nil` for absent), `GrantedScope string`; methods `RevokeGrants()`, `TokenRequests() []url.Values`
  (the forms received, with the `Authorization` header as a pseudo-member, for the assertions) and `Reset()`. Its
  `/authorize` must work without `nonce` and without the scope `openid`: check, and relax only that. Its existing
  tests pass unchanged.
- The resolver's tests build `call.NewResolver` with `Now` a settable clock, `OAuth` an `oauth.Client` over
  `egress.Guard.Within(127.0.0.0/8)` trusting `fakeidp.CAFile()`. "Another replica" is a second resolver on the
  same database. A provider that is slow is `fakeidp.TokenDelay`.
- The return's tests play the browser: call the start (or insert the row with the admin role), `GET` the
  authorization address at the fake provider without following redirects (`fakeidp.Authorize`), then send the
  `Location` it answers to the handler of `NewCallback` with `httptest`.
- T-1804 builds its canaries at run time, one distinctive value each, makes the fake provider issue them as tokens
  and as `error_description`, and searches with the helpers of T-1743.
- T-R166 reads the lists from the code (`connection.Types`, `connection.RefusedParams`, `oauth.Classes`,
  `call.ConsentOutcomes`, the statuses, the codes) and looks each up in `docs/adr/0100-*.md` and
  `docs/operations/connections.md`.
- Changed tests of §9 are changed here, to their final assertions.
- Commit: `credential-broker: the tests of renewing credentials`.

**Run:** the packages of the table compile (`go vet`), and each new test fails with "not implemented", a missing
relation or a wrong value, not with a compile error or a panic.

---

## Part C — Implementation

### C1. Migrations 0031 and 0032, the statements, the lifecycle

**`internal/modules/credentialbroker/migrations/sql/0031_renewing_credentials.sql`**, header as 0030 with
`compatible-from 27`. In order:

```sql
ALTER TABLE pandokos.connection
    ADD COLUMN token_url text, ADD COLUMN authorization_url text, ADD COLUMN client_id text,
    ADD COLUMN client_auth text, ADD COLUMN scopes text[] NOT NULL DEFAULT '{}',
    ADD COLUMN authorization_params jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN settings_version integer NOT NULL DEFAULT 1,
    DROP CONSTRAINT connection_scheme_valid,
    ADD CONSTRAINT connection_scheme_valid CHECK (scheme IN ('api_key_header', 'bearer', 'basic',
        'oauth2_client_credentials', 'oauth2_authorization_code')),
    DROP CONSTRAINT connection_scheme_members,
    ADD CONSTRAINT connection_scheme_members CHECK (
        (scheme = 'api_key_header') = (header_name IS NOT NULL) AND (scheme = 'basic') = (username IS NOT NULL)
        AND (scheme LIKE 'oauth2\_%') = (token_url IS NOT NULL) AND (scheme LIKE 'oauth2\_%') = (client_id IS NOT NULL)
        AND (scheme LIKE 'oauth2\_%') = (client_auth IS NOT NULL)
        AND (scheme = 'oauth2_authorization_code') = (authorization_url IS NOT NULL)
        AND (scheme LIKE 'oauth2\_%' OR cardinality(scopes) = 0)
        AND (scheme = 'oauth2_authorization_code' OR authorization_params = '{}'::jsonb)),
    ADD CONSTRAINT connection_oauth_valid CHECK (
        (client_auth IS NULL OR client_auth IN ('basic', 'post'))
        AND (client_id IS NULL OR (octet_length(client_id) BETWEEN 1 AND 512 AND client_id ~ '^[\x20-\x7e]+$'))
        AND (token_url IS NULL OR (octet_length(token_url) <= 2048 AND token_url ~ '^https?://[^?#@\s]+$'))
        AND (authorization_url IS NULL OR (octet_length(authorization_url) <= 2048 AND authorization_url ~ '^https?://[^?#@\s]+$'))
        AND (private OR ((token_url IS NULL OR token_url LIKE 'https://%') AND (authorization_url IS NULL OR authorization_url LIKE 'https://%')))
        AND cardinality(scopes) <= 64 AND array_position(scopes, NULL) IS NULL
        AND jsonb_typeof(authorization_params) = 'object' AND octet_length(authorization_params::text) <= 8192);
GRANT INSERT (token_url, authorization_url, client_id, client_auth, scopes, authorization_params),
      UPDATE (token_url, authorization_url, client_id, client_auth, scopes, authorization_params)
   ON pandokos.connection TO pandokos_admin;
```

The select on `connection` is granted on the whole table in 0028, so the new columns are read by the three roles.
The fine validation is the Go code's; the checks are the floor.

**The guard of the row.** 0028 has `connection_guard()` (before insert or update) and the trigger
`connection_destination` (before update), which raises `check_violation` with the constraint name
`connection_credential_bound` when the destination changes while a credential is stored. `CREATE OR REPLACE` the
function behind `connection_destination`, keeping what it does, with:

```sql
    v_moves boolean := (NEW.base_url, NEW.private, NEW.scheme, NEW.header_name, NEW.username, NEW.token_url,
                        NEW.client_id, NEW.client_auth) IS DISTINCT FROM (OLD.base_url, …the same of OLD…);
    v_grant boolean := (NEW.authorization_url, NEW.scopes, NEW.authorization_params)
                       IS DISTINCT FROM (OLD.authorization_url, OLD.scopes, OLD.authorization_params);
    …
    IF v_moves AND EXISTS (SELECT 1 FROM pandokos.connection_credential k WHERE k.connection_id = OLD.id) THEN
        RAISE … USING ERRCODE = 'check_violation', CONSTRAINT = 'connection_credential_bound';
    END IF;
    NEW.settings_version := OLD.settings_version + (v_moves OR v_grant)::integer;   -- whatever the statement set
```

No role is granted insert or update of `settings_version`; on insert it is the default. Then
`connection_settings_changed()`, a row trigger `AFTER UPDATE ON pandokos.connection WHEN (NEW.settings_version <>
OLD.settings_version)`, with the rights of the caller: the administration role, the only one that updates a
connection, has delete on both tables (§5.2) and select on the columns of the condition:
`DELETE FROM pandokos.connection_grant WHERE tenant_id = NEW.tenant_id AND connection_id = NEW.id;` and the same for
`connection_consent`.

**The two tables**: the columns of §5.2, and

```sql
-- connection_grant
    PRIMARY KEY (tenant_id, connection_id),
    FOREIGN KEY (tenant_id, connection_id) REFERENCES pandokos.connection (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT connection_grant_refresh CHECK ((refresh_id IS NULL) = (refresh_sealed IS NULL)),
    CONSTRAINT connection_grant_access CHECK ((access_id IS NULL) = (access_sealed IS NULL)
        AND (access_id IS NULL) = (access_obtained_at IS NULL) AND (access_id IS NOT NULL OR access_expires_at IS NULL)),
    CONSTRAINT connection_grant_key CHECK ((key_version IS NOT NULL) = (refresh_id IS NOT NULL OR access_id IS NOT NULL)),
    CONSTRAINT connection_grant_failure CHECK (failure IN ('', 'invalid_grant', 'invalid_client', 'refused', 'status',
        'unreachable', 'answer', 'egress', 'expired') AND (failure = '') = (failed_at IS NULL) AND failures >= 0),
    CONSTRAINT connection_grant_lease CHECK ((lease_token IS NULL) = (lease_until IS NULL)),
    CONSTRAINT connection_grant_scope CHECK (octet_length(scope) <= 16384)
-- connection_consent
    PRIMARY KEY (tenant_id, connection_id), UNIQUE (state_hash), UNIQUE (id),
    FOREIGN KEY (tenant_id, connection_id) REFERENCES pandokos.connection (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT connection_consent_state CHECK (octet_length(state_hash) = 32),
    CONSTRAINT connection_consent_return CHECK (octet_length(return_url) <= 2048)
```

Row-level security, `tenant_isolation`, `tenant_open` and the `updated_at` trigger as `connection_credential` in
0028. Grants: the table of §5.2, by column where it says so (admin select on `connection_grant`: every column but
`refresh_sealed`, `access_sealed`; on `connection_consent`: every column but `verifier_sealed`).

**Functions**, each definer in the L-22 form, `REVOKE ALL … FROM PUBLIC`, executed by `pandokos_gateway` only:

```sql
CREATE FUNCTION pandokos.connection_consent_take(p_state_hash bytea)
RETURNS TABLE (tenant_id uuid, connection_id uuid, id uuid, settings_version integer, key_version integer,
               verifier_sealed bytea, return_url text, expired boolean, tenant_active boolean)
-- DELETE FROM pandokos.connection_consent c WHERE c.state_hash = p_state_hash RETURNING …,
--   c.expires_at <= now(), (SELECT t.state = 'active' FROM pandokos.tenant t WHERE t.id = c.tenant_id)
-- refuses (RAISE) a hash that is not 32 bytes. The value of an active tenant's state: read it in 0001.

CREATE FUNCTION pandokos.connection_consent_record(p_connection_id uuid, p_request_id text, p_success boolean,
                                                   p_outcome text, p_renewable boolean, p_scope text) RETURNS void
-- one row of audit_event for pandokos.current_tenant_id(): actor_type 'anonymous', action
-- 'connection_consent.complete', resource_type 'connection', the connection's name read from the table (RAISE when
-- it is not the tenant's), outcome and detail of §5.12. Follow record_token_auth_failure of 0022 column for
-- column, the chain included. p_outcome must be in the closed list; p_scope at most 16384 bytes.

CREATE FUNCTION pandokos.connection_grant_event() RETURNS trigger
-- AFTER UPDATE OF failure ON connection_grant FOR EACH ROW
-- WHEN (NEW.failure IN ('invalid_grant','invalid_client','refused','expired') AND NEW.failure IS DISTINCT FROM OLD.failure)
-- inserts one outbox_event in the form of limit_event_outbox of 0017 (the sequence reserved the same way):
-- type 'io.pandokos.connection.renewal_failed.v1', subject the connection's id, data of §5.8 with
-- grant = 'authorization_code' | 'client_credentials' from the connection's scheme and
-- consent_required = scheme = 'oauth2_authorization_code' AND NEW.failure IN ('invalid_grant','expired').
```

**Notifications**: on `connection_grant`, `AFTER INSERT OR DELETE` and `AFTER UPDATE OF access_id, refresh_id,
failure`, the notify function of 0030 (`vault:<tenant>`).

**`internal/kernel/store/migrations/sql/0032_event_types.sql`**, the kernel's header form (as 0029),
`compatible-from 27`, one statement:

```sql
ALTER TABLE pandokos.event_destination
    DROP CONSTRAINT event_destination_event_types_valid,
    ADD CONSTRAINT event_destination_event_types_valid CHECK (
        cardinality(event_types) <= 16 AND array_position(event_types, NULL) IS NULL
        AND array_to_string(event_types, ' ') ~ '^(io\.pandokos\.[a-z][a-z_]*(\.[a-z][a-z_]*)+\.v[1-9][0-9]?( |$))*$');
```

The comment says why: the list of types is the modules' declaration, validated by the administration. A like check
on the organization's webhook table lists the kernel's own types and stays.

**L-24, fourth amendment** (`test/isolation/lint.go`, next to `widensCheck`): one `ALTER TABLE` that drops and adds
the constraint named `event_destination_event_types_valid` is allowed below `compatible-from` when the new
definition contains `cardinality(event_types) <= 16` and no `<@`. By name, as `widensReservedNames`.

**The probe**: `git mv test/probe/sql/0031_probe.sql test/probe/sql/0033_probe.sql`; the number in
`internal/kernel/module/migrations_test.go` and wherever `grep -rn '0031_probe\|, 31\b' test internal` finds it.
`make migrations-sum`.

**`queries/sql/grants.sql`** (every statement in a tenant's session but the first; `make generate`):

| Name | Role | What |
|---|---|---|
| `TakeConnectionConsent :one` | gateway | `SELECT * FROM pandokos.connection_consent_take($1)` |
| `RecordConnectionConsent :exec` | gateway | `SELECT pandokos.connection_consent_record(…)` |
| `GetConnectionForCall :one` (replaces 15.2's, in `calls.sql`) | gateway | adds the seven columns of `connection` and `LEFT JOIN connection_grant g ON g.connection_id = c.id AND g.settings_version = c.settings_version` with every column of `g` but the lease token, and `now() AS db_now` |
| `GetConnectionForConsent :one` | gateway | the same read by `c.id = $1 AND c.settings_version = $2` |
| `TakeGrantLease :one` | gateway | below |
| `SettleGrant :execrows` | gateway | below |
| `FailGrant :execrows` | gateway | sets `failure`, `failed_at = now()`, `failures = failures + 1`, `retry_at = now() + $backoff`, clears the lease, and for `$drop` also the four token columns, `key_version`, `access_obtained_at`, `access_expires_at`; `WHERE lease_token = $mine` |
| `ExpireGrant :execrows` | gateway | `failure = 'expired'`, `failed_at = now()`, tokens cleared; `WHERE connection_id = $1 AND access_id = $2 AND refresh_id IS NULL AND failure <> 'expired'` |
| `RefuseGrantToken :execrows` | gateway | `access_expires_at = now() WHERE connection_id = $1 AND access_id = $2 AND access_obtained_at <= now() - interval '60 seconds'` |
| `StoreConsentGrant :execrows` | gateway | `INSERT … SELECT … FROM pandokos.connection c WHERE c.id = $1 AND c.settings_version = $2 ON CONFLICT (tenant_id, connection_id) DO UPDATE SET` every column from `EXCLUDED`, `failure = ''`, `failed_at`, `retry_at`, `lease_token`, `lease_until` null, `failures = 0`; `consented_at = now()` |
| `InsertConnectionConsent :exec`, `DeleteConnectionConsent :execrows` | admin | the start replaces: delete then insert in the handler's transaction |
| `DeleteConnectionGrant :execrows`, `ClearGrantFailure :execrows` | admin | the revocation; writing the client secret (`failure = ''`, `failed_at`, `retry_at` null, `failures = 0`) |
| `GetConnectionGrantView :one` | admin | the columns of the view, joined on the settings version |

```sql
-- name: TakeGrantLease :one
WITH stale AS (
    DELETE FROM pandokos.connection_grant g USING pandokos.connection c
     WHERE g.connection_id = sqlc.arg(connection_id)::uuid AND c.id = g.connection_id
       AND g.settings_version <> c.settings_version)
INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, lease_token, lease_until)
SELECT c.tenant_id, c.id, c.settings_version, sqlc.arg(lease)::uuid, now() + sqlc.arg(hold)::interval
  FROM pandokos.connection c WHERE c.id = sqlc.arg(connection_id)::uuid
ON CONFLICT (tenant_id, connection_id) DO UPDATE
   SET lease_token = EXCLUDED.lease_token, lease_until = EXCLUDED.lease_until
 WHERE pandokos.connection_grant.lease_until IS NULL OR pandokos.connection_grant.lease_until <= now()
RETURNING settings_version, key_version, refresh_id, refresh_sealed, access_id, access_expires_at, retry_at;
-- No row: another holder. A row whose settings_version is not the connection's (the stale row was deleted in this
-- statement's snapshot and the insert conflicted): the caller tries once more. Verify with T-1784; if the CTE and
-- the conflict interact badly, run the delete as its own statement in the same transaction.

-- name: SettleGrant :execrows
UPDATE pandokos.connection_grant g
   SET key_version = sqlc.arg(key_version), access_id = sqlc.arg(access_id), access_sealed = sqlc.arg(access_sealed),
       access_obtained_at = now(), access_expires_at = now() + sqlc.narg(lifetime)::interval,
       refresh_id = COALESCE(sqlc.narg(refresh_id), g.refresh_id),
       refresh_sealed = COALESCE(sqlc.narg(refresh_sealed), g.refresh_sealed),
       scope = COALESCE(sqlc.narg(scope), g.scope),
       failure = '', failed_at = NULL, failures = 0, retry_at = NULL, lease_token = NULL, lease_until = NULL
  FROM pandokos.connection c
 WHERE g.connection_id = sqlc.arg(connection_id)::uuid AND g.lease_token = sqlc.arg(lease)::uuid
   AND c.id = g.connection_id AND c.settings_version = g.settings_version;
```

A new refresh token sealed under another key version than the stored access token cannot happen (both are sealed
in the settle). When only the access token is written and the stored refresh token has an older `key_version`,
the row has one `key_version`: seal the access token under the row's version if the vault allows it, else unseal
and re-seal the refresh token in the settle. Check `vault.Sealer` for which; report it.

**`connections.sql`**: the `status` CASE of the list and its filter gain the two values, by the rules of §5.7,
with a `LEFT JOIN` on the grant at the settings version (admin can read every column the CASE needs).

**`module.go`, `lifecycle.go`**: `Tables()` six; `EventTypes()` from `outbox.ReadTypes(events.FS)`;
`movedTables` gains `connection_grant` (ClassRecord, order 67) and `connection_consent` (ClassExcluded; follow how
`oidc_login` is declared and deleted at release). The eraser is unchanged. `test/isolation/spec.go`: the tables,
the columns, the definer functions in `SecurityDefiner`. `events/io.pandokos.connection.renewal_failed.v1.schema.json`
in the form of the gateway's schemas; the Makefile's `generate` copies `internal/modules/credentialbroker/events/*.schema.json`
too. `api/openapi/admin.v1.yaml`: `EventType` gains the value (with it `test/repo/events_test.go`).

- Commits: `kernel: the event types a destination names are the modules' declaration`;
  `credential-broker: the grant of a connection and a started consent`.

**Run:** `./internal/kernel/store/... ./internal/kernel/module/ ./internal/kernel/admin/ ./test/isolation/
./internal/modules/credentialbroker/...`. Green after C1: T-1761 to T-1767, T-1808, T-1810.

### C2. The scheme, the status, the discard (no I/O)

`connection/connection.go`:

```go
const TypeOAuth2ClientCredentials, TypeOAuth2AuthorizationCode = "oauth2_client_credentials", "oauth2_authorization_code"
var Types []string                    // the five, in the order of the API document
var RefusedParams []string            // §5.1, lower case

type Scheme struct {
    Type, HeaderName, Username string
    TokenURL, AuthorizationURL, ClientID, ClientAuth string
    Scopes []string
    AuthorizationParams map[string]string
}
func (s Scheme) OAuth() bool
func (s Scheme) Canonical(private bool) (Scheme, error) // today's Canonical() plus the members of the type; *Error
func (s Scheme) Equal(o Scheme) bool
func CanonicalEndpointURL(raw string, private bool) (string, error)
func CheckScopes(v []string) error
func CheckAuthorizationParams(m map[string]string) error
func CheckToken(v []byte) error       // a provider's token: the bearer rule of CheckSecret

type Discard struct{ Credential, Grant bool }
func DiscardOf(oldBase string, oldPrivate bool, old Scheme, newBase string, newPrivate bool, next Scheme) Discard

type Grant struct {                    // what the admin role can read of connection_grant
    Present, HasRefresh, HasAccess bool
    AccessExpiresAt, ConsentedAt, RenewedAt, FailedAt, RetryAt *time.Time
    Failure, Scope string
}
func StatusOf(enabled, hasCredential bool, schemeType string, g Grant, now time.Time) string
```

`Type` stays the `SchemeType` it is today. `Canonical` gains the `private` argument (the endpoint addresses need
it). Errors are the package's `*Error` and name the field
(`scheme.token_url`, `scheme.scopes[3]`, `scheme.authorization_params.<name>`) and never quote the value.
`CanonicalEndpointURL` shares the parsing of `CanonicalBaseURL` and differs in the trailing slash only. The
status constants gain `StatusConsentRequired`, `StatusRenewalFailing`.

- Commit: `credential-broker: the two renewing scheme types`.

**Run:** `./internal/modules/credentialbroker/connection/`. Green: T-1750 to T-1756 (the connection half).

### C3. The protocol (`oauth`, no database)

```go
package oauth

const ( GrantAuthorizationCode = "authorization_code"; GrantRefreshToken = "refresh_token"
        GrantClientCredentials = "client_credentials" )
const ( ClassInvalidGrant = "invalid_grant"; ClassInvalidClient = "invalid_client"; ClassRefused = "refused"
        ClassStatus = "status"; ClassUnreachable = "unreachable"; ClassAnswer = "answer"; ClassEgress = "egress" )
var Classes []string
const MaxAnswer = 64 << 10

func NewState() (state string, hash [32]byte, err error)       // 32 random bytes, base64url without padding
func HashState(state string) (hash [32]byte, ok bool)          // ok: 43 characters of the alphabet
func NewVerifier() (secret.Secret, error)
func Challenge(verifier secret.Secret) string                  // S256

type AuthorizeRequest struct {
    AuthorizationURL, ClientID, RedirectURI, State, Challenge string
    Scopes []string
    Params map[string]string                                   // appended in the order of their names
}
func AuthorizeURL(r AuthorizeRequest) string

type Endpoint struct{ TokenURL, ClientID, ClientAuth string; Secret secret.Secret; Private bool }
type Tokens struct {
    Access, Refresh secret.Secret   // Refresh empty when the answer has none
    Lifetime time.Duration          // 0: unknown
    Scope string; HasScope bool
}
type Error struct{ Class string; Status int }                  // Error() is "token request: <class>"; nothing else

type Client struct{ /* Public, Private http.RoundTripper; Timeout time.Duration; Observe func(grant, outcome string, status int, d time.Duration) */ }
func NewClient(public, private http.RoundTripper, timeout time.Duration, observe func(string, string, int, time.Duration)) *Client
func (c *Client) Exchange(ctx context.Context, e Endpoint, code, redirectURI string, verifier secret.Secret) (Tokens, error)
func (c *Client) Refresh(ctx context.Context, e Endpoint, refresh secret.Secret) (Tokens, error)
func (c *Client) ClientCredentials(ctx context.Context, e Endpoint, scopes []string) (Tokens, error)
func parseAnswer(status int, body []byte) (Tokens, error)      // T-1759, FuzzTokenAnswer
```

- One private `do`: `POST`, `Content-Type: application/x-www-form-urlencoded`, `Accept: application/json`,
  `Accept-Encoding: identity`, no other header; `context.WithTimeout(ctx, c.Timeout)` around request and body; the
  round tripper used directly (no `http.Client`, so no redirect, no cookie jar); the body read through
  `io.LimitReader(MaxAnswer+1)`.
- `basic`: `Authorization: Basic base64(QueryEscape(id) ":" QueryEscape(secret))`; `post`: `client_id` and
  `client_secret` in the form. The form and the header are the two places `Reveal` is called; a third is
  `Challenge`.
- Classes: an error of the guard (`errors.As` to the guard's error type, as `call` does for
  `destination_not_allowed`) is `egress`; any other transport error and a deadline are `unreachable`; then by
  status and `error` as §5.6. A `2xx` other than `200` is `status`. `parseAnswer` decodes into
  `struct{ AccessToken, TokenType, RefreshToken, Scope, Error string; ExpiresIn json.RawMessage }` with a decoder
  that refuses trailing data; unknown members are ignored. `expires_in`: a JSON integer or a string of 1 to 9
  digits, 1 to 31 536 000; else unknown. Tokens through `connection.CheckToken`; `scope` kept when at most 16 384
  bytes of `0x20`–`0x7E`, else dropped (not a failure).
- The span of §5.11 is started here, as the transport's users in `call` do it; `Observe` feeds M88 and the log line
  (wired in C6).

- Commit: `credential-broker: the token requests of the two grants`.

**Run:** `./internal/modules/credentialbroker/oauth/ ./internal/modules/credentialbroker/connection/`. Green:
T-1756 to T-1760.

### C4. The administration: members, discard, consent

- `api/openapi/admin.v1.yaml`: `ConnectionSchemeType` gains the two values; `ConnectionScheme` gains `token_url`,
  `authorization_url`, `client_id`, `client_auth` (enum), `scopes`, `authorization_params`
  (`additionalProperties: string`); `ConnectionStatus` gains the two values; `Connection` gains `grant`
  (`ConnectionGrant`, with `ConnectionGrantFailure`); `ConnectionConsentStart {return_url?}`,
  `ConnectionConsent {authorization_url, expires_at}`; the operations `startConnectionConsent` (`POST`, `200`,
  permission `connection:rotate`, no idempotency key: mark it as the operations that refuse the header are marked;
  find how `rotate`-like operations returning a secret do it) and `revokeConnectionConsent` (`DELETE`, `204`,
  `connection:delete`), tag `connections`. `make generate`.
- `cbadmin/connections.go`: create and update read and write the members; the update computes
  `connection.DiscardOf`, deletes the client secret first when `Credential` (as today), and relies on the database
  for the grant; the answer and the audit detail say `credential_discarded`, `grant_discarded` (the latter true when
  a row of grant or consent existed: read before the update). `view.go`: the `grant` member from
  `GetConnectionGrantView`, the status from `connection.StatusOf`. `credential.go`: writing clears the failure
  (`ClearGrantFailure`); revoking deletes grant and consent (`DeleteConnectionGrant`, `DeleteConnectionConsent`) and
  says `grant_discarded`.
- `cbadmin/consent.go`:

```go
type ConsentOptions struct{ RedirectURI string; TTL time.Duration } // RedirectURI empty: the start answers invalid_state
func (s *Server) StartConnectionConsent(…)   // §5.4, in the order of its steps
func (s *Server) RevokeConnectionConsent(…)  // deletes grant and started consent; 409 invalid_state when neither existed
func CheckReturnURL(raw string) (canonical, host string, err error)
```

  `cbadmin.Options` gains `Consent ConsentOptions`, set by `Register` (as the sealer is); the
  module learns the redirect address from the composition root (C6). The verifier is sealed with the admin sealer
  under `id` (a new UUID). The row keeps `state_hash`; the state is in the answer only. The answer sets
  `Cache-Control: no-store`.
- Declarative (`internal/kernel/…` is not where the member lives: follow 15.1's files under the module) and
  `internal/cli/connections.go`: the members as flags (`--token-url`, `--authorization-url`, `--client-id`,
  `--client-auth`, `--scope` repeatable, `--authorization-param name=value` repeatable), `consent`,
  `revoke-consent`; the plan's conflict line when `DiscardOf` is true in either member and the target has a client
  secret or a grant.
- Commit: `credential-broker: starting and revoking the consent of a connection`.

**Run:** `./internal/modules/credentialbroker/... ./test/apitest/... ./internal/cli/ ./internal/kernel/admin/`.
Green: T-1768 to T-1776.

### C5. The data plane: renewal, the mark, the return

`call/resolve.go`, `call/renew.go`:

```go
var ErrConsentRequired = errors.New("consent required")
type RenewalError struct{ Class string; RetryAfter time.Duration }  // errors.As; Error() names the class only

type ResolverOptions struct { /* … of 15.2 … */
    OAuth *oauth.Client; Sealer *vault.Sealer; TokenTimeout time.Duration
}
type Resolved struct { /* … of 15.2 … */ GrantID uuid.UUID; Renewable bool } // GrantID: access_id of the token in Secret
func (r *Resolver) Refused(ctx context.Context, tenant uuid.UUID, v Resolved) // RefuseGrantToken; drops the cache entry; errors logged, never returned
```

- `Resolve` for the three static types is unchanged. For the two new ones, after the checks of 15.2 (access,
  `enabled`, the client secret): the table of §5.6. A usable token is unsealed and returned as
  `Resolved{Scheme: connection.Scheme{Type: "bearer"}, Secret: token, …}`; the cache entry expires at
  `min(now+ttl, renewAt)` where `renewAt = expires − min(60 s, lifetime/2)` and lifetime is
  `access_expires_at − access_obtained_at`; times compare against `db_now` of the read, then the process clock
  offset by it.
- `renew(ctx, p, conn)`: single flight keyed by tenant and connection (`golang.org/x/sync/singleflight` if the
  module already depends on it, else a map of channels; no new dependency), run on a context detached from the
  first caller (`context.WithoutCancel`) and bounded by `TokenTimeout + 10 s`, so a caller that leaves does not
  cancel the renewal the others wait for. Inside: the loop of §5.6 steps 2 to 6, each database step its own short
  transaction in the tenant's session. Constants: `leaseSlack = 20 * time.Second`, `pollEvery = 250 *
  time.Millisecond`, `waitSlack = 5 * time.Second`, `settleTries = 3`, `backoffBase = 5 * time.Second`,
  `backoffMax = 5 * time.Minute`, `refusedMinAge = 60 * time.Second` (in SQL), `marginMax = 60 * time.Second`.
- The backoff interval passed to `FailGrant` is computed from the row's `failures` returned by the lease.
  `invalid_grant` on a refresh passes `$drop = true`. A failure before a lease exists (the guard refusing, the
  client secret not opening) still takes the lease first: the record needs the row.
- After a failure the resolver returns `RenewalError{Class, RetryAfter}`; for `invalid_grant` on a refresh,
  `ErrConsentRequired`. The cache never holds a failure: the row's `retry_at` is the memory, read at each call
  (one statement, no token request).
- `handler.go`: `connection()` maps `ErrConsentRequired` to `409 consent_required` and `RenewalError` to
  `502 renewal_failed` with `Retry-After` (seconds rounded up, 1 to 300), except class `egress`, which keeps the
  code `renewal_failed` (the call's own `destination_not_allowed` is about the base address). `modifyResponse`:
  when the status is `401` and `Resolved.Renewable`, `go`-less call of `Refused` with a context of two seconds
  detached from the request, before the answer's headers are written. The two codes join the list and the titles.
- `call/callback.go`:

```go
type CallbackOptions struct {
    DB *pgxpool.Pool            // the gateway role's, as the resolver's
    Unsealer *vault.Unsealer; Sealer *vault.Sealer; OAuth *oauth.Client
    RedirectURI string; Now func() time.Time; Logger *slog.Logger; Metrics Metrics; Invalidate func(tenant uuid.UUID)
}
var ConsentOutcomes []string    // connected, denied, provider_error, expired, connection_changed, exchange_failed, unavailable
func NewCallback(o CallbackOptions) http.Handler
```

  The steps of §5.5 in order; `const callbackSlots = 16` (a buffered channel, taken without waiting);
  `const maxQuery = 4096`. The query is parsed by hand over `r.URL.RawQuery` split on `&` (a `;` or a repeated
  name is `invalid_request`), values through `url.QueryUnescape`. `TakeConnectionConsent` runs on the pool with no
  tenant session; everything after runs in the session of the row's tenant (the helper the resolver uses to open
  one from a tenant ID). The redirect: `url.Parse(return_url)`, `Query().Set("consent", …)` and `Set("error", …)`,
  `303`. The answers without a return address are written by hand (`Content-Type: application/json`). The audit
  row (`RecordConnectionConsent`) is in the transaction of step 8 on success and in a short one of its own on
  failure; its failure is logged and does not change the answer.
- `Handler.ServeHTTP`: first, `if h.callback != nil && isCallback(r.RequestURI)` where `isCallback` is true for
  exactly `/-/oauth/callback` or that followed by `?`. The server's dispatch of `/-/` to the broker is 15.2's and
  unchanged; check that `/-/oauth/callback` (no connection name segment) reaches `ServeHTTP` and is not refused
  earlier by the target's parser.
- Commits: `credential-broker: renewal on demand, one at a time across replicas`;
  `credential-broker: the return of a consent`.

**Run:** `./internal/modules/credentialbroker/... ./internal/server/`, and
`go test -race ./internal/modules/credentialbroker/call/`. Green: T-1777 to T-1800, T-1811.

### C6. The shell: configuration, telemetry, wiring

- `internal/config/broker.go`: the two keys of §5.11 with their checks (`checkPublicOrigin` of `auth.go` is reused:
  move it where both read it if it is not exported; no change of its behaviour);
  `func (c CredentialBroker) RedirectURI() string` — empty unless `Call.Enabled` and the origin is set, else origin
  + `/-/oauth/callback`. The reference of the configuration and the example file.
- `internal/telemetry/broker.go`: M88 `TokenRequest(ctx, grant, outcome string, d time.Duration)`, M89
  `Consent(ctx, outcome string)`; the lists of values next to M85's; M85's list has sixteen.
- `cmd/pandokos/serve_broker.go`: one `oauth.NewClient(guard.Transport(false), guard.Within(networks),
  cfg…TokenTimeout, observe)` shared by the resolver and the return; `vault.NewSealer` for the gateway role's pool
  in the module's domain; `call.Options.Callback = call.NewCallback(…)` when `RedirectURI() != ""`. `observe` writes
  the log line `token request` and M88. `modules.go`: the module's options gain the redirect address for `cbadmin`
  (every role computes it from the same configuration; the administration needs no listener for it).
- Commit: `credential-broker: the keys, the instruments and the wiring of renewal`.

**Run:** `./cmd/... ./internal/config/ ./internal/telemetry/ ./test/instance/ -run 'Broker'`. Green: T-1801 to
T-1807, and the repository tests but T-R168.

---

## Part D — CI, container, chart, upgrade

- No new job, image or dependency. The chart and the compose example gain the two keys, commented, with one line
  on publishing `/-/oauth/callback` and nothing else of `/-/` to browsers.
- `test/upgrade`: the schema number 32; T-1809 (a destination that names the new type is created by the new
  binary, then listed and served by v0.5.0).
- The fuzz seeds of T-1756 are in the list CI runs as tests.
- Commit: `credential-broker: the upgrade and the examples for renewing credentials`.

**Run:** `./test/upgrade/ ./test/repo/` (and `helm lint` if the chart's test is local).

---

## Part E — Documents

- **`docs/adr/0100-credentials-that-renew-themselves.md`**, status `proposed`, in the index. Context (BRK-10; what
  15.1 and 15.2 left). Decisions, one paragraph each with the alternative refused: D-1 to D-6 (the types, bearer
  only, confidential clients, the free map); D-7, D-8 (the two tables, the access token stored, the gateway role
  seals); D-9, D-10 (the two classes of discard, the settings version); D-11 to D-19 (the consent: who starts,
  state and verifier, what binds whom, where the return is and why, the return address, `iss`); D-20 to D-25
  (renewal, the lease, the settle, the classes, the `401`, the unknown lifetime); D-26, D-27, D-29 (states, codes,
  the event, the audit); D-30 (no revocation). The lists T-R166 reads, verbatim. **Residuals**, under that heading:
  whoever opens the authorization address decides the account (§5.4); a process that dies between the provider's
  answer and the commit (§5.6); a consent that ended is noticed at the next call; a renewal has no row of
  `connection_call`.
- Amendments, each a dated section at the end of its record: 0098 (five types; the discard in two classes; the
  status has five values), 0099 (sixteen codes; `/-/oauth/callback` is the one target under `/-/` without a
  Pandokos credential; a `401` marks a renewable token; a renewal precedes the record of the call), 0020 (two
  codes), 0038 (the token address is a tenant's destination; the authorization address is not dialled), 0055 and
  0063 (the two lines, their keys), 0062 (M88, M89), 0072 (a type of a second module; the database checks the form
  of a destination's types, the administration their existence), 0081 (the gateway role seals what the broker
  obtains and writes `connection_grant`; the worker does not), 0082 (L-24, fourth amendment, verbatim from the
  lint), 0088 (a module's migration may write the audit log and the event log through definer functions of its
  own, listed in the lint).
- `docs/operations/connections.md`: the two types with one example each; registering the redirect address;
  publishing the one path; starting a consent and what the caller must do with the address (its own session, the
  return's parameters, ten minutes, one use); the states and what to do in each; the classes; the event and how to
  subscribe; rotating a client secret; what discards a consent; "a provider that gives a refresh token only when
  asked, or only at the first consent, needs its parameters in `authorization_params`"; refresh tokens that expire;
  a `401` and one retry by the client; ending a consent at the provider; after a move, the redirect address.
- References: `configuration.md`, `telemetry.md` (M88, M89, the lines), `events.md` and `docs/reference/events`
  (generated), `audit.md` (three actions), `tenant-move.md` (one paragraph), `declarative.md`, `upgrade.md`
  (schema 32; 0032 rolls), `docs/reference/permissions.md` (generated; the two operations under their
  permissions), the CLI reference.
- `planning/epics/15-credential-broker/epic.md`, section 15.3: "the token address is reached through the egress
  guard; the authorization address is opened by the person's browser"; "renewed before it expires, and after the
  external API refused it, for the calls that follow". 15.4 gains the items of §11. `docs/requirements`: BRK-10 is
  **not** edited (its reading is in §3 and in ADR 0100); if the maintainer wants the wording aligned, it is his
  change.
- `docs/architecture/ownership.yaml`: the two tables, the kernel migration under the kernel.
- Commit: `docs: ADR 0100, renewing credentials`.

**Run:** `./test/repo/ ./test/ownership/`, the link and spelling checks of `make check` that concern documents.
Green: T-R168.

---

## Part F — Verification and the closing run (an agent that wrote none of the parts)

1. Read sprint.md; for each row of §9 find the test by its ID, read it, and judge whether it proves the row. A test
   that asserts less than its row is a finding. T-1804 is read line by line: every output is searched, and the one
   allowed place of the state is asserted. T-1780 to T-1782 and T-1784 are read for real concurrency (two
   resolvers, a held provider), not for sequential calls.
2. Walk §8: each decision has code and a test. Walk the threat tables of §5.5 and §5.9: each row has a test. The
   lists in the code, in ADR 0100 and in the guide are the same.
3. Read `0031` against §5.2 and §5.3 by hand: every grant, every `WHERE` of `TakeGrantLease`, `SettleGrant`,
   `FailGrant`, `StoreConsentGrant`; that no statement of the gateway role stores a token without the
   settings-version fence; that `connection_consent_take` can return a row by nothing but the hash.
4. **The closing run**, once: `go build ./... && go vet ./...`; `golangci-lint run`; `go test` over
   `go list ./... | grep -v llmgateway/limits`, in independent pieces at the same time, filtered;
   `go test -race ./internal/modules/credentialbroker/... ./test/fakeidp/`;
   `go test -run Fuzz ./internal/modules/credentialbroker/...`; `make generate-check secrets vuln`;
   `make test-upgrade`.
5. Search: `grep -rn 'Reveal(' internal/modules/credentialbroker --include=*.go | grep -v _test` (the functions of
   T-R165); `grep -rn 'error_description' internal --include=*.go | grep -v _test` (nothing reads it);
   `git diff origin/main --stat -- internal/modules/llmgateway .github/workflows` (no non-test file, no workflow);
   `git diff origin/main --name-only -- '*/migrations/sql/' test/probe` (0031, 0032, the probe's rename);
   `grep -rni 'credential.broker\|connection' internal/kernel/store/migrations/sql/0032_event_types.sql` (nothing);
   `grep -rn '0031_probe' .` (nothing).
6. Signatures and sign-off: `git -c gpg.ssh.program=ssh-keygen -c gpg.ssh.allowedSignersFile=.github/allowed_signers
   log --format='%h %G? %s' origin/main..HEAD` shows `G` on every line; `git log --format='%B' origin/main..HEAD |
   grep -ci 'co-authored\|generated with'` is 0; both secret scans print `no leaks found`.
7. Report: findings by severity with file and line; the deviations each part declared, with a judgement; what §13
   "As built" must say. Fix nothing: the orchestrator assigns the fixes.
