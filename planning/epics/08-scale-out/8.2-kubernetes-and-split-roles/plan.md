# Sprint 8.2 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers its
  decisions, O-numbers its open points.
- Each part below is self-contained: an agent needs sprint.md and that part only. Parts run in order
  A, B, C1 … C8, D1 … D5, E, F.
- Suggested grouping after part B: **G1** = C1, C2 (configuration and listeners); **G2** = C3 (the process by
  role), after G1; **G3** = C4, C5 (the counter store), independent of G1 until its wiring step, which follows
  C3; **G4** = C7 (the migrator), independent of everything but B; **G5** = C6, C8 (telemetry, the upgrade
  suite), after G2, G3 and G4; **G6** = D1, D2 (the chart), after C1 and C2 for `config check --role`, can
  start on the templates at once; **G7** = D3, D4 (the cluster suite, CI), after G6 and C8. A, B, D5, E and F
  are one agent each.
- Because the risk class is high: **C3 (the rewrite of `serve.go`), C5 (the load across processes) and C7 (a
  binary that accepts a newer schema) are reviewed by an agent that did not write them**, with §5.1 to §5.5,
  §5.6 and §5.9 as checklists; D1 is reviewed against the tables of §5.10 row by row.

## Rules for the implementer

1. Work on the branch the orchestrator names; do not create one. Every commit is signed off in the
   maintainer's name (`git commit -s`; the identity is the repository's git configuration, never changed or
   overridden) and keeps the signature the configuration asks for. No co-author line, no attribution line, no
   tool footer, no link to a session and no mention of an assistant or of a model in any commit message, pull
   request title or description, comment, review, release text or file. One commit for A, one for B, one per
   step of C and of D (message given with the step), one for E, one for F if something is found.
2. **One migration (`0018`, the text of §5.9), no change of `api/openapi/admin.v1.yaml`, no permission, no
   error code, no new requirement in any `go.mod`, no GitHub Action the workflows do not already use.** If
   something seems to need more, stop and ask.
3. **Do not touch `.github/workflows/release*.yml`**, and write nothing that publishes the chart (D-29).
4. **Never invent a version, a digest, a checksum, a commit hash, an option name or an address.** Versions are
   those of §5.11, each confirmed by the command of A2; every checksum and digest is the output of a command
   of A2, run by you; option names of Traefik come from its documentation at the pinned tag (D3). If a command
   cannot be run, say so in the pull request and leave the value out: a missing pin fails T-R111 or T-R112,
   which is the right failure.
5. No secret in code, tests, logs, fixtures, values files or rendered manifests. Test secrets are generated at
   run time into the test's directory; every suite that starts a process or renders the chart scans its
   outputs with the canary set (`test/instance/canaries.go`). The scrape token joins the set.
6. A process with every role must behave as before this sprint: no existing test is changed except those the
   design lists under "Changed tests". A test that fails and is not in that list is a finding: stop and ask.
7. A gap in sprint.md is a question to the orchestrator, not a choice. The open points O-1, O-2, O-3 and O-5
   must be decided before part C starts; the plan is written for the recommendations.
8. Text in English, in the style of the existing guides: what, why, how to check.

## Environment

- Go and Docker are available; `helm`, `kind`, `kubectl` and `kubeconform` are **not** installed: A2 downloads
  them into `local/tools` (git-ignored) with verified checksums. Outbound HTTPS goes through a proxy:
  `dl.k8s.io`, `get.helm.sh`, `kind.sigs.k8s.io`, `raw.githubusercontent.com`, Docker Hub and the Go module
  proxy answered when the design was written; `github.com` release pages and the GitHub API did not.
- `make db-up` and `make valkey-up` start the test PostgreSQL and Valkey; `make test` needs both.
  `make previous-binary` then `make test-upgrade` run the upgrade suite.
- Runs locally: everything of levels U, D, K, M, V, H and R. **CI only**, unless A2 shows the sandbox can run a
  kind node: level N (`test/kind`), like the Compose tests of 8.1. Say in the pull request which it was.

## Part A — Scaffolding (commit: `chore: sprint 8.2 scaffolding: tools lock, traffic package, topology harness, next-schema build, chart and cluster skeletons`)

Nothing in part A changes behaviour. After it: `make check` passes, every existing test passes.

### A1. Facts to confirm before anything else

Run and compare with §12; a difference is reported before continuing.

```
git rev-parse HEAD                                      # the design's commit or a descendant
ls docs/adr | tail -3                                   # 0080 is the highest
grep -rhoE 'T-R?[0-9]+' planning docs test internal cmd | sort -u | sort -t- -k2 -n | tail -2
ls internal/store/migrations/sql | tail -1              # 0017_events.sql
cat test/upgrade/PREVIOUS                               # version=v0.3.0
```

### A2. Tools and the lock — `test/kind/tools.lock`, `test/kind/tools.sh`, `Makefile`

1. Confirm the versions (each must answer as §5.11 says, or a newer patch of the same minor: then use what
   the command answers and say so):

```
curl -fsSL https://dl.k8s.io/release/stable.txt; curl -fsSL https://dl.k8s.io/release/stable-1.35.txt
curl -fsS https://get.helm.sh/helm-latest-version; curl -fsS https://get.helm.sh/helm3-latest-version
go list -m -json sigs.k8s.io/kind@latest | grep -E '"(Version|Time)"'
go list -m -json github.com/yannh/kubeconform@latest | grep -E '"(Version|Time)"'
curl -fsS 'https://hub.docker.com/v2/repositories/kindest/node/tags?page_size=20&ordering=last_updated' | grep -o '"name":"v1\.3[5-7][^"]*"'
```

