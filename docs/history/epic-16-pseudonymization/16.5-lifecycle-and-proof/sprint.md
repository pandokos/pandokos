---
id: SPRINT-16.5
title: Lifecycle and proof
epic: EPIC-16
release: v0.7
status: done
design: accepted 2026-12-24
---

# Sprint 16.5 — Lifecycle and proof

- Epic: [16 — Pseudonymization](../epic.md), section 16.5
- Implementation plan: [plan.md](plan.md)
- Decided already and not reopened here: the accepted
  [pseudonymization proposal](../../../../planning/proposals/pseudonymization-high-level-design.md), S-1 to S-15, and the
  designs of sprints 16.1 to 16.4. "S-n" refers to the proposal; "§n" alone to this document; "16.2 §n" to the
  design of that sprint.
- Base: 16.1 to 16.3 are on `main`. 16.4 is being built: 16.4a (the pseudonymized call) in part, 16.4b (the text
  export) after it. This design was read on the branch of 16.4 at commit `6c2cd49`.
- **Accepted on 2026-12-24.** The maintainer answered the two points that the design had left open, the same
  day (§11): **O-1**, the values of the vault are in the export of a tenant only on request; **O-2**, with a
  permission of its own, `pseudonymization:export`, held by `owner` and `tenant-admin` only. O-3 was decided: the
  application tells the model how to write the tokens.
- The design was corrected after a review (§11.1): three blocking points, ten important, four minor.
- Risk class: **high** for one part (an operation that returns every value of a vault in clear, §6.2), **low**
  for the rest: tests, two commands that measure, and documents. Product code: two export kinds; for §6.2 one
  operation, one permission, three kinds, one member of `tenantexport.Kind`, and a streamed answer to a `POST`.
  No migration, table, metric or image.
- Records: **new ADR 0107**, "The proof of pseudonymization, and the vault in a tenant's export".
- **Two pull requests** (§2): **16.5a, lifecycle**, which needs nothing of 16.4, and **16.5b, proof**, after
  16.4b is merged. **16.5c, the vault on request** (§6.2), follows the answers to O-1 and O-2.

## 1. Outcome

After this sprint everything an agent can do for the epic is done. What is left is listed, by name, as the
maintainer's (§6.11).

- **A tenant's export holds its policies and their bindings** (§6.1). **On request it holds the vault too**
  (§6.2): the settings, the scopes and the values. Without the request nothing of the vault is in it. A tenant
  that keeps texts with tokens restores them, or exports the vault, before its deletion. **PSN-10 is complete with
  §6.2.**
- **Deletion and the move are proved through the built binary**, not only on the database (§6.3, §6.4). Nothing is
  built for them: 16.2 and 16.3 built it.
- **The restore drill holds a vault.** Today it holds none: finding F-41 of the last threat model review over
  again (§6.5).
- **One canary of personal values goes through the whole product** (§6.6): every kind of value in every place of a
  request, with the outcome written first; every output searched after decoding it; two versions, three replicas
  and a written list of failures. This is the proof that matters.
- **The official SDKs read protected answers**, whole and streamed, with a token cut at every position (§6.7).
- **Two measures are ready for the maintainer to run with one command each**: the count of altered tokens with
  real models, under a cap in dollars (§6.8), and the budgets on the reference server (§6.9). Their criteria are
  written here, before any result. **Their results are not part of this sprint.**
- **The documentation states the limits** (PSN-11), the places of a request that stay in clear included, and a
  guide for the application that marks its texts exists (§6.10).

## 2. Scope

### Who can do what

| | Kind | What is in it |
|---|---|---|
| (a) | **An agent, alone, now** | The two export kinds; the proofs of deletion, move and restore through the binary; the canary; the SDK tests with the fake provider; the command, corpus, seeds and judge of (b), proved without a key; the target of (c); the documents |
| (b) | **Needs real model keys and money** | The count of altered tokens on the product (§6.8). The maintainer gives two keys and runs one command. Cap: **5 dollars for Anthropic, 3 for OpenAI**, new money |
| (c) | **Needs the reference server, or a machine that runs nothing else** | The budgets that earlier sprints missed or could not judge on a loaded machine (§6.9). The maintainer runs one command there |
| (d) | **Only the maintainer** | the wording of PSN-10 and PSN-12; the visibility of the package of the second image; the release candidate and the release; the review record of the threat model; the acceptance of the ADRs; closing the epic (§6.11) |

### In scope, first pull request (16.5a, lifecycle)

1. Two kinds of the tenant export (§6.1).
2. The proofs of deletion (§6.3), move (§6.4) and restore (§6.5) through the binary.
3. The package of the canary, and its rows that need no gateway (§6.6).
4. `make budget` (§6.9); the corpus, seeds and judge of the live measure (§6.8).

### In scope, second pull request (16.5b, proof)

5. The rows of the canary that need the gateway and the text export; replicas, versions, failures.
6. The SDK tests (§6.7); the live measure through the product.
7. The documents (§6.10), ADR 0107, the table of R7 (§12).

### Not in scope, and said so that nobody looks for it

- **Anything of deletion, move, recovery after a lost key or retention.** They exist and have their tests (§4).
- **An import of a tenant export** (ADR 0069: the export is not importable).
- **The content of a policy in the tenant export.** It is in the declarative document, for a caller that may write
  policies (16.3, §18); `pandokos apply` puts it back.
- **A new instrument, configuration key, table or migration**, and, outside §6.2, a new operation or permission.
- **The Go SDK of Anthropic**, which `test/sdk` does not have (16.4 §18).
- **The canary in a Kubernetes cluster**: the job `kind` builds no recognizer image. Said in the guide as not
  proved.
- **Core files and swap.** A value that a process holds in memory can be in them. Not proved; the guide says to
  turn core files off and to encrypt swap.
- **The review record of the threat model** for v0.7 and the rows of the module in the table of threats: written
  at the release by someone who did not write the code. This sprint hands that review the tables of §6.6.
- **Closing the epic.**

## 3. Requirements claimed

| ID | What this sprint does for it |
|---|---|
| PSN-10 | Complete. Policies and bindings are in the export; the values of the vault are in it on request (§6.2). Deletion and move, built by 16.2 and 16.3, are proved through the binary |
| PSN-11 | Every sentence of the requirement has its place in the guide (§6.10) |
| PSN-09 | "Canary tests plant personal values and search every output for them": the outputs no earlier test searches (§4), across versions, replicas and failures. One limit is found and stated (§6.6, F-5) |
| PSN-08 | "backups included": the drill proves what a backup still opens after an erasure, and that it opens nothing after a deletion **once the version of the key-encryption key is destroyed** |
| PSN-07, R7 | "through the official SDKs", "with tokens split across events": with the fake provider |
| PSN-12 | The budget on the reference server: the command and the criterion. **The result is open: maintainer** |
| X-4 | "Left: the count on the product (16.5)": the program, the corpus, the criterion and the cap. **The count is open: maintainer** |

## 4. What exists, counted on the code

Read on commit `b5c7515` and again on `6c2cd49`. "Missing" means that no file of the directory named holds it.

| What | Where it is | What is missing |
|---|---|---|
| **Export kinds** of the module | `internal/modules/pseudonymization/module.go:52` returns `nil` | **Everything.** The tenant export holds nothing of the module |
| The operations an export can read | `listPolicies` (`admin.v1.yaml:6652`, `pseudonymization_policy:read`), `listPolicyBindings` (`:6747`, the same), `listScopes` (`:6592`, `pseudonymization:manage`), `getPseudonymizationSettings` (`:6612`, `manage`) | **No operation reads the tokens of a scope or their values.** `describeScope` answers counts (`:11567`) |
| The content of a policy outside the database | The declarative document: `psdeclare/sections.go:57-59` | Nothing |
| **Deletion** | `psstore.EraseTenant` in the module's lifecycle (`module.go:54`); the eight tables in `test/isolation/erasure_test.go:50-52`; T-1955 and T-2005 on the database (`test/pseudonymization/lifecycle_db_test.go:85`, `:388`) | A proof through the stages of the binary: `test/e2e` names the module only in the list of migrations (`e2e_test.go:872-885`). The model is `connection_deletion_test.go:34` |
| **Move** | Eight tables as records, orders 71 to 78, with their columns and `CheckSecrets` (`lifecycle.go:13-89`); T-1956, T-2005 on the database (`lifecycle_db_test.go:144`, `:421`) | A proof through the commands between two cells: nothing in `test/cells` names the module. 16.3 did it once by hand (16.3 §18). The model is `connections_test.go:147` |
| Recovery after a lost key; retention | `deploy/postgres/recover-lost-kek.sql`, T-1958, T-2006 (`lifecycle_db_test.go:351`, `:579`); `retention.go`, T-1957 (`:308`) | Nothing |
| **The restore drill** | `test/drill`: 23 files | **No file names the module.** For the broker this was finding F-41, closed by `test/drill/broker.go` (381 lines) |
| **Canary, direct API** | T-1951, T-1952, T-2004 in one process on the database (`test/pseudonymization/canary_db_test.go:127`, `:150`, `:314`) | The built binary and what it writes outside the database |
| **Canary, gateway** | T-2050 in one process with a fake port (`gateway/protection_path_test.go:378`); T-2024 for the request, one value in each leaf (`family/*/protect_canary_test.go`) | The same |
| **Canaries of the product** | The suites scan every output of every command and process for **secrets** through `instance.Canaries` (`test/instance/canaries.go:16-79`): `e2e`, `topology` (`split_canary_test.go:15`), `replicas` (`replicas_canary_test.go:16`), `upgrade` (`canary_test.go:15`), `drill` (`dump_test.go:14`, `assert_test.go:125`), `cells` (`silo_test.go:334`), `compose`, `kind` | **None plants a personal value.** The search is for the secret alone in four forms (`testutil.go:273`): a value inside a larger encoded body is missed |
| **SDK tests** | `test/sdk` (Go), `test/sdk/python`, `test/sdk/ts`, three CI jobs (`ci.yml:235`, `:457`, `:476`) | Every gateway of these tests is built with `NoPseudonymizer` (`sdk_test.go:91`, `bound_token_test.go:110`) |
| Measures with real models | `experiments/pseudonymization/models_api.py` with a ledger and a cap (`wire.py:29-55`) | It calls the provider directly with tokens it writes itself. Spent: 4.29 of 5 dollars and 1.93 of 2 (`README.md:309`) |
| Budgets | The programs assert only with `PANDOKOS_TEST_BUDGET=enforce`: `test/recognizer/budget_test.go:175` (T-1899), `test/pseudonymization/budget_db_test.go:32` (T-1961) and `:112` (T-2011), `auditload_test.go:40` (T-1962) | One command and a check that the machine is quiet. Every figure so far is of a loaded machine (16.2 §13: load 6 to 8 on 4 cores) |
| Documents | The guide of the module (735 lines), of the recognizer (279), dates of birth (`pseudonymization.md:615-623`) | What the provider sees; the vault in the guides of export, deletion and backups (`backup-and-restore.md:349` is the one line); the guide for an application |

