---
id: SPRINT-16.2
title: The vault and the direct API
epic: EPIC-16
release: v0.7
status: todo
design: draft 2026-12-23
---

# Sprint 16.2 — The vault and the direct API

- Epic: [16 — Pseudonymization](../epic.md), section 16.2
- Implementation plan: [plan.md](plan.md)
- Decided already and not reopened here: the accepted
  [pseudonymization proposal](../../../proposals/pseudonymization-high-level-design.md) (S-4, S-5, S-6, S-10, S-12,
  S-13, sections 4.2 and 9). "S-n", "X-n" and "§4.2 of the proposal" refer to it; "§n" alone refers to this document.
- What exists: [sprint 16.1](../16.1-the-recognizer/sprint.md) (the module, empty; `recognizer`, `names`, `rules`).
- Executable model whose rules the Go code reproduces:
  [experiments/pseudonymization](../../../../experiments/pseudonymization/README.md) (`vault_model.py`, `roles.py`,
  `tolerance.py`, `structured.py`).
- Risk class: **high** (a new store of personal data; the first module whose administration role opens what it
  sealed; texts in clear in request and response bodies)
- Records it follows: ADR 0008 and 0033 (sealed values, cryptography in one place), 0055 and 0063 (logs), 0060
  (roles), 0065 (the audit chain), 0067 and 0068 (deletion, erasure in backups), 0074 (fuzzing), 0082 (rolling
  upgrades), 0088 (modules), 0102 (the recognizer). It writes **ADR 0103**.

## 1. Outcome

After this sprint a tenant's program can replace personal values in texts with tokens and get them back later,
through the administration API.

- **A vault for each scope.** A scope is a name the caller chooses (a contact, a case). Inside it a value keeps its
  token from one call to the next. Each word of a name has its own token (`<NAME_1> <SURNAME_2>`); every other kind has
  one token for the whole value (`<PHONE_1>`). Numbers are never used twice, not even after an erasure.
- **Declared people.** A caller that has records can declare the people of a scope. A declared name is then written
  as `<PERSON_3:NAME_1 SURNAME_2>`. People, first names and surnames share one counter, and a person takes its number
  when it is declared.
- **Seven operations**: protect, restore, check, register, remove, erase, retire; five more read and set scopes and
  the tenant's settings.
- **What protect finds here**: the values the scope already knows, the values the caller declared, and, through the
  recognizer of 16.1, names and addresses. Patterns, terms and policies are 16.3.
- **Nothing in clear at rest.** A value is stored sealed in the module's key domain and found with a keyed
  fingerprint. No value is in a log, a metric, a trace, an audit row, an event, an error or an idempotency record.
- **A tenant that leaves** takes its vault with it or loses it whole, from the first migration: the deletion erases
  the six tables, and the move of an organization carries them. Their proof and the export are 16.5.

Nothing changes in `llm-gateway`: the port, the header of the scope, tokens for one call and streaming are 16.4.

## 2. Scope

### In scope

1. Two early measurements, before anything is built on them: X-6 on foreign names (§5.9) and the load of auditing
   each restoration (§5.14).
2. In the kernel's vault library: `Sealer.Session`, which seals, opens and fingerprints many values with one use of
   the data key (§5.3). In the API generator: a mark for the bodies that carry personal values (§5.12).
3. Migration `0039_role_names.sql` (kernel) and `0040_pseudonymization.sql` (module): six tables (§5.2).
4. The pure packages of the module: `token`, `canon`, `role`, `jsontext`, `scope` (§5.4 to §5.9).
5. The store: reading a scope, the lock, the counters, sealing (§5.3, §5.10).
6. Twelve operations of the administration API under the tag `pseudonymization`, their commands, three permissions
   and one built-in role (§5.11, §5.12).
7. Audit, metrics, logs; the canary tests (§5.13, §5.14, §6).
8. The minimum of the lifecycle: the eraser, the six tables in the move, the gate on the upgrade, the worker job
   that deletes unused entries (§5.15).
9. ADR 0103, the guide, the references (plan part E).

### Not in scope

- Checked patterns, terms of the tenant, policies, allow lists, the language of the labels, refusal for protected
  accounts (16.3). The slots of stages 2 and 3 exist in the pipeline and are empty.
- The `Pseudonymizer` port, the scope in a header, tokens for one call, streams, markers, the cache of the
  recognizer's results, counts in the usage, grants for the gateway role (16.4).
- The kind of the tenant export, the offline proof of the move, the documentation of measured limits, the last count
  of X-4 (16.5).
- Deciding who is who. Realistic fake values. Any change to `llm-gateway` or to a released migration.

## 3. Requirements claimed

The meaning is in [the requirements](../../../../docs/requirements/README.md).

| ID | Claimed here | Left |
|---|---|---|
| PSN-01 | The module replaces and restores; the guide says that pseudonymized data is still personal data | the tenant's choice of kinds (16.3) |
| PSN-04 | In full for a call that names a scope (§5.2 to §5.6) | "without a scope, tokens for one call" (16.4) |
| PSN-05 | In full (§5.11) | |
| PSN-08 | Erasure of a scope, a person, a value; unused entries; the tenant's deletion (§5.8, §5.15) | the proof with backups in the documentation (16.5) |
| PSN-09 | For every output of this sprint (§6) | counts in the usage (16.4) |
| PSN-13 | For the direct API: a protect that needs the recognizer and cannot have it is refused (§5.6) | protected accounts (16.3, 16.4) |
| PSN-14 | In full (§5.6, stage 1) | |
| PSN-16 | For the direct API (§5.7) | answers of models (16.4) |
| PSN-10 | The rows are deleted and carried, as invariants (§5.15) | claimed by 16.5 |

## 4. Repository layout

```text
internal/kernel/vault/session.go            NEW: one use of a data key for many values
internal/apigen, internal/kernel/adminapi   the mark x-pandokos-values; four problem codes
internal/kernel/store/migrations/sql/0039_role_names.sql
internal/modules/pseudonymization/
  module.go  lifecycle.go  retention.go     tables, key domain, Register; the eraser, the move, the worker job
  token/        the shape of a token: parse, format, near misses; limits; fuzz
  canon/        per kind: the key of identity, the text restored, the words of a name
  role/         first name or surname: position and lists
  jsontext/     escapes decoded with their positions; a valid document rewritten
  scope/        the rules of one scope, in memory and without I/O: the Go form of vault_model.py
  detect/       the stages of protect in order; calls recognizer and rules
  psstore/      statements, the lock, the counters, sealing through vault.Session
  psadmin/      the handlers of the twelve operations, over the kit
  perm/         three permissions, one role
  migrations/sql/0040_pseudonymization.sql  migrations.sum  migrations.go
  queries/sql/*.sql  + generated
  names/        gains the counts of holders in memory (§5.5)
api/openapi/admin.v1.yaml                   tag `pseudonymization`, 12 operations
internal/cli/pseudonymization.go            the commands
internal/telemetry/pseudonymization.go      M93 to M98
experiments/pseudonymization/               tolerance.py with foreign names; vault_golden.py
test/probe/sql/0039_probe.sql               -> 0041_probe.sql
docs/adr/0103-…md, docs/operations/pseudonymization.md, the references
```

`scope` imports `token`, `canon`, `role` and nothing that does I/O. `detect` adds `recognizer`, `rules`, `names`,
`jsontext`. Only `psstore` imports the kernel's `vault` and `store`.

## 5. Architecture

### 5.1 The module and where the API is served

`pseudonymization.New(o)` keeps the contract of `internal/kernel/module/module.go`. `Tables()` are the six of §5.2;
`Permissions()` and `Roles()` come from `perm`; `Migrations()` is its directory; `Lifecycle()` has `Erase` and `Move`;
`EventTypes()`, `Sections()` and `ExportKinds()` stay empty (no event is published in this sprint; the declarative
kind comes with the policies of 16.3; the export is 16.5).

`Register`, with the admin role: a `vault.Sealer` in the domain `vault.NewDomain("pseudonymization", "token-vault")`
(label `pandokos/pseudonymization/v1/token-vault`, `internal/kernel/vault/domain.go:53`), and the part
`psadmin.New(…).Part()`. With the worker role: the job `Pseudonymization retention`.

