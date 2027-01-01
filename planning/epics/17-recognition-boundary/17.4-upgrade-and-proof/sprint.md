---
id: SPRINT-17.4
title: Upgrade, proof and 1.0
epic: EPIC-17
release: v1.0
status: in-progress
design: accepted 2027-01-01
---

# Sprint 17.4 — Upgrade, proof and 1.0

- Epic: [17 — Recognition boundary](../epic.md), section 17.4, which is the authority on scope.
- Implementation plan: [plan.md](plan.md)
- Decided already and not reopened here: the accepted [recognition design](../../../proposals/recognition-design.md)
  ("step n"; above all step 7 and its two tables), ADRs 0113 and 0114, contract version 2, and the designs of
  [sprint 17.2](../17.2-pandokos-uses-it/sprint.md) ("17.2 §n") and [sprint 17.3](../17.3-pandokos-alone/sprint.md)
  ("17.3 §n").
- **This design was written while 17.2 was being built and before 17.3 was started.** It stands on what those two
  designs say will exist. Every such claim is marked **[17.2]** or **[17.3]** and listed in §12; part 0 of the plan
  checks each on the merged code before anything is built on it. References to code are `file:line` at the commit
  this branch was cut from, which still has the module of v0.7.
- The maintainer delegated the open points. Each has the conservative choice taken (§11): none leaves a declared
  value in clear, and none takes protection away without saying it first. Those marked **M** are his to confirm.
- **Nothing in this sprint creates, signs or pushes a tag, or creates or edits a release.** The tag `v1.0.0` is the
  maintainer's alone (§5.10, T-R284).

## 1. Outcome

An installation of v0.7 becomes one of 1.0 by the procedure it already knows (stop, migrate, start), and **the rule
of step 7 holds: nobody loses protection without knowing it; what the upgrade cannot give by itself, it says
first.**

- One migration translates the stored policies and writes `it` and `IT`. One command of the 1.0 binary, run while
  v0.7 still serves, lists what will be refused and what will be protected less. A test holds the command to the
  truth: every call it announced as refused is refused, and no other.
- Every token v0.7 wrote restores to the value it replaced, and the values of v0.7 are found again. This is proved
  on a vault made by the released v0.7, not by a fixture written for the test.
- The figures of the release are measured again on the final image, a reviewer that wrote none of the changed code
  reads it, and every document says what is there. The maintainer gets one checklist.

## 2. Scope

### In scope

1. Migration 0057 (§5.2) and `pandokos upgrade check` (§5.3).
2. Three rules for a vault of v0.7, all in the place that reads its rows: a word that became reserved (§5.4), a
   phone without its prefix, `iban` and `bank_account` (§5.5).
3. The proof on a vault of v0.7: the seed, the procedure, the restore, the way back (§5.6).
4. The figures (§5.7) and the review (§5.8).
5. The documents and the closing of the epic (§5.9); the checklist of the release (§5.10).

### Not in scope

- The tag, the candidate, the release on GitHub, the advisories, the branch `release/1.0`: the maintainer (§5.10).
- Any run that costs money or calls a real provider. The measure of tokens altered by real models
  (`docs/releases/v0.7.0.md:148-160`) is **not** repeated, and the page says so (§5.7).
- Figures that need the reference server: prepared here, run by the maintainer, stated as his action.
- Converting stored values. No row of the vault is rewritten (§5.5); 17.3 rule 14 holds here too.
- A setting that turns the verdict off, a setting for the language of the labels: open points, not taken (§11).

## 3. Requirements

| ID | What this sprint does |
|---|---|
| PSN-02 | Stored policies of v0.7 name the kinds of 1.0 after the upgrade. T-2810, T-2817 |
| PSN-04 | Tokens of v0.7 restore; a word names one series in a scope. T-2805, T-2815 |
| PSN-08 | Erasing a bank account erases the `iban` row of v0.7 that holds it. T-2807 |
| PSN-09 | The command prints no personal value. T-2812 |
| PSN-11 | The limits of the upgrade are stated in the release page and the guide (§5.1, §5.9) |
| PSN-12 | The figures by kind, language and country are those of the final image (§5.7) |
| PSN-13 | What cannot be applied after the upgrade is refused, and was announced. T-2814 |
| PSN-14 | A declared phone of v0.7 is found with and without its prefix, with no recognizer. T-2806, T-2816 |
| SEC-09, R8 criterion 3 | The changed module and the recognizer are reviewed; the record says what was not (§5.8) |
| R8 criterion 4 | The upgrade test includes a vault of v0.7 of every shape. T-2813 to T-2818 |

No requirement is amended. If part 0 finds that PSN-02, PSN-03, PSN-04, PSN-11, PSN-12 or PSN-14 was not amended as
17.2 §3 and 17.3 §3 say, this sprint does it and says so.

## 4. What goes

| What | Where |
|---|---|
| The columns `ordinary_words` and `labels` of a policy, with their checks and grants | `0042_pseudonymization_policies.sql:12-13`, `:32-33`, `:101-105` |
| `name` and `iban` as kinds of a **policy** (they stay kinds of the vault) | the check of 0056 **[17.2 §5.9]** |
| The reading of `name` as `person` in `policy.Weaker`: no stored policy has an old name any more | **[17.2 §5.4]** |
| `kinds` of `PseudonymizationPolicy` as an array of any string: it is the enum of nineteen again | **[17.2 §5.10]** |
| Every sentence of §5.9 that is false today | documents |

`policy.Renamed` **[17.2 §5.4]** stays, with two readers: the command (§5.3) and the reading of an `iban` row (§5.5).

## 5. Design

### 5.1 What the upgrade gives, and what it says

The table of step 7 ("what changes for whoever uses v0.7"), row by row against the code. "Says" is: a line of
`upgrade check` (§5.3), and a sentence of the release page and of the checklist.