2. Checksums, for `linux/amd64` and `linux/arm64` (write what these print into the lock, nothing else):

```
curl -fsSL https://get.helm.sh/helm-<v4>-linux-<arch>.tar.gz.sha256sum
curl -fsSL https://get.helm.sh/helm-<v3>-linux-<arch>.tar.gz.sha256sum
curl -fsSL https://kind.sigs.k8s.io/dl/<kind>/kind-linux-<arch>.sha256sum
curl -fsSL https://dl.k8s.io/release/<kubectl>/bin/linux/<arch>/kubectl.sha256
```

   kubeconform publishes a `CHECKSUMS` file with its release on GitHub; if it cannot be fetched, build the
   tool instead: `GOBIN=$PWD/local/tools go install github.com/yannh/kubeconform/cmd/kubeconform@<version>`
   (the module proxy verifies it against the checksum database) and record `kubeconform=<version> go-install`
   in the lock.
3. Node images by digest: `docker buildx imagetools inspect kindest/node:v1.35.8` and `…:v1.37.0`; record
   `kindest/node:<tag>@sha256:<index digest>`. The release notes of the pinned kind list the digest each node
   image must have: compare when the page can be read; when it cannot, say in the pull request that the digest
   is the registry's for the tag and was not compared.
4. `test/kind/tools.lock`: lines `name=version` and `name.sha256.<arch>=…`, and `node.oldest=`, `node.newest=`.
   `test/kind/tools.sh` (POSIX sh, `set -eu`): downloads each tool for the host's architecture into
   `local/tools`, verifies with `sha256sum -c`, refuses a mismatch, is idempotent. Helm 3 is installed as
   `local/tools/helm3`.
5. `Makefile`: `chart-tools` (runs the script), `chart-lint` (`go test -tags chart -count=1 ./test/chart/...`
   with `local/tools` first in `PATH`), `test-kind` (`K8S=oldest|newest`, default `newest`;
   `go test -tags kind -count=1 -timeout 40m ./test/kind/...`), `next-binary`, `next-image` (A5). Add them to
   `.PHONY` and to `make help`.
6. Try once: `make chart-tools && local/tools/kind create cluster --name probe --image <node.newest>`. If the
   node starts: `kubectl get pods -A`, then create two namespaces, a pod that listens, a default-deny
   NetworkPolicy and a client pod, and record whether the connection is refused (**this decides T-1282**:
   enforced, or "the CNI of the pinned kind does not enforce policies": then T-1282 is written, skips with that
   sentence and the pull request says so). Delete the cluster. If the node cannot start in the sandbox, record
   it: the cluster suite is CI only and the policy question is answered by the first CI run of D4.

### A3. The client: a blocking pop — `internal/valkey`

Read how the pinned `valkey-go` sends a blocking command (its README, "Blocking commands"; the client option for
the blocking pool). Add `func (c *Client) BlockingPop(ctx context.Context, key string, wait time.Duration) (value string, ok bool, err error)`
(`BLPOP key <seconds>`), on a connection that is not the pipelined one, with the error classes of the package.
If the library cannot keep the pipelined connection free of it, implement the same signature with `LPOP` and a
20 ms sleep when empty, and say so in the commit and in ADR 0081 (the design allows it, §12). `limits.Scripter`
gains what `LoadServer` needs through the adapter of `cmd/pandokos`; `internal/limits` still imports neither
the library nor `internal/valkey` (T-R104).

### A4. Harnesses — `test/traffic`, `test/instance`, `test/topology`

- Move from `test/upgrade/upgrade.go` to a new package `test/traffic` (no build tag), unchanged in behaviour:
  `Kind`, `Class` and its constants, `Outcome`, `Fingerprint`, `Client`, `Traffic` and its methods, `Correlate`.
  `test/upgrade` imports it; `Pin`, `Procedure`, `WriteReport`, `Restore` stay.
- `test/instance`: `Binary.Serve` takes roles through `args` (`--role`, …) as today's variadic; `Process` gains
  `Health string`, read from the `listening` line of the health listener; `Ready` waits for the listeners the
  process announced within 30 s (inference and admin when present, health when present). `instance.Next(tb)`
  and `instance.NextIncompatible(tb)` return the binaries of A5 and fail when the file is missing, with the
  make target in the message.
- `test/topology` (package `topology`): `World` over `dbtest` and `valkeytest` with
  `Start(roles string, extra ...string) *instance.Process`, `Gateways()`, `Admin()`, `Worker(i)`, `Stop`, `Kill`,
  the tenant and limit helpers of `test/replicas/fixture.go` (move the shared ones to a file both import, do
  not copy), and `Store()` as in `test/replicas`. Each process gets `PANDOKOS_LISTENERS_HEALTH_ADDRESS=127.0.0.1:0`
  and password files only for its roles; the other roles' keys point at `<dir>/absent/<name>`.
  `topology.Script` and `topology.Transcript` for T-1243 (§7): a call is `{method, path, body, key}`; the
  normalizer replaces UUIDs, instants, request IDs, keys and hashes by their kind and sorts object keys.

### A5. The next-schema build — `test/upgrade/next/probe.sql`, `Makefile`