**The size that follows.** Product code: about 40 lines. Tests and test code: about 3,000 lines. Documents: one
new guide, one ADR, edits of seven guides.

## 5. Repository layout

In the module: `export.go` (new: two kinds). Tests: `test/personal` (new: the values, the decoding search, the
tables, the scenario), and files in `test/e2e`, `test/cells`, `test/drill`, `test/topology`, `test/replicas`,
`test/upgrade`, `test/compose`, `test/sdk`, `test/fakeprovider`. The live measure: `test/live` (new, build tag
`live`). One target in the `Makefile` for the budgets and one for the live measure.

## 6. Architecture

### 6.1 The tenant export

```go
// internal/modules/pseudonymization/export.go
var exportKinds = []tenantexport.Kind{
    {Name: "pseudonymization_policy", File: "pseudonymization_policies.ndjson", Def: "pseudonymization_policy",
        Order: 190, List: "listPolicies"},
    {Name: "pseudonymization_binding", File: "pseudonymization_bindings.ndjson", Def: "pseudonymization_binding",
        Order: 200, List: "listPolicyBindings"},
}
```

- **Both are plain list kinds**, as the two of the broker (`credentialbroker/export.go:9-12`): the writer pages
  the operation (`tenantexport/writer.go:167-196`) and the schema of a line is the `items` of its answer
  (`apigen/exportschema.go:28-33`). The orders follow the broker's last, 180.
- **A policy is there without its content**: name, kinds, the three settings, exempt models, the counts of
  patterns, terms and allowed values, `content_lost`, version, bound accounts (`admin.v1.yaml:11266-11286`). The
  terms and expressions are not: they can be personal data, and reading them needs
  `pseudonymization_policy:write`. **So the tenant export alone does not rebuild a policy**: the content leaves
  with `pandokos export`, the declarative document, by a caller that may write policies. The guide of the
  export says it.
- **They need `pseudonymization_policy:read`**, which `auditor` holds and `read-only` gets by its name
  (`authz/roles.go:150`). **A custom role made for the export in v0.6 does not hold it**: a `403` on one kind
  fails the whole export (`writer.go:147-152`), so such a role must gain the permission at the upgrade. The
  release page says it under "What changes for you".
- **The scopes are not here.** Listing them needs `pseudonymization:manage`, the permission that erases (16.2
  §5.12). A kind that needs it in every export would make every export key a key that can erase.
- The format version stays 1: an added file is an addition (ADR 0069, decision 4).

### 6.2 The vault in the export, on request (O-1, O-2)

**The question the epic leaves here**: in what form the export carries the values of the vault (PSN-10).

**The answer: the values in clear, only when asked**, with a permission of their own and audit.

```
pandokos tenant-export --tenant 8a1f0c2e-… --out ./export --with vault
```

- **Without `--with vault` nothing changes**: the two files of §6.1, no scope, no token, no value, and no
  permission that the export did not need before.
- **With it, three more files:**

| Kind | File | Order | What a line is | Needs |
|---|---|---|---|---|
| `pseudonymization_settings` | `pseudonymization_settings.json` | 210 | the answer of `getPseudonymizationSettings` | `pseudonymization:manage` |
| `pseudonymization_scope` | `pseudonymization_scopes.ndjson` | 220 | an item of `listScopes`: retired and erased scopes included | `pseudonymization:manage` |
| `pseudonymization_value` | `pseudonymization_values.ndjson` | 230 | one token of one scope with its value | `pseudonymization:export` |

- **A kind written on request is one member of the kernel**: `tenantexport.Kind` gets `Option` (a word; empty for
  a kind that every export writes), `tenantexport.Options` gets `With`, and the writer leaves out a kind whose
  option was not asked. `--with` with a name that no kind has is refused before any request, with the names that
  exist. The manifest lists the files written, so it shows whether the vault is in an export. Amends ADR 0069.
- **The permission** `pseudonymization:export`: scope tenant, no built-in role names it, so `owner` and
  `tenant-admin` hold it and no other; a support action never gives it. Amends ADR 0103.
- **The operation**: `POST /v1/tenants/{tenant}/pseudonymization/values/export`, `exportVaultValues`, the body
  `{"scopes": [...]}` (1 to 100 names; left out means every scope), the answer `application/x-ndjson`. A `POST`
  because a scope name must not be in an address. A line: `scope_id`, `scope`, `token` (with its brackets,
  labels in English; a token of a person is its words, a line each), `kind`, `value`, `people` (the declared
  people that hold the value: `id`, `number`, `active`), `created_at`, `last_used_on`.
- **A value is what `restoreTexts` gives for that token alone.** T-2079 compares the two for every token.
- **Scope by scope, in the order of `listScopes`; inside a scope, in pieces of at most 200 tokens.** For each
  piece, in one transaction of the tenant: the tenant is still active; the tokens are read; one audit row is
  written (action `pseudonymization.export`, resource `pseudonymization_scope`, the tokens and their count, never
  a value); the transaction commits. Only then are the values opened and the lines written. **No value leaves
  that the log does not hold.** A row that cannot be written ends the stream before the values of its piece.
- **It is not a use**: no `last_used_on` is written, so the retention removes what it would have removed.
- **A tenant that is suspended or being deleted** is refused. One that stops being active while a stream runs ends
  it with an error: a vault that the deletion empties never reads as an export that is whole.
- **A stream that fails** is cut, as the two existing streams are; the command fails and leaves `DIR.partial`
  without a manifest, which is what says that the export is not complete. A refusal for the permission comes
  before the first byte of the answer, and no value and no row of audit precede it.
- **The command** prints, with `--with vault`, one line on the error output: the files named hold personal values
  in clear. The files are `0600` in a directory `0700`, from their creation. It asks for the values with no limit
  of time on the answer as a whole: the client of the other commands gives up after 30 seconds.
- **What it costs**: one row of audit for each scope, and one more for each further 200 tokens of it. The server
  ends a stream after 15 minutes, as every stream, so the command asks for the scopes of one page of `listScopes`,
  at most 100, with each request, and gives up when it receives nothing for two minutes. A piece that finds the head
  of the audit log busy is tried again, five times in all. A revoked key is refused at the next request. (Changed
  after the review, 2026-12-24.)
- **No new instrument**: the request is counted by M93 and M94 with the operation `export`.
- The settings of 16.4b hold the address and the sealed headers of the text export: the file of the settings is
  the answer of `getPseudonymizationSettings`, which whoever merges 16.4b reads again (part G): no sealed header
  may be in it.

**What it changes outside the module**, beyond the one member: the generator of the API and its client learn a
streamed answer to a `POST` with a body (so far only to a `GET`).

### 6.3 Deletion: nothing to build, one proof

T-2083, in `test/e2e`, on the model of the broker's (`connection_deletion_test.go:34`). A tenant with a vault of
every shape (declared people, a retired scope and its successor, a similar word, entries of kind `text`, a scope
erased whole), two policies with content, a binding and an exempt account is deleted through its stages **by the
binary**. Then:

- no table of the module holds a row of it; the list of tables is read from the module (`Tables()`), so a table
  that 16.4 adds is in the test without an edit;
- **a sealed value copied from the database before the deletion does not open afterwards**: the data key is gone;
- another tenant of the same organization still protects and restores, and its tokens are unchanged;
- the completion record exists, and the outputs of the stages are searched for the planted values (§6.6).

In the second pull request the same test also holds what a protected call leaves: the rows of the days of exempt
traffic (16.4, migration 0042) and the setting of the text export (0044).

### 6.4 The move: nothing to build, one proof

T-2084, in `test/cells`, on the model of `connections_test.go:147`. An organization with two tenants, each with
a vault as in §6.3 and policies with bindings, is moved between two cells with the five commands of
`organization-move`. At the destination, **with no write to the vault or to a policy**:

- `restore` gives the values for tokens issued at the source, for a live scope and for a retired one;
- `protect` of a value the scope knew gives its old token, and a new value gets the next number: no number of the
  source is issued twice;