| Of v0.7 | After the upgrade | Gives | Says |
|---|---|---|---|
| A policy with `name`, `iban` | `person`, `bank_account` (§5.2) | the migration | a count |
| A policy with a kind, **no recognizer configured** | its calls are refused, `recognizer_not_configured` (17.2 §5.4). In v0.7 Pandokos found six kinds alone | nothing can | **`refused`**, first in "Read this first" |
| A tenant with a policy or a vault | language `it`, country `IT` (§5.2) | the migration | a count |
| `ordinary_words: always`, with a recognizer | a name word found alone is judged, and may stay (17.3 §5.6). A name declared whole is always replaced | nothing: no setting turns the verdict off (17.3, M-3b) | **`less`** |
| `ordinary_words: second_sign`, no recognizer | every occurrence of a known name word is replaced: more than v0.7 | — | a note |
| `labels: en` (the default, `policy/policy.go:71-73`) | labels follow the tenant's language (17.2, D-5): new tokens read `<NOME_1>`. Old ones restore. **This is every tenant that kept the default** | nothing in 17.2's design (M-4) | a note, and the guide |
| A custom label that is now a word of a kind (`DATE`, `CODE`, `CONTO`: 70 words, 17.2 §5.7) | §5.4: its tokens restore; the policy that writes it, and that kind in those scopes, are refused | the rule of §5.4 | **`refused`** |
| A phone stored without `+39`, or with it | found in both writings, same token (§5.5) | the rule of §5.5 | the guide |
| An `iban` | known, restored as `<IBAN_n>`; the same account found or declared new is that value (§5.5) | the rule of §5.5 | the guide |
| An address stored as "Via Roma, 12", new text "Via Roma 12" | **not found as known** (17.3 §10). With a recognizer: a second token. **Without one: in clear** | nothing (M-5) | the release page, under "Read this first" |
| A name declared as one text, its words alone | with a recognizer, judged; the words v0.7 stored are still known (17.3 §5.5) | — | the guide |
| A mistyped tax code or Italian IBAN, a phone after "tel", a town taken for a name | v0.7 replaced them by its patterns and lists (`docs/operations/pseudonymization.md:643-653`); 1.0 replaces what its recognizer finds | measured, not promised: T-2821 | the release page names each class found less than 90 times in 100 |
| A policy file with `ordinary_words`, `labels`, no `kinds`; the member `detect` | refused when written (17.2 §5.4) | — | the checklist, phase C |

**What cannot be translated**, in one place: the verdict on a word under `always`; the vocabulary of labels; an
address that differs by a sign, without a recognizer; whatever T-2821 shows. None is hidden in a default.

### 5.2 Migration 0057

`internal/modules/pseudonymization/migrations/sql/0057_upgrade_from_v07.sql`. **A migration and not a command**: the
kinds of a policy are a plain column (`0042…:11`), so two `CASE` arms translate them; a command would be one more
thing to forget, and `main` refuses a database of v0.7 until it is done (17.2 §1). ADR 0114 already says
"translated at the upgrade" (`docs/adr/0114-…md:56`); the sentence of step 3 that no conversion is built is about
stored **values**, and stays true.

```sql
-- pandokos:compatible-from 57
-- The upgrade from v0.7: the policies name the kinds of the recognizer's contract, every tenant that used
-- pseudonymization gets the language and the country v0.7 assumed, and what only v0.7 read leaves the schema.
-- Run twice, it changes nothing the second time. It never refuses: what it cannot give, "pandokos upgrade check"
-- lists before.

SELECT pg_catalog.set_config('app.scope', 'platform', true);

-- Forced row-level security hides the rows of every tenant from the owner too (ADR 0026): it is lifted on the two
-- tables and put back in this transaction. The row triggers are off meanwhile: no process is running to be told.
ALTER TABLE pandokos.pseudonymization_policy   NO FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_settings NO FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_policy   DISABLE TRIGGER USER;
ALTER TABLE pandokos.pseudonymization_settings DISABLE TRIGGER USER;

-- 1. The two kinds that changed name, every list in the order of 1.0 and without repeats. A policy that changes
--    gets a new version; one that does not is not touched.
WITH translated AS (
    SELECT p.tenant_id, p.id,
           ARRAY(SELECT d.k
                   FROM (SELECT DISTINCT CASE u WHEN 'name' THEN 'person' WHEN 'iban' THEN 'bank_account' ELSE u END AS k
                           FROM pg_catalog.unnest(p.kinds) AS u) AS d
                  ORDER BY pg_catalog.array_position(ARRAY[
                      'person', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
                      'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address',
                      'url', 'coordinates', 'vehicle']::text[], d.k)) AS kinds
      FROM pandokos.pseudonymization_policy p)
UPDATE pandokos.pseudonymization_policy p
   SET kinds = t.kinds, version = p.version + 1, updated_at = pg_catalog.now()
  FROM translated t
 WHERE t.tenant_id = p.tenant_id AND t.id = p.id AND t.kinds IS DISTINCT FROM p.kinds;

-- 2. Italian and Italy, which v0.7 assumed for everybody, where neither was chosen. A tenant with a policy and no
--    settings row gets one; a tenant that is being deleted does not.
UPDATE pandokos.pseudonymization_settings
   SET language = 'it', country = 'IT', updated_at = pg_catalog.now()
 WHERE language IS NULL AND country IS NULL;
INSERT INTO pandokos.pseudonymization_settings (tenant_id, language, country)
SELECT DISTINCT p.tenant_id, 'it', 'IT'
  FROM pandokos.pseudonymization_policy p
 WHERE NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = p.tenant_id)
    ON CONFLICT (tenant_id) DO NOTHING;

-- 3. The names and the two members of v0.7 leave. The kinds of the vault are not touched: a stored value keeps
--    the kind it was sealed with.
ALTER TABLE pandokos.pseudonymization_policy
    DROP CONSTRAINT pseudonymization_policy_kinds_valid,
    ADD CONSTRAINT pseudonymization_policy_kinds_valid CHECK (kinds <@ ARRAY[
        'person', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
        'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address', 'url',
        'coordinates', 'vehicle']::text[]),
    DROP COLUMN ordinary_words,
    DROP COLUMN labels;

ALTER TABLE pandokos.pseudonymization_settings ENABLE TRIGGER USER;
ALTER TABLE pandokos.pseudonymization_policy   ENABLE TRIGGER USER;
ALTER TABLE pandokos.pseudonymization_settings FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_policy   FORCE ROW LEVEL SECURITY;
```

- **The order of the kinds** is the one `policy.Normalize` gives in 1.0 **[17.2: `policy/policy.go:47-48`, `:66`
  after its change]**; the implementer copies it from the code and T-R281 holds the two equal. If 17.2 stores in
  another order, the list of the `ORDER BY` follows the code.
- **Nothing is added to a policy.** `name` is `person`, not `person` and `place`; `tax_code` stays alone, without
  `id_code`. Adding kinds would be the upgrade writing a policy nobody asked for, and `place` and `id_code` mark many
  harmless words (17.2 §11: `id_code` alone marks six numbers in ten). What v0.7 found under a name and 1.0 does not
  is measured (T-2821) and said. This is **M-2**.
- **The audit log has no row for it**: a migration is not an actor of a tenant, and the precedent writes none
  (`llmgateway/migrations/sql/0051_credential_address.sql:17-31`, the same lift of row security). The version and
  `updated_at` of a changed policy move, so a client that holds the old one sees it.
- **Rights.** The administration reads the settings by a list of columns (`0044_pseudonymization_export.sql:19-26`),
  and 17.2 §5.9 grants it `UPDATE (language, country)` and no `SELECT`. If 0056 was merged so, it cannot read the two
  columns it writes: this migration then adds `GRANT SELECT (language, country)` to the administration, and the
  report says so **[17.2]**.
- **Run twice.** The migrator applies a file once (ADR 0026). The statements are idempotent all the same: the first
  is a fixed point, the second acts where both are null, the insert does nothing on a conflict. A database restored
  and migrated again ends the same (T-2811).
