---
id: SPRINT-17.4
title: Upgrade, proof and 1.0
epic: EPIC-17
release: v1.0
status: done
design: revised 2027-01-01
---

# Sprint 17.4 — Upgrade, proof and 1.0

- Epic: [17 — Recognition boundary](../epic.md). Implementation plan: [plan.md](plan.md).
- Decided already and not reopened here: the [recognition design](../../../proposals/recognition-design.md), ADRs
  0113 to 0115, contract version 2, the designs of [17.2](../17.2-pandokos-uses-it/sprint.md) and
  [17.3](../17.3-pandokos-alone/sprint.md).
- **This is the second design of the sprint.** The first one converted what release 0.7 stored. The maintainer
  decided on 2027-01-01: **1.0 is a breaking change with no backward compatibility with 0.x for pseudonymization.**
  Nobody has installed Pandokos, and the upgrade stops the service anyway. So nothing of 0.x is converted and nothing
  in 1.0 reads it. This overrides section 17.4 of the epic and step 7 of the recognition design where they say
  "translated", "read as Italian" or "restored"; the record of the epic says so (§5.6).
- 17.3 removes the code that read data of 0.x (its part R). This sprint adds the migration that makes sure none is
  there, and finishes the release.
- References to code are `file:line` in the tree of 17.3 before its part R. Part 0 of the plan finds each again.
- **Nothing in this sprint creates, signs or pushes a tag, or creates or edits a release.**

## 1. Outcome

- A database that holds a pseudonymization policy or a stored value of 0.x is **not upgraded**: the migration
  stops, says what it found and for which tenant, and changes nothing. It does not convert and it does not delete.
  The upgrade guide says how to remove that data with v0.7 first, and what is lost.
- A database without such data, and a new one, lose the two columns and the three kind names that only 0.x used.
  After it no row of a form that 1.0 cannot read can exist.
- The other modules upgrade from v0.7 as before: their migrations are not touched.
- The figures of the release are measured on the final image, a reviewer that wrote none of the changed code reads
  it, every document says what is there, the epic is closed, and the maintainer gets one checklist.

## 2. Scope

### In scope

1. Migration 0057 and what the dropped columns touch in the code (§5.1, §5.2).
2. The tests of the stop, on rows and on a vault made by the binary of v0.7 (§8).
3. The figures (§5.3) and the review (§5.4).
4. The documents and the closing of the epic (§5.5, §5.6); the checklist of the release (§5.7).

### Not in scope, and gone from the first design

| What | Why it is not needed |
|---|---|
| `pandokos upgrade check` | It listed what a conversion could not give. There is no conversion: the migration stops and lists. One query in the guide tells before the window whether it will (§5.5) |
| The translation of stored policies, `it` and `IT` for old tenants | No policy of 0.x reaches 1.0 |
| A phone of 0.7 with and without its prefix; `iban` as `bank_account` | No value of 0.x reaches 1.0. The code is removed by 17.3, part R |
| "A word names one series in a scope" | No scope of 1.0 can hold a value under a reserved word: `register` and a policy refuse such a label when written (`scope/protect.go`, `validLabel`; `policy/validate.go`). The rule is needed the day a release of 1.x adds words, and is built then (§11, M-2) |
| The seed of a vault of every shape made by v0.7, the proof that every old token restores, the measure of what v0.7 found by its patterns | Nothing is carried over, so nothing is compared |

Also not in scope, as before: the tag, the candidate, the release on GitHub, the advisories, the branch
`release/1.0`; any run that costs money; the figures of the reference server, which the maintainer runs.

## 3. Requirements

| ID | What this sprint does |
|---|---|
| PSN-02, PSN-04 | Nothing of 0.x is read: the schema refuses the kinds `name` and `iban` in a policy and `iban` in a stored value. T-2822 |
| PSN-11 | The release page and the guide state that 1.0 does not read the pseudonymization data of 0.x, and that every token 0.x wrote is no longer restored (§5.5) |
| PSN-12 | The figures by kind, language and country are those of the final image (§5.3) |
| SEC-09, R8 criterion 3 | The changed module and the recognizer are reviewed; the record says what was not (§5.4) |
| R8 criterion 4 | The upgrade test holds a vault of v0.7: the upgrade stops on it, and passes once it is removed. T-2824 |

The text of PSN-02, PSN-04, PSN-11 and PSN-14 is corrected by 17.3, part R. This sprint checks it (§5.5).

## 4. What goes

