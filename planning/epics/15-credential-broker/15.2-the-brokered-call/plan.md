# Sprint 15.2 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. This plan adds the contracts (signatures, SQL, keys) and the
  order of work; where the two disagree, sprint.md wins and the disagreement is reported.
- Branch: `sprint/credential-s2`. Parts run in order, each by an agent that reads sprint.md, this file and the rules
  below, and nothing of an earlier conversation.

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
   `.gitleaks.toml` is not a fix. Canary values are built at run time.
5. **The product is generic.** Name no integrator, customer or other project anywhere. English, the style of the
   files around. KISS.
6. **Which tests to run.** While working: the tests of what you change. Before closing a part, once: `go build ./...`,
   `go vet ./...`, `golangci-lint run --new-from-rev origin/main`, the packages listed under "Run" of the part, and
   always `go test ./test/repo/ ./test/ownership/`. No `-count=1` unless a test is flaky. The whole suite,
   `make test-upgrade` and `make vuln` run once, in part F. If a change could break something the part did not run,
   the report says what. A clean tree, everything committed, then a short report: commits, results, deviations, what
   the next part must know.
7. `llm-gateway` is not changed: no non-test file under `internal/modules/llmgateway`. The broker copies the few
   lines it needs (the status writer, the method label) rather than import the gateway's packages, which the linter
   refuses anyway.

## Environment

- The test database and Valkey are running: do not run `make db-down` or `make valkey-down`; stop only what you
  started. If they do not answer, the orchestrator's prompt says how to start them.
- Filter test output: `go test ... 2>&1 | grep -E '^(\s*---|FAIL|ok|panic)' | head -100`.
- Do not run the tests of `internal/modules/llmgateway/limits`.
- `make generate` after a change of a query file; `make migrations-sum` after a change of a migration; stale
  `local/next*` binaries are rebuilt after the migration exists.

---

## Part A — Scaffolding (no behaviour)

One commit; the suite is as green as before it.

- `internal/modules/credentialbroker/call/doc.go` and the exported names of part C with bodies that return
  `errors.New("not implemented")` or a `501`, so that part B compiles: `Options`, `New`, `Handler.ServeHTTP`,
  `ResolverOptions`, `NewResolver`, `Resolver.Resolve`, `Invalidate`, `Flush`, `Resolved`, the three errors, `Recorder`,
  `Call`, `NewRecorder`, `Metrics`, `Observation`, `Authenticator`, `FailureRecorder`, `AuthFailure`, the code
  constants, `RequestHeadersRemoved`, `ResponseHeadersRemoved` (the lists as data, for T-R162).
- `docs/architecture/ownership.yaml`: the package `call` under the module; the table is added with C2.
- `internal/kernel/egress`: the constant `BlockNetworkNotAllowed = "network_not_allowed"` is declared and is **not**
  yet in `BlockReasons` (tests count the reasons); `Guard.Within` is declared and returns a transport that refuses
  every request with `BlockScheme`.
- `internal/server`: `Options.Broker http.Handler`, stored and unused.
- `internal/config/broker.go`: the struct `CredentialBrokerCall` under `CredentialBroker.Call` with no key yet.
- Commit: `credential-broker: the skeleton of the brokered call`.

**Run:** `./internal/modules/credentialbroker/... ./internal/kernel/egress/ ./internal/server/ ./internal/config/
./cmd/...`.

---

## Part B — Tests (written first, failing, committed alone)

Every test of §9, with its ID in the comment above the function. A test that already passes on the skeleton is
wrong or proves nothing: report it.

| Tests | File |
|---|---|
| T-1701 to T-1704 | `call/target_test.go`, `call/fuzz_test.go` (seeds in `testdata/fuzz/FuzzTarget`) |
| T-1705 to T-1708 | `call/headers_test.go` |
| T-1709 to T-1728, T-1744, T-1745, T-1747 | `call/*_test.go` (package `call_test`) over the helper below |
| T-1729 | `internal/kernel/egress/within_test.go` |
| T-1730 to T-1732, T-1735, T-1737 | `call/resolve_db_test.go`, `call/record_db_test.go` |
| T-1733, T-1734, T-1736 | `internal/modules/credentialbroker/migrations/upgrade_0030_db_test.go`, `test/isolation`, `lifecycle_db_test.go` |
| T-1738, T-1739, T-1741, T-1743, T-1748 | `test/instance/broker_test.go` (and `canaries.go`) |
| T-1740 | `internal/server/broker_test.go` |
| T-1742 | `internal/config/broker_test.go` |
| T-1746 | `internal/telemetry/broker_test.go` |
| T-1749 | `test/upgrade` (tag `upgrade`) |
| T-R161 to T-R164 | `test/repo/broker_test.go` |

