# Sprint 8.1 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers
  its decisions, O-numbers its open points.
- Each part below is self-contained: an agent needs sprint.md and that part only. Parts run in order
  A, B, C1 … C9, D1 … D4, E, F.
- Suggested grouping after part B: **G1** = C1 (client, configuration); **G2** = C2, C3, C4, C5 (the
  store, in that order); **G3** = C6 (the failing store), after C3; **G4** = C7 (wiring), after G2 and
  G3; **G5** = C8 (worker jobs), independent of everything but B; **G6** = C9 (three processes),
  after C7; **G7** = D2 (Compose and load balancers), after C7, can start on the files while C9 runs.
  A, B, D1, D3, D4, E and F are one agent each.
- Because the risk class is high: **C3 and C4 (the scripts) and C6 (the failing store) are reviewed
  by an agent that did not write them**, with §5.4, §5.7 and §5.12 as checklists and
  `internal/limits/memory.go`, `periods.go` and `window.go` open beside the Lua; D2 is reviewed
  against the table of §5.16 row by row.

## Rules for the implementer

1. Work on the branch the orchestrator names; do not create one. Every commit is signed off in the
   maintainer's name (`git commit -s`; the identity is the one of the repository's git
   configuration, never changed or overridden) and keeps the signature the configuration asks for:
   never disable it. No co-author line, no attribution line, no tool footer, no link to a session
   and no mention of an assistant or of a model in any commit message, pull request title or
   description, comment, review, release text, footer or file. One commit for A, one for B, one per
   step of C and of D (message given with the step), one for E, one for F if something is found.
2. **No migration, no change to `api/openapi/admin.v1.yaml`, no permission, no error code.** One new
   direct requirement in `go.mod` (the client library, A1) and none in a nested module. No GitHub
   Action that the workflows do not already use. If something seems to need more, stop and ask.
3. **Never invent a version, a digest, a commit hash or an address.** The library's version comes
   from the command of A1; every image digest from the command of A2 or D2, run by you; action pins
   are copied from `.github/workflows/ci.yml` as they stand; the PostgreSQL digests are copied from
   `test/db/compose.yaml` and `deploy/compose/compose.yaml`.
4. **No secret anywhere.** The store's password, database passwords, keys and credentials are
   generated at run time (`test/valkey/up.sh`, `setup.sh`, the tests), live under the git-ignored
   `local/` or `t.TempDir()`, are registered with the canary collector where a suite has one, and
   never appear in a fixture, a golden file, a log line of a test, a key or value of the store or a
   CI artefact. Never print the content of a password file.
5. **The scripts follow `Memory`.** Where §5.4 and the Go of `memory.go`, `periods.go`, `window.go`
   seem to differ, the Go is right and the difference is a question to raise, not a choice to make.
   No assertion of a property test may be weakened or made to depend on the store; a schedule that
   fails on `Shared` is a defect of `Shared`.
6. **Script text is constant.** No `fmt.Sprintf`, concatenation or template produces Lua; values
   travel in `KEYS` and `ARGV`. The clock override (`ARGV[1]`) is settable from `_test.go` files of
   package `limits` only.
7. **A test never flushes or reconfigures the shared test Valkey** and never deletes outside its own
   prefix. The Sentinel suite and the Compose tests talk only to the project they started, by the
   ports they read back; they take no address from the environment.
8. **Observe before you fix** for the worker jobs (C8): write the two-instance test, run it on the
   code as it is, keep what it showed for the pull request, then fix if it failed.
9. New tests of the default suite follow CONTRIBUTING: `dbtest.NewMigrated`, `valkeytest.New`,
   `t.Parallel()` first, port 0, no shared mutable package variable. Do not change the helpers of
   `test/e2e`.
10. Compose and container tests run only in CI. Write them against the files, run the repository
    tests locally, and iterate on the CI run; say so in the pull request instead of claiming a local
    run.

## Environment

```sh
make db-up        # PostgreSQL and PgBouncer, as today
make valkey-up    # the test Valkey (A2); PANDOKOS_TEST_VALKEY=8 for the floor
make test         # root module, race detector; loads local/testdb/env and local/testvalkey/env
make test-sentinel  # D3: starts and destroys its own Compose project
make bench        # includes BenchmarkSharedReserveSettle
make check        # what a pull request must pass, except the image
```

Go: the release toolchain of `.go-version`; `go.mod` stays at `go 1.26.0` with no toolchain line.

## Part A — Scaffolding (commit: `chore: sprint 8.1 scaffolding: client library, test Valkey, store interfaces, configuration keys, suites`)

Everything compiles; nothing new works yet.

### A1. The client library

```sh
go list -m -versions github.com/valkey-io/valkey-go   # take the newest version that is not a pre-release
go get github.com/valkey-io/valkey-go@<that version>
go mod tidy && go mod verify
make vuln
```

If O-1 was decided for `go-redis`, the same with `github.com/redis/go-redis/v9`; nothing else in this
plan changes, because only `internal/valkey` names the library. Add the module to the list of
`repo.TestDependencies` (part B does it; the build must pass here). Record in the pull request the
version taken, its licence file and the modules it added to `go.sum`.

### A2. `test/valkey` — the test server

- `compose.yaml` (project `pandokos-testvalkey`): one service `valkey`, image
  `valkey/valkey:9-alpine@sha256:<digest>`, TLS only (`--tls-port 6379 --port 0`, certificate and key
  from `local/testvalkey/tls`, made by `go run ./test/testcert/cmd/testcert` as `test/db/up.sh`
  does), `--aclfile` (written by `up.sh`, below), `--save "" --appendonly no --maxmemory-policy
  noeviction`, port `127.0.0.1:56379:6379`, a health check with
  `valkey-cli --tls … ping`.