- `test/upgrade/next/probe.sql`: the SQL of §5.9 without a header.
- `make next-binary` (`NEXT=compatible` by default, or `incompatible`): `rm -rf local/next*/src`; copy `cmd`,
  `internal`, `go.mod`, `go.sum` and `Dockerfile` to `local/next/src` (or `local/next-incompatible/src`); with
  `n` the highest number in `internal/store/migrations/sql`, write `sql/<n+1>_next_probe.sql` in the copy as the
  line `-- pandokos:compatible-from <n>` (or `<n+1>` for the incompatible build) followed by the probe; rewrite
  the copy's `migrations.sum`; build as `previous-binary` does, with
  `-X …/buildinfo.Version=next -X …/buildinfo.Commit=$(COMMIT)`, to `local/next/pandokos`. Keep `src` for
  `next-image`.
- `make next-image`: `docker build --build-arg VERSION=next -t pandokos:ci-next local/next/src` and
  `-t pandokos:ci-next-incompatible local/next-incompatible/src`.
- Check now that the probe applies after the tree's migrations on the test database and passes the existing
  schema lint (`go test ./test/isolation/ -run Lint` against a copy that includes it); adapt names, not the
  three classes of change. Until C7 the header is a comment and the next binary is simply a binary with 18
  (then 19) migrations.

### A6. Chart skeleton and its tests' harness — `deploy/helm/pandokos`, `test/chart`

- `Chart.yaml`: `apiVersion: v2`, `name: pandokos`, `type: application`, `version` and `appVersion` `0.4.0`,
  `kubeVersion: ">=1.35.0-0"`, description, home and sources as the README names them. `values.yaml` with the
  tree of §5.10 and a comment per value; `values.schema.json` (draft 2020-12 or the draft both Helm versions
  accept: check with `helm lint` of both); `templates/_helpers.tpl` with names and labels
  (`app.kubernetes.io/name`, `instance`, `version`, `component`); `.helmignore`.
- `deploy/helm/pandokos/ci/`: `split.yaml` (the minimum: the four password references, a local key, TLS
  secrets), `single.yaml`, `transit.yaml` (key service with per-role tokens), `valkey-sentinel.yaml`,
  `ingress.yaml` (both Ingresses, the ServiceMonitor), `no-policies.yaml`. Secret names in these files are
  canary-shaped names (`pandokos-db-gateway`), never values.
- `test/chart` (tag `chart`): `Render(tb, valuesFile string, set ...string) []Object` (runs
  `helm template` from `local/tools`, splits and decodes with `sigs.k8s.io/yaml` only if it is already a
  requirement of the root module, else with the YAML package the repository tests use), `RenderErr` for
  expected failures, `Upgrade bool` for `--is-upgrade`, and helpers `Deployment(name)`, `Container`, `Mounts`.
  The package fails, never skips, when `helm` is missing, with `make chart-tools` in the message.

### A7. Cluster suite skeleton — `test/kind`

`test/kind/cluster.go` (tag `kind`): `New(tb)` creates `pandokos-<random>` with the node image of
`K8S` from the lock, writes its kubeconfig into the test's directory (never the user's), deletes the cluster at
cleanup and collects `kubectl logs` of every pod of the test's namespaces first; `Kubectl`, `Helm`, `Load(image)`
wrappers; `Namespace(tb)`; `Prerequisites(tb, ns)` renders and applies PostgreSQL and Valkey with the images read
from `test/db/latest/compose.yaml` and `test/valkey/compose.yaml`, certificates from `test/testcert`, the roles
of `deploy/postgres/roles.sql`, generated passwords as Secrets; `Ingress(tb)` applies `test/kind/ingress/` (D3).
`TestMain` builds nothing: it requires `PANDOKOS_TEST_IMAGE`, `PANDOKOS_TEST_IMAGE_NEXT` and
`PANDOKOS_TEST_IMAGE_NEXT_INCOMPATIBLE` and fails without them.

### A8. Stubs so that part B compiles