Notes for the writer:

- **The helper** `call/calltest_test.go`: `newAPI(t)` starts the fake external API (an `httptest.Server`, plain and
  TLS variants) that records every request (the raw request line read from the connection for T-1703 and T-1717, the
  headers, the body) and answers by a script; `newBroker(t, opts)` builds a `call.Handler` with
  `testutil.TestGuard`, `guard.Within(127.0.0.0/8)`, a fake `Authenticator` (a map from a presented value to a
  principal), a fake resolver and a fake recorder behind the interfaces of part C4, an in-memory span exporter and a
  captured logger; it serves the handler from an `httptest.Server` so that tests are real HTTP calls. The base
  address of a fake connection is `http://127.0.0.1:<port>/base` with `Private: true`; for the public class use a
  name (`localhost`) and expect the refusal.
- T-1703 and T-1717 compare the request line the API read from the wire, not `r.URL`.
- T-1719 and T-1720 prove streaming with pipes and channels (the API signals what it has read before the caller
  writes the rest), never with sleeps. T-1721 uses timeouts of tens of milliseconds.
- T-1732 follows `internal/modules/llmgateway/credentials/invalidation_test.go` and the two-instance tests
  (`two_instances_db_test.go`): two resolvers, each with a `store.Listener`, one database.
- T-1743 follows T-1680 (`cbadmin/canary_db_test.go`) and `test/instance/canaries.go`: one credential per scheme and
  one Pandokos key, built at run time; searched in the bodies and headers the caller received, what the API received
  (for the Pandokos key), the captured log, the exported spans, the metrics text, `apitest.Snapshot` of every table.
  The last case makes the API echo the credential in a body and asserts that the caller receives it: the residual of
  §5.4, so that a later change of that behaviour is a decision.
- T-1747 is skipped under `-short`; it runs in the closing run and under the race detector.
- Changed tests of §9 are changed here, to their new expectation, in the same commit.

Commit: `credential-broker: tests of the brokered call (failing)`.

**Run:** the packages of the table compile (`go vet`), and each new test fails; `./test/repo/ ./test/ownership/`
fail only in the tests this part changed.

---

## Part C — Implementation

### C1. The kernel: a transport bounded by networks

`internal/kernel/egress/guard.go`:

```go
// Within returns a transport of the private class that connects only to addresses inside one of networks: its own
// connection pool, no proxy. An empty list reaches nothing. An address outside is refused as network_not_allowed; a
// forbidden address is refused as such whatever the list.
func (g *Guard) Within(networks []netip.Prefix) http.RoundTripper
```

- A control hook `g.within(networks)`: not TCP and unparsable as today; `a = addr.Unmap().WithZone("")`;
  `classify(a) == AddrForbidden` → `BlockForbiddenAddress`; no prefix contains `a` → `BlockNetworkNotAllowed`. The
  prefixes are masked copies taken at the call.
- The transport is `g.transport(Options{ConnectTimeout: g.connect, RootCAs: g.rootCAs}, control, false)` with `Proxy`
  nil, kept in a list the guard closes in `CloseIdleConnections` (as `keyTrans`).
- `guardedTransport` gains `within []netip.Prefix` (nil: unchanged behaviour): `preflight` allows `http` and `https`,
  refuses user information, and applies the same two checks to an address literal.
- `BlockReasons` gains `BlockNetworkNotAllowed` as its seventh entry; `blockedCount` is `[7]`. Update what lists the
  reasons: `stats_test.go`, the source of M16 in `internal/telemetry`, `docs/reference/metrics.md` (part E).

Commit: `egress: a transport bounded by networks`. **Run:** `./internal/kernel/egress/ ./internal/telemetry/
./internal/modules/llmgateway/gateway/ ./cmd/...` (they import the guard).

### C2. Migration 0030, the statements, the lifecycle