- `compose.valkey8.yaml`: the same service on `valkey/valkey:8-alpine@sha256:<digest>`.
- The digests: `docker buildx imagetools inspect valkey/valkey:9-alpine | grep '^Digest'` (and
  `:8-alpine`), run by you; write the tag and the digest together, as `test/db/compose.yaml` does.
- `up.sh`, `down.sh`: after `test/db/up.sh`. `up.sh` generates the password (24 random bytes, hex,
  umask 077) into `local/testvalkey/password`, writes the ACL file (the default user off; a user
  `pandokos` with that password, the key pattern `~*` in the **test** server so that every test
  prefix works, and the command list of the guide's ACL — E2 — which T-1171 narrows to one prefix
  with a second user `pandokos-acl` created by the test's own `ACL SETUSER` through an admin user
  `test-admin` that exists only in this test server), starts Compose with `--wait`, and writes
  `local/testvalkey/env` with `PANDOKOS_TEST_VALKEY_ADDR=127.0.0.1:56379`,
  `PANDOKOS_TEST_VALKEY_CA_FILE`, `PANDOKOS_TEST_VALKEY_USER`, `PANDOKOS_TEST_VALKEY_PASSWORD_FILE`,
  `PANDOKOS_TEST_VALKEY_ADMIN_PASSWORD_FILE`. `PANDOKOS_TEST_VALKEY=8` adds the second file.
- `Makefile`: `valkey-up`, `valkey-down`; a variable `VKENV` beside `DBENV` that loads
  `local/testvalkey/env`; `test`, `test-sdk`, `test-upgrade`, `test-browser`, `bench` load both;
  `test-nodb` also sets `PANDOKOS_TEST_NO_VALKEY=1`; `test-sentinel` (D3); the fuzz line of A5.
- `.github/dependabot.yml`: a `docker-compose` entry for `/test/valkey` (and in D2 for
  `/deploy/compose/replicas`).

### A3. `test/valkeytest`

```go
func New(tb testing.TB) *Server              // gate: fail without the variable; skip with PANDOKOS_TEST_NO_VALKEY=1 outside CI
func (s *Server) Options() valkey.Options    // address, TLS from the CA file, user, password
func (s *Server) Client(tb testing.TB) *valkey.Client
func (s *Server) Prefix() string             // "t" + 12 random hex; keys of the prefix deleted at cleanup (SCAN, UNLINK)
func (s *Server) Wipe(tb testing.TB)         // every key of the prefix, the generation included
func (s *Server) DropGeneration(tb testing.TB)
func (s *Server) Keys(tb testing.TB) map[string]string // name → a printable dump, for canaries and "nothing changed"
func NewProxy(tb testing.TB, target string) *Proxy     // listens on 127.0.0.1:0
func (p *Proxy) Addr() string
func (p *Proxy) Set(m Mode)                  // Pass, Refuse, Cut, Stall, Delay(d)
```

The gate is the function of `test/dbtest/gate.go`, reused, with its own unit test.

### A4. `internal/config`

- The twelve keys of §5.18 in `keys.go` with their descriptions, in `config.go`
  (`Limits.Store.Kind`, `Limits.Store.Valkey.{Addresses, Sentinel.MasterName, Sentinel.PasswordFile,
  Username, PasswordFile, TLS.Mode, TLS.CAFile, KeyPrefix, Timeout, ConnectTimeout}`,
  `Shutdown.ReadinessDelay`) with the defaults, and in `scope.go`:

  ```go
  "limits.store.valkey.connect_timeout":         ScopeInstance, // a timeout of one process
  "limits.store.valkey.password_file":           ScopeInstance, // a path to a secret, rolled instance by instance
  "limits.store.valkey.sentinel.password_file":  ScopeInstance, // as limits.store.valkey.password_file
  "limits.store.valkey.timeout":                 ScopeInstance, // a timeout of one process
  "limits.store.valkey.tls.ca_file":             ScopeInstance, // how this process reaches the store
  "limits.store.valkey.tls.mode":                ScopeInstance, // as limits.store.valkey.tls.ca_file
  ```

  (`shutdown.` is already `instance`.) Password files load into `config.Secret` like the database's.
- `func Fingerprint(c *Config) map[string]string` and `func FingerprintDigest(m map[string]string) string`:
  declared, returning nothing yet.
- `docs/operations/configuration.md` gets its rows in part E; `config.TestKeysTable` must pass here.

### A5. `internal/valkey`, `internal/limits`

- `internal/valkey`: the types and functions of §5.2 with bodies that return
  `errors.New("valkey: not implemented")`.
- `internal/limits/store.go`: `PeriodStore` (§5.8), `Scripter`, the status constants
  (`statusDone = 0` … `statusLeaseHeld = 6`), `func Local(m *Memory) PeriodStore`.
- `internal/limits/shared.go`: `SharedOptions`, `Shared`, `NewShared`, `SharedStats`, methods that
  return an error; `fallback.go`: `Fallback`, `FallbackOptions{Shared *Shared; Logger; Now; Events;
  Horizon; Allow bool}`, `NewFallback`; `breaker.go`: `breaker` with `allow() bool`, `ok()`,
  `failed()`, `state()`; `memory.go`: `func (m *Memory) Seed(t tenant.ID, cut time.Time, seeds []Seed)`
  and `type Seed struct{ Limit Limit; Counted Amount }`, declared.
- `internal/limits/lua/`: the nine files `reserve.lua`, `settle.lua`, `install.lua`, `foldbegin.lua`,
  `foldapply.lua`, `foldend.lua`, `rebase.lua`, `beat.lua`, `leave.lua`, each with its header (name,
  `KEYS`, `ARGV`, answers, as §5.4) and the body `return redis.error_reply('PKERR unimplemented')`;
  `scripts.go` embeds them (`//go:embed lua/*.lua`).