| What | Where |
|---|---|
| The columns `ordinary_words` and `labels` of a policy, with their checks and grants | `0042_pseudonymization_policies.sql:12-13`, `:32-33`, `:101-105` |
| `name` and `iban` as kinds of a policy, `iban` as the kind of a stored value | the two checks of `0056_recognition_kinds.sql:14-28` |
| The two columns in the export and the import of a move, and in its check | `lifecycle.go:60`, `:62`; `psstore/movecheck.go:26` |
| `kinds` of `PseudonymizationPolicy` as an array of any string | `api/openapi/admin.v1.yaml:11172`: the enum `PseudonymizationPolicyKind` |
| The tests that store a policy with `name` by SQL | `test/pseudonymization/kinds_api_db_test.go:130-139`, `gateway_places_db_test.go:104-110`, `policy_schema_db_test.go:182` |
| Everything the early lanes of the first design built | the list in [plan.md](plan.md#part-a--the-early-lanes-go) |

`name` stays the kind of a stored **name word** (`scope/kind.go:8`; the entry check of 0056), and `text` and `other`
stay. They are not of 0.x.

## 5. Design

### 5.1 Migration 0057

`internal/modules/pseudonymization/migrations/sql/0057_no_data_of_0x.sql`.

```sql
-- pandokos:compatible-from 57
-- Release 1.0 reads no pseudonymization data of release 0.x. While the database holds a policy or a stored value,
-- this file stops and changes nothing: it neither converts nor deletes. With none, it takes out of the schema what
-- only 0.x used, so that no such row can be written again.

-- Forced row-level security hides the rows of every tenant from the owner too (ADR 0026): it is lifted on the two
-- tables for the count and put back. A stop rolls back the lifting too.
ALTER TABLE pandokos.pseudonymization_policy NO FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_entry  NO FORCE ROW LEVEL SECURITY;

DO $$
DECLARE
    v_items text[] := ARRAY[]::text[];
    v_n     bigint := 0;
    r       record;
BEGIN
    -- The owner sees no row of pandokos.tenant but inside an erasure: without this setting the loop would find no
    -- tenant and the file would never stop. It is set for the reading alone.
    PERFORM pg_catalog.set_config('pandokos.erasure', 'on', true);
    FOR r IN SELECT t.id, t.name,
                    (SELECT pg_catalog.count(*) FROM pandokos.pseudonymization_policy p WHERE p.tenant_id = t.id) AS policies,
                    (SELECT pg_catalog.count(*) FROM pandokos.pseudonymization_entry e WHERE e.tenant_id = t.id) AS stored
               FROM pandokos.tenant t ORDER BY t.name LOOP
        IF r.policies + r.stored > 0 THEN
            v_n := v_n + 1;
            IF v_n <= 20 THEN
                v_items := v_items || pg_catalog.format('tenant %s (%s): %s policies, %s stored values',
                                                        r.name, r.id, r.policies, r.stored);
            END IF;
        END IF;
    END LOOP;
    PERFORM pg_catalog.set_config('pandokos.erasure', '', true);
    IF v_n > 0 THEN
        RAISE EXCEPTION 'v1.0.0 does not read the pseudonymization data of release 0.x: % tenant(s) hold some', v_n
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'pseudonymization_of_0x',
                  DETAIL = pg_catalog.array_to_string(v_items, E'\n'),
                  HINT = 'This step changed nothing, but the schema is past v0.7: restore the backup taken before migrate, start v0.7, remove the policies and the stored values (docs/operations/upgrade.md, "Pseudonymization data of 0.x"), then upgrade again.';
    END IF;
END
$$;

ALTER TABLE pandokos.pseudonymization_entry  FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_policy FORCE ROW LEVEL SECURITY;

ALTER TABLE pandokos.pseudonymization_policy
    DROP CONSTRAINT pseudonymization_policy_kinds_valid,
    ADD CONSTRAINT pseudonymization_policy_kinds_valid CHECK (kinds <@ ARRAY[
        'person', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
        'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address', 'url',
        'coordinates', 'vehicle']::text[]),
    DROP COLUMN ordinary_words,
    DROP COLUMN labels;

ALTER TABLE pandokos.pseudonymization_entry
    DROP CONSTRAINT pseudonymization_entry_kind_valid,
    ADD CONSTRAINT pseudonymization_entry_kind_valid CHECK (kind IN (
        'name', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
        'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address', 'url',
        'coordinates', 'vehicle', 'text', 'other'));
```

Noted 2027-01-01, after the review: the file has one more block, between the `DO` block and the `ALTER TABLE` that put
row security back. As built:

```sql
-- A scope emptied before the upgrade keeps the numbers it issued, by series. Some labels changed series: DATE, free in
-- 0.x, is that of a kind now, and IBAN is free. A new series would start again at 1 and a token of 0.x, kept in some
-- text, would restore to a new value. So every series of such a scope goes on from the highest number it ever issued.
-- Every other series of 0.x is that of the same kind in 1.0: a scope with no counter of IBAN and none of a tenant's
-- own label meets no token of 0.x again, and keeps its numbers.
ALTER TABLE pandokos.pseudonymization_counter NO FORCE ROW LEVEL SECURITY;
ALTER TABLE pandokos.pseudonymization_counter DISABLE TRIGGER USER;  -- it asks for the tenant of the transaction
INSERT INTO pandokos.pseudonymization_counter (tenant_id, scope_id, series, last)
SELECT c.tenant_id, c.scope_id, s.series, c.last
  FROM (SELECT tenant_id, scope_id, pg_catalog.max(last) AS last
          FROM pandokos.pseudonymization_counter GROUP BY tenant_id, scope_id
        HAVING pg_catalog.bool_or(series = 'iban' OR series LIKE 'other:%')) c
 CROSS JOIN LATERAL (
        SELECT pg_catalog.unnest(ARRAY[
            'name', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
            'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address', 'url',
            'coordinates', 'vehicle', 'text', 'other:IBAN']) AS series
        UNION
        SELECT o.series FROM pandokos.pseudonymization_counter o
         WHERE o.tenant_id = c.tenant_id AND o.scope_id = c.scope_id) s
    ON CONFLICT (tenant_id, scope_id, series) DO UPDATE SET last = EXCLUDED.last;
ALTER TABLE pandokos.pseudonymization_counter ENABLE TRIGGER USER;
ALTER TABLE pandokos.pseudonymization_counter FORCE ROW LEVEL SECURITY;
```

- **How a stop is written** is the way of `0045_removal_of_v04_identity.sql:74-79`: one exception with a detail, one
  item a line, and a hint. `pandokos migrate` prints both and exits 1 (`cmd/pandokos/migrate.go:109-122`); nothing
  is added to the command. The lift of row security is the way of `0051_credential_address.sql:17-31`.
- **The rule: a policy or a stored value, of any tenant.** Two tables, no other condition. Why these two and no
  other:

  | Rows | Why they stop, or not |
  |---|---|
  | A policy, whatever it lists, also `kinds: []` | It may name `name` or `iban`, it was written with `ordinary_words` and `labels`, and its sealed content may hold a label that is now reserved. None is told apart: any policy stops |
  | A stored value | Its sealed bytes and its index are in the forms of 0.x, which 1.0 cannot open after part R of 17.3: every call on its scope would fail |
  | A binding | With no policy left, only an exemption can be left (`0042…:56-58`, the foreign key has no action). It means what it meant |
  | A counter | It passes, but not as it is: see the numbers, below |
  | Settings, a scope without values, a person without values, an exempt day, the export of an organization | Plain columns with the same meaning in 1.0. A scope that was erased keeps its row for good (`queries/sql/scope.sql:87-91`), so "no scope" could never be reached |

  A simpler rule with the same safety was looked for. "Any row in any table of the module" cannot be satisfied
  (erased scopes stay). "A policy that lists `name` or `iban`" is smaller and is **not** as safe: it lets through
  `ordinary_words: always`, old labels and old values. The rule above is the smallest that lets nothing of 0.x
  through.
- **No number of 0.x is issued again** (added after the review, U-1). An emptied scope keeps its counters, by series,
  and some labels changed series: a tenant's own `DATE` was `other:DATE` and is that of the kind `date`; `IBAN` was
  `iban` and is free. A series that starts at 1 would write a token that 0.x gave to another value, and a text kept
  from 0.x would restore to the new one. So 0057 moves every series of a scope that issued a number of a series whose meaning
  changed, `iban` or `other:…`, on to the highest number the scope ever issued; every other series of 0.x is that of the
  same kind in 1.0, and a scope with only those keeps its numbers. One statement and no table of labels. The numbers of
  the scopes it moves jump; nothing else.
- **A tenant that is being deleted counts too.** Its rows are gone when the worker of v0.7 finishes its deletion.
  No exception is written for it (§11, M-3).
- **It never deletes.** Deleting a default policy would let the calls of that tenant leave in clear, in silence. The
  operator removes it, knowing, and the guide orders the steps so that no call passes meanwhile (§5.5).
- **A new installation passes**: every migration runs on empty tables, so the loop finds nothing
  (`cmd/pandokos/migrate_refusal_db_test.go:44-60` already runs `migrate` from nothing). So does v0.7 that never
  used pseudonymization, and the whole upgrade suite of today but one test (§8).
- **Where the database is left after a stop. This is not "as before".** `migrate` commits each file by itself. When
  0057 stops, files 45 to 56 are applied: the schema is at 56, where v0.7 does not start (0045 does not roll) and
  1.0 does not start either (it needs 57). So the only way on is the restore of the backup the checklist takes
  before `migrate`, then v0.7, then the removal. The hint says so, and it is why the guide has the query to run
  **before** the window. The check cannot move to 0045, where a refusal leaves schema 44: that file is the
  kernel's, and a statement of the kernel names no table of a module (`docs/architecture/ownership.yaml`; TM-152 of
  the security model). See §11, M-1.