`internal/modules/credentialbroker/migrations/sql/0030_connection_calls.sql` (then `make migrations-sum`;
`git mv test/probe/sql/0030_probe.sql test/probe/sql/0031_probe.sql` with its header and every reference):

```sql
-- pandokos:compatible-from 27
-- The brokered call (sprint 15.2): the record of each call, and the notifications that let every instance forget
-- a connection that changed. Additive: a binary of the previous release ignores the table and knows the payload.

CREATE TABLE pandokos.connection_call (
    tenant_id       uuid        NOT NULL,
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    started_at      timestamptz NOT NULL DEFAULT now(),
    request_id      text        NOT NULL,
    connection_id   uuid        NOT NULL,
    connection_name text        NOT NULL,
    actor_id        text        NOT NULL,
    actor_name      text        NOT NULL,
    key_id          text        NOT NULL,
    method          text        NOT NULL,
    CONSTRAINT connection_call_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT connection_call_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT connection_call_request_id_format CHECK (request_id ~ '^[0-9a-f]{32}$'),
    CONSTRAINT connection_call_method_valid
        CHECK (method IN ('GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS')),
    CONSTRAINT connection_call_text_lengths CHECK (char_length(connection_name) BETWEEN 1 AND 63
        AND char_length(actor_id) BETWEEN 1 AND 128 AND char_length(actor_name) <= 255
        AND char_length(key_id) <= 128)
);
CREATE INDEX connection_call_request_idx ON pandokos.connection_call (tenant_id, request_id);

CREATE TRIGGER connection_call_tenant_open BEFORE INSERT ON pandokos.connection_call
    FOR EACH STATEMENT EXECUTE FUNCTION pandokos.tenant_open();

ALTER TABLE pandokos.connection_call ENABLE ROW LEVEL SECURITY;
ALTER TABLE pandokos.connection_call FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON pandokos.connection_call
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

GRANT INSERT (tenant_id, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method)
    ON pandokos.connection_call TO pandokos_gateway;
GRANT SELECT ON pandokos.connection_call TO pandokos_admin, pandokos_worker;
GRANT DELETE ON pandokos.connection_call TO pandokos_worker;

-- Every change of a connection, of its credential or of its access tells the instances that vault data of the
-- tenant changed: the payload the caches of every release know.
CREATE TRIGGER connection_notify AFTER INSERT OR UPDATE OR DELETE ON pandokos.connection
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_vault();
CREATE TRIGGER connection_credential_notify AFTER INSERT OR DELETE ON pandokos.connection_credential
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_vault();
CREATE TRIGGER connection_service_account_notify AFTER INSERT OR DELETE ON pandokos.connection_service_account
    FOR EACH ROW EXECUTE FUNCTION pandokos.notify_vault();
```

- `started_at` and `id` are the database's; the row has no `updated_at`, so it takes no `row_guard`. If the schema
  lint asks a tenant-scoped table for something this text lacks, follow the lint and report it; if L-24 has a finding
  for a trigger on a table of this release, the finding is examined, not silenced (0028 is above `compatible-from`).
- `queries/sql/calls.sql` (then `make generate`):

```sql
-- name: GetConnectionForCall :one
-- The gateway role, in the session of the caller's tenant: the connection with its sealed credential, if any.
SELECT c.id, c.name, c.base_url, c.private, c.scheme, c.header_name, c.username, c.enabled, c.use_all,
       k.id AS credential_id, k.key_version, k.sealed
  FROM pandokos.connection c
  LEFT JOIN pandokos.connection_credential k ON k.connection_id = c.id
 WHERE c.name = sqlc.arg(name)::text;

-- name: ListConnectionAccountsForCall :many
SELECT a.service_account_id FROM pandokos.connection_service_account a
 WHERE a.connection_id = sqlc.arg(connection_id)::uuid ORDER BY a.service_account_id;

-- name: InsertConnectionCall :exec
INSERT INTO pandokos.connection_call (tenant_id, request_id, connection_id, connection_name, actor_id, actor_name,
                                      key_id, method)
VALUES (sqlc.arg(tenant_id)::uuid, sqlc.arg(request_id)::text, sqlc.arg(connection_id)::uuid,
        sqlc.arg(connection_name)::text, sqlc.arg(actor_id)::text, sqlc.arg(actor_name)::text,
        sqlc.arg(key_id)::text, sqlc.arg(method)::text);

-- name: EraseTenantConnectionCalls :execrows
DELETE FROM pandokos.connection_call c
 WHERE c.id IN (SELECT d.id FROM pandokos.connection_call d ORDER BY d.id LIMIT sqlc.arg(batch)::integer);

-- name: CountConnectionCallsUpTo :one
SELECT count(*) FROM (SELECT 1 FROM pandokos.connection_call LIMIT sqlc.arg(batch)::integer) s;
```