- `reconcile.go`: `ReconcilerOptions.Store` becomes `PeriodStore`, and gains
  `MinSafe func() (time.Time, bool)`; the body adapts mechanically (`ctx`, errors); `serve.go` and
  `test/limitstest` pass `limits.Local(memory)`. The existing tests must pass unchanged in meaning.
- `Makefile` `fuzz`: `go test ./internal/limits/ -run '^$$' -fuzz '^FuzzDecodeStoreReply$$' -fuzztime $(FUZZTIME)`.

### A6. Suites

- `test/replicas/replicas.go` + `main_test.go`: a `World` that builds the binary once
  (`instance.Build`), creates a migrated database (`dbtest`), takes a Valkey prefix, starts a fake
  provider and a proxy per replica, and offers `Start(i int, extra ...string) *instance.Process`,
  `Replica(i)`, `Stop(i)`, `Kill(i)`, `Call(i, key, model)`, `Stream(i, …)`, `Admin(i)`, `Store()`
  (a `limits.Shared` reader on the same prefix, for assertions on counters), `Scrape(i)` (the
  metrics endpoint). One configuration for the three but the listener ports; replica 3 can be
  started "deaf" (database through the pooler, no direct address).
- `test/valkey/sentinel_test.go` (package `sentinel`, tag `sentinel`) and
  `test/valkey/compose.sentinel.yaml`: skeleton (D3).
- `test/compose/replicas_test.go` (tag `compose`), `test/drill`: skeleton cases.

**Verify A:** `go build ./... && go vet ./... && make lint && make tidy`; `make valkey-up && make test`
passes with the existing tests; `docker compose -f test/valkey/compose.yaml config -q`.

## Part B — Tests first (commit: `test: sprint 8.1 tests, failing: the shared store, the failing store, three replicas, the worker jobs, the reference`)

Write **every** test of §9 before any implementation. After this commit: the tests of levels U, D,
K, M and R listed below fail (or do not find what they look for), the tests of earlier sprints pass,
and the build passes. Record the failing list in the pull request (`go test ./... 2>&1 | grep -E
'^(FAIL|---)'`).

### B1. Helpers

- `internal/limits/helpers_test.go`: `type storeFactory func(t *testing.T, clk *clock) (PeriodStore,
  func())`; `memoryFactory`, `sharedFactory` (a `Shared` on `valkeytest` with the clock override set
  through an unexported field); the property files take a factory. The four property files change
  only where they named `*Memory`: the field's type, the constructor call, and `ctx`/error plumbing
  of the calls. Add the twins (`TestSharedProperties/<name of each property test>`) that call the
  same function with `sharedFactory`.
- `internal/limits/instances_test.go`: `newInstances(t, n)`: n `Shared`, n reconcilers, n ledger
  writers on one prefix and one database, each with its own clock offset; `tick(i)`, `crash(i)`.
- `test/limitstest`: `Options.Shared *valkeytest.Server` (nil: `Memory`), `Options.Proxy`.

### B2. Where each test lives

| Tests | File |
|---|---|
| T-1148 to T-1151 | `internal/limits/shared_keys_test.go`, `shared_wire_test.go`, `fuzz_test.go` |
| T-1152 to T-1155 | `internal/limits/breaker_test.go`, `fallback_test.go`, `members_test.go` |
| T-1156, T-1157 | `internal/config/store_test.go` |
| T-1158 | `internal/valkey/valkey_test.go` |
| T-1159 | `internal/server/shutdown_test.go` |
| T-1160, T-1178 to T-1183 | `internal/resolver/store_test.go`, `store_failure_test.go` |
| T-1161 to T-1168, T-1171 | `internal/limits/shared_test.go`, `shared_property_test.go` |
| T-1169, T-1170, T-1172 to T-1177 | `internal/limits/shared_db_test.go`, `instances_db_test.go` |
| T-1184 to T-1194 | `test/replicas/*_test.go`, one file per test |
| T-1195 | `test/upgrade/replicas_test.go` |
| T-1196 to T-1203 | `<package>/two_instances_db_test.go` in `reports`, `lifecycle`, `vault`, `outbox`, `ledger`, `catalog`, `cmd/pandokos`, `resolver` |
| T-1204 to T-1206 | `test/valkey/sentinel_test.go` (written fully here; they run once D3 has made the Compose project) |
| T-1207 to T-1213 | `test/compose/replicas_test.go` (written fully here; they run in CI after D2) |
| T-1214 | `test/drill/counters_test.go` (written here; runs after D4) |
| T-R104 to T-R109 | `test/repo/replicas_test.go` |
| Changed tests | as the table "Changed tests of earlier sprints" of §9 |

### B3. Notes that the test writer needs

- **T-1161.** Do not copy schedules: call the same functions. The seeds stay the constants in use.
- **T-1162.** 2000 random operations per seed, 20 seeds: reserve (0 to 6 limits of every kind, two
  tenants), settle (below, at, above the estimate), release, advance the clock (0 to 90 s, sometimes
  past the lifetime), sweep. Compare after every step.
- **T-1164, "leaves every key as it was".** Compare `valkeytest.Keys` before and after, ignoring the
  windows' dropped seconds and expired slot entries that §5.4 allows.
- **T-1168, T-1181.** `Wipe` for "restarted empty"; `DropGeneration` for "stale data, new
  generation".
- **T-1173.** At least 3000 requests, three tenants, limits on tenant, service account and key, two
  currencies, a tenant with a zone change pending; clocks of the three instances offset by 0, +700 ms
  and −700 ms. The final comparison is `Counted` against `limits.Sum` over `Ledger.Usage` for every
  counter, with `==` on the decimal.
- **T-1178 to T-1183.** `limitstest.Real` with `Shared` behind a `valkeytest.Proxy`; assert the
  gateway-visible result (`LimitRefusal`, the error, `LimitState`), the log lines by message, and the
  stats.
