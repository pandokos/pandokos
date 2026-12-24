---
id: SPRINT-16.3
title: Detection and policies
epic: EPIC-16
release: v0.7
status: todo
design: proposed 2026-12-24
---

# Sprint 16.3 — Detection and policies

- Epic: [16 — Pseudonymization](../epic.md), section 16.3
- Implementation plan: [plan.md](plan.md)
- Decided already and not reopened here: the accepted
  [pseudonymization proposal](../../../proposals/pseudonymization-high-level-design.md), S-1 to S-15. This sprint
  builds S-2, S-3, S-6 and S-13; S-8 and S-14 say what sprint 16.4 will ask of a policy. "S-n" and "§5.1 of the
  proposal" refer to it; "§n" alone refers to this document; "16.2 §n" to the
  [design of sprint 16.2](../16.2-the-vault-and-the-direct-api/sprint.md).
- What exists: sprint 16.1 (the recognizer, `rules`, `names`) and sprint 16.2 (the vault, the direct API), which is
  being finished while this is written (§4).
- Risk class: **high** (it decides what leaves in clear; a wrong rule is a leak that nobody sees; a second place
  where values typed by a tenant are stored)
- Records it follows: ADR 0008 and 0033 (sealed values), 0055 and 0063 (logs), 0060 (roles), 0065 (the audit chain),
  0067 and 0068 (deletion), 0074 (fuzzing), 0082 (rolling upgrades), 0088 (modules), 0102 (the recognizer), 0103
  (the vault). It writes **ADR 0104**, "Detection, policies and refusal".
- **Open points for the maintainer: ten, in §13**, each with a recommendation. The design below is written with the
  recommendations applied, except where a point is marked "changes an accepted decision": there the accepted
  decision is what the design does.

## 1. Outcome

After this sprint a tenant says **what is personal data for it**, and the direct API finds it.

- **A policy** names the kinds to protect (e-mail, phone, tax code, IBAN, card, VAT number, names, addresses), the
  tenant's own patterns and terms, the values never to replace, and three settings. A tenant has at most one default
  policy. A service account can be bound to another policy or exempted; a policy can exempt models.
- **Detection in four stages, the certain ones first** (S-6): what the scope knows, checked patterns, the tenant's
  terms, the recognizer. The first three are Go code in the binary and need no second container.
- **The structured kinds are found at 99% or more**, at the lower end of the 95% interval, on a corpus and with a
  criterion that §10 fixes before anything is measured.
- **Weakening is a permission of its own.** A change that makes a policy protect less, exempts an account or removes
  a default needs `pseudonymization_policy:weaken` and is audited with what it weakened.
- **Refusal** (S-3): a policy that needs the recognizer cannot be written where there is none; a call whose policy
  cannot be applied in full returns nothing, with a stable code.
- **Policies are configuration as code**: a member of the tenant's declarative document, commands, audit.

Nothing changes in `llm-gateway`. Until sprint 16.4 a policy acts on the direct API alone: it is what the calls to
models will obey, tested first where no stream is involved.

## 2. Scope

### In scope

1. The measurement of the structured kinds: its corpus and its criterion first (§10), then the patterns.
2. Migration `0041_pseudonymization_policies.sql`: two tables (§6.2).
3. The pure packages `pattern` (checked patterns and their checksums) and `policy` (the policy, its validation, the
   bounds of a custom expression, the order "protects no less", the sealed content).
4. `detect`: the stages in order, overlaps between any two stages, terms, the allow list, ordinary words, the kinds
   of a policy (§6.6 to §6.12).
5. `psstore`: policies and bindings, sealed content, which policy applies to an account (§6.3, §6.4).
6. Nine operations under the tag `pseudonymization`, their commands, three permissions (§6.15, §6.16).
7. The member `pseudonymization` of a tenant's declarative document (§6.17).
8. The language of the labels a model sees, English or Italian (§6.13).
9. Audit, one metric, two log lines, the canary tests (§6.18, §7).
10. The lifecycle of the two tables: deletion, move, the recovery from a lost key (§6.19).
11. ADR 0104, the guide, the references, one line in S-6 of the proposal (plan part E).

### Not in scope, and said so that nobody looks for it

- **Anything in `llm-gateway`**: the port, the scope in a header, markers, streams, refusal of a model call, the
  grants of the gateway role (16.4). The policy members `analyse` (S-14) and "a scope is required" (S-4) come with
  16.4, as two columns with defaults; nothing would read them here.
- **Dates of birth.** They stay in clear (PSN-11). The guide gives a custom expression for a tenant that wants those
  written after words such as "nato il" (§6.8, O-4).
- **A kind of the tenant's own with a checksum**, a custom pattern that yields a built-in kind, patterns shared
  between tenants or given by the platform, a policy of an organization.
- **Trying a policy on a text without saving it.** `protectTexts` under a scope made for the test does it.
- **The settings row of 16.2 in the declarative document.** It stays an operation of the API.
- **A cache of policies.** A call reads its policy; the column `version` is there for the cache 16.4 may want.
- **Tax identifiers, phones and postcodes of other countries.** IBANs of every country are found; the rest is
  Italian, as the epic says. A custom expression covers a tenant's other needs.
- The kind of the tenant export and the proof of the move (16.5).

## 3. Requirements and use cases

The meaning is in [the requirements](../../../../docs/requirements/README.md).

| ID | Claimed here | Left |
|---|---|---|
| PSN-02 | In full, but that a policy acts on a call to a model (§6.1 to §6.5, §6.15 to §6.17) | the call to a model (16.4) |
| PSN-03 | In full (§6.7 to §6.9) | |
| PSN-12 | Names and addresses are kinds of a policy like the others (§6.6); "99% of the structured kinds" measured (§10) | the figures in the documentation of the release (16.5) |
| PSN-13 | For the direct API under a policy (§6.14) | protected accounts (16.4) |
| PSN-09 | For every output of this sprint (§7) | counts in the usage (16.4) |
| PSN-16 | Kept for the new stages (§6.6) | answers of models (16.4) |
| PSN-10 | The rows are deleted and carried, as invariants (§6.19) | claimed by 16.5 |

| # | Use case | Who |
|---|---|---|
| U-1 | A tenant admin writes a policy that protects e-mail addresses, phones and tax codes, and makes it the default. A program then protects a text through the direct API and gets tokens for the three kinds, with no recognizer installed | UC-23, first half |
| U-2 | The admin adds the practice's own codes as a custom expression (`PR-` and six digits) and a list of project names as terms. Both become tokens with the labels the admin chose | UC-23 |
| U-3 | The admin lists the practice's own name, address and phone as values never to replace. They stay in clear in every text, also where the recognizer sees a surname in them | UC-23 |
| U-4 | A service account that only moves public texts is exempted. Another, which serves a different department, is bound to a stricter policy | PSN-02 |
| U-5 | An operator with the role that edits policies removes a kind from the default policy and is refused; the tenant admin, who may weaken, does it, and the audit log says who and what | PSN-02 |
| U-6 | The policies of a tenant are kept in a file under version control and applied with `pandokos apply`; a second run changes nothing | PSN-02 |
| U-7 | The installation has no recognizer. A policy that protects names is refused when written; a policy of patterns alone works | PSN-13, S-3 |
| U-8 | A tenant is deleted, or its organization moves to another cell: its policies and bindings go with it | PSN-10 |

## 4. What exists, counted on the code

Sprint 16.2 is not closed. The references below are to its code **as it is on 2026-12-24**: the pure packages,
the store, the lifecycle and the migration on this branch (`721c729`); `detect` and `psadmin` on the branch of the
sprint (`sprint/pseudoanonimization-s2`, `4a06eeb`), where `psadmin` still had changes not committed. Plan part A1
reads every line again on the closed sprint and reports what moved before anything is built.

**Where a policy enters the code that exists: 13 files to change, 29 points** (two more are read and left as they are).

| File | Points | What is there | What changes |
|---|---|---|---|
| `detect/pipeline.go` | 6 | `Mode` `:22-26`; `Recognize` `:62`; `Find` `:91`, which takes token-shaped parts, known values and the recognizer's answer in that order `:96-113`; `pieces` `:176`; `signed` `:276` (ordinary words); `claimAll` `:332`, where only a recognized piece can contain a known value `:345-353` | `Find` takes the rules of a policy; two stages between `:99` and `:100`; `claimAll` orders five kinds of findings and lets any of them contain another; `signed` obeys `ordinary_words`; `pieces` drops the kinds the policy does not protect |
| `detect/known.go` | 2 | `folding` `:17-26`; `spelled` `:133`, the search of written values on word boundaries | reused as they are for terms and for the allow list: one new caller each |
| `psadmin/protect.go` | 4 | `ProtectTexts` `:81`; the one call of `Recognize` `:109`; `protect` `:155`, the one caller of `Find` `:164`; `protectAnswer` `:203` | the policy of the caller is read before `:99`; `detect: known` is refused under a policy; the answer gains `policy` and `allowed` |
| `canon/canon.go` | 0 | the kinds `:17-28`; `Key` `:56`; `Candidates` `:165` with `phones` `:193` and `groups` `:262` | used by `pattern` as they are. `Candidates` gives nothing for an e-mail (`:165-183`): `pattern` finds those itself |
| `token/token.go` | 2 | the reserved labels of both languages `:50-71`; `Label` `:81`, English only | `Label` takes the language; a function gives the language's label of a person |
| `scope/protect.go`, `scope/scope.go` | 3 | the two calls of `token.Label` `protect.go:97`, `:219`; `Options` of a state | the language of the call's labels is an option of the state, never stored |
| `perm/perm.go` | 1 | three permissions, ranks 1240 to 1260 `:23-27`; the role `pseudonymization-user`, order 150 `:30` | three more, 1270 to 1290; no new role, so no kernel migration |
| `module.go` | 3 | `Tables()` `:35-38`, six; `Sections()` `:40`, nil; `Register` `:47` | eight tables; the section; the handlers get the store of policies |
| `lifecycle.go` | 2 | `movedTables`, orders 71 to 76 `:13-56`; `movedColumns` `:60-67`; `CheckSecrets` `:72` | two tables, orders 77 and 78; the check opens the content of a policy |
| `psstore/lifecycle.go` | 1 | `EraseTenant` and its eight statements in order `:25-31` | two statements first |
| `psstore/movecheck.go` | 1 | opens each entry of a bundle | opens each policy's content |
| `migrations/sql/0040_pseudonymization.sql` | 0 | six tables; the kinds of an entry `:88` | untouched: no kind is added. A new file, 0041 |
| `api/openapi/admin.v1.yaml` | 3 | `ProblemCode`, 47 codes; twelve operations of the tag; `ProtectResponse` | four codes; nine operations; two members |
| `internal/kernel/admin/problem.go` | 1 | the sentences of the codes `:18` | four |

