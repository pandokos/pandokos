# Sprint 16.2 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. This plan adds the contracts (signatures, SQL, API content)
  and the order of work; where the two disagree, sprint.md wins and the disagreement is reported.
- Branch: created from `main` by the orchestrator, after the epic's first sprint is on `main`. Before anything else
  the first part checks that the identifiers of the design are still free there (tests from T-1904 and T-R178,
  M93 to M98, ADR 0103, migrations 0039 and 0040, ranks 1240 to 1260, role order 150, 293 operations) and stops
  with a report if one is taken.
- Parts: A0 (two measurements, each with its fallback decided) → A1 (kernel and scaffolding) → B (tests) → C1 to C9
  (implementation) → D (CI, upgrade) → E (documents) → F (verification). Each part is by an agent that reads
  sprint.md, this file and the rules below, and nothing of an earlier conversation.

**What can run in parallel.** A0a and A0b with each other and with A1. After B: C1, C2 and C3 with each other
(the migration, the pure packages `token`, `canon`, `role`, `jsontext`, `names`, and the permissions touch
disjoint files). C4 (`scope`) needs C3. C5 (`detect`) needs C4 and runs beside C6 (`psstore`), which needs C1, C2 and C4. C7 (the API
document and the handlers) needs C5 and C6. C8 (lifecycle, retention) needs C6 and runs beside C7. C9 (commands,
telemetry) needs C7. E can start beside C7.

**The parts and their size.** Lines are of Go, SQL and YAML written by hand, tests apart; they are an estimate to
split the work, not a budget.

| Part | What | Size | Needs | Beside |
|---|---|---|---|---|
| A0a | X-6 on foreign names | small: a data file, 80 lines of Python, a report | | A0b, A1 |
| A0b | The load of the audit | small: one benchmark, 150 lines | | A0a, A1 |
| A1 | `SealMany`; the keyword and the path of an unknown member; ten codes and `successor`; empty packages | medium: 450 lines, three kernel packages | | A0a, A0b |
| B | Every test of §9, failing | large: 4,500 lines of tests; two agents can split it, pure packages and database | A1 | |
| C1 | `names.Holders`; permissions, the role, migration 0039 | small: 150 lines | B | C2, C3 |
| C2 | Migration 0040, grants, triggers | medium: 330 lines of SQL | B | C1, C3 |
| C3 | `token`, `canon`, `role`, `jsontext` | large: 1,300 lines; `jsontext` is half of it and can be a part of its own beside the other three | B | C1, C2 |
| C4 | `scope` | large: 1,100 lines, the centre of the sprint | C3 | |
| C5 | `detect` | medium: 450 lines | C4 | C6 |
| C6 | `psstore` and its statements | large: 900 lines and 40 statements | C1, C2, C4 | C5 |
| C7 | The API document and `psadmin` | large: 700 lines of YAML, 900 of handlers | C5, C6 | C8, E |
| C8 | Lifecycle, move, retention, the recovery script | medium: 450 lines | C6 | C7 |
| C9 | Commands, telemetry | small: 300 lines | C7 | D |
| D | CI, fuzz, upgrade | small | C8 | C9 |
| E | ADR 0103, the guide, the references | medium: documents only | C7 for the references | C7 to C9 |
| F | Verification | medium: reads and runs, writes nothing but §13 | all | |

## Rules for the implementer

1. **Commits.** Every commit is signed off (`git commit -s`) with the identity of the repository's git
   configuration, never changed or overridden, and keeps the signature the configuration asks for. A message says
   what changed and why, in the style of `git log`; it names no tool and no assistant and has no trailer but
   `Signed-off-by`. No push, pull request, tag, new branch, merge or rebase: the orchestrator does that.
2. **Tests first.** Part B writes every test of §9, confirms each fails for the right reason, and commits them
   alone. Later parts make them pass and never weaken, skip or delete one. A test that turns out wrong is corrected
   in a commit of its own that says why.
3. **A gap is a question.** Where this plan is silent about something a caller or an operator can observe (a
   status, a code, a member, what is stored, what is logged), stop and ask; do not fill it. Where it is silent about
   something internal, verify in the code, take the most conservative resolution that keeps the guarantees of
   sprint.md, and declare it as a deviation in the report of the part.
4. **Nothing real.** Every name, phone, address and document in a test, a fixture, a golden file or a document is
   invented. No value of a person appears in an error, a log line, a test name or a failure message: a failing
   assertion prints positions and lengths.
5. **Secrets.** No committed line may be reported by the secret scan (`make secrets`): build key-like and canary
   values at run time. An entry in `.gitleaks.toml` is not a fix.
6. **The product is generic.** Name no integrator, customer or other project. Simple English, the style of the files
   around. No identifier or comment carries a label of the design ("S-5", "rule 4", "stage 1"): name things for what
   they are; a reference to the design belongs at most in a package comment.
7. **Errors of the module never hold a text.** An error type of `scope`, `detect`, `psstore` and `psadmin` has a
   code, positions and counts. Never `fmt.Errorf("… %q", value)`, never `%v` of a request. T-1952 looks for it.
8. **Before closing a part:** `go build ./...`, `go vet ./...`, the tests of the touched packages (with the
   database where they need it), `golangci-lint run` on them, `go test ./test/repo/ ./test/ownership/`, `make
   secrets`, a clean tree, everything committed. Then a short report: commits, deviations, what the next part must
   know.
9. `CONTRIBUTING.md`, section "Modules", is the checklist of adding to a module: part F walks it.

## Environment

As the plan of 16.1: Go of `go.mod`, PostgreSQL through the test harness (`test/dbtest`), `make generate`, `make
migrations-sum`. No recognizer container is needed: every test of this sprint uses the fake of `recognizer`
(`recognizertest`, 16.1) or none. The experiments need Python 3 with the standard library only.

## Part A0 — Two measurements (before B; each ends with a report)

### A0a. X-6: similar words on foreign names (§5.9)

1. In `experiments/pseudonymization/`: add `foreign.txt`, at least 2,000 first names and 2,000 surnames with their
   language, from a public source whose licence allows it (the national statistics of residents by citizenship give
   the languages; public name lists give the names). State source, licence and date in the README. Names only, no
   person. The languages: at least Romanian, Albanian, Arabic (in Latin letters, with its common spellings),
   Ukrainian and Russian (transliterated), Chinese (pinyin), Hindi and Bengali (Latin), Spanish, Tagalog.