- `module.go`: `Tables()` has `connection_call` (sorted). `lifecycle.go`: the eraser deletes the connections as
  today, then one batch of calls, and returns `CountConnectionCallsUpTo`; `movedTables` gains `connection_call`
  (`ClassRecord`, order 68, export ordered by `tenant_id, id`), in the form of the three there.
- `test/isolation/spec.go`: the table, its grants (the matrix of §5.9) and a fixture; `ownership.yaml`; the
  database guide is part E.

Commit: `credential-broker: the record of calls and the notifications (0030)`. **Run:**
`./internal/modules/credentialbroker/... ./internal/kernel/store/... ./internal/kernel/module/ ./internal/kernel/move/
./internal/kernel/lifecycle/ ./test/isolation/ ./test/probe/...`.

### C3. The target and the headers (no I/O)

`call/target.go`:

```go
// Prefix is the raw prefix of a brokered call on the data-plane listener.
const Prefix = "/-/connections/"

// target is a request target that passed the rules: the name of the connection, and the rest of the path and the
// query as the caller sent them.
type target struct{ name, rest, query string; hasQuery bool }

// parseTarget reads the raw target of a request (r.RequestURI). errNotConnection: under "/-/" but not a
// connection; errNoSuchName: a name no connection can have; errPath: the rest breaks a rule.
func parseTarget(raw string) (target, error)

// join returns the URL of the outgoing request, or an error when what it built is not base path + rest.
func join(base *url.URL, t target) (*url.URL, error)
```

- `parseTarget`: the steps of §5.3, points 1 to 4, in that order. The byte set is a 256-entry table. The dot-segment
  check: `checkSegment(seg string) bool` decodes with a decoder of its own that accepts `%XX` only (the bytes were
  validated), loops while the text changes, three rounds at most, and at each round splits at `/` and `\`, cuts each
  piece at `;`, and refuses `.`, `..` and a byte below `0x20` or `0x7F`. The first round's empty-segment rule applies
  to the raw segments only.
- `join`: `u := *base`; `raw := base.EscapedPath() + t.rest` (an empty result is `/`); `u.Path, err =
  url.PathUnescape(raw)`; `u.RawPath = raw`; `u.RawQuery = t.query`; `u.ForceQuery = t.hasQuery && t.query == ""`;
  `u.Fragment, u.RawFragment = "", ""`; then `u.EscapedPath() != raw` is the error.

`call/headers.go`:

```go
// RequestHeadersRemoved and ResponseHeadersRemoved are the closed lists of §5.4: exact names (canonical form) and
// prefixes. T-R162 compares them with ADR 0099.
var RequestHeadersRemoved, ResponseHeadersRemoved HeaderList
type HeaderList struct{ Names, Prefixes []string }

// outgoing returns the header of the outgoing request: what the caller sent without the list, without what its
// Connection headers name and without the connection's own header, then the credential by the scheme.
func outgoing(in http.Header, s connection.Scheme, secret secret.Secret) http.Header

// inject writes the credential. It is the one function of the package that calls Reveal; it returns the value it
// wrote, for the echo filter, and nothing else keeps it.
func inject(h http.Header, s connection.Scheme, sec secret.Secret) (injected string)