- **It does not roll** (`compatible-from 57`): a drop of a column never does. 0056 already does not.
- **The audit log has no row for it**, as for 0051: a migration is not an actor of a tenant.
- `test/probe/sql/0057_probe.sql` takes the next number.

### 5.2 What the dropped columns touch

Nothing reads `ordinary_words` or `labels` of a policy after 17.2, but three places still name them, and break when
the columns go:

1. `lifecycle.go:60` and `:62`: the `COPY` of a policy in a move, out and in.
2. `psstore/movecheck.go:26`: `PolicyColumns`, by whose positions the check of a bundle reads a row.
3. The generated queries (`queries/models.go:20`, `queries/policy.sql.go`): `make generate`.

A bundle of a move is read only by a cell with the same ledger of migrations
(`docs/operations/organization-move.md:32-33`), so a bundle with the two columns never meets a schema without them.
Part 0 proves it on the code, since it is what keeps data of 0.x from entering 1.0 by a move.

The API: `kinds` of a stored policy is the enum of nineteen again, and the three tests of §4 that wrote `name` into
a stored policy by SQL go, since the schema refuses the row. That a policy with a kind the installation does not
find is refused when used stays, and is proved with a kind the catalogue does not list
(`policy/kinds_test.go:111`).

### 5.3 The figures

**No figure enters a document unless this sprint's run gave it**, with the `digest` the image answered, the
commit, the machine and the date beside it. A cell nobody measured says "not measured". Figures in the designs of
17.1 to 17.3 were probes and are copied nowhere.

| What | Command that exists | Who runs it |
|---|---|---|
| The value replaced, and the value with the right kind, by kind, language and country; harmless words marked | `make recognizer-measure` (T-2733) | CI, on the commit to tag |
| The same with every kind asked | its second line (`PANDOKOS_TEST_KINDS=all`) | CI |
| Italian on the sets of v0.7, within one point | T-2734 | CI |
| Identifier-like values and names of tools marked; nicknames, particles, similar words | T-2775, T-2803 | CI, as reports |
| Time and memory of the recognizer, with the bars of PSN-12 | `PANDOKOS_TEST_BUDGET=assert make recognizer-budget` (T-2741, T-2742) | **maintainer, reference server** |
| Time of a protected call and of `protect` alone | T-2776, T-2804; `make budget` | **maintainer, reference server** |
| Load of protected calls | `make load X=protected-call`, alone on the machine | **maintainer** |