Declarations only, each returning "not implemented" or the zero value: `config.Roles`, `ParseRoles`,
`Source.Roles`; the two keys in `keys.go` and `scope.go` (so the reference tests are updated in A, with the
reference page's two rows); `limits.Remote`, `NewRemote`, `ErrNoWorker`, `ErrLoadTimeout`, `ErrLoadQueueFull`,
`limits.LoadServer`, `Shared.Workers`, `Shared.Recheck`, `parseCounterID`, the load request type and its
codec; `migrate.Applied.CompatibleFrom`, `Status.Ahead`, the new signature of `Check` (callers adapted, behaviour
unchanged), `Migration.CompatibleFrom`; `vault.Verify`; `server.Options` fields for a health listener and
optional traffic listeners (existing callers unchanged).

**Verify A:** `make check`; `make test`; `make previous-binary next-binary && make next-binary NEXT=incompatible`;
`make chart-tools && local/tools/helm version && local/tools/helm lint deploy/helm/pandokos -f deploy/helm/pandokos/ci/split.yaml`.

## Part B — Tests first (commit: `test: sprint 8.2 tests, failing: roles, the health listener, the load through the worker, the newer schema, the chart, the cluster`)

Write every test of §9 under its name. After B: the new tests of levels U, D, K, M, V, H and R **fail** (run
each and keep the list of failures for the pull request); everything that passed before still passes; level N
compiles (`go vet -tags kind ./test/kind/...`).

### B1. Where each test lives

| Tests | File |
|---|---|
| T-1215 to T-1218 | `internal/config/roles_test.go` |
| T-1219, T-1224, T-1225, T-1227, T-1228 | `cmd/pandokos/roles_test.go`, `roles_db_test.go` |
| T-1220 to T-1223 | `internal/server/health_test.go`, `roles_test.go` |
| T-1226 | `internal/admin/limit_usage_db_test.go` (or beside the existing test of that handler) |
| T-1229 to T-1231 | `internal/limits/shared_wire_test.go`, `fuzz_test.go` |
| T-1232, T-1233, T-1239, T-1241 | `internal/limits/members_db_test.go`, `load_queue_db_test.go` |
| T-1234 to T-1238, T-1240 | `internal/limits/remote_db_test.go`, `loadserver_db_test.go`, the property factory |
| T-1242 | `internal/resolver/limits_test.go` |
| T-1243 to T-1253 | `test/topology/<name>_test.go`, one file each, as `test/replicas` |
| T-1254, T-1255 | `internal/store/migrate/compat_test.go` |
| T-1256, T-1257 | `internal/store/migrate/compat_db_test.go`, `cmd/pandokos/migrate_db_test.go` |
| T-1258 | `internal/store/migrations/upgrade_0018_db_test.go` |
| T-1259 | `internal/store/ready_db_test.go` |
| T-1260 | `test/isolation/lint_rolling_test.go` |
| T-1261 to T-1264 | `test/upgrade/next_test.go`, `compat_test.go`, `rolling_test.go` |
| T-1266 to T-1277 | `test/chart/<name>_test.go` |
| T-1278 to T-1283 | `test/kind/<name>_test.go` |
| T-R110 to T-R116 | `test/repo/chart_test.go`, `kubernetes_test.go`, `rolling_test.go`, `roles_test.go` |

### B2. Notes the test writer needs

- **T-1216** makes the path of every secret of a role the process does not run a directory: opening it fails,
  so "not read" is observable. **T-1224** gives wrong passwords for the other roles and reads
  `pg_stat_activity` for the test's database: only the role's user (and, for the gateway, the notification
  connection) appears.
- **T-1234 to T-1240** build two `Shared` stores on one `valkeytest` prefix: one with roles `g` and a `Remote`,
  one with roles `w`, a `Reconciler` and a `LoadServer`, clocks moved by the test as in `shared_db_test.go`.
  "One ledger read" is counted by a `Ledger` wrapper. T-1236 moves the clock; it does not sleep 5 s.
- **T-1240** adds one factory to the property files and no branch on the store (T-R105 forbids it).
- **T-1243**: the script is data (`test/topology/testdata/contract.script`), so a reviewer reads the scenario;
  both runs use `limits.store.kind: valkey`, so the only difference is the number of processes. An event
  delivered to a webhook and a rollup need the worker's intervals short (the variables `test/replicas` uses).
- **T-1245, T-1246**: "ready" is `/readyz` on the gateway's inference listener. The 200 ms bound of T-1246 is
  measured after the gateway's gauge reads 0; before that the test only asserts a 503 within 6 s.
- **T-1247** is the only test that waits for the horizon (use the three intervals of 8.1 §7 "Time").
- **T-1255** is a table over `(binary versions n, ledger rows with their K)`; no database.
- **T-1257** runs the built binary: exit code 3 is part of the contract.
- **T-1262, T-1263** select their pairs with `pairs(tb) []pair`: always `{old: instance.Build, new: instance.Next}`;
  plus `{old: instance.Previous, new: instance.Build}` when the previous binary needs schema 18 or later and
  every migration of the tree above its version declares it (read from the headers). With the v0.3.0 pin the
  second pair is absent and the test logs that it is.
- **T-1263**: the test is the load balancer (§5.9): a goroutine polls `/readyz` of every gateway each second
  and the traffic picks among those that answered 200; a refused connection is retried once on another. The
  streamed model is the gated one of `fakeprovider`, released after 1 to 20 s.
- **Chart tests** assert on decoded objects, never on text. T-1268's canary: every Secret name and key given
  in `ci/*.yaml` appears only in `secretName`/`secretKeyRef`-like fields and volume names. T-1276 writes dummy
  files (a 32-byte key, a self-signed pair from `test/testcert`, passwords) at `<tmp>/run/pandokos/secrets/…`
  and runs `config check --role r` with the rendered file after replacing the mount prefix by `<tmp>`.
- **Cluster tests**: one cluster for the package (`TestMain`), one namespace per test, the release named after
  the test. T-1280 starts traffic, waits 10 s, runs `helm upgrade --wait --timeout 10m`, keeps traffic 10 s
  more. Traffic goes to the ingress's published port on the node, read from the cluster, not assumed.
- **Repository tests** read files only. T-R114 computes the pin's schema version with the helper of
  `test/upgrade/schema_test.go` moved to a place both can import.

**Verify B:** `go vet ./... && go vet -tags 'upgrade chart kind' ./test/...`; `make test` (new tests fail, old
pass); `make test-upgrade`; `make chart-lint`.

## Part C — Implementation

### C1. Roles in the configuration — `feat(config): roles of a process: secrets and validation by role, the health listener's keys`

Files: `internal/config/roles.go` (new), `load.go`, `validate.go`, `keys.go`, `scope.go`,
`cmd/pandokos/roles.go` (new), `configcheck.go`, `docs/operations/configuration.md` (the two keys, V1 to V4).
`loadSecrets`, `loadDatabaseSecrets` and `loadStoreSecrets` take the roles and follow the table of §5.2; the
listener certificates are loaded for the roles that listen. `config check --role`. Makes T-1215 to T-1219 pass.
Verify: `go test ./internal/config/... ./cmd/pandokos/ -run 'Role|Health|Secrets'`.

### C2. Listeners by role and the health listener — `feat(server): listeners by role; the health listener`

Files: `internal/server/server.go`, `health.go` (new), `internal/health`. `server.Options`: the inference
fields grouped and optional, `Admin` optional, `Health` (address, metrics handler, token). `Listen` opens what
is configured; `Serve` with no traffic listener waits for the context; the stop sequence of §5.3 and §5.4
(health closes after the caller's flush: expose `CloseHealth()` or take the flush as a callback, whichever
keeps `runServe` simplest). The token comparison: SHA-256 of both, `subtle.ConstantTimeCompare`. Makes T-1220
to T-1223 pass; the existing `server` tests pass with their options adapted.
Verify: `go test -race ./internal/server/...`.

### C3. The process by role — `refactor(serve): one sequence for any set of roles; a registry of jobs; the vault's start by role`

Files: `cmd/pandokos/serve.go`, `serve_gateway.go`, `serve_admin.go`, `serve_worker.go`, `process.go` (new),
`vaultstart.go`, `people.go`, `metrics.go`, `counterstore.go`, `internal/vault/activate.go` (`Verify`),
`internal/admin` (the ledger option's comment).

1. `process` holds the configuration, logger, roles, the pools by role (absent for a role not run), the health
   state, the jobs and the flush steps. `run(role, name, fn)` is the only place a goroutine starts; jobs that
   must outlive the signal (ledger writer, event writer, unlimited-traffic recorder) are registered with a flag
   and stopped by the flush as today.
2. Move the construction of each component, unchanged, into the file of its role, in the order of today; a
   component needed by two roles (key providers, egress guard, telemetry, counter store) stays in `serve.go`.
   Cross-role uses: `adminOpts.Limits.Ledger = limits.NewLedger(adminDB)` (D-4); the admin's issuer-key cache
   is the gateway's when both run, its own otherwise; the metric sources are registered by the file of the
   role (a source of a role not run is nil, and `telemetry` already omits nil sources: check, and make it so
   where it does not).
3. Vault: `startVault` calls `vault.Verify` on the first pool the process has; then `kek_retire` with the
   worker pool if present; then `kek_activate` with the admin pool if present (§5.7). With admin and worker
   the calls and their order are those of `Activate` today.
4. Readiness checks by role (§5.4), without `counter-loader`, which is C5's.
5. The worker's stop (§5.4).
6. `starting` gains `roles`; the resource attribute of §5.8.
7. T-R108's source changes to the registrations: update `test/repo` and the inventory's Role column in
   `docs/reference/failure-behaviour.md` in this commit, so the test stays green.

Makes T-1224 to T-1228, T-1244, T-1248 to T-1250, T-1252, T-R116 pass. **Every existing suite passes
unchanged**: run `make test`, `make test-upgrade`, and the SDK suite.
Verify: `make test`; `go test ./test/topology/ -run 'SplitProcessesServe|Revocation|Credentials|Stop|JobsRun'`.

### C4. The store: roles, the index — `feat(limits): the role in the member registry; the index of tenants to fold; fold and sweep where the worker is`

Files: `internal/limits/lua/beat.lua`, `leave.lua`, `install.lua`, `foldbegin.lua` (headers and bodies, the
contracts of §5.6), `scripts.go`, `shared.go` (`SharedOptions.Roles`, `Workers()`, the sweep only with `w`,
`checkSettings` on common keys), `shared_keys.go` (`memRole`, `periodTenants`, `loadQueue`), `members.go`
(`PeriodTenants` from the index, paged), `shared_period.go`, `shared_wire.go`; the ACL lines of
`test/valkey` and `deploy/compose/replicas/setup.sh` (`+rpush +lpop +blpop +llen`) and the limits guide's ACL.
Status codes: add the constants in the place T-R105 compares with the headers. Makes T-1232, T-1239, T-1241
pass; T-1161 (the property tests) and the whole of `internal/limits` still pass.
Verify: `go test -race ./internal/limits/...`; `make test-sentinel` if Docker allows.

### C5. The load across processes — `feat(limits): a gateway asks a worker to load period counters through the counter store`

Files: `internal/limits/remote.go`, `loadserver.go`, `lua/loadreq.lua` (new), `shared_wire.go`
(`parseCounterID`, the request codec), `fuzz_test.go` and the fuzz list of the Makefile and CI,
`internal/resolver/limits.go` (the three errors are store failures with their class),
`cmd/pandokos/serve_gateway.go`, `serve_worker.go`, `counterstore.go` (no `Fallback` in a worker-only process;
`Remote` as the `Ensurer` when the worker role is absent, the reconciler otherwise; the `LoadServer` job in
every process with the worker role and `kind: valkey`), the check `counter-loader` and the lines
`waiting for a worker`, `no worker is running`, `worker seen`, `counter load request dropped`.

Contracts: §5.6 points 1 to 4. `Remote.Ensure` holds one flight per tenant with the lock type the reconciler
uses; its polling stops with the request's context. `LoadServer.Run` pops with `BlockingPop(1s)`, hands each
request to one of four goroutines, and compares the deadline with the store's clock as estimated by the last
heartbeat (`Shared.serverNow`). Makes T-1229 to T-1231, T-1233 to T-1238, T-1240, T-1242, T-1245 to T-1247,
T-1251 pass.
Verify: `go test -race ./internal/limits/... ./internal/resolver/...`; `go test ./test/topology/`;
`make fuzz` (the new target runs its minute).

### C6. Telemetry — `feat(telemetry): metrics and log lines by role; four instruments`

Files: `internal/telemetry` (M72 to M75, the attribute `pandokos.load.result`, closed), `cmd/pandokos/metrics.go`,
`docs/reference/metrics.md`, `docs/reference/logs.md`, the two Grafana dashboards only if a panel sums a
series a role no longer exports (it should not). Makes T-1253 and the reference tests pass.
Verify: `go test ./internal/telemetry/... ./test/repo/ -run 'Telemetry|Log|Metric'`; `go test ./test/topology/ -run Metrics`.

### C7. The migrator — `feat(migrate): a migration declares the oldest binary it runs with; a binary accepts a newer schema that allows it; migrate --rolling-only`

Files: `internal/store/migrations/sql/0018_schema_compatibility.sql` (the text of §5.9, exactly),
`migrations.sum` (`make migrations-sum`), `internal/store/migrate/load.go` (the header: first line, from
version 18 on), `compare.go` (two functions: the strict one for `Apply`, the accepting one for `Check`),
`apply.go` (read with `to_jsonb`, write the column from 18 on, `RollingOnly` option and the sentinel
`ErrNotRolling`), `internal/store/check.go` (`Ready` by the same rule, evaluated again when the count changes;
the line and M75's source), `cmd/pandokos/migrate.go` (the flag, exit 3, the line `migration refused`),
`serve.go` (the line `schema ahead of this binary`), `test/isolation/lint.go` (L-24),
`internal/store/migrations/upgrade_0018_db_test.go`, `docs/operations/database.md` (the lint rule's row).
The existing `dbtest` template and every `upgrade_00NN` test must still pass: the ledger has one more column.
Makes T-1254 to T-1260 pass. Re-run `make next-binary` for both variants: the copies now have 19 migrations and
a header that means something.
Verify: `go test ./internal/store/... ./test/isolation/... ./cmd/pandokos/ -run 'Migrat|Compat|Rolling|Lint|Ready'`;
`make test-upgrade` (the v0.3.0 pin: stop, migrate, start still passes, and `TestVersionsDoNotMix`).

### C8. The upgrade suite — `test(upgrade): the older binary on the newer schema; the rolling upgrade with traffic`

Files: `test/upgrade/upgrade.go` (`Procedure.MigrateRolling`, the per-instance replace), `traffic_test.go`
(chooses its procedure, D-18), `next_test.go`, `compat_test.go`, `rolling_test.go`,
`docs/operations/upgrade.md` only if a step's name must match (T-R102 binds the procedure to the guide; E
rewrites section 5). Makes T-1261 to T-1264 pass. If T-1262 or T-1263 finds that the tree's own binary
misbehaves on the probe's schema (a `SELECT *` in hand-written SQL, an insert without a column list), that is
a finding of this sprint: fix it here and name it in the pull request.
Verify: `make previous-binary next-binary && make next-binary NEXT=incompatible && make test-upgrade`.

## Part D — Chart, cluster, CI

### D1. The chart — `feat(deploy): a Helm chart: three roles, secrets by reference, probes, roll-out, migration job, network policies`

Files: `deploy/helm/pandokos/templates/`: `configmap.yaml`, `deployment.yaml` (one template ranged over the
components of the topology), `service.yaml`, `ingress.yaml`, `job-migrate.yaml` (two hooks' worth: the job and
its ConfigMap), `networkpolicy.yaml`, `pdb.yaml`, `serviceaccount.yaml`, `servicemonitor.yaml`, `NOTES.txt`
(the `kubectl exec … init` line and the two Service names; no secret), `_helpers.tpl`; `values.yaml`,
`values.schema.json`, `README.md` of the chart (a pointer to the guide).

- Tables of §5.10 are the specification: objects, values, managed keys, pods, roll-out, policies.
- Secrets: a helper maps each value of the form `{secret, key}` to a volume, a mount under
  `/run/pandokos/secrets/<name>` and the configuration key; a component gets the helper's output only for the
  secrets of its role. A required reference left empty fails the render with the value's name
  (`database.passwords.gateway.secret is required`); with `topology: single` the pod gets the three runtime
  passwords.
- `upstream.tls.ca_file` and any other file the chart does not name: `extraVolumes`, `extraVolumeMounts` and
  the key in `config`; the guide shows it.
- The ConfigMap: `config` deep-merged under the managed keys; the managed-key check runs first.
- The job: `helm.sh/hook: pre-install,pre-upgrade`; the argument `--rolling-only` when `.Release.IsUpgrade`
  and `migration.rollingOnly`; `ttlSecondsAfterFinished` is not used (the delete policy removes it).
- Makes T-1266 to T-1277 and T-R110 pass.
Verify: `make chart-lint`; `local/tools/helm template r deploy/helm/pandokos -f deploy/helm/pandokos/ci/split.yaml | local/tools/kubeconform -strict -summary -kubernetes-version 1.37.0 -`
(the ServiceMonitor is a custom resource: render it apart and pass `-ignore-missing-schemas` for that file only).

### D2. Chart tests complete — `test(chart): render tests against both Helm versions and both Kubernetes versions`

Whatever of T-1266 to T-1277 D1 left failing, and `make chart-lint` running every render test with `helm`
and with `helm3`. Verify: `make chart-lint`.

### D3. The cluster suite — `test(kind): the chart on a cluster: install, both topologies, a rolling upgrade with traffic, a refused upgrade, policies, canaries`

Files: `test/kind/*.go`, `test/kind/ingress/` (Traefik as a DaemonSet with host ports, its RBAC, an
`IngressClass`, and the options of its column of the load-balancer table: balancing, flush, timeouts, retry,
life cycle; **read each option's name for the Kubernetes providers in the documentation of the tag pinned in
`deploy/compose/replicas/compose.traefik.yaml`** and note the page in a comment), `test/kind/values/*.yaml`.
The provider endpoint is `http://<gateway of the kind network>:<port>` (`docker network inspect kind`), a
private address the test registers as a private host exactly as `test/compose/replicas_test.go` does; if pods
cannot reach it on the runner, run the fake provider as a pod from an image built in the job and say so.
Makes T-1278 to T-1283 pass in CI. Verify locally if A2 allowed: `make image next-binary next-image && make next-binary NEXT=incompatible next-image && make test-kind`.

### D4. CI — `ci: sprint 8.2: the chart job, the cluster job on the oldest and newest Kubernetes, the next-schema build in the upgrade job`

File: `.github/workflows/ci.yml` only.

- `chart`: checkout, setup-go (the pins already in the file), `make chart-tools`, `make chart-lint`.
- `kind`: `strategy.matrix.k8s: [oldest, newest]`, `fail-fast: false`; build `pandokos:ci` as the job `image`
  does (same action pins), `make next-binary next-image` for both variants, `make chart-tools`,
  `make test-kind K8S=${{ matrix.k8s }}` with the three image variables; on failure upload the suite's
  collected logs after the suite's own canary scan; always delete leftover clusters.
- `upgrade`: one more step after "Build the previous release": `make next-binary && make next-binary NEXT=incompatible`.
- `fuzz`: the new target, if the job lists targets.
- No `continue-on-error`, no `if:` that skips on pull requests (T-R112). Dependabot: nothing to add (no new
  ecosystem directory; the lock is held by tests).
Verify: `go test ./test/repo/ -run 'KindInfra|SupportedKubernetes|ReleasePipeline|CIRuns|SupportedMajors'`;
the pull request's run.

### D5. Container and Compose — `chore(deploy): the image documents the health port; the references' counter store user may use the load queue`

Files: `Dockerfile` (`EXPOSE 8080 8081 8082`, nothing else), `deploy/compose/replicas/setup.sh` if C4 did not
already carry the ACL, `docs/operations/container.md`. The Compose references keep one process per replica
with every role: no `--role` there. Verify: `go test ./test/repo/ -run 'Compose|Container'`; the `image` job.

## Part E — Documentation and decision records (commit: `docs: sprint 8.2: separate roles, the rolling minor upgrade, Kubernetes; ADR 0081 to 0083`)

### E1. `docs/operations/kubernetes.md` (new)

Sections, in this order (T-R115 reads the headings): 1. What the chart installs and what it does not
(prerequisites: PostgreSQL with the four roles, Valkey with the ACL, an ingress controller, the Secrets);
2. Supported versions (Kubernetes, Helm) and how they move; 3. Secrets: the list by role, how to create each
(`kubectl create secret generic … --from-file`), why the chart creates none; 4. Installing: values, the
migration job, `init` by `kubectl exec`; 5. Topologies: split and single, replicas, two workers; 6. Probes,
the health listener and the scrape token, the ServiceMonitor; 7. Ingress: the ten requirements on Kubernetes
(the mapping of §5.10), the worked Traefik example that CI runs, the administration entry point; 8. Network
policies: the table, what a CNI must do, the peers to fill in; 9. Upgrading: a rolling minor, a minor that does
not roll, going back, a changed ConfigMap or Secret; 10. When a role is not running (link to the failure
reference); 11. Maintaining the tools' lock.

### E2. Changed pages

| Page | Change |
|---|---|
| `docs/operations/deployment.md` | A fourth column and section "4. Kubernetes": when, what it gives, what you need, guide |
| `docs/operations/upgrade.md` | Section 5 "Versions that may run together": point 3 becomes the mechanism (the header, acceptance, `--rolling-only`, exit 3, the gauge, how a release says whether it rolls); section 4 gains the rolling procedure beside stop–migrate–start; section 6 "Going back" gains the window; section 9 lists the new tests |
| `docs/operations/replicas.md` | Roles: identical replicas or separate processes; who loads, folds, sweeps; the settings check sees gateways and workers |
| `docs/operations/limits.md` | The load through the worker, its three failure classes, the ACL's four commands, "no worker running" |
| `docs/operations/configuration.md`, `container.md`, `telemetry.md`, `database.md`, `vault.md`, `backup-and-restore.md` | The flag and the two keys; the health port; the scrape token and the roles attribute; `compatible_from` and L-24; activation and retirement by role; after a restore, the step of 8.1 is unchanged and a worker must run |
| `docs/reference/failure-behaviour.md` | Section "Separate roles" (§5.6's table and one row per role not running) with tests that exist; the inventory's Role column |
| `docs/reference/logs.md`, `metrics.md` | §5.8 |
| `docs/architecture/overview.md`, `security-model.md`, the threat model review's tables | The processes by role; TB-10, TM-66 to TM-70; F-20 answered for the health listener; D-28 stated |
| `docs/requirements/README.md` | OPS-04 and OPS-05 delivered, with the sprint |
| `docs/releases/v0.4.0-draft.md` | Separate roles, the two keys, the chart, the Kubernetes versions, "the upgrade from v0.3 does not roll", the mechanism from v0.4 on |
| `README.md` | A line and a link for Kubernetes under deployment |

### E3. Decision records (status `proposed`, date of the commit; index in `docs/adr/README.md`)

**ADR 0081 — Separate roles: what each process opens, the role of every job, the worker loads the counters.**
Amends ADR 0078 (points 5, 10, 12 and "Consequences": who loads, folds and sweeps; ten scripts; the index and
the queue), ADR 0079 (points 1 and 6: the inventory has a role), ADR 0062 (point 7: a second scrape endpoint
with its own credential). Decision points: 1 the flag and its meaning (D-1); 2 pools, listeners, secrets by
role and one configuration for all (D-2); 3 the health listener and the scrape token (D-3); 4 the job
registry and the role of each job (the table of §5.5); 5 the administration API reads the ledger with its own
grant (D-4); 6 only the worker reads the ledger for counters, the load request, its bounds and failure classes
(D-6, D-8); 7 the index of tenants and the fold by any worker (D-5); 8 the role in the registry, `workers`,
the start gate and why readiness does not follow the workers afterwards (D-7); 9 the vault's start by role
(D-12); 10 an admin process is not a member of the store (D-11); 11 the settings check on common keys (D-10);
12 what separation does not give: the key (D-28). Alternatives: a definer function or a column grant that lets
the gateway read sums of the ledger; an RPC between gateway and worker; preloading every counter; a queue in
PostgreSQL; an exec probe; an anonymous scrape. Consequences as §11.

**ADR 0082 — Rolling minor upgrades: the mechanism.** Amends ADR 0026 (the ledger's column, the header), ADR
0075 (point 5) and ADR 0079 (point 8: the rule now has a mechanism, and "the next minor" is "a newer schema
that declares this one"). Decision points: 1 the header and its meaning (D-13); 2 migration 0018 (D-14);
3 acceptance in `Check` and `Ready`, strictness of `Apply` (D-15); 4 `--rolling-only` and exit 3 (D-16);
5 L-24 and the dynamic test (D-17); 6 the synthetic pair, the real pair, the incompatible build; 7 the traffic
test chooses its procedure (D-18); 8 what a mixed installation is and what going back does not undo.
Alternatives: release numbers in the binary; `pandokos_version` of the ledger (build versions are `dev` and
`ci`); accepting any newer schema; a build tag for the test migration.

**ADR 0083 — The Helm chart and the supported Kubernetes versions.** Decision points: 1 one chart, no
dependency, prerequisites outside (scope); 2 no Secret rendered (D-19); 3 topologies (D-20); 4 probes,
roll-out, the delay (D-21); 5 the chart manages paths, addresses and the delay only (D-22); 6 the migration
hook; 7 Ingress objects and the controller CI runs (D-23); 8 `init` (D-24); 9 the three newest minors, the
oldest and newest in CI, how the matrix moves (D-25); 10 the tools' lock (D-26); 11 not published in this
sprint (D-29). Alternatives: Kustomize bases; secrets from values; a `preStop` sleep; an operator.

History lines (one sentence each, dated): ADR 0003 (the flag exists), 0027 (a process holds one role's user),
0051 (the worker loads), 0055 (the roles attribute holds no tenant data), 0077 (common keys), 0080 (the
cluster suite runs the latest majors; its legs are unchanged).

### E4. Planning files

`planning/roadmap.md` (8.2's row), `planning/epics/08-scale-out/epic.md` (the "Delivered by" paragraph of 8.2),
this sprint's front matter `status`. The maintainer's decisions on the open points are written into §12 of
sprint.md when given.

**Verify E:** `go test ./test/repo/...`; links: the repository's link test.

## Part F — Verification (no commit unless something is found)

1. `make check` (format, vet, lint, generate-check, secrets, vuln).
2. `make db-up valkey-up && make test`; `make test-sdk`; `make previous-binary next-binary && make next-binary NEXT=incompatible && make test-upgrade`.
3. `make chart-tools chart-lint`.
4. `make test-kind K8S=oldest` and `K8S=newest` where A2 allowed; otherwise the two legs of the job `kind`.
5. The definition of done of §10, line by line, with the evidence in the pull request: the list of tests that
   failed after B; the exit tests' runs; T-1243's transcripts (their sizes); the unchanged suites; T-1282's
   state; what ran in CI only.
6. A fresh reading of `git diff --stat` against the rules: one migration, no change of the API document, of a
   `go.mod`, of `release*.yml`; no new action.
7. Canary: `make secrets`; grep the cluster job's artefact names for the canary set's test (it ran).

## What the implementer does not do

- Publish the chart, tag anything, change the release workflows or `test/upgrade/PREVIOUS`.
- Add a chart dependency, a CRD, an operator, an autoscaler, a Secret template.
- Give the gateway role any grant, or any process a credential of a role it does not run.
- Build certificate reload, Kubernetes authentication to the key service, or a role key in the configuration.
- Change the behaviour of a process that has every role, or of `limits.store.kind: memory`.
- Write a version, digest, checksum or option name that no command or document it read produced.