**Around the module: 9 more files.** `test/isolation/spec.go:554-623` (grants and fixtures of six tables) and
`test/isolation/erasure_test.go:50-52` gain two tables; `deploy/postgres/recover-lost-kek.sql:118` gains the
policies; `test/probe/sql/0041_probe.sql` becomes `0042`; `test/repo/api_test.go:658` counts 305 operations and
will count 314; `test/repo/pseudonymization_test.go:85` allows no path parameter but `tenant` (§6.15);
`internal/telemetry/instruments.go:62`, `:195` has the module's instruments and gains one; `.golangci.yml:318-322`
lists the pure packages and gains two; `docs/architecture/ownership.yaml` gains three packages.

**What the product already does, and this sprint copies rather than invents.**

| Need | Precedent | Where |
|---|---|---|
| A member of a tenant's declarative document owned by a module | `connections`, order and step 110; the tenant's members and steps in use are 10 to 110 | `internal/kernel/declare/sections.go:14-37`; `internal/modules/credentialbroker/cbdeclare/sections.go:20-23`, `:65-72`; `kernel_sections.go:31-35`, `:52-56`; `gwdeclare/sections.go:23-26`, `:46-50` |
| A document names service accounts; the server resolves them and refuses an unknown one with its place | the access list of a connection | `cbdeclare/sections.go:59-62`; `cbadmin/connections.go:136-159` |
| A row that follows a service account and goes with it | `connection_service_account`, `ON DELETE CASCADE` to the account | `credentialbroker/migrations/sql/0028_connections.sql:55-65` |
| A second permission checked inside a handler | `authz.Decide` on the principal of the request | `internal/kernel/admin/audit_read.go:62`; `admin.go:450-467` |
| A refusal for a change that the caller may not make though the operation is allowed | the code `escalation_refused` | `api/openapi/admin.v1.yaml`, `ProblemCode` |
| A document never holds a secret; what is sealed is written apart | a connection's credential | `cbdeclare/sections.go:1-4` |
| Values typed by a caller sealed in the module's key domain, opened through the `Unsealer` | the vault's entries | `psstore/write.go:483`, `psstore/values.go:115` |
| A gate until the upgrade is complete | `gateSchema = 40` | `psadmin/psadmin.go:26-28`, `:72` |
| Commands whose values come from a file or standard input, never a flag | the commands of 16.2 | 16.2 §5.11 |

**Free identifiers, checked on every local branch and on `origin/main`** (`git grep`): tests from T-1976 and T-R183
(the highest in use are T-1975 and T-R182); metrics from M99 (M98); ADR 0104; module migrations from 0041 (0040; the
probe is at 0041 and moves to 0042); permission ranks from 1270 (1260); 305 operations; move orders from 77 (76);
declarative order and step 120 for a tenant (110).

## 5. Repository layout

```text
internal/modules/pseudonymization/
  pattern/      NEW  the checked patterns of six kinds and their checksums; pure; fuzz
  policy/       NEW  the policy; validation; custom expressions and their bounds; "protects no less"; the content
  psdeclare/    NEW  the member `pseudonymization` of a tenant's document, over the generated client
  detect/       the stages in order, terms, the allow list
  psstore/      policy.go, binding.go: statements, sealing and opening of the content, which policy applies
  psadmin/      policies.go, accounts.go; protect.go reads the policy
  perm/         three permissions more
  token/, scope/  the language of the labels
  migrations/sql/0041_pseudonymization_policies.sql   migrations.sum
  queries/sql/policy.sql  + generated
  detect/testdata/structured-measure.jsonl.gz         the corpus of §10, as the tests read it
api/openapi/admin.v1.yaml                 nine operations, four codes, two members
internal/cli/pseudonymization.go          `policy` and `account` commands
internal/telemetry/pseudonymization.go    M99
experiments/pseudonymization/structured_corpus.py, corpus/structured-*.jsonl, README.md
test/probe/sql/0041_probe.sql             -> 0042_probe.sql
deploy/postgres/recover-lost-kek.sql
docs/adr/0104-…md, docs/operations/pseudonymization.md, the references
```

`pattern` imports `canon` alone. `policy` imports `canon`, `token`, `pattern` and the standard library's `regexp`.
`detect` adds `pattern` and `policy`. Only `psstore` imports the kernel's `vault` and `store`. `psdeclare` imports
the generated client and `policy`, for the rules of the shape.

## 6. Architecture

### 6.1 The policy

A policy is a row of the tenant with a name. Its members:

| Member | Values | Default | Meaning |
|---|---|---|---|
| `name` | the product's `Name` (`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`) | | the natural key; never changes |
| `description` | at most 500 characters | empty | for people; it must hold no personal data |
| `default` | boolean | false | the policy of every account that has no binding |
| `kinds` | a set of `email`, `phone`, `tax_code`, `iban`, `card`, `vat`, `name`, `address` | all eight | what is looked for **beyond what the scope knows** (§6.6) |
| `patterns` | at most 20 of `{label, expression}` | none | §6.8 |
| `terms` | lists of `{label, values[]}`, at most 2,000 values in all | none | §6.9 |
| `allow` | at most 200 values | none | §6.11 |
| `ordinary_words` | `second_sign`, `always` | `second_sign` | §6.12 |
| `labels` | `en`, `it` | `en` | §6.13 |
| `unreadable` | `refuse`, `allow` | `refuse` | what a call to a model does with an image, a file, text kept at the provider (S-8). Stored, validated and audited here; read by 16.4 |
| `exempt_models` | at most 50 public model names | none | calls to these models are not protected (S-2). Read by 16.4 |

The kinds `text` and `other` of the vault are not kinds of a policy: the first is how token-shaped input is kept
(16.2 §5.4), the second is where the tenant's labelled values, patterns and terms go.

A policy with no kind, no pattern and no term is valid: it protects what the scopes know. `patterns`, `terms` and
`allow` together are the **content** of the policy (§6.3).

### 6.2 Data model

Two tables, with `tenant_id` first in the primary key, the foreign key to `tenant`, forced row-level security with
the one policy `tenant_isolation`, and the statement trigger `tenant_open`, as the six of 16.2. The SQL is in plan
part C1.

| Table | Holds |
|---|---|
| `pseudonymization_policy` | `id`, `name`, `description`, `is_default`, `kinds` (text array), `ordinary_words`, `labels`, `unreadable`, `exempt_models` (text array), `patterns`, `terms`, `allowed` (three counts), `key_version` and `sealed` (the content; both null when the policy has none), `content_lost`, `version`, `created_at`, `updated_at` |
| `pseudonymization_binding` | `service_account_id`, `policy_id` **or** `exempt`, `updated_at`: one row for each account that does not follow the default |

| Constraint | Why |
|---|---|
| `UNIQUE (tenant_id, name)` on policies | the natural key |
| a unique index on `(tenant_id) WHERE is_default` | **at most one default**, whatever a handler does |
| `kinds <@` the eight; `labels`, `ordinary_words`, `unreadable` in their words; the counts within the limits of §6.16 | the database refuses what the validation refuses |
| `(sealed IS NULL) = (key_version IS NULL)`; `octet_length(sealed) <= 786432`; `NOT content_lost OR sealed IS NULL` | a content is whole or absent |
| `patterns + terms + allowed = 0 OR sealed IS NOT NULL OR content_lost` | a policy that says it has content has it, or says that it lost it |
| a trigger: `id` and `name` never change; `version` only grows | an audit row and a binding name the same policy for ever |
| the binding's primary key is `(tenant_id, service_account_id)` | one answer for an account |
| `(policy_id IS NULL) = exempt` | bound or exempted, never both, never neither |
| the binding's key to `service_account (tenant_id, id)` is `ON DELETE CASCADE` | an account that is deleted leaves no binding (as `0028_connections.sql:65`). What follows is always the default, never less than what the tenant set for everybody |
| the binding's key to `pseudonymization_policy (tenant_id, id)` has **no action** | a policy in use cannot be deleted: the handler answers `409 policy_in_use`. Nothing ever moves an account to another policy by itself |