- Measured texts are made outside the repository or at run time; reports go to `local/`, which git ignores. No
  text, value or report is committed; the documents get numbers.
- The cells of the reference server end the sprint as "not measured on the reference server", with the figure of
  another machine beside them, named as such. A missed bar of PSN-12 is the maintainer's to accept.
- Not measured again, and said: tokens altered by real models. `make live` spends money and is the maintainer's.

### 5.4 The review

The model is sprint 10.2 (`docs/history/epic-10-hardening/10.2-security-assessment/sprint.md`, §4.1, §5.1 to §5.3):
a reviewer that wrote none of the changed code and took no part in its design; a copy of the tree from which the
authors' conclusions are removed; a blind first pass; a second reader that tries to refute each finding.

**Scope**: what changed between the tag `v0.7.0` and the commit to tag, in
`internal/modules/pseudonymization/`, `recognizer/`, the protection path of the gateway, migrations 0056 and 0057,
the keys of the configuration, the deploy files and the workflows of the recognizer. Three contexts, none holding
another's: the module; the recognizer; the upgrade.

**The questions, in this order.**

1. Can any text make a token restore to a value other than the one it replaced? The two natures of a value and the
   index; the labels and every language reading every label; parts joined at a cut; the memory of answers and its
   key; a restoration in a stream; two declared values with the same letters and digits.
2. Can a text, a header, a marker or an answer of the recognizer make a call pass with a value the policy covers in
   clear? Every way the recognizer fails or answers badly; the limits; the check of a policy when used; the places
   that are read and never changed.
3. Can a tenant reach another's values, verdicts, language or catalogue?
4. Is a personal value, a canonical form or a part of a name in a log, a metric, a trace, an error, the audit log or
   the output of a command or of the recognizer?
5. The recognizer as a target: a text that makes it slow or large; its queue; what its image can reach and write;
   the model, the lists and the packages by digest.
6. **The upgrade.** Can a database hold pseudonymization data of 0.x and pass migration 0057? Can such data reach
   1.0 another way: a restore, the bundle of a move, an import? Does anything in 1.0 still read a row or a token of
   a form of 0.x? Does the output of the stop hold more than names of tenants, identifiers and counts?
7. Are the limits the designs accepted stated in the documents at their real size?

**Result**: `docs/architecture/threat-model-review-2027-01.md`, in the form of the record of 10.2. A finding of
critical, high or medium severity is corrected before the tag or accepted by the maintainer by name. The fixed
phrase of 10.2 §10 stays: it is not an independent assessment.

### 5.5 Documents

Each sentence is read against the merged code. 17.2 and 17.3 changed the guides of what they built; this sprint
owns the rest.

| Document | Becomes |
|---|---|
| `docs/releases/v1.0.0.md` | "Read this first" gains: **1.0 reads no pseudonymization policy, stored value or token of 0.x; remove them with v0.7 before the upgrade; every token 0.x wrote is no longer restored, so restore first what you need**. A section "Recognition": the recognizer, the kinds, language and country, the figures of §5.3, the limits of 17.2 and 17.3. Schema 57. The maintainer's actions of §5.7 |
| `docs/operations/upgrade.md` | A section **"Pseudonymization data of 0.x"**, below. The checklist: a line in B (remove it, on v0.7), a line in E after the start (write the policies again before the gateway serves), E3 says 57, and beside E4 that a stop of this step needs the restore of E1 |
| `docs/reference/stability.md` | Contract version 2. The names of the kinds and the members of a policy are stable. A token written by 1.x is restored by 1.x; the words of the labels are not changed or given to another kind |
| ADR 0112 | A dated line: contract version 2, the names of the kinds and the members of a policy are among what 1.x keeps |
| ADR 0114 | A dated line: nothing is translated at the upgrade; 1.0 reads no pseudonymization data of 0.x (its `:56` said "translated at the upgrade") |
| ADR 0115, the requirements, the guide of pseudonymization | As corrected by 17.3, part R: checked, and "Delivered (sprint 17.4)" |
| `README.md` | Five languages and six countries, measured and declared; one contract |
| Guides (`recognizer.md`, `performance.md`, `protected-calls.md`) | The figures of §5.3; what all kinds together cost in harmless words |
| Security model | TB-16 and TM-115 to TM-119 read again against the new recognizer; TM-132 and TM-134 against the move and the upgrade as they are; a row for the stop; the record of the review linked |
| `docs/reference/admin-api.md`, `metrics.md`, `logs.md` | Generated or checked |

**"Pseudonymization data of 0.x", in the upgrade guide.** In this order, and T-2824 runs these very steps:

1. **Before the window**, on v0.7, as the superuser of the database (row security hides the rows from every other
   user): `SELECT (SELECT count(*) FROM pandokos.pseudonymization_policy) AS policies, (SELECT count(*) FROM
   pandokos.pseudonymization_entry) AS stored_values;`. Two zeros: nothing to do.
2. Otherwise: **restore first** every protected text you still need (`pandokos pseudonymization restore` of v0.7).
   After the removal no token of 0.x can be restored, by any version.
3. **Stop the traffic of the accounts that are protected** before the next step: once a policy is gone, v0.7 lets
   their calls pass in clear.
4. For each tenant, with v0.7 and a key of an administrator of that tenant (a platform or organization
   administrator gets 403): clear the binding of each account (`pseudonymization account clear`), delete each
   policy (`pseudonymization policy delete`), erase everything from each scope (`pseudonymization erase`, `all`).
   Keep the policy files: they are written again in step 6, with the new names. A suspended tenant refuses these
   commands, `restore` too, with `tenant_suspended`, and so does one in the grace period of its deletion: cancel the
   deletion if there is one and reactivate it first, with its traffic still stopped, or wait for the worker of v0.7
   to finish the deletion.