- **T-1184.** Send requests with a seeded shuffle of the three replicas. Request rate: R = 30, K = 90.
  Concurrency: C = 4 with the fake provider holding streams. Tokens: a limit of 10 000 with requests
  of known usage. Quota: `requests_per_day` 50, 120 sent. Last step: `limits.request_body_read_timeout:
  1s`, `limits.max_request_duration: 2s`, `limits.reconcile_interval: 10s`; wait until
  `pandokos.limits.cut_lag` shows the cut past the last request, then compare `World.Store().Counted`
  with the ledger read through the usage API.
- **T-1185, T-1186.** Regime 1: lifetimes 60 s, assert within 2 s on each replica. Regime 2: replica 3
  deaf, lifetimes 3 s, assert within 4 s on replica 3. Poll every 50 ms; record the times in the
  test log.
- **T-1188.** Clients are closed-loop, choose among replicas whose last `/readyz` (polled every
  500 ms) was 200, and retry only a refused connection. `shutdown.readiness_delay: 2s`.
- **T-1190.** `Kill` sends SIGKILL. `limits.max_request_duration: 2s` gives a lifetime of 62 s.
- **T-1196 to T-1203.** Two instances of the job's type on one migrated database, started together
  behind a barrier, 20 passes each; compare the tables with a run of one instance on an equal
  database.
- **T-1207 to T-1213.** One table-driven file: `for _, lb := range []string{"haproxy", "traefik"}`;
  the Compose project name is random; a fake provider on the host reached through
  `host.docker.internal`, as the quick-start test does; replicas are told apart by the request IDs in
  `docker compose logs pandokos-N`.
- **T-R106.** Derive the timeout floors from `config.Keys()` defaults, not from literals, so a
  changed default fails the test until the files follow.
- **T-R108.** Parse `cmd/pandokos/serve.go` for `go func() { … X.Run(` / `X.run…(` between
  `warnNoAdministrator` and `srv.Serve`, and compare the set with the rows of the inventory table
  (a mapping from identifier to row name lives in the test).

**Verify B:** `go build ./... && go vet ./...`; `make test` fails only in the new tests; the list is
in the pull request.

## Part C — Implementation

### C1. Client and configuration — `feat(valkey): the counter store client; feat(config): limits.store.*, shutdown.readiness_delay, the settings fingerprint`

Files: `internal/valkey/*`, `internal/config/{validate.go,load.go,fingerprint.go}`.

- `valkey.New`: `ClientOption{InitAddress, Username, Password, TLSConfig, Sentinel{MasterSet,
  Password, TLSConfig}, DisableCache: true, Dialer with ConnectTimeout}`; a per-call deadline from
  `Timeout` unless the context is shorter; scripts through the library's script helper (hash first,
  full text on a miss); write commands never retried. `Class(err)`: deadline → `timeout`; dial,
  reset, closed, `LOADING`, `READONLY`, `MASTERDOWN` → `unavailable`; `NOAUTH`, `WRONGPASS`, `NOPERM`
  → `auth`; `PKERR` → `script`; else `other`. No error text carries the password or a key name of a
  tenant: wrap with the class and the operation only.
- `validate.go`: the rules of §5.18. `load.go`: the reworded `allow` warning; the warning for
  `limits.store.valkey.*` set with `kind: memory`.
- `Fingerprint`: iterate `Keys()`, scope `installation`, value = the effective value as the
  configuration dump prints it (secrets print as redacted: they are never `installation` keys, and a
  test asserts no secret key is in the map).

Verify: `go test ./internal/valkey/ ./internal/config/` (T-1156 to T-1158 pass).

### C2. Keys, wire, interface — `feat(limits): the shared store's keys, amounts and replies; the reconciler on an interface`

Files: `internal/limits/{shared_keys.go,shared_wire.go,store.go,reconcile.go,memory.go}`.

- `shared_keys.go`: `keyspace{prefix}` with one method per key of §5.3; `counterID(counterKey)` with
  the escaping; the two-letter metric codes in one table with their inverse.
- `shared_wire.go`: `encodeCost(pricing.Decimal) (micro, rem string, err error)`, `decodeCost`,
  `limitArgs(Limit, Amounts)`, `digest([]Limit)` (SHA-256 over the counter IDs and maxima, 16 hex),
  one `decode<Script>` per script returning a typed result or an error; `decodeMemberInfo`.
  `FuzzDecodeStoreReply` feeds a byte string parsed into a `Reply` tree to every decoder.
- `Local(m)`, `Memory.Seed` (creates the tenant's cut if absent and a counter with `base` = the
  seed for each limit without one; never touches an existing counter).
- `Reconciler.cut`: one more bound, `MinSafe`. `cutPoints` adds `Store.CutPoints`.

Verify: `go test ./internal/limits/ -run 'TestStoreKeys|TestCostEncoding|TestDecodeReplies|TestReconciler|TestMemory'`;
`go test ./internal/limits/ -run '^$' -fuzz '^FuzzDecodeStoreReply$' -fuzztime 60s`.

### C3. Reserve and settle: concurrency and windows — `feat(limits): the shared store: reserve, settle and release for concurrency and rate limits`

Files: `internal/limits/{shared.go,lua/reserve.lua,lua/settle.lua}`.

Write `reserve.lua` and `settle.lua` for kinds `g` and `w` and the record, `exp`, statuses 0, 1, 3
(§5.4 steps 1, 3, 4, 5 and "settle"). Lua helpers at the top of each file (no shared include: each
script is self-contained): `now()` (override or `TIME`, in ms), `window_count`, `window_leaves`,
`window_reset`. `Shared.Reserve` builds `KEYS`/`ARGV`, runs, decodes; `Settle`, `Release`.
`validate(r)` is called first, as in `Memory`. A reservation with no limits makes no call.