Both keys of a binding carry the tenant, so a binding cannot name an account or a policy of another tenant.

**Indexes** besides the keys: `binding (tenant_id, policy_id) WHERE policy_id IS NOT NULL`.

**Grants.**

| Table | `pandokos_admin` | `pandokos_worker` |
|---|---|---|
| policy | `SELECT`; `INSERT`; `UPDATE` of every column but `tenant_id`, `id`, `name`, `created_at`; `DELETE` | `SELECT` of every column **but `sealed`**; `DELETE` (the eraser) |
| binding | `SELECT`; `INSERT`; `UPDATE (policy_id, exempt, updated_at)`; `DELETE` | `SELECT`; `DELETE` |

`pandokos_gateway` has no privilege on either: it gets `SELECT` with 16.4, by a migration of that sprint and its
isolation test, as 16.2 decided for the vault (16.2 D-15).

**Sizes.** A policy without content is about 300 bytes; with 2,000 terms of 20 bytes its content is about 60 KB.
A tenant holds at most 50 policies.

### 6.3 The content of a policy: are terms personal data?

**They can be.** A list of terms is meant for words such as the names of projects and products, but nothing stops a
tenant from listing its doctors, and the allow list is described by S-2 itself with "the tenant's own name and
address", which for a sole practitioner is a person. An expression can hold a literal (`(?i)progetto aurora`). So
the three are treated as the values of the vault are, not as configuration:

- **Sealed at rest, as one value for each policy.** The plaintext is the byte `0x10` and a JSON document with
  `patterns`, `terms` and `allow` in the order the tenant gave. It is sealed in the module's domain
  (`pseudonymization`, `token-vault`) with `Sealer.Seal`, bound by the kernel's associated data to the tenant, the
  policy's `id` and the key version. The first byte differs from those of an entry (`0x01`, `0x02`), so the content
  of a policy never opens as a value of a scope, nor the reverse.
- **One value, not a row for each term**: a policy is read whole and replaced whole; one row, one opening, no
  fingerprints. 2,000 values opened as entries cost 0.4 ms (16.2 §12); one value of 60 KB costs less.
- **In no output but the answer to who may edit the policy.** `getPolicy` and `listPolicies` give the counts;
  `getPolicyContent` gives the content and needs `pseudonymization_policy:write`. The audit rows have counts and
  labels. No log, metric, trace, event or error holds a term, an allow value or an expression (§7).
- **In the declarative document they are in clear**, because the document is the tenant's own file and is where the
  tenant writes them. The guide says that such a file is as sensitive as what it lists. An export of the document
  has them only for a caller that may read the content; otherwise it names them as left out
  (`declare.Section.Export` returns what it left out, `sections.go:35-36`).
- **Labels are not values.** A label is 2 to 16 capital letters that a model will see; it is in clear in the row's
  counts, in the audit and in tokens. The guide says that it must not be personal data, as 16.2 says of the labels
  of `others`.
- **Erasure**: deleting or replacing a policy deletes its content, with the limits on backups that 16.2 §6 states.

What stays in clear in the row, and why: the name, the description, the kinds, the three settings, the model names
and the counts. They are what an auditor must be able to read without the permission to see values.

### 6.4 Which policy applies

One rule, the same for a call of the direct API now and for a call to a model in 16.4:

1. the account has a binding to a policy: that policy;
2. the account has a binding that exempts it: **none**;
3. otherwise the tenant's default policy, if there is one;
4. otherwise **none**.

A principal that is not a service account of the tenant (a user with a session) has no binding: rule 3 or 4.

- **One statement** reads the binding of the account, the policy it names or the default, and how the answer was
  reached (`binding`, `exempt`, `default`, `none`). One statement is of one moment, so a call never sees half of a
  change.
- **A call uses the policy it read**, whole, for all its texts. A policy changed meanwhile acts on the next call.
- **Models.** `exempt_models` is a member of the policy that applies. The direct API names no model, so it never
  reads it. 16.4 asks the store for the policy and then `Exempts(model)`.
- **The caller cannot choose.** No member of a request names a policy, weakens one or switches it off (S-2).

### 6.5 Weakening

`policy.Weaker(old, new)` says in which members `new` protects less than `old`. Either may be absent (no policy).
It returns fixed words; an empty answer means "protects no less".

| Word | `new` protects less when |
|---|---|
| `removed` | `old` is a policy and `new` is none |
| `kinds` | a kind of `old` is not in `new` |
| `patterns` | a pair of label and expression of `old` is not in `new` |
| `terms` | a pair of label and value of `old` is not in `new` |
| `allow` | `new` has an allow value that `old` has not |
| `ordinary_words` | `old` says `always` and `new` `second_sign` |
| `unreadable` | `old` says `refuse` and `new` `allow` |
| `exempt_models` | `new` exempts a model that `old` does not |

`labels`, `description` and the order of the members are not protection. 16.4 adds two rows with its two members.

**The three places that ask it**, each inside the transaction of its change, on the rows it locked:

| Change | `old` and `new` |
|---|---|
| A policy is replaced | the policy before and after. When the same call also moves the default: see the third row |
| A binding is set or cleared | the policy that applied to the account before, and the one that applies after. Exempting is `removed`; so is clearing a binding where the tenant has no default |
| The default is given to another policy, taken away, or the default policy is deleted | the default before and after. It changes the protection of every account that follows the default |

A change that weakens needs `pseudonymization_policy:weaken` besides the permission of its operation. Without it the
answer is `403 weakening_refused`, with the words in the field errors, and nothing is written. With it the audit row
has `weakened` with the words. **A change that weakens nothing never needs it**: adding a kind, a term, a pattern,
binding an exempt account, making a stricter policy the default.

Deleting a policy that is neither the default nor bound weakens nothing: it protects nobody.

### 6.6 The pipeline, and the order of its stages

For each text, after the JSON escapes are decoded (16.2 §5.7), and on each leaf of a document on its own:

| # | Stage | Finds | Depends on the policy |
|---|---|---|---|
| 0 | Token-shaped parts (16.2 §5.4) | what looks like a token; never analysed inside | no |
| 1 | **Known values** of the scope (16.2 §5.6) | values and name words the scope holds or the caller declared | only `ordinary_words` |
| 2a | **Checked patterns** (§6.7) | `email`, `phone`, `tax_code`, `iban`, `card`, `vat` | the kinds listed |
| 2b | **Custom patterns** (§6.8) | values with the tenant's label | `patterns` |
| 3 | **Terms** (§6.9) | values with the tenant's label | `terms` |
| 4 | **The recognizer**, corrected by `rules` (16.1) | `name`, `address` | asked only if the policy lists one of the two; findings of the other are dropped |
| 5 | Overlaps (§6.10) | | no |
| 6 | **The allow list** (§6.11), last | what is left in clear | `allow` |

Then 16.2's steps: assign in the scope, write the text.

- **A known value is replaced whatever the policy's kinds** (decided, O-7). `kinds` says what is *looked for*; what
  a scope already holds was declared by the caller or tokenized by an earlier call, and a history that held its
  token must not show the value in clear because a policy changed. So stage 1 has no switch but the allow list.
- **Whole words.** Every finding of stages 2 to 4 is extended to the ends of the words it touches, with the rule
  that 16.2 uses for a known value (`canon.Joined`).
- **Without a policy** (rule 4 of §6.4, or an exempt account) the direct API does what 16.2 does: stages 0, 1, 4,
  with names and addresses, and nothing of 2, 3 and 6 (O-1).
- **PSN-16.** Stages 2 and 3 work leaf by leaf and never across two leaves; a number that is a value is replaced
  whole and comes back a number (16.2 §5.7). A word that announces a phone may be read in the leaf before (a key).

### 6.7 Checked patterns

`pattern.Find(text, start, end, kinds)` gives the values of the six structured kinds in a part of a text. It starts
from the candidates that `canon` already cuts for a known value (runs of digits with separators; groups of letters
and digits), so that a value is found in the writings in which it is recognised once known.

| Kind | Shape | Accepted when |
|---|---|---|
| `email` | a run without spaces around one `@`: a local part of letters, digits and `. _ % + -`; a domain of labels with a last label of 2 to 24 letters. Punctuation, brackets and quotes at the ends are dropped; `mailto:` before is not part of it | the shape holds: there is no checksum |
| `phone` | 6 to 15 digits with single separators, an optional `+` (`canon.phones`) | after `+39` or `0039` is dropped: 9 or 10 digits that start with `3`; or 6 to 11 that start with `0`; or 6 to 10 that start with `8`. With another prefix after `+` or `00`: 8 to 15 digits. **Or** any candidate after a word that announces a phone ("tel", "cell", "telefono", "cellulare", "fax", "numero", "whatsapp", "chiamare al", and their forms with a full stop or a colon) |
| `tax_code` | 16 letters and digits in the order of the Italian code, with the letters that stand for digits in a code issued twice; spaces between its four groups are accepted | the check character is right |
| `iban` | two letters, two digits, 11 to 30 letters and digits, in groups or not | the remainder modulo 97 is 1 **and** the length is the country's, for the countries of the registry table in `pattern`; for another country code, the remainder alone |
| `card` | 13 to 19 digits, in groups or not | the Luhn digit is right **and** the first digits and the length are those of a network in the table of `pattern` |
| `vat` | 11 digits, with or without `IT` before | the check digit of the Italian number is right **and** digits 8 to 10 are an office code (001 to 100, 120, 121, 888, 999); or the check digit is right after a word that announces it ("p.iva", "partita iva", "p. iva", "vat", "c.f.") |