5. The query of step 1 gives two zeros. Then the window: backup, stop, `migrate`, start.
6. **Before the gateway of 1.0 serves those accounts**: set the language and the country of each tenant, apply each
   policy with `kinds` in the names of 1.0, bind the accounts. Without a policy a model call is not changed and not
   refused (PSN-02): the protection comes back only with this step.

The exact commands and flags are taken from the binary of v0.7 by the part that writes the page, not from memory.

**T-R285** holds these sentences in the living documents, and the old ones out.

### 5.6 Closing the epic

As epic 16 (`docs/history/epic-16-pseudonymization/`): the four sprint directories and `epic.md` move to
`docs/history/epic-17-recognition-boundary/`, with a `README.md` in the same sections. Its section on decisions of
the maintainer has, first, **the decision of 2027-01-01 and what it closed** (17.2 M-2; the notes of 17.3 on rows of
0.7; M-1 to M-7 of the first design of this sprint), then every delegated point of 17.2 and 17.3 still open and
§11 here. The design stays in `planning/proposals/`, marked as built, with a line for each point where the sprints
departed from it: step 7 is the largest. `planning/README.md`, the roadmap and the links follow.

### 5.7 The checklist of the release, for the maintainer

Written into the release page ("Maintainer actions outside the repository") and the record of the epic. The steps
are those of `CONTRIBUTING.md:63-110`; these are the ones this release adds.

1. **Decide the open points** of the record of the epic: §11 here, and the labels of French, German and Spanish,
   which cannot change after the tag (issues 266 to 269).
2. **On the reference server**, with the image of the commit to tag: `make recognizer-texts`, `make
   recognizer-measure`, `PANDOKOS_TEST_BUDGET=assert make recognizer-budget`, `make budget`, `make load-up` and
   `make load X=protected-call`, T-2776 and T-2804. Put the figures in the three pages by a pull request.
3. **Read the review's record**, decide each finding above low, and the wording of the limitation.
4. Check that the release `recognizer-lists-1` and the copy of the model exist (17.2 §5.11).
5. Steps 4 to 6 of `CONTRIBUTING.md`: the scheduled workflow on the commit; **the candidate `v1.0.0-rc.1`, which
   only you tag**; verify the two images and the chart by digest; **upgrade a copy of an installation of v0.7 with
   the published images, once with pseudonymization data (it must stop) and once after removing it**.
6. The signed tag `v1.0.0` on the same commit; the page pasted as the text of the release; the advisories; the
   branch `release/1.0`.
7. After the tag: `test/upgrade/PREVIOUS` names v1.0.0, and T-2824 goes with the steps of the suite for v0.7.
8. If you want it: `make live` with the new labels. It spends money; nothing here ran it.

### 5.8 What epic 10 proved, and has to be proved again

Added on 2027-01-01 by the maintainer. Epic 10 is not reopened and its records do not change. Outside the module of
pseudonymization and the recognizer, the code is the one epic 10 left but for wiring, so its work stands. Three things
are done again on the commit this sprint ends with:

1. **The restore drill.** The record in force is of schema 55. `make test-drill` runs on schema 57, and a new record
   in `docs/operations/` replaces it as the one in force.
2. **What the assessment of 10.2 said of this module.** Every finding and every status row of
   `docs/architecture/threat-model-review-2026-12e.md` that names pseudonymization, the recognizer or the protection of
   a call is read against the code as it is now: gone with the code, still proved, by which test, or open again. The
   result is a table in the record of §5.4. The advisories the maintainer publishes with 1.0 are checked against it.
3. **Load of ordinary calls.** One run of the load suite of calls without protection, since the database driver
   changed after the figures of 10.1. It looks for a regression; the published figures change only if one is found
   or on the reference server.

Identity and sessions stay not assessed, and the release page goes on saying so (maintainer, 2026-12-26 and again
2027-01-01).

## 6. Security

- **Fail closed, at the door.** Data of 0.x stops the upgrade; it is never read as something else, never converted
  by guess and never deleted in silence. After 0057 the schema itself refuses the old kinds.
- **No call in clear by the upgrade's choice.** The one moment of risk is the operator's own removal of a policy,
  and the return of the protection after the start; the guide orders both (§5.5, steps 3 and 6) and a test holds
  the sentences (T-R285).
- **The stop prints** names of tenants, their identifiers and two counts. No name of a policy, no scope, no value.
- **Tenants.** (Three tables since 2027-01-01, `pseudonymization_counter` too, whose triggers are off meanwhile: F-128.) Row security is lifted on two tables inside one transaction, with every instance stopped, and put
  back also on a stop; the catalogue is compared before and after (T-2822).
- **No way round**: a backup of v0.7 is migrated and stops; a bundle of a move is refused by its ledger (§5.2).

## 7. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | Nothing of 0.x is converted or read; a migration stops on it and changes nothing | Maintainer, 2027-01-01 |
| D-2 | The stop is on a policy or a stored value, of any tenant, and on nothing else | The smallest rule that lets nothing of 0.x through, and one the operator can satisfy (§5.1) |
| D-3 | It is a migration of the module, file 57, in the form of the stop of 0045 | `migrate` already prints such a stop; the kernel's file may not name the module's tables |
| D-4 | The guide has a query for before the window, and no command is added | A stop at file 57 needs a restore; one query avoids it |
| D-5 | The two columns and the three kind names leave the schema in the same file | After it no row of 0.x can be written, by any path |
| D-6 | The rule for a word that a later release reserves is not built | No scope of 1.0 can hold one (§2) |
| D-7 | A figure is published only from this sprint's run, with digest, commit, machine and date | Nothing carried from a design |
| D-8 | The review follows 10.2, in three contexts; its question on the upgrade is whether anything of 0.x gets through | It is the new promise of the release |
| D-9 | The sprint closes the epic in the documents and stops before the tag | The tag is the maintainer's |