- **Stopped half-way.** The file is one transaction: it is applied whole or not at all. But `migrate` commits each
  file by itself, so a failure here leaves the schema at 56, where neither v0.7 (`0045…sql:1-3` does not roll) nor
  1.0 starts. Hence the rule of the header: **no statement depends on what a tenant stored.** The kinds of v0.7 are
  eight by its own check (`0042…:30-31`) and all translate into the nineteen; nothing is validated, nothing is
  refused, as `0045` could (`:74-79`) because it was the first file of the upgrade. After a failure of the
  connection: `pandokos migrate` again, which applies this file alone.
- **The way back** is the restore of the backup taken before `migrate` (`docs/operations/upgrade.md`, section 6;
  `test/upgrade/upgrade.go:166-186`, `:231-248`). Nothing else: the columns are gone, and v0.7 cannot read a value of
  a new kind (17.2, M-1). T-2818.
- `test/probe/sql/0056_probe.sql` is renumbered after this file **[17.2 renumbers it once already]**.

### 5.3 `pandokos upgrade check`

```
usage: pandokos upgrade check [--config FILE] [-o text|json]
```

- **Which binary.** The one of 1.0, run once, as a job, **while v0.7 serves**. v0.7 has no such command and gets
  none: a patch of v0.7 would carry a copy of the kinds and the words of 1.0 that could differ from the real ones.
  The operator already runs `pandokos config check` of v1.0.0 on the configuration in force
  (`docs/operations/upgrade.md`, D2); this is the same image, verified by digest the same way (D1), with the
  configuration 1.0 will start with. It is the third command of the group that exists
  (`cmd/pandokos/upgrade.go:23-24`).
- **What it opens.** The database, with the administration's user, tenant by tenant, as `collidingRoles` does
  (`upgrade.go:151-189`); it does not ask that the schema be the binary's (`:82` would refuse): it reads the schema
  version and accepts 44 to 57. Below 44 it exits 1 and says that 1.0 upgrades from v0.7 only. It opens the **sealed
  content of policies**, for the labels of their expressions and terms, with the key the administration has, as
  `kek check` starts the vault (`cmd/pandokos/kek.go`). **It opens no value of the vault.**
- **Read only.** Every transaction is `READ ONLY`; it writes no row, no audit row and no file. T-2812 compares the
  tables before and after.
- **The recognizer.** If the configuration names none: so be it, and every policy with a kind is `refused`. If it
  names one, the command reads `/v2/info` there once, with the client of 17.2 **[17.2 §5.1]**. If that is the
  recognizer of v0.7 (no `/v2/info`), the command cannot know what 1.0 will find: it **exits 1** and says to start
  the recognizer of 1.0 beside the old one and give its address for this run
  (`PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_URL`; the key is `pseudonymization.recognizer.url`,
  `internal/config/pseudonymization.go:60`). It never guesses a catalogue.
- **What it reads of v0.7 and 1.0 no longer has**: `ordinary_words` and `labels`, as
  `pg_catalog.to_jsonb(p) ->> 'ordinary_words'`, which is null on a schema without the column. One statement for
  every schema, no second code path. After the migration the lines `less` and the note on labels are gone, and the
  command says in one line that they can no longer be told.

**Lines.** One item a line, sorted by tenant, then policy. Every word is a tenant's name and identifier, a
policy's name, a kind, one of the reserved words of `token`, a fixed reason, or a count.

| Class | Reason | When |
|---|---|---|
| `refused` | `recognizer_not_configured` | a policy lists a kind, and no recognizer is configured |
| `refused` | `kind_unknown` | a kind, translated, is not in the catalogue read |
| `refused` | `label_reserved` | an expression or a term of a policy has a label that is a word of a kind in 1.0: the word, and the kind |
| `refused` | `label_held` | values are stored under such a label: the word, the kind, how many scopes and values (§5.4). Read from `pseudonymization_entry.label`, which is in clear (`0041…:71`, `:90`) |
| `refused` | `unread` | a policy has expressions or terms and its content could not be opened (no key in this run) |
| `less` | `ordinary_words_always` | the policy has it, and a recognizer is configured |

Then the notes, which are not items: the schema version; `recognizer: not configured`, or the contract and the
digest read; how many policies the upgrade translates; how many tenants get `it` and `IT`; how many tenants have a
policy with `labels: en` and will see Italian labels in new tokens; the last line `refused: N  less: M`.

`-o json`: `{"schema": 44, "recognizer": {"state", "contract", "digest"}, "items": [{"class", "reason", "tenant",
"tenant_id", "policy", "kinds", "words", "scopes", "values"}], "notes": {"translated", "tenants_language",
"tenants_labels"}}`. Members absent when they do not apply.

**Exit codes**, stable from 1.0 (`docs/reference/stability.md`, "Command line"):

| Code | Meaning |
|---|---|
| 0 | nothing is refused and nothing is protected less |
| 1 | the check could not be made: configuration, database, schema below 44, a recognizer that is not of 1.0 |
| 2 | usage |
| 3 | at least one item. Read the list |

**What it does not list**, and the page says: two stored values that become one (17.3 §10 asks for a count). It
would need every value of every scope opened, by a command that runs before an upgrade, to count pairs that lose
nothing: both tokens restore (§5.5). This is **T-2**. Nor an address that differs by a sign: it is sealed too.

### 5.4 A word names one series in a scope

17.2 makes seventy words reserved that a tenant of v0.7 could use as a label of its own (17.2 §5.7, M-3), and left
the stored values to this sprint. Read at this commit: a token is read by its word alone, "whatever scope holds
it" (`scope/restore.go:12-17`); a reserved word gives a kind, any other a custom label. So, once `DATE` is
reserved, `<DATE_1>` of v0.7 (a value of the tenant's label `DATE`) is read as the first `date` of the scope: **it
is not restored, or, when a policy of 1.0 has found a date there, it is restored as that date.** It is the first
question of the review (§5.8), and 17.2 alone answers it wrongly.

**The rule, with no version and no kind in it:**

1. **Read.** In a scope that holds values under a custom label `W`, a token with the word `W` names those values.
   The scope's own labels already reach the place where tokens are read (`token/token.go:90-100`, the labels
   "given" to `NearOf`); `refOf` takes the same set.
2. **Write.** A scope that holds values under a custom label which is a word of kind `K`, in any language, takes no
   value of kind `K`. A call whose policy lists `K` for such a scope is refused before anything is asked:
   `label_reserved`, which exists **[17.2 §5.4]** (`protection_unavailable`; `409 policy_unusable`). Reading is
   the same in every language (17.2 §5.3), so the rule cannot depend on the language of the call.
3. Nothing new is stored under such a label: `validLabel` (`scope/protect.go:299-302`) and the check of a policy
   (`policy/validate.go:54-60`) refuse it, as 17.2 says.

- So a scope never holds two series under one word, and no token has two readings.
- **The way out** is the tenant's: erase those values, or the scope; then the word is the kind's. A stored policy
  with such a label is renamed by its owner; its old values stay known and keep their tokens.
- **It is not a rule for v0.7.** A language or a kind added in 1.x reserves words again; without this rule each
  would be a breaking change for whoever had the word.