// filterResponse removes the list, what the answer's Connection headers name, and every header that echoes; it
// returns how many it removed as echoes.
func filterResponse(h http.Header, secret, injected string) (echoes int)
```

- The names of `connection.Scheme` and of its members are those of 15.1 (`connection/connection.go`); use them as
  they are.
- `Host`, `Content-Length`, `Transfer-Encoding` and the trace headers are handled where the request is built (C5);
  the list still names them, so that the document and the code agree.

Commit: `credential-broker: the request target and the header rules`. **Run:**
`./internal/modules/credentialbroker/call/ -run 'T17(0[1-8])|Fuzz'` (by the test names part B gave them).

### C4. The resolver and the recorder

`call/resolve.go` (signatures in §5.8):

```go
type ResolverOptions struct {
	DB            *store.DB       // the gateway pool
	Keyring       *vault.Keyring
	Logger        *slog.Logger
	Now           func() time.Time
	CredentialTTL time.Duration   // cache.credential_ttl
	DataKeyTTL    time.Duration   // cache.data_key_ttl
}
var (
	ErrNotFound     = errors.New("call: no such connection")        // also: the account is not admitted
	ErrDisabled     = errors.New("call: the connection is disabled")
	ErrNoCredential = errors.New("call: the connection has no credential")
)
// NotAdmitted reports whether err is ErrNotFound for a connection that exists and does not admit the account;
// the handler reads it for the line only.
func NotAdmitted(err error) bool
```

- The key domain is the module's (`vault.NewDomain("credential-broker", "connection-credentials")`): move
  `credentialDomain` of `module.go` to a small package both can import, or export it from where it is; one literal
  (the repository test reads it).
- `Resolve`: the cache; on a miss, `DB.WithTenant(p.TenantID)`: `GetConnectionForCall` (`store.ErrNoRows` →
  `ErrNotFound`), then `ListConnectionAccountsForCall` unless `use_all`. Checks in the order access (the principal's
  `ID` in the list, or `use_all`), `enabled`, credential. Then `Unsealer.Unseal(ctx, tenant, credentialID, keyVersion,
  sealed)`; a `*vault.UnsealError` is logged as the gateway's opener does (`credential cannot be opened`,
  `request_id`, `data_key_version`, `kek_version`, `cause`; no tenant) and returned as its `Err`. A database error is
  `fmt.Errorf("%w: %w", vault.ErrUnavailable, err)`.
- The cache: `map[tenant.ID]map[string]entry` with `entry{resolved Resolved; all bool; accounts map[string]struct{};
  expires time.Time}`; one mutex; an `epoch` bumped by every invalidation, read before the database and compared
  before the put; `maxEntries = 10000`, a full map is emptied. Only an entry that passed `enabled` and has a
  credential is stored (the access check runs on every call, cached or not, so an entry is stored whoever asked).
- `Invalidate(payload)`: as `credentials.Opener.Invalidate`: the ignored payloads; `vault:` and `tenant:` drop the
  tenant in the unsealer first and then in the map; anything else flushes. `Flush` empties both.

`call/record.go`:

```go
// Call is the record of a brokered call: who began it, through which connection, as which request.
type Call struct {
	Tenant                       tenant.ID
	RequestID                    string
	ConnectionID, ConnectionName string
	Actor                        audit.Actor
	Method                       string
}
// Recorder writes the record of a call before the call is forwarded.
type Recorder interface{ Record(ctx context.Context, c Call) error }
// NewRecorder returns the recorder of the gateway pool: one insert in the tenant's session, under a deadline of 5 s.
func NewRecorder(db *store.DB) Recorder
```

The handler asks for the connection through an interface too (`Connections`, the one method `Resolve`), so that the
pipeline's tests need no database.

Commit: `credential-broker: the connection of a call, its cache, its record`. **Run:**
`./internal/modules/credentialbroker/... ./internal/kernel/vault/`.

### C5. The handler

`call/handler.go`:

```go
type Authenticator interface {
	Authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error)
}
// AuthFailure and FailureRecorder are the gateway's port, repeated: the audit of a failed authentication.
type AuthFailure struct{ RequestID, Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject string }
type FailureRecorder interface{ Record(ctx context.Context, f AuthFailure) (audited bool) }