## 8. Tests

IDs continue from T-2822 and T-R285: T-2805 to T-2821 and T-R281 to T-R284 were of the first design and are not
used again. Tests first. Every value is invented and made at run time.

| ID | Kind | Test |
|---|---|---|
| T-2822 | PostgreSQL | Migration 0057 on a database at 56. **Empty**: it applies; the two columns are gone; a policy with `name` or `iban` and a value of kind `iban` are refused, the nineteen and the twenty-one accepted; row security is forced on both tables; every column, constraint, policy and trigger state is the expected one; the lint reads it as not rolling. **With one policy** (each of: kinds of 0.7, `kinds: []`, a policy of a tenant being deleted), and **with one stored value and no policy**: it stops with SQLSTATE 55000 and the constraint name; the detail names the tenant and the two counts and nothing else; the schema version is 56; the catalogue and every row are as before. **With only** settings, an erased scope, a counter, a person, an exempt binding and an exempt day: it applies, and those rows are unchanged (noted 2027-01-01: a counter is unchanged only in a scope with no series `iban` or `other:…`; the counters of a scope that has one move on, §5.1). Twenty-one tenants with data: twenty lines, and the message says twenty-one |
| T-2823 | PostgreSQL, the binary | `pandokos migrate` on a database at 56 with a policy: exit 1, the message, the lines indented, the hint; the ledger has no row for 57. From nothing: it ends with `schema is at version 57` |
| T-2824 | upgrade suite (`-tags upgrade`, the binary of v0.7) | A tenant of v0.7 with a policy, a bound account, a declared person and a protected text (the start of `TestUpgradeToTheVault`, `test/upgrade/vault_test.go:70-127`). The query of the guide says it. The upgrade stops at 57. The backup restored, v0.7 starts and restores its text. Then the steps of the guide, with v0.7: binding cleared, policy deleted, scope erased; the query gives two zeros; the upgrade passes; 1.0 starts; a token of 0.7 is answered as unknown; a model call of the account passes unchanged until a policy of 1.0 is applied and bound, and is protected after. The rest of the suite passes unchanged |
| T-2825 | PostgreSQL | A move: the bundle of a tenant with a policy, exported and imported at schema 57, has neither column and passes its check; the check of a bundle reads a policy row by the new positions |
| T-R285 | repository | One list of kinds: the check of a policy in 0057, the order of `policy`, the enum of the API and the rows of `token` are the same nineteen; the check of a stored value is those with `name` for `person`, and `text` and `other` (T-R279, read from 0057, with no exception for `name` and `iban`). The living documents hold the sentences of §5.5 and not: `upgrade check`, "translated at the upgrade", a phone "read as Italian", `<IBAN_n>`. The release page names schema 57 and links the record of the review; every figure of its table stands beside a digest or the words "not measured" |
| T-R286 | repository | No workflow, Makefile target or script added or changed by this sprint runs `git tag`, pushes a tag, or creates or edits a release |

## 9. Definition of done

- Every test of §8 passes in CI; the tests of 17.1 to 17.3 pass; both canaries and `make secrets` pass.
- `make previous-binary && make test-upgrade` passes, with T-2824.
- `git grep -n -i -E "ordinary_words|upgrade check|psupgrade|seedV07"` finds nothing outside `docs/history`, the
  release page's list of what was removed, and migrations 0042 and 0057.
- The record of the review exists; no finding above low is open unless the maintainer accepted it by name.
- Every figure of §5.3 that CI can run is in the pages with its digest; every other cell says who runs it.
- The documents of §5.5 are aligned; the epic is closed in `docs/history/epic-17-recognition-boundary/`.
- No tag exists that this sprint made. `sprint.md` has its section 12, as built.

## 10. Consequences

- An installation of 0.x that used pseudonymization loses its vault and its policies at the upgrade, by its own
  hand, and every text protected by 0.x that was not restored first stays protected for good.
- After the tag, `test/upgrade/PREVIOUS` names v1.0.0 and T-2824 is deleted with the suite's steps for v0.7. The
  file 0057 stays: the ledger applies it once, and on a new database it runs on empty tables.
- From 1.0 a migration rolls (`docs/reference/stability.md`): the next change of a policy's members is additive.
- A kind or a language added in 1.x that takes a word a tenant may already use as a label of its own needs the rule
  the first design had (M-2), in that release.

## 11. Verified, risks, open points

### Verified while designing (2027-01-01, in the tree of 17.3)

- The stop of 0045 and how `migrate` prints it (`0045_removal_of_v04_identity.sql:74-79`; `migrate.go:109-122`;
  `internal/kernel/store/errors.go:57-63`).
- The policy `tenant_isolation` of the module's tables is for every role and row security is forced, so the owner
  sees no row without a tenant set (`0041…:190-194`); 0051 lifts it the same way.
- `0056` already grants the administration `SELECT` and `UPDATE` on `language` and `country` (`:13`), so nothing of
  the kind is needed here.
