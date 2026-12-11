# Sprint 14.2 — Implementation plan

- Design: [sprint.md](sprint.md). Section numbers (§) refer to it; T-numbers are its tests, D-numbers its
  decisions, O-numbers its open points. "14.1 §n" is the design of sprint 14.1.
- Each part below is self-contained: an agent needs sprint.md and that part only. Parts run in order
  A, B, C1, C2, C3, C4, D, E, F. **Each is one commit** (C2 and C3 may each be two: the script's output, then
  the hand edits), and the tree builds after each.
- Suggested grouping: A and B one agent; C1 one agent (the only part that writes product code; the most
  careful review); C2 and C3 one agent; C4 and D one agent; E one agent; F one agent that did none of the
  others. The risk class is high: C1 gets a second reviewer before C2 starts.
- **O-1 of sprint.md must be decided before C1.** If the maintainer refuses the fourth exception, stop: C1 as
  written does not apply.

## Rules for the implementer

1. Work on the branch the orchestrator names; do not create one. Every commit is signed off in the
   maintainer's name (`git commit -s`; the identity is the repository's git configuration, never changed or
   overridden) and keeps the signature the configuration asks for (`commit.gpgsign`, SSH): never disable it. No
   co-author line, no attribution line, no tool footer, no link to a session and no mention of an assistant or
   of a model in any commit message, pull request title or description, comment, review, release text or file.
2. **No behaviour change.** No string literal of the product changes (error texts, log messages and fields,
   metric names, configuration keys, payloads: D-8). No migration content, no file under `api/` or
   `deploy/`, no `go.mod` or `go.sum` change. If something seems to need one, stop and ask.
3. **Never touch** `.github/workflows/release*.yml`, `test/upgrade/PREVIOUS`, `docs/releases/`,
   `docs/history/`, and, in `planning/`, anything but what E5 names. If one of them turns out to name a moved
   path, report it; do not edit it.
4. **The format files are frozen.** In C1 no line of `envelope.go`, `named.go`, `sealer.go`, `local.go`,
   `router.go`, `unwrapcache.go`, `provider.go`, `providers.go`, `move.go`, `check.go`, `activate.go`,
   `rewrap.go` or `transit*.go` changes. In C2 they are renamed and their import lines rewritten, nothing else.
5. **Tests change by path only**, except the tests §9 names under "Changed tests of earlier sprints", and
   there only as it says. A test that fails after a move is fixed by its path; if an assertion seems wrong,
   stop and ask.
6. **No secret anywhere.** The fixture's key is the published sequence of T-301; plaintexts are canaries.
   Never paste a key of `local/` into a file, a test or a message.
7. The script of C2 is run from a scratch directory and is **not committed**. Probes (part F) are made in the
   working tree, run, and deleted before any commit.
8. The rewrite reads tracked files only (`git ls-files`): `local/` holds old copies of the tree
   (`local/previous`, `local/next*`) that must not be touched; rebuild them after the move (part D).
9. New tests follow CONTRIBUTING: `t.Parallel()` first where nothing is shared; the identifier in the comment
   above each test (`// TestX is T-n: …`).

## Environment

```sh
make db-up valkey-up                 # local/testdb/env, local/testvalkey/env
make test-nodb                       # no database: two tests fail on origin/main too (§12), ignore those two
make test                            # everything of the root module; the limits package on its own
make generate-check                  # apigen, permdoc, sqlc: the generated code is current
make secrets                         # gitleaks, with the fixture
# golangci-lint v2.5.0 built with the Go of the tree (the released binary refuses Go 1.26 modules):
GOBIN="$PWD/local/tools" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.5.0
PATH="$PWD/local/tools:$PATH" make lint
make previous-binary && make test-upgrade    # the upgrade from v0.4.0 (part F)
```

If `go install` cannot reach the module proxy, say so in the report of the part: the linter then runs in CI
only, and F4 is done on the pull request.

## Part A — The fixture and the scaffolding (commit: `test: sprint 14.2 a fixture of values sealed by v0.4, and the unsealer's scaffolding`)

Nothing of the product changes behaviour; `make test` is green.

### A1. The fixture, T-1373 and T-1374

Check first that the code is v0.4's: `git diff --stat dfd6e6ad86e63c53db140a07c1948d1f760390c6 HEAD -- internal/vault`
prints nothing. If it prints something, stop and report.

`test/fixtures/vault/v0.4-sealed.json`, written by the test below with `-update`, never by hand:

```json
{
  "comment": "Values sealed by the vault of v0.4.0 with a synthetic key (the public byte sequence 40..5f). Not a secret. Rewritten only by go test -run TestV04SealedValuesOpen -update at a commit whose internal/vault is v0.4.0's.",
  "kek_file": "QEFCQ0RFRkdISUpLTE1OT1BRUlNUVVZXWFlaW1xdXl8=",
  "kek_version": "<what the provider reports>",
  "tenant": "00010203-0405-0607-0809-0a0b0c0d0e0f",
  "data_key_version": 1,
  "wrapped_data_key": "<hex>",
  "credentials": [
    {"id": "10111213-1415-1617-1819-1a1b1c1d1e1f", "provider": "openai", "label": "long",
     "plaintext": "synthetic-golden-credential-0001", "sealed": "<hex>", "fingerprint": "<hex>", "hint": "0001"},
    {"id": "10111213-1415-1617-1819-1a1b1c1d1e20", "provider": "anthropic", "label": "short",
     "plaintext": "golden-short", "sealed": "<hex>", "fingerprint": "<hex>", "hint": ""},
    {"id": "10111213-1415-1617-1819-1a1b1c1d1e21", "provider": "openai", "label": "unicode",
     "plaintext": "synthetic-golden-crédential-ключ-0003", "sealed": "<hex>", "fingerprint": "<hex>", "hint": "<last four characters>"}
  ],
  "named": [
    {"kind": "pandokos/webhook-secret/v1", "object": "30313233-3435-3637-3839-3a3b3c3d3e3f",
     "plaintext": "synthetic-golden-webhook-secret-0001", "sealed": "<hex>"}
  ]
}
```

`internal/vault/golden_test.go`, package `vault`:

- `var update = flag.Bool("update", false, "rewrite test/fixtures/vault/v0.4-sealed.json")`.
- With `-update`: build `NewLocalProvider(secret.New(kek_file))`; the raw data key is the sequence
  `20 21 … 3f` (32 bytes, the one of T-301; it is **not** written to the file); `Wrap` it under
  `DataAAD(tenant, 1)`; `NewDataKey`; `Seal` each credential; seal the named secret with the unexported
  `namedAAD` and `k.enc` exactly as `SealNamed` does (`0x01` then `enc.Seal(out, nil, plain, aad)`); compute
  `Fingerprint` and `Hint`; write the file with `json.MarshalIndent` (two spaces, final newline). Then fall
  through to the assertions.