- **The checksum decides** (S-6: "with the checksum where it exists"). A tax code or an IBAN with a wrong check is
  not a finding of this stage. O-8 proposes to change it for the two kinds whose shape is distinctive; the design
  follows the accepted decision.
- **Two kinds on one span**: the longest wins; then the order `iban`, `tax_code`, `card`, `vat`, `phone`, `email`.
  An IBAN holds runs of digits that look like a phone: the longest wins, so it stays one IBAN.
- **False positives** cost a spoiled answer, not a leak (§5.1 of the proposal). They are measured and reported
  (§10); an order number of ten digits that starts with `3` is a phone for this stage, and the guide says it.
- The eleven digits of the tax code of a company are a VAT number for this stage.

### 6.8 Custom patterns, and the bound on their cost

A custom pattern is a label and an expression in the syntax of Go's `regexp` (RE2). **RE2 has no backtracking**:
the time to search a text grows with the length of the text times the size of the compiled expression, never more.
So the cost is bounded by bounding those two, when the policy is written:

| Bound | Value | Refused with (`400 invalid_request`, field `patterns[i].expression`) |
|---|---|---|
| The expression | at most 256 bytes | "is longer than 256 bytes" |
| Its syntax | Go's `regexp/syntax`, Perl flags | "is not a valid expression" |
| The compiled program | at most 500 instructions | "is too large when compiled" |
| The longest match | at most 128 characters, computed from the syntax tree: **a repetition without an upper bound (`*`, `+`, `{n,}`) is refused** | "can match a text of any length: give every repetition an upper bound" |
| The shortest match | at least 3 characters | "can match fewer than 3 characters" |
| Patterns of a policy | 20 | field `patterns`: "has more than 20 items" |

No error repeats the expression: it may hold a literal (§6.3).

- **Measured while designing** (§17): 20 expressions on 60,000 bytes, the largest call, take 50 to 63 ms on a busy
  4-core machine; one expression of 484 instructions on a text written to be slow takes 25 ms, so the bound is about
  half a second for the worst policy on the largest call, and about 0.2 ms for a chat message. T-2011 measures it on
  the product and the guide has the figure.
- **Compiled once a call**, from the content the call opened. 20 expressions compile in well under a millisecond;
  a cache of compiled policies comes with the cache of 16.4, if it is wanted.
- **What is replaced.** The whole match, extended to whole words. If the expression has a group named `value`,
  only that group: `(?i)pratica n\. ?(?P<value>[0-9]{4,10})` keeps "pratica n." in clear. No other group has a
  meaning.
- **The token.** The value is of kind `other` with the pattern's label, exactly as a value that a caller declares
  in `others` (16.2 §5.5): series `other:<LABEL>`, token `<PRACTICE_1>`, key the characters as written. The label
  follows 16.2's rule: 2 to 16 capital letters, not reserved. Once found, a value is known to its scope and stage 1
  finds it from then on.
- **Dates of birth** are this mechanism in the guide, not a kind (O-4):
  the words "nato il", "nata il", "nato a … il", "data di nascita" and the keys `data_nascita`, `birth_date`, `dob`,
  then a date, with the date as `value`. Tried while designing on the 8,310 messages of the corpus: no match, with
  37 messages that hold a date (§17). It finds only a date that is announced.

### 6.9 Terms

A list of terms is a label and values. A value is 2 to 128 bytes, holds a letter or a digit, and is trimmed.

- **Found** as an address the scope knows is found (`detect/known.go`, the folding for addresses): capitals do not
  count, a run of spaces and of `, . ;` is one space, and the value must start and end on the boundary of a word or
  a number. Accents count. "aurora" is found in "Progetto AURORA," and not in "aurorale".
- **The token** is of kind `other` with the list's label. In a scope that restores `normalized`, what is stored is
  **the term as the policy writes it**, so "AURORA" and "aurora" are one entry and come back as "Aurora"; in a scope
  that restores `exact`, each writing is its own entry and comes back as it was (16.2 §5.5).
- **An ordinary word listed as a term is replaced always**: the tenant asked for exactly that.
- Two lists with one label are one list. The same value under two labels: the first in the policy's order wins.

### 6.10 Overlaps

16.2 decided the rule between a known value and a finding of the recognizer (16.2 D-21). It now holds between any
two stages:

- **A finding that contains another takes it whole**, whichever stage found either. An e-mail address that holds a
  known surname (`mario.rossi@…`) is one e-mail address; an address that holds a known town is one address.
- **When two overlap and neither contains the other, the earlier stage keeps its span**, and what is left of the
  later one is replaced in this text and never looked for again (an entry marked `part`).
- **Inside one stage**: the longest; then, in stage 2, a checked pattern before a custom one and the order of §6.7;
  then the order in the policy.

The order in which spans are claimed is: token-shaped parts; known values that are no name words, the longest
first; known name words; checked patterns; custom patterns; terms; the recognizer.

### 6.11 The allow list

A value of the allow list is 2 to 256 bytes. It is applied **last**, to what the stages found.

- An allow value is **looked for in the text**, as a term is (§6.9).
- **A value that lies wholly inside an occurrence of an allow value is left in clear.** For a name the value is the
  whole run of name words, one space apart (16.2 §5.6): the run "Rossi" inside "Studio Legale Rossi" is left when
  that is an allow value.
- **An allow value never uncovers a part of a value.** A finding that only overlaps an occurrence, or contains it,
  is replaced whole: with "Rossi" in the allow list, "Mario Rossi" is still two tokens.
- **A structured value is also left by its identity.** A finding of a kind that has a key (`canon.Key`) is left when
  its key is the key of an allow value read as that kind: a phone in the allow list is left in every writing.
- It applies to **every stage, known values included**: otherwise the practice's own name, tokenized once before the
  list was written, would be replaced for ever.
- A value left this way creates nothing in the scope and is counted in the answer (`allowed`).

O-9 says how this reads S-6, "on exact whole values".

### 6.12 Ordinary words

16.2 leaves in clear a known name word that is also an ordinary word ("costa") unless a second sign says that it is
a name, and counts those left (`ordinary_left`). `ordinary_words: always` replaces them with no sign; the count is
then zero. The setting touches stage 1 alone: the rules of the recognizer keep their own second sign for a word that
no scope knows (16.1), and a term is replaced always (§6.9).

### 6.13 The language of the labels

`labels` chooses the words a model sees: `<NAME_1> <SURNAME_2>` or `<NOME_1> <COGNOME_2>`; `<PERSON_3:…>` or
`<PERSONA_3:…>`. Both sets are reserved since 16.2 (`token/token.go:50-71`), so no scope holds a value of the
tenant's own under one of them.

- It is a setting **of the call**, taken from its policy and never stored in a scope or an entry: the number is the
  identity (S-5).
- **Reading accepts both** (16.2 §5.4), so a text written with one restores after the setting changes, and under a
  scope that two accounts use with two policies.
- A change of language changes the tokens that a provider sees for the same values: its prompt cache starts again,
  once. The guide says so.
- Without a policy the labels are English, as in 16.2. The labels of the tenant's patterns, terms and `others` are
  what the tenant wrote, in either case.

### 6.14 The direct API under a policy

| The caller's policy (§6.4) | `detect` absent or `all` | `detect: known` |
|---|---|---|
| **none** | as 16.2: stages 0, 1, and 4 with names and addresses | as 16.2: stages 0 and 1 |
| **a policy** | stages 0 to 6 as the policy says. The recognizer is asked only if the policy lists `name` or `address` | **refused**: `400 invalid_request`, field `detect`, "cannot be known: a policy applies to this account" (O-2) |

- **Refusal** (S-3, PSN-13). A call under a policy returns its texts only if every stage that the policy asks for
  ran. What stops it, and the code:

  | Cause | Answer |
  |---|---|
  | the policy lists `name` or `address` and the recognizer is not configured, does not answer, is late, refuses the size | the four `recognizer_*` codes of 16.2 §5.6 |
  | the content of the policy cannot be opened, was lost with a key, or holds an expression that this binary does not accept | `409 policy_unusable`; the log line `pseudonymization policy unusable` has the cause as a fixed word |
  | the database does not answer | `503 unavailable` |
  | every refusal of 16.2 (`scope_busy`, `scope_retired`, the limits, `json_not_preserved`) | unchanged |

  No text is returned, with or without tokens, and nothing is written. There is no setting that continues with
  fewer stages.
- **Writing a policy that needs the recognizer where none is configured is refused** (S-3): `putPolicy` with `name`
  or `address` in a process without a recognizer answers `409 recognizer_not_configured`. "Configured" is the
  process's own setting (`pseudonymization.recognizer.address`), read at start; it is not a probe.
- **The answer of `protectTexts`** gains `policy` (the name of the policy applied; absent with none) and `allowed`
  (how many values the allow list left). `counts` already tells the kinds; a value of a pattern or a term counts as
  `other`.
- `restoreTexts`, `checkTexts` and the nine other operations of 16.2 do not read a policy.

**What a refusal carries for 16.4.** The codes above are the module's, as words. The port of 16.4 returns them to
the gateway, which writes them in each provider family's error format; this sprint fixes the words and not that
format.

### 6.15 The operations