- Nothing but `lifecycle.go:60,62`, `psstore/movecheck.go:26` and the generated queries names the two columns.
- An erased scope keeps its row (`queries/sql/scope.sql:87-91`); a tenant enters `tenant_closed` when its deletion
  begins and never leaves (`0016…:231-238`).
- v0.7 has the commands the guide needs: `pseudonymization policy delete`, `account clear`, `erase`, `restore`,
  `scope list` (its `internal/cli/pseudonymization*.go`, read at the tag).
- `TestPersonalCanaryAcrossVersions` binds no account on v0.7 (`test/upgrade/personal_canary_test.go:87`), and no
  other file of the suite but `vault_test.go` uses pseudonymization before the upgrade.
- **Not verified**, first in part 0: that `erase` with `all` of v0.7 leaves no entry of a retired scope of the
  group; that v0.7 deletes a default policy once nothing is bound to it; what a deletion in its grace period lets
  the operator remove; the tests outside the module that migrate a database with pseudonymization rows to the head
  (`test/failures/world.go`, `upgrade_0043_db_test.go`).

### Risks

1. **A stop leaves schema 56** and costs a restore. Reduced by the query before the window; not removed (M-1).
2. **The protection is off between the removal and the new policies.** It is the price of "no conversion"; the
   guide orders the steps, and nothing in the program enforces them.
3. **17.3, part R, must be merged first.** Until 0057 exists, a vault of v0.7 migrated by `main` fails closed on
   every call of its scopes (an entry that cannot be read) and is not told why.
4. **The reference server is the maintainer's.** The sprint can end with bars of PSN-12 not yet asserted.
5. **The review can be stopped by its own tool**, as for identity in 10.2. What is not assessed is said, by name.

### Open points

| | Point | Taken | Who |
|---|---|---|---|
| M-1 | Where the stop is | In 0057: the schema is left at 56 and the way on is a restore. In 0045 a refusal would leave schema 44 and v0.7 would start again with no restore, but the kernel's file would name two tables of the module, against the ownership rule | maintainer |
| M-2 | A word that a release of 1.x reserves while a tenant holds it as a label | Nothing built. The stability page promises only that the words of 1.0 are not changed or given to another kind. A release that adds a language or a kind brings the rule, or is breaking for whoever holds the word | maintainer |
| M-3 | A tenant that is being deleted and still has data of 0.x | It stops the upgrade like any other: the worker of v0.7 finishes the deletion first | maintainer |
| T-1 | `IBAN` is no longer a reserved word (17.3, part R, removes the kind) | A tenant may use it as a label of its own | maintainer may keep it reserved |
| T-2 | No CHANGELOG file | None: the release pages are it | maintainer may add |
| T-3 | The review's three contexts | Module, recognizer, upgrade | reviewer may divide |

The points M-1 to M-7 of the first design are closed by the decision of 2027-01-01.

### What the maintainer's direction did not say, or the code says otherwise

1. **"Stops, changing nothing" is true of the file, not of the database**: files 45 to 56 are committed before it.
   §5.1, M-1.
2. **"Policies, settings that matter, scopes or entries"**: settings and scopes carry nothing of 0.x, and a scope
   row cannot be removed once erased. The rule is "a policy or a stored value". §5.1.
3. **Not deleting a default policy does not keep the calls protected by itself**: the operator deletes it to
   upgrade, and 1.0 starts with none. The order of the steps in the guide is what protects. §5.5.
4. **The drop of the columns is not free**: the move of a tenant names them in three places. §5.2.

## 12. As built

Written on 2027-01-01. The upgrade stops on pseudonymization data of 0.x, the schema is at 57, the documents of 1.0 are
aligned and the changed parts are reviewed. No tag was made.

### Parts

| Part | Built |
|---|---|
| A | The work of the first design, which converted the data of 0.x, is removed |
| 0 | The facts below |
| M | Migration `0057_no_data_of_0x.sql`; the two columns out of the move, its check and the generated queries; the kinds of a stored policy an enum in the API |
| P | The stop proved on rows, on the command and on a vault made by the binary of v0.7 (`TestUpgradeOfAVault`) |
| F | The figures: see "Run and not run" |
| R | The [record of the review](../../../../docs/architecture/threat-model-review-2027-01.md) and the corrections it asked for |
| D, Z | The documents, and the epic closed |

### The facts of part 0

- The merged tree of 17.3 built, and the tests of the module and of the repository passed. Nothing named the removed
  kind or forms any more. The last migration was 0056, as §5.1 reads it.
- The `file:line` references of §4 and §5 held, within a line or two.
- More places named the two columns than the three of §5.2: the column grants of the isolation tests, the list of
  columns kept until a migration drops them, the grants and checks of the schema tests, and a test fixture that stored a
  policy with the kind `name`.
- A move refuses a manifest whose ledger of migrations differs (`internal/kernel/move/import.go`), so a bundle of v0.7
  does not enter 1.0.
- With the binary of v0.7, the commands of §5.5 take a key of an administrator of the tenant; platform and organization
  administrators get `403`. `erase` of a whole scope also erases the scopes retired into it. A default policy is
  deleted once nothing is bound to it. A suspended tenant, also one whose deletion is in its grace period, refuses every
  pseudonymization command, `restore` too.
- No other test migrates a database with pseudonymization data past 56.
- **Two facts contradicted the design.** The SQL of §5.1 as first written did not stop: `pandokos.tenant` has forced row
  security, the owner sees no row of it outside an erasure, and the file applied over a stored value. And step 4 of §5.5
  cannot be done on a suspended tenant.

### What differs from the design or the plan, and why