- The other ways, and **M-3**: refuse to start on such a database (an upgrade that cannot be finished); a prefix
  for the tenant's labels (changes every custom token ever written).

### 5.5 Rows of v0.7 in the vault

17.3 reads a row of v0.7 "as v0.7 compared it", in one function, and says "17.4 does not need the old `canon`"
(17.3 §5.4, §10). Two facts about old rows are added **in that function and nowhere else**, and nothing is written.

**A phone of v0.7 without its prefix, or with it.** The key of a phone in v0.7 was its national number: `+39` or
`0039` was dropped when at most eleven digits were left (`canon/canon.go:86-115`). So one stored row answered for
both writings. After 17.3 its key is `Form` of its text, and 17.3 §10 shows what is lost:

| Stored by v0.7 | New text | After 17.3 | With the rule |
|---|---|---|---|
| `342 000 1234` | `+39 342 000 1234` | found from `342`, same token | same |
| `342 000 1234` | `+393420001234` | with a recognizer a second token; **without one, in clear** | same token |
| `+39 342 000 1234` | `342 000 1234` | with a recognizer and `IT`, same token; **without one, in clear** | same token |

A declared phone in clear where v0.7 replaced it is what this sprint may not accept, and step 7 keeps the rule
("read as Italian"). **So it earns its code.** Step 7 names the first direction only; the second is the same loss.

- A row of kind `phone` in a form of v0.7 (`0x01`, `0x02`: `psstore/values.go:22-25`; 17.3 writes `0x03` alone
  **[17.3 §5.4]**) answers for `Form` of its text **[17.3]** and, when `n` is its national number as v0.7 had it,
  for `n`, `39n` and `0039n`. `n` is: the digits after `+39` or `0039`, when at most eleven; or all its digits,
  when it has no `+` and no `00` in front and they are at most eleven. A number of another country gets nothing.
- About fifteen lines, with the reason beside them, and the one place in the module where the Italian prefix
  stands (T-R282). The comparison never sees it (17.3 rule 12 holds: `canon`, `detect/known.go` and
  `detect/holding.go` are not touched).
- **How it ends.** It reads only forms that are never written again. It is deleted when no supported upgrade
  starts from a vault that holds them: not before 2.0, and 2.0 must then seal such rows again or say the loss. Until
  then it costs fifteen lines that no new value reaches. **M-1.**
- What it still misses: a stored number written in the text as one group after `00` with other digits glued. The
  recognizer finds it; without one it stays. The guide says it.

**`iban` and `bank_account`.** A value cannot change kind by SQL: the kind is inside the sealed bytes, and a row
whose kind differs is unreadable (`psstore/values.go:50-56`, `:78-99`). So `iban` stays a kind of the vault for
ever (17.2, D-6), and one account can be asked under two names. Without a rule, an account of v0.7 declared again
with 1.0 (`ibans` is stored as `bank_account`, **[17.3 §5.5]**) is two rows and two tokens, and **erasing the bank
account leaves the `iban` row in the vault** (PSN-08).

- A row of kind `iban` answers for its key as `bank_account` too. A bank account found or declared whose key is
  that key **is** that value: `<IBAN_n>`, no second row; erased, the row goes. The pair comes from
  `policy.Renamed` **[17.2]**, not from a second table. No `iban` is ever written (17.2 §5.5).
- A new account is `bank_account`, with its own label. Five lines, in the same function.

**Two old values that become one** is built by 17.3 (§5.4, point 5: the lowest number answers, both restore).
This sprint proves it on the vault of v0.7 (T-2816) and does not count it beforehand (§5.3, T-2).

**An address** gets no rule: what v0.7 folded (`, . ;`, `canon/canon.go:78-81`) cannot be given back by a second
key, only by folding the text again, which is the code 17.3 deletes. It is said first instead (§5.1, M-5).

### 5.6 The proof on a vault of v0.7

**How the vault is made.** By the released v0.7 and nothing else: the binary `make previous-binary` builds from the
commit pinned in `test/upgrade/PREVIOUS` (`Makefile:103-110`; the file also pins the image by digest), driven
through its own commands and its own administration API, as `TestUpgradeToTheVault` does for one person
(`test/upgrade/vault_test.go:21-77`). `test/vaultseed` (`vaultseed.go:1-3`, `:284`) builds "a vault of every
shape" with the commands of the **current** binary, which after 17.2 writes policies v0.7 refuses: the seed here is
its sibling for v0.7, `test/upgrade/seedv07_test.go`, and every value is invented and made at run time. Nothing of
it is committed: no dump, no text. A recognizer of contract version 1 is needed only so that v0.7 accepts a
policy with `name`: a stand-in that answers what the test tells it **[17.2: if `test/personal/recognizer.go` no
longer speaks version 1, the stand-in is forty lines in this package]**.

**What the seed holds**, in two tenants:

- people declared with a name as one text, with `given` and `family`, with a particle, with a nickname; phones
  with and without `+39`, one of another country; e-mail addresses that differ by a dot; an address with a comma;
  an IBAN, a tax code, a card, a VAT number; `others` under the labels `PROJECT` and `DATE`;
- two `other` values that differ by capitals alone, and a phone declared as `12/34 567` beside `1234567`;
- policies: every kind; `name` alone; `kinds: []`; `ordinary_words: always`; `labels: it`; a term under `CODE`;
  accounts bound to them; one tenant with a policy and no scope;
- a word taken for another (`similar_words`), a value erased, a scope erased;
- texts protected by v0.7 through `protect` and through a model call, by its patterns and by the stand-in. The
  seed keeps in memory every pair of token and value v0.7 gave, and every text with its protected form.

**The procedure** is `Procedure` (`test/upgrade/upgrade.go:84-96`), with one step added before `Prepare`:

`config check` (1.0) → **`upgrade check` (1.0, on schema 44, v0.7 serving)** → `upgrade complete` and `status` (v0.7)
→ backup → stop → `migrate` (to 57) → start → `upgrade complete` (1.0).

**What is asserted.**

| ID | Assertion |
|---|---|
| T-2813 | The command on the seed: exactly the items the seed made (`refused` for the term under `CODE`, for `DATE` held, and, with no recognizer, for every policy with a kind; `less` for `always`), the notes, exit 3; no invented value in its output |
| T-2814 | **The command told the truth.** After the upgrade, a call under each policy it listed as `refused` is refused with that reason and nothing is forwarded; a call under every other policy passes. With no recognizer, and with the double |
| T-2815 | **Every token restores to its value**: each pair the seed kept, through `restore` and in the answer of a model call; `<IBAN_n>`, `<NOME_n>`, `<DATE_n>`, the tokens of a person. Compared value by value: none is missing, none is another's |
| T-2816 | **Found again.** The tables of §5.5 and of 17.3 §10, row by row, with no recognizer and with the double: same numbers, labels of the tenant's language; no new row for a value already stored; the address with a comma is **not** found without a recognizer, and the test states it. At the end `id`, `lookup`, `key_version` and `sealed` of every row of v0.7 are byte for byte what they were |
| T-2817 | Policies as the API shows them: kinds translated and sorted, `usable`, bindings kept; settings `it` and `IT` |
| T-2818 | **The way back**: the backup restored into an empty database, v0.7 started on it, every token restored (beside `TestGoingBackIsARestore`, `back_test.go:66`) |
| T-2819 | With traffic across the upgrade: no call is forwarded with a seeded value in clear, before, during or after; the canary of T-2090 (`personal_canary_test.go:66-71`) covers the output of the command |