- the policy applies to its bound account and the exempt account is exempt (`getAccountPolicy`);
- a bundle with one changed byte in an entry, and one with a changed byte in a policy, are refused by `rewrap`
  with a message that quotes nothing;
- the source, after `release`, holds no row of the organization's tenants.

In the second pull request: a call through the gateway of the destination by the bound account is protected and
restored; the import is refused on a destination whose upgrade is not complete (16.4 §9, through the command).

### 6.5 Backups: the drill holds a vault

`test/drill/personal.go`, the module's part of the worlds of the drill, as `broker.go` is the broker's: every
tenant has a scope with a declared person and values, a retired scope, a policy with terms and a bound account,
all written before the first backup. `assertRestored` (`assert_test.go:24-33`) gets a ninth point. T-2085:

1. **After each kind of restore** (the logical dump, the physical backup, the point in time): the tokens issued
   before the backup restore to their values; the policy applies; a new value gets the next number.
2. **Erasure and a backup, as the guide says it.** A person erased after backup B1 is gone from the running
   database. In the restore of B1 that person's tokens restore again. This is the behaviour the guide states
   ("it is not cryptographic erasure", `pseudonymization.md:417-423`); the test holds the sentence to the
   product. **The operator must erase again, and the restored database cannot say what**: the audit rows of
   those erasures are restored away with everything else, and the module sends no event. The guide names the
   one source there is: the list the application keeps of the erasures it asked for. An audit export kept
   outside the backup tells that an erasure happened, in which scope and how many entries, never of whom.
3. **Deletion and a backup.** A restored backup holds the tenant's wrapped data key. So a value of a deleted
   tenant stops opening **only after the version of the key-encryption key of that time is destroyed** (VLT-11);
   before that the backup opens it, and the guide says so. T-2085 proves both halves if the drill can destroy a
   version in its key service, which part A reads. **If it cannot, the row of PSN-08 in §12 says "after a
   deletion: not proved"**, and nothing on the database stands in for it.
4. **The backups hold no value in clear** (§6.6, row 13).

The recovery after a lost key is not run again here: T-1958 and T-2006 hold it.

### 6.6 The canary of personal values

**The claim** (PSN-09, R7): no personal value is in any log, metric, trace, event or audit record. **The proof**:
invented values are sent through every path that takes one; then everything the product wrote, anywhere, is
decoded and searched.

Earlier sprints proved this for parts, each in one process (§4). What is new here is the **whole product**: the
built binary in its roles, the files it leaves, two versions, three replicas, and failures.

#### So that the canary can see

- **Every process runs with `PANDOKOS_LOG_LEVEL=debug` and samples every trace.** The lines of level debug exist,
  and a search of logs at the default level would not read them.
- **The values hold what encodings change**: an accent, an apostrophe, a space, `+` and `@` (a surname such as
  `D'Ànvèr Qoli`, an address `nome+qz@…`). With letters and digits alone the JSON, `\u`, HTML and percent forms
  are the plain form, and nothing would be proved. `test/personal` builds them at run time from parts, so that
  no file of the repository holds one.
- **The output is decoded, and one canonical needle is searched.** The search does not list the forms a value
  could have: it takes the bytes of an output and produces every reading of them, again on each result until
  nothing new comes — JSON strings and `\uXXXX`, percent, HTML entities, **every run of base64 (both alphabets)
  and of hexadecimal, at any offset**, gzip, Unicode normal forms, case — and searches each reading for the
  value in its canonical form (folded case, normal form, and for a phone or an IBAN the digits and letters
  alone). Each word of a name is searched alone too.
- **Values are unique for each tenant and each scope.** So a value of one scope found in the answer of another,
  or of another tenant, is seen.
- **Every output has a control and a planted leak, and both must be found.** The control is something the
  product itself writes there in this run (the request identifier in a log line): the output was collected and is
  of now. The leak is a value **of the same shape as a personal value**, sent on a way that is allowed to reach
  that output (the display name of a tenant, the name of an account, a `User-Agent`, a metadata header, a scope
  name): the search reads the format. Where no such way exists, the leak is written by the test into the
  collected bytes in the output's own encoding, and the table says which outputs those are. A search that misses
  either fails.

#### What a request holds, and what is expected: written before the run

The places are those of 16.4 §6.4. In each place the scenario plants two values of every kind the policy
protects: **K**, which the scope or the policy knows (a declared person, a term, a checked pattern), and **N**, a
name that only the recognizer finds. Each planted value is its own, so the search knows where it came from.

| # | Place of the request | K | N |
|---|---|---|---|
| Q-1 | Text: the content of a message, the system text, `instructions`, the input and the output of a tool, the queries and results of the item types of 16.4 §6.4 | token | token |
| Q-2 | `user`, `metadata.user_id`, `safety_identifier`, `prompt_cache_key`, the values of the body's `metadata` | token (mode `marked`: inside a marker only, else P-5) | the same |
| Q-3 | The name of a participant (`messages[].name`, `input[].name`) | refused | **clear: C-1** |
| Q-4 | A reasoning block that can be read (no signature) | refused (mode `marked`: **clear: C-2**) | **clear: C-2** |
| Q-5 | A reasoning block with a signature or encrypted | **clear: C-3** | **clear: C-3** |
| Q-6 | The definition of a tool and its schema, `tool_choice`, `response_format`, `text.format` | **clear: C-4** | **clear: C-4** |
| Q-7 | `mcp_servers` and the connectors of a tool | **clear: C-5** | **clear: C-5** |
| Q-8 | A key of `metadata`, of any form; a key of a JSON document that a tool is given (mode `marked`: inside a marker only) | **a key of `metadata`: C-6; a key of a document: token** | the same |
| Q-9 | A member name of another form that no table chooses, of the body or of a turn (not a key of `metadata` or of a document) | refused | refused |
| Q-10 | A metadata header (`X-Pandokos-Metadata-*`) | refused | **clear: C-7** |
| Q-11 | In mode `marked`: inside a marker | token | token |
| Q-12 | In mode `marked`: outside every marker | **clear: P-5** | **clear: P-5** |
| Q-13 | Any place, from an exempt account or for an exempt model | **clear: P-4** | **clear: P-4** |
| Q-14 | A part that cannot be read (an image, a file) | no value is planted: refused or passed as `unreadable` says (T-2062 of 16.4) | |
| Q-15 | An identifier, or the name of a tool, a function or a server of a conversation (`tool_call_id`, `call_id`, the `id` of a block, a function name, `server_label`) | **clear: C-8** | **clear: C-8** |

"Refused" is `content_not_protectable` and nothing forwarded. Part G reads the table of 16.4 as merged and
reports a place it holds that has no row here, before the scenario is written.

**The residual: places where a value of a protected account leaves in clear by design.** They are decided by S-8,
S-13 and 16.4, not here; this table writes them down so that the canary expects them and the guide lists them.

| | What leaves in clear | Where it is then found | Decided by |
|---|---|---|---|
| C-1 | A participant's name that no list, rule or known value finds | at the provider | 16.4 §6.4 |
| C-2 | In a readable reasoning block, a name the scope does not know yet | at the provider | 16.4 §6.4; its O-1 is open |
| C-3 | Anything in a signed or encrypted reasoning block | at the provider | S-8 |
| C-4 | Anything in the definition of a tool or a schema | at the provider | S-8 |
| C-5 | Anything in `mcp_servers` and connectors | at the provider | 16.4 §6.4 |
| C-6 | A value used as a key | at the provider; in tokens-only outputs the key is unchanged | S-13 |
| C-7 | In a metadata header, a name only the recognizer knows | **the usage record, the usage export, the reports, the usage events** | 16.4 (T-2075) |
| C-8 | A value written where the request holds an identifier or a name of a tool, a function or a server | at the provider | 16.4 §6.4, structure (added 2026-12-24) |

**A residual value is expected exactly where its row says, and is a defect anywhere else.** The guide's section
"What the provider sees" lists C-1 to C-8 in these words (PSN-11).

#### Other places where a value may be

| | Place | Why |
|---|---|---|
| P-1 | What a caller gets back for its own request, when the answer is a success: a restored answer of the gateway, the answer of `restoreTexts`, of `getPolicyContent`; and the standard output of the commands that print them | It is the caller's own data. **Each is searched for every value that is not its own**: another scope's, another tenant's |
| P-3 | The request Pandokos sends to the recognizer | The recognizer reads the text; it keeps and writes nothing (16.1) |
| P-4 | What the provider receives from an exempt account or for an exempt model | S-2 |
| P-5 | In mode `marked`: the one value planted outside a marker, at the provider and in the text export | S-14, S-15 |
| P-6 | A term, an allowed value or an expression of a policy: in the answer of `getPolicyContent` and in a declarative document | 16.3 §7 |
| P-7 | The name of a scope and the identifier of a person: in their two columns, so in a dump, a backup, the write-ahead log and the statement log of PostgreSQL; in the answers of `describeScope` and `listScopes` | 16.2 §6: they must not be personal data, and the guide says so |

(P-2 is the file of the values of an export made `--with vault`.) **Every error answer is searched for every value.**
**Everywhere else a value is a defect.** In the database a value is sealed.

#### The outputs searched

