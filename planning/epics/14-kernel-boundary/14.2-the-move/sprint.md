---
id: SPRINT-14.2
title: The move
epic: EPIC-14
release: v0.5
status: in-progress
design: draft 2026-12-11
---

# Sprint 14.2 — The move

- Epic: [14 — Kernel boundary](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Previous sprint: [14.1 — Inventory and rule](../14.1-inventory-and-rule/sprint.md)
- Scope: the epic file, section 14.2; the accepted
  [kernel and modules proposal](../../../proposals/kernel-and-modules-high-level-design.md), sections 5.3, 5.4,
  7.1, 11.2 and the answer P-8; sprint 14.1, §11 ("14.2 The move") and the maintainer's decisions O-1 and O-5
  of its §12. Section numbers written "§5.3 of the proposal" refer to the proposal; "§5" alone refers to this
  document; "14.1 §5.5" refers to the design of sprint 14.1.
- Risk class: **high** (the package that holds the keys and the encryption is split; almost every Go file of
  the product is renamed)
- Decisions implemented: [ADR 0088](../../../../docs/adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md)
  (the three areas, the import rule, the map), [ADR 0008](../../../../docs/adr/0008-vault-envelope-encryption.md)
  and [ADR 0033](../../../../docs/adr/0033-vault-formats-and-key-identifiers.md) (the envelope, the formats and
  the one package that uses the encryption libraries), and the proposal's K-3, K-4 and P-8.
- Decision records changed by this sprint: **ADR 0088 amended** (the move, the package marked internal, the
  split of `vault`, the fourth known exception, the table of old and new paths); a history line on ADR 0008 and
  on ADR 0033. Text in [plan.md](plan.md), part E1.

The implementer follows [plan.md](plan.md); a gap in either document is raised as a question, not filled
silently ([planning/README.md](../../../README.md)). The design was written at commit
`4074aa7b5696d1812f99e9e6b56e3ac05ce3e6c5` (2026-12-11, `origin/main` after sprint 14.1); what was verified
by command, and what was not, is §12.

| Given by the epic and by 14.1 §11 | Designed in |
|---|---|
| Packages moved to `internal/kernel/…` and `internal/modules/llmgateway/…`; the Go tooling rewrites the imports | §5.1, §5.2, D-1, D-3, D-11, plan C2 and C3 |
| `vault` split: key machinery and a sealed-value library with its bounded cache in the kernel; provider credentials (table, validator) in `llm-gateway` | §5.4 to §5.7, D-5 to D-9 |
| The rule that one package uses the encryption libraries moves with the key machinery (P-8) | §5.8, D-13, T-R135 |
| `resolver` and `valkey/limitsadapter` moved into `llm-gateway` | §5.1, D-3 |
| No behaviour change; the stored format does not change; the upgrade from v0.4 passes | §5.9, §6, D-8, D-10, T-1373, T-1374 |
| The depguard rules bite, with the exclusion of `admin` | §5.8, T-R130, T-R134 |
| The kernel packages marked internal (O-5 of 14.1) | §5.3, D-2, O-2 |
| The map: new paths, `vault` leaves `mixed`; path rules or exact paths (D-4 of 14.1) | §5.2, D-4, T-R132 |
| The layout of the overview rewritten | plan E2, T-R136 |

## 1. Outcome

The source tree shows the boundary that sprint 14.1 wrote down. The 28 kernel packages live under
`internal/kernel/`, the packages of the gateway under `internal/modules/llmgateway/`, and the runtime shell
stays where it was. A reader no longer needs the map to know the owner of a file, and the linter rules written
in 14.1 for these two directories now match real files.

The package `vault` is two packages. The kernel's `vault` holds the keys and everything that encrypts: the
key-encryption key providers and their versions, the wrapped data keys, the envelope, the self-test, the
sealer, and a new **unsealer** that opens a sealed value and keeps the data keys in a bounded cache. The
gateway's new package `credentials` holds what is specific to model providers: reading the table
`provider_credential`, choosing the credential of a call, caching it, and presenting a credential to its
provider. `credentials` never sees a key: it hands the sealed bytes to the kernel and receives the secret.

Nothing an installation sees changes: no API, configuration key, Helm value, metric, log line, stored byte or
migration. A credential sealed by v0.4 opens with the same bytes of associated data and the same derived
keys; a fixture written by the v0.4 code before anything moves proves it across every step.

## 2. Scope

### In scope

| Item | Where |
|---|---|
| A fixture of values sealed by the v0.4 code with a synthetic key, and two tests that open them | §5.9, D-10, plan A1 |
| The split of `internal/vault` into the kernel's `vault` and the module's `credentials` | §5.4 to §5.7, plan C1 |
| The move of 28 kernel packages and 14 gateway packages, with every import, path literal, linter glob, Makefile and workflow path | §5.1, plan C2, C3 |
| One kernel package marked internal: `certbundle` | §5.3, D-2 |
| The map: new paths, one more `llm-gateway` package, `vault` out of `mixed`, one more exception | §5.2, D-9 |
| The linter: the paths of every rule, the exclusion of `admin` in the kernel rule, the rules of `credentials` | §5.8, plan C4 |
| Repository tests of the moved tree; the repository tests of earlier sprints that name packages | §9 |
| ADR 0088 amended; history on ADR 0008 and 0033; the overview's layout; CONTRIBUTING; the security model's paths | plan E |

### Not in scope

| Item | Where it goes |
|---|---|
| Key domains, encrypt, decrypt and keyed fingerprint per domain (K-8, K-9): the unsealer and the sealer keep today's one set of labels | 14.3 |
| Splitting `admin`, `authz`, `declare`, `outbox/schema`, `store/queries`, `tenantexport`, `tenantmove`; removing any of the exceptions | 14.3 |
| The module interface, a Go package `llmgateway` at the root of the module's directory, a kernel constructor for the composition root | 14.3 |
| Marking internal the kernel packages that the composition root or the test helpers construct today (key providers, migrator) | 14.3 (O-2) |
| Regrouping the kernel packages (an `identity/` directory and the like), renaming any package, type or function other than those of §5.5 | not planned |
| Migrations per owner; moving a migration to another file; any change to `migrations.sum` | 14.3 (K-5) |
| `.github/workflows/release*.yml`, `test/upgrade/PREVIOUS`, released pages under `docs/releases/`, `docs/history/` | never in this sprint |

## 3. Requirements claimed

The meaning is quoted from [docs/requirements](../../../../docs/requirements/README.md), §5.17.

| ID | Meaning | Delivered here | Extent |
|---|---|---|---|
| KRN-01 | "The code is divided into a kernel, modules and a runtime shell. The kernel holds what every module needs: tenancy at three levels, identity and authentication, authorization, keys and encryption, the audit log, events, the egress guard and the export, deletion and move of a tenant's data. Each module is one product (`llm-gateway`, `credential-broker`, `pseudonymization`) and reimplements none of these. Kernel and modules are compiled into one binary with one database; nothing is loaded at run time" | The physical division: every kernel package under `internal/kernel/`, every `llm-gateway` package under `internal/modules/llmgateway/` (T-R132) | full for the tree; the mixed packages are 14.3 |
| KRN-03 | "A module imports the kernel's public packages and its own, never another module and never a kernel package marked internal; the kernel never imports a module. A repository test and the linter check the rule on every build; the violations found when the rule is introduced are listed as known exceptions, and none is left at the end of R5" | The moved tree under the linter (T-R130, T-R134, plan F4); the first package marked internal, refused by the compiler (T-R132, plan F4); four known exceptions, all of `admin` (T-R128, T-R129) | **with known exceptions** (4) |
| KRN-08 | "The kernel holds the keys and modules hold their data. A module asks the kernel to encrypt, decrypt or compute a keyed fingerprint in one of its key domains, and never receives a key (mode A only); the kernel offers a sealed-value library with a bounded cache for the secrets modules keep in their own tables. Only the kernel uses the encryption libraries" | The library: `vault.Sealer` and `vault.Unsealer` with its bounded cache of data keys; `credentials` keeps its table and receives no key (T-1375, T-R135); the encryption libraries in `internal/kernel/vault` only (T-R21 on the new path) | partial: the library and "only the kernel"; key domains and the fingerprint per domain are 14.3 |
| KRN-10 | "The boundary changes nothing that installations see: no API, configuration key, Helm value, stored data format or migration history. Upgrading from v0.4 is an ordinary minor upgrade (OPS-13)" | The values sealed by v0.4 open after the split and the move (T-1373, T-1374); the existing suites pass with path changes only (§9); the upgrade suite from v0.4.0 passes (plan F6); no file under `api/` or `deploy/` and no migration content changes (plan F2) | full for this sprint |

## 4. Repository layout

After the sprint (packages; `…` stands for the subpackages that move with their parent):

```
cmd/pandokos/                          the composition root (shell)
internal/
  apigen/ buildinfo/ cli/ config/ health/ permdoc/ requestid/ server/ telemetry/ valkey/      the runtime shell, unchanged
  kernel/
    account/ admin/ adminapi/ audit/ auditchain/ authn/ authz/ declare/ egress/ idem/ jwks/
    lifecycle/ oidc/ outbox/… password/ secret/ session/ store/… tenant/ tenantexport/ tenantmove/
    vault/…                            keys, envelope, sealer, unsealer (was internal/vault, less the two files below)
    internal/certbundle/               marked internal: the kernel only
  modules/llmgateway/
    catalog/ family/… gateway/ ledger/ limits/ pricing/… reports/ resolver/ usage/
    limitsadapter/                     was internal/valkey/limitsadapter
    credentials/                       new: the opener and the validator of provider credentials
```

New files: `test/fixtures/vault/v0.4-sealed.json`; `internal/kernel/vault/unsealer.go`,
`unsealer_test.go`, `unsealer_flight_test.go`, `golden_test.go`; `internal/modules/llmgateway/credentials/`
(`doc.go`, `opener.go`, `validate.go` and the tests of §9); `test/repo/move_test.go`.

Removed: `internal/vault/opener.go`, `internal/vault/validate.go` (their content is in the files above).

Changed by hand, beyond the rewrite of paths: `.golangci.yml`, `docs/architecture/ownership.yaml`,
`docs/adr/0088-…md`, `docs/adr/0008-…md` and `0033-…md` (history), `docs/releases/v0.5.0-draft.md` (one line),
`docs/architecture/overview.md` (§11), `CONTRIBUTING.md`, `test/ownership/ownership.go` (the
directory of the migrations), the repository tests of §9, the callers of the opener and of the validator
(`cmd/pandokos`, `resolver`, `admin`, `test/apitest`).

Not changed: anything under `api/`, `deploy/`, `docs/releases/` (but one line of the v0.5.0 draft), `docs/history/`, `planning/` (except this
sprint's files and the roadmap status), the content of any migration, `migrations.sum`, `go.mod`, `go.sum`,
`Dockerfile`, `.github/workflows/release*.yml`, `test/upgrade/PREVIOUS`.

## 5. Architecture

### 5.1 Where every package goes

The 53 packages of 14.1 §5.3, plus one new package. A kernel or module package keeps its name and its
subpackages; only the prefix changes (D-1).

| Owner | Count | Rule | Packages |
|---|---|---|---|
| kernel | 28 | `internal/X` → `internal/kernel/X` | `account`, `admin`, `adminapi`, `audit`, `auditchain`, `authn`, `authz`, `declare`, `egress`, `idem`, `jwks`, `lifecycle`, `oidc`, `outbox`, `outbox/schema`, `password`, `secret`, `session`, `store`, `store/migrate`, `store/migrations`, `store/queries`, `tenant`, `tenantexport`, `tenantmove`, `vault`, `vault/transittest` |
| kernel, marked internal | (1 of the 28) | `internal/certbundle` → `internal/kernel/internal/certbundle` | `certbundle` (§5.3) |
| `llm-gateway` | 13 | `internal/X` → `internal/modules/llmgateway/X` | `catalog`, `family`, `family/anthropic`, `family/openai`, `family/sse`, `gateway`, `ledger`, `limits`, `pricing`, `pricing/genaiprices`, `reports`, `resolver`, `usage` |
| `llm-gateway` | 1 | `internal/valkey/limitsadapter` → `internal/modules/llmgateway/limitsadapter` | `limitsadapter` (D-3) |
| `llm-gateway` | 1 | new | `internal/modules/llmgateway/credentials` (§5.5) |
| shell | 11 | unchanged | `cmd/pandokos`, `apigen`, `buildinfo`, `cli`, `config`, `health`, `permdoc`, `requestid`, `server`, `telemetry`, `valkey` |

After the sprint: **54** packages — kernel 28, `llm-gateway` 15, shell 11.

- Files that are not Go move with their directory: the migrations and `migrations.sum`
  (`internal/kernel/store/migrations/`), the queries of sqlc (`internal/kernel/store/queries/sql/`), the Lua
  scripts of the limits, the embedded price snapshot, the event schemas, every `testdata` directory. Their
  content does not change by one byte (plan F2).
- `internal/modules/llmgateway/` itself holds no Go file yet: the package `llmgateway` (the module's
  implementation of the contract) is created by 14.3 (D-16).
- The shell packages keep their place and their imports of the kernel and of the module: the shell may import
  anything (14.1 §5.5). `internal/valkey` stays in the shell; only its adapter to `limits` moves.
- `tenantmove` still imports `config` (kernel → shell, allowed; noted by 14.1 §11): the move does not change
  it, and 14.3 looks at it when the move between cells is driven by the list of modules.

### 5.2 The ownership map after the move

`docs/architecture/ownership.yaml` keeps its form: exact paths, one line each (D-4; D-4 of 14.1 is **not**
amended). The changes:

1. Every path of `packages`, `mixed` and `exceptions` gets its new prefix (the rewrite of plan C2 and C3 does
   it; the lists are then sorted again by hand: `internal/kernel/internal/certbundle` sorts after
   `internal/kernel/idem`, `limitsadapter` after `limits`).
2. `packages.llm-gateway` gains `internal/modules/llmgateway/credentials`.
3. The `mixed` entry of `vault` is removed: 7 mixed packages remain, all until 14.3.
4. `exceptions` gains a fourth entry (D-9, O-1):

   ```yaml
     - from: internal/kernel/admin
       to: internal/modules/llmgateway/credentials
       until: "14.3"
       reason: the credential handlers present a new credential to its provider (the validator); they move to llm-gateway when admin is split
   ```

5. The comment at the top names this sprint's tests beside those of 14.1.

The tree and the map now say the same thing twice, and a test keeps them equal (T-R132): a package is under
`internal/kernel/` if and only if its owner is the kernel; it is under `internal/modules/<package>/` if and
only if its owner is the module with that Go package; nothing else is under `internal/modules/`; and the
directories directly under `internal/` are `kernel`, `modules` and shell packages. Replacing the 43 lines by
two path rules was considered and not done: it needs a second form in `test/ownership` and its tests, the
`mixed` and `exceptions` entries need exact paths anyway, and the file would stop listing what exists.

### 5.3 The package marked internal (O-5 of 14.1)

The criterion of the maintainer is "a package a module has no reason to call". The mechanism (D-9 of 14.1)
is a Go `internal` directory below the kernel, which the compiler enforces: code outside
`internal/kernel/` cannot import `internal/kernel/internal/…`. "Outside" includes `cmd/pandokos`, the shell
packages and every package under `test/`. So a package can be marked only if **nothing outside the kernel
imports it, test helpers included**.

The importers of each kernel package outside the kernel were computed (§12). Exactly one package has none:
`certbundle`, imported by `authn` and `declare` only. It moves to `internal/kernel/internal/certbundle` (D-2).

Every other kernel package is imported today by the composition root, by a shell package or by a test helper
under `test/`: the key providers and the sealer are built in `cmd/pandokos/vaultstart.go` and in
`test/vaulttest`; the migrator and the migrations are used by `cmd/pandokos/migrate.go` and `test/dbtest`.
Marking them needs a kernel constructor that the composition root calls instead — the module contract of
14.3 — and is not mechanical. They stay public in this sprint. What protects them meanwhile: the modules
import of the kernel today only `audit`, `authz`, `egress` (tests), `secret`, `store`, `store/queries`,
`tenant` and `vault` (§12), and every new import is seen in review; 14.3 marks what the contract hides.

### 5.4 The split of `vault`: the line

P-8: "the kernel holds the keys and offers a sealed-value library with its cache; each module keeps its own
data in its own tables". Applied to the 16 non-test files of `internal/vault`:

| File today | Lines | Goes to | Why |
|---|---|---|---|
| `provider.go`, `local.go`, `router.go`, `providers.go`, `unwrapcache.go` | 575 | kernel, unchanged | the key-encryption key providers |
| `transit.go`, `transit_auth.go`, `transit_client.go`, `transittest/` | 1,736 + helper | kernel, unchanged | the key service provider and its test double |
| `check.go`, `activate.go`, `rewrap.go` | 673 | kernel, unchanged | the self-test, the versions, the re-wrap job (tables `kek_version`, `tenant_data_key`) |
| `envelope.go`, `named.go`, `move.go` | 352 | kernel, unchanged | the envelope format, the derived keys, named secrets, the data key of a moved tenant |
| `sealer.go` | 187 | kernel, unchanged | seals a value under the data key of a tenant; touches `tenant_data_key` only |
| `opener.go` | 601 | **split** | see below |
| `validate.go` | 133 | `credentials`, unchanged | presents a credential to a model provider |
| `doc.go` | 14 | kernel, text rewritten | |

`opener.go` does two things in one type. The line between them is the call that turns sealed bytes into a
secret:

| Part of today's `Opener` | Goes to |
|---|---|
| The permission check `credential:use`; the choice between the pin of the key and the default of the provider; the two queries on `provider_credential`; the state check (`NotUsableError`); `Opened`, `Use`, `ErrDenied`, `ErrNoCredential`; the cache of opened credentials with its aliases and its bound of 10,000; the payloads of the channel `pandokos_cache`; the log line "credential cannot be opened" | `credentials.Opener` |
| The read of `tenant_data_key`; the unwrap with the key provider; the derivation of the subkeys; the decryption; the cache of data keys with its bound of 10,000 and its lifetime; the single flight of a load | `vault.Unsealer` |

The sealer needs no split: it never touched `provider_credential` (the administration handler writes the
row). It stays the sealing half of the library, the unsealer is the opening half. Their labels are today's
only set (`pandokos/credential/v1`, `pandokos/vault/v1/credential-encryption`,
`pandokos/vault/v1/credential-fingerprint`); 14.3 makes them the labels of the key domain of `llm-gateway`
and adds the others.

"Its bounded cache" is the cache of **data keys**: keys are the kernel's. The cache of opened credentials
stays with the module, because it is a cache of the module's rows (which credential is the default of a
provider, in which state) as much as of their secrets; `credential-broker` will show in epic 15 whether a
second such cache has enough in common to move one into the kernel (D-7).

### 5.5 The kernel side: `internal/kernel/vault`

Everything exported today stays, with the same signatures, except what §5.6 takes. New, in `unsealer.go`:

```go
// MaxDataKeys is the bound of the Unsealer's cache: a full map is emptied.
const MaxDataKeys = 10000

// DataKeyRow is a stored data key of a tenant as the Unsealer reads it.
type DataKeyRow struct {
	Version    int32
	KEKVersion string
	Wrapped    []byte
}

// DataKeySource reads the data key of a tenant in that tenant's session. A row that does not exist is
// store.ErrNoRows.
type DataKeySource interface {
	DataKey(ctx context.Context, id tenant.ID, version int32) (DataKeyRow, error)
}

// UnsealerOptions are the arguments of NewUnsealer.
type UnsealerOptions struct {
	DB         *store.DB        // the pool the data keys are read on
	Source     DataKeySource    // instead of DB, for the tests of the packages that use an Unsealer; exactly one of the two
	Provider   KeyProvider      // unwraps the data keys
	Logger     *slog.Logger     // the debug line "vault cache flushed" (reason "full")
	Now        func() time.Time // time.Now when nil
	DataKeyTTL time.Duration    // 1 s to 15 m
}

// Unsealer opens the values a Sealer sealed. It reads the data key of the tenant, unwraps it with the key
// provider, and keeps the derived key in a bounded cache; concurrent first calls of a tenant share one load.
// A caller never receives a key. Every formatting path prints the redaction marker.
type Unsealer struct{ /* unexported */ }

func NewUnsealer(o UnsealerOptions) (*Unsealer, error)

// Unseal opens the sealed value of credentialID of tenant id, sealed under the data key keyVersion.
// When the key material is at fault the error is an *UnsealError; when the database is out of reach or
// ctx ends it is an ErrUnavailable that is not an *UnsealError.
func (u *Unsealer) Unseal(ctx context.Context, id tenant.ID, credentialID string, keyVersion int32, sealed []byte) (secret.Secret, error)

// Invalidate forgets the data keys of one tenant; Flush forgets every data key. Neither logs.
func (u *Unsealer) Invalidate(id tenant.ID)
func (u *Unsealer) Flush()

// UnsealError is the failure of Unseal when the key material is at fault. Its text is the text of Err.
type UnsealError struct {
	Cause      string // data_key_missing, data_key_unwrap, kek_unavailable, kek_provider_unavailable, authentication
	KEKVersion string // empty when the data key row was not read
	Err        error  // what Open returned before the split: ErrUndecryptable or ErrUnavailable, wrapped as today
}
func (e *UnsealError) Error() string // e.Err.Error()
func (e *UnsealError) Unwrap() error // e.Err
```

Contract, each point taken from today's `opener.go` without change of logic:

- `Unseal` looks in the cache; on a miss it joins or starts the flight of (tenant, version, epoch), which
  reads the row, unwraps, derives, and caches unless the epoch moved or the flight was cancelled; it then
  decrypts with the associated data of a credential. The causes and the wrapped errors are those of
  `readDataKey` and `openRow` today (plan C1 has the table).
- A cached key expires at the **start of the `Unseal` call that loaded it** plus `DataKeyTTL` (D-7).
- `Invalidate` and `Flush` bump the epoch, so a load that started before is neither joined nor cached.
- The constructor refuses: neither or both of `DB` and `Source`; a nil provider; a nil logger; a lifetime
  outside 1 s to 15 m.
- `Unsealer` has the six redaction methods of `Sealed` (`String`, `GoString`, `Format`, `LogValue`,
  `MarshalJSON`, `MarshalText`). `DataKeyRow` holds a wrapped key, which the database holds too, and needs
  none.

What a module may use of the package, and what `credentials` does use: `KeyProvider` (as the type of an
option it passes on), `NewUnsealer`, `UnsealerOptions`, `Unsealer.Unseal`, `Invalidate`, `Flush`,
`UnsealError`, `ErrUnavailable`, `ErrUndecryptable`, `DataKeySource` and `DataKeyRow` (in its tests). It does
not call `Wrap`, `Unwrap`, `NewDataKey`, `UnwrapDataKey`, `DataAAD` or any method of `DataKey`, and does not
read `tenant_data_key` (T-R135). `DataKey` stays exported because `tenantmove`, a kernel package, uses it.

### 5.6 The module side: `internal/modules/llmgateway/credentials`

Package `credentials` ("the provider credentials of a tenant: the credential a call is made with, and the
check of a credential against its provider"). Its exported names are today's, moved without change:

| File | Exported |
|---|---|
| `opener.go` | `Opener`, `NewOpener(OpenerOptions) (*Opener, error)`, `OpenerOptions` (same six fields: `DB`, `Provider vault.KeyProvider`, `Logger`, `Now`, `CredentialTTL`, `DataKeyTTL`), `(*Opener).Open(ctx, Use) (Opened, error)`, `Invalidate(payload string)`, `Flush()`, `Use`, `Opened`, `ErrDenied`, `ErrNoCredential`, `NotUsableError` |
| `validate.go` | `Verdict`, `Accepted`, `Rejected`, `Indeterminate`, `ValidationTarget`, `Validator`, `NewValidator`, `ValidatorFamilies` |
| `doc.go` | the package comment |

- `NewOpener` checks its options as today, in today's order and with today's texts, then builds its
  `vault.Unsealer` from `DB`, `Provider`, `Logger`, `Now` and `DataKeyTTL`. The caller in
  `cmd/pandokos/serve_gateway.go` changes the package qualifier and nothing else.
- Unexported seam for the white-box tests, as today:
  `newOpener(o OpenerOptions, src source, keys vault.DataKeySource) (*Opener, error)`, where `source` keeps
  the two credential queries (`credentialByID`, `defaultCredential`).
- `openRow` becomes: check the state; `plain, err := o.keys.Unseal(ctx, tid, r.id, r.keyVersion, r.sealed)`;
  on an `*vault.UnsealError` write the line "credential cannot be opened" with `request_id`,
  `data_key_version`, `kek_version` and `cause` exactly as today and return its `Err`; on any other error
  return it; otherwise cache and return.
- `Invalidate(payload)` parses the payload as today. For a tenant it calls `o.keys.Invalidate(tid)` **first**
  and then drops its own entries; for a flush, `o.keys.Flush()` first, then its own, then the one debug line
  "vault cache flushed" with the reason, as today (D-7).
- The error texts keep their prefix `vault:` and the log lines keep the word "vault" (D-8).

### 5.7 Two caches where there was one

Today one mutex, one epoch and one start time serve both caches. After the split each cache has its own.
What that changes, and why it is safe:

| Aspect | Today | After | Effect |
|---|---|---|---|
| Epoch | one, read at the start of `Open` | one per cache: the opener's at the start of `Open`, the unsealer's at the start of `Unseal` | none on correctness: each read is still discarded if an invalidation happened after it started |
| Order of an invalidation | both caches under one lock | the unsealer first, then the opener | a call that runs between the two steps started before the opener's epoch moved, so its credential is not cached; it finds no stale data key because those are already gone. The other order could cache, for up to `credential_ttl`, a credential opened with a data key that the notification was about (T-1376) |
| Lifetime of a data key | from the start of `Open` | from the start of `Unseal`, which is later by the read of the credential row | an entry can live longer by the duration of one row read; the bound "the lifetime, counted from before the key was read" holds. One block of one existing test changes (§9) |
| Bound | 10,000 credentials, 10,000 data keys | the same two numbers, one per cache | none |
| Debug line "vault cache flushed" | one line per flush; reason `full` per cache | the opener writes the line of a flush; each cache writes `full` for itself | none |

### 5.8 The linter after the move

`.golangci.yml` has 29 depguard rules; 23 name a moved path in `files`, `pkg` or `allow`. The rewrite of
plan C2 and C3 changes globs, denied packages, allowed packages and the paths in `desc` texts together, so a
rule keeps its meaning. By hand (plan C4):

1. `kernel-never-imports-a-module` gets one line, `"!**/internal/kernel/admin/**"`, as 14.1 §5.7 and §11 say.
   T-R130 accepts it because the exceptions of the map name `internal/kernel/admin`.
2. `encryption-only-in-vault` keeps its name; its exclusion becomes `"!**/internal/kernel/vault/**"` and its
   three `desc` texts say `internal/kernel/vault`. `credentials` is outside the exclusion: it cannot import
   `crypto/aes`, `crypto/cipher` or `crypto/hkdf`. This is the rule of P-8, moved with the key machinery.
3. `vault-is-below-the-planes` keeps its content on the new path (the kernel rule already covers the module
   packages it names; the entries stay, they cost nothing).
4. New rule `credentials-is-below-the-planes` on `**/internal/modules/llmgateway/credentials/**`, denying
   `internal/kernel/admin`, `internal/kernel/adminapi`, `internal/modules/llmgateway/gateway`,
   `internal/server`, `internal/cli` and `internal/config`, with the texts of the vault rule ("the
   credentials are used by the planes and do not know them", …).
5. The two rules that deny `internal/vault` to keep secrets out of a package (`gateway-takes-plain-values`,
   `catalog-is-below-the-planes`) deny `internal/modules/llmgateway/credentials` as well, with the same text.
6. `admin-never-opens` is unchanged in meaning: `admin` may import `credentials` for the validator (the
   fourth exception) and must still never name the opener; the repository test that checks the selector
   (a subtest of T-R35 in `imports_test.go`) looks for `Opener`, `NewOpener` and `OpenerOptions` of
   `credentials` (§9).

A rule whose glob matches no file, or whose denied package does not exist, is dead and nobody notices: that
is the failure a path rewrite can cause. T-R134 checks every rule against the tree.

### 5.9 The stored format, proved across the move

Nothing in §5.4 to §5.6 touches `envelope.go`, `named.go`, `local.go` or the transit client. Two existing
tests already freeze the formats with vectors computed outside the code (T-301, `formats_test.go`) and the
upgrade suite opens credentials written by the released v0.4.0 binary (T-1130 to T-1133). This sprint adds a
fixture written **by the v0.4 code itself**, before any file changes (D-10):

`test/fixtures/vault/v0.4-sealed.json` — one tenant, one synthetic key-encryption key (the public byte
sequence `40 41 … 5f` already used by T-301, in the form of a key file), its wrapped data key, three sealed
credentials (a long one, one shorter than 16 characters, one with non-ASCII characters) with their
fingerprints and hints, and one sealed webhook secret. Plaintexts are canaries that say so
(`synthetic-golden-…`). The file is under `test/fixtures/`, which does not move.

- T-1373 opens every value through the public API of the kernel package (provider, data key, `Open`,
  `OpenSecret`, `Fingerprint`, `Hint`) and, from plan C1 on, through `Unsealer.Unseal`.
- T-1374 opens the credentials through the whole `Opener` over rows built from the fixture: pinned and
  default.

Both pass on the v0.4 code in part A and must pass after C1, C2 and C3 with changes of package qualifier
only. `internal/vault` at the design commit is byte-identical to v0.4.0 (§12), so "the v0.4 code" is the
tree of part A.

## 6. Isolation, permissions, security

- **No key leaves the kernel.** `credentials` holds a `vault.KeyProvider` only to pass it to
  `vault.NewUnsealer`; it calls no method of it. T-R78 and T-R88 (only the vault wraps and unwraps, only the
  vault speaks the transit API) hold on `internal/kernel/vault/`; T-R135 adds that `credentials` names
  neither `DataKey` nor the data-key query.
- **The encryption libraries** stay in one package, now `internal/kernel/vault` (T-R21 and the depguard rule).
- **The permission check** of `Open` (`credential:use` on the principal's own tenant, before anything is
  read) moves with the opener, unchanged; the subtest "denied before anything is read" of T-305 moves with it.
- **Tenant isolation.** The associated data bind tenant, credential and key version as before; the unsealer
  reads the data key in the tenant's session (`WithTenant`), as `dbSource.dataKey` does today.
- **Secrets in output.** No new log line, error text or metric. `Unsealer` and `UnsealError` are covered by
  canary tests (T-1377): no plaintext of the fixture, no byte form of a key, in any formatting, log or error.
- **The fixture holds no secret**: a published byte sequence as key, canaries as plaintexts. `make secrets`
  (gitleaks) must pass with it; if it flags the file, the allowlist of `.gitleaks.toml` gets the fixture's
  path, not a rule (plan A1).
- **The administration plane** still never opens a credential: it imports `credentials` for the validator
  only (§5.8, point 6).

## 7. Test infrastructure and CI

No new job, tag or Make target. The path of the limits package, which runs on its own, changes in
`Makefile` (`test`, `fuzz`, `bench`), `.github/workflows/ci.yml` and `.github/workflows/scheduled.yml`;
`sqlc.yaml`, the `generate`, `next-binary` and `migrations-sum` targets, `.gitattributes` and
`.gitleaks.toml` name moved paths too. The rewrite covers all of them (verified on a copy, §12); plan D
checks each. `.github/workflows/release.yml` names no moved path (§12) and is not touched. `Dockerfile`
names `internal/buildinfo` only, which does not move.

The released `golangci-lint` v2.5.0 binary refuses a module whose floor is Go 1.26; CI builds it with the
Go of the job (`install-mode: goinstall`). Locally `make lint` needs the same: plan "Environment".

## 8. Decisions

Recorded in ADR 0088 (amendment of plan E1) unless the last column says otherwise.

| # | Decision | Reason | ADR |
|---|---|---|---|
| D-1 | A package keeps its name and subpackages; only the prefix changes: `internal/kernel/` or `internal/modules/llmgateway/`. No regrouping, no renaming | The move stays mechanical and reviewable as renames; a regrouping is a design of its own and nothing asks for it | 0088 |
| D-2 | One package is marked internal: `certbundle` → `internal/kernel/internal/certbundle`. The criterion "a module has no reason to call it" is applied where the compiler allows it today: no importer outside the kernel, test helpers included. The key providers, the migrator and the rest wait for the kernel constructor of 14.3 | The composition root, the shell and `test/` cannot import a Go internal directory of the kernel; moving construction into the kernel is not mechanical (O-2) | 0088 |
| D-3 | `valkey/limitsadapter` becomes `internal/modules/llmgateway/limitsadapter`, beside `limits`, not below it | 14.1 §5.3; below `limits` it would fall under the linter rule of `limits` and under its test run | 0088 |
| D-4 | The map keeps exact paths; D-4 of 14.1 is not amended. A repository test keeps the tree and the owners equal | §5.2: path rules need a second form in the helper and its tests and say less | 0088 |
| D-5 | `vault` is split along "sealed bytes in, secret out": the kernel keeps every file but `opener.go` and `validate.go`; the module's `credentials` gets the validator and the part of the opener that knows `provider_credential` | P-8: the kernel holds keys, the module holds its data; the sealer already had no knowledge of the table | 0088; history on 0008, 0033 |
| D-6 | The opening half of the library is `vault.Unsealer`: `Unseal(ctx, tenant, credential, key version, sealed) (secret.Secret, error)`, with the cache and the single flight of data keys inside. The shape is mode A (K-9): 14.3 adds the key domain as a parameter. `DataKeySource` is exported so that the white-box tests of a caller run over a real unsealer without a database | No key in module code; the tests of the opener keep exercising the real key path | 0088 |
| D-7 | Two caches with their own epoch and clock stamp; an invalidation reaches the unsealer first; a data key's lifetime counts from the start of the `Unseal` that loaded it. The cache of opened credentials stays in the module | §5.7; passing the opener's start time and epoch into the kernel would put the cache mechanics of one caller in the kernel's API (O-3) | 0088 |
| D-8 | No string changes: error texts (prefix `vault:` included), log messages and fields, metric names, configuration keys, the channel payloads | KRN-10; "vault" is the name of the feature for the operator ([vault guide](../../../../docs/operations/vault.md)), not of a Go package | none |
| D-9 | A fourth known exception, `internal/kernel/admin` → `internal/modules/llmgateway/credentials`, until 14.3; the ratchet of T-R129 is changed by this decision | The credential handlers of `admin` use the validator, which the epic places in `llm-gateway` in this sprint. The dependency existed inside the mixed package `vault`; the split makes it visible. The inventory does not grow: one mixed entry leaves, one exception enters, and both end with the split of `admin` (O-1) | 0088 |
| D-10 | A fixture of values sealed by the v0.4 code with a synthetic key is committed before any other change; two tests open it at every later step | The epic's risk "stored data": equality is proved across the split and the move, not argued | none |
| D-11 | The move is `git mv` per package, one `perl` substitution over the tracked files, and `gofmt`; the script is in the plan and is not committed. Not rewritten: `planning/`, `docs/history/`, `docs/releases/`, `docs/adr/`, the dated reviews and drills, `test/upgrade/PREVIOUS`, the release workflow, `go.sum` | Verified on a copy: the tree builds and vets after each half (§12). `gopls` and `gomvpkg` are not installed, and a substitution also reaches what a Go tool does not: linter globs, Makefile, workflows, documents, path literals in tests | none |
| D-12 | Older ADRs keep the paths they were written with; ADR 0088 gets the table of old and new prefixes; ADR 0008 and 0033 get a history line (the one package that encrypts is now `internal/kernel/vault`) | A record says what was decided when; one table translates all of them | 0088; history on 0008, 0033 |
| D-13 | The linter rules are rewritten with the tree; by hand only the points of §5.8. `encryption-only-in-vault` keeps its name | T-R21 and the documents name the rule; the name is still true | none |
| D-14 | The work is cut into parts that are separate commits (fixture, tests, split, kernel move, module move, linter and tests by name, CI, documents); the tree builds after each; which new tests are green after each is in plan B. The pull request is squashed as usual | A 970-file diff is reviewable only as "these commits are renames, these are not" | none |
| D-15 | `store/migrations` moves with `store`. The SQL files and `migrations.sum` are renamed, not edited | The migrations are the kernel's shared history (K-5); leaving one kernel package outside `internal/kernel/` would break the rule of T-R132 for no gain | 0088 |
| D-16 | No Go package at `internal/modules/llmgateway/` itself in this sprint | It would be an empty package with an owner entry; 14.3 creates it with the module contract | none |

## 9. Tests

Levels: **U** unit (no database); **D** needs the test database; **R** repository test. IDs continue from
T-1372 and T-R131 (verified free, §12).

### New tests

| ID | Test | Level | Asserts | Requirement |
|---|---|---|---|---|
| T-1373 | `TestV04SealedValuesOpen` (`golden_test.go`, package `vault`: white-box only for the branch that writes the fixture) | U | From `test/fixtures/vault/v0.4-sealed.json`: the provider built from the fixture's key file has the fixture's key version; the wrapped data key unwraps under `DataAAD(tenant, 1)`; each credential opens to its plaintext with `DataKey.Open`, and its fingerprint and hint are the fixture's; the webhook secret opens with `DataKey.OpenSecret`; a credential does not open under another credential ID, another tenant, or as a named secret (`ErrUndecryptable`). A value sealed now has the layout `0x01`, 12-byte nonce, ciphertext, 16-byte tag and opens. From C1: each credential also opens with `Unsealer.Unseal` over a `DataKeySource` built from the fixture. With `-update` it rewrites the fixture (used once, in part A) | KRN-10 |
| T-1374 | `TestV04CredentialsOpenThroughTheOpener` (white-box; `internal/vault` in part A, `credentials` from C1) | U | Over a fake source holding the fixture's data key row and credential rows: `Open` with the credential pinned returns the fixture's plaintext, ID, label and fingerprint with `Pinned` true; `Open` by the default of the provider returns the same with `Pinned` false; a row whose sealed bytes belong to another credential ID fails with `ErrUndecryptable` and the log line has `cause=authentication` | KRN-10 |
| T-1375 | `TestUnsealer` (`unsealer_test.go`, package `vault`) | U | The contract of §5.5 over a fake `DataKeySource` and a real local provider. Opens a value; a second call reads no row and unwraps nothing. Lifetime: served until the start of the loading call plus the lifetime, read again after; the lifetime counts from the start of `Unseal`, not from the end of the read. Errors, each with its cause, key version and wrapped sentinel: no row (`data_key_missing`, `ErrUndecryptable`); `ErrUnwrap` from the provider (`data_key_unwrap`, `ErrUndecryptable`); `ErrProviderUnavailable` (`kek_provider_unavailable`, `ErrUnavailable`); another provider error (`kek_unavailable`, `ErrUnavailable`); damaged bytes, a wrong credential ID, an unknown format byte (`authentication`, `ErrUndecryptable`); a source error and an ended context are `ErrUnavailable` and **not** an `*UnsealError`. No failure is cached. `Invalidate` drops one tenant and not another; `Flush` drops all; a load that started before either is not cached. A full map (`MaxDataKeys`) is emptied and the new key is cached. The options: neither or both of `DB` and `Source`, nil provider, nil logger and lifetimes outside 1 s to 15 m are refused; a nil clock is the real one. Concurrent use is safe under the race detector | KRN-08 |
| T-1376 | `TestInvalidationReachesTheDataKeysFirst` (`credentials`, white-box) | U | With a `DataKeySource` that, on its first read after an invalidation began, records whether the opener still serves the credential from its cache: for a tenant payload and for a flush, the data keys are dropped before the credentials, and after the call returns neither cache holds an entry made before it | KRN-08 |
| T-1377 | `TestUnsealPrintsNothing` (`unseal_print_test.go`, package `vault_test`) | U | A canary plaintext sealed and unsealed with a debug logger attached; a failing unseal of each cause. The log, every error text, and `%v`, `%+v`, `%#v`, `%s`, JSON and text marshalling of the `Unsealer`, of its options' provider and of each `*UnsealError` contain neither the canary, nor the key file text, nor any byte form of the data key or of the key-encryption key (the forms of T-304: hexadecimal, base64, decimal list) | KRN-08 |
| T-R132 | `TestTreeMatchesOwners` (`move_test.go`) | R | A package of the map is under `internal/kernel/` exactly when its owner is `kernel`, and under `internal/modules/<package>/` exactly when its owner is the module with that Go package; every directory directly under `internal/modules/` is the package of a module of the map; the directories directly under `internal/` are `kernel`, `modules` and directories that hold shell packages only; a package marked internal (an `internal` element below `internal/kernel/`) is imported by no non-test file outside `internal/kernel/` and by no file under `test/`; today exactly one package is marked, `internal/kernel/internal/certbundle` | KRN-01, KRN-03 |
| T-R133 | `TestNoStalePath` | R | In every tracked file except those of D-11, no text `internal/<name>` where `<name>` is one of the 32 top-level directories that moved, and no text `internal/valkey/limitsadapter` (the list is a literal of the test) — neither as a path nor as the tail of an import path; and no directory of that list exists under `internal/`. Files are found with `git ls-files`; a file may be excepted only by an entry of a literal list with its reason (empty at the end of the sprint, unless a test must name a path of the previous release's tree) | KRN-01 |
| T-R134 | `TestNoDeadLinterRule` | R | For every depguard rule of `.golangci.yml`: each `files` entry that names a directory (`**/<dir>/**`, with or without `!`) names a directory that exists and holds a Go file; each `pkg` and each `allow` entry inside the module path names a directory that exists (a package or a prefix of packages). The rules `credentials-is-below-the-planes` and `encryption-only-in-vault` have the content of §5.8; the kernel rule has the exclusion of `internal/kernel/admin` | KRN-03 |
| T-R135 | `TestVaultSplit` | R | `internal/kernel/vault` (non-test files): no file `opener.go` or `validate.go`; no name `GetCredentialForUse`, `GetDefaultCredentialForUse`, `provider_credential`, `Validator`, `ValidationTarget`; does not import `internal/kernel/authz`, any `internal/modules/…` or a shell package. `internal/modules/llmgateway/credentials` (non-test files): imports of the product are exactly `internal/kernel/authz`, `internal/kernel/secret`, `internal/kernel/store`, `internal/kernel/store/queries`, `internal/kernel/tenant`, `internal/kernel/vault`; no import of `crypto/aes`, `crypto/cipher`, `crypto/hkdf`; no selector `GetDataKey`, `CreateDataKey`, `NewDataKey`, `UnwrapDataKey`, `RewrapDataKey`, `DataAAD`, `DataKey`; no call of `Wrap` or `Unwrap`. The texts of §5.6 are present: the string `"credential cannot be opened"` occurs once in `credentials` and not in the kernel's `vault`; `"vault cache flushed"` occurs in both | KRN-08 |
| T-R136 | `TestTheMoveRecord` | R | ADR 0088 names sprint 14.2, `internal/kernel/internal/certbundle`, `credentials`, `Unsealer`, P-8, KRN-08, KRN-10, the fourth exception, and has the table of old and new prefixes and a history line of this sprint; ADR 0008 and ADR 0033 have a history line that names ADR 0088 and `internal/kernel/vault`; in `docs/architecture/overview.md` §11 every directory named in the layout block under `internal/` exists, the block names `kernel/`, `modules/llmgateway/`, `credentials/` and no `identity/` or `worker/`, and the paragraph no longer says the packages "still sit in the flat tree"; CONTRIBUTING names `internal/kernel/` and `internal/modules/llmgateway/` | KRN-01 |

### Changed tests of earlier sprints

"Path only" means: import paths, path literals and package qualifiers change; no assertion does.

| Test | Change |
|---|---|
| Every test file of a moved package, and every test under `test/` and `cmd/` | Path only, by the rewrite (D-11). Relative paths that leave a moved directory gain one or two `../` (plan C2 and C3 list them) |
| T-305 `TestOpenerCache` (`opener_cache_test.go` → `credentials`) | Path only, plus the rig: `fakeSource.dataKey` becomes the exported `DataKey` returning `vault.DataKeyRow`; `newOpener(opts, src)` becomes `newOpener(opts, src, src)`; kernel names get the qualifier `vault.`; `maxDataKeyEntries` becomes `vault.MaxDataKeys`. **One assertion block changes** (D-7): in the subtest "the lifetime counts from the start of Open, not from the end of its reads", the last step advances by `ttlDataKey - ttlCredential + latency` instead of `ttlDataKey - ttlCredential`, and its comment says the data key dies at the start of its own load plus its lifetime. No other assertion changes; every subtest name stays |
| `TestOpenerDataKeyFlight` (`opener_flight_test.go` → `internal/kernel/vault/unsealer_flight_test.go`, `TestUnsealerDataKeyFlight`) | Re-rigged on the unsealer: the world holds an `Unsealer` over the gated source and the counting provider, and `openAsync` calls `Unseal`. The five subtests keep their names and assertions (unwrap counts, waiters, cancellation, epoch, the same mapped error for every waiter) |
| `TestOpenerDB`, `TestRevocationWithNotifications`, `TestRevocationBound` (`opener_db_test.go` → `credentials`, with a copy of the helpers it uses from `helpers_db_test.go`) | Path only: `vault.Opener` and its names become `credentials.…`; the sealer and the providers stay `vault.…` |
| T-304 `TestNothingPrints`; the database tests of the kernel package that open a credential to prove a re-wrap, a rotation or a key service (`rewrap_db_test.go`, `sealer_db_test.go`, `transit_db_test.go`, `two_instances_db_test.go`, through `helpers_db_test.go`) | Stay in the kernel package, which is an external test package (`vault_test`) and may import the module (test files are outside the rule, 14.1 §5.5). Path only: the opener's names get the qualifier `credentials.` |
| `TestValidator` (`validate_test.go` → `credentials`) | Path only |
| The tests named in `docs/architecture/security-model.md` (checked by `test/repo/threatmodel_test.go`) | The document names `vault.TestOpenerCache`; it becomes `credentials.TestOpenerCache`. The other `vault.TestX` it names stay in the kernel package |
| T-R35, subtest "internal/admin imports neither the gateway nor the resolver and never names vault.Opener" (`imports_test.go`) | Looks for the selectors `Opener`, `NewOpener`, `OpenerOptions` on the package `internal/modules/llmgateway/credentials`; the name of the subtest says `credentials.Opener` |
| T-R13/T-R20 `TestPlanesDoNotImportEachOther`, T-R23 `TestPricingIsPure`, T-R54 `TestPeopleImports`, T-R116 `TestRoleWiringImports`, `TestMetricsImports`, `TestTelemetryImports` and the other tests that build a package name from a prefix (`mod+"gateway"`, `"./internal/"+pkg`, `filepath.Join(…, "internal", "store", …)`) | The short names become names relative to `internal/` (`kernel/admin`, `modules/llmgateway/gateway`); assertions unchanged. T-R20 "what the vault imports": the allowed set loses `authz`. Each such test is proved to still bite by a probe (plan F3): a rewrite can leave it passing on nothing |
| T-R21 `TestCryptographyInOnePlace`, T-R78 `TestKEKOneWriter`, T-R88 `TestKeyServiceOneClient` | Path only (`internal/kernel/vault/`, `internal/kernel/password/`); verified to bite by a probe in `credentials` (plan F3) |
| T-R129 `TestKnownExceptionsOnlyShrink` | The ratchet holds the four exceptions of §5.2 and the seven mixed packages, on the new paths (D-9) |
| T-R131 `TestKernelBoundaryRecord` | Unchanged; must still pass after the amendment of ADR 0088 |
| T-1371, `ownership.MigrationTables` | The directory of the migrations is `internal/kernel/store/migrations/sql` |
| `test/repo/rolling_rule_test.go`, `test/upgrade/*` | The migrations of **this** tree and of `local/next*` are read from the new path; those of `local/previous/src` stay on `internal/store/migrations/sql`: the previous release has the old tree |

### Requirement coverage

| Requirement | Tests |
|---|---|
| KRN-01 (the tree) | T-R132, T-R133, T-R136; T-R126 |
| KRN-03 (the moved tree under the linter, with known exceptions) | T-R128, T-R129, T-R130, T-R132, T-R134; plan F4 (the linter and the compiler, by probe) |
| KRN-08 (the library; only the kernel encrypts) | T-1375, T-1376, T-1377, T-R135; T-R21, T-R78, T-R88 on the new paths |
| KRN-10 | T-1373, T-1374; the unchanged suites; T-1130 to T-1133 (upgrade from v0.4.0, plan F6); plan F2 (the diff) |

## 10. Definition of done for this sprint

- [ ] Every test of §9 exists under its name and passes; T-1375 to T-1377 and T-R132 to T-R136 failed before
      their implementation (part B); T-1373 and T-1374 passed on the v0.4 code (part A) and pass at the end.
- [ ] `test/fixtures/vault/v0.4-sealed.json` was committed before any file of `internal/vault` changed and
      has not changed since (`git log --follow` shows one commit).
- [ ] No directory of the 32 that moved is left under `internal/`, nor `internal/valkey/limitsadapter`; `internal/kernel/` holds 28 packages,
      `internal/modules/llmgateway/` 15; the map names 54 packages, 59 tables, 7 mixed packages and exactly 4
      known exceptions, all from `internal/kernel/admin`.
- [ ] `internal/kernel/vault` names neither `provider_credential` nor the validator; `credentials` names
      neither a data key nor an encryption library (T-R135).
- [ ] Renames are renames: `git diff -M --diff-filter=R --stat` against `origin/main` shows the SQL files,
      `migrations.sum`, the Lua scripts, the event schemas, the price snapshot and every `testdata` file at
      100 % similarity; nothing under `api/` or `deploy/` changed (plan F2).
- [ ] `make generate-check` passes: the generated code is current on the new paths and differs from
      `origin/main` by its path only.
- [ ] The probes of plan F3 and F4 fail where they must (the import test, the tests by name, the linter, the
      compiler) and are not committed.
- [ ] `make check` passes; the isolation suite passes; `make test-upgrade` from v0.4.0 passes; the image
      builds (`make image`) and the container suite passes.
- [ ] ADR 0088 amended, with the history lines on ADR 0008 and 0033; the overview's layout; CONTRIBUTING.
- [ ] `.github/workflows/release*.yml` and `test/upgrade/PREVIOUS` are byte-identical to `origin/main`.
- [ ] The maintainer has decided the open points of §12; O-1 before part C1 starts.

## 11. Consequences for later sprints

- **Every later sprint.** A new kernel package goes under `internal/kernel/`, a new gateway package under
  `internal/modules/llmgateway/`, with its line in the map (T-R126, T-R132). A linter rule that names a
  directory must name one that exists (T-R134). An older ADR or a released page may name a flat path: the
  table in ADR 0088 translates it.
- **14.3 The contract.**
  - Creates the package `llmgateway` at `internal/modules/llmgateway/` and the kernel constructor that the
    composition root calls; then marks internal what the contract hides (the key providers, the migrator,
    the handlers; D-2, O-2), each move a `git mv` into `internal/kernel/internal/`.
  - Gives `Sealer.Seal` and `Unsealer.Unseal` a key domain (K-8, K-9): today's labels become the domain of
    `llm-gateway`, unchanged; T-1373 and T-1374 must still pass, untouched. `DataKey` and `NewDataKey` can
    then leave the exported API except for `tenantmove`.
  - Splits `admin`: the credential handlers move to the module and import `credentials` from inside it; the
    four exceptions and the exclusion line of the kernel rule go together (T-R130 requires it).
  - Decides whether `credentials.Opener` stays the only cache of opened values or the kernel offers one
    (D-7), with the broker's needs of epic 15 in view; nothing in 14.2 prevents either.
  - `MigrationTables` reads the per-owner migration directories beside
    `internal/kernel/store/migrations/sql`.
- **Epic 13 (organizations).** The organization key-encryption key is written in `internal/kernel/vault`;
  the unsealer's source of data keys (`DataKeySource`) is the place where the extra level is read.
- **Epics 15 and 16.** A module that keeps secrets in its own table uses `vault.Sealer` and
  `vault.Unsealer` as `credentials` does; it never imports `credentials`.
- **The next upgrade pin.** When `test/upgrade/PREVIOUS` moves to v0.5.0, the paths under
  `local/previous/src` in `test/repo/rolling_rule_test.go` and in the Makefile become the new ones; until
  then they are the flat ones.

## 12. Risks and open points

### What was verified while designing

At commit `4074aa7b5696d1812f99e9e6b56e3ac05ce3e6c5`, on 2026-12-11:

| Fact | How |
|---|---|
| `internal/vault` and `internal/resolver` are byte-identical to the release v0.4.0 | `git diff --stat dfd6e6ad86e63c53db140a07c1948d1f760390c6 HEAD -- internal/vault internal/resolver` (empty) |
| The mechanical move of §5.1 (script of plan C2 and C3) leaves a tree that builds and vets, tests included, after the kernel half and after the module half; 968 files change, 2,387 lines, all substitutions | A copy of the tree made with `git archive`; `go build ./...`, `go vet ./...` after each half; `git diff --cached --stat` |
| After the move, the tests that need no database fail only for three kinds of path the substitution does not reach, and for the unsorted map: a package name built from a prefix (`"./internal/"+pkg`, `mod+"gateway"`); a path built from elements (`filepath.Join(root, "internal", "store", …)`); a relative path that leaves the moved directory (`../store/…`, `../../test/fixtures/…`). No other failure was seen | `go test ./...` with the four `PANDOKOS_TEST_NO_*` variables on the copy; the list of failing tests is in plan C2 and C3 |
| `TestNoSystemTrustFallback` (`authn`) and `TestContractIsTopologyIndependent` (`test/topology`) fail without a database on `origin/main` too: they are not signals of the move in `make test-nodb` | the same two tests run on the unmoved tree |
| The substitution rewrites correctly `Makefile` (56 lines: the limits run, `GENERATED`, `generate`, `next-binary`, `migrations-sum`, `fuzz`, `bench`), `ci.yml`, `scheduled.yml`, `sqlc.yaml`, `.gitattributes`, `.gitleaks.toml` and 23 of the 29 depguard rules of `.golangci.yml` | `git diff` of those files on the copy, read |
| `.github/workflows/release.yml` names no path under `internal/`; `Dockerfile` names `internal/buildinfo` only | `grep -n 'internal/' .github/workflows/release*.yml Dockerfile` |
| `certbundle` is the only kernel package with no importer outside the kernel, tests and `test/` included (importers: `authn`, `declare`); every other kernel package is imported by `cmd/pandokos`, a shell package or a package under `test/` | `go list -f '{{.ImportPath}}\|{{join .Imports " "}}\|{{join .TestImports " "}}\|{{join .XTestImports " "}}' ./...`, grouped by the owners of the map |
| With `certbundle` under `internal/kernel/internal/`, the tree builds and vets | the copy above |
| The module packages import of the kernel: `audit`, `authz`, `secret`, `store`, `store/queries`, `tenant`, `vault` (non-test files); `egress`, `adminapi`, `authn`, `jwks` in tests only | the same `go list` output |
| Outside `internal/vault`, the opener is used by `cmd/pandokos/serve_gateway.go` and `internal/resolver/credentials.go`; the validator by `cmd/pandokos/serve_admin.go` and `internal/admin` (`admin.go`, `credentials.go`); `SealError`, `Sealed`, `Sealer`, `KindWebhookSecret`, `ErrUnavailable` by `admin`; `OpenNamed` by `outbox`; `DataKey`, `UnwrapDataKey`, `RewrapDataKey`, `BuildProviders`, `Probe` by `tenantmove` | `grep -n 'vault\.' cmd internal test` outside the package |
| The white-box tests of the opener reach `newOpener`, the fake `source`, `maxCredentialEntries`, `maxDataKeyEntries`, and (the flight test only) `fmu`, `dekFlights`, `loads`, `cachedDataKey`; the subtest "the lifetime counts from the start of Open" asserts the data key's expiry at the opener's start plus the lifetime | reading `opener_cache_test.go`, `opener_flight_test.go` |
| The repository tests T-R78 and T-R88 read non-test files only, so the test rig of `credentials` may wrap a data key; T-R21 reads test files too, so no test outside `internal/kernel/vault` may import `crypto/aes`, `crypto/cipher` or `crypto/hkdf` | `goFiles` in `test/repo/catalogue_test.go`; `TestCryptographyInOnePlace` |
| The upgrade suite opens, after the upgrade and after the way back, credentials written by the previous release's binary | `test/upgrade/back_test.go`, `world_test.go`, `canary_test.go` (T-1130 to T-1133) |
| `gopls` and `gomvpkg` are not installed; `gofmt`, `perl` and `git` are | `which` |
| The highest identifiers in use are T-1372 and T-R131 | `grep -rhoE 'T-R?[0-9]+' planning docs test internal cmd \| sort -u` |

Not verified:

- **The linter on the moved tree.** The installed `golangci-lint` v2.5.0 is built with Go 1.25 and refuses the
  module (floor Go 1.26), and lowering the floor fails on a dependency. The rewritten rules were read, not
  run. Plan F4 runs the linter built with the Go of the tree, and CI does.
- **The suites that need the database, Valkey, the key service, a container or a cluster** on the moved tree:
  only the build, `go vet` and the tests without a database were run on the copy.
- **`make generate` on the moved tree** (sqlc and the generators write to the new paths): plan D2.
- No Go code of the split (§5.5, §5.6) has been compiled; the two changed test rigs were designed by reading.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | The split changes how a stored credential is opened (a label, the associated data, a derived key) | No line of `envelope.go`, `named.go`, `local.go` or the transit client changes (plan C1 forbids it and F2 checks the diff); T-1373 and T-1374 on a fixture written before the split; T-301; the upgrade suite |
| R-2 | The two caches behave differently from the one under concurrency or invalidation: a credential cached after its data key was dropped, a load joined across an invalidation | The order of D-7 with T-1376; the flight test re-rigged with every subtest; T-305 unchanged but one block; `-race`; the DB tests of revocation (`TestRevocationWithNotifications`, `TestRevocationBound`) unchanged |
| R-3 | A test or a linter rule passes on nothing after the rewrite: its package name or glob no longer matches | T-R134 for the linter; the list of tests by name and one probe each (plan C4, F3); most of them already fail with "the test would prove nothing" |
| R-4 | A path the substitution does not reach breaks a suite that was not run while designing (container, kind, drill, upgrade, SDK) | Three `grep` commands in plan C2 find the three kinds; T-R133 finds any stale text; plan F runs every suite; CI runs them all on the pull request |
| R-5 | The diff is too large to review, and a behaviour change hides among the renames | The parts are separate commits (D-14): C2 and C3 hold only what the script and `gofmt` wrote plus the listed hand edits, reproducible by running the script on the parent commit (plan F2 does it and compares) |
| R-6 | Something an installation sees moved after all: a log field with a package path, a metric scope, a build flag | D-8; `-X …/internal/buildinfo` is a shell path and unchanged; plan F2 greps the product for the module path in string literals; the e2e and container suites |
| R-7 | A fourth exception is the first step of a list that grows | The ratchet names the four; the fourth is the visible form of a debt that 14.1 listed as mixed; 14.3 removes all four with one change |
| R-8 | Work in other branches conflicts with 970 renamed files | Epic 13 starts after this epic; the sprint is merged promptly after review; a rebase of a small branch over the move is `git` rename detection plus the script |
| R-9 | The fixture is taken for a secret by a scanner, or a real key is used to make it | The key is the published sequence of T-301; plaintexts say `synthetic-golden`; `make secrets` in plan A1 |

### Open points (raised to the maintainer)

| # | Question | Recommendation |
|---|---|---|
| O-1 | **Blocks part C1.** The validator moves to `llm-gateway` (the epic), and the credential handlers of `admin`, a kernel package until 14.3, call it. That is a kernel → module import that 14.1 did not list, because it was inside the mixed package `vault`. 14.1 decided "the three known exceptions all leave in 14.3" and the ratchet allows no addition | Accept a fourth exception `internal/kernel/admin` → `internal/modules/llmgateway/credentials` until 14.3 (D-9): no code is written to be thrown away, and the inventory does not grow (one mixed entry out, one exception in). The alternative, a validator interface and its types declared in `admin` and adapted in `cmd/pandokos`, changes `admin`, its tests and `test/apitest` for code that 14.3 deletes |
| O-2 | Only `certbundle` can be marked internal by a mechanical move; the examples of O-5 (key providers, migrator) are constructed by the composition root and by test helpers. Mark only `certbundle` now? | Yes (D-2). The rest in 14.3, when the composition root calls a kernel constructor; doing it here means writing that constructor in the sprint that must change no behaviour |
| O-3 | After the split a data key's lifetime counts from the start of `Unseal`, not of `Open`: later by one read of a credential row. One block of T-305 changes its arithmetic. Accept? | Yes (D-7). The alternative passes the caller's start time into `Unseal`, which keeps the test and puts a cache detail of one caller in the kernel's API |
| O-4 | The name of the module's package: `credentials`? | Yes: the proposal calls them provider credentials and the package is already inside `llmgateway`; `credential-broker` will have its own package for connection credentials. `gateway.Credentials` (the port) and `resolver.Credentials` (its adapter) keep their names |
| O-5 | `vault.DataKeySource` is exported so that the white-box tests of `credentials` run over a real unsealer. Accept an exported seam whose production use is the kernel's own? | Yes (D-6): the alternative is a fake unsealer in the opener's tests, which would stop T-305 from exercising the real key path. Epic 13 uses the same seam for the organization level |
| O-6 | Older ADRs, the dated threat-model reviews and restore drills, and released pages keep flat paths (D-11, D-12). Accept, with the table in ADR 0088? | Yes: they are records. The living documents (overview, security model, operations guides, reference) are rewritten |
| O-7 | The cache of opened credentials stays in the module (D-7), so "its bounded cache" of the epic is read as the cache of data keys. Accept? | Yes for 14.2; 14.3 or epic 15 moves a value cache into the kernel if the broker needs the same one |

### Maintainer decisions on the open points (2026-12-11)

| # | Decision |
|---|---|
| O-1 | Confirmed: a fourth known exception, `kernel/admin` → `llmgateway/credentials`, removed with the split of `admin` in 14.3 (D-9) |
| O-2 | Confirmed: only `certbundle` is marked internal in 14.2; the key-encryption key providers and the migrator are reconsidered in 14.3 |
| O-3 | Confirmed: a data key's lifetime counts from the start of `Unseal`; the one assertion block of T-305 changes its arithmetic, and the change is named in the pull request. The difference is one read of a credential row |
| O-4 | Confirmed: the module package is `credentials` |
| O-5 | Confirmed: `vault.DataKeySource` is exported as a test seam |
| O-6 | Confirmed: older ADRs, dated reviews and drills and released pages keep the flat paths; ADR 0088 carries the translation table |
| O-7 | Confirmed for 14.2: "its bounded cache" is the cache of data keys; a cache of opened values in the kernel is decided in 14.3 or epic 15 |