2. Extend `tolerance.py` with a third population: scopes of 5 declared words drawn from `foreign.txt` and the
   product's lists together, 20,000 scopes, a fixed seed; a new word of another person arrives; the rule of §5.9
   decides with `names.Known` of the product's files (`internal/modules/pseudonymization/names/data`).
3. Report: the share of names of `foreign.txt` that the lists hold; the share of cases in which the word of another
   person takes a registered token, with its 95% interval (Wilson); the pairs that cause it, the 30 most frequent;
   the share of real typing slips still recovered.
4. **Passed**: at most 0.2%, and the upper end of the interval at most 0.5%. **Failed**: apply the fallback, which is decided (§8.1), report it,
   and continue the sprint **without** similar words: `configureScope` refuses `similar_words: true` with `409
   invalid_state`, the settings refuse `default_similar_words: true`, T-1920 and the similar-word rows of T-1914,
   T-1915, T-1950 are marked skipped with the reason, part C4 leaves the rule out, the guide says the option is not
   available. Nobody narrows the rule (a longer word, a list more) without the maintainer.

**Done when** the figures are in the README of the experiments and in §13 of sprint.md.

### A0b. The load of auditing each restoration (§5.14)

1. A benchmark in `test/pseudonymization/auditload_test.go` (with the database tests), which needs no code of the
   sprint: each transaction of a tenant reads five rows of an indexed tenant table (`service_account` does) and
   writes one row with `audit.RecordTenant`.
2. Runs: 1, 8 and 32 goroutines on one tenant for 20 s each; then 8 on tenant A while 8 run on tenant B. Record
   transactions a second and the 50th, 95th and 99th percentile of the transaction, and the same without the audit
   row.
3. **Confirmed**: one tenant reaches 100 a second with the 95th percentile at most 25 ms at 8 callers, and tenant
   B's percentile with A loaded is within 20% of B alone. **Not confirmed**: the fallback of §5.14 is decided (§8.1): C2 adds the
   table `pseudonymization_restoration`, C7 writes to it instead of the audit log, and the result is reported.
4. The benchmark stays as T-1962, run by `make bench` only, never asserted in CI.

**Done when** the table is in §13 with the machine it ran on.

## Part A1 — Kernel additions and scaffolding (no behaviour of the vault)

1. `internal/kernel/vault/sealmany.go`: `SealMany` of §5.3 and its three types. It follows `Sealer.Seal`
   (`sealer.go:153`) step by step: `EnsureDataKey`, the read of the data key, `Keyring.UnwrapDataKey`, `NewDataKey`,
   the raw key cleared; then `DataKey.Seal` for each value and, where `Index` is not nil, the 16 bytes of the
   fingerprint (`DataKey.Fingerprint` returns their hexadecimal form: share the code). A value with a nil
   `Plaintext` is only fingerprinted. Its errors are those of `Seal`. An empty list, and a value with neither, are
   errors. Nothing else is added to the library: no session, no function that opens. T-1925.
2. `internal/apigen`: the schema keyword `x-pandokos-values` (boolean, on a request body schema); the generated
   operation gets `CarriesValues`. `internal/kernel/adminapi/runtime.go`: in the branch of `json: unknown field`
   (`:458`), a body that carries values answers with the message `has a member that is not part of this body` and,
   as `field`, **the path of the object that holds the member**. `encoding/json` gives the name and not the place,
   so for such a body the decoder finds it with a second pass over the bytes: a walk with `json.Decoder.Token`
   beside the generated schema of the body (objects, arrays, members), which stops at the first member that the
   schema does not have and returns the path of its parent (`body`, `people[0]`, `people[0].names[1]`). The walk
   never copies a member's name or a value into the error. Document the keyword in `docs/reference/admin-api.md`,
   "The accepted subset". T-1926.
3. The problem document gains the optional member `successor` (string, the pattern of a scope name), and
   `adminapi.RequestError` the field `Successor`, written only when the code is `scope_retired`. The ten codes of
   §5.12 in the `ProblemCode` enumeration and in `internal/kernel/admin/problem.go`, with these sentences:

   | Code | Status | Title | Detail |
   |---|---|---|---|
   | `scope_busy` | 503 | Scope busy | The scope is being changed by another request. Repeat the request. |
   | `scope_retired` | 409 | Scope retired | The scope was retired into another. Use the scope named in successor. |
   | `scope_limit_reached` | 409 | Scope limit reached | The scope holds its maximum number of values, people or numbers. |
   | `tenant_scope_limit_reached` | 409 | Tenant scope limit reached | The tenant holds its maximum number of scopes. |
   | `tokens_not_restored` | 409 | Tokens not restored | Some tokens could not be restored. Nothing was restored. |
   | `json_not_preserved` | 422 | JSON not preserved | The document could not be kept valid. Nothing was written. |
   | `recognizer_not_configured` | 409 | Recognizer not configured | This installation has no recognizer. Nothing was protected. |
   | `recognizer_unavailable` | 503 | Recognizer unavailable | The recognizer did not answer. Nothing was protected. |
   | `recognizer_timeout` | 504 | Recognizer timeout | The recognizer did not answer in time. Nothing was protected. |
   | `recognizer_too_large` | 413 | Too large for the recognizer | The texts are too large for the recognizer. Nothing was protected. |

   `scope_busy` sets `Retry-After: 1` (see how `too_many_attempts` sets its header). T-1927.
4. Empty packages with their `doc.go`: `token`, `canon`, `role`, `jsontext`, `scope`, `detect`, `psstore`,
   `psadmin`, `perm`, `migrations`, `queries`. The ownership map, `.golangci.yml` (the module's `depguard` rules:
   `scope`, `token`, `canon`, `role`, `jsontext` import no `store`, `vault`, `net/http`, `log/slog`; only `psstore`
   imports `vault`), `sqlc.yaml` (both schema lists and a query block), the `generate` target.

**Done when** T-1925 to T-1927 pass and `go test ./test/repo/ ./test/ownership/` passes.