Verify: `go test ./internal/limits/ -run 'TestSharedProperties|TestSharedServerClock|TestSharedReserveAtomic|TestSharedSettleIdempotent'`
(of T-1161 only the twins of `property_test.go` pass yet: the period twins pass after C4); `go test ./internal/limits/ -run '^$' -bench BenchmarkSharedReserveSettle -benchmem`.

### C4. Period counters, generation, expiry — `feat(limits): the shared store: period counters, the generation, expired reservations`

Files: `internal/limits/{shared_period.go,sweep.go,lua/reserve.lua,lua/settle.lua,lua/install.lua,lua/beat.lua,lua/leave.lua}`.

- Kind `p` in `reserve.lua` and `settle.lua` (§5.4 step 2 and the period rules; the cost pairs of
  §5.5 as three Lua functions `cadd`, `csub`, `ccmp`), statuses 2 and 5.
- `install.lua`; `Shared.Install`, `NeedsLoad` (the local set of counters known loaded, keyed by
  generation; on a miss one pipelined read of the state and the counters), `Missing`, `Cut`,
  `Counted`, `Periods`, `CutPoints`, `Outstanding` (cardinality of `exp` entries of this prefix: for
  tests and the metric).
- `beat.lua`, `leave.lua`; `Shared.Run`: a heartbeat every 5 s that renews the generation, publishes
  the safe point (`min(now − Horizon, Pending())`), detects a generation change (forget the loaded
  set, count, log once), measures the skew.
- `sweep.go`: `Shared.Sweep(ctx, now)`: `SET P:lk:sweep <instance> NX PX 10000`; `ZRANGEBYSCORE exp
  -inf <now> LIMIT 0 256`; per entry `HGETALL` of the record, rebuild the limits from `L`, run
  `settle` mode `x`; an entry without a record is removed. Returns the number released.
- The events of §5.8 (`testMarks` on the answer of settle and install, `exhausted` on a refusal),
  with the instance's memory of what it offered (bounded to 10 000, cleared at a generation change).

Verify: `go test ./internal/limits/ -run 'TestShared'` — every K and D K test of the store except
T-1173 to T-1176 passes; the full twins of T-1161; T-1162 on 20 seeds.

### C5. Members, the cut, the fold — `feat(limits): the cut across instances; one fold per tenant and interval`

Files: `internal/limits/{members.go,shared_period.go,lua/foldbegin.lua,lua/foldapply.lua,lua/foldend.lua,lua/rebase.lua}`.

- `Shared.MinSafe` from the last `beat`; `Reconciler.Tick` calls `Store.Sweep`-independent
  `refresh` (a `beat`) once before the pass when the store is a `Shared`.
- `Shared.Fold` and `Rebase` as §5.8 and §5.10, in chunks of 64 counters; `PeriodTenants` (the
  tenants of the last hour).
- The member lifetime passed to `beat` is `Horizon`.

Verify: `go test ./internal/limits/ -run 'TestSharedEqualsLedger|TestSharedFoldOnce|TestSharedCutHeldByMember|TestSharedRebase|TestSharedEvents|TestCutAcrossMembers'`;
`go test -race -count=5 ./internal/limits/ -run 'TestSharedFoldOnce'`.

### C6. The store that fails — `feat(limits): a timeout, a breaker and deferred settles; per-instance counters when the store is unreachable and the policy allows`

Files: `internal/limits/{breaker.go,fallback.go}`, `internal/resolver/limits.go`.

- `breaker`: the numbers of §5.12; fed by `Shared` (every call's class: `timeout` and `unavailable`
  are failures, everything else is not) and by the heartbeat; `onChange(open bool, outage
  time.Duration)`.
- `Fallback` implements `PeriodStore` and `resolver.Ensurer`:
  - closed: delegates to `Shared`; keeps the last counted value per period counter from each reserve
    answer (LRU, 100 000);
  - open and `Allow` false: `Reserve` and `Ensure` return `ErrStoreUnavailable` at once (a new
    exported error; `resolver.errorClass` maps it to `store`);
  - open and `Allow` true: a `Memory` created at opening; `Ensure` seeds what it has
    (`Memory.Seed` with cut = the opening minute) and returns `ErrNotLoaded` when a limit has no
    value, so the resolver's existing path drops it through `Missing`; reservations carry the store
    that took them (the ID's prefix `L#` for local) and settle there; `Degraded() bool`;
  - settle or release of a shared reservation that fails with `timeout` or `unavailable`: queued
    (10 000, until `Expires`); a reserve that fails with `timeout`: a release queued; on closing the
    queue is sent in order, "not outstanding" ignored; the local `Memory` is dropped when it has no
    reservation outstanding or after the reservation lifetime.
- `resolver.Limits`: an admission while `Degraded()` has state `unverified`; nothing else changes.
  `LimitsOptions` gains `Degraded func() bool`.

Verify: `go test ./internal/limits/ -run 'TestBreaker|TestFallbackAllow|TestDeferredSettles'`;
`go test ./internal/resolver/ -run 'TestStore|TestLimitsStoreStates'` (T-1160, T-1178 to T-1183).

### C7. Wiring — `feat: the shared counter store wired into serve: readiness, metrics, log lines, the settings check, the readiness delay`

Files: `cmd/pandokos/{serve.go,metrics.go}`, `internal/server/*`, `internal/telemetry/*`,
`docs/reference/{logs.md,metrics.md}` (the rows, so that the reference tests pass in this commit).

- `serve.go`: with `kind: valkey`: `valkey.New`, `limits.NewShared` (instance = the resource's
  `service.instance.id`, `Pending: writer.OldestPendingStart`, `Info` = version and fingerprint),
  `limits.NewFallback{Allow: on_store_failure == "allow"}`, the reconciler on the `Fallback` with
  `MinSafe`, `resolver.NewLimits{Store: fallback, Reconciler: fallback-aware ensurer}`; one attempt
  bounded by `connect_timeout` before `srv.Listen`; `srv.Health().AddCheck("counter-store", …)` as
  §5.13; goroutines `shared.Run` (heartbeat, sweep) in place of `memory.Run`; after the ledger flush
  `shared.Leave` with one second; `client.Close`. With `kind: memory` the code path of today,
  untouched. `limits ready` gains `store`.
- The settings check of §5.14 in `members.go`/`serve.go`: compare at the first heartbeat and when
  `digests` > 1; log and gauge.
- The instruments of §5.19 in `internal/telemetry` from `SharedStats` and the breaker; the durations
  as a histogram fed by `Shared` through a port without tenant.
- `internal/server`: `shutdown.readiness_delay`: on the signal, mark not ready, wait the delay (or
  until a second signal), then the shutdown of today.

Verify: `go test ./internal/server/ ./internal/telemetry/ ./cmd/pandokos/ ./test/e2e/ -run 'Readiness|Metrics|LogRef|TwoInstances'`;
`make build && PANDOKOS_… bin/pandokos config check` on a file with the new keys.

### C8. The worker's jobs — `test: every job of the worker with two instances; fix: <what failed, if anything>`

Run T-1196 to T-1203 on the code as it is (rule 8). For each that passes: nothing but the test. For
each that fails: the smallest fix in the job's own mechanism (a lock the job already uses elsewhere,
an `ON CONFLICT`, a row lock), never a new table (rule 2: no migration; if a fix needs one, stop and
ask). Fill the inventory table of the failure reference (so T-R108 passes): its text is §5.15 with
the mechanisms corrected by what you read.