Tag `pseudonymization`. Paths start with `/v1/tenants/{tenant}/pseudonymization`. A policy's name and a service
account's ID are in the path: they are identifiers of configuration, as a connection's name is. **No scope is ever
in a path or a query**, as before. The bodies that hold a content are marked `x-pandokos-values` (16.2 §5.12).

| Operation | Method and path | Permission | Notes |
|---|---|---|---|
| `listPolicies` | `GET /policies` | `pseudonymization_policy:read` | by name; `limit`, `cursor`; no content |
| `getPolicy` | `GET /policies/{policy}` | `…:read` | the members of §6.1 with the three counts, `content_lost`, `version`, `bound_accounts`; no content |
| `getPolicyContent` | `GET /policies/{policy}/content` | `pseudonymization_policy:write` | `patterns`, `terms`, `allow` |
| `putPolicy` | `PUT /policies/{policy}` | `…:write`, and `…:weaken` when §6.5 says so | the whole policy with its content. Creates it or replaces it. A repeat changes nothing and writes no audit row. `default: true` takes the default from the policy that had it, in the same transaction |
| `deletePolicy` | `DELETE /policies/{policy}` | `…:write`, and `…:weaken` for the default | `409 policy_in_use` while an account is bound to it |
| `listPolicyBindings` | `GET /bindings` | `…:read` | the accounts that have a binding, by ID, with their names |
| `getAccountPolicy` | `GET /accounts/{service_account}` | `…:read` | `binding` (`policy`, `exempt`, `none`), the bound policy, and `applies`: the policy that applies and why (`binding`, `default`, `exempt`, `none`) |
| `setAccountPolicy` | `PUT /accounts/{service_account}` | `…:write`, and `…:weaken` when §6.5 says so | `{policy}` or `{exempt: true}`, one of the two |
| `clearAccountPolicy` | `DELETE /accounts/{service_account}` | the same | the account follows the default again |

- So an administrator sees and sets the protection as **a property of the account** (S-2), while the row is the
  module's and the kernel's table of accounts is not touched.
- **`putPolicy` replaces the whole.** A member left out takes its default of §6.1, the content included: there is no
  partial update, so that what a policy protects is always what one document says. This is why the command and the
  declarative document write a policy from a file.
- **A policy that does not exist**: `404 not_found`, the same as another tenant's. An account that is not a service
  account of the tenant: `404`.
- **The gate.** The nine operations answer `409 upgrade_pending` until an upgrade to schema 41 or later was declared
  complete: a worker of the previous release does not delete these tables.
- No operation takes an `Idempotency-Key` (16.2 §6): the kernel would keep the body, which holds the content.
- **Commands**: `pandokos pseudonymization policy list|get|content|apply|delete` and `… account list|get|bind|
  exempt|clear`. `policy apply` reads the policy from `--file` or standard input, in YAML or JSON; no flag takes an
  expression, a term or an allow value.

### 6.16 Permissions, limits, errors

**Permissions**, declared by `perm` with owner `pseudonymization`, scope tenant, none a permission a support action
may carry:

| Permission | Rank | Allows | Built-in roles besides `owner` and `tenant-admin` |
|---|---|---|---|
| `pseudonymization_policy:read` | 1270 | reading policies without their content, and bindings | `auditor`; `read-only` holds every permission that ends in `:read` |
| `pseudonymization_policy:write` | 1280 | writing and deleting policies and bindings where nothing is weakened; reading a content | none |
| `pseudonymization_policy:weaken` | 1290 | with `write`: a change that weakens or removes a protection (§6.5) | none |

`weaken` alone allows nothing. A tenant that wants somebody to tune policies without the power to lower them gives a
custom role with `write`. No built-in role is added, so no kernel migration reserves a name.

**Limits**, constants, each in the guide:

| What | Limit | Answer over it |
|---|---|---|
| Policies of a tenant | 50 | `409 policy_limit_reached` |
| Patterns of a policy; an expression | 20; §6.8 | `400 invalid_request` |
| Term values of a policy, in all its lists; lists; a value | 2,000; 20; 2 to 128 bytes | `400 invalid_request` |
| Allow values of a policy; a value | 200; 2 to 256 bytes | `400 invalid_request` |
| Exempt models of a policy | 50 | `400 invalid_request` |
| A label | 2 to 16 capital letters, not reserved | `400 invalid_request` |
| The body of `putPolicy` | 1,048,576 bytes (the kernel's) | `413 request_too_large` |

**New problem codes**: `weakening_refused` (403), `policy_in_use` (409), `policy_limit_reached` (409),
`policy_unusable` (409). Their sentences are in plan part A1.

### 6.17 The declarative document

A tenant's document gains the member `pseudonymization`, order and step 120: after the service accounts (40, step
30), which it names.

```yaml
pseudonymization:
  policies:
    - name: standard
      default: true
      kinds: [email, phone, tax_code, iban, card, vat, name, address]
      labels: it
      patterns:
        - {label: PRACTICE, expression: 'PR-[0-9]{6}'}
      terms:
        - {label: PROJECT, values: [Aurora, Boreale]}
      allow: ["Studio Esempio", "via Roma 1, 70121 Bari"]
      service_accounts: [intake-agent]
  exempt_service_accounts: [public-pages]
```

- **Natural keys**: a policy by its name, a binding by the name of its account.
- **The plan** follows the rules of every member (`declare`): a policy that is absent is created; one that differs
  is replaced; a policy or a binding that exists and is not in the document is **reported and left alone**, never
  deleted. The line of a change that the client can see to weaken says so ("replace policy standard (weakens:
  kinds)"); the server decides, and refuses with `weakening_refused` a caller that may not.
- **Order inside the step**: policies first, the default last among them; then bindings.
- **Comparing** needs the content: the read uses `getPolicyContent`. A caller without `write` can plan nothing
  here, and the export leaves the content out and says so.
- An unknown service account is an error of the document, with its place.

### 6.18 Audit, metrics, logs

One row of the tenant's log in the transaction of the change. **A detail holds names of policies, fixed words,
labels and counts**; never a term, an allow value or an expression.

| Action | Resource | Detail |
|---|---|---|
| `pseudonymization_policy.create`, `.update` | `pseudonymization_policy`, its `id` | `policy`; each clear member that changed, old and new; `patterns`, `terms`, `allow`: the counts old and new, and `content_changed`; the labels added and removed; `weakened` (the words of §6.5), when not empty |
| `pseudonymization_policy.delete` | the same | `policy`, `default`, `weakened` |
| `pseudonymization_binding.set`, `.clear` | `service_account`, its ID | `from` and `to` (`policy:<name>`, `exempt`, `default:<name>`, `none`); `weakened` |

A `putPolicy` that also moves the default writes one row for each policy that changed.

| Instrument | ID | Kind | Attributes |
|---|---|---|---|
| `pandokos.pseudonymization.findings` | M99 | counter | `pandokos.pseudonymization.stage` (`known`, `pattern`, `custom`, `term`, `recognizer`, `allowed`, `ordinary_left`) |

| Log line | Level | Fields |
|---|---|---|
| `pseudonymization policy unusable` | error | `request_id`, `cause` (`authentication`, `format`, `expression`, `lost`) |
| `pseudonymization policy weakened` | info | `request_id`, `operation`, `weakened` |

No instrument and no line has a tenant, a policy, an account, a label or a value (ADR 0055).

### 6.19 Lifecycle

- **Deletion of a tenant.** `EraseTenant` (`psstore/lifecycle.go:25-31`) deletes bindings, then policies, before the
  vault's tables. The kernel's deletion of the accounts would remove the bindings too; the module does not rely on
  the order.
- **Move.** The two tables are records of the move, orders 77 (policy) and 78 (binding), after the kernel's accounts
  and the vault. `CheckSecrets` opens the content of each policy of the bundle and checks its first byte.
- **A lost key.** `recover-lost-kek.sql` cannot open a content sealed under a lost data key. It does **not** delete
  the policy, which would leave its accounts unprotected without a word: it sets `sealed` and `key_version` to null
  and `content_lost` to true, keeps the counts, and prints how many policies it marked. A call under such a policy
  is refused with `policy_unusable` until the policy is written again, which clears the mark.
- **Rolling.** The migration is additive and declares `compatible-from 38`, as 0040.
- **No retention.** A policy lives until it is deleted.

### 6.20 What sprint 16.4 gets

- `psstore.(*Store).AppliedPolicy(ctx, tenant, accountID)`: the policy of an account, how it was reached, its
  `id` and `version`; and `(*policy.Policy).Exempts(model)`.
- `policy.Compile` and `detect.Pipeline.Find` with the compiled rules: the same stages for a request to a model.
- The refusal words of §6.14.
- **To add there**: `SELECT` on the two tables for the gateway role, with its isolation test; the columns `analyse`
  (`all`, `marked`) and `scope_required`, each with its row in `Weaker`; the read of `unreadable`; a cache of
  compiled policies by `id` and `version`, if the budget of a call asks for it; "whether an account is protected is
  read together with the account" (S-3) is that sprint's statement to write, on these tables.

## 7. Security and privacy

**No value in any output.** The table of 16.2 §6 holds, with these rows added:

| Output | How it is ensured |
|---|---|
| Logs | Two new lines with fixed fields (§6.18). The errors of `policy`, `pattern` and `detect` have a code, a place and a fixed sentence; none wraps an expression, a term, an allow value or a text |
| Error bodies | A field error names a member (`patterns[2].expression`, `terms[0].values[17]`, `allow[3]`) and a fixed rule. The compiler's own message, which quotes the expression, is never passed on |
| Audit | Names of policies, words, labels, counts (§6.18) |
| The database | The content is sealed; no statement has a parameter that can hold a term, an allow value or an expression (T-R184). Names, descriptions, kinds and model names are parameters: they are configuration |
| Answers | The content only in `getPolicyContent`, to a holder of `write`; `Cache-Control: no-store` as every answer |
| The commands | The content from a file or standard input; `policy get` prints no content |
| The declarative document | Holds the content in clear, by the tenant's own hand. The guide says how to keep such a file |
| The recognizer | Gets the texts as before. It never gets a policy |

**Canary tests** (T-2004): values built at run time are planted as terms, allow values, a literal inside an
expression, a value that a custom pattern finds, a description. Searched as in 16.2: logs at debug level, metrics,
spans, both audit logs, events, idempotency records, every error body of the invalid requests, **every column of
every table as text**. Only the answers of `getPolicyContent`, `protectTexts` and `restoreTexts` to their own caller
may hold one; the description only in its column. A second test forces failures (a content that does not open, an
expression that does not compile, a database that goes away) and searches again.

**Tenant isolation.** Forced row-level security on both tables; the composite keys of a binding; a policy or an
account of another tenant answers `404`. The isolation harness has both tables (T-2007).

**Who may weaken.** §6.5 and §6.16. An organization's or a platform's principal holds none of the three
permissions, and no support action may carry them: the operator of the installation cannot lower a tenant's
protection through the API. The rule against escalation of the kernel applies to roles that hold `weaken`.

**The caller of a model cannot weaken** (S-2): nothing in a request chooses a policy. The direct API has `detect:
known`, which a policy refuses (§6.14).

**What this sprint does not protect from.** A tenant admin can write a policy that protects nothing: that is the
tenant's choice, and it is audited. A label, a policy name or a description with personal data in it is in clear. A
custom expression that matches too much spoils answers. An allow value that is a person's name leaves that name in
clear in every text of every account under the policy.

## 8. Failure modes

| What fails | What the caller sees | What is left |
|---|---|---|
| The database, on any read of a policy | `503 unavailable` | nothing written |
| The content of a policy does not open (authentication, a wrong first byte) | `409 policy_unusable`; error line | nothing; the policy stays as it is |
| The content was lost with a key (`content_lost`) | `409 policy_unusable` until the policy is written again | bindings kept |
| An expression that was accepted no longer compiles (a later Go release) | `409 policy_unusable`, cause `expression` | the policy stays; writing it again says which expression |
| The recognizer, under a policy with names or addresses | the `recognizer_*` code; no text | nothing |
| The recognizer, under a policy without them | **nothing**: it is not asked | |
| Two `putPolicy` set two defaults at once | one wins; the other is run again on what it finds; the unique index is the last defence | one default |
| A policy is deleted while a call under it runs | the call ends with the policy it read | |
| A policy is deleted while an account is being bound to it | one of the two is refused (`policy_in_use` or `404`) by the foreign key | no binding to nothing |
| An account is deleted | its binding goes with it | |
| The data key of the tenant is being created by two writes | as 16.2: one creates it, in its transaction | |
| A panic in a custom expression | cannot happen by construction; a recovered panic is `internal`, its line has the type and not the value | |
| The process stops in the middle of `putPolicy` | the transaction is rolled back | the policy as before |

## 9. Upgrade

- **From v0.6.** Migrations 0039, 0040 and 0041 apply together; all three are additive and `compatible-from 38`.
  Until the upgrade is declared complete the module's operations answer `409 upgrade_pending` (16.2 for the twelve,
  §6.15 for the nine). A tenant has no policy: nothing is replaced and nothing refused.
- **From a build of 16.2** (schema 40, never released): 0041 applies. Every scope, entry and setting stays. With no
  policy the direct API answers exactly as before; the 16.2 tests run unchanged, which T-1985 and T-2001 assert.
- **No label is reserved that 16.2 did not reserve**, so no scope can hold a value under a label that becomes a
  kind's. This is one reason why dates of birth are not a kind (O-4).
- **Back.** A binary of v0.6 ignores the new tables. Its worker does not delete them when a tenant is deleted: the
  gate keeps them empty until the upgrade is complete.
- The probe migration of the tests moves from 0041 to 0042.

## 10. The measurement of the structured kinds

**Fixed here, before any pattern of §6.7 is written. Nothing below changes after the first run.**

**What is measured.** For each of the six kinds, the share of values of the corpus that `pattern.Find`, with all six
kinds asked, covers whole: one finding whose span holds the whole value. A value covered by a finding of another
kind counts as covered and is reported apart. A value covered in two pieces is a miss.

**The corpus** is generated by `experiments/pseudonymization/structured_corpus.py`, Python with the standard library,
always the same for the same seed, and committed. Everything is invented, with the shapes that the experiments
already use so that a value can belong to nobody: tax codes of the town `A000`, IBANs of the bank `99999`, e-mail
addresses on the reserved `example` domains, mobile prefixes not in use; for cards the ranges that the networks
publish for tests, for VAT numbers the first seven digits below `0001000`. The README of the experiments states
each.

| Part | Seed | Values | Used for |
|---|---|---|---|
| `structured-tuning.jsonl` | 1631 | 1,000 of each kind | writing the patterns |
| `structured-measure.jsonl` | 1632 | **2,000 of each kind**, 12,000 | the measure. Its sentences and its key names are a second set, written before the patterns and sharing none with the first |
| `structured-negative.jsonl` | 1633 | 3,000 texts with no value | false positives |
| `structured-mistyped.jsonl` | 1634 | 300 of each kind that has a checksum, one character wrong | reported apart |

**The writings**, with fixed shares for each kind, the same in both parts:

| Share | Writing |
|---|---|
| 10% | the value alone |
| 30% | in a sentence, with words before and after |
| 20% | with the kind's own variation: an IBAN in groups of four or with hyphens; a phone in each form of `generate.py` (`+39`, `0039`, spaces, dots, a slash, brackets); a card in groups with spaces or hyphens; a tax code in its four groups; a VAT number with `IT`; an e-mail with dots, `+` and a subdomain |
| 10% | in the other case: a tax code and an IBAN in lower case, an e-mail in capitals |
| 10% | followed or surrounded by punctuation: a full stop, a comma, brackets, quotes, angle brackets |
| 10% | as a value of a JSON document, a string or (phone, card, VAT) a number, with escapes |
| 10% | after a label with a colon and no space ("CF:…", "tel:…", "mailto:…", "IBAN:…") |

The negative texts hold what resembles a value and is none: order and invoice numbers of 6 to 15 digits, dates,
times, amounts, postcodes, codes of 16 letters and digits, numbers of 11 and of 16 digits with a wrong check,
handles with `@`, version numbers.

**The criterion.** For each kind, with `n = 2,000` and `k` values covered, the lower end of the 95% Wilson interval
of `k / n` is **at least 0.99**. That is at most **11 misses** in 2,000 (a perfect result has its lower end at
0.998). All six must pass. It is the test T-1979, asserted in CI: the corpus and the code are both fixed.

**Reported, with no threshold**: the false positives on the negative texts, by kind, and on the 8,310 messages of
the corpus of names; the coverage of the mistyped values; the misses, as positions and writings, never as values.

**If a kind fails.** The patterns are corrected on the tuning part alone, and the measure is repeated on a new
draw of the measure part, seed 1635 and then 1636, because the first was seen. After two repeats the maintainer
decides: a stated lower figure, or a narrower promise. Every run is in §18, the failed ones too.

**What the figure will not say** (as §5.2 of the proposal says of names). The same hands write the generator and the
patterns, and no second person checks the corpus (O-10). The shares are chosen to be difficult, not to resemble real
traffic. So the figure shows that the patterns find well-formed values in the writings listed; it does not predict
the coverage of an installation. Values with a wrong check are not in it.

**A rough trial while designing** is in §17.

## 11. Performance

Budget on the reference server (2 vCPU, 4 GB), at the 95th percentile, **added by this sprint** to a `protectTexts`
of 16.2 §7, without the recognizer:

| Call | Policy of six kinds | with 20 patterns and 2,000 terms |
|---|---|---|
| a chat message (200 characters) | 1 ms | 3 ms |
| the largest call (60,000 characters) | 30 ms | 600 ms |

The read of the policy is one statement and one opening. T-2011 measures the table and writes it to the report; it
asserts only with `PANDOKOS_TEST_BUDGET=enforce`, as T-1961.