## Part B — Tests (written first, failing, committed alone)

| File | Tests |
|---|---|
| `token/token_test.go`, `token/fuzz_test.go` | T-1904 to T-1906 |
| `canon/canon_test.go` | T-1907, T-1908 |
| `role/role_test.go` | T-1909 |
| `names/names_test.go` | T-1910 |
| `jsontext/jsontext_test.go`, `jsontext/fuzz_test.go` | T-1911 to T-1913 |
| `scope/property_test.go`, `scope/invariants_test.go` | T-1914, T-1915, T-1917 |
| `scope/golden_test.go`, `scope/testdata/golden.jsonl`, `scope/testdata/broken-*.jsonl` | T-1915, T-1916 |
| `scope/scope_test.go` | T-1918, T-1920 to T-1922 |
| `detect/detect_test.go` | T-1923, T-1924 |
| `test/pseudonymization/schema_db_test.go` | T-1928, T-1929 |
| `test/pseudonymization/store_db_test.go` | T-1930 to T-1932, T-1938, T-1966, T-1967, T-1970 to T-1974 |
| `test/pseudonymization/concurrency_db_test.go` | T-1933 to T-1937, T-1965, T-1975 |
| `test/pseudonymization/retire_db_test.go` | T-1919 |
| `test/pseudonymization/api_db_test.go` | T-1939 to T-1950, T-1953, T-1954, T-1968, T-1969 |
| `test/pseudonymization/canary_db_test.go` | T-1951, T-1952 |
| `test/pseudonymization/lifecycle_db_test.go` | T-1955 to T-1958 |
| `test/isolation` (spec, fixtures), `test/dbtest/lifecycle.go` | T-1959; the populated tenant has a scope with entries, a person, a similar word, a retired scope and an erased scope |
| `internal/telemetry/pseudonymization_reference_test.go` | T-1960 |
| `test/pseudonymization/budget_db_test.go` | T-1961 |
| `internal/modules/pseudonymization/module_test.go` | T-1963 |
| `internal/cli/pseudonymization_test.go` | T-1964 |
| `test/repo/pseudonymization_test.go` | T-R178 to T-R182 |

Notes for the tests:

- **The property tests** (T-1914, T-1917) use `math/rand/v2` with fixed seeds and print the seed and the
  index of the history on failure, never a text. The generator of histories is the one of `vault_model.py` ported: a
  small population of invented people, some sharing a word, some words ordinary, some one slip apart; calls drawn
  among protect, register, remove, erase, a typed token, a text already protected.
- **The checker of the invariants** (`scope/invariants_test.go`) is a function of a trace alone, the calls and
  their answers, and does not look inside the state. So it judges the Go code (T-1914) and a file the model wrote
  (T-1915) the same way.
- **The files of the model.** `experiments/pseudonymization/vault_golden.py`, a new script, runs `vault_model.py`
  and writes one JSON line a call (the call and the tokens of its answer): `golden.jsonl`, 300 seeded histories
  with every rule on, and eight files `broken-<rule>.jsonl`, 200 histories each with that rule off. It sets the
  model's key function to lower case and NFC (§5.5) and says so in its header. The model writes Italian labels;
  the Go test reads them through the table of `token`. Where the product goes beyond the model (kinds other than
  names, JSON, retired scopes, parts) the files do not go. They are regenerated only on purpose; the README has
  the command and the test says so when it fails. **No switch of a rule exists in Go**, in a test file either.
- **T-1919** is a database test, because retiring lives in the store and the handlers. It builds its own
  histories through the handlers: three scopes, two people who share a word, retirements at random points
  (A into B, then B into C; C into A refused while A is retired). Its two fixed cases are the review's: A holds
  Mario 1 and Rossi 2, B holds Giulia 1, Mario 2 and Rossi 3, A is retired into B, a protect of "Giulia" under A is
  `scope_retired` and `<NAME_1>` under A restores Mario; and the chain, where no call under A or B issues a token
  after B is retired into C.
- **Seams**, all unexported and set through an `export_test.go`: a hook between the two phases of protect
  (T-1935), between the statements of a read (T-1966), between the read and the touch (T-1965); a switch that skips
  the lock (T-1932); the clock (T-1938, T-1957); the key provider that counts (T-1925, T-1972); the recognizer (the
  fake of 16.1).