| Where | Built | Why |
|---|---|---|
| §5.1 | `0057` reads the tenants under the setting of an erasure | Without it the file never stops |
| §5.1 | `0057` also moves the numbers of the scopes that issued a number of `IBAN` or of a label of the tenant | Found by the review (F-128): an old token could come back as a new value |
| §5.5 | The guide says to reactivate a suspended tenant first, with its traffic stopped | Part 0 |
| §5.4 | The review also changed the recognizer and its client: the form of a name word is checked, a value does not end inside a word, a phone with an extension has no such form, a letter with no capitals is no initial | F-129 to F-132 |
| §5.6, plan D.4 | `epic.md` and the sprints are **copied** to `docs/history`, not moved | As epics 10 and 16 are in the tree |
| Plan D.4 | `planning/README.md` is not changed | It names no epic |
| §9, the search of what was removed | It also finds two decision records, a line of the upgrade guide and five tests | They name what was removed, or assert that it is gone |

A search made while designing printed a few lines of two measure files. Nothing was written from them.

### Lines

`git diff --numstat 8cf4fcc7..HEAD`, from the end of 17.3 to the last commit before this section.

| What | Added | Deleted |
|---|---|---|
| Product Go and SQL (tests and generated code apart), `0057` included | 98 | 6 |
| The recognizer (tests apart) | 17 | 8 |
| `api/openapi/admin.v1.yaml` | 1 | 1 |
| Everything, with tests, documents, planning and what came from `main` | 2,718 | 212 |

### Run and not run

Run on a shared virtual machine that is not the reference server, during the sprint and not all on its last commit:

- `test/upgrade` with the binary of v0.7, `test/pseudonymization` and `test/isolation`: passed.
- The commands of §5.5 with the binary of v0.7 (part 0).
- On the recognizer's image built with the corrections: T-2734, T-2736, T-2738, T-2774 to T-2776, T-2802 to T-2804
  passed. Two cases of T-2743 (all the characters, all the texts) took more than the 30 s of the default while other tests had the processors;
  run alone they pass, in 23 s.
- The restore drill, whole, on schema 57: 31 cases, all passed, in 9 min 58 s. The [record](../../../../docs/operations/restore-drill-2027-01.md) is the one in
  force. It found no defect.
- The load of ordinary calls (`make load X=added-latency,limits`), alone on the machine, on 2027-01-01 at commit `b880ab30`, three runs of each case.
  No call failed and both targets of GW-17 are met. Median and 99th percentile of the waiting, in milliseconds, beside those of sprint 10.1:

  | Case | 10.1 | Now |
  |---|---|---|
  | 100 calls a second | 0.81 / 2.63 | 0.94 / 3.76 |
  | 500 | 0.69 / 4.70 | 0.71 / 5.62 |
  | 1,000 | 0.83 / 7.26 | 0.96 / 9.34 |
  | 2,000 | 2.66 / 19.46 | 3.55 / 32.05 |
  | 500, nine limits in the process | 1.05 / 6.41 | 0.68 / 5.75 |
  | 500, nine limits in the shared store | 3.56 / 33.10 | 2.20 / 19.86 |

  Up to 1,000 calls a second the two differ as two days of a virtual machine do: the calls made directly moved too. At 2,000 the two CPUs are nearly
  full and the runs are far apart (35, 23 and 50 ms now; one of 10.1 had 44): that case is slower, and its cause was not looked for. The CPU of a call is the same at 500 and 1,000 a second (0.63 and 0.52
  seconds for 1,000 calls). The [performance guide](../../../../docs/operations/performance.md) keeps the figures of 10.1.
- The recognizer, by the CI of the pull request, on 2027-01-01 at commit `68665f0f` merged with `main`, image `sha256:5cd418dce1877647452bb04d829b76009b4fe4764c0005632cf636832be70320`: every floor of T-2733 and T-2734 holds, and each figure
  is the one of sprint 17.1 to the decimal, after the corrections of the review too. The figures are on the [release page](../../../../docs/releases/v1.0.0.md#recognition)
  and in the [recognizer guide](../../../../docs/operations/recognizer.md#coverage-and-resources).
- Times on the machine of CI, which is not the reference server: a chat message of 85 characters 101 ms at the 95th percentile and one of 200 characters 204 ms.
  The target of PSN-12 is 100 ms for the first, just missed on this machine: it is judged on the reference server, and is at risk there. A protected text of 60,000 characters took four calls
  refused for lack of time and a fifth that passed, as the [guide of protected calls](../../../../docs/operations/protected-calls.md#6-long-texts-the-time-limit-and-retries) says.

Not run:

- Nothing on the reference server: the time and memory of the recognizer, the time of a protected call there, and the
  load of protected calls are the maintainer's (§5.7). A bar of PSN-12 that is missed is for the maintainer to accept.
- `make live`: it spends money.

### The review

Three reviewers that wrote none of the code, each with one part, and a second reader:
[threat-model-review-2027-01.md](../../../../docs/architecture/threat-model-review-2027-01.md). Fifteen findings, F-128 to F-142:
one high and four medium, corrected; ten low, which are limits or sentences that were wrong, now stated in the documents.
The corrections of the recognizer, made after the second reader, were read and attacked by the reviewer who had found the
defects; the last change of migration `0057` was not read by a separate reader of that review. What the assessment of December 2026
said of this module was read again: nothing is open again. Identity and sessions stay not assessed.

### Open

The points of §11 and of the [record of the epic](../../../../docs/history/epic-17-recognition-boundary/README.md#decisions-to-confirm).
The checklist of §5.7 is on the [release page](../../../../docs/releases/v1.0.0.md#maintainer-actions-outside-the-repository).