## 12. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | A policy is a row of the module, with bindings in a second table; the account's table is not touched | S-2; KRN-04 |
| D-2 | One rule says which policy applies, for the direct API and for a model call | One thing to explain, test and audit |
| D-3 | The content (patterns, terms, allow list) is sealed as one value for each policy; counts and labels are in clear | §6.3: it can be personal data; one row, one opening |
| D-4 | The content is read only with `write`; `read` gives the counts | `read-only` and `auditor` hold every `:read` |
| D-5 | `putPolicy` replaces the whole policy | What a policy protects is one document; the declarative member and the command are the same call |
| D-6 | "Protects no less" is one pure function, asked in three places; weakening is refused without its permission, never silently narrowed | S-2: a permission of its own, audited |
| D-7 | A policy in use cannot be deleted; a deleted account loses its binding and follows the default | Nothing moves an account to a weaker policy by itself |
| D-8 | `kinds` says what is looked for; what a scope knows is always replaced | §6.6; a history must not come back in clear |
| D-9 | Checked patterns start from the candidates of `canon` | A value is found in the writings in which it is known |
| D-10 | The checksum decides, with the shape, the network or the office code where a checksum alone is weak | S-6; one in ten random numbers passes a Luhn digit |
| D-11 | A custom expression is RE2 with every repetition bounded, at most 500 instructions and 128 characters of match | The cost of a call is bounded when the policy is written, and a value has a largest size |
| D-12 | A pattern's or a term's value is of kind `other` with the tenant's label | The vault of 16.2 already holds labelled values: no new kind, no migration of the vault |
| D-13 | Terms are found without regard to capitals and spacing, and stored as the policy writes them | One token for one term |
| D-14 | Containment holds between any two stages | An e-mail address with a known surname in it is one value |
| D-15 | The allow list leaves a value that lies wholly inside an allowed occurrence, and never a part of a value | The tenant's own name stays in clear; "Rossi" allowed does not uncover "Mario Rossi" |
| D-16 | The language of the labels is of the call, not of the scope | The number is the identity; reading accepts both |
| D-17 | A policy whose content was lost refuses its calls; the recovery never deletes a policy | Fail closed (S-3) |
| D-18 | A policy that needs the recognizer is refused when written where none is configured, and its calls are refused when it does not answer | S-3 |
| D-19 | No gateway grant, no `analyse`, no `scope_required` | 16.4 adds what 16.4 reads |
| D-20 | The corpus and the criterion of the measurement are fixed in §10, and the measure part is not read while the patterns are written | A figure measured on what the rules were written for says nothing |
| D-21 | No new built-in role; three permissions | Editing policies is given knowingly, with a custom role |
| D-22 | Limits are constants | As 16.2 D-16 |

## 13. Open points

Each has a recommendation, and the design above applies it unless the point changes an accepted decision.

| # | Point | Recommendation |
|---|---|---|
| O-1 | **What the direct API finds when no policy applies.** As 16.2 (known values, names and addresses), or all eight kinds? | **As 16.2.** PSN-02 says that without a policy nothing more is replaced; every test of 16.2 stays true; a tenant that wants more writes a policy of one line. The other answer finds more by default and makes a phone-like order number a token for tenants that asked for nothing |
| O-2 | **`detect: known` under a policy.** Refused, or allowed because the caller of the direct API chooses its texts anyway? | **Refused.** S-2: no member of a request weakens a policy. A program that needs only known values is given an account that is exempt, which is visible and audited |
| O-3 | **Terms, allow values and expressions are sealed**, shown only with `write`, and in clear in the tenant's own declarative file | **As designed** (§6.3). In clear in the row they would be personal data in backups, in a log of PostgreSQL that records parameters, and in what `read-only` reads. The price is one sealing a write and one opening a call |
| O-4 | **Dates of birth.** The pattern after "nato il" is cheap (one expression) and, on what could be tried, precise (no match in 8,310 messages, 37 of them with a date). It finds only an announced date, and a token in place of a date stops a model from computing an age (S-13) | **They stay in clear; no kind.** The guide gives the expression as a custom pattern with the label the tenant chooses, and part A0 measures it on an invented set so that the guide has figures. A kind named "birth date" would promise what a pattern after two words cannot give, would need a label reserved after 16.2 (§9), and PSN-11 states the limit already. To be looked at again when the first integrator has tried sending the age |
| O-5 | **`unreadable` is stored now** though only 16.4 reads it; `analyse` and "a scope is required" wait for 16.4 | **As designed.** The epic puts "what to do with content that cannot be read" in this sprint's policy, and from the first day the setting is audited and cannot be lowered without `weaken`. The other two are S-14 and S-4, which the epic gives to 16.4 |
| O-6 | **Exempt models are a member of the policy**, not a list of the tenant | **As designed.** One place says what protects an account. A tenant-wide list is one more table and one more answer to "why was this call not protected?" |
| O-7 | **A known value is replaced whatever the policy's kinds** | **As designed** (§6.6). The other reading lets a narrower policy show in clear a name that a scope holds and a history tokenized |
| O-8 | **Changes an accepted decision (S-6, "with the checksum where it exists").** A tax code or an Italian IBAN with one wrong character has a shape that nothing else has, and still names its holder: fifteen characters of sixteen are right. As accepted, it leaves in clear | **Replace it all the same, for `tax_code` and for an IBAN that starts with `IT`**: the checksum would accept a weak shape (card, VAT number) and never reject a strong one. Not applied: the design follows S-6. If accepted it is two rows of a table in `pattern`, and the mistyped part of the corpus shows the gain |
| O-9 | **Makes S-6 precise; read strictly, it changes an accepted decision ("the allow list is applied … on exact whole values").** If a value is left only when it *equals* an allow value, "Studio Legale Rossi" in the allow list leaves nothing: the recognizer finds "Rossi", which is not equal | **As designed** (§6.11): a value wholly inside an allowed occurrence is left; an allow value never uncovers a part of a value, which is what S-6 guards against. One line is added to S-6, as 16.2 did for its own points. If the strict reading is wanted, D-15 changes and U-3 is not met for names |
| O-10 | **No second person checks the corpus of §10**, and the same hands write generator and patterns | **Accepted with the caveat stated**, as the maintainer decided for 16.1. The measure part is drawn with its own seed and sentences and is not read while the patterns are written |

## 14. Tests

IDs continue from T-1975 and T-R182.

### Pure packages