### 5.7 The figures

**No figure enters a document unless this sprint's run gave it**, with the `digest` the image answered, the
commit, the machine and the date beside it. A cell nobody measured says "not measured". The figures in the designs
of 17.1 to 17.3 were probes of a design and are copied nowhere.

| What | Command that exists | Image | Who runs it |
|---|---|---|---|
| The value replaced, and the value with the right kind, by kind, language and country; harmless words marked | `make recognizer-measure` (T-2733) **[17.1: if its report has one column, the second is added here]** | final | CI, on the commit to tag |
| The same with every kind asked: what all kinds together cost in harmless words | the second line of `recognizer-measure` (`PANDOKOS_TEST_KINDS=all`) | final | CI |
| Italian on the sets of v0.7, within one point | T-2734 | final | CI |
| Identifier-like values and names of tools marked; nicknames, particles, similar words | T-2775, T-2803 | final | CI, as reports |
| What v0.7 found by its patterns, under the translated policy | T-2821 (new) | final, and the binary of v0.7 | CI |
| Time and memory of the recognizer, with the bars of PSN-12 | `make recognizer-budget` with `PANDOKOS_TEST_BUDGET=assert` (T-2741, T-2742) | final | **maintainer, reference server** |
| Time of a protected call and of `protect` alone | T-2776, T-2804; `make budget` | final | **maintainer, reference server** |
| Load of protected calls | `make load X=protected-call` (`Makefile:164-169`), alone on the machine | — | **maintainer** |

- **Texts.** Measured texts are made outside the repository (`make recognizer-texts`) or at run time; reports go to
  `local/`, which git ignores (`.gitignore:23`). No text, no value and no report is committed; the documents get
  numbers.
- **The load experiment** has rows that no longer exist: "Six kinds of value" was Pandokos alone
  (`docs/operations/performance.md:93-108`), and the stand-in answers in a fixed 40 ms
  (`test/load/protected_test.go:5-6`, `:26-30`). **[17.2 or 17.3 adapt `test/load`]**; this sprint checks that the
  rows are: no policy; `kinds: []` with a scope of declared people; kinds with the stand-in; the same with 20
  expressions and 2,000 terms. The figure says what Pandokos adds, not what the recognizer takes.
- **What the maintainer's runs leave open.** The sprint ends with the cells of the reference server marked "not
  measured on the reference server" and the figure of another machine beside them, named as such. If a bar of
  PSN-12 is missed there, the maintainer decides (epic, gate of 17.1); the page is corrected before the tag.
- **Not measured again, and said:** tokens altered by real models. The labels are new (87 words, three languages
  unreviewed) and no real model has seen them. `make live` spends money and is the maintainer's choice.

### 5.8 The review

The model is sprint 10.2 (`docs/history/epic-10-hardening/10.2-security-assessment/sprint.md`, §4.1, §5.1 to
§5.3): a reviewer that wrote none of the changed code and took no part in its design, a copy of the tree from which
the authors' conclusions are **removed** (ADRs, `planning/`, `docs/history/`, the review records, the tables of the
security model), a blind first pass, then a second reader that tries to refute each finding.

**Scope**: what changed between the tag `v0.7.0` and the commit to tag, in `internal/modules/pseudonymization/`,
`recognizer/`, the protection path of the gateway, migrations 0056 and 0057, `cmd/pandokos/upgrade*.go`, the keys
of the configuration, the deploy files and the workflows of the recognizer. Three contexts, none holding another's:
the module; the recognizer; the upgrade. Identity and sessions are not in it, and stay "not assessed".

**The questions, in this order.**

1. **Can any text make a token restore to a value other than the one it replaced?** Places to read first: the two
   natures of a value and the index (17.3 §5.3, §5.4); a word and its series (§5.4); the keys of old rows (§5.5);
   the 87 labels and every language reading every label; parts joined at a cut (17.2 §5.2); the memory of answers
   and its key; a restoration in a stream; two declared values with the same letters and digits (17.3, M-1).
2. Can a text, a header, a marker or an answer of the recognizer make a call **pass with a value the policy
   covers in clear**? Every way the recognizer fails, is replaced or answers badly; the limits; time; the check of a
   policy when used; the places that are read and never changed (17.2 §5.8).
3. Can a tenant reach another's values, verdicts, language or catalogue, through the memory of answers, the turns
   at the recognizer, or the command?
4. Is a personal value, a canonical form or a part of a name in a log, a metric, a trace, an error, the audit log,
   the output of the command or of the recognizer?
5. The recognizer as a target: a text that makes it slow or large; its queue; what its image can reach and write;
   the model, the lists and the packages by digest.
6. The upgrade: can a tenant of v0.7 store something that makes migration 0057 fail, or the command lie?
7. Are the limits the designs accepted (17.2 M-5; 17.3 M-1 to M-3; §11 here) stated in the documents at their real
   size?