- Without `-update` (and after it): the assertions of T-1373 in §9, through **exported** names only
  (`NewLocalProvider`, `Versions`, `Unwrap`, `DataAAD`, `NewDataKey`, `Open`, `OpenSecret`, `Fingerprint`,
  `Hint`, `ErrUndecryptable`), so that the file survives the split unchanged but for its package clause
  staying `vault`. The file is found from the repository root (`testutil.RepoRoot`), not by a relative path.
- The part "from C1: also with `Unsealer.Unseal`" is added in part B.

`internal/vault/golden_opener_test.go`, package `vault` (it uses `fakeSource`, `newOpener`, `testClock`
and `principalOf` of `opener_cache_test.go`): T-1374 as §9 says. The rows are built from the fixture:
`queries.GetDataKeyRow{Version: 1, KekVersion: kek_version, WrappedKey: wrapped}`, one
`GetCredentialForUseRow` per credential (state `active`), the first `openai` one also as the default.

Run once: `go test ./internal/vault/ -run TestV04SealedValuesOpen -update`, then without the flag.

**Verification:** `go test -count=1 -run 'TestV04' ./internal/vault/` passes; flip one hexadecimal digit of a
`sealed` value in the file: both tests fail; restore (`git checkout`). `make secrets` passes; if gitleaks
flags the fixture, add its path to the path allowlist of `.gitleaks.toml` with the comment "synthetic values
sealed with a published byte sequence (sprint 14.2)" and nothing else.
`git status --short` shows the fixture and the two test files only (and `.gitleaks.toml` if needed).

### A2. The scaffolding of the unsealer

`internal/vault/unsealer.go`: the constant, the types and the functions of §5.5 with their doc comments.
`NewUnsealer` and `Unseal` return `errors.New("vault: not implemented")`; `Invalidate` and `Flush` do
nothing; `UnsealError.Error` and `Unwrap` and the six redaction methods of `Unsealer` are implemented now
(they are plumbing; copy the six of `Sealed`).

**Verification:** `go build ./... && go vet ./internal/vault/`; `make test` green; `make lint` clean (the
unused-parameter rule: name unused parameters `_`).

## Part B — Tests first (commit: `test: sprint 14.2 tests: the unsealer, the moved tree, the linter rules, the record`)

The tree builds; these tests **fail**, each for the reason given. Record the failure of each in the commit
message body (one line per test).

| Test | File at this commit | Fails because | Green after |
|---|---|---|---|
| T-1375 `TestUnsealer` | `internal/vault/unsealer_test.go` (package `vault`) | `NewUnsealer` is not implemented | C1 |
| T-1377 `TestUnsealPrintsNothing` | `internal/vault/unseal_print_test.go` (package `vault_test`) | the same | C1 |
| T-1373, the unsealer step | `internal/vault/golden_test.go` | the same (the rest of T-1373 still passes: put the step in a subtest `through the unsealer`) | C1 |
| T-R132 `TestTreeMatchesOwners` | `test/repo/move_test.go` | the kernel packages are not under `internal/kernel/` | C3 |
| T-R133 `TestNoStalePath` | `test/repo/move_test.go` | `internal/store` and the others exist | C3 (C4 if a test by name still holds a flat text) |
| T-R134 `TestNoDeadLinterRule` | `test/repo/move_test.go` | no rule `credentials-is-below-the-planes`; no exclusion of `internal/kernel/admin` | C4 |
| T-R135 `TestVaultSplit` | `test/repo/move_test.go` | `internal/kernel/vault` does not exist | C2 |
| T-R136 `TestTheMoveRecord` | `test/repo/move_test.go` | ADR 0088 does not name sprint 14.2 | E |

T-1376 is written in C1 with the package it tests (a test of a package that does not exist cannot build).

Notes for the tests:

- T-1375 uses a fake `DataKeySource` with a read counter, a failure switch and an `onRead` hook (the shape of
  `fakeSource.dataKey` in `opener_cache_test.go`), a counting provider (the shape of `countingProvider` in
  `opener_flight_test.go`) and a `testClock`. Declare them in `unsealer_test.go` under names that do not
  collide with those of `opener_cache_test.go`, which is in the same package until C1 (`ukSource`, `ukClock`,
  `ukProvider`).
- T-R133: the list of moved directories is the two lists `K` and `M` of the script in C2 plus `certbundle`;
  the files are `git ls-files` minus the exclusions of the script (`planning`, `docs/history`,
  `docs/releases`, `docs/adr`, `docs/architecture/threat-model-review-*.md`,
  `docs/operations/restore-drill-*.md`, `test/upgrade/PREVIOUS`, `.github/workflows/release*.yml`, `go.sum`)
  and minus `test/repo/move_test.go` itself. Match with
  `(^|[^A-Za-z0-9_/-])internal/(<names>)([^A-Za-z0-9_-]|$)` and, for import paths,
  `pandokos/internal/(<names>)…`; one regular expression with `\binternal/(<names>)(?:[^A-Za-z0-9_-]|$)` is
  enough because `internal/kernel/store` does not contain `internal/store`.
- T-R134 reads `.golangci.yml` with `yaml.Unmarshal` as T-R130 does (`walk`, `stringList` of
  `boundary_test.go`). A `files` entry is checked when it has the form `[!]**/<dir>/**`; `$all`, `$test`,
  `**/cmd/**`, `**/internal/**` and `**/test/**` are accepted as they are.
- T-R132 uses `ownership.Load`, `GoPackages`, `Imports` and the `go/parser` for the files under `test/`.