- **The canary** searches the tables with a query built from `information_schema.columns`: every column of every
  table of the schema, cast to text, and `encode(col, 'escape')` for `bytea`. It must fail first on a deliberate
  leak (a debug line added and removed in the test's own setup proves the search works).

**Done when** every test compiles, fails for the right reason, and the commit holds tests only.

## Part C — Implementation

### C1. `names.Holders`; permissions and the role

- `names`: `Lists` keeps `map[string]int` for first and last; `Holders(word string) (first, last int)`; the
  predicates and `Loaded` unchanged. Measure the resident memory before and after and put it in the report.
- `perm/perm.go`: the three permissions (ranks 1240, 1250, 1260; `InTenant` true; `Support` false; owner
  `pseudonymization`) and `authz.DeclareRoles` with `pseudonymization-user` (order 150, `Members` false,
  permissions: `pseudonymization:protect`). The golden of roles and `docs/reference/permissions.md` regenerated.
- `internal/kernel/store/migrations/sql/0039_role_names.sql`: `-- pandokos:compatible-from 38`; the constraint of
  `0029_role_names.sql` with `'pseudonymization-user'` added, `NOT VALID`; its name in the lint of rolling
  migrations; `collidingRoles` of `cmd/pandokos/upgrade.go` reads the names from the declared roles, so check that
  it sees the new one.

### C2. Migration 0040

`internal/modules/pseudonymization/migrations/sql/0040_pseudonymization.sql`, `-- pandokos:compatible-from 38`,
`migrations.sum`, `migrations.go` (as the broker's). The probe of `test/probe` moves to `0041_probe.sql`. **No
foreign key has `ON DELETE CASCADE`.**

```sql
CREATE TABLE pandokos.pseudonymization_settings (
    tenant_id             uuid        NOT NULL,
    default_restore       text        NOT NULL DEFAULT 'normalized',
    default_similar_words boolean     NOT NULL DEFAULT false,
    unused_retention_days integer,
    scopes                integer     NOT NULL DEFAULT 0,
    name_key_version      integer,
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pseudonymization_settings_pkey PRIMARY KEY (tenant_id),
    CONSTRAINT pseudonymization_settings_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_settings_restore_valid CHECK (default_restore IN ('normalized', 'exact')),
    CONSTRAINT pseudonymization_settings_similar_normalized CHECK (default_restore <> 'exact' OR NOT default_similar_words),
    CONSTRAINT pseudonymization_settings_retention_range CHECK (unused_retention_days BETWEEN 1 AND 3650),
    CONSTRAINT pseudonymization_settings_scopes_range CHECK (scopes BETWEEN 0 AND 1000000),
    CONSTRAINT pseudonymization_settings_name_key_version_positive CHECK (name_key_version >= 1)
);

CREATE TABLE pandokos.pseudonymization_scope (
    tenant_id     uuid        NOT NULL,
    id            uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name          text,
    name_lookup   bytea,
    restore       text        NOT NULL,
    similar_words boolean     NOT NULL DEFAULT false,
    retired_into  uuid,
    version       bigint      NOT NULL DEFAULT 0,
    entries       integer     NOT NULL DEFAULT 0,
    people        integer     NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now(),
    erased_at     timestamptz,
    CONSTRAINT pseudonymization_scope_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT pseudonymization_scope_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_scope_name_key UNIQUE (tenant_id, name),
    CONSTRAINT pseudonymization_scope_name_lookup_key UNIQUE (tenant_id, name_lookup),
    CONSTRAINT pseudonymization_scope_name_one CHECK ((name IS NULL) <> (name_lookup IS NULL)),
    CONSTRAINT pseudonymization_scope_name_format CHECK (name IS NULL OR name ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$'),
    CONSTRAINT pseudonymization_scope_name_lookup_length CHECK (name_lookup IS NULL OR octet_length(name_lookup) = 16),
    CONSTRAINT pseudonymization_scope_restore_valid CHECK (restore IN ('normalized', 'exact')),
    CONSTRAINT pseudonymization_scope_similar_normalized CHECK (restore <> 'exact' OR NOT similar_words),
    CONSTRAINT pseudonymization_scope_retired_fkey FOREIGN KEY (tenant_id, retired_into)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id),
    CONSTRAINT pseudonymization_scope_retired_other CHECK (retired_into IS NULL OR retired_into <> id),
    CONSTRAINT pseudonymization_scope_counts CHECK (entries BETWEEN 0 AND 11000 AND people BETWEEN 0 AND 1000)
);
CREATE INDEX pseudonymization_scope_retired ON pandokos.pseudonymization_scope (tenant_id, retired_into)
    WHERE retired_into IS NOT NULL;

CREATE TABLE pandokos.pseudonymization_counter (
    tenant_id uuid    NOT NULL,
    scope_id  uuid    NOT NULL,
    series    text    NOT NULL,
    last      integer NOT NULL,
    CONSTRAINT pseudonymization_counter_pkey PRIMARY KEY (tenant_id, scope_id, series),
    CONSTRAINT pseudonymization_counter_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_counter_scope_fkey FOREIGN KEY (tenant_id, scope_id)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id),
    CONSTRAINT pseudonymization_counter_series_format CHECK (series ~ '^([a-z_]{2,16}|other:[A-Z]{2,16})$'),
    CONSTRAINT pseudonymization_counter_last_range CHECK (last BETWEEN 1 AND 999999)
);

CREATE TABLE pandokos.pseudonymization_entry (
    tenant_id    uuid        NOT NULL,
    id           uuid        NOT NULL,
    scope_id     uuid        NOT NULL,
    kind         text        NOT NULL,
    label        text        NOT NULL DEFAULT '',
    number       integer     NOT NULL,
    role         text,
    as_number    boolean     NOT NULL DEFAULT false,
    part         boolean     NOT NULL DEFAULT false,
    alias_of     uuid,
    lookup       bytea       NOT NULL,
    key_version  integer     NOT NULL,
    sealed       bytea       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_on date        NOT NULL DEFAULT CURRENT_DATE,
    CONSTRAINT pseudonymization_entry_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT pseudonymization_entry_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_entry_scope_fkey FOREIGN KEY (tenant_id, scope_id)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id),
    CONSTRAINT pseudonymization_entry_lookup_key UNIQUE (tenant_id, scope_id, kind, lookup),
    CONSTRAINT pseudonymization_entry_number_key UNIQUE (tenant_id, scope_id, kind, label, number),
    CONSTRAINT pseudonymization_entry_kind_valid CHECK (kind IN ('name', 'address', 'email', 'phone', 'tax_code',
        'iban', 'card', 'vat', 'text', 'other')),
    CONSTRAINT pseudonymization_entry_label CHECK ((kind = 'other') = (label <> '') AND label ~ '^([A-Z]{2,16})?$'),
    CONSTRAINT pseudonymization_entry_number_range CHECK (number BETWEEN 1 AND 999999),
    CONSTRAINT pseudonymization_entry_role CHECK ((kind = 'name') = (role IS NOT NULL)
        AND (role IS NULL OR role IN ('given', 'family'))),
    CONSTRAINT pseudonymization_entry_alias_fkey FOREIGN KEY (tenant_id, alias_of)
        REFERENCES pandokos.pseudonymization_entry (tenant_id, id),
    CONSTRAINT pseudonymization_entry_alias_name CHECK (alias_of IS NULL OR (kind = 'name' AND alias_of <> id)),
    CONSTRAINT pseudonymization_entry_marks CHECK (NOT (as_number OR part) OR kind NOT IN ('name', 'text')),
    CONSTRAINT pseudonymization_entry_lookup_length CHECK (octet_length(lookup) = 16),
    CONSTRAINT pseudonymization_entry_key_version_positive CHECK (key_version >= 1),
    CONSTRAINT pseudonymization_entry_sealed_length CHECK (octet_length(sealed) BETWEEN 30 AND 640)
);
CREATE INDEX pseudonymization_entry_unused ON pandokos.pseudonymization_entry (tenant_id, last_used_on);
CREATE INDEX pseudonymization_entry_alias ON pandokos.pseudonymization_entry (tenant_id, alias_of) WHERE alias_of IS NOT NULL;

CREATE TABLE pandokos.pseudonymization_person (
    tenant_id   uuid        NOT NULL,
    id          uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    scope_id    uuid        NOT NULL,
    external_id text        NOT NULL,
    number      integer     NOT NULL,
    active      boolean     NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pseudonymization_person_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT pseudonymization_person_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_person_scope_fkey FOREIGN KEY (tenant_id, scope_id)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id),
    CONSTRAINT pseudonymization_person_external_key UNIQUE (tenant_id, scope_id, external_id),
    CONSTRAINT pseudonymization_person_number_key UNIQUE (tenant_id, scope_id, number),
    CONSTRAINT pseudonymization_person_external_format CHECK (external_id ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$'),
    CONSTRAINT pseudonymization_person_number_range CHECK (number BETWEEN 1 AND 999999)
);

CREATE TABLE pandokos.pseudonymization_person_entry (
    tenant_id uuid     NOT NULL,
    person_id uuid     NOT NULL,
    form      smallint NOT NULL,
    position  smallint NOT NULL,
    entry_id  uuid     NOT NULL,
    CONSTRAINT pseudonymization_person_entry_pkey PRIMARY KEY (tenant_id, person_id, form, position),
    CONSTRAINT pseudonymization_person_entry_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_person_entry_person_fkey FOREIGN KEY (tenant_id, person_id)
        REFERENCES pandokos.pseudonymization_person (tenant_id, id),
    CONSTRAINT pseudonymization_person_entry_entry_fkey FOREIGN KEY (tenant_id, entry_id)
        REFERENCES pandokos.pseudonymization_entry (tenant_id, id),
    CONSTRAINT pseudonymization_person_entry_form_range CHECK (form BETWEEN 0 AND 16),
    CONSTRAINT pseudonymization_person_entry_position_range CHECK (position BETWEEN 0 AND 255)
);
CREATE INDEX pseudonymization_person_entry_entry ON pandokos.pseudonymization_person_entry (tenant_id, entry_id);
```

`entries` may reach 11,000 because the 1,000 entries of kind `text` are counted in the column and not in the limit
of §5.12, which the code applies.

Then, as 0028 does for each table: the `row_guard` trigger where 0028 has one, the `tenant_open` statement trigger,
`ENABLE` and `FORCE ROW LEVEL SECURITY`, the policy `tenant_isolation`. And:

- **The grants, exactly the table of §5.2**, column by column: `GRANT SELECT`, `GRANT INSERT`, `GRANT UPDATE
  (columns…)`, `GRANT DELETE` for each role, and for the worker on the entry `GRANT SELECT (every column but
  sealed)`. Nothing to `pandokos_gateway`. T-1928 checks each as the role, with a `SELECT … FOR UPDATE` where the
  design says the role locks.
- `pandokos.pseudonymization_counter_monotonic()`, a `BEFORE UPDATE` row trigger on the counter: `RAISE EXCEPTION`
  with a fixed message and `ERRCODE = 'check_violation'` when `NEW.last < OLD.last`; `SECURITY INVOKER`, `SET
  search_path = pg_catalog`, as the functions the lint of the isolation harness accepts.
- `pandokos.pseudonymization_scope_fixed()`, a `BEFORE UPDATE` row trigger on the scope: refuses a change of `id`,
  and a change of `restore` unless `OLD.entries = 0 AND OLD.people = 0`.

**Done when** T-1928 passes, `make migrations-sum` is clean, the schema test of rolling migrations passes.

### C3. `token`, `canon`, `role`, `jsontext`

```go
// token
type Word struct{ Label string; Number int }
type Token struct{ Person int; Words []Word }               // Person 0: a plain token of one word
type Span struct{ Start, End int; Token Token; Near bool }   // byte offsets; Near: a near miss, Token empty
// Scan finds what has the shape of a token, whatever its label, and the near misses. near says whether a label,
// in capitals, is one that makes a near miss: a reserved one or a label of the scope's other values.
func Scan(text string, near func(label string) bool) []Span  // in order, not overlapping
func ScanBare(text string, near func(label string) bool) []Span // LABEL_n without brackets, for check
func (t Token) String() string
func Reserved(label string) (kind string, ok bool)           // the table of §5.4, both languages
func Label(kind string, family bool) string                  // the English label written in this sprint
const MaxWords, MaxDigits, MaxLen = 8, 6, 120

// canon
type Kind string                                            // the ten of §5.2
type Mode uint8                                             // Normalized, Exact
func NFC(s string) string
func Lower(s string) string                                 // strings.ToLower(NFC(s))
func Plain(s string) string                                 // Lower without accents: to find a name word only
func Key(k Kind, m Mode, written string) string             // the key of identity
func Shown(k Kind, m Mode, written string) string           // the text to restore, fixed when the entry is created
func Words(name string) []string                            // particles and apostrophes joined to their word
type Candidate struct{ Start, End int; Key string }
func Candidates(k Kind, m Mode, text string) []Candidate    // the table of §5.5, for the kinds found by their key

// role
type Role uint8                                             // Given, Family
func Decide(words []string, i int, afterTitle bool, l *names.Lists) Role

// jsontext
type Leaf struct {
    Start, End int   // in the view
    Key        bool  // a key of an object
    Number     bool  // a number: replaced whole or not at all, and then written as a string
    Level      int   // 0: a text that is no document; 1: a leaf of the document; 2 and up: of a document in a string
    Deep       bool  // a string at the fourth level that holds a document: its tokens are listed, not restored
}
type View struct{ … }                                       // the decoded text; for each of its bytes, the source range
// Decode decodes four levels of documents. With strict (protect) a document found deeper is ErrTooDeep. Without
// (restore, check) it is no error: the string that holds it stays one leaf, not decoded further, marked Deep.
func Decode(text string, strict bool) (View, error)
func (v View) Text() string
func (v View) Leaves() []Leaf                               // empty for a text that is no document
func (v View) Clip(start, end int) [][2]int                 // a span cut at the edges of the leaves it touches
type Replacement struct{ Start, End int; With string; AsNumber bool } // positions in the view, inside one leaf
func (v View) Rewrite(r []Replacement) (string, error)      // ErrNotPreserved; escapes With once for each level
```

`Rewrite` copies the source and changes only the ranges of the replacements, so everything outside the changed
leaves is byte for byte. A replacement that covers a whole number leaf writes a string in its place; one with
`AsNumber` that is the whole content of a string leaf writes the bare number in place of the string, quotes
included. Then it checks every document, at every level, with `json.Valid`, and counts the distinct keys of each
object before and after. The same `View` serves protect (spans to tokens) and restore (tokens to values).
`golang.org/x/text/unicode/norm` becomes a direct dependency (it is in `go.mod` as an indirect one, line 39); no
other is added.

**Done when** T-1904 to T-1913 pass; the two fuzz targets run 30 s clean and are in `make fuzz`.

### C4. `scope`

```go
type Ref struct{ Kind canon.Kind; Label string; Number int } // what a token names
type State struct{ … }                 // entries, people, counters, options; built by psstore or by a test
type Options struct{ Restore canon.Mode; SimilarWords bool }

type Found struct{ Start, End int; Kind canon.Kind; Label string; Written string; AsNumber, Part bool; NameRun int }
type Plan struct {                     // what a call would change; empty when nothing is new
    Entries  []NewEntry                // kind, label, number, role, marks, alias target, key, shown
    People   []NewPerson
    Links    []Link
    Cleared  []int                     // entries whose alias ends
    Counters map[string]int
    Deleted  Deleted                   // entries, people and links to delete: erase, and the oldest text entries
    Used     []int                     // the entries the answer used: to touch
}
func (s *State) Protect(texts []Text, found [][]Found) (repl [][]jsontext.Replacement, p Plan, rep ProtectReport, err error)
func (s *State) Register(people []Person) (Plan, RegisterReport, error)
func (s *State) Remove(ids []string) (Plan, int)
func (s *State) Erase(sel Selector) (Plan, EraseReport, error) // one scope; psadmin calls it for each of the group
func (s *State) Keys(sel Selector) []Key   // the keys a selector means in this scope: to erase them in the others
func (s *State) Apply(p Plan)              // the same change psstore writes; the property tests use it

// Restoring needs no State: the tokens are read first, the rows fetched by number, then the texts written.
func Refs(views []jsontext.View, near func(string) bool) (refs []Ref, rep RestoreReport)
func Restore(views []jsontext.View, shown map[Ref]Shown, near func(string) bool) (repl [][]jsontext.Replacement, rep RestoreReport)
```

`Protect` is a function of its arguments and the state: no clock, no randomness, no I/O. The order of new numbers is
the order of first appearance in the texts, then in the people. `Plan` is what `psstore` writes, so the store adds no
rule. The errors are `*scope.Error{Code, Text int, Field string}`. **There is no switch of a rule**, exported or
not. Retiring is not in this package: under a retired name nothing is computed (C7).

**Done when** T-1914 to T-1918 and T-1920 to T-1922 pass.

### C5. `detect`

`detect.Pipeline{Recognizer *recognizer.Client; Lists *names.Lists}` with two functions, because the recognizer is
called once and the rest may run twice (§5.6):

```go
func (p *Pipeline) Recognize(ctx context.Context, mode Mode, views []jsontext.View) (Spans, error)
func (p *Pipeline) Find(views []jsontext.View, spans Spans, known scope.Known, near func(string) bool) [][]scope.Found
```

`Recognize` maps the client's errors with `recognizer.Outcome` to the four codes of §5.6. `Find` is pure: the
token-shaped parts, the known values (`canon.Candidates`, the order of §5.5), the name words, the second sign for
ordinary words (the constant 0.15, with a comment on where it was measured), `rules.Find` on the recognizer's
spans, the overlaps of §5.6 with their parts, the cut at the leaves of a document. No interface for stages that
do not exist: 16.3 adds its code here.

**Done when** T-1923, T-1924 pass.

### C6. `psstore`

Queries in `queries/sql/{scope,entry,person,settings,lifecycle}.sql`. Every parameter of type text is one of: a
scope name, an external id, a kind, a label, a role, a series, a restore mode (T-R179 holds the list).

```go
type Store struct{ … }                                    // db, sealer, unsealer
type Meta struct{ ID uuid; Version int64; Exists, Erased bool; RetiredInto *uuid; Successor string }
// Read is the read without a lock of §5.10: the scope, its rows, the version again; three tries, then ErrBusy.
// A name with no scope gives an empty State and Meta.Exists false. Values are opened through the unsealer.
func (s *Store) Read(ctx, t tenant.ID, name string) (*scope.State, Meta, error)
// Write is the writing transaction of §5.10. plan is called on the state that holds under the lock.
func (s *Store) Write(ctx, t tenant.ID, name string, read Meta, create *Defaults,
    plan func(*scope.State, Meta) (scope.Plan, error), audit func(store.Tx, Meta, scope.Plan) error) (scope.Plan, Meta, error)
// Touch locks, in the order of id, the entries a call used and whose date was old when read, and sets their date;
// it returns ErrChanged when it locked fewer rows than asked (one was deleted).
func (s *Store) Touch(ctx, tx store.Tx, ids []uuid) error
// ByNumber is the one statement of restore and check: the scope and its entries with these numbers, not opened.
func (s *Store) ByNumber(ctx, tx store.Tx, name string, refs []scope.Ref, sealed bool) (Meta, []Row, error)
func (s *Store) Open(ctx, t tenant.ID, rows []Row) (map[scope.Ref]scope.Shown, error)   // after the commit
// Group runs fn in a transaction that holds the locks of the whole group of the scopes named, taken in the order
// of id and read again. A set that changed rolls the transaction back and a new one tries: three, then ErrBusy.
// With settings true the tenant's settings row is locked before any scope.
func (s *Store) Group(ctx, t tenant.ID, names []string, settings bool, fn func(store.Tx, []Meta) error) error
// Warm loads the unsealer's key of the tenant; Write and Group call it before they open their transaction.
func (s *Store) Warm(ctx, t tenant.ID)
```

- **Finding a scope**: `WHERE name = $1 OR name_lookup = $2`. The settings row is read first (it also gives the
  defaults): with `name_key_version` null, `$2` is null and the unsealer is not called; otherwise `$2` is
  `Unsealer.Fingerprint(tenant, name_key_version, 0x02 ‖ name)`, decoded from hexadecimal.
- **Locks in one order**: the settings row first, when the transaction may change it (a scope created or deleted,
  a scope erased whole); then scopes in the order of `id`; then entries in the order of `id`.
- **`Write`**: `Warm` first, outside the transaction. Then `SET LOCAL lock_timeout = '2s'`. If the scope is absent and `create` is given: one statement raises
  `settings.scopes` (`INSERT … ON CONFLICT (tenant_id) DO UPDATE SET scopes = scopes + 1 WHERE scopes < 1000000
  RETURNING`; no row is `ErrTenantLimit`) and inserts the scope with `ON CONFLICT DO NOTHING`; if the insert did
  nothing the count is put back. Lock the row (`55P03` becomes `ErrBusy`). Retired: `ErrRetired` with the
  successor's name. If `version` differs from `read`, or the scope was absent and now exists, read it again in this
  transaction. Call `plan`. Write the counters (`INSERT … ON CONFLICT … DO UPDATE SET last = EXCLUDED.last`), the
  deletions in the order of §5.15 (of the `text` entries over the bound, never one in `plan.Used`), the entries (their `id` from `pandokos.uuid_v7()` asked in one statement for
  all; one `SealMany` with each value and its index), people and links; `entries`, `people`, `version + 1`; the
  clear name back and `name_lookup` null if it was erased; `Touch` of `plan.Used`; the audit callback; commit. A
  unique violation runs the whole function once more; a second one is `ErrBusy` and the warn line.
- **Opening** compares the bound token (§5.3); a mismatch is `ErrIntegrity`. Opened values live in the `State` of
  the request and are cleared when it ends.
- **Erasing a scope whole**: with no counter row and not retired, the scope row is deleted and `settings.scopes`
  lowered (no counter is ever inserted at zero, so there is none to delete). Otherwise `name` null, `name_lookup`
  set, `erased_at` now, `entries` and `people` zero: the fingerprints of all the names erased by the transaction
  come from one `SealMany` of values with an `Index` alone, in that transaction, and its `KeyVersion` is written to
  `settings.name_key_version`; a data key it created is audited with `admin.RecordDataKey`.
- `Invalidate(payload string)` and `Flush()` pass to the unsealer; `cmd/pandokos/serve_gateway.go` calls them from
  its listener when the process has both roles, as it does for the broker (`:97-107`).

**Done when** T-1930 to T-1938, T-1965 to T-1967 and T-1970 to T-1975 pass (those that need a handler, with C7).

### C7. The API document and the handlers

The document: the tag, the twelve operations of §5.11 with their schemas (every object `additionalProperties:
false`; request bodies marked `x-pandokos-values`; `maxItems` and `maxLength` from §5.12; responses 200, 400, 401,
403, 404, 409, 413, 422, 500, 503, 504 as each needs), then `make generate`. The count in
`test/repo/api_test.go:658` becomes 305. `listScopes` has the query parameters `limit` and `cursor` and no other.

Schemas to write (members as §5.11; all names in snake case; none called `token`, `hash`, `secret` or `reason`):
`ProtectRequest`, `ProtectText`, `ProtectResponse`, `ValueCount`, `SimilarWord {given, taken_for}` (two tokens as
text), `RestoreRequest`, `RestoreResponse`, `CheckRequest`, `CheckResponse`, `RegisterRequest`, `DeclaredPerson`,
`DeclaredName`, `LabelledValue`, `RegisterResponse`, `RegisteredPerson`, `RemoveRequest`, `RemoveResponse`,
`EraseRequest`, `ErasedValue`, `EraseResponse`, `ErasedScope {scope, entries, people}`, `RetireRequest`,
`ScopeConfigure`, `ScopeRef`, `PseudonymizationScope`, `PseudonymizationScopeList`, `PseudonymizationSettings`,
`PseudonymizationSettingsUpdate`.

`psadmin`: one file an operation group, over the kit (`admin.Kit`), as `cbadmin`. Each handler starts with the gate
of §5.15 (`mapError` to `upgrade_pending`) and the limits. Then:

- **protect**: `Read`; retired is `scope_retired`; `Decode` the texts; `Recognize`; `Find`; `State.Protect`. With an
  empty plan: `Touch` in a transaction of its own, and on `ErrChanged` start again from `Read` (three times, then
  `scope_busy`). **The recognizer is called once for a request**: its answer is kept through every repeat. Otherwise `Write`, whose `plan` callback runs `Find` and `State.Protect` again on the state under
  the lock. Then `Rewrite` each view.
- **register, remove, configure**: `Read`, retired is `scope_retired`, then `Write` (remove and configure on an
  absent scope: `not_found` and creation, as §5.11).
- **restore**: `Decode` without `strict`, `scope.Refs`; one transaction: `ByNumber` with the sealed values, `Touch`
  (on `ErrChanged` the transaction is given up and started again), the audit rows of §5.14; commit; `Open`;
  `scope.Restore`; `Rewrite`. With `strict` and anything not restored: one audit row with the outcome `failure`,
  then `409`. A name with no scope: no audit row in either case.
- **check**: `ByNumber` without the sealed values; no touch, no audit.
- **erase**: `Group` of the named scope, with the settings row when the selector is `all`; in it: the states of its scopes read under the locks; the keys
  of the selector (`State.Keys` in the named scope for `tokens`, in each scope for `people`); `State.Erase` in each
  scope; the writes; one audit row a scope that lost something; with `all` under the name that is not retired, each
  scope erased whole and `retired_into` cleared.
- **retire**: `Group` of both names; in it: either retired is `scope_retired`; the scope and those retired into
  it get `retired_into`; if `into` has no clear name (it was erased whole) the name of the request is written back
  and `name_lookup` cleared; `version` raised on all; one audit row.
- `mapError` turns `scope.Error`, the errors of `psstore`, the recognizer's outcomes and those of `jsontext` into
  `adminapi.RequestError` with the codes of §5.12 and field errors that name members and positions (`texts[3]`,
  `people[0].names[1]`), never a content. Only `ErrRetired` sets `Successor`.

If A0b was not confirmed, restore writes its rows to `pseudonymization_restoration` instead of the audit log.

**Done when** T-1919, T-1939 to T-1954, T-1968, T-1969 and T-R178 pass.

### C8. Lifecycle and retention

- `lifecycle.go`: `Erase` in the order of §5.15 (`person_entry`; entries with `alias_of`; entries; `person`;
  `counter`; scopes with `retired_into`; scopes; settings), each statement limited to the `batch` argument,
  returning what is left. `Move` with the six tables as `ClassRecord`, COPY statements with explicit columns as
  `movedTables` of the broker, orders 71 to 76, `Columns` and `CheckSecrets` for `pseudonymization_entry`.
- `test/isolation/erasure_test.go` (`moduleErased`), `test/isolation/spec.go`, the move inventory,
  `deploy/postgres/recover-lost-kek.sql`, `test/dbtest/lifecycle.go`.
- `retention.go`: the shape of `callRetention`. For each tenant with the setting, the scopes that have an entry
  older than the cut (the index of C2); for each, one transaction with a `lock_timeout` of 2 s (a busy scope waits
  for the next pass): lock the scope; `SELECT id … WHERE last_used_on < $cut ORDER BY id LIMIT 1000 FOR UPDATE`
  (the order of `Touch`);
  for every declared name (`person_id`, `form` 1 and up) that holds one of them, delete the rows of those entries
  and move its other rows to `form` 0 at the next free positions; with `form` 0 delete only the rows of those
  entries (one function of `psstore`, the same that an erasure by value uses); delete the entries whose `alias_of` is one of them; `DELETE … WHERE id = ANY($ids) AND last_used_on < $cut`; lower `entries`
  by the rows deleted and raise `version`. M98 and the two lines. No audit row (§5.14).
- `module.go`: `Tables`, `Lifecycle`, the worker job, the gate.

**Done when** T-1955 to T-1959, T-1963 pass, and T-979 and T-1593 pass with the new tables.

### C9. Commands and telemetry

- `internal/cli/pseudonymization.go`: the commands of §5.11 over the generated client; `--file` or standard input
  for texts and people (a JSON document of the request body without the tenant); output as the other commands. A
  `scope_retired` prints the successor on standard output with the problem, as the body has it.
- `internal/telemetry/pseudonymization.go`: M93 to M98 with their closed attribute values; the catalogue count
  becomes 98; `docs/reference/metrics.md` and `logs.md`.

**Done when** T-1960, T-1961 (reported), T-1964 pass.

## Part D — CI, upgrade

- `make fuzz` and `TestFuzzRunsInCI` gain `FuzzScan` and `FuzzDocument`.
- The upgrade test from the previous release (`test/upgrade`) runs with a custom role named
  `pseudonymization-user` and with a vault created after `upgrade complete` (T-1929).
- The database tests of `test/pseudonymization` are in the job that runs the others; T-1961 and T-1962 report only.
- No change to the image, the recognizer or the release workflows.

## Part E — Documents

- **ADR 0103**, `docs/adr/0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md`, status
  `proposed`, in the index; it records S-4, S-5, S-6 and S-12 as built, D-1 to D-23 in short, the decisions of §8.1, the
  amendments of K-12 and P-9 the epic names, and the honest statement on erasure of §6. Links from ADR 0033, 0088
  and 0102.
- **The proposal**, one line each (already added with this design; check they still say what was built): in S-4,
  what a retired name does in the direct API; in S-6, a finding that contains a known value; in S-12, that an
  unknown member is refused with the path of its object.
- **`docs/operations/`**, where the recovery from a lost key is described: the scopes erased whole are deleted with
  their counters, and a text that still holds old tokens of such a name must not be restored under it (§6).
- **The guide** `docs/operations/pseudonymization.md` (new, or the section 16.1 started): what a scope is and what
  must not be put in its name; the twelve operations with an invented example each; `normalized` and `exact`;
  declared people; similar words and their risk in plain words; **a text is restored under the scope whose tokens
  it holds**; retired scopes, the code `scope_retired` and how to carry a kept history to the successor; erasure
  over a group and what its identifiers must mean; every limit and code of §5.12; what erasure does and does not
  do, backups and the cache of keys included; the settings of the log of PostgreSQL (§6); that pseudonymized data
  is still personal data; the recognizer's absence and `detect: known`.
- `docs/reference/`: permissions (generated), metrics, logs, the audit actions, the API reference (generated, with
  the keyword and the member `successor`).
- `docs/architecture/`: `ownership.yaml`, `data-model.md` (six tables), the security model (the admin role opens
  the vault). `docs/operations/database.md` (sizes of §5.2, the retention job).
- `experiments/pseudonymization/README.md`: X-6 and the script of the traces.
- `planning/`: the epic's status line of 16.2, the roadmap if it lists sprints; §13 of sprint.md.

## Part F — Verification (an agent that wrote none of the parts)

1. Every test ID of §9 exists once and names its ID in its comment; none is skipped but those A0a allowed.
2. The checklist of `CONTRIBUTING.md`, "Modules".
3. Search the diff for a value printed anywhere: `%q`, `%v` and `%s` of request members in `scope`, `detect`,
   `psstore`, `psadmin`; `slog` calls with other fields than those of §5.13; a rule switch in `scope`.
4. `EXPLAIN` of the read of a scope, of the statement of restore and of the retention query on a tenant with 3
   million entries made by `generate_series` (sealed bytes random): index scans, no sequential scan; the figures to
   §13.
5. On the database, as the role of each process: the head of migrations, the grants (`\dp`), the policies, an
   `UPDATE` that lowers a counter refused, a `SELECT sealed` refused to the worker, no `ON DELETE CASCADE` in
   `pg_constraint` for the six tables.
6. With statement logging and `log_parameter_max_length_on_error` at their defaults, run the suite of the API and
   search the log of PostgreSQL for the canaries: no value; the scope name and the identifier only as §6 says.
7. The two measurements of A0 are in §13 with what followed; the budget of §7 is in §13.
8. `make generate-check secrets`; `go test ./test/repo/ ./test/ownership/`; the full suite is CI's.