| # | Output | Collected by |
|---|---|---|
| 1 | Standard output and error of every process and of every command, at level debug | `instance.Canaries`, with the decoding search |
| 2 | Spans and metrics sent over OTLP to the operator's collector; `/metrics` of every process | `test/otlptest`; the scrape |
| 3 | Usage records: the ledger, the usage export, the reports, the usage events | the administration API; the database |
| 4 | Audit rows of the tenant, of its organization and of the platform; the audit export | the same |
| 5 | Events: the log, a delivery to a webhook, the event export | a destination of the test |
| 6 | The counter store: every key and value | a dump of the Valkey of the test |
| 7 | The tenant export | the files |
| 8 | A declarative export by a caller that may not read a content; the output of `apply` and of a plan | the command |
| 9 | The text export (16.4b), **in mode `all` and in mode `marked`**: tokens, never a value but P-5, never the code of a marker | an OTLP destination of the test |
| 10 | What the provider receives from a protected account, **in both modes** | the fake provider keeps every body and header |
| 11 | Error answers of every listener: the error body of each family, the event of an error in a stream, headers; the HTML pages of sign-in and of a consent; `404` and `405` | the scenario's bad requests |
| 12 | Every column of every table, as text and as bytes | T-1951's search (`canary_db_test.go:100-124`), on the whole schema |
| 13 | The logical dump, read through `pg_restore`; **the physical backup and the write-ahead log, read by restoring them** and searching every column (row 12) on the restored server | the drill |
| 14 | **The statement log of PostgreSQL with every statement and its parameters at full length, on the database of the scenario** and on the drill's; `pg_stat_statements` | the server of the test |
| 15 | The recognizer: its log, `/v1/info`, the health routes and the `404` (it serves no `/metrics`) | the Compose test with the built image |
| 16 | The bundle of a move, and the outputs of the five commands | `test/cells` |
| 17 | `/healthz` and `/readyz` | the scenario |
| 18 | What the key service receives | the requests the fake keeps (`transittest/server.go:220`) |
| 19 | The goroutine dump of a process that gets `SIGQUIT` | the failures below |
| 20 | An export with the vault but for its files of values (P-2) and of scopes (names, P-7, searched for personal values apart): the other files, both outputs of the command, a refusal of the operation (added 2026-12-24) | the command; the administration API |

**Why row 13 restores.** A row over about 2 kB is compressed by PostgreSQL in its files and in the write-ahead
log: a search of the raw bytes finds a short control and misses a long value. The raw search of today
(`assert_test.go:125-146`) stays for secrets; for personal values the backup is restored and its columns are
read. **Limit, stated in the table of the guide**: the bytes of the write-ahead log that no restore replays are
searched raw only.

**Row 14 on the database of the scenario** means the server the suite uses: where its log cannot be read (part A
says), T-2087 starts a server of its own, as the drill does.

T-R190 holds that every row has a collector, a control and a leak in at least one suite, and that the tables of
the guide are these.

#### The scenario

One function of `test/personal`, called by every suite, with the test's own client:

- **the direct API** (first pull request): every operation that takes a value, the refused ones included, as
  T-1951 plants them (`canary_db_test.go:40-75`), for two tenants and two scopes each; the commands
  `pandokos pseudonymization protect` and `restore`;
- **the gateway** (second pull request): the table Q-1 to Q-13 for each of the five operations where the place
  exists, whole and streamed, with a scope and without, in both modes;
- **values in the wrong place**: in a path, in a query, in the scope header, next to the byte where a body stops
  being JSON.

#### Across versions, replicas and failures

| Where | What runs | Suite |
|---|---|---|
| **One installation in its three roles** | The whole scenario; outputs 1 to 12, 14, 17 and 18 | `test/topology` (T-2087), every pull request |
| **Three replicas** | The scenario spread over the replicas; a binding set through one protects a call at another; two replicas protect the same new value of one scope at the same moment and give one token | `test/replicas` (T-2088) |
| **Two versions** | The previous release serving beside this one during a rolling upgrade: its outputs hold no value, and it serves no bound account (the gate of 16.4 §9). After `upgrade complete`, the scenario. Then the binaries of the next schema (`make next-binary`) read the vault this release wrote | `test/upgrade` (T-2090) |
| **Backups and dumps** | Outputs 13 and 14 | `test/drill` (T-2085, T-2091) |
| **The built images** | The scenario through Compose with the recognizer's image and the observability stack: outputs 2 and 15 as a real collector and a real recognizer hold them | `test/compose`, job `recognizer` (T-2092) |
| **A move** | Output 16 | `test/cells` (T-2084) |

**The failures**, each made from outside the product while the scenario runs, each followed by the whole search
(T-2089). No switch for tests is added to the product.

| # | Failure | Beside the search, what must hold |
|---|---|---|
| F-1 | The key service refuses to open a data key | `protection_unavailable`; the provider received nothing |
| F-2 | The database goes away in the middle of a call, and comes back | the same; no half-written scope |
| F-3 | The recognizer is down, slow, answers bytes that are no answer, **echoes its request in an error** | the echo reaches no log |
| F-4 | The provider answers an error whose body repeats the prompt; cuts a stream at each event; hangs | the body it repeats holds tokens; what the caller got is restored or is tokens, never a value of another scope |
| F-5 | **A process gets `SIGQUIT`** in the middle of a protected stream; **a replica is killed** in the middle of one | output 19 holds no value. For the kill: see the limit below |
| F-6 | The audit row of a restoration cannot be written | a whole answer is not delivered; a stream is marked in its usage record (16.4 §6.13) |
| F-7 | The destination of the text export is down, refused by the egress guard, **or answers an error that repeats what it received** | the call's answer is unchanged; nothing of the text, tokens included, is in the operator's log or telemetry |

A panic in a handler is not made on the binary: it cannot be without a switch in the product. It stays where it
is proved, in one process (T-1952, T-2050). A counter store that is away and a client that goes away are 16.4's
tests and are not repeated.

**A limit found by the design, against PSN-09.** PSN-09 says that every restoration is audited. For a stream the
audit row is written when the stream ends (16.4 §6.13). **A process killed in the middle of a stream has given
its caller restored values, and has written no row.** T-2089 holds what is true: the values the caller received
before the kill, no audit row, no usage record that says "restored". The guide states it in the section on
audit, and the release page lists it. Whether to close it (a row before the first restored byte) is not this
sprint's: it is handed to 16.4 and to the maintainer in §14.

**The criterion, written before any run**: in every suite, **every planted value has the outcome of its row
(token, refused, or clear in the places its row names); no value is found in any output outside P-1 to P-7 and
C-1 to C-8; every control and every leak is found**. A value that is found is a defect, corrected before the
sprint closes. No output and no value is taken out of the search to make a run pass: a new exception is a new
row, and only the maintainer adds one.

### 6.7 The official SDKs

The suites and the jobs exist (§4); what they lack is a protected account and a provider that answers with
tokens.

- **A model of the fake provider that copies tokens**, `fake-tokens`: it reads the tokens of the request it
  received and writes an answer that uses them, as text and as the arguments of a tool. A control header of the
  test says where to cut: each token cut in two events at every position, then one character an event; a token
  with spaces next to its brackets; a token without brackets in arguments; a token never issued and one with a
  changed number.
- **The gateway of the SDK suites gets the real port** over a module with the fake recognizer, and one protected
  account beside the accounts of today. Every assertion of today stays.
- **What each SDK must read** (T-2093 Go, T-2094 Python, T-2095 TypeScript), for `chat.completions`, `responses`
  and `messages` (the last without the Go SDK): the restored text, whole and streamed, equal for every cut; the
  restored arguments of a tool, valid JSON; the member that reports the tokens not restored; a history of 50
  messages; each of the five refusals as the SDK's own error type.

No SDK is run against a real provider in this sprint.

### 6.8 The measure with real models (kind b)

**No agent runs this with a key.** The agent builds and proves the program without one; the maintainer runs it.
(As built this changed on 2026-12-24: see §16.)

**The question** (X-4, "Left: the count on the product"): when real models answer through the product, how often
does an answer come back with a token that was not restored?

**The program**: `test/live`, Go, build tag `live`, never in CI (no workflow holds a provider key). It starts the
product from the tree, **declares the people of each case** in the scope, so that a miss of detection is not
counted as a fault of the model, sends each case through the gateway with a protected account, and judges what
came back. The instructions of every case hold the sentence of O-3.

**The corpus**: `test/live/corpus/*.jsonl`, written once by `experiments/pseudonymization/models_api.py` with a
new option that prints its cases in clear and calls nobody. **Seeds from 2000 on** (`--start 2000`): none was
used before (the experiments used 0 to 21, 16, 100 to under 1000, and 1632 to 1639). The files and their SHA-256
are committed before the first run and not changed after it. Every name and value is invented.

**The criterion, written before any result, per arm and per model as X-4.** The unit is an answer.

| Arm | Answers for each model | Passes when |
|---|---|---|
| Prose, half streamed | 600 | **at most 2 altered** (under 0.5%, the threshold of X-4) |
| Tools, half streamed | 600 | **at most 2 altered** |

- **Altered**: an answer in which the product reports a token it did not restore, **or** in which a judge that
  knows nothing of the product finds a token, with or without its brackets, in what the caller received, **or
  that the product refused** (a refusal in this run is a fault of the product on a case that should pass: it
  counts against the arm, and is listed apart in the report).
- Models: `claude-haiku-5-5` on `messages`; `gpt-6-luna`, half on `chat.completions` and half on `responses`: the
  two of X-4. Reasoning effort medium. Four arms in all, each judged alone; the 95% interval (Wilson) is reported
  and does not decide, as in X-4.
- X-4 had, calling the provider directly: 0.2% and 0.6% in prose, 0.8% and 0% in tools. **Two of the four arms
  were over the threshold there**: a failure here is likely, and is a result.