**Form of the result**: `docs/architecture/threat-model-review-2027-01.md`, in the form of the record of 10.2
(limitation first, method, coverage by question with what was **not** tried, findings as claim and proof, severity
by the table of 10.2 §5.2, the second reader's verdict). A finding of critical, high or medium severity is
corrected before the tag or accepted by the maintainer by name. A finding that also holds in the released v0.7 is
withheld as 10.2 §6 says; one in code that was never released is described whole. The fixed phrase of 10.2 §10
stays: it is not an independent assessment.

### 5.9 Documents

What is false today, read at this commit, and what the page becomes. 17.2 and 17.3 change the guides of what they
build; this sprint reads each again against the merged code and owns the rest.

| Document | False today | Becomes |
|---|---|---|
| `docs/releases/v1.0.0.md` | `:3` the date; `:116-134` phones declared "with digits" and `400` for the rest (17.3 removes the check); `:238` "from schema 44 to 55"; `:365-368` the recognizer's dependency of v0.7; `:378-381` the short steps; the page has no word of the new recognizer, the kinds, language and country | the page of the release, in the order of §5.1: "Read this first" gains the line on installations without a recognizer, on addresses, on labels; a section "Recognition" with what changed for whoever uses v0.7 (the table of step 7), the figures of §5.7, the limits of 17.2 and 17.3; schema 57 |
| `docs/operations/upgrade.md` | `:118-194` the checklist has no `upgrade check`; `:178` "schema is at version 55" | **A0, before everything: get the image, verify it, run `upgrade check`**; phase C gains the policy files and the labels; E3 says 57; F gains what to watch (`pandokos.pseudonymization.gateway.refusals` by reason) |
| `docs/reference/stability.md` | `:40` "Version 1 of the contract" | version 2; the exit codes of `upgrade check`; that a kind or a language added later reserves words, and §5.4 is what keeps old tokens |
| ADR 0112 | says nothing of the recognizer: the epic's "ADR 0112 names version 2" has no sentence to amend | a dated line in its history: contract version 2, the names of the kinds and the members of a policy are among what 1.x keeps |
| ADR 0114 | `:56` is right, and step 3 of the design contradicts it | a line: translated by migration 0057; stored values are not converted |
| ADR 0115 **[17.2, 17.3]** | — | a third section: the three rules of §5.4 and §5.5, with M-1 and M-3 |
| `README.md` | `:89-90` "recognised in Italian"; `:233-234` "version 2, of the next version" | five languages and six countries, measured and declared; one contract |
| Requirements | PSN rows (`:484-497`) | as amended by 17.2 and 17.3, checked; "Delivered (sprint 17.4)"; the acceptance of R8 gains the upgrade of a vault |
| Guides (`pseudonymization.md`, `pseudonymization-integration.md`, `protected-calls.md`, `recognizer.md`, `performance.md`) | e.g. `pseudonymization.md:643-653`, `:688-689` the kinds and `ordinary_words` of v0.7 | a section "Coming from v0.7" in the first; what all kinds together cost in harmless words, with the figure; the figures of §5.7 |
| Security model | TB-16 and TM-115 to TM-119 describe the recognizer of v0.7 | read again against the new one; the review's record linked in "Reviews" |
| `docs/reference/admin-api.md`, `metrics.md`, `logs.md` | follow the code | generated or checked |
| CHANGELOG | **there is none**: the release pages are the record of changes | none is added (T-3) |

T-R283 holds the sentences above out of the living documents. `TestStableNames` (`test/repo/stable_test.go:157`)
loses the names 17.2 removed, consciously, each named in the release page.

**Closing the epic.** As epic 16 (`docs/history/epic-16-pseudonymization/`): the four sprint directories and
`epic.md` move to `docs/history/epic-17-recognition-boundary/`, with a `README.md` in the same sections (outcome,
sprints, decisions of the maintainer, what was measured, decisions recorded, known limits, left out, maintainer
actions). **Its section on decisions lists every delegated point** of 17.2 (M-1 to M-5), 17.3 (M-1 to M-4, M-3b)
and this sprint (§11), with what was taken and what it costs, for the maintainer to confirm or change before the
tag. `planning/README.md`, the roadmap and the links follow. The design stays in `planning/proposals/`, marked as
built, with a line for each point where the sprints departed from it (the three lists "what the accepted design did
not say").

### 5.10 The checklist of the release, for the maintainer

Written into the release page ("Maintainer actions outside the repository") and the record of the epic. The steps
are those of `CONTRIBUTING.md:63-110`; these are the ones this release adds, in order.

1. **Decide the delegated points** (the record of the epic). M-1 to M-5 here, and the labels of French, German and
   Spanish, which cannot change after the tag (issues 266 to 269).
2. **On the reference server**, with the image of the commit to tag: `make recognizer-texts`, `make
   recognizer-measure`, `PANDOKOS_TEST_BUDGET=assert make recognizer-budget`, `make budget`, `make load-up` and
   `make load X=protected-call`, T-2776 and T-2804. Put the figures in the three pages by a pull request. A missed
   bar of PSN-12 is yours to accept or not.
3. **Read the review's record**, decide each finding above low, and the wording of the limitation.
4. Check that the release `recognizer-lists-1` and the copy of the model exist (17.2 §5.11).
5. Steps 4 to 6 of `CONTRIBUTING.md`: the scheduled workflow on the commit; **the candidate `v1.0.0-rc.1`, which
   only you tag**; verify the two images and the chart by digest; **upgrade a copy of an installation of v0.7 with
   the published images, `upgrade check` first**; make new packages public.
6. The signed tag `v1.0.0` on the same commit; the page pasted as the text of the release; the advisories; the
   branch `release/1.0`.
7. After the tag: `test/upgrade/PREVIOUS` names v1.0.0, and the fifteen lines of §5.5 get their date in ADR 0115.
8. If you want it: `make live` with the new labels. It spends money; nothing here ran it.

## 6. Security

- **A token restores to its value or to nothing.** §5.4 removes the one case where it named another; the keys of
  §5.5 join only writings that v0.7 already held as one value (T-2806 holds it as a property). T-2815 compares
  every pair.
- **Fail closed.** The migration never drops a kind: a policy keeps every kind it had, under its new name, and what
  the installation cannot find refuses (17.2 §5.4). Nothing reads a policy as a smaller one. A scope that holds a
  word twice cannot exist.
- **The command** is read only, opens no value of the vault, prints words of fixed lists, names and counts, and is
  in the canary. It needs the key of the administration: it runs where `kek check` runs, and nowhere wider.
- **Tenants.** The migration lifts row security on two tables inside its transaction, with every instance stopped,
  and puts it back; the catalogue of the schema is compared before and after (T-2810). The command reads tenant by
  tenant under row security.
- **No declared value in clear by this sprint's choice.** Where 17.3 leaves one (an address that differs by a sign,
  with no recognizer), it is stated before the upgrade and is the maintainer's to change (M-5).

## 7. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | Stored policies are translated by a migration, in one transaction, that depends on nothing a tenant stored and never refuses | The kinds are a plain column; a refusal at file 57 leaves a schema no version starts on |
| D-2 | The migration renames and adds nothing to a policy | A policy nobody wrote would be the upgrade deciding for the tenant; the difference is measured and said (M-2) |
| D-3 | `ordinary_words` and `labels` are dropped here; `name` and `iban` leave the check of a policy | 1.0 is the release that removes (17.2, D-4); after it a drop does not roll |
| D-4 | The command is of the 1.0 binary, read only, on the schema of v0.7; no patch of v0.7 | One list of kinds and words, the real one; the operator already runs `config check` of 1.0 this way |
| D-5 | The command opens the sealed content of policies and no value of the vault | A reserved label in a policy stops calls, and must be announced; pairs of values lose nothing |
| D-6 | One exit code for "read the list", the class on each line | Codes are stable from 1.0; two classes today, perhaps a third later |
| D-7 | A word names one series in a scope: the custom one where the scope holds it, and then the kind is refused there | No token with two readings, in this upgrade and in every later one |
| D-8 | A phone of v0.7 answers for its national number with and without the Italian prefix; in the function that reads old rows, nowhere else | A declared phone must not go in clear; the comparison stays without kinds |
| D-9 | An `iban` row answers as `bank_account`; no value changes kind | The kind is sealed in the row; erasure must reach it |
| D-10 | The vault of the proof is made by the released v0.7 at run time | A fixture proves what its author thought v0.7 wrote |
| D-11 | A figure is published only from this sprint's run, with digest, commit, machine and date | Nothing carried from a design |
| D-12 | The review follows 10.2, in three contexts, with the question of a wrong restoration first | It is the failure nobody sees |
| D-13 | The sprint closes the epic in the documents and stops before the tag | The tag is the maintainer's |

## 8. Tests

IDs continue from T-2804 and T-R280. Tests first: plan, rule 2. Every value is invented and made at run time.

### Unit (Go, no database)

| ID | Test |
|---|---|
| T-2805 | A word and its series: in a scope that holds `other` values under `DATE`, `<DATE_1>` names that value, in every language; in a scope without, it names the kind; a policy that lists `date` is `label_reserved` for the first scope and usable for the second, and nothing is asked; the same for a word of another language of the kind (`DATA`, `FECHA`); `register` with the label is refused; after the values are erased the word is the kind's |
| T-2806 | Phones of v0.7: each row of the table of §5.5; `0039` in groups; a number of another country, one of twelve digits without prefix and a row of the third form get no second key; restored as stored. **Property**: for generated pairs of stored phones, two rows share a key only if v0.7 gave them one key (the function of v0.7 is copied into the test, and only there) |
| T-2807 | `iban` and `bank_account`: an account stored by v0.7 and found with a canonical form, or declared in `ibans`, is the stored row, `<IBAN_n>`, and no row is added; erasing the bank account erases it; another account is `bank_account`; no statement writes `iban` |
| T-2808 | The items of the command from rows built in the test: each reason of §5.3 and its absence; the notes; text and JSON; the four exit codes; a recognizer of version 1 is exit 1; every word printed is of a fixed list, a name or a number |
| T-2809 | `Weaker` reads no old name; the policy of the API has the enum of nineteen |

### With PostgreSQL

| ID | Test |
|---|---|
| T-2810 | Migration 0057 on rows written as v0.7 wrote them: every subset of its eight kinds, the empty one included, both values of each dropped member: translated, in the order of `Normalize`, no repeat; version and `updated_at` move only where the kinds changed; `it` and `IT` where both were null and not where one was set; a row for a tenant with a policy and none, not for a closed tenant; the two columns are gone and `name` is refused; the administration reads and writes the two settings; every column, function, policy, constraint and trigger state of the schema is the expected one (`catalog`, `test/upgrade/realpair_test.go:14-30`); the lint reads it as not rolling |
| T-2811 | Its data statements run a second time change no row; on an empty database and on one made by 1.0 they change none; a database restored from the dump and migrated again is equal to the first |
| T-2812 | The command against a database at schema 44 made by the binary of v0.7, and at 56 and 57: it runs; on 43 it exits 1; its transactions are read only and the module's tables are the same before and after; with no key in the run the policies with content are `unread`; planted personal values (terms, stored values, names of scopes, identifiers of people) are in none of its output or of the log |

### The upgrade suite (`-tags upgrade`, the binary of v0.7)

T-2813 to T-2819: the table of §5.6.

### Against the built images (`-tags recognizer`)

| ID | Test |
|---|---|
| T-2820 | The migrated seed, Pandokos and the final recognizer: a phone of v0.7 written with its prefix takes its old token through the canonical form; a name v0.7 declared is found and judged; an account of v0.7 found by the recognizer is `<IBAN_n>`; labels in Italian |
| T-2821 | **What v0.7 found.** The values of v0.7's own measure of the six kinds, read at run time from the pinned commit and never copied, and generated classes its guide promises (a mistyped tax code and Italian IBAN, a phone after "tel", a town alone under `name` with `address`): protected by the binary of v0.7 and by 1.0 under the translated policy; the share 1.0 replaces of what v0.7 replaced, by class. A report, no floor: the evidence for M-2 |

### Repository

| ID | Test |
|---|---|
| T-R281 | One list of kinds, again: the check and the order of migration 0057, the order of `policy`, the enum of the OpenAPI document and the rows of `token` are the same nineteen in the same order (T-R279 without `name` and `iban` in a policy) |
| T-R282 | The Italian prefix is in one file of the module that is not a test, the one that reads rows of v0.7; T-R280 passes unchanged |
| T-R283 | No living document holds a sentence of the second column of §5.9; the release page names schema 57 and links the record of the review; the first line of the checklist is `upgrade check`; every figure of the page's table stands beside a digest or the words "not measured" |
| T-R284 | No workflow, Makefile target or script added or changed by this sprint runs `git tag`, pushes a tag, or creates or edits a release: the lines that do are those of `release.yml`, by a list |

## 9. Definition of done

- Every test of §8 passes in CI; the tests of 17.1 to 17.3 pass; both canaries and `make secrets` pass.
- `make previous-binary && make test-upgrade` passes (`ci.yml:380-408`), with the seed of §5.6.
- Every claim of §12 is checked in part 0 and the report says what each was.
- The record of the review exists; no finding above low is open unless the maintainer accepted it by name, and until
  he has, the page says "awaiting the maintainer" beside it.
- Every figure of §5.7 that CI can run is in the pages with its digest; every other cell says who runs it.
- The documents of §5.9 are aligned; `TestEveryPlaceNamesTheRelease` and `TestLatestReleaseIsPinned`
  (`test/repo/release_test.go:258`, `:385`) pass.
- The epic is closed in `docs/history/epic-17-recognition-boundary/`, with the list of delegated points.
- No tag exists that this sprint made. `sprint.md` has its section 13, as built.

## 10. Consequences

- After the tag, `test/upgrade/PREVIOUS` names v1.0.0; the seed of v0.7 is kept while an upgrade from v0.7 is
  supported and then deleted with the suite's steps for it.
- From 1.0 a migration rolls (`docs/reference/stability.md:42-47`): the next change of a policy's members is
  additive.
- A language or a country added in 1.x relies on §5.4, and its page says which words it reserves.
- 2.0 is where §5.5 ends, and where the two delegated limits on declared values (M-5 here, M-1 of 17.3) can be
  taken up with a vault that is sealed again.

## 11. Verified, risks, open points

### Verified while designing (2027-01-01)

- The kinds of a policy, `ordinary_words` and `labels` are plain columns; the labels of expressions and terms are
  inside the sealed content (`0042…:11-20`). The label of a stored value is a plain column (`0041…:71`).
- The kind, the label and the number of a value are inside its sealed bytes (`psstore/values.go:50-56`): a value
  cannot change kind by SQL.
- `migrate` applies each file in its own transaction and prints the detail of a refusal
  (`cmd/pandokos/migrate.go:100-122`; ADR 0026, point 2).
- The settings row of a tenant is made when it first locks a scope (`queries/sql/settings.sql:8-12`), so a tenant
  with a policy can have none; inserting one passes a statement trigger (`0041…:177`).
- No tag `v1.0.0` and no candidate exists; the page `docs/releases/v1.0.0.md` and the README already name the
  release (`README.md:250`).
- The recognizer's keys of the configuration are read for `serve` only (`internal/config/load.go:57`): the command
  loads the configuration as `config check` does.
- **Not verified**, and first in part 0 or in part C: that the vault of 1.0 starts on a database at schema 44; what
  `store.Open` and `Check` (`internal/kernel/store/check.go:26-31`) refuse on an older schema; that sqlc accepts the
  statement with `to_jsonb`; that the measure of v0.7's six kinds can be read from the pinned commit.

### Risks

1. **The designs of 17.2 and 17.3 are not code.** §12. If claim 1, 5 or 9 is not so, the orchestrator decides before
   anything is built.
2. **A wrong restoration.** §5.4 closes one that 17.2 opens; the review starts there. If the review finds another
   late, the tag waits.
3. **The command on an old schema** is code of 1.0 reading what 1.0 never wrote. It is the first thing tried (plan,
   part C), on a database the binary of v0.7 made. If the vault cannot be started there, policies with content are
   `unread` and the page says to read their labels against the list.
4. **The labels of every tenant that kept the default change language** (M-4). Nothing breaks in Pandokos; a
   program that matches tokens by their word does.
5. **A declared address of v0.7 in clear without a recognizer** (M-5), and whatever T-2821 shows: both are losses
   against v0.7 that are said and not repaired.
6. **The reference server is the maintainer's.** The sprint can end with bars of PSN-12 not yet asserted.
7. **The seed needs v0.7 to accept a policy with `name`**, so a stand-in of contract version 1 lives in the tests
   while v0.7 is the previous release.
8. **The review can be stopped by its own tool**, as for identity in 10.2. What is not assessed is said, by name.

### Open points

| | Point | Taken | Who |
|---|---|---|---|
| M-1 | The rule for old phones brings the Italian prefix back, in one function, until 2.0 | Built, both directions. Without it a declared phone of v0.7 is in clear with no recognizer, and a second token with one. Cost: about fifteen lines and a test that keeps them alone | maintainer |
| M-2 | `name` becomes `person` and nothing is added (`place`, `id_code`) | Renamed only; T-2821 measures what v0.7 found more, and the page names it. Adding protects more and marks many harmless words | maintainer, on the report |
| M-3 | A custom label that became a word of a kind | §5.4: old tokens restore, the kind is refused in those scopes, the policy is refused until renamed. The other ways: refuse the start, or a prefix | maintainer |
| M-4 | New tokens of a tenant of v0.7 are written in Italian, also where its policies wrote English | As 17.2 D-5, said by the command and the guide. The other way is a setting of the tenant for the language of labels, which the migration would fill from the policies: one column, and the vocabulary of v0.7 kept | maintainer |
| M-5 | An address stored by v0.7 is found only with the signs it was stored with (17.3, risk 6); with no recognizer it is then in clear | Not repaired: it needs the folding 17.3 deletes. First in "Read this first". The other way is to keep that folding for rows of v0.7, as for phones | maintainer |
| M-6 | `ordinary_words: always` has no equivalent with a recognizer (17.3, M-3b) | Listed as `less`; no setting added | maintainer |
| M-7 | The upgrade stops the service (17.2, M-1) and drops two columns | Stop, migrate, start; the way back is a restore | maintainer |
| T-1 | Exit code 3 for any item | Taken | — |
| T-2 | The command does not count stored values that become one | Not counted: both restore, and counting opens the whole vault | reviewer |
| T-3 | No CHANGELOG file | None: the release pages are it | maintainer may add |
| T-4 | The policies are not re-sorted by the binary when read, but by the migration | Migration; one place | — |
| T-5 | The review's three contexts | Module, recognizer, upgrade | reviewer may divide |

**Decided on 2027-01-01**, by delegation of the maintainer: every point as taken. M-1 to M-7 are listed for the
maintainer at the end of the epic, before the tag; each can be changed until then.

### What the approved designs did not say, or said wrongly

1. **17.2 makes a token of v0.7 under a custom label unreadable or wrong** (`<DATE_1>`): it reserves the word and
   defers the stored values, but the reading changes the day the word is reserved. §5.4.
2. **17.2 §5.9 gives the administration no right to read `language` and `country`**, which it must show
   (`0044…:19-26`). §5.2.
3. **Step 7 and 17.3 §10 give the phone rule one direction**; the other loses the same protection. §5.5.
4. **17.3 leaves an erasure incomplete**: a declared `bank_account` beside an `iban` row of the same account. §5.5.
5. **17.3 §10 asks the command to count pairs of values**, which needs the whole vault opened. T-2.
6. **The epic says ADR 0112 is amended to name version 2**; it names no version. The stability page does. §5.9.
7. **Step 7 says stored policies are translated and whoever has them does "nothing".** True of the names. Not of
   `ordinary_words: always`, of the labels, of custom labels, and of what the patterns of v0.7 found: §5.1.
8. **17.2 D-5 has no way to keep the vocabulary of a tenant of v0.7**, and the default was English. M-4.
9. **"Translated" cannot stop half-way safely if it can refuse**: nothing said that the file must never depend on
   stored data. D-1.

## 12. What this design takes from 17.2 and 17.3, to check before building

| # | Claim | Where | If it is not so |
|---|---|---|---|
| 1 | Migration 0056 is as 17.2 §5.9 writes it; the last file is 0056 | 17.2 | adapt 0057; if the columns or the check differ, stop |
| 2 | 0056 grants the administration `SELECT` on `language`, `country` | 17.2 | 0057 grants it |
| 3 | Nothing reads or writes `ordinary_words`, `labels` of a policy | 17.2 §5.4 | stop: the drop waits |
| 4 | `policy.Usable`, its reasons, `label_reserved` and `usable`, `unusable_reason` exist | 17.2 §5.4, §5.10 | this sprint adds the reason |
| 5 | `token` has the 87 words, reads each in every language, and `refOf` reads a token by its word alone | 17.2 §5.7 | read how it decides; §5.4 is placed there |
| 6 | `recognizer.Client.Info` and `Catalogue` exist; a recognizer of v0.7 is `contract_mismatch` | 17.2 §5.1 | the command tells the two apart itself |
| 7 | `policy.Renamed` exists; `Weaker` reads it | 17.2 §5.4 | the command has the two pairs |
| 8 | The fake recognizer of version 2; whether one of version 1 is left in `test/personal` | 17.2, D-13 | the stand-in of §5.6 |
| 9 | One function reads a sealed value of the forms of v0.7, with the list of five kinds; new rows are the third form; a value can answer for more than one key | 17.3 §5.3, §5.4 | stop: §5.5 has no place |
| 10 | `ibans` of `register` is stored as `bank_account` | 17.3 §5.5 | §5.5 still holds for found accounts |
| 11 | Two stored values with one key: the lowest number answers | 17.3 §5.4 | T-2816 says what happens |
| 12 | `test/load`, `test/upgrade` and the Makefile targets are as 17.2 §5.11 and the X lanes of both sprints leave them | both | adapt the names |
| 13 | T-2733 reports the value replaced and the value with the right kind | 17.1 | the second is added |
| 14 | The requirements and ADR 0115 are amended as 17.2 §3 and 17.3 §3 say | both | done here |