type Options struct {
	Logger              *slog.Logger         // required
	Authenticator       Authenticator        // required
	Failures            FailureRecorder      // optional
	Connections         Connections          // required: *Resolver
	Recorder            Recorder             // required
	Public, Private     http.RoundTripper    // required: Guard.Transport(false), Guard.Within(networks)
	Timeout             time.Duration        // to the answer headers; positive
	MaxDuration         time.Duration        // the whole call; not below Timeout
	MaxRequestBodyBytes int64                // positive
	MaxConcurrent       int                  // positive
	Tracer              trace.TracerProvider // required
	PropagateTrace      bool
	Metrics             Metrics              // optional
	Now                 func() time.Time     // optional
}
func New(o Options) (*Handler, error)
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request)
```

- **Shape.** One `httputil.ReverseProxy` with `Rewrite`, `ModifyResponse`, `ErrorHandler`, `FlushInterval: -1`, a
  transport that picks `Public` or `Private` by the state of the request, as `gateway/proxy.go` does; the state of a
  call travels in the request context. `ServeHTTP` runs steps 1 to 7 of §5.2, then the proxy; `finish` runs by
  `defer`, also after a panic: it releases the slot, ends the spans, writes the line and the observation.
- **Step 2.** `Authorization` must be `Bearer` and a non-empty value, as `server.bearerOf`; otherwise the failure is
  `malformed`. A failure is logged as the gateway does (`authentication failed`, `listener: inference`, `request_id`,
  `reason`, `audited`) and handed to `Failures` under the same rule (`authz.FailureAuditable`).
  `authz.ErrUnavailable` is `503` with `Retry-After: 5`.
- **Step 3.** The method list first, then `parseTarget(r.RequestURI)`; a request whose `r.URL` has a scheme, a host or
  opaque data is `400`.
- **Step 5.** A buffered channel of `MaxConcurrent`, taken with `select` and `default`. M86 moves with it.
- **Step 8.** `r.ContentLength > MaxRequestBodyBytes` is `413` before the proxy; otherwise `r.Body =
  http.MaxBytesReader(w, r.Body, max)`, and `GetBody` is nil. The outgoing context:
  `context.WithTimeoutCause(r.Context(), MaxDuration, errMaxDuration)`, and a `time.AfterFunc(Timeout)` that cancels
  it with `errHeaderTimeout` and is stopped in `ModifyResponse`. A request already cancelled is not forwarded.
- **`Rewrite`**: `pr.Out.URL = join(...)`, `pr.Out.Host = base.Host`, `pr.Out.Header = outgoing(...)`; with
  `PropagateTrace`, the client span's context is injected. Never `SetXForwarded`.
- **`ModifyResponse`**: stop the timer; `101` is an error (`upstream_unreachable`, `upstream_error: protocol`);
  `filterResponse`; `resp.Trailer = nil` and a body wrapper that clears trailers at the end and notes the first byte.
  Any other status, `3xx` included, passes.
- **`ErrorHandler`** (nothing of `err` reaches an answer or a line): the caller is gone → abort; a refusal of the
  guard (an interface with `BlockedReason`, `BlockedAddr`, as the gateway's) → `403 destination_not_allowed`, the
  line `egress blocked`; `*http.MaxBytesError` → `413`; the cause `errHeaderTimeout` or `errMaxDuration` → `504`;
  anything else → `502`.
- **The writer.** A status writer of the package: ignores `WriteHeader` below 200, records the status, sets
  `X-Pandokos-Request-Id`. `problem(w, st, status, code)` writes §5.6 (no body for `HEAD`) and records the code.
  The titles are a table by code.
- **`call/observe.go`**: the line and the spans of §5.10; the outcome as `gateway/handler.go`, `outcome`, without the
  parts about usage.

```go
// Observation is what a call tells the metrics: no field can hold an identifier of a tenant, a caller, a
// connection or a destination.
type Observation struct {
	Method, Outcome, ErrorCode string
	UpstreamStatus, Echoes     int
	Duration                   time.Duration
}
type Metrics interface {
	Observe(o Observation)
	Active(delta int64)
}
```

- `internal/telemetry/broker.go`: `(*Metrics).ObserveBrokerCall(...)` and `BrokerActive(delta)` with the instruments
  of §5.10, in the catalogue's style (`metrics.go`), with the closed lists checked there (an unknown value becomes
  `_OTHER`); the Prometheus names follow the translation the others use.

Commit: `credential-broker: the brokered call`. **Run:** `./internal/modules/credentialbroker/... ./internal/telemetry/`
and `go test -race ./internal/modules/credentialbroker/call/`.

### C6. The shell: configuration, dispatch, wiring

- `internal/config/broker.go`: the five keys of §5.11 with `serveDef`, their bounds and the rule
  `max_duration >= timeout` in `validateBroker`; `Config.CredentialBroker.Call`. The description of
  `cache.credential_ttl` (`keys.go`) becomes "… in the gateway role: the upper bound on the time a disable,
  revocation or replacement of a provider credential or of a connection's credential takes to reach a call when
  notifications are not delivered; 1s to 60s". The description of `credential-broker.call.enabled` says that behind
  `upstream.proxy.url` the proxy must refuse internal destinations.
- `internal/server/server.go`: `route` sends a request whose `r.RequestURI` starts with `/-/` to `s.broker` when it
  is not nil, inside the same count of handlers; `Options.Broker` needs the inference listener.
- `cmd/pandokos/serve_broker.go`:

```go
// brokerParts are the gateway role's components of the credential broker; nil when the entry is off.
type brokerParts struct{ resolver *call.Resolver }