- Long histories are not measured again: X-4 measured them and nothing of the product changes a history.
- **All the calls are made, then all are judged.** A call that fails for the network or a limit of the provider
  is made again, three times at most; an answer the provider gave is never asked again.
- **If an arm fails**, nothing is tuned on these answers. The maintainer decides: accept the figure and state it
  in the guide, or change the sentence of O-3 and measure again **on new seeds**.

**The cap: one guard.** New money, **5.00 dollars for Anthropic and 3.00 for OpenAI**, in a ledger of its own
(`local/live/spend.jsonl`). Before each call the program reserves the most the call can cost, from the size of
its body and its limit of output, and starts no call that would pass the cap (the rule of `wire.py:38-46`).
Before the first call it adds the reservations of the whole corpus and **refuses to start if the sum is over the
cap**. The prices in dollars for a million tokens are arguments of the command: this document names none. The
caps are higher than the 3 and 2 first proposed because the criterion by arm doubles the answers; the whole of
X-4, with its trials and long histories, cost 4.29 and 1.93.

**The one command:**

```
ANTHROPIC_API_KEY=… OPENAI_API_KEY=… make live PRICE_ANTHROPIC="IN OUT" PRICE_OPENAI="IN OUT"
```

It needs `make db-up`. It writes `local/live/report.md`, the answers and the ledger. **A run that stops is not
taken up again**: it is run again from the start, under what is left of the cap. The keys are read from the
environment, sealed as the credentials of the tenant, and searched for in every file the run writes. `local/` is
ignored by git.

**Proved without a key** (T-2096, every pull request): the judge on answers written by hand, right and wrong,
refused included; the ledger stops at its cap and refuses a corpus over it; the same program against
`fake-tokens` gives a report with no altered answer, and with one when the fake alters one.

### 6.9 The budgets on the reference server (kind c)

**Why it is not done by now.** Every budget of the epic was measured on a machine of four cores that other work
was using. An agent in a shared sandbox cannot settle any of them.

**The one command**, on the reference server, with `make db-up`, `make image` and `make recognizer-image` done:

```
make budget
```

It is a target of the `Makefile` and no program: it **reads the load of the machine and stops when the average
of one minute is over 0.3** (`BUDGET_FORCE=1` goes on and says so in the first line), then runs the existing
tests five times with `PANDOKOS_TEST_BUDGET=enforce` and keeps their output in `local/budget/`. The maintainer
reads the five figures of each row from it into the table of §16.

| # | Budget, at the 95th percentile | From | Program |
|---|---|---|---|
| B-1 | The recognizer's memory at its peak: 600 MB | PSN-12 | T-1899 |
| B-2 | A chat message at the recognizer: 100 ms, one after another and at one a second | PSN-12 | T-1899 |
| B-3 | 1,500 characters of new prose: 1 s | PSN-12 | T-1899 |
| B-4 | `protect` with nothing new, with three new values, `restore`, `check`, one caller: 10, 20, 15, 8 ms at 100 entries; **60, 70, 15, 8 ms at 10,000** | 16.2 §7 | T-1961 |
| B-5 | What a policy adds: 1 ms (six kinds) and 3 ms (20 patterns, 2,000 terms) on 200 characters; 30 and 500 ms on 60,000 | 16.3 §11 | T-2011 |
| B-6 | 100 restorations a second by one tenant: 25 ms; a second tenant at the same rate within 20% | 16.2 §5.14 | T-1962 |
| B-7 | `Begin` for one chat message in a known scope: 150 ms; a restored stream: under 5% more time to its last byte | 16.4 §11 | the tests of 16.4's part F, **if they assert under `enforce`** |

Every number is the one its sprint wrote; none is new. Part G reads what 16.4 left for B-7: where no test
asserts it, the row says "no program: not measured". The audit row of a protected call (16.4 §6.13) was measured
by a trial of 16.4 that is not of the product: it is not a row.

**The criterion, written before any run**: a row passes when **at least four of its five runs** are within its
budget. A row that fails is not tuned in this sprint: the maintainer decides between a correction, in a sprint
of its own, and a figure stated in the guide and in the release page, as PSN-12 lets him.

**B-4 at 10,000 entries is expected to fail.** 16.2 measured 106 to 173 ms against 60 (16.2 §13) and could not
say whether the machine or the product was over. A quiet machine answers that; it may well be the product.

An agent may run `BUDGET_FORCE=1 make budget` to see that the command works; **its figures go nowhere**.

### 6.10 The documents

**PSN-11, sentence by sentence.**

| What PSN-11 asks | Where | Today |
|---|---|---|
| Detection is not perfect; what it catches, with the measured figures; what it does not | a new section "What is measured" of `pseudonymization.md`: names and addresses by model digest (16.1 §13), the six structured kinds (16.3 §18), similar words (16.2 §13); altered tokens: "not measured on the product with real models" until §16 has the count | spread over two guides and three designs |
| Data the application does not mark reaches the provider | the new guide for applications | missing |
| Dates of birth stay in clear | `pseudonymization.md:615-623` | there |
| With a scope the provider sees the same token for the same person; without, no stable token | a new section "What the provider sees": the table of S-4, the tokens and their numbers, the length of a text, **the residual C-1 to C-8**, what is not marked, an exempt model | missing |
| It lowers the risk and does not guarantee the absence of personal data | `pseudonymization.md:8-9` | there |

**The rest.**

- **The export** (`tenant-export.md`): the two files; **the vault is in it on request**, `--with vault`, its permissions and warning; the content of a
  policy is not either and leaves with the declarative export, which needs the permission to write policies;
  the command of v0.7 against a server of v0.6 fails (§9).
- **The deletion of a tenant**: restore your texts before; after the grace period no token can be read.
- **Retention, erasure and backups**: section 9 of the guide gains what §6.5 proves, with the source for
  "erase again" and the sentence on the key version; the guide of backups gains its paragraph.
- **Audit**: the limit of §6.6 (a process killed in the middle of a stream).
- **The installation with and without the recognizer**: one table in the guide of the recognizer.
- **A guide for the application**, `docs/operations/pseudonymization-integration.md`, on the model of
  `connections-integration.md`: choosing a scope and what must not be in its name; the header; marking a text
  and what a forgotten marker does; **the sentence for the model (O-3)**, in Italian and in English; reading the
  report of tokens not restored; the five codes; what is slow; what is never restored.
- **Operations**: core files and swap (not proved, §2); the canary's tables.
- **ADR 0107**: what the canary searches and how; the places where a value may be; the vault is in the
  export on request, and how.
- **The draft of the release page**: the two files and the permission a custom export role needs; the vault is
  in the export on request; the limit on audit; a section "Open: maintainer" with the rows of §6.11.

### 6.11 What only the maintainer does (kind d)

Each is "open: maintainer" in §12 and §16, and is carried by name into the closing of the epic.

1. *(O-1 and O-2 are answered, §11.)*
2. **The wording of PSN-12 and of R7.** PSN-12 says "at least 95% of names", and the names were accepted at a
   lower end of 93.2%, under the rule "accepted if over 90%, stated as measured beside the target" (16.1, O-6).
   The requirement and the criterion of R7 still read as if 95% were met: the maintainer amends them, or the
   release page says the requirement is met in part.
3. **Run `make live`** (§6.8) and **`make budget`** on the reference server (§6.9); decide on what fails.
4. **Name the reference server** in the release page (PSN-12: "a machine the release names").
5. **A release candidate first.** The release workflow of the second image has never run (16.1 §13), and nobody
   has run the arm64 image.
6. **Make the package `pandokos-recognizer` public** after the first push.
7. **The review record of the threat model** for v0.7: the security model has no row for the recognizer
   (`security-model.md:209-211`) nor for the vault (`:713-714`).
8. **O-1 of 16.4** (a reasoning block that can be read), which decides C-2; **the limit on audit** of §6.6.
9. Accept ADR 0102 to 0107; close the epic; tag; move `test/upgrade/PREVIOUS`.

## 7. Security and privacy

| Guarantee | Held by | The test that fails without it |
|---|---|---|
| An export without `--with vault` holds no value, no token, no scope name, no term | the two kinds read two operations that hold none; the three others are not written | T-2076, T-2077, T-2078 |
| A whole vault is read only with a permission that no built-in role but `owner` and `tenant-admin` holds | §6.2, O-2 | T-2080 |
| No value leaves in an export that the audit log does not hold | the row is committed before the values are opened | T-2081 |
| An export does not keep unused entries alive | it writes no `last_used_on` | T-2079 |
| No personal value in any output of the whole product, outside the places written first | §6.6 | T-2087 to T-2092 |
| A value of another tenant or scope is in no answer | values unique for each; P-1 searched | T-2087, T-2088 |
| The search reads what it searches | a control and a leak for each output; the decoders | T-2086, T-R190 |
| A value does not come back after a deletion; from a backup, after the key version is destroyed | §6.3, §6.5 | T-2083, T-2085 |
| What a backup still opens after an erasure is what the guide says | §6.5 | T-2085 |
| A provider key of the live measure is in no file | §6.8 | T-2096 |

## 8. Failure modes

The two kinds of §6.1 are list operations that exist. A `403` on one of them, or on an operation of §6.2, fails
the export and leaves no manifest, as for every kind. §6.2 says how its stream fails.

## 9. Upgrade

No migration. An export made by the command of v0.6 against a server of v0.7 holds no file of the module, as
before. **The command of v0.7 against a server of v0.6 fails**: `listPolicies` answers `404`, and an export is
whole or is not made. The guide says to use the command of the server's version. A custom role: §6.1.