**Verification:** `go build ./... && go vet ./...`; `go test ./internal/vault/ ./test/repo/` fails with
exactly the tests of the table (and T-1373's subtest).

## Part C1 — Split `vault` in place (commit: `refactor(vault): the unsealer in the kernel's vault, the provider credentials in llmgateway/credentials`)

The only part that writes product code. Paths are still flat except the new package, which is created at its
final place: `internal/modules/llmgateway/credentials`.

### C1.1 `internal/vault/unsealer.go`

Cut from `opener.go`, with no change of logic: `maxDataKeyEntries` (now `MaxDataKeys`), `minCacheTTL`,
`maxDataKeyTTL`, `dekEntry`, `dekFlightKey`, `dekResult`, `dekFlight`, `dataKey`, `loadDataKey`,
`readDataKey`, `cachedDataKey`, `putDataKey`, the `dataKey` method of `dbSource` (it becomes the unexported
`dbKeys{db}` implementing `DataKeySource` with `queries.New(tx).GetDataKey` inside `WithTenant`, mapping the
row to `DataKeyRow`). The `Unsealer` holds: provider, source, logger, clock, lifetime; `mu`, a map
`tenant.ID → map[int32]dekEntry`, the count, the epoch; `fmu`, `dekFlights`, `loads` — the same names as
today, so that the flight test keeps reading them.

`Unseal`:

```go
epoch, start := u.epochNow(), u.now()
dk, kek, cause, err := u.dataKey(ctx, id, keyVersion, epoch, start)
if err != nil {
	if cause == "" { return secret.Secret{}, err }            // the database, or the caller's context
	return secret.Secret{}, &UnsealError{Cause: cause, KEKVersion: kek, Err: err}
}
plain, err := dk.Open(credentialID, sealed)
if err != nil {
	return secret.Secret{}, &UnsealError{Cause: "authentication", KEKVersion: kek, Err: ErrUndecryptable}
}
defer clear(plain)
return secret.New(string(plain)), nil
```

The causes and errors of `readDataKey` stay as they are today:

| Condition | `Cause` | `Err` (text unchanged) |
|---|---|---|
| no row | `data_key_missing` | `ErrUndecryptable`: "the data key of the tenant is missing" |
| the source fails otherwise | — (no `UnsealError`) | `ErrUnavailable` wrapping the source's error |
| the provider answers `ErrUnwrap` | `data_key_unwrap` | `ErrUndecryptable`: "the data key does not unwrap" |
| the provider answers `ErrProviderUnavailable` | `kek_provider_unavailable` | `ErrUnavailable`: "the key provider is not available" |
| any other provider error | `kek_unavailable` | `ErrUnavailable`: "the key-encryption key is not available" |
| `NewDataKey` fails | `data_key_unwrap` | `ErrUndecryptable`: "the data key is not usable" |
| the flight was cancelled, or the caller's context ended | — | `ErrUnavailable` wrapping the context's error |
| the value does not decrypt | `authentication` | `ErrUndecryptable` |

`Invalidate(id)`: lock, `epoch++`, drop the tenant's map, adjust the count. `Flush()`: lock, `epoch++`, new
map, count zero; **no log line**. When the map is full (`MaxDataKeys`), empty it and write the debug line
`"vault cache flushed"`, `"reason"`, `"full"` as today. Constructor texts: `"vault: an unsealer needs a
database or a source, not both"`, `"vault: an unsealer needs a key provider"`, `"vault: an unsealer needs a
logger"`, `"vault: the data key lifetime must be between 1s and 15m"` (the last one is today's text).

Delete `internal/vault/opener.go` when C1.2 has taken the rest. `git mv internal/vault/validate.go
internal/modules/llmgateway/credentials/validate.go` and change its package clause; nothing else in it.
Rewrite `doc.go`: the package holds the keys and seals and opens values for the packages that keep them; it
no longer says "the provider credentials", "the Opener" or "the validator"; it keeps the sentences on the
key-encryption key, the encryption libraries (ADR 0033) and secrets never being logged.

### C1.2 `internal/modules/llmgateway/credentials`

- `doc.go`: `// Package credentials holds the provider credentials of a tenant: the Opener resolves, opens
  and caches the credential a call is made with, and the Validator presents a credential to its provider.
  It keeps no key: sealed values are opened by the vault of the kernel.`
- `opener.go`: what is left of `internal/vault/opener.go` — `maxCredentialEntries`, `minCacheTTL`,
  `maxCredentialTTL`, `maxDataKeyTTL` (for the option check only), the errors, `NotUsableError`,
  `OpenerOptions`, `Use`, `Opened`, `source` (two methods), `dbSource` (two methods), `credRow`,
  `credEntry`, the per-tenant cache without `deks`, `Opener`, `NewOpener`, `newOpener`, `Open`, `openRow`,
  `opened`, `Invalidate`, `Flush`, and the credential half of the cache functions. Git will show it as a
  rename of `opener.go` with deletions: keep the order of the declarations so that the diff reads.
- `newOpener(o, src, keys)`: the four checks of today in today's order with today's texts (provider, logger,
  credential lifetime, data key lifetime), then
  `vault.NewUnsealer(vault.UnsealerOptions{Source: keys, Provider: o.Provider, Logger: o.Logger, Now: now, DataKeyTTL: o.DataKeyTTL})`.
  `NewOpener` refuses a nil database first with today's text (`"vault: an opener needs a database"`) and
  passes `dbSource{db}` and a `DataKeySource` over the same pool. To get that source without exporting more,
  `NewOpener` calls `vault.NewUnsealer` with `DB: o.DB` itself and hands the unsealer to an unexported
  constructor shared with `newOpener` — `build(o, src, u *vault.Unsealer)`; `newOpener` makes `u` from
  `keys`.
- `openRow`: as §5.6. The `fail` closure keeps its log call byte for byte; its arguments come from the
  `*vault.UnsealError`.
- `Invalidate`: same `switch` on the payload. In the tenant case `o.keys.Invalidate(tid)` then
  `o.dropTenant(tid)`; in the default case `o.flush("unknown_payload")`. `flush(reason)` calls
  `o.keys.Flush()` first, then empties its own map under its lock, then writes the debug line.
- No error text, log message or field name changes: copy, do not retype.

### C1.3 Callers (qualifier changes only)

Find them: `grep -rnE 'vault\.(Opener|NewOpener|OpenerOptions|Use|Opened|ErrDenied|ErrNoCredential|NotUsableError|Verdict|Accepted|Rejected|Indeterminate|ValidationTarget|Validator|NewValidator|ValidatorFamilies)\b' --include=*.go cmd internal test`.
At the design commit: `cmd/pandokos/serve_gateway.go`, `cmd/pandokos/serve_admin.go`,
`internal/resolver/credentials.go`, `internal/resolver/resolver_db_test.go`, `internal/admin/admin.go`,
`internal/admin/credentials.go`, `internal/admin/credentials_ops_db_test.go`, `test/e2e/rotation_test.go`,
and the tests of `internal/vault` that stay (through `helpers_db_test.go`, `print_test.go`). Each gets the
import `github.com/pandokos/pandokos/internal/modules/llmgateway/credentials` and the qualifier
`credentials.` on those names; `vault.` stays on everything else. A file that no longer uses `vault` loses
the import. Comments that say `vault.Opener` or "the vault's validator" in these files are updated.

### C1.4 Tests

| File | What happens |
|---|---|
| `opener_cache_test.go`, `golden_opener_test.go` | `git mv` to `credentials/`, package `credentials`. Rig changes of §9 (T-305): `dataKey` → `DataKey` returning `vault.DataKeyRow{Version, KEKVersion, Wrapped}` (the fake's map holds `vault.DataKeyRow`); `newOpener(opts, src)` → `newOpener(opts, src, src)`; qualifier `vault.` on `GenerateLocalKey`, `NewLocalProvider`, `LocalProvider`, `DataAAD`, `NewDataKey`, `ErrUnavailable`, `ErrUndecryptable`, `KeyProvider`; `maxDataKeyEntries` → `vault.MaxDataKeys`. The one assertion block of §9. The comment at the top that quotes the seam is updated |
| `opener_flight_test.go` | `git mv` to `internal/vault/unsealer_flight_test.go`, package `vault`, `TestUnsealerDataKeyFlight`. The world: the T-1375 fake source wrapped by the gate, the counting provider, one tenant with a wrapped data key and one sealed value; `u` an `Unsealer`; `flightRefs` reads `u.fmu` and `u.dekFlights`; `openAsync` calls `u.Unseal(ctx, tid, cuid, 1, sealed)`. Subtests and assertions unchanged |
| `opener_db_test.go` | `git mv` to `credentials/`, package `credentials_test`; qualifiers. Copy from `helpers_db_test.go` what it uses (`ctx`, `vworld`, `newVWorld`, `newVWorldOn`, `createCredential`, `setState`, `opener`, `newLogger`, `principalFor`, `open`) into `credentials/helpers_db_test.go` |
| `validate_test.go` | `git mv` to `credentials/`, package `credentials_test`; qualifiers |
| `helpers_db_test.go`, `print_test.go`, `rewrap_db_test.go`, `sealer_db_test.go`, `transit_db_test.go`, `two_instances_db_test.go` | stay; qualifier `credentials.` on the opener's names; import added |
| new `credentials/invalidation_test.go` | T-1376. Prove it bites: swap the two calls in `Invalidate` and in `flush`, see it fail, swap back |
| `test/repo/imports_test.go` | the subtest of T-R35 as §9 |
| `test/repo/api_test.go`, "what the vault imports" | remove `authz` from the allowed set |
| `docs/architecture/security-model.md` | `vault.TestOpenerCache` → `credentials.TestOpenerCache` (the test of the document's test names requires it) |

### C1.5 The map and the ratchet

`docs/architecture/ownership.yaml`: add `internal/modules/llmgateway/credentials` to
`packages.llm-gateway` (after `internal/limits`: the list stays sorted); remove the `mixed` entry of
`internal/vault`; add the exception of §5.2 with `from: internal/admin` (C2 rewrites it). In
`test/repo/boundary_test.go`, T-R129: add `{"internal/admin", "internal/modules/llmgateway/credentials", "14.3"}`
to `exceptions`, remove `{"internal/vault", "14.2"}` from `mixed`, and change the comment to "of sprint 14.1,
as changed by decision D-9 of sprint 14.2".

**Verification:**

```sh
go build ./... && go vet ./...
go test -race -count=1 ./internal/vault/... ./internal/modules/llmgateway/credentials/ ./internal/resolver/ ./internal/admin/ ./cmd/pandokos/
go test -count=1 ./test/repo/ ./test/ownership/        # red only: T-R132, T-R133, T-R134, T-R135, T-R136
git diff HEAD~1 --stat -- internal/vault/envelope.go internal/vault/named.go internal/vault/sealer.go internal/vault/local.go internal/vault/transit.go internal/vault/transit_auth.go internal/vault/transit_client.go internal/vault/rewrap.go internal/vault/activate.go internal/vault/check.go   # empty
grep -rn 'crypto/aes\|crypto/cipher\|crypto/hkdf' internal/modules/      # empty
git diff HEAD~1 -- test/fixtures/vault                                    # empty
make test                                                                 # with the database: all green but the five repository tests
```

Then `make test-upgrade` if `local/previous/pandokos` exists (else in F). Report the diff of
`opener_cache_test.go` (`git diff -M HEAD~1 -- '*opener_cache_test.go'`) in the part's report: the reviewer
reads it whole.

## Part C2 — Move the kernel (commit: `refactor: move the kernel packages to internal/kernel`)

Save this script outside the repository (for example in `$TMPDIR/move.sh`); it serves C2 and C3.

```sh
#!/bin/sh
# usage: move.sh kernel|module      run at the repository root, on a clean working tree
set -eu
K='account admin adminapi audit auditchain authn authz declare egress idem jwks lifecycle oidc outbox password secret session store tenant tenantexport tenantmove vault'
M='catalog family gateway ledger limits pricing reports resolver usage'
files() {
  git ls-files -z -- . ':!planning' ':!docs/history' ':!docs/releases' ':!docs/adr' \
    ':!docs/architecture/threat-model-review-*.md' ':!docs/operations/restore-drill-*.md' \
    ':!test/upgrade/PREVIOUS' ':!.github/workflows/release*.yml' ':!go.sum' ':!test/repo/move_test.go'
}
rewrite() { files | xargs -0 perl -pi -e "$1"; }
case "$1" in
kernel)
  mkdir -p internal/kernel/internal
  for p in $K; do git mv "internal/$p" "internal/kernel/$p"; done
  git mv internal/certbundle internal/kernel/internal/certbundle
  alt=$(echo $K | tr ' ' '|')
  rewrite "s{\\binternal/($alt)(?![A-Za-z0-9_-])}{internal/kernel/\$1}g; s{\\binternal/certbundle(?![A-Za-z0-9_-])}{internal/kernel/internal/certbundle}g" ;;
module)
  mkdir -p internal/modules/llmgateway
  for p in $M; do git mv "internal/$p" "internal/modules/llmgateway/$p"; done
  git mv internal/valkey/limitsadapter internal/modules/llmgateway/limitsadapter
  alt=$(echo $M | tr ' ' '|')
  rewrite "s{\\binternal/($alt)(?![A-Za-z0-9_-])}{internal/modules/llmgateway/\$1}g; s{\\binternal/valkey/limitsadapter(?![A-Za-z0-9_-])}{internal/modules/llmgateway/limitsadapter}g" ;;
esac
gofmt -l cmd internal test examples | xargs -r gofmt -w
```

It is idempotent in its text part (`internal/kernel/store` does not contain `internal/store`); the `git mv`
part runs once. The substitution reaches import paths, path literals, linter globs and packages, the
Makefile, the workflows `ci.yml` and `scheduled.yml`, `sqlc.yaml`, `.gitattributes`, `.gitleaks.toml` and the
living documents. `gofmt` puts the import blocks back in order.

Steps:

1. `git status` clean. `sh move.sh kernel`. `go build ./... && go vet ./...` must pass at once (verified on a
   copy, §12). Commit this as the first commit of C2 if two are made:
   `refactor: move the kernel packages to internal/kernel (script)`.
2. Hand edits, the three kinds the substitution does not reach. Find them with:

   ```sh
   grep -rnE '"internal", *"|"\./internal/"|/internal/" *[+)]|"internal/" *\+' --include=*.go cmd internal test   # names built from parts
   grep -rnE '"(\.\./)+|"\.\.", *"' --include=*.go internal/kernel                                               # relative paths out of a moved directory
   git grep -nE 'internal/(account|admin|adminapi|audit|auditchain|authn|authz|certbundle|declare|egress|idem|jwks|lifecycle|oidc|outbox|password|secret|session|store|tenant|tenantexport|tenantmove|vault)([^A-Za-z0-9_-]|$)' -- . ':!planning' ':!docs/history' ':!docs/releases' ':!docs/adr' | grep -v 'internal/kernel/'
   ```

   Known at the design commit (the list is a start, the greps are the rule):

   | File | Edit |
   |---|---|
   | `test/ownership/ownership.go` (`MigrationTables`), `test/ownership/ownership_test.go` | `"internal", "store", "migrations", "sql"` → `"internal", "kernel", "store", "migrations", "sql"` |
   | `test/repo/lifecycle_test.go` (T-R78), `test/repo/rolling_rule_test.go` (this tree's migrations and `upgrade_…_db_test.go`), `test/upgrade/schema_test.go`, `compat_test.go`, `next_test.go` (`local/<dir>/src`), `test/container/container_test.go`, `test/apitest/matrix.go` (`authz/testdata`), `internal/kernel/store/store_db_test.go`, `store/migrate/*_db_test.go`, `internal/kernel/admin/update_bodies_db_test.go` | the same insertion of `"kernel"` |
   | `test/repo/rolling_rule_test.go`, the line that reads `local/previous/src/internal/store/migrations/sql` | **not changed**: the previous release has the flat tree |
   | `internal/apigen/apigen_test.go` (`../adminapi/…`), `internal/permdoc/permdoc_test.go` (`../authz/testdata/…`) | `../kernel/adminapi/…`, `../kernel/authz/…` |
   | Tests of moved packages that leave their directory: `admin` (`prices_db_test.go`, `closed_tenant_db_test.go`, `time_zone_db_test.go` and others to `../../test/…`, `../../docs/…`), `authz/people_test.go`, `tenantmove/manifest_test.go` | one more `../` |
   | `test/repo/api_test.go` (`internalDeps`, the `rules` map of T-R13/T-R20, "what the vault imports"), `test/repo/people_test.go` (T-R54), `test/repo/split_roles_test.go` (T-R116), `test/repo/telemetry_test.go`, `test/repo/usage_test.go`, `test/repo/transit_test.go` | kernel names become `kernel/<name>` relative to the `mod` prefix; the module names are done in C3. Keep `mod` as `…/internal/` |
   | `docs/architecture/ownership.yaml` | sort `packages.kernel` again (`internal/kernel/internal/certbundle` after `internal/kernel/idem`) |
   | `cmd/pandokos`, the Makefile | nothing by hand expected; read the diff of the Makefile |

3. `go test -count=1 ./test/repo/ ./test/ownership/`: red only T-R132, T-R133, T-R134, T-R136 and the tests
   that name module packages by a built name (they turn green in C3). T-R135 is green.
4. `make generate-check` (the generators write to `internal/kernel/adminapi`, `internal/kernel/store/queries`,
   `internal/kernel/tenantexport`); `git diff --stat` after it is empty.
5. `make test` with the database: everything green but the repository tests named in step 3.

**Verification:** steps 1 to 5; `git diff -M --diff-filter=R --name-status HEAD~1 -- '*.sql' '*.sum' '*.json' '*.golden' | awk '$1 != "R100"'`
prints nothing (non-Go files are pure renames); `ls internal` shows no kernel directory at the top.

## Part C3 — Move the module (commit: `refactor: move the gateway packages to internal/modules/llmgateway`)

1. `git status` clean. `sh move.sh module`. `go build ./... && go vet ./...`.
2. Hand edits, same three greps with the module's names
   (`catalog|family|gateway|ledger|limits|pricing|reports|resolver|usage|valkey/limitsadapter`) and
   `internal/modules`:

   | File | Edit |
   |---|---|
   | `test/familycodes/familycodes.go`, `test/repo/replicas_test.go` (the Lua scripts, `store.go`, `property_test.go` of the limits), `test/repo/catalogue_test.go` (T-R23: `"./internal/"+pkg`, the `Join`) | `"internal", "modules", "llmgateway", …`; `pricing` → `modules/llmgateway/pricing` |
   | Tests of moved packages that leave their directory: `catalog` (`import_db_test.go`, `two_instances_db_test.go`, `cache_db_test.go`: `../../test/fixtures/…`), `pricing/genaiprices` (`../../../test/fixtures/…`, `../../store/migrations/sql/…` → `../../../../kernel/store/migrations/sql/…`), `reports/rollup_test.go` (`../store/queries/sql/…` → `../../../kernel/store/queries/sql/…`), `usage/record_test.go`, `limits/zones_test.go`, `credentials` | two more `../` (a module package is two levels deeper), and `kernel/` where the target moved in C2 |
   | The repository tests by built name of C2's table | module names become `modules/llmgateway/<name>` |
   | `docs/architecture/ownership.yaml` | sort `packages.llm-gateway` again (`…/limitsadapter` after `…/limits`); the `shell` list loses nothing (`internal/valkey` stays) |
   | `test/repo/boundary_test.go`, T-R129 | already rewritten by the script; read it: four exceptions, seven mixed, new paths |

3. Each repository test edited in C2 or C3 that builds package names must still say "the test would prove
   nothing" when its subject has no import: do not delete such a check; where a test has none, F3 probes it.
4. `go test -count=1 ./test/repo/ ./test/ownership/`: red only T-R134 and T-R136.
5. `make generate-check`; `make test`.

**Verification:** steps 1 to 5; the same `R100` check as C2 with `'*.lua'` added;
`ls internal` prints `apigen buildinfo cli config health kernel modules permdoc requestid server telemetry valkey`;
`ls internal/modules/llmgateway` prints the eleven directories
`catalog credentials family gateway ledger limits limitsadapter pricing reports resolver usage`;
`go list ./internal/kernel/... | wc -l` prints 28 and `go list ./internal/modules/... | wc -l` prints 15.

## Part C4 — The linter and the tests that guard it (commit: `build(lint): the boundary rules on the moved tree; the rules of credentials`)

In `.golangci.yml`, by hand, the points of §5.8:

1. `kernel-never-imports-a-module`, `files`: add `- "!**/internal/kernel/admin/**" # the four known exceptions of ADR 0088, until 14.3`.
2. `encryption-only-in-vault`: `files` is `$all` and `"!**/internal/kernel/vault/**"` (the script did it:
   check); the three `desc` say `internal/kernel/vault` (the script did it: check).
3. New rule, after `vault-is-below-the-planes`:

   ```yaml
        credentials-is-below-the-planes:
          list-mode: lax
          files:
            - "**/internal/modules/llmgateway/credentials/**"
          deny:
            - pkg: github.com/pandokos/pandokos/internal/kernel/admin
              desc: the provider credentials are used by the planes and do not know them
            - pkg: github.com/pandokos/pandokos/internal/kernel/adminapi
              desc: the provider credentials are used by the planes and do not know them
            - pkg: github.com/pandokos/pandokos/internal/modules/llmgateway/gateway
              desc: the provider credentials are used by the planes and do not know them
            - pkg: github.com/pandokos/pandokos/internal/server
              desc: the provider credentials do not know the server
            - pkg: github.com/pandokos/pandokos/internal/cli
              desc: the provider credentials do not know the CLI
            - pkg: github.com/pandokos/pandokos/internal/config
              desc: the provider credentials receive plain values
   ```

4. `gateway-takes-plain-values`: after the entry of `internal/kernel/vault`, add
   `internal/modules/llmgateway/credentials` with the desc "the gateway sees credentials through
   gateway.Credentials". `catalog-is-below-the-planes`: after the entry of `internal/kernel/vault`, add
   `internal/modules/llmgateway/credentials` with the desc "the catalogue holds no secret".
5. Read every other rule once in the diff against `origin/main`: each `files` glob and each `pkg` names the
   same package as before, on its new path. Rules whose `desc` names a package in prose ("confined to
   internal/password") were rewritten by the script; check they still read as sentences.

Then the repository tests: T-R134 green; T-R130 green with the exclusion; T-R21, T-R78, T-R88 read
`internal/kernel/vault/` (script) — check their messages too.

**Verification:** `go test -count=1 ./test/repo/` red only T-R136; `make lint` clean (see "Environment");
if the linter cannot be built locally, say so and leave F4 to the pull request.

## Part D — Build, generators, CI files, container (commit: `build: the paths of the moved packages in the Makefile and the workflows`, only if step 1 finds something the script missed)

1. Read the diff against `origin/main` of `Makefile`, `.github/workflows/ci.yml`,
   `.github/workflows/scheduled.yml`, `sqlc.yaml`, `.gitattributes`, `.gitleaks.toml`. Expected, all written
   by the script: the limits package on its own is `./internal/modules/llmgateway/limits/` and
   `github.com/pandokos/pandokos/internal/modules/llmgateway/limits` (Makefile `test`; `ci.yml` jobs `test`,
   `limits` and the third leg; `scheduled.yml` three places); `GENERATED`, `generate`, `next-binary`
   (`$$dir/src/internal/kernel/store/migrations/sql`), `migrations-sum`, every line of `fuzz` and `bench`;
   `sqlc.yaml` `schema`, `queries`, `out`; the snapshot line of `.gitattributes`; the two entries of
   `.gitleaks.toml`. `previous-binary` is unchanged (it builds the previous release's tree).
2. `git diff origin/main -- .github/workflows/release.yml test/upgrade/PREVIOUS Dockerfile go.mod go.sum` is
   empty. `grep -n 'internal/' .github/workflows/release*.yml` prints nothing; if it prints a moved path,
   report it as an open point and change nothing.
3. `make generate-check`. `make migrations-sum && git diff --stat` empty (the checksum file is unchanged).
   `make secrets`.
4. `make fuzz FUZZTIME=1s` runs every target (a stale path fails at once). `make bench` starts each benchmark
   (interrupt after the first result of each if it is long).
5. `make build`; `bin/pandokos version` prints the version and commit (the `-X …/internal/buildinfo` flags:
   `buildinfo` did not move). `make image`; `make test-container`; `make test-compose` if Docker is available.
6. `make next-binary && make next-binary NEXT=incompatible` (they copy `internal/` and add a probe migration
   on the new path); `make previous-binary`; `make test-upgrade`.
7. Search what no test reads: `git grep -nE 'internal/[a-z]+' -- deploy docs/operations docs/reference README.md SECURITY.md examples | grep -vE 'internal/(kernel|modules|apigen|buildinfo|cli|config|health|permdoc|requestid|server|telemetry|valkey)\b'`
   prints nothing.

**Verification:** steps 2 to 7 as written; T-R133 green.

## Part E — Documentation and decision records (commit: `docs: sprint 14.2 the move: the kernel and the gateway in their directories, vault split; ADR 0088 amended`)

### E1. Decision records

**ADR 0088**, amended in place (the status line stays; the header sentence becomes "… sprints 14.1 and 14.2.
To be amended by sprint 14.3."):

- Decision 3: "After sprint 14.2" becomes "Since sprint 14.2"; the column "Directory after 14.2" becomes
  "Directory". Add: "A package kept its name; only its prefix changed. Older records name the flat paths:"
  and the table

  | Before 14.2 | Since 14.2 |
  |---|---|
  | `internal/<kernel package>` | `internal/kernel/<package>` |
  | `internal/certbundle` | `internal/kernel/internal/certbundle` |
  | `internal/<gateway package>` | `internal/modules/llmgateway/<package>` |
  | `internal/valkey/limitsadapter` | `internal/modules/llmgateway/limitsadapter` |
  | `internal/vault` (the opener, the validator) | `internal/modules/llmgateway/credentials` |
  | `internal/vault` (everything else) | `internal/kernel/vault` |

- Decision 4: the map keeps exact paths; "a test keeps the tree and the owners equal: a package is under
  `internal/kernel/` exactly when the kernel owns it, under `internal/modules/<package>/` exactly when that
  module does."
- Decision 5: "that match no file until sprint 14.2" becomes "that match the moved tree since sprint 14.2;
  the kernel rule excludes `internal/kernel/admin` while its exceptions last". Add: "**Marked internal.** A
  kernel package is marked when nothing outside the kernel needs it. The compiler lets only code under
  `internal/kernel/` import it, which excludes the composition root, the shell and the test helpers; so
  today one package is marked, `internal/kernel/internal/certbundle`, and the packages the composition root
  constructs (key providers, migrator, handlers) are marked in sprint 14.3, when it calls a kernel
  constructor instead."
- New decision 7: "**Keys in the kernel, credentials in the module (P-8; KRN-08).** `internal/kernel/vault`
  holds the key-encryption key providers and versions, the wrapped data keys, the envelope, the self-test,
  and the sealed-value library: `Sealer` seals a value under the data key of a tenant, `Unsealer` opens one
  and keeps the data keys in a bounded cache. It is the only package that imports `crypto/aes`,
  `crypto/cipher` and `crypto/hkdf` (ADR 0033; the linter rule moved with it). The provider credentials —
  the table `provider_credential`, the choice and the cache of the credential of a call, the validator
  against the provider — are `internal/modules/llmgateway/credentials`, which receives secrets and never a
  key. Formats, labels and associated data did not change; a fixture sealed by v0.4 opens (sprint 14.2,
  T-1373, T-1374). Key domains are sprint 14.3."
- Consequences: "Three exceptions … and eight mixed packages" becomes "Four exceptions, all of
  `internal/kernel/admin` (towards `catalog`, `limits`, `pricing` and, since the split of `vault`,
  `credentials`: the credential handlers call the validator) and seven mixed packages (`admin`, `authz`,
  `declare`, `outbox/schema`, `store/queries`, `tenantexport`, `tenantmove`) are the remaining work of
  sprint 14.3. The fourth exception was a dependency inside the mixed package `vault`; it is the one
  addition the list has had, taken by decision in sprint 14.2."
- Alternatives considered, add: "**Path rules in the map instead of exact paths.** A second form to parse
  and test; the mixed entries and the exceptions need exact paths anyway." and "**A validator interface
  declared in `admin`**, to avoid the fourth exception: code written for one sprint, deleted by the split of
  `admin`." and "**The whole opener in the kernel**, or **in the module with the data keys**: the first puts
  the gateway's choice of credential in the kernel, the second puts keys in a module."
- History: `- <date of the commit>: amended by sprint 14.2: the move, the package marked internal, the split
  of vault (decision 7), the fourth known exception.`

`docs/adr/README.md`: the row of 0088 does not change.

**ADR 0008** and **ADR 0033**, one history line each: `- <date>: sprint 14.2 moves the package: the key
machinery, the envelope and the sealed-value library are internal/kernel/vault, still the only package that
uses the encryption libraries; the opener's choice and cache of provider credentials and the validator are
internal/modules/llmgateway/credentials (ADR 0088, decision 7). No format changes.` (with the link to 0088).

### E2. `docs/architecture/overview.md`, §11

Replace the `internal/` part of the layout block by:

```
cmd/pandokos/            entry point and subcommands; the composition root
internal/
  kernel/                the security kernel (ADR 0088)
    tenant/  account/  session/  password/  oidc/      tenants; local accounts, sessions, passwords, interactive sign-in
    authn/  authz/  jwks/                               key format, token validation, authenticator; permissions, roles, decision; issuer keys
    vault/                                              key providers and versions, envelope encryption, sealer and unsealer
    audit/  auditchain/  outbox/  idem/                 the audit log and its chain; events and destinations; idempotency keys
    egress/  secret/                                    outbound connections and their address checks; a string type that cannot be printed
    lifecycle/  tenantexport/  tenantmove/  declare/    deletion, export and move of a tenant's data; declarative export and apply
    admin/  adminapi/                                   administration API handlers; generated types, router and client
    store/                                              database access: pools per role, tenant transactions, migrator, migrations, queries
    internal/certbundle/                                marked internal: usable by the kernel only
  modules/
    llmgateway/          the module llm-gateway
      gateway/  resolver/                               request pipeline of the data plane; its catalogue, credential and audit adapters
      family/                                           one package per API family: openai, anthropic
      catalog/  pricing/                                providers, endpoints, models, price importer; exact decimals and price versions
      credentials/                                      provider credentials: the opener with its cache, the validator
      limits/  limitsadapter/                           rules, their cache, counters in memory or in the shared store; the adapter to it
      usage/  ledger/  reports/                         the usage record; its writer; rollups and reports
  server/  config/  cli/  telemetry/  health/           the runtime shell: listeners and wiring, settings, CLI, traces, metrics and logs
  requestid/  buildinfo/  valkey/  apigen/  permdoc/    request ID; version set at link time; counter store client; the generators
```

(Check each directory against `ls`: T-R136 does. Keep the lines below `internal/` of the old block —
`api/openapi/` to `docs/operations/` — and change `internal/store/queries/sql` in the `sqlc.yaml` line.)

In the paragraph "Kernel, modules and runtime shell": replace "Today the packages still sit in the flat tree
above; sprint 14.2 moves the kernel to `internal/kernel/` and the gateway to `internal/modules/llmgateway/`."
by "The kernel is `internal/kernel/`, the gateway `internal/modules/llmgateway/`, the shell the rest of
`internal/` and `cmd/pandokos`; a kernel package under `internal/kernel/internal/` is for the kernel only."
and "The imports that break it today" by "The four imports that still break it, all of the administration
handlers,".

### E3. Other living documents

- `CONTRIBUTING.md`: the sentence of sprint 14.1 on owners gains "A kernel package lives under
  `internal/kernel/`, a gateway package under `internal/modules/llmgateway/`; the place and the owner must
  agree." The script already rewrote the paths of the generated files.
- `docs/architecture/security-model.md`, `data-model.md`, `docs/operations/*.md`, `docs/reference/*.md`: read
  the script's diff of each (about 180 lines in all); fix a sentence the substitution made awkward; in the
  security model, a control that says "the vault" and cites the opener's cache or the validator cites
  `internal/modules/llmgateway/credentials/…`.
- `docs/operations/vault.md`: no change of content (the operator sees no difference); do not add one.
- `docs/releases/v0.5.0-draft.md`: under "Upgrade notes", one line: "The kernel boundary (epic 14) needs no
  action: the source tree is divided into `internal/kernel/` and `internal/modules/llmgateway/`, and no API,
  configuration key, Helm value, stored data or migration changes (ADR 0088)." This is the one edit under
  `docs/releases/`, and only in the draft; if a repository test of the release pages objects to the line,
  leave the draft as it is and report it.

### E4. Planning files

- `planning/roadmap.md`: nothing (the row of 14.2 already says "fewer mixed packages").
- The front matter of this sprint and the epic's status are changed by the orchestrator.
- §12 of sprint.md: the orchestrator appends "Maintainer decisions on the open points" as in 14.1.

**Verification:** `go test -count=1 ./test/repo/` all green (T-R136, T-R131, the documentation tests);
`git diff origin/main --stat -- docs/adr` lists 0088, 0008, 0033 (and the index if changed) only.

## Part F — Verification (no commit unless something is found)

Done by an agent that wrote none of the parts.

1. **The whole suite.** `make check`; `go test -count=1 ./test/isolation/`; `make test-transit` if the key
   service is available; `make test-container`; the SDK suite is in `make check`.
2. **Renames are renames, and the script is the diff.**
   - `git diff -M --diff-filter=R --name-status origin/main...HEAD -- '*.sql' '*.sum' '*.lua' '*.json' '*.golden' '*.pem' | awk '$1 != "R100"'`
     prints nothing but the two generated JSON schemas if their content names a path (it should not).
   - `git diff origin/main...HEAD --stat -- api deploy go.mod go.sum Dockerfile .github/workflows/release.yml test/upgrade/PREVIOUS docs/history`
     is empty; under `docs/releases` only the draft changed.
   - Reproduce C2: check out the commit before C2 in a scratch worktree, run `move.sh kernel`, and compare
     with the script commit of C2 (`git diff <C2-script-commit> --stat` empty). The same for C3. If C2 and C3
     were single commits, the difference is exactly the hand edits of their tables: read it.
   - The frozen files: `git diff -M origin/main...HEAD -- internal/kernel/vault/envelope.go internal/kernel/vault/named.go internal/kernel/vault/sealer.go internal/kernel/vault/local.go`
     shows import lines only.
   - No string of the product changed: `git diff -M origin/main...HEAD -- cmd internal ':!*_test.go' | grep -E '^[+-]' | grep -vE '^(\+\+\+|---)' | grep '"' | grep -v 'github.com/pandokos/pandokos/'`
     shows only lines of `unsealer.go`, `credentials/opener.go`, `credentials/doc.go` and path literals of
     generators; read them: the only new texts are the three constructor errors of the unsealer.
3. **The tests by name still bite.** One probe each, added, run, removed:
   - a file in `internal/kernel/egress` importing `internal/modules/llmgateway/family/sse` → T-R128 fails
     ("kernel imports a module");
   - a file in `internal/modules/llmgateway/usage` importing `internal/kernel/internal/certbundle` → the
     build fails ("use of internal package … not allowed"), and T-R132 names it if parsed;
   - a file in `internal/modules/llmgateway/credentials` importing `crypto/aes` → T-R21 and T-R135 fail;
     one calling `p.Unwrap(ctx, "v", nil, nil)` on a `vault.KeyProvider` → T-R78, T-R88 and T-R135 fail;
   - a file in `internal/kernel/admin` naming `credentials.NewOpener` → the subtest of T-R35 fails;
   - a file in `internal/modules/llmgateway/gateway` importing `internal/kernel/admin` → T-R13 fails; one in
     `internal/modules/llmgateway/pricing` importing `os` → T-R23 fails; one in
     `internal/modules/llmgateway/gateway` importing `internal/kernel/password` → T-R54 fails; an import of
     `internal/kernel/admin` added to `cmd/pandokos/serve_gateway.go` → T-R116 fails; for
     `TestMetricsImports` and `TestTelemetryImports`, the import each forbids (read the test);
   - a directory `internal/store` with one Go file → T-R126, T-R132 and T-R133 fail;
   - the exclusion line removed from the kernel rule → T-R130 fails; a `files` glob of any rule changed to
     a directory that does not exist → T-R134 fails;
   - one hexadecimal digit of the fixture changed → T-1373 and T-1374 fail.
4. **The linter bites on the real tree.** `make lint` clean. Then, added and removed: in
   `internal/kernel/audit` an import of `internal/modules/llmgateway/usage` → one finding of
   `kernel-never-imports-a-module`; in `internal/modules/llmgateway/credentials` an import of `crypto/cipher`
   → `encryption-only-in-vault`, and of `internal/config` → `credentials-is-below-the-planes`; in
   `internal/modules/llmgateway/gateway` an import of `…/credentials` → `gateway-takes-plain-values`.
   `internal/kernel/admin` importing `…/credentials` gives no finding (the exclusion).
5. **Concurrency.** `go test -race -count=20 -run 'TestUnsealer|TestUnsealerDataKeyFlight' ./internal/kernel/vault/`
   and `go test -race -count=20 -run 'TestOpenerCache|TestInvalidation' ./internal/modules/llmgateway/credentials/`.
6. **The upgrade from v0.4.0.** `make previous-binary next-binary && make next-binary NEXT=incompatible &&
   make test-upgrade`: T-1130 to T-1133 pass — the credentials written by the v0.4.0 binary open on this
   tree, and those written by this tree open on v0.4.0 after the way back.
7. **Counts.** `go list ./internal/... ./cmd/... | wc -l` is 54; the map: 28, 15, 11 packages, 59 tables,
   7 mixed, 4 exceptions.
8. The pull request's checks are green, the jobs `limits`, `transit`, `upgrade`, `drill`, `kind`, `chart`, `secrets` and
   `image` included; `scheduled.yml` cannot be run from a pull request: its three edited lines are read
   against `ci.yml`.
9. The open points of §12 are decided.

## What the implementer does not do

- Does not rename a package, a type, a function or a file beyond §5.5, §5.6 and the tables of C1.
- Does not change an error text, a log line, a metric, a configuration key, a migration, the OpenAPI
  document, a Helm value or a Compose file.
- Does not edit `envelope.go`, `named.go`, the providers or the transit client beyond their import lines.
- Does not add key domains, a kernel constructor, the package `llmgateway`, or a second package marked
  internal (14.3).
- Does not rewrite older ADRs, dated reviews and drills, released pages or `docs/history/`.
- Does not touch `.github/workflows/release*.yml` or `test/upgrade/PREVIOUS`.
- Does not add `//nolint`, a linter exclusion or a map exception beyond those written here.
- Does not commit the script, a probe, or anything under `local/`.