// setupBroker builds the resolver. It runs in setupGateway, before the notification listener is built.
func (p *process) setupBroker() error
// brokerOptions builds the handler and gives it to the server; it runs beside gatewayOptions.
func (p *process) brokerOptions(o *server.Options, m *telemetry.Metrics, tracer trace.TracerProvider) error
```

  `setupBroker` does nothing unless the process has the gateway role and `credential-broker.call.enabled`. The
  listener's `OnNotify` and `OnReset` of `setupGateway` also call `p.br.resolver.Invalidate` and `Flush` when `p.br`
  is not nil. `brokerOptions` passes `gatewayAuth{p.gw.auth}`, an adapter from `call.AuthFailure` to the gateway's
  failure auditor, `p.guard.Transport(false)`, `p.guard.Within(cfg.CredentialBroker.PrivateNetworks)`, the keys, the
  tracer and an adapter to the metrics (as `gatewayMetrics`). It logs `brokered calls enabled` once, with
  `max_concurrent` and the number of private networks.
- `test/instance`: an option that turns the entry on and lists `127.0.0.0/8`.

Commit: `credential-broker: the entry on the data plane, behind its switch`. **Run:** `./internal/config/
./internal/server/ ./cmd/... ./test/instance/ ./internal/modules/credentialbroker/...`.

Also: a warning of the configuration (`brokerWarnings`) when `credential-broker.call.enabled` is true and
`upstream.proxy.url` is set, saying that the proxy must refuse internal destinations; a test of it, and a row in the
warnings of `docs/operations/configuration.md`.

---

## Part D — CI, container, chart, upgrade

- No workflow changes. If the fuzz job lists its targets, add `FuzzTarget`.
- **Chart.** No template changes: `config` is passed through, and the path is served by the inference Service and
  Ingress. Check `values.schema.json` accepts `config.credential-broker.call.*`; add the commented example to
  `values.yaml` and one sentence to the chart's README: brokered calls leave from the gateway pods, so the egress of
  the gateway role must allow the destinations, the private networks included. `make chart-lint`.
- **Compose.** A commented `PANDOKOS_CREDENTIAL_BROKER_CALL_ENABLED: "true"` beside the other optional variables of
  `deploy/compose/compose.yaml`; nothing in the replicas and bridge files unless they list variables per role.
- **Upgrade.** `make previous-binary`; grep the tagged tests (`container`, `compose`, `kind`, `chart`, `upgrade`,
  `drill`, `transit`, `idp`) for a hard-coded schema version 29 or 30, a count of tables, of metrics, of keys or of
  egress reasons, and move them.
- `make check generate-check secrets`.

Commit (if anything changed): `credential-broker: chart and Compose examples of the brokered call`.

---

## Part E — Documents

One commit: `docs: the brokered call (ADR 0099)`.

1. **`docs/adr/0099-the-brokered-call.md`**, status `proposed`, in the index. Context: BRK-03 to BRK-07; the first
   integrator's needs in generic words (an adapter written for the API changes its base address and its credential;
   it must tell the two origins of an error apart; nothing is buffered). Decision, numbered: the entry (D-1 to D-4);
   the caller's credential (D-5); the order of the checks and what a refusal reveals (D-6, D-12); the request target
   (D-7); the two closed lists, written out in full, and the injection (D-8, D-9); the body is not scanned and
   redirects are returned (D-10, D-11); the error contract with the table of codes (D-13); the egress (D-14 to D-19);
   the cache and the notification (D-20, D-21); the record of a call and why it is neither an audit row nor a log
   line (D-22 to D-25). Consequences: the residuals of §5.3, §5.4 and §5.7, word for word; what 15.3 and 15.4
   inherit. Alternatives considered: a listener of its own; the credential in several places; refusing redirects;
   scanning bodies; an audit row per call; a kernel cache and a `Register` that wires listeners.
2. **Amendments** (a History line and, where the text of the decision changes, the changed sentence):
   - ADR 0020: the three codes; on the broker's entry the body is the problem of the administration API, the header
     is the same.
   - ADR 0038: the third transport and its reason; decision 6 gains the sentence about names chosen by tenants.
   - ADR 0055: a connection's name and address are tenant data; the client span of a brokered call has the method
     only; the record of calls is the tenant's.
   - ADR 0062: M84 to M87. ADR 0063: the line `brokered call`.
   - ADR 0081: the gateway role serves brokered calls on the inference listener and inserts `connection_call`.
   - ADR 0088, decision 8: the three answers of §5.12.
   - ADR 0098: History: the mark is enforced on the dialled address since this sprint.
3. **`docs/operations/connections.md`**: a section "Calling through a connection": the address, the credential, what
   is removed in each direction (the two tables), how to tell an error of Pandokos from one of the API, the codes,
   redirects, limits and timeouts, turning it on, the role and the access a program needs (§11 of 15.1), revocation
   and its delay, the record of calls; and "What it does not do": bodies are not scanned (do not point a connection
   at an endpoint that echoes its request), cookies, upgrades, retries, the proxy requirement.
4. **References:** `metrics.md` (M84 to M87; the seventh value of `pandokos.egress.reason`), `logs.md` (the line and
   its keys), the configuration reference (five keys; the changed description), `failure-behaviour.md` (the database
   or the key service away: calls are refused), `data-flows.md` (the flow of a call), the database guide (the table
   and its grants, the three triggers), `docs/operations/gateway.md` (a pointer: what else the inference listener
   serves), the upgrade guide (the switch; migration 0030), the release notes of v0.6.
5. **`planning/epics/15-credential-broker/epic.md`**: 15.2 says where calls are served instead of "the call
   listener"; 15.4 gains the reading, the export kind and the retention of the records of calls; the expected records
   name ADR 0099. `planning/epics/15-credential-broker/15.1-connections/sprint.md` is frozen and is not edited.
6. `docs/architecture/ownership.yaml` is current (C2 and part A did it); `make generate-check`.

**Run:** `./test/repo/ ./test/ownership/` and the documentation checks of `make check`.

---

## Part F — Verification and the closing run (an agent that wrote none of the parts)

1. Read sprint.md; for each row of §9 find the test by its ID, read it, and judge whether it proves the row. A test
   that asserts less than its row is a finding. T-1743 is read line by line: every output is searched, and the
   residual is asserted.
2. Walk §8: each decision has code and a test. Walk §5.4: the two lists in the code, in ADR 0099 and in the guide
   are the same.
3. **The closing run**, once: `go build ./... && go vet ./...`; `golangci-lint run`; `go test` over
   `go list ./... | grep -v llmgateway/limits`, in independent pieces at the same time, filtered;
   `go test -race ./internal/modules/credentialbroker/... ./internal/kernel/egress/ ./internal/server/`;
   `go test -run Fuzz ./internal/modules/credentialbroker/call/`; `make generate-check secrets vuln`;
   `make test-upgrade`.
4. Search: `grep -rn 'Reveal(' internal/modules/credentialbroker --include=*.go | grep -v _test` (two functions);
   `git diff origin/main --stat -- internal/modules/llmgateway .github/workflows` (no non-test file, no workflow);
   `git diff origin/main --name-only -- '*/migrations/sql/'` (the broker's 0030 and the probe only);
   `grep -rn 'broker' internal/kernel --include=*.go | grep -v _test` (nothing the sprint added).
5. Signatures and sign-off: `git -c gpg.ssh.program=ssh-keygen -c gpg.ssh.allowedSignersFile=.github/allowed_signers
   log --format='%h %G? %s' origin/main..HEAD` shows `G` on every line; `git log --format='%B' origin/main..HEAD |
   grep -ci 'co-authored\|generated with'` is 0; both secret scans print `no leaks found`.
6. Report: findings by severity with file and line; the deviations each part declared, with a judgement; what §13
   "As built" must say. Fix nothing: the orchestrator assigns the fixes.