## 10. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | The tenant export holds policies and bindings always, the vault on request | a read permission stays enough for the export of every day |
| D-2 | The content of a policy stays in the declarative document | it exists, and `apply` reads it back |
| D-3 | Deletion, move and recovery get proofs and no code | §4 |
| D-4 | The canary is one scenario and its tables, called by the suites that exist | they already collect every output; none plants a value |
| D-5 | The search decodes the output and looks for one needle | a list of forms misses a value inside a larger encoded body |
| D-6 | The expected outcome of every value in every place is written first; the residual is listed | a canary that plants only where it will pass proves a choice |
| D-7 | The live measure calls through the product, with declared people, and is judged by arm and model | it measures the model, as X-4 did |
| D-8 | Budgets are judged on a quiet machine, four runs of five | a 95th percentile on a busy machine says nothing (16.2 §13) |
| D-9 | The application tells the model how to write the tokens (O-3) | the gateway writes no text of its own into a request |
| D-10 | The sprint is done when the agents' work is done; the maintainer's rows are open by name | §13 |

## 11. Open points

**O-1. Whether, and in what form, the export carries the values of the vault. Decided by the maintainer on
2026-12-24: the values, only on request.**

- *A: no value, and no scope.* A text kept with tokens is lost at deletion if somebody forgot.
- *B: the values always.* Every export of every day writes a file with every personal value, and needs the
  permission to read them.
- ***C: the values on request*** (§6.2), with a permission and an audit row of their own. One member of the
  kernel. **Chosen.**
- *C2: as C, by a command of the module.* No change of the kernel; but the writer refuses a list of kinds that
  lacks one of the kernel's (`writer.go:99-107`), so it needs a writer of its own.

**O-2. Who may read a whole vault. Decided by the maintainer on 2026-12-24: a permission of its own.**

- ***A: `pseudonymization:export`***, held by `owner` and `tenant-admin` only. **Chosen.**
- *B: `pseudonymization:restore`.* A program that holds it to restore answers could then read every value of
  every scope in one request, without knowing one scope name.

**O-3. Who tells the model how to write the tokens. Decided: the application.** The guide gives the sentence; the
live measure uses it.

### 11.1 The review of the design (2026-12-24)

A reviewer looked for what is wrong with the design at commit `1fbf06d`. For each point: what was asked, what was
checked, and what changed.

| # | Asked | Checked | Changed, and why it holds |
|---|---|---|---|
| B1 | "No value at the provider" is false by 16.4's own design: tool definitions, `mcp_servers`, participants' names, reasoning and keys leave in clear, and a name only the recognizer knows in a metadata header reaches the usage record | true: 16.4 §6.4 (`sprint.md:315-400` there) says each | §6.6: the table Q-1 to Q-14 with the outcome for a known value and for a name only the recognizer finds, written first; the residual C-1 to C-8; the guide lists it (§6.10). Part G compares with 16.4 as merged |
| B2 | Without the vault's export 16.5a cannot merge and say "the export, in full" | true: tests, documents and rows of the first pull request named the operation | §1, §2, §3, §6.2: the vault is not built and not claimed; PSN-10 in part and open; the guides and the release page say "restore your texts before a deletion"; 16.5c only with a yes |
| B3 | The canary can pass without seeing: no log level, values of letters alone, base64 searched for the value alone | true: debug lines exist; `testutil.SecretForms` (`testutil.go:273`) encodes the secret alone | §6.6, "So that the canary can see": debug and every trace; values with an accent, an apostrophe, a space, `+`, `@`; the output decoded at any offset and one needle; a control and a leak for each output. T-2086 |
| I4 | One set of values for all; answers not searched | true | values unique for each tenant and scope; P-1 searched for every value not its own; every error body searched |
| I5 | Rows 9 and 10 only in mode `all` | true | both modes; one distinct value outside a marker is P-5; the code of a marker is searched |
| I6 | The statement log of PostgreSQL only in the drill | true | row 14 on the database of the scenario too |
| I7 | A long value is compressed in a base backup and the log, and a raw search misses it | true of PostgreSQL's storage; the raw search is `assert_test.go:125-146` | row 13: the backup is restored and its columns read; the limit for log bytes that no restore replays is stated |
| I8 | A panic cannot be made on the binary without a switch; a kill writes nothing; a kill in a stream has no expected result | true; 16.4 §6.13 writes the audit row at the end of a stream | F-5: `SIGQUIT` and its dump (row 19); the panic stays in one process; **the limit against PSN-09 is stated**, held by T-2089, in the guide and the release page, and handed on (§14) |
| I9 | Outputs missing: the key service, a text-export destination that echoes, the commands' own output; core files and swap | `transittest/server.go:220` keeps the requests | row 18; F-7; P-1 names the commands; core files and swap are "not proved" in §2 and the guide |
| I10 | Rows of R7 rest on runs outside the definition of done; PSN-12 still says 95% | true; 16.1 accepted 93.2% under the rule of 90% | §12, §13, §16: those rows say "open: maintainer"; the sprint is done for the agents' work; §6.11 point 2 |
| I11 | A backup opens a deleted tenant's values until the key version is destroyed; "erase again" has no source | true: the backup holds the wrapped data key; the module sends no event (`module.go:50`) | §6.5 points 2 and 3; "not proved" if the drill cannot destroy a version |
| I12 | The criterion pooled prose and tools; a refusal had no rule | X-4 judged by arm (`experiments/…/README.md:314-315`) | §6.8: 600 answers and at most 2 altered for each arm and model; a refusal counts |
| I13 | "A key that could export in v0.6 can in v0.7" holds for built-in roles only | true: `writer.go:147-152` | §6.1 and the release page |
| I14 | Answer A said "scopes and counts", and nothing would write them | true | O-1, A: nothing of the vault |
| I15 | The identifiers are taken against an unfinished 16.4 | the highest on its branch are T-2075, T-R189, M110 | reserved in the head of 16.4's plan, in the same commit as this |
| 16 | `test/budget` is over-built for one run; B-7 and B-8 name trial programs; B-4 failed by more than a machine explains | 16.2 §13: 106 to 173 ms against 60 | §6.9: a target, no program, no test; B-8 dropped, B-7 conditional; B-4 expected to fail |
| 17 | `test/live`: a second money guard, taking a run up again, the SDKs, the prompt cache | none is needed for the count | §6.8: the count alone, one guard |
| 18 | Repetitions: the branch of T-2090 that cannot run now, two failures of 16.4, the recovery in the drill, a document test that cannot fail | true | dropped; T-2097 and T-R191 are not used |
| 19 | The content of a policy is not in the tenant export: the way out needs a second command with a write permission; a v0.7 command against a v0.6 server | true: `getPolicyContent` needs `pseudonymization_policy:write` (`admin.v1.yaml:6730`) | §6.1, §9, the guide of the export |

## 12. Tests

Identifiers follow those 16.4 holds (to T-2075, T-R189, M110, ADR 0106, migration 0044). This sprint holds
**T-2076 to T-2097, T-R190 to T-R192 and ADR 0107**, written in the head of 16.4's plan. Of these, T-2078 to
T-2082 and T-R192 are of 16.5c; T-2097 and T-R191 are not used. No metric and no migration.

| ID | Kind | PR | What it proves |
|---|---|---|---|
| T-2076 | unit | a | The two kinds: names, files and orders unique in the binary; the generated schema has their definitions; no member of a line, at any depth, can hold a term, an expression, a value, a token or a scope name |
| T-2077 | api | a | The export of a tenant with policies, bindings and a full vault: the two files with every policy and binding; the manifest counts them; **no file holds a planted value, term or scope name, and no file but the audit log holds a token**; the two files need no permission of pseudonymization beyond what `auditor` holds; a key without `pseudonymization_policy:read` fails with the permission named |
| T-2078 | unit | c | A kind with an option is written only by an export that asks for it; the manifest lists what was written; `--with` with an unknown name is refused before any request and lists the names; an export without it is as before |
| T-2079 | api | c | `exportVaultValues`: every token of every scope once, in the order of §6.2; each value equals what `restoreTexts` gives for that token alone, in a scope that restores `normalized` and in one that restores `exact`; a retired scope under its own name; a scope erased whole in no line; `scopes` limits it; an unknown scope is `404` and nothing is sent; `last_used_on` is unchanged; the people of a line are those declared |
| T-2080 | api | c | Who: only `owner` and `tenant-admin`; a role with `restore` and `manage` and without `export` is refused before the first byte and writes no row; a platform principal is refused; another tenant's value is in no line; a suspended tenant and one being deleted are refused, also between two pieces; before `upgrade complete`, `409` |
| T-2081 | api | c | One row for each piece of at most 200 tokens, with the tokens and no value, **committed before the first line of the piece is written**; a row that cannot be written ends the stream with no value of its piece; a client that goes away leaves at most one row more than the pieces it read; no more than a piece is held |
| T-2082 | e2e | c | `pandokos tenant-export --with vault` by the binary: the five files of the module, `0600`; the values as the vault holds them; the warning; a key without `pseudonymization:export` fails with the permission named and leaves no directory of the export; a stream that breaks fails the command and leaves no manifest |
| T-R192 | repo | c | The references hold the operation, the permission, the audit action, the files and the flag |
| T-2083 | e2e | a, b | **Deletion** (§6.3) |
| T-2084 | cells | a, b | **The move** (§6.4) |
| T-2085 | drill | a | **Restore**: the points of §6.5 |
| T-2086 | unit | a | The search: each decoder alone and nested (a value in JSON in base64 at each of three offsets in gzip); the canonical needle for each kind; values are unique for each tenant and scope and hold the five characters; no value is a literal of the repository; a missing control fails, a missing leak fails |
| T-2087 | topo | a, b | **The canary, one installation in three roles**: the scenario; every value has the outcome of its row; outputs 1 to 12, 14, 17, 18 |
| T-2088 | repl | b | **Three replicas** (§6.6) |
| T-2089 | topo | b | **The failures** F-1 to F-7, each with the whole search; the limit of F-5 as stated |
| T-2090 | up | b | **Two versions** (§6.6) |
| T-2091 | drill | a | **Backups and dumps**: outputs 13 and 14; the two columns of P-7 are where a scope name is found, and nowhere else |
| T-2092 | compose | b | **The built images**: outputs 2 and 15 |
| T-2093 | sdk | b | The Go SDK of OpenAI on a protected account: §6.7 |
| T-2094 | sdk | b | The Python SDKs of both families |
| T-2095 | sdk | b | The TypeScript SDKs of both families |
| T-2096 | unit | a, b | The live program without a key (§6.8) |
| T-R190 | repo | a, b | Every row of the outputs has a collector, a control and a leak in a suite; every place Q and C has a planted value; the tables of the guide are those of `test/personal`; `test/live` is built by no CI job and reads a key only from the environment |