| ID | Test |
|---|---|
| T-1976 | `pattern`: each kind as a table of accepted writings and of look-alikes that are refused; each checksum on right and wrong values (the tax code's letters for digits; IBAN lengths by country; Luhn with the networks; the VAT office code) |
| T-1977 | `pattern`: phones: the numbering rules of §6.7 one by one; announced numbers; dates, amounts, postcodes and years are no phone |
| T-1978 | `FuzzFind`: never panics; findings sorted, inside the part asked, on character boundaries, not overlapping |
| T-1979 | **The measurement of §10**: coverage of each kind on the measure part, its Wilson interval, the criterion asserted; false positives and mistyped values printed |
| T-1980 | `policy`: validation as a table: every member, every limit of §6.16, with its field and fixed sentence; no error holds an expression, a term or an allow value |
| T-1981 | `policy`: expressions: each bound of §6.8 with its sentence; the group `value`; what RE2 refuses |
| T-1982 | `policy`: `Weaker`: the table of §6.5 row by row; none against none; on 2,000 random pairs: a policy is never weaker than itself, adding never weakens, and "no less" is transitive |
| T-1983 | `policy`: the content: written then read is the same, order kept; another first byte is refused; an entry's sealed format is not a content |
| T-1984 | `detect`: the order of the stages; containment between each pair of stages (an e-mail with a known surname; a term inside an address); a partial overlap leaves a `part`; whole words |
| T-1985 | `detect`: kinds: without `name` and `address` the fake recognizer counts no request; with `name` alone addresses are dropped; **with no policy the findings are those of 16.2** on its own test texts |
| T-1986 | `detect`: terms: capitals and spacing, word boundaries, accents; the policy's writing under `normalized`, the text's under `exact`; an ordinary word as a term |
| T-1987 | `detect`: the allow list: inside an occurrence, at every stage, known values included; a run of name words that contains an allowed word is replaced whole; a phone left in another writing; `allowed` counted; nothing created |
| T-1988 | `detect`: `ordinary_words`: `always` replaces with no sign and counts none left; the default is 16.2's |
| T-1989 | `detect`: custom patterns: the label; the group `value`; whole words; two patterns on one span; leaves of a document and a number |
| T-1990 | `token`, `scope`: Italian labels for every kind and for a person; a text with labels of both languages restores; a state never stores the language |
| T-1991 | `FuzzExpression`: an expression that validation accepts compiles, never matches the empty text, and no match on a random text is longer than 128 characters |

### Database and API (`_db_test.go`)

| ID | Test |
|---|---|
| T-1992 | Migration 0041: each constraint of §6.2 with the write it refuses; forced row-level security; **the grants column by column, as each role** (the worker cannot read `sealed`; the gateway nothing); the cascade from an account and none from a policy; `compatible-from 38` |
| T-1993 | Upgrade from the previous release and from schema 40 with a vault: it rolls; the nine operations are `409 upgrade_pending` until complete; the vault is as it was |
| T-1994 | Policies: put creates and replaces; a repeat writes nothing and audits nothing; get without content; the content only with `write`; list with its cursor; delete; `policy_in_use`; `policy_limit_reached`; a member left out takes its default |
| T-1995 | The default: at most one; a put moves it in one transaction; two puts at once, 200 rounds: one default, no error but a refusal |
| T-1996 | Bindings: set, exempt, clear; `applies` in each of the four cases of §6.4; an unknown account and another tenant's are `404`; a deleted account leaves no binding; the list |
| T-1997 | **Weakening**: each row of §6.5, through a policy, a binding and the default: with `write` alone `403 weakening_refused` with the words and nothing written; with `weaken` done and audited; every change that weakens nothing passes with `write` alone |
| T-1998 | Permissions: the role matrix; `read-only` and `auditor` read no content; an organization's and a platform's key get nothing; a support action cannot carry the three; the rule against escalation |
| T-1999 | The content at rest: no column of any table holds a term, an allow value or an expression as text; a content put under another policy's `id` does not open: `policy_unusable`, the line without a value |
| T-2000 | The recognizer: a policy with names where none is configured is refused when written; under such a policy each failure of the client refuses the call and returns no text; a policy of patterns alone protects with no recognizer |
| T-2001 | The direct API: each cell of the table of §6.14; `policy` and `allowed` in the answer; a user's call takes the default; an exempt account's call is 16.2's |
| T-2002 | U-1 to U-3 end to end: a policy with kinds, an expression, terms and an allow list; protect, then restore; a JSON document stays valid and comes back equal (PSN-16) |
| T-2003 | Audit: the rows of §6.18 with their details; one row a policy when the default moves; no value in any |
| T-2004 | **Canary**, §7, and under failure |
| T-2005 | Lifecycle: the eraser deletes bindings and policies in batches; the move has both tables, orders 77 and 78, and `CheckSecrets` fails on a swapped content; T-979 and T-1593 have them |
| T-2006 | `recover-lost-kek.sql`: a policy sealed under a lost key is marked, keeps its bindings and its counts, refuses its calls, and works again once written |
| T-2007 | The isolation harness: fixtures and grants of the two tables; the lint rules without a finding |
| T-2008 | The declarative member: the shape and its errors; the plan (create, replace, not in the document, the weakening said); the order after the accounts; applied twice changes nothing; the export, with and without the content; an unknown account |
| T-2009 | The commands: one for each operation; the content from a file and from standard input; no flag takes a value |
| T-2010 | M99 and the two lines are in the references with their closed values |
| T-2011 | The budget of §11, and the worst case of §6.8 |
| T-2012 | A policy replaced and deleted while eight callers protect: every answer is that of one version of the policy, whole |
| T-2013 | The module: eight tables, six permissions, one role, two migrations, one section (replaces T-1963) |

### Repository

| ID | Test |
|---|---|
| T-R183 | The document: 314 operations; the nine have the tag and its owner; the bodies with a content are marked; no path of the tag has a parameter but `tenant`, `policy` and `service_account`, and none names a scope |
| T-R184 | No statement of the module has a parameter that can hold a term, an allow value or an expression: the list of T-R179 gains the names and descriptions of policies, kinds, settings and model names, and nothing else |
| T-R185 | ADR 0104 exists, is in the index and is linked from ADR 0102 and 0103; the guide has every limit and code of §6.16, the table of §6.5 and the figures of §10 |
| T-R186 | The corpus as the tests read it: `detect/testdata` has the measure, negative and mistyped parts, with the SHA-256 that the test states. That they are the files and the digests of the experiments is checked by hand at the end, since no Go file may name `experiments/` (T-R176) |
| T-R187 | `pattern` and `policy` are in the list of pure packages; no file of the three packages names a label of the design |

### Changed tests of earlier sprints

T-1963 is replaced by T-2013. The count of operations becomes 314. T-R178 keeps its rule for the twelve operations
of 16.2 and T-R183 states the rule of the nine. T-R179 gains the parameters of T-R184. The golden of the generated
permissions reference gains three lines. T-979 and T-1593 gain two tables. The probe's migration becomes 0042. The
count of instruments goes from 98 to 99. `TestFuzzRunsInCI` gains `FuzzFind` and `FuzzExpression`. Every other test
of 16.2 passes unchanged.

### Requirement coverage

| Requirement | Tests |
|---|---|
| PSN-02 | T-1980, T-1982, T-1994 to T-1998, T-2003, T-2008, T-2009 |
| PSN-03 | T-1976, T-1977, T-1981, T-1986, T-1989, T-2002 |
| PSN-12 | T-1979, T-1985 |
| PSN-13 | T-2000, T-2001, T-2006 |
| PSN-09 | T-1999, T-2003, T-2004, T-R184 |
| PSN-16 | T-1989, T-2002 |
| S-6 | T-1984 to T-1988 |
| TEN-08, AZ-02, AZ-04 | T-1992, T-1998, T-2007 |

## 15. Definition of done for this sprint

- §10 is answered in §18 with every run, and the corpus and the criterion were committed **before** the first
  commit of `pattern` that is not a test.
- Every test of §14 passes, the full suite in CI; `make generate-check secrets` pass.
- No value in any output: T-1999, T-2004. Nothing real in a test, a corpus or a document.
- With no policy, the direct API is 16.2's: its tests pass unchanged.
- A tenant with policies is deleted and moved correctly (T-2005).
- ADR 0104 is merged as `proposed`; the guide, the references, the ownership map and the data model are current;
  S-6 of the proposal has its line.
- §18 "As built" is written at closing.

## 16. Consequences for later sprints

- **16.4**: §6.20.
- **16.5.** The export kind of the policies and their content; the proof of the move; the measured figures of §10
  and the limits of §6.7 in the documentation of the release.
- **Epic 10.** The content of a policy in the threat model; the two fuzz targets.

## 17. Risks, and what was verified

### Verified while designing (2026-12-24)

| Fact | How |
|---|---|
| Where a policy enters `detect` and `psadmin`: one caller of `Find`, one of `Recognize`; containment only for a recognized piece | `detect/pipeline.go:62`, `:91-113`, `:332-369`; `psadmin/protect.go:109`, `:164` at `4a06eeb` |
| `canon` cuts candidates for phones and for groups of letters and digits, and none for an e-mail | `canon/canon.go:165-183`, `:193`, `:262` |
| The labels of both languages are reserved; `Label` writes English | `token/token.go:50-71`, `:81`; its callers `scope/protect.go:97`, `:219` |
| The members and steps of a tenant's document in use are 10 to 110; a section exports with a list of what it left out | `kernel_sections.go:31-35`, `:52-56`; `gwdeclare/sections.go:23-26`, `:46-50`; `cbdeclare/sections.go:20-23`; `declare/sections.go:35-36` |
| A row that follows a service account cascades from it; a handler resolves account names one by one | `0028_connections.sql:55-65`; `cbadmin/connections.go:136-159` |
| A handler can ask a second permission of the request's principal | `internal/kernel/admin/audit_read.go:62` |
| The module's permissions end at rank 1260 and its role has order 150; the recognizer reaches the module as an option that is nil when none is configured | `perm/perm.go:23-30`; `cmd/pandokos/modules.go:78-81` |
| The move's orders of the module are 71 to 76; the eraser has eight statements | `lifecycle.go:13-56`; `psstore/lifecycle.go:25-31` |
| The corpus has about 250 values of each of four structured kinds a part, and no card or VAT number: at most 0.985 at the lower end with every value found, so a new corpus is needed | counted on `corpus/*.jsonl`; Wilson |
| With 2,000 values the criterion allows 11 misses; with 1,000, 3; with 500, none | a script outside the repository |
| **A rough trial of the patterns**: e-mail, phone, tax code and IBAN written as regular expressions with their checks in Python find 1,000 of 1,000 on the tuning part of the existing corpus, with no finding in a message outside a labelled value (2,773 messages, with addresses and postcodes) | a script outside the repository; easy writings only |
| **The cost of custom expressions**: Go 1.27, 4 cores at 2.1 GHz, the machine busy with other work: 20 expressions on 60,000 bytes of prose in 50 ms, on a text written to be slow in 63 ms; one expression of 484 instructions on that text in 25 ms. The parser itself refuses nested repetitions over 1,000. The shortest and the longest match are computed from the syntax tree in 50 lines | a Go program outside the repository |
| **Dates of birth**: one expression after the announcing words matches none of 8,310 messages, 37 of which hold a date, and each of eight invented sentences written for it; five sentences with another date are not matched | a script outside the repository |
| Free identifiers (§4) | `git grep` on every local branch and `origin/main` |

**Not verified**: anything on PostgreSQL (the partial unique index under two writers, the cascade, the times of
§11); the patterns on cards and VAT numbers, and on the difficult writings of §10; the size of a sealed value of
786,432 bytes through the kernel's `Seal`, which was read and has no limit of its own but was not run; the
declarative member against the real planner; the lines of `psadmin`, which were moving; the recovery script.

### Risks

- **R-1. A pattern misses a writing that real texts have.** The criterion is on invented texts (§10). The misses
  that an installation finds become rows of the corpus; a custom expression is the tenant's way out meanwhile.
- **R-2. False positives spoil answers.** A phone-like number, eleven digits with a right check. Measured and
  reported; a tenant removes a kind from a policy, which is a weakening and is audited as one.
- **R-3. An allow value leaves a person in clear everywhere.** It is the tenant's choice, counted in every answer
  and visible in the audit as a weakening.
- **R-4. The content of a policy is a second store of values.** Sealed, read only with `write`, in the canaries.
- **R-5. A tenant admin weakens by mistake.** `tenant-admin` holds every permission. The audit row says it; a
  tenant that wants two people for it uses custom roles.
- **R-6. The administration process has no recognizer though the gateway pods have one.** Then a policy with names
  cannot be written. The chart gives both the sidecar (16.2 §8.2); the guide says it for other installations.
- **R-7. A policy read at every call.** One statement and one opening; measured (§11). 16.4 may cache by `version`.
- **R-8. 16.2 moves under this design.** Part A1 reads the lines again; `detect.Find` and `psadmin/protect.go` are
  the two places that matter.
- **R-9. A later Go release changes what `regexp` accepts.** The call is refused with `policy_unusable`, not served
  with a pattern missing.
- **R-10. The sprint is large**: two tables, nine operations, two pure packages, a declarative member. The plan has
  nine parts of implementation; four run side by side.

## 18. As built

Written at closing, but for the measurement, which comes before the patterns.