**The direct API is part of the administration API** (O-1): its operations are in `api/openapi/admin.v1.yaml`, the
source of truth of the API, so they get the generated server and client, the permission check, the problem format
and the commands with no new machinery. Sprint 16.1 already builds the recognizer's client for a process with the
admin role (`cmd/pandokos/serve_pseudonymization.go:26-33`). The consequence, stated plainly: **the process with the
admin role opens personal values**, which it never did for credentials (the admin role has no privilege on a sealed
credential). The gateway role gets no grant on these tables in this sprint.

### 5.2 Data model

Six tables, all with `tenant_id` first in the primary key, the foreign key to `tenant`, forced row-level security
with the one policy `tenant_isolation`, and the statement trigger `tenant_open`, as
`internal/modules/credentialbroker/migrations/sql/0028_connections.sql`. The SQL is in plan part C2.

| Table | Holds | Notes |
|---|---|---|
| `pseudonymization_settings` | one row a tenant: `default_restore`, `default_similar_words`, `unused_retention_days` (null: never) | created on first write; without a row the defaults are `normalized`, off, never |
| `pseudonymization_scope` | `id`, `name` (unique in the tenant, immutable), `restore` (immutable), `similar_words`, `retired_into`, `version`, `entries`, `people`, `created_at`, `erased_at` | the row that is locked; it is never deleted while the tenant lives, so that its counters outlive an erasure |
| `pseudonymization_counter` | `scope_id`, `series`, `last` (0 to 999,999) | one row for each series of numbers of a scope; a trigger refuses a `last` that goes down |
| `pseudonymization_entry` | `id` (the record the sealed value is bound to), `scope_id`, `kind`, `label`, `number`, `role`, `as_number`, `alias_of`, `lookup` (16 bytes), `key_version`, `sealed`, `created_at`, `last_used_on` | never updated but for `role`, `alias_of` and `last_used_on` |
| `pseudonymization_person` | `id`, `scope_id`, `external_id` (the caller's `id`), `number`, `active` | |
| `pseudonymization_person_entry` | `person_id`, `form`, `position`, `entry_id` | `form` 0: a value of the person; 1 and up: one declared name, its words in order |

**Kinds and series.** `kind` is one of `name`, `address`, `email`, `phone`, `tax_code`, `iban`, `card`, `vat`,
`text` (token-shaped input, §5.4) and `other` (a value the caller labelled; `label` holds the label, empty
otherwise). A series is `name` for the words of names **and for people**, `other:<LABEL>` for a labelled value, and
the kind for the rest. The kinds are fixed words, not the labels a model sees: the language of the labels can change
in 16.3 without touching a row.

**Constraints.**

| Constraint | Why |
|---|---|
| `UNIQUE (tenant_id, scope_id, kind, lookup)` | the last defence against two entries for one value (§4.2 of the proposal); `label` is inside `lookup` |
| `UNIQUE (tenant_id, scope_id, kind, label, number)` on entries; `UNIQUE (tenant_id, scope_id, number)` on people | a number names one thing |
| `number` and `last` between 1 (0) and 999,999 | six digits (S-5) |
| the counter trigger | a number is never issued twice, whatever a handler does |
| `scope.restore <> 'exact' OR NOT similar_words` | S-5 |
| `person_entry.entry_id` references the entry with no cascade | an entry cannot go while a declared name holds it: the code deletes the whole name first (§5.8) |
| `scope.retired_into` references a scope of the tenant, not itself | |
| `octet_length(sealed)` between 30 and 640; `octet_length(lookup) = 16` | a value is at most 512 bytes |
| `name`, `external_id`: `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$` | an identifier, not a sentence: no space, no `@`, no `+` (O-5) |

**Indexes** besides the keys: `entry (tenant_id, scope_id)` for the read of a scope (it is the prefix of both unique
indexes), `entry (tenant_id, last_used_on)` for the retention, `person_entry (tenant_id, entry_id)`, `scope
(tenant_id, retired_into)` where not null.

**Grants** (the matrix of `test/isolation/spec.go`):

| Role | settings | scope, counter, person, person_entry | entry |
|---|---|---|---|
| `pandokos_admin` | select, insert, update | select, insert; update of the listed columns; delete of `person` and `person_entry` | select, insert, delete; update of `role`, `alias_of`, `last_used_on` |
| `pandokos_worker` | select | select; delete (the eraser; the retention deletes `person_entry`) | select of every column **but `sealed`**; delete |
| `pandokos_gateway` | none | none | none |

**Sizes.** An entry is about 190 bytes with a short value, about 350 with its three indexes. A tenant with 100,000
scopes of 30 entries holds 3 million rows, about 1 GB. A scope row is about 150 bytes and stays after its erasure.

### 5.3 Keys, sealing and the blind index

- **One domain**, (`pseudonymization`, `token-vault`): its encryption subkey seals the values and its fingerprint
  subkey makes the blind index (`internal/kernel/vault/envelope.go:72`, `:136`), as the proposal says.
- **One use of the data key for many values.** Today `Sealer.Seal` reads and unwraps the data key for each value
  (`sealer.go:153`). The kernel gains:

  ```go
  // Session is one use of a tenant's data key in the sealer's domain. It seals, opens and fingerprints any number
  // of values; it holds the derived subkeys, never the data key, and every formatting path prints the marker.
  func (s *Sealer) Session(ctx context.Context, tx store.Tx, id tenant.ID) (*Session, error)
  func (b *Session) Seal(recordID string, plaintext []byte) ([]byte, error)   // the format of DataKey.Seal
  func (b *Session) Open(recordID string, sealed []byte) ([]byte, error)      // the caller clears the result
  func (b *Session) Fingerprint(message []byte) ([]byte, error)               // 16 bytes
  func (b *Session) KeyVersion() int32
  func (b *Session) Created() (created bool, kekVersion string)               // for the audit row data_key.create
  ```

  It ensures the data key as `Seal` does, unwraps once and builds a `DataKey`. The format on disk does not change: a
  value sealed by a session opens with an `Unsealer` of the same domain and the reverse. A request makes one session
  and uses it in both of its transactions (§5.10). Its errors are those of `Seal` (`*SealError`, `ErrUnavailable`).
- **What is sealed.** The associated data are the kernel's: the label of the domain, the tenant, the entry's `id` and
  the key version (`envelope.go:47`). The token is bound as the proposal says, inside the value: the plaintext is
  `0x01`, `kind`, `0x00`, `label`, `0x00`, the number in decimal, `0x00`, `n` or `-` (`as_number`), `0x00`, the text
  to restore. When an entry is opened, kind, label, number and the mark are compared with the row's columns; a
  difference is a failure of integrity: nothing is returned, the answer is `internal`, and the line names no value.
- **The blind index** is `Fingerprint(0x01 ‖ scope id (16 bytes) ‖ kind ‖ 0x00 ‖ label ‖ 0x00 ‖ mark ‖ 0x00 ‖ key of
  identity)`: HMAC-SHA-256 under the fingerprint subkey of the tenant's data key in this domain, cut to 16 bytes. The
  tenant is in the key, the scope in the message: **the same value has another index in another scope and in another
  tenant**, so the rows do not show that two contacts share a name. The key of identity is §5.5. An index cannot be
  turned back into a value; who holds the tenant's data key can test a guess.
- **No clear value reaches a statement.** Every parameter that derives from a value is an index or a sealed value, so
  a statement log of PostgreSQL holds none (T-R179).

### 5.4 Tokens

```text
token   = "<" *SP ( word / person ) *SP ">"          at most 120 characters
word    = LABEL "_" NUMBER
person  = "PERSON_" NUMBER ":" word *7( SP word )    at most 8 words
LABEL   = 2*16 capital letters A to Z
NUMBER  = a digit 1 to 9, then at most 5 digits
```

Labels in this sprint: `PERSON`, `NAME`, `SURNAME`, `ADDRESS`, `EMAIL`, `PHONE`, `TAXCODE`, `IBAN`, `CARD`, `VAT`,
`TEXT`, and the labels of the scope's `other` values, which may not be one of these. `NAME` and `SURNAME` both read
the series `name`: **the number is the identity, the label a help for the model** (S-5).

- **Reading** accepts spaces next to the brackets (`< NAME_5 >`) and nothing else (PSN-07).
- **A near miss** is `<`, spaces, a label of the list above in any case, at most one of space, `_`, `:` or `-`, a
  digit, at most 100 characters that are not brackets, `>`, when it is not a token. `<h1>`, `<a href="…">` and
  `<name@example.com>` are neither. `check` also reports a token without brackets (`NAME_5`); `protect` does not
  treat it as token-shaped.
- **Token-shaped input is a value like another.** In a text that is not declared protected, every token and near miss
  becomes `<TEXT_n>` (kind `text`, key the exact characters) and comes back as it was: a token typed by a user never
  returns a value.
- **A text declared protected** (`protected: true`): its tokens are checked against the scope. One the scope knows
  stays as it is and is not analysed again; one it does not know, and every near miss, becomes `<TEXT_n>` and is
  listed in the answer. The rest of the text is analysed as any other.
- **A text is restored once**: the result of `restore` is never searched again.

### 5.5 Identity, restoration and labels

**The key of identity** says when two written forms are one entry (`canon`):

| Kind | `normalized` | `exact` |
|---|---|---|
| `name` (one word) | NFC; case folded; `’` is `'`; no space after an apostrophe; a particle and its word joined by one space. Accents count: "Nicolò" and "Nicolo" are two | the characters as written |
| `phone` | digits only; a leading `00` or `+`, then `39`, is dropped when ten digits or fewer remain | as written |
| `email` | case folded | as written |
| `tax_code`, `iban`, `card`, `vat` | upper case, no spaces, dots or hyphens | as written |
| `address` | case folded; runs of spaces and of `, . ;` are one space | as written |
| `other`, `text` | as written | as written |

**What is restored** is a function of the entry alone (rule 1 of §5.8). `exact`: the characters as first written.
`normalized`, a name: the key with a capital at the start, after an apostrophe and on a particle ("De Luca",
"D'Angelo"; "McDonald" comes back as "Mcdonald"); any other kind: the form first stored, trimmed, with runs of
spaces as one. It never changes afterwards, also when the value is declared later in another form.

**Words of a name.** A particle (the list of `rules`) or a part ending in an apostrophe belongs to the word that
follows; "Anna Maria" is two words. A name of more than 8 words is not a name: its words are separate tokens.

**First name or surname** (`role`, the rule `both` of `roles.py`): position decides unless the lists say clearly
otherwise; a word alone follows the lists, and is a surname after a title ("sig.", "dott."). The lists are those of
16.1 used as they are; their files already hold the holders of each name, which `names.parse` drops today
(`names.go:69-86`): the package keeps them and gains `Holders(word) (first, last int)`. The role is decided when the
entry is created and stored; a declaration with `given` and `family` replaces it. So the same word has the same label
in every text. The figures of S-5 came from the lists of single towns; the sprint measures the rule again on the
product's lists (T-1909) and reports them.

**A declared person** is written around the tokens of its words when a run of name words, one space apart, is a
declared name of exactly one active person of the scope: two words in any order, three or more as declared, one word
if declared alone. No word of the run may come through a similar word. `<PERSON_3>` without words is not restored and
is reported as incomplete; `<PERSON_3:NAME_1>` restores the word; the number of the person is not read when
restoring.

### 5.6 Protect, in order

`detect` in the request: `all` (default) or `known`.

1. **Limits** (§5.12), then the scope: read by name, created with the tenant's defaults if absent. A retired scope
   is §5.8.
2. **Decode.** JSON escapes are decoded into a view of the text that remembers where each character came from
   (§5.7). Everything below works on the view.
3. **Token-shaped parts** (§5.4) are taken out first: nothing inside them is analysed.
4. **Stage 1, known values.** The values of the scope that are not names, the longest first, on the boundaries of
   words and numbers, compared by their key of identity. Then the name words the scope knows, ignoring capitals and
   accents. **A known word that is also an ordinary word** (`names.Common`) needs a second sign: a capital inside a
   sentence, a name word beside it, a title before it, or a span of the recognizer of 0.15 or more on it. Those left
   are counted in the answer (`ordinary_left`).
5. **Stages 2 and 3** (patterns, terms): empty here.
6. **Stage 4**, with `detect: all` only: `recognizer.Client.Analyze` on the views of all the texts in one request,
   then `rules.Find` on each. A `Name` finding is name words; an `Address` finding is one value. With `known` the
   recognizer is not called and the rules do not run.
7. **Overlaps.** The earlier stage wins; what a later finding still covers outside it is replaced too. Every span is
   whole words. Adjacent name words, one space apart, form a run.
8. **Assign** (`scope`, pure): for each value its entry, or a new one with the next number of its series; similar
   words (§5.9); the person of a run (§5.5). New entries are written under the lock (§5.10).
9. **Write the text**: each span replaced by its token, from the view back to the characters it came from; a JSON
   document as §5.7.

**When the recognizer does not answer** (S-3, PSN-13). With `detect: all`, a recognizer that is not configured, does
not answer, is late, refuses the size or answers something invalid refuses the whole call: no text is returned, with
or without tokens, and nothing is written. There is no fall back to the rules alone and no setting that continues.

| Outcome of the client (16.1, §5.3) | Answer |
|---|---|
| no address configured | `409 recognizer_not_configured` |
| `too_large` | `413 recognizer_too_large` |
| `timeout` | `504 recognizer_timeout` |
| `unavailable`, `overloaded`, `blocked`, `invalid_response`, `contract_mismatch`, `model_mismatch` | `503 recognizer_unavailable`; the log line has the outcome |

A value that becomes known while a call runs is found from the next call on.

### 5.7 Texts with JSON inside (S-13)

- **Any text**: `\n`, `\t`, `\"`, `\\`, `\/` and `\uXXXX` (pairs included) are decoded for the analysis only. A span
  found in the view is replaced in the original characters it covers, so `"Ciao\nMario"` loses "Mario" and keeps
  `\n`, and `Nicol\u00f2` is one word.
- **A valid document** (the text, trimmed, is a JSON object or array): only strings change, keys included. A number
  that is to be replaced becomes a string; its entry has `as_number`, which is part of its identity, and on
  restoration such a token that is the whole of a string is written back as a number. The output is checked: valid,
  and the keys of each object still distinct, or the call is refused (`422 json_not_preserved`).
- **Restoring a valid document**: tokens are looked for in the decoded strings (so `\u003cNAME_1\u003e` is read),
  and a restored value is written with JSON escaping. In any other text `\u003c` and `\u003e` are read as brackets
  and the value is written as it is.

Not guaranteed, as S-13 says: XML, HTML, YAML, a document that is cut.

### 5.8 The rules of a scope

`scope` is the Go form of `vault_model.py`: a state (entries, similar words, people, counters) and pure functions
`Protect`, `Restore`, `Check`, `Register`, `Remove`, `Erase`. Its eight rules, each a named switch that only the
tests turn off:

| Rule of the model | In the product |
|---|---|
| numbers never reused | the counters, and their trigger |
| input tokens are literals | §5.4 |
| literals have a key | the same token-shaped text has the same `<TEXT_n>` |
| case folded for ordinary words | the key of identity of §5.5 for every word |
| two words in any order | §5.5 |
| no person through an alias | §5.5 |
| register clears an alias | §5.9 |
| removal keeps the links | `remove` sets `active` false and keeps `person_entry` |

**Register** (S-12) works person by person. For each: the person by `external_id`, created with the next number of
the series `name` or kept with its own; its names and values replaced by those of the call; every word and value
looked up or created; the stored role replaced where the caller gave `given` and `family`. Repeating a call changes
nothing and writes no audit row. **Remove** ends the declaration: the tokens still restore and the person is no
longer written. **Erase** takes one of four things:

| Selector | Deletes |
|---|---|
| `people` | of each person, declared or removed: the words and values no other active person has, the similar words that pointed at them, the person. Its number is not issued again |
| `values` (texts, with an optional kind) or `tokens` | those entries, every declared name that holds one of them (the whole name, never a part: "Mario Rossi" must not become "Mario"), the similar words that pointed at them |
| `all: true` | every entry and person of the scope and of the scopes retired into it. The scope rows stay, with their counters and `erased_at` |

After any of them the tokens no longer restore: they are reported as unknown.

**Retire** `scope` into `into` (S-4). Both exist, differ, and `into` is not retired. In one transaction: the scope
gets `retired_into`; every scope retired into it is pointed at `into` (a chain is never longer than one); **each
counter of `into` is raised to that of the retired scope where it is lower**. Nothing is moved or renumbered. Then:

- **New texts go to the other**: `protect`, `register` and `remove` on a retired scope work on its successor, and
  the answer names the scope whose tokens it holds.
- **Its tokens still restore**: with the retired scope named, a number up to the counter it had when it was retired
  is its own; a higher one is its successor's. Because the successor's counters were raised, the two never overlap.
- **A text declared protected** follows the same rule, so a history kept with tokens stays right under the name it
  always used.
- **The limit, stated** (O-4): a text protected under the retired scope before the merge restores right only with
  that scope named. Under the successor's name its numbers are the successor's own.
- Erasing the successor erases both; erasing the retired scope alone erases its entries.

### 5.9 Similar words

Only in a scope with `similar_words` on, and never with `exact`. When a **new** name word arrives that is in no list
(`names.Known`), is not an ordinary word and has five letters or more, and exactly one name word of the scope is one
slip away from it (one letter changed, added, missing, or two neighbours exchanged) and that word is declared or in
the lists, the new word gets its own entry and number and **its `alias_of` names the other**: its token is the
other's. Never the reverse. A person is never written through it.

- **Reported and recorded**: the answer of `protect` lists the tokens given this way, and the transaction writes one
  audit row with the two numbers.
- **Ending it**: declaring the word (`register`) clears `alias_of`, with an audit row; erasing the word or its target
  deletes it. Turning the option off stops new ones and leaves those that exist, as the model does. A text already
  sent keeps the other name.
- **X-6 first.** S-5's figure (the word of another person exchanged in at most 0.06% of cases) is for Italian
  names. Step A0 of the plan measures foreign names before any of this is built: `tolerance.py` with a population of
  at least 2,000 first names and 2,000 surnames of the languages most spoken by foreign residents, those the lists
  hold and those they do not, 20,000 scopes. **Passed** when the word of another person is exchanged in at most
  0.2% of the cases and the upper end of the 95% interval is at most 0.5%. **Failed**: `similar_words` is left out
  of the sprint (the column stays, `on` is refused with `409 invalid_state`, part C5 skips it) and the result goes to
  the maintainer (O-7). A rough trial while designing is in §12.

### 5.10 The lock, concurrency and several instances

Every read is a plain transaction of the tenant. Every write of a scope first locks its row:
`SELECT … FROM pseudonymization_scope WHERE id = $1 FOR UPDATE`, after `SET LOCAL lock_timeout = '2s'`. The lock is
PostgreSQL's, so two instances behind a load balancer are two transactions like any other.

**Protect in two phases.**

1. *Read, no lock.* The scope with its entries, people and counters, opened with the request's session. Then the
   recognizer, outside any transaction. Then the pure assignment.
2. *Write, only if something is new.* Lock the scope. If its `version` is the one read, the assignment stands; if
   not, the scope is read again under the lock and the assignment is computed again on it, with the recognizer's
   answer kept (it depends on the text alone). Then: the counters raised, the new entries sealed and inserted,
   `entries` and `version` raised, the audit rows, commit.

So a call that creates something behaves as if all of it happened at its lock, and one that creates nothing as if it
happened at its read. The recognizer never runs inside a transaction or under a lock.

| Case | What happens |
|---|---|
| Two calls bring the same new word | the second waits, reads again, finds the entry: one token |
| The lock is not obtained in 2 s | `503 scope_busy` with `Retry-After: 1`; nothing was written; the caller repeats the call |
| The caller goes away, or the request passes 30 s | the transaction rolls back; a number that was taken is not issued |
| The unique constraint fires all the same | the transaction is run once more from the read; a second time is `internal`, with the name of the constraint in the line |
| `erase`, `remove`, `register`, `retire`, the retention job, a change of options | each locks the scope and raises `version`; a protect in flight computes again |
| `retire` | locks the two scopes in the order of their `id`; a protect that finds, under its lock, that its scope was retired gives up the transaction and starts again on the successor (at most twice) |
| `erase` with `all` | reads the scopes retired into it, locks all in the order of `id`, reads the set again |
| A reader during a write | is not blocked: `restore`, `check` and a protect with nothing new take no lock |
| The process stops between the phases | nothing was written |

A number may never be shown: the entry of a similar word has its own number and its token is the other's. Numbers
are never compacted.

**Last use.** `last_used_on` is a date. An operation that reads or creates entries updates those whose date is
before today, in one statement outside the lock: at most one write an entry a day (§4 of the proposal).

### 5.11 The operations

Tag `pseudonymization`, `x-pandokos-owner: pseudonymization`. Every path starts with
`/v1/tenants/{tenant}/pseudonymization`. **The scope is a member of the body, never of the address** (S-4: it is not
to be logged, and addresses are). Every body is marked `x-pandokos-values` (§5.12). No operation takes an
`Idempotency-Key` (§6).

| Operation | Method and path | Permission | Request | `200` |
|---|---|---|---|---|
| `protectTexts` | `POST /protect` | `pseudonymization:protect` | `scope`, `texts[] {text, protected?}`, `detect?` | `scope`, `texts[]` (same number and order), `counts[] {kind, known, created}`, `similar_words[]`, `unknown_tokens[]`, `ordinary_left` |
| `restoreTexts` | `POST /restore` | `pseudonymization:restore` | `scope`, `texts[]`, `strict?` | `texts[]`, `restored`, `unknown[]`, `incomplete[]`, `near[]` |
| `checkTexts` | `POST /check` | `pseudonymization:protect` | `scope`, `texts[]` | `known`, `unknown[]`, `incomplete[]`, `near[]`; never a value |
| `registerPeople` | `POST /people/register` | `pseudonymization:protect` | `scope`, `people[]` | `scope`, `people[] {id, person, created}`, `entries_created` |
| `removePeople` | `POST /people/remove` | `pseudonymization:protect` | `scope`, `people[]` (ids) | `removed` |
| `eraseValues` | `POST /erase` | `pseudonymization:manage` | `scope` and one of `people[]`, `values[] {text, kind?}`, `tokens[]`, `all` | `entries`, `people`, `scopes` |
| `retireScope` | `POST /scopes/retire` | `pseudonymization:manage` | `scope`, `into` | the scope |
| `configureScope` | `POST /scopes/configure` | `pseudonymization:manage` | `scope`, `similar_words?`, `restore?` | the scope; creates it if absent; `restore` only then |
| `describeScope` | `POST /scopes/describe` | `pseudonymization:manage` | `scope` | the scope |
| `listScopes` | `GET /scopes` | `pseudonymization:manage` | `limit`, `cursor` | scopes, by name |
| `getPseudonymizationSettings` | `GET /settings` | `pseudonymization:manage` | | the settings |
| `updatePseudonymizationSettings` | `PATCH /settings` | `pseudonymization:manage` | members present change | the settings |

- A scope in an answer: `id`, `name`, `restore`, `similar_words`, `retired_into` (a name), `entries`, `people`,
  `created_at`, `erased_at`. Never a value, an index or a counter.
- `restoreTexts` with `strict: true` and anything not restored answers `409 tokens_not_restored`, with the positions
  of the texts in `errors`, and restores nothing. Without it, what is not restored stays as it was and is listed.
  The lists hold tokens as they were written, each once, at most 200 a list.
- A person of `registerPeople` (S-12): `id`; `names[]`, each `{text}` or `{given?, family?}` (O-3); `phones[]`,
  `emails[]`, `addresses[]`, `tax_codes[]`, `ibans[]`; `others[] {label, value}`. A member that is not of the schema
  is refused.
- `protectTexts` and `registerPeople` create the scope they name; `restoreTexts`, `checkTexts`, `removePeople`,
  `eraseValues`, `retireScope` and `describeScope` answer `404 not_found` for one that does not exist, the same as
  for another tenant's.
- **Commands**: `pandokos pseudonymization protect|restore|check|register|remove|erase|retire`, `… scope
  list|describe|configure`, `… settings get|update`. Texts and people come from a file or from standard input,
  **never from a flag**: an argument is visible to every process of the host.

### 5.12 Permissions, limits, errors

**Permissions**, declared by `perm` with owner `pseudonymization`, scope tenant, ranks 1240 to 1260 (the catalogue
ends at 1230), none of them a permission a support action may carry (`authz.Permission.Support` false):

| Permission | Allows | Built-in roles besides `owner` and `tenant-admin`, which hold every tenant permission |
|---|---|---|
| `pseudonymization:protect` | protect, check, register, remove | `pseudonymization-user` |
| `pseudonymization:restore` | restore | none |
| `pseudonymization:manage` | erase, retire, scopes, settings | none |

`pseudonymization-user` is the role that lets a program use the module (order 150, `Members` false), as
`connection-user` for the broker: step 8 of the checklist in `CONTRIBUTING.md`. Its name is reserved by the kernel
migration 0039, in the form of `0029_role_names.sql`. **Restoring and erasing have no default holder**: a program
gets them through a custom role, which is a decision the tenant takes knowingly (O-8). `read-only`, `auditor` and
`developer` hold none of the three (none ends in `:read`). An organization's or a platform's principal gets nothing
(`authz.Decide`).

**Limits**, constants in this sprint, each in the guide:

| What | Limit | Answer over it |
|---|---|---|
| The body | 1,048,576 bytes (the kernel's) | `413 request_too_large` |
| Texts of a call | 256 | `400 invalid_request`, field `texts` |
| One text; all the texts | 20,000; 60,000 characters (the recognizer's, 16.1 §5.2) | `400 invalid_request` |
| A value, a word | 512 bytes; a value of `other`, 256 | `400 invalid_request`; a word found in a text that is longer is refused the same way |
| A label of `other` | 2 to 16 capital letters, not a label of §5.4 | `400 invalid_request` |
| People of a call; names of a person; values of a person for each kind | 100; 16; 16 (`others` 32) | `400 invalid_request` |
| Entries of a scope; people of a scope | 10,000; 1,000 | `409 scope_limit_reached` |
| A number | 999,999 | `409 scope_limit_reached` |
| The wait for the lock | 2 s | `503 scope_busy` |
| The recognizer | its configured timeout (10 s by default) | `504 recognizer_timeout` |
| The whole operation | 30 s | `503 unavailable` |

**New problem codes**, each with a fixed sentence in `internal/kernel/admin/problem.go`: `scope_busy` (503),
`scope_limit_reached` (409), `tokens_not_restored` (409), `json_not_preserved` (422), `recognizer_not_configured`
(409), `recognizer_unavailable` (503), `recognizer_timeout` (504), `recognizer_too_large` (413). Existing ones:
`invalid_request`, `not_found`, `invalid_state` (similar words with `exact`; `restore` on an existing scope;
retiring into a retired scope), `upgrade_pending`, `unavailable`.

**A body that carries personal values.** The decoder names an unknown member in its error
(`internal/kernel/adminapi/runtime.go:458`), except for a body with a member `secret`, because a caller may have put
the secret where a name belongs (`:459`). The same holds here: an object keyed by names of people is a common shape.
The generator gains the keyword `x-pandokos-values: true` on a request schema; for such a body an unknown member is
answered "has a member that is not part of this body" and its name is not repeated (O-2).

### 5.13 Metrics and logs

No instrument and no line has a tenant, a scope, a person, a token or a label of `other` (ADR 0055).

| Instrument | ID | Kind | Attributes |
|---|---|---|---|
| `pandokos.pseudonymization.requests` | M93 | counter | `pandokos.pseudonymization.operation` (the seven of S-10), `…outcome` (`ok`, `invalid`, `refused`, `busy`, `limit`, `error`) |
| `pandokos.pseudonymization.duration` | M94 | histogram, seconds | the same |
| `pandokos.pseudonymization.values` | M95 | counter | `…kind` (the ten of §5.2), `…value` (`known`, `new`) |
| `pandokos.pseudonymization.tokens` | M96 | counter | `…token` (`restored`, `unknown`, `incomplete`, `near`) |
| `pandokos.pseudonymization.lock.wait` | M97 | histogram, seconds | none |
| `pandokos.pseudonymization.retention.entries` | M98 | counter | none |

| Log line | Level | Fields |
|---|---|---|
| `pseudonymization refused` | warn | `request_id`, `operation`, `code`, `recognizer_outcome` |
| `pseudonymization entry unreadable` | error | `request_id`, `cause` (`authentication`, `binding`) |
| `pseudonymization retention applied` | info | `entries` |
| `pseudonymization retention failing` | warn | `error_class`, `sqlstate`, `failures` |

The request line of the administration API is unchanged: it has the operation and the status, never a body
(`internal/kernel/admin/admin.go:277-299`).

### 5.14 Audit

One row of the tenant's log in the transaction of the change. Resource type `pseudonymization_scope`, resource
identifier the scope's `id`. **A detail holds numbers and counts**: no value, no name of a scope, no identifier of
the caller's.

| Action | Detail |
|---|---|
| `pseudonymization.restore` | `texts`, `restored`, `not_restored`, `tokens` (as `NAME_1`, each once, at most 200), `truncated` |
| `pseudonymization.register`, `.remove` | `people` (as `PERSON_3`), `entries_created` |
| `pseudonymization.erase` | `selector`, `entries`, `people`, `scopes` |
| `pseudonymization.retire` | `into` (an `id`) |
| `pseudonymization.similar_word` | `word` and `taken_for` (two numbers); `cleared: true` when a declaration ends it |
| `pseudonymization_scope.configure`, `pseudonymization_settings.update` | each changed member, old and new |
| `data_key.create` | as every first sealed value of a tenant (`admin.RecordDataKey`) |

Protecting is counted, not audited (S-10). No member of a detail is called `token`: the audit refuses a detail with
that key (`internal/kernel/audit/audit.go:73`, `internal/telemetry/log.go:14-20`), hence `tokens`.

**Restoring**: the transaction reads the entries, writes the row and commits; only then are the values opened and
the answer written. A restoration that cannot be recorded returns nothing.

**The load, measured first.** The row is written under the lock of the tenant's chain
(`0015_reports_audit.sql:246`), which is held until the commit, so the restorations of one tenant are one after the
other. Step A0 measures, before `restore` is built: 1, 8 and 32 callers on one tenant, each transaction an indexed
read of five rows and one audit row; and the same with a second tenant beside. **Confirmed** when one tenant sustains
100 audited restorations a second with the 95th percentile of the transaction at most 25 ms, and the second tenant's
does not change. **Not confirmed**: the maintainer decides (O-6); the fallback is a table of the module,
`pseudonymization_restoration`, written without the chain as `connection_call` is, read through the API and deleted
by the worker, and PSN-09's "audited" is amended.

### 5.15 Lifecycle: the minimum now

- **Deletion of a tenant.** `Lifecycle().Erase` deletes the scopes of the tenant of the session, whose counters,
  entries, people and links go by their foreign keys, and the settings row; it returns 0. The deleter calls it at
  every step (`internal/kernel/lifecycle/deleter.go:261`), so the rows are gone before the data key. The six tables
  join `moduleErased` (`test/isolation/erasure_test.go:50`).
- **Move.** The six tables are records of the move, in the order settings, scope, counter, entry, person,
  person_entry, after `tenant_data_key`. Without a class T-1593 fails
  (`internal/kernel/move/inventory134_db_test.go:108`), and "excluded" would lose the vault. Rows travel as they are:
  the sealed values open and the indexes still match at the destination, because both come from the data key, which
  travels. `Columns` names `pseudonymization_entry` and `CheckSecrets` opens each of its values and compares the
  bound token (step 6 of the checklist). The proof on a real move is 16.5.
- **A lost key.** `deploy/postgres/recover-lost-kek.sql` removes what was sealed under a lost data key: it gains the
  entries, with the names that hold them.
- **The gate.** A worker of v0.6 does not know this eraser, and the built-in role is safe only once a custom role
  with its name is excluded. Every operation of the module answers `409 upgrade_pending` until an upgrade to schema
  40 or later was declared complete (`store.DB.UpgradeCompleted`), as `createConnection` does.
- **Rolling.** Both migrations are additive and declare `compatible-from 38`, the schema of v0.6.0
  (`test/upgrade/PREVIOUS` on `main`).
- **Unused entries.** The worker job runs hourly, tenant by tenant (as `callRetention`,
  `internal/modules/credentialbroker/retention.go`): for a tenant with `unused_retention_days`, the entries whose
  `last_used_on` is older are deleted, scope by scope under its lock, 1,000 a transaction, with every declared name
  that holds one. Declaring a value is a use. Without the setting nothing is deleted.

## 6. No value in any output

| Output | How it is ensured |
|---|---|
| Logs | The module's lines are the four of §5.13, with fixed fields. Its errors are values with a code and never wrap a text: `internal error` logs `err.Error()` (`admin.go:839`). A panic logs its type and stack, not its value |
| Error bodies | `detail` is the fixed sentence of the code; a field error names a member of the schema and a rule. An unknown member is not repeated (§5.12). Positions are numbers |
| Metrics, traces | Closed attributes (§5.13). The module sets no span attribute and no span name from a request |
| Audit | Numbers and counts (§5.14) |
| Events | None is published: `EventTypes()` is empty |
| Idempotency records | The kernel stores the salted hash of a body and the whole answer only for an operation that declares the `Idempotency-Key` parameter (`internal/kernel/admin/idempotency.go:48`). None of the twelve does, so a header sent all the same is ignored and nothing is stored. Protect and register are safe to repeat by themselves |
| The database | Values sealed; indexes keyed; no clear value in a statement (§5.3) |
| The recognizer | Receives the texts, as in 16.1; its client's errors hold no byte of a body |
| Answers | `Cache-Control: no-store`, as every answer of the API (`admin.go:229`) |
| The commands | Never a value in a flag; nothing is printed but the answer |

**Canary tests** (T-1951, T-1952): values built at run time are planted as texts, names, phones, labelled values,
values to erase, **names of unknown members**, a scope name and a person identifier. Searched: the captured log at
debug level, the metrics text, the spans of a test exporter, every row of the tenant's and the platform's audit log,
the event and idempotency tables, every error body of the invalid requests, and **every column of every table as
text**. Only the answers of `protect` to its own caller, of `restore`, and the requests to the fake recognizer may
hold one; the scope name and the person identifier only in their own columns. A second test forces failures (a key
that does not unwrap, a database that goes away, a recognizer that echoes its request, a panic) and searches again.

**Erasure and backups, said as it is.** Erasing a scope, a person or a value deletes rows. It is immediate in the
database. It is **not** cryptographic erasure: the tenant's data key still exists, so the sealed rows in a backup or
in an archived log can be opened by who holds that copy and the key-encryption key, until the copy expires. Deleting
the tenant destroys its data key; a backup holds the wrapped key too, so that is complete when the backups expire or
the key-encryption key version is destroyed (ADR 0068). What is never sealed: the names of scopes, the identifiers
of people, labels, kinds, numbers, counts and dates. The caller must put no personal data in them; the alphabet of
§5.2 is a guard, not a proof.

## 7. Performance

Budget on the reference server (2 vCPU, 4 GB, PostgreSQL beside), **without the time of the recognizer**, at the
95th percentile:

| Call | Scope of 100 entries | of 10,000 |
|---|---|---|
| protect, a chat message, nothing new | 10 ms | 60 ms |
| protect, three new words | 20 ms | 70 ms |
| restore, five tokens, with its audit row | 15 ms | 15 ms |
| check | 8 ms | 8 ms |

T-1961 measures them with 1 and 8 callers and writes the table to the report; it asserts them only with
`PANDOKOS_TEST_BUDGET=enforce`, as T-1899. Protect reads the whole scope, so its time grows with the scope: that is
why a scope is bounded (O-9). The cryptography is not what costs (§12).

## 8. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | The direct API is twelve operations of the administration API | One document, one generator, one way to check a permission. The admin role opens values (O-1) |
| D-2 | The scope is in the body; the operations are `POST` | S-4: it must not be logged |
| D-3 | The rules are a pure package that mirrors the model; the store and the handlers hold no rule | The model is the specification; its properties and its traces test the Go code without a database |
| D-4 | Protect reads the whole scope and searches in memory | Stage 1 needs the values in clear (ordinary words, phones in several forms, similar words). One read; a scope is bounded |
| D-5 | The lock is the scope's row, taken only to write, after reading again by `version` | The recognizer stays outside; readers are never blocked; nothing new to operate |
| D-6 | Counters are rows with a trigger that only lets them grow, and a scope row outlives its erasure | "Never reused" is the database's, not a handler's |
| D-7 | One `Session` of the kernel for a request | One unwrap; the format on disk is the kernel's |
| D-8 | The token is bound inside the sealed value and compared | The proposal; the associated data stay the kernel's |
| D-9 | The index holds the scope | Two scopes with the same name show nothing in common |
| D-10 | Kinds are fixed words; labels are computed | 16.3 changes the language of labels without a migration |
| D-11 | The role of a word is stored when it is first seen | The same word has the same label in every text |
| D-12 | Retiring raises the successor's counters | The numbers of the two scopes never overlap after the merge, so a name is never restored for another |
| D-13 | With `detect: all` a recognizer that does not answer refuses the call | S-3, PSN-13 |
| D-14 | No `Idempotency-Key` | The kernel would store a hash of the texts and the answer |
| D-15 | The gateway role gets no grant | Least privilege until 16.4 uses it |
| D-16 | Limits are constants | Nothing to configure wrongly; 16.3 may move some into a policy |
| D-17 | Both measurements come first and can stop a part | The epic asks it |

## 9. Tests

IDs continue from T-1903 and T-R177, free on `main` and on this branch.

### Pure packages

| ID | Test |
|---|---|
| T-1904 | `token`: the grammar of §5.4 as a table: spaces at the brackets, people of 1 to 8 words, the limits; `Format` then `Parse` is the identity |
| T-1905 | `token`: near misses, and what is none (`<h1>`, a link, an address in brackets); a token without brackets for `check` only |
| T-1906 | `FuzzParse`: never panics; spans sorted, inside the text, not overlapping |
| T-1907 | `canon`: the key and the restored text of each kind, the table of §5.5; `exact` keeps every character |
| T-1908 | `canon`: the words of a name: particles, apostrophes `'` and `’`, "Anna Maria", nine words |
| T-1909 | `role`: the four cases of S-5, a title before a word alone, a declaration; the shares on the names of the final set of 16.1, reported, with floors set from the counts |
| T-1910 | `names`: `Holders` equals the data files; the predicates are unchanged (T-1866) |
| T-1911 | `jsontext`: every escape with its positions; `"Ciao\nMario"`; `Nicol\u00f2`; pairs; `\u003c` |
| T-1912 | `jsontext`: a valid document: only strings change; a number becomes a string and comes back a number; keys that would collide refuse; 400 invented documents in the shapes of `structured.py` |
| T-1913 | `FuzzDocument`: a valid document stays valid when any string part is replaced, and after values with quotes and new lines are restored |
| T-1914 | `scope`: **the invariants of the model** on 4,000 seeded histories of 25 calls: an issued token restores the same text; a number never changes meaning; a person never has the number of a word; nobody's word replaces another's; the same text gives the same tokens; an erased person leaves no word of its own; a typed token never returns a value; the label does not change what is restored; no person through a similar word; no similar word while the option is off |
| T-1915 | `scope`: each of the eight rules switched off breaks at least one invariant of T-1914 |
| T-1916 | `scope`: **the traces of the model**: on 300 histories written by `vault_golden.py`, the Go code gives the same tokens |
| T-1917 | `scope`: the order of the calls does not change which words share a token (1,000 shuffles) |
| T-1918 | `scope`: texts declared protected: known tokens kept and not analysed, unknown ones and near misses made `<TEXT_n>` and listed; restoring twice is not restoring once |
| T-1919 | `scope`: retired scopes: the rule of §5.8 on 1,000 histories with a merge at a random point; counters raised; a chain stays of one; erasing the successor erases both |
| T-1920 | `scope`: similar words, the table of §5.9, each condition alone; never the reverse; a declaration clears it |
| T-1921 | `scope`: people: two words in any order, three as declared, two people with one name never told apart, a name declared alone, removed, erased, a word shared with somebody never declared |
| T-1922 | `scope`: numbers after the erasure of a value, a person and a scope; a person takes the next number of the series `name`; a full series refuses |
| T-1923 | `detect`: the order of the stages and overlaps; an ordinary word with each sign and with none, counted; a token is not analysed |
| T-1924 | `detect`: with `all`, no recognizer and each failure of the client give their code and no text; with `known` the fake recognizer counts no request |

### Kernel

| ID | Test |
|---|---|
| T-1925 | `vault.Session`: 50 values with one unwrap (the provider counts); what it seals an `Unsealer` opens and the reverse; `Fingerprint` equals `DataKey.Fingerprint`; another tenant, record, domain or version does not open; it prints the marker; the creation of the data key is reported |
| T-1926 | Generator and runtime: a body marked `x-pandokos-values` does not repeat an unknown member; every other body answers as before |
| T-1927 | The eight codes: status, title and sentence; in the document's list |

### Database and API (`_db_test.go`)

| ID | Test |
|---|---|
| T-1928 | Migrations 0039 and 0040: each constraint of §5.2 with the write it refuses; forced row-level security; the triggers; the grants; `compatible-from 38` |
| T-1929 | Upgrade from the previous release: it rolls; every operation is `409 upgrade_pending` until complete; a custom role named `pseudonymization-user` is reported |
| T-1930 | A protected value is sealed; **no column of any table holds it as text**; the same value has another index in another scope and another tenant |
| T-1931 | A sealed value put under another entry's number does not open: `internal`, the line without a value |
| T-1932 | Two callers with the same new word get one token; with the lock bypassed by a seam, the unique constraint and the second run give the same |
| T-1933 | **Concurrency**: 8 goroutines on two pools, 400 random calls on three scopes (protect, register, remove, erase, retire, restore). After: the invariants of T-1914 that a database can show, numbers unique, no index twice, every answer of protect restores to its text |
| T-1934 | A held lock: `503 scope_busy` within 2.5 s with `Retry-After`, nothing written; `restore`, `check` and a protect with nothing new answer meanwhile |
| T-1935 | A change between the two phases (a seam erases a person): the assignment is computed again and the answer is that of a call made after it |
| T-1936 | `retire` against protect and against the opposite `retire`, 200 rounds: no deadlock, one outcome, the rule of §5.8 holds |
| T-1937 | `erase` of a person against `register` of the same; `erase` with `all` against protect |
| T-1938 | `last_used_on`: one update an entry a day, none on the calls that follow (a clock seam) |
| T-1939 | UC-24: protect, then restore much later, `normalized` and `exact`; the counts |
| T-1940 | Restore: only that scope's values; another scope's tokens are unknown; what is not restored is listed; `strict` refuses and restores nothing; a value that looks like a token is not restored twice |
| T-1941 | Check: unknown, incomplete, near; no value in the answer |
| T-1942 | Register and remove: before and after the messages; a repeat changes nothing and audits nothing; a person replaced; `{text}` and `{given, family}`; labelled values; an unknown member refused and not repeated |
| T-1943 | UC-25: erase by person, by value, by token and with `all`; the tokens are unknown afterwards; no selector, or two, is refused |
| T-1944 | Retire through the API: new texts, old tokens, a protected text, the erasure of both |
| T-1945 | Scopes: list, describe, configure; `restore` cannot change; similar words with `exact` refused |
| T-1946 | Settings: read, update; a new scope takes them, an existing one keeps its own |
| T-1947 | Every limit of §5.12: its status, code and field; nothing written |
| T-1948 | Permissions: the role matrix; another tenant's scope is `404`; an organization's and a platform's key get nothing; a support action cannot carry the three; `pseudonymization-user` holds one; the rule against escalation |
| T-1949 | An `Idempotency-Key` on each operation: no row in the table, no replay |
| T-1950 | Audit: the rows of §5.14 with their details; 300 tokens give 200 and `truncated`; protect writes none but for a similar word and the first data key |
| T-1951 | **Canary**, §6 |
| T-1952 | **Canary under failure**, §6 |
| T-1953 | PSN-16 through the API: documents with names as keys, numbers, escapes; valid after protect, equal after restore |
| T-1954 | With a fake recognizer: names and addresses become tokens; the address is one token; the views are sent in one request |
| T-1955 | The eraser: a tenant with a full vault is deleted, the six tables empty before the data key goes; T-979 has them |
| T-1956 | The move: classes, orders, columns; `CheckSecrets` opens every entry and fails on a swapped one; T-1593 passes |
| T-1957 | The retention job: none without the setting; with it, old entries and the names that hold them go, a used one stays; batches; the two lines |
| T-1958 | `recover-lost-kek.sql` removes the entries sealed under a lost data key |
| T-1959 | The isolation harness: fixtures and grants of the six tables; the lint rules L-01 to L-26 without a finding |
| T-1960 | M93 to M98 and the four lines are in the references with their closed values; no attribute names a tenant |
| T-1961 | The budget of §7 |
| T-1962 | The load of the audit (§5.14), kept as a benchmark |
| T-1963 | The module: its name, six tables, three permissions, one role, its migration; no event type, section or export kind (replaces T-1886) |
| T-1964 | The commands: one for each operation; texts from a file and from standard input; no flag takes a value |

### Repository

| ID | Test |
|---|---|
| T-R178 | The document: the tag and its owner, twelve operations, 305 in all; every body of the tag is marked; none takes an `Idempotency-Key`; no path has a parameter but `tenant` |
| T-R179 | No statement of the module has a parameter that can hold a value in clear: the text parameters of its queries are the listed ones (names of scopes, identifiers, kinds, labels, roles) |
| T-R180 | ADR 0103 exists, is in the index and is linked from ADR 0033, 0088 and 0102; the guide has every limit and code of §5.12 |
| T-R181 | The ownership map has the packages and the six tables; `sqlc.yaml` has both directories |
| T-R182 | `experiments/` has the two scripts and the README their results; no Go file reads it (T-R176) |

### Changed tests of earlier sprints

T-1886 (the empty module) is replaced by T-1963. The count of operations (`test/repo/api_test.go:658`) becomes 305.
The golden of roles and the generated permissions reference gain their lines. T-979 and T-1593 gain six tables. The
probe's migration becomes 0041. The count of instruments goes from 92 to 98. `TestFuzzRunsInCI` gains `FuzzParse` and
`FuzzDocument`. T-1866 is unchanged and must pass.

### Requirement coverage

| Requirement | Tests |
|---|---|
| PSN-04 | T-1904, T-1914 to T-1917, T-1922, T-1925, T-1930 to T-1933 |
| PSN-05 | T-1939 to T-1945, T-1948 |
| PSN-08 | T-1943, T-1955, T-1957 |
| PSN-09 | T-1950 to T-1952, T-1930, T-1949, T-R179 |
| PSN-13 | T-1924 |
| PSN-14 | T-1923, T-1942 |
| PSN-16 | T-1911 to T-1913, T-1953 |
| S-5, S-12 | T-1907 to T-1909, T-1918 to T-1921 |
| S-4 (retire) | T-1919, T-1936, T-1944 |
| TEN-08, AZ-02, AZ-04 | T-1948 |

## 10. Definition of done for this sprint

- Every test of §9 passes, the full suite in CI; `make generate-check secrets` pass.
- X-6 and the load of the audit are answered in §13 with their figures, **before** the parts that depend on them
  were built; a failure has the maintainer's decision recorded.
- The budget of §7 is in §13 as measured, with the machine.
- No value in any output: T-1951, T-1952, T-1930. Nothing real in a test or a document.
- A tenant with a vault is deleted and moved correctly (T-1955, T-1956).
- ADR 0103 is merged as `proposed`; the guide, the references, the ownership map and the data model are current.
- §13 "As built" is written at closing.

## 11. Consequences for later sprints

- **16.3.** Stages 2 and 3 fill the slots of §5.6; a pattern uses `canon` for its kind. A policy takes the place of
  `detect` for protected accounts and may only add to it. The language of labels is a table beside §5.4; the names
  of the kinds do not change. The eight codes of §5.12 are kept; more may be added. A town alone is a `NAME` today.
  The settings row can become a member of the declarative document with the policies.
- **16.4.** The port calls `detect` and `psstore`, not `psadmin`. The gateway role needs its grants by a migration
  and its isolation test. "One vault query" is the read of §5.10, three statements today: the port may join them.
  Tokens for one call are a `scope` state that is never stored. Reading tokens without brackets in the arguments of
  tools is its decision; `token` has the function.
- **16.5.** The export kind; the proof of the move; the wording of §6 on erasure in the documentation.
- **Epic 10.** The vault and the admin role that opens it in the threat model; the two fuzz targets.

## 12. Risks and open points

### What was verified while designing (2026-12-23)

| Fact | How |
|---|---|
| `Seal` ensures, reads and unwraps the data key at each call; the associated data are label, tenant, a UUID and the key version; the fingerprint is 16 bytes of HMAC-SHA-256 under a subkey of the domain | `internal/kernel/vault/sealer.go:153-195`, `envelope.go:24`, `:47`, `:136` |
| The idempotency store is used only when an operation declares the header; it then keeps a salted hash of the body and the answer, up to 262,144 bytes | `internal/kernel/admin/idempotency.go:21`, `:48`, `:105`; `internal/kernel/idem/idem.go:120`, `:273` |
| The request line of the administration API has no body, path or tenant; an error that is not SQL is logged with its text | `internal/kernel/admin/admin.go:277-299`, `:839` |
| The decoder repeats the name of an unknown member, except for a body with `secret` | `internal/kernel/adminapi/runtime.go:458-463` |
| An audit detail is at most 8,192 bytes and is refused if a key is `token` or ends in `_token` | `internal/kernel/audit/audit.go:20`, `:73`; `internal/telemetry/log.go:14-20` |
| The audit rows of a tenant are written one after the other, under the lock of its chain | `internal/kernel/store/migrations/sql/0015_reports_audit.sql:246`; ADR 0065 |
| The generator admits no `oneOf` | `internal/apigen/main.go`; `docs/reference/admin-api.md`, "The accepted subset" |
| The administration listener writes for at most 60 s; a body is at most 1 MiB | `internal/server/server.go:219-220`; `internal/kernel/admin/admin.go:39` |
| The lists drop the holders when they are read; 3,112 first names and 70,182 surnames have a count | `names/names.go:69-86`; `awk` on the data files |
| A new built-in role needs a kernel migration of the same release and the gate | `CONTRIBUTING.md`, "Adding a module", step 8; `0029_role_names.sql` |
| Every table with a tenant must be in an erasure group and in the move's inventory | `test/isolation/erasure_test.go:50-102`; `internal/kernel/move/inventory134_db_test.go:108` |
| Free on `origin/main` and here: tests from T-1904 and T-R178, metrics from M93, ADR 0103, migrations from 0039 (`main` has 0038 and the probe at 0039), 293 operations, ranks from 1240, role order 150 | `git grep` on both |
| Cryptography is not the cost: 10,000 values opened in 2.0 ms, 20 sealed in 16 µs, 1,000 indexes in 1.1 ms | a Go benchmark outside the repository, 4 cores at 2.1 GHz |
| X-6, a rough trial: of 213 common foreign names typed by hand, 195 are already in the lists; in 39,068 invented scopes the name of another person was taken for a registered one 4 times (0.01%), always "Yulia" and "Yuliya". 38 pairs of the 213 are one slip apart ("Ivanov", "Ivanova"; "Ahmed", "Ahmad") and are kept apart because both are listed | a script outside the repository, with `one_slip` of `link.py` and the product's lists |

**Not verified**: which database role runs `CheckSecrets` of the move (the worker has no privilege on `sealed`);
anything on PostgreSQL (the lock, the times of §7, the load of the audit: these are steps of the
plan); the rule of `roles.py` on the product's lists; rare foreign names, which the lists hold less often than the
common ones of the trial; the memory of the lists with their counts; the generator with the new keyword.

### Risks

- **R-1. A wrong name in a text.** A similar word, or an old text restored under the successor of a retired scope.
  The first is off by default, reported and recorded; the second is a stated limit (O-4).
- **R-2. The admin role opens personal values.** A process that held no readable secret now reads the vault. Its
  grants, its canaries and the threat model answer it; it is the price of D-1 (O-1).
- **R-3. A caller puts personal data in a scope name or an identifier.** They are stored in clear and outlive an
  erasure. The alphabet refuses the common shapes; the guide says it; they are in no log or audit row (O-5).
- **R-4. The Go rules differ from the model.** The properties, the eight switches and the traces (T-1914 to T-1916)
  are the defence; concurrency, retired scopes and protected texts are not in the model and rest on their own tests.
- **R-5. Auditing each restoration slows a tenant.** Measured first (§5.14).
- **R-6. X-6 fails on rare foreign names.** Then `similar_words`, which the first integrator needs, is not in the
  release as designed.
- **R-7. A large scope makes protect slow.** Bounded at 10,000 entries and measured (§7).
- **R-8. The first label of a word is wrong and stays** ("Rossi" alone and in no list is a first name in 23% of the
  cases of S-5). It confuses a model and never changes what is restored; a declaration corrects it.
- **R-9. Scope rows are never deleted.** A tenant that erases a million contacts keeps a million small rows until it
  is deleted.
- **R-10. The sprint is large**: six tables, twelve operations, a kernel addition. The plan has nine parts of
  implementation; the pure ones run in parallel.

### Open points

**M** needs the maintainer, because it changes something accepted, risks personal data or costs money; **T** is
technical and follows the recommendation unless the maintainer objects.

| # | | Point | Recommendation |
|---|---|---|---|
| O-1 | M | The direct API on the administration listener means that the admin role reads and opens the vault and calls the recognizer, and that calls of programs, several a turn, arrive where administrators work. The alternative is the inference listener, as the brokered call: no document, no generated client, a hand-written protocol | The administration API (D-1). Say it in ADR 0103 and in the security model |
| O-2 | M | S-12 says that an unknown member is refused "with an error that names it". A member's name can be a value (objects keyed by the names of people), and PSN-09 forbids values in error messages. The two cannot both hold | Do not repeat the name; say that a member is not part of the body. It is the kernel's rule for bodies with a secret |
| O-4 | M | S-4: "nothing is moved or renumbered". So a text protected under a scope before it was retired restores right only with that scope named; under the successor's name its numbers mean other words, and nothing can tell | Accept and document, with its mirror: an old token of the successor sent under the retired name is read as the retired scope's, and a value both scopes knew has two tokens. Raising the successor's counters (D-12) removes every other case |
| O-5 | M | Names of scopes and identifiers of people are stored in clear, are not erased with the people (the row keeps the counters) and travel in bodies. A caller that uses a phone number as a scope name defeats this | Keep them in clear with the alphabet of §5.2, out of logs, audit and metrics, and say it in the guide. Sealing them costs a seal for each new scope and an open for each row of a list |
| O-6 | M, if not confirmed | The audit of each restoration under the lock of the tenant's chain | Measure first (§5.14). Under the threshold: the module's own table, and PSN-09 amended |
| O-7 | M, if it fails | X-6 on foreign names | Measure first (§5.9). If it fails `similar_words` is left out and reported; nobody narrows the rule alone |
| O-3 | T | The generator has no union, so a name cannot be "a text or an object" as the example of S-12 writes it | `names[]` of objects: `{text}` or `{given, family}` |
| O-8 | T | Default roles: only `protect` has one. A program that restores or erases needs a custom role | As designed: reading and destroying personal data is not a default |
| O-9 | T | Protect reads the whole scope; 10,000 entries and 1,000 people at most | Keep. A blind index for each word would save the read and need a second one for the search that ignores accents |
| O-10 | T | `detect` defaults to `all`, so an installation without a recognizer must say `known` in every call | Keep: the default must not be the one that can leave a name in clear unnoticed |
| O-11 | T | No operation only undoes a similar word: declaring the word does, as the proposal says | Keep |
| O-12 | T | A JSON number has an entry of its own, so a phone written as a number and as a string has two tokens | Keep: only so can it come back as a number |
| O-13 | T | The retention deletes declared values too, unless they were declared again within the period | Keep: unused is unused; declaring is a use |
| O-14 | T | `names` gains the counts in memory, a change to a package of 16.1 that the lists' files already allow | Keep; the predicates and their tests do not change |
| O-15 | T | Labels are English and `TAXCODE` has no underscore, because a label is letters only | Keep; 16.3 sets the language |
| O-16 | T | The gateway role gets its grants in 16.4, not now as 15.1 did for the broker | Keep (D-15) |
| O-17 | T | The key of identity needs NFC, so `golang.org/x/text`, today an indirect dependency (`go.mod:39`), becomes a direct one | Keep: no new module enters the build |

## 13. As built

Written at closing.