**T-2077, corrected while building** (both accepted by the coordinator):

- The first text said "a key with `auditor` makes it". `auditor` cannot make a tenant export at all: it holds neither
  `usage:read` nor `price_list:read`, which the kernel's and the gateway's files need. The test makes the export with a
  service account that holds `auditor` and a custom role with the other reads and no permission of pseudonymization.
- The first text said that no file holds a token. The audit log does, by the design of 16.2: the row of a declaration
  names the people by their tokens, and the row of a restoration the tokens restored. The test plants declarations only
  and allows `PERSON_n` in the rows `pseudonymization.register` of `audit_events.ndjson`, and nowhere else.

### Changed tests of earlier sprints

| Test | Change |
|---|---|
| The fake of the writer's tests (`tenantexport/writer_test.go:29`), `internal/cli/cli_test.go`, `test/sdk/tenant_export_test.go`, `test/e2e/tenant_export_test.go` | Answer and expect the two kinds |
| `assertRestored` (`test/drill/assert_test.go:24`) | A ninth point |
| `instance.Canaries` (`test/instance/canaries.go`) | Takes a search of `test/personal` beside the forms of a secret; nothing changes for secrets |
| The helpers that build a gateway in `test/sdk` (`sdk_test.go:91`, `bound_token_test.go:110`) | The real port, beside the accounts of today |

### The acceptance criteria of R7

| The sentence of the requirements | Held by |
|---|---|
| The personal values the policy recognises reach the provider as tokens | T-2024, T-2036 (16.4); Q-1, Q-2 of T-2087. **Outside the places C-1 to C-8** |
| The same value with the same token in every call of the same scope | T-2038 (16.4); T-2088 |
| The answer comes back with the original values, streaming included and with tokens split across events | T-2041 to T-2048 (16.4) |
| through the official SDKs | T-2093 to T-2095, with the fake provider. With real providers: not tried |
| An account without a policy sees no change | T-2028 (16.4); the assertions of today in `test/sdk` |
| A call whose protection cannot be given is refused and nothing is forwarded | T-2057 (16.4); F-1 to F-3 |
| With markers, only what the application marked is replaced | T-2026 (16.4); Q-11, Q-12 |
| The direct API protects and restores; restoring without the permission is refused | the tests of 16.2 |
| A person's entries are erased on request and their tokens are no longer restored | the tests of 16.2; T-2085 for what a backup holds |
| No personal value is in any log, metric, trace, event or audit record | T-2087 to T-2092. C-7 is the one residual in a record |
| Names and addresses are replaced, with the measured rates of the release and within its hardware budget | **Open: maintainer.** Names 93.2% under the 95% (§6.11, point 2); the budget is B-1 to B-3, not run |
| The text of a call is exported only for a protected account, with tokens, and only when enabled | T-2070 to T-2074 (16.4b); output 9 |
| The documentation states what detection does not catch | §6.10, read by the closing run |
| (PSN-10) the export | Policies and bindings: T-2076, T-2077. The vault on request: T-2078 to T-2082 |
| (X-4) altered tokens on the product | Measured (§16): all four arms pass in the third run |

## 13. Definition of done for this sprint

- Every test of §12 of the pull request passes; `make check generate-check secrets` pass; the jobs `drill`,
  `upgrade`, `sdk`, `sdk-python`, `sdk-ts` and `recognizer` are green.
- **The canary found nothing outside the places written first, with every control and leak found**, or what it
  found was corrected and is listed in §16.
- `BUDGET_FORCE=1 make budget` and the live program against the fake provider run to their end.
- **The sprint is `done` when the agents' work is done.** Every row that waits for the maintainer says "open:
  maintainer" in §12 and §16, and the closing of the epic lists them: the count of §6.8, the budgets
  of §6.9, the wording of PSN-10 and PSN-12, the limit on audit, the release.
- No migration; under `internal/kernel` only what §6.2 names.
- ADR 0107 is merged as `proposed`; the guides and the draft of the release page are current.
- The epic file keeps `status: in-progress`.

## 14. Consequences for later work

- **16.4, before it closes**: the limit on audit of a stream that is killed (§6.6). A row before the first
  restored byte would close it; that is 16.4's design and the maintainer's choice.
- **The closing of epic 16**: the rows "open: maintainer"; for KRN-06, the one member of `tenantexport.Kind` and
  the streamed `POST` of §6.2.
- **Epic 10.** The threat model gains the tables of §6.6. The canary in a cluster. The Go SDK of Anthropic.
- **Every later sprint** that adds an output of the product, or a place of a request, adds its row to the tables
  of `test/personal`; T-R190 fails otherwise.

## 15. Risks, and what was verified

### Verified while designing (2026-12-24)

- Every line of §4 and every "Checked" of §11.1, by reading the file.
- The highest identifiers on the branch of 16.4: T-2075, T-R189, M110.
- No workflow holds a provider key.
- `go test ./test/repo/` fails on the branch of 16.4 in `TestDependencies`, `TestDependabotCoverage` and
  `TestFuzzTargetsAreRun`, for files of 16.4's trials: not of this sprint, told to the coordinator.

### Not verified

- **Nothing of this sprint was built or run.**
- **16.4a is not complete and 16.4b is not begun.** The places Q, the residual, the text export and B-7 are from
  its design. Part G reads the merged code.
- Whether the drill can destroy a version of the key-encryption key (§6.5, point 3), and whether the suite of
  `test/topology` can read the log of its PostgreSQL (row 14): part A.
- How deep the decoding must go to be complete and still fast on a dump of some hundred megabytes: part B2
  measures and reports; a limit of depth is a row of T-2086, never a silent one.
- **The prices of the two models**, and so whether 2,400 answers fit the caps. The program refuses before the
  first call if they do not.
- That the seeds from 2000 give cases as hard as those of X-4: the generator is the same, the seeds are new.

### Risks

| # | Risk | What is done |
|---|---|---|
| R-1 | The canary passes because it looked at nothing | a control and a leak for every output; T-2086; T-R190 |
| R-2 | The canary finds a value late, and the sprint grows | the rows that need no gateway are in the first pull request, while 16.4 is open |
| R-3 | The residual C-1 to C-8 is larger than a reader of R7 expects | written first, in the guide and in the release page; C-2 waits for O-1 of 16.4 |
| R-4 | A tenant is deleted with texts it can no longer read | the guides and the release page say it; the export with the vault |
| R-11 | The file of an export with the vault is lost or left on a disk | on request only; a permission of its own; the warning; modes `0700` and `0600`; the guide |
| R-5 | An arm of the live measure fails | expected for two of four; no tuning; the maintainer decides |
| R-6 | A provider key leaks through the run | read from the environment only; searched in every file; `local/` not in git; no CI job |
| R-7 | A budget fails on the reference server | B-4 is expected to; not tuned here |
| R-8 | The move or the drill finds a defect of 16.2 or 16.3 | corrected in the same pull request, in a commit of its own, with the test that found it |
| R-9 | 16.4 changes after this design | part G; the second pull request starts only when 16.4b is merged |
| R-10 | The decoding search makes the suites slow | it runs once at the end of a suite over what was collected; measured by B2 |

## 16. As built

Both pull requests are built. Every row of the outputs has its suite, row 9 (the export of the text, merged from
16.4b) included, and F-7 and the export setting of T-2083 are proved.

**Open: maintainer**, every point of §6.11: the wording of PSN-12 and of R7; the arm of
the live measure that fails (below); `make budget` (on a quiet machine), not run; the name of the reference server; a release candidate; the package of the recognizer made public; the review record of the threat
model; O-1 of 16.4 and the limit on audit; the records 0102 to 0107, the closing of the epic, the tag.

What differs from this document and from the plan, or is not yet checked:

- **The corpus of the live measure** has 602 cases of prose, not 600 (14 a seed), and 480 cases of tools with 600
  answers.
- **The leaks of the canary.** Of the 13 rows that the canary of one installation judges, the leak of 7 is written by
  the test into the collected bytes, since no allowed way reaches the output: logs, telemetry, events, counter store,
  error answers, health, key service. The others, the dumps and the move are sent through the product. `pg_stat_statements`
  in the drill has a written leak too: it counts statements without their parameters.
- **A leak of the shape of a personal value** travels as the description of a service account: the name of a scope,
  which the product also keeps in clear, cannot hold an accent or an apostrophe.