Verify: `go test -race -count=3 ./internal/reports/ ./internal/lifecycle/ ./internal/vault/ ./internal/outbox/ ./internal/ledger/ ./internal/catalog/ ./cmd/pandokos/ ./internal/resolver/ -run 'TwoInstances'`; `go test ./test/repo/ -run TestWorkerInventory`.

### C9. Three processes — `test: three replicas: limits as one instance, revocation and caches, a store outage, a crash, a rolling restart, the upgrade`

Make `test/replicas` and T-1195 pass. Expected product changes: none; whatever a test finds is a
finding, fixed in the step that owns the code (name it in the commit). T-1127 gains its second
prefix.

Verify: `go test -race -count=1 -timeout 20m ./test/replicas/...`; `make previous-binary && make test-upgrade`;
`go test -count=3 ./test/replicas/ -run 'TestLimitsAsOneInstance|TestRevocationAcrossReplicas'`.

## Part D — CI, Compose, Sentinel, drill

### D1. CI — `ci: sprint 8.1: the test Valkey in the suites, the floor leg, the Sentinel job`

`.github/workflows/ci.yml`: after "Start PostgreSQL and PgBouncer" in `test` (all legs), `sdk`,
`upgrade`, `browser` and `image`, a step "Start Valkey" (`sh test/valkey/up.sh`, mask the password
files' contents with `::add-mask::`, append `local/testvalkey/env` to `$GITHUB_ENV`), with
`PANDOKOS_TEST_VALKEY: ${{ matrix.valkey }}`; a leg `valkey8` of `test` (release toolchain,
`valkey: "8"`); a job `sentinel` (checkout, setup-go, `make test-sentinel`, logs of the project on
failure, 15 minutes at most); in `image`, after "Compose quick-start", the step "Compose replicas"
(`go test -tags compose -count=1 -timeout 30m -run 'TestReplicas' ./test/compose/`); on failure the
logs of `test/valkey/compose.yaml`. No `continue-on-error`. `scheduled.yml`: nothing new unless O-7
moves the Sentinel suite there.

Verify: `go test ./test/repo/ -run 'TestValkeyTestInfra|TestActionsPinned|TestCIRunsDatabaseSuite|TestFuzzRunsInCI'`.

### D2. The reference — `feat(deploy): the Compose reference with three replicas behind HAProxy or Traefik`

Files: `deploy/compose/replicas/{compose.yaml,compose.haproxy.yaml,compose.traefik.yaml,setup.sh,haproxy/haproxy.cfg,traefik/traefik.yaml,traefik/dynamic.yaml,valkey/valkey.conf}`.

- `compose.yaml`: `postgres` and `migrate` as the single-instance reference (copy the image lines,
  digests included); `valkey` (`valkey/valkey:9-alpine@sha256:<digest of A2>`, TLS, `aclfile` from a
  secret, the settings of D-25, network `counters`); `x-pandokos: &pandokos` with the image, the
  hardening, `stop_grace_period: 50s`, the environment (the single-instance one plus
  `PANDOKOS_LIMITS_STORE_KIND: valkey`, `…_ADDRESSES: valkey:6379`, `…_USERNAME: pandokos`,
  `…_PASSWORD_FILE`, `…_TLS_CA_FILE`, `PANDOKOS_SHUTDOWN_READINESS_DELAY: 5s`,
  `PANDOKOS_LISTENERS_ADMIN_ADDRESS: 0.0.0.0:8081`, `PANDOKOS_LISTENERS_ADMIN_TRUSTED_PROXIES` = the
  subnet of `backend`), and `pandokos-1`, `pandokos-2`, `pandokos-3` as `<<: *pandokos` with nothing
  else; no replica publishes a port; networks as §5.16 with fixed subnets for `backend`.
- `setup.sh`: the existing one plus the Valkey password and ACL file (the user of the guide).
- `compose.haproxy.yaml`: service `lb`, `haproxy:<3.4 LTS alpine tag>@sha256:<digest>`
  (`docker buildx imagetools inspect haproxy:lts-alpine | grep '^Digest'`; write the versioned tag
  the `lts` tag points to), read-only, capabilities dropped, ports `127.0.0.1:8080:8443` and
  `127.0.0.1:8081:8444`, networks `edge`, `management`, `backend`, the soft-stop signal and a grace
  of 50 s.
- `haproxy.cfg`: `defaults` with `mode http`, the timeouts of row 4, `retries 2`, `option redispatch`,
  `retry-on conn-failure`, `option forwardfor`; `frontend inference` (TLS with the installation's
  certificate) → `backend replicas` (`balance leastconn`, `option httpchk GET /readyz`,
  `http-check expect status 200`, three `server` lines with `ssl verify required ca-file … check
  check-ssl inter 2s fall 2 rise 2`); `frontend admin` bound on the `management` address →
  `backend admin` to port 8081 with the same checks; no `cookie`, no `stick-table`, no
  `http-buffer-request`, no compression, no `log` of headers.
- `compose.traefik.yaml`: service `lb`, `traefik:<v3.8 patch tag>@sha256:<digest>`, the file
  provider only (no Docker socket), the same ports and networks.
- `traefik.yaml`: entry points `inference` and `admin` with `transport.respondingTimeouts` (row 4)
  and `lifeCycle` (row 7); the file provider; no dashboard, no API. `dynamic.yaml`: two routers, two
  services with `loadBalancer.strategy: p2c`, `healthCheck` (`path: /readyz`, `scheme: https`,
  `interval: 2s`, `timeout: 1s`), `responseForwarding.flushInterval` negative, a `serversTransport`
  with `rootCAs`, `serverName` and `forwardingTimeouts`; the `retry` middleware with 2 attempts; no
  `sticky`.
- **Confirm every option by running the pinned image**: `docker run --rm -v … haproxy:<pin> haproxy
  -c -f /cfg/haproxy.cfg`; Traefik started once with the files and its log read for an unknown
  field. An option the image rejects is replaced by the one its documentation names for the same row
  of §5.16, and the table in the guide follows; if a row cannot be met, stop and ask.
- `.github/dependabot.yml`: `docker-compose` for `/deploy/compose/replicas`.

Verify: `docker compose -f compose.yaml -f compose.haproxy.yaml config -q` (and Traefik);
`go test ./test/repo/ -run 'TestReplicasCompose|TestEverythingPinned|TestDependabotCoverage'`; then
the CI run of T-1207 to T-1213.

### D3. Sentinel — `test(sentinel): discovery and failover of the counter store`

`test/valkey/compose.sentinel.yaml`: `primary`, `replica` (`--replicaof primary 6379`), three
`sentinel` services (`sentinel monitor pandokos primary 6379 2`, `down-after-milliseconds 2000`,
`failover-timeout 10000`, announce by hostname), TLS and passwords generated by the suite into
`t.TempDir()`, the pinned image of A2. Make T-1204 to T-1206 of part B pass: three `Shared`
behind `Fallback`, a migrated database for the ledger (`make db-up`), `docker compose kill primary`,
`pause`/`unpause replica`. Assert outcomes and ceilings, not durations. If T-1206 cannot be made to
pass 20 times in a row locally, mark it recorded-not-run with the reason in the test and in the
pull request (O-7).

Verify: `make test-sentinel` three times in a row.

### D4. Drill — `test(drill): a restore with a counter store that kept its data`

`test/drill/compose.yaml`: a `valkey` service (profile `counters`, the pinned image).
`counters_test.go`: T-1214 as §5.21; the step identifier of the backup guide (E) as a `Step`
constant so that T-R100 binds it.

Verify: `go test -tags drill -count=1 -run TestRestoreWithCounterStore ./test/drill/...`.

## Part E — Documentation and decision records (commit: `docs: sprint 8.1: replicas, the load balancer, the shared counter store; ADR 0078 and 0079`)

### E1. `docs/operations/replicas.md` (new)

Sections: 1 What several instances share (PostgreSQL, Valkey) and what each keeps (caches, the
ledger buffer, the listener); 2 The counter store: topologies, versions, the settings Pandokos
relies on, TLS, the ACL (the exact `ACL SETUSER` line the reference uses), sizing (the formula and
the benchmark's figure), Sentinel; 3 Configuration (the keys of §5.18, which must be equal, the
settings check); 4 What limits guarantee with replicas (the table "as one instance would") and with
`kind: memory` (each counts alone); 5 When the store fails (§5.12: both behaviours, the factor N,
the undercount window, what to alert on); 6 When the store loses its data (§5.7's table); 7 Clocks;
8 Restarting, stopping, a crashed instance (the readiness delay, the cut held, expired
reservations); 9 Moving from one instance to several (stop, set the keys, start; counters reload);
10 What is not supported (Cluster, mixed minors).

### E2. `docs/operations/load-balancer.md` (new)

The ten requirements of §5.16 as the contract; for each, why, and the HAProxy and Traefik lines of
the reference; the honest paragraph on Traefik's `p2c`; how to check a third load balancer (the
seven Compose tests described as a manual checklist); TLS to the replicas; the administration entry
point; what not to enable (buffering, affinity, retries of sent requests, access logs with headers).

### E3. Changed pages

`compose.md` (the second reference, its commands, the table of services, stop grace);
`limits.md` (shared counters replace "each instance counts alone"; link to the replicas guide; the
bound table extended); `configuration.md` (twelve rows, scopes, "What makes an installation");
`upgrade.md` §5 (versions of one minor together; minor upgrades stop–migrate–start; the rule of
§5.20 point 3; moving to replicas at the upgrade to v0.4); `backup-and-restore.md` (the counter
store is not backed up; the step after a restore, with its identifier);
`restore-drill-<yyyy-mm>.md` (the new dated record from a run of `make test-drill`, with case R1;
the old record stays, the guide links the new one); `vault.md` and `external-key.md` (step 0 is
tested with replicas: name T-1192); `telemetry.md`, `reference/metrics.md`, `reference/logs.md`
(complete what C7 added); `reference/failure-behaviour.md` (section 1a; §6 with the column);
`database.md` (the worker pool with N instances: connections = N × the pools);
`architecture/overview.md`, `security-model.md` (the component and the rows of §6),
`architecture/data-flows` reference (the flow to Valkey: identifiers and amounts); the threat
model's fuzz table; `docs/requirements/README.md` (LIM-10, OPS-03, OPS-14 tested);
`docs/releases/v0.4.0-draft.md` (upgrade note, the new keys, the reference); `README.md` and
`CONTRIBUTING.md` (`make valkey-up`, the suites, "Releasing": the `sentinel` job).

### E4. Decision records (status `proposed`, date of the commit; index in `docs/adr/README.md`)

- **`0078-the-shared-counter-store.md`** — Context: ADR 0012 named Valkey and left everything else.
  Decision, numbered: 1 topologies (D-1, with the reason as §13 point 1); 2 the client behind one
  package (D-2); 3 TLS and authentication (D-3); 4 the layout, tenant hash tag, layout version
  (D-4); 5 scripts as contracts, one round trip each (D-5, D-7); 6 numbers (D-8); 7 clocks (D-9);
  8 generation and epochs, no dependence on persistence, the bounds after a loss (§5.7, D-22);
  9 one interface for both stores (D-6); 10 the cut across instances (D-11); 11 the fold by
  compare-and-set with a lease (D-10); 12 expiry and the sweeper (D-20); 13 events (D-21); 14 the
  failing store: timeout, breaker, `refuse`, `allow` with per-instance counters and unverified
  limits, deferred settles, nothing pushed back, the undercount window (D-12, D-13); 15 versions
  (D-24). Consequences; alternatives (go-redis; GLIDE; Cluster; counters in PostgreSQL; a
  PostgreSQL advisory lock for the fold; loading from the ledger in degraded mode: not available to
  a gateway without the worker role in 8.2; one hash per tenant; reservations with only a lifetime
  and no sweeper). **Amends** ADR 0012 ("When the counter store is unreachable": the two behaviours
  as point 14), ADR 0051 points 2, 3 and 5, ADR 0048 point 6.
- **`0079-replicas-behind-a-load-balancer.md`** — Decision: 1 identical instances with every role
  (D-17); 2 the ten requirements on a load balancer; the two tested configurations; `p2c` (D-18);
  3 no affinity (D-19); 4 `shutdown.readiness_delay` (D-14); 5 readiness and the store (D-23);
  6 the worker's jobs: the inventory is part of the failure reference and held by a test; 7 the
  agreement on installation settings: checked, warned (D-15); 8 versions together (D-16), with the
  rule for rolling minors; 9 the reference's Valkey (D-25). **Amends** ADR 0075 point 5 and ADR
  0026 "Consequences".
- History lines (one each, dated): 0003, 0012, 0018 (three more pinned images, one more module),
  0030 (the bound proven on three instances), 0048, 0051, 0062 (nine instruments), 0075, 0076 (the
  step after a restore), 0077 (the scope is now checked between instances).

### E5. Planning files

`planning/roadmap.md` and `planning/epics/08-scale-out/epic.md`: sprint 8.1 done, and in 8.2 the
items of §11 (the mechanism of rolling minors, who loads and who folds); `sprint.md` front matter
`status: done` at close, with the table "Maintainer decisions on the open points" appended to §12.

Verify E: `go test ./test/repo/...`; `make generate-check`; every link of the new pages resolves
(the repository's link test).

## Part F — Verification (no commit unless something is found)

1. `make check` with `make db-up` and `make valkey-up`; then again with `PANDOKOS_TEST_VALKEY=8`.
2. `go test -race -count=3 ./internal/limits/ ./internal/resolver/`; T-1162 once on 200 seeds
   (the seed count is a constant of the test: raise it locally for this run, do not commit it).
3. `make fuzz FUZZTIME=60s` for the new target; `make bench` and the figure of
   `BenchmarkSharedReserveSettle` (operations, allocations, the server's `SLOWLOG GET` empty) copied
   into the limits guide.
4. `make test-sentinel`, `make test-upgrade`, `make test-drill`.
5. The CI run: all legs of `test`, `sentinel`, `image` (both load balancers), `upgrade`, `drill`,
   `fuzz`, `vuln`, `secrets` green; the time of `test/replicas` and of the two new jobs noted in the
   pull request (R-16, O-7).
6. With `limits.store.kind: memory` (the default of the end-to-end suite): no new log line and no
   new series appear (`go test ./test/e2e/ -run 'LogRef|Metrics'`), and the process opens no
   connection to Valkey.
7. Read `valkeytest.Keys` after T-1184 once by hand: only identifiers and numbers.
8. Walk the definition of done of sprint.md §10 item by item; list in the pull request anything
   recorded as not run (T-1206) with its reason, every finding of C8 and C9, the library version
   and the image tags pinned, and the open points with the maintainer's decisions.

## What the implementer does not do

- Does not support, test or document Valkey Cluster, and does not add a key for it.
- Does not split roles, add `serve --role`, or change which pool reads the ledger.
- Does not implement the mechanism of rolling minor upgrades (§5.20 point 3): the rule is text.
- Does not push anything an instance counted while degraded into the shared store.
- Does not add configuration keys for the constants of O-10, a CLI command, a route, a table or a
  migration.
- Does not change `Memory`'s behaviour, the property tests' assertions, the helpers of `test/e2e`,
  or the single-instance Compose reference.
- Does not make a test depend on a wall-clock duration where an event of the test can define the
  window, and does not weaken a bound of §9 to make a run pass: a bound that cannot be met is a
  question.
- Does not commit a password, a digest it did not read, or a version it did not list.