- **The search** also reads a doubled quote, as PostgreSQL logs a parameter; searches a card, a tax code and a VAT
  number as their letters and digits alone, as a telephone number and an IBAN; searches a telephone number without the
  prefix of its country and an address without its punctuation; stops at five decodings; and reads an output in pieces
  of 4 MB.
- **T-R190** holds the tables of the guide to those of `test/personal`. That every place Q holds a value is asserted
  by the canary itself (`PlantGateway`), and that `test/live` reads a key only from the environment by its own tests.

**The live measure was run three times** by the session that builds the sprint, not by the maintainer as §6.8 says, with keys
and caps that the maintainer gave for it on 2026-12-24, in a detached worktree at commit `bc51b6f`. What the program
does to ask for, judge and keep the answers is the same after it; the pace and the outcome of an arm were corrected.

**Result: all four arms pass in the third run.** In the second, prose with `gpt-6-luna` failed, with 5 altered answers
where 2 are allowed. The bounds are those of the 95% interval.

| Arm | Model | Run 1: sentence 1, corpus 1 | Run 2: sentence 2, corpus 2 | Run 3: sentence 2, corpus 3 | At most 2 |
|---|---|---|---|---|---|
| prose | `claude-haiku-5-5` | 5 of 602 (0.83%) | 0 of 602 (at most 0.63%) | 1 of 602 (0.17%; 0.03% to 0.93%) | passes |
| prose | `gpt-6-luna` | 31 of 602 (5.15%) | 5 of 602 (0.83%; 0.36% to 1.93%): failed | 0 of 602 (at most 0.63%) | passes |
| tools | `claude-haiku-5-5` | 49 of 600 (8.17%) | 0 of 600 (at most 0.64%) | 0 of 600 (at most 0.64%) | passes |
| tools | `gpt-6-luna` | 1 of 289, not complete | 0 of 600 (at most 0.64%) | 0 of 600 (at most 0.64%) | passes |

- Between the two runs three things changed: the sentence, the cases, and the reader of the product, which now reads the
  name words of a full name written without its person (`<NOME_5 COGNOME_6>`, 16.4 O-56). The runs do not say how much
  each did.
- The five altered answers of run 2 are one form, a surname without its signs after a nickname the model made
  (`Lollo COGNOME_3`), where the case asks for a short form of a name. The caller receives the token as it is: no value is
  shown. **Nothing told the caller**: in prose a token without its signs was neither restored nor listed among those
  not restored; it was restored only inside a JSON document.
- Run 2 is at commit `8cb4f22`, with no answer of a limit. Both runs spent 0.60 dollars for Anthropic and 0.20 for
  OpenAI, under the caps of 5 and 3. By §6.8 nothing was tuned on its answers.
- **After run 2 the maintainer decided** (2026-12-24) that the product restores a token without its brackets in every
  text (16.4 O-57). Run 3 asks new cases, the third corpus, with the same sentence. It is at commit `79bb9ac` of the
  branch of that change; the branch then changed how an escape cut in two between two pieces of a stream is held, and
  no longer reads for bare tokens the texts that repeat the request, where none was restored. The measure was not run
  again for that. No answer of a limit. A first start of run 3, on code that the review then found
  wrong, was stopped, and its answers were put aside unread. The three runs spent 0.95 dollars for Anthropic and 0.31 for
  OpenAI in all.
- The one altered answer of run 3 is a token that the model did not finish (`<PERSONA`), which nothing can restore.

How the live measure differs from §6.8, as built:

- **A defect of the program in the first run.** The expression that hides the shape of a key in what is printed was
  also applied to the answers, and changed a piece of encrypted reasoning that the second turn sends back: the provider
  answered 400 and the arm of tools of `gpt-6-luna` stopped at 231 of 480 cases. Answers are now kept and sent back
  byte for byte, only the keys of the run are searched in them, and a changed answer of before is asked again.
- **A 400 about one case** no longer stops its provider at once; the third does.
- **`LIVE_REPLAY=1`** judges stored answers again without a call. **`LIVE_CORPUS=2`** chooses a second corpus of the
  same size, seeds from 2100 on.
- **The sentence for the model, version 2**, approved by the maintainer on 2026-12-24, after the first run: version 1
  did not show the form of a full name, `<PERSONA_N:NOME_N COGNOME_N>`, which the sentence of the experiments did. The
  second run asks the second corpus with it, keeps its own directory (`local/live2`) and counts under the same caps
  what the first spent (0.3171 dollars for Anthropic and 0.0962 for OpenAI).

- **A run that stops is taken up again**, not run from the start: the answers kept in `local/live/answers.jsonl` are
  not asked again, so they are not paid twice. Each keeps the commit that received it; the report counts the answers
  of an earlier run by commit and warns when one is of other code.
- **The command** also needs `CAP_ANTHROPIC` and `CAP_OPENAI`, and the keys are not written on the command line.
- **The pace.** Each provider has a pace of its own under its rate limits, by default four calls at a time at
  most for Anthropic, at a quarter of each limit on "the limits page of the
  maintainer's account, 2026-12-24", and two for OpenAI, at a careful pace. A 429 or a 529 holds the whole provider and is
  not one of the three tries of a call; each 429 halves the pace,
  and four in a row or ten in a run stop its run. The gateway passes `Retry-After` and the headers
  of the limits to its caller, and makes no call again on its own.
- **An answer cut at the limit with no text and no arguments** is counted apart and is not in the share of its arm.
  Reasoning is not judged.
- **A run that its worst case fits can still stop half way** at a cap: a call made again is reserved again.

How the gateway's part of the canary differs from §6.6, as built:

| What | As built |
|---|---|
| Identifiers, names of tools, functions and servers | Not in the first tables: Q-15 and C-8 were added, and the canary asserts them |
| Q-2 in mode `marked` | A value is a token inside a marker only; outside it is clear (P-5) |
| Q-4 in mode `marked` | A known value is clear too: reasoning is not searched (16.4 O-44), so C-2 holds it |
| Q-8, C-6 | A key of `metadata` of any form is clear, a name or an e-mail address included. A key of a document (a tool's arguments) gets a token |
| Q-9 | Refused only for a member name that no table chooses (of the body or of a turn) |
| Q-3, C-1 | Checked with an invented name in ASCII. An invented accented name was refused, not for the accent: it had the shape `D'Xxxx`, which the rules of the product take for a surname (two capitals are enough, no list needed). `rules.Find("Qwxkz D'Brtp", nil, names.Load())` finds it with no recognizer. It is the product's rule, not the test's fake |
| F-1 | `protection_unavailable` only once the data key of the vault has left the cache and only decrypt is refused (the test sets its lifetime to 1 s). With the key service sealed and a new process the answer is `503 unavailable`, since the request cannot be verified first |
| T-2083 | The rows of the exempt day come from an exempt model only, never from an exempt account |
| B-7 (§6.9) | Not measured by a program; left for `make budget` |
| Row 15 | The recognizer serves no `/metrics`: its log, `/v1/info`, the health routes and the `404` are read |
| Row 9, P-5 | One span for each call of a protected account that reached the provider. In mode `marked` the values left unmarked are in it in clear, keys of a tool's arguments included; no value of C-1 to C-8 is |
| T-2071 | No test carries the number: `TestWhatIsSent` of `psexport` holds that no setting nor resource of the operator's telemetry reaches the export, the canary of one installation that the operator's collector gets none of the text |
| F-7 | The guard's case is an address changed in the database: the write of the setting refuses an inner address |
| The port of the gateway over the module | Moved to `internal/composition/protection`, so that `test/sdk` runs the one of the binary and no copy of it |

| Row | Result | Date | By |
|---|---|---|---|
| O-1, O-2 | the values on request; a permission of their own | 2026-12-24 | maintainer |
| PSN-10 | complete: the vault is in the export on request (#233) | 2026-12-24 | |
| The sentence for the model (O-3) | approved | 2026-12-24 | maintainer |
| The four arms of §6.8 | all pass in the third run (1 altered of 2,404) | 2026-12-24 | |
| B-1 to B-7 (§6.9) | open: maintainer; not run | | |
| The wording of PSN-10 and PSN-12 | open: maintainer | | |

### The drill (T-2085, T-2091)

Run once by part B4 with Docker, the whole package `test/drill`: it passed. No time is recorded: the machine was loaded.

| What §6.5 and §6.6 ask | Result |
|---|---|
| Point 1: after each kind of restore the earlier tokens restore, the policy applies, a new value takes the next number | proved for the logical dump, the base backup to the end of the archive and the recovery to a restore point, for every tenant that should work (ninth point of `assertRestored`) |
| Point 2: a person erased after the backup | proved: restored again with the backup; the restored audit log does not hold the erasure |
| Point 3: **after a deletion** | **proved**, with the key service: while the version of that time exists, the backup gives back the values of the deleted tenant; once it is trimmed, `serve` refuses the backup and names the version, and after `recover-lost-kek.sql` the same request restores none |
| Point 4 and rows 13 and 14: no value in clear | proved: the dump read through `pg_restore`; every column of the restored dump and of the restored base backup with its write-ahead log; the statement log with every parameter at full length; `pg_stat_statements` |
| P-7 | the names of the scopes are in `pseudonymization_scope.name` and the identifiers of people in `pseudonymization_person.external_id`, and in no other column |

No defect of the product was found. The sentences of the backup guide were confirmed. The deletion guide now says that
a backup whose key version is destroyed starts only after the recovery script, which deletes entries of the vault.
