# Sprint 16.2 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. This plan adds the contracts (signatures, SQL, API content)
  and the order of work; where the two disagree, sprint.md wins and the disagreement is reported.
- Branch: created from `main` by the orchestrator, after the epic's first sprint is on `main`. Before anything else
  the first part checks that the identifiers of the design are still free there (tests from T-1904 and T-R178,
  M93 to M98, ADR 0103, migrations 0039 and 0040, ranks 1240 to 1260, role order 150, 293 operations) and stops
  with a report if one is taken.
- Parts: A0 (two measurements, results to the maintainer) → A1 (kernel and scaffolding) → B (tests) → C1 to C9
  (implementation) → D (CI, upgrade) → E (documents) → F (verification). Each part is by an agent that reads
  sprint.md, this file and the rules below, and nothing of an earlier conversation.

**What can run in parallel.** A0a and A0b with each other and with A1. After B: C1, C2 and C3 with each other
(the migration, the pure packages `token`, `canon`, `role`, `jsontext`, `names`, and the kernel session touch
disjoint files). C4 (`scope`) needs C3. C5 (`detect`) needs C4. C6 (`psstore`) needs C1, C2 and C4. C7 (the API
document and the handlers) needs C5 and C6. C8 (lifecycle, retention) needs C6 and runs beside C7. C9 (commands,
telemetry) needs C7. E can start beside C7.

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

## Part A0 — Two measurements (before B; each ends with a report to the maintainer)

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
4. **Passed**: at most 0.2%, and the upper end of the interval at most 0.5%. **Failed**: report to the maintainer
   and continue the sprint **without** similar words: `configureScope` refuses `similar_words: true` with `409
   invalid_state`, the settings refuse `default_similar_words: true`, T-1920 and the similar-word rows of T-1914,
   T-1915, T-1950 are marked skipped with the reason, part C4 leaves the rule out, the guide says the option is not
   available. Nobody narrows the rule (a longer word, a list more) without the maintainer.

**Done when** the figures are in the README of the experiments and in §13 of sprint.md, and the maintainer has the
report.

### A0b. The load of auditing each restoration (§5.14)

1. A benchmark in `test/pseudonymization/auditload_test.go` (with the database tests), which needs no code of the
   sprint: each transaction of a tenant reads five rows of an indexed tenant table (`service_account` does) and
   writes one row with `audit.RecordTenant`.
2. Runs: 1, 8 and 32 goroutines on one tenant for 20 s each; then 8 on tenant A while 8 run on tenant B. Record
   transactions a second and the 50th, 95th and 99th percentile of the transaction, and the same without the audit
   row.
3. **Confirmed**: one tenant reaches 100 a second with the 95th percentile at most 25 ms at 8 callers, and tenant
   B's percentile with A loaded is within 20% of B alone. **Not confirmed**: report to the maintainer with the
   fallback of §5.14 (O-6) and wait for the decision before C7 builds `restoreTexts`; the rest of the sprint goes on.
4. The benchmark stays as T-1962, run by `make bench` only, never asserted in CI.

**Done when** the table is in §13 with the machine it ran on.

## Part A1 — Kernel additions and scaffolding (no behaviour of the vault)

1. `internal/kernel/vault/session.go`: the API of §5.3. `Session` reuses `Sealer.EnsureDataKey`, the read of the
   current data key and `Keyring.UnwrapDataKey` exactly as `Sealer.Seal` does (`sealer.go:153`), builds a `DataKey`
   with `NewDataKey` and clears the raw key. `Fingerprint` returns the 16 bytes (`DataKey.Fingerprint` returns
   their hexadecimal form: share the code). `Session` implements `fmt.Formatter`, `String`, `GoString`,
   `MarshalJSON` and `LogValue` with the marker of `secret`. T-1925.
2. `internal/apigen`: the schema keyword `x-pandokos-values` (boolean, on a request body schema or on any schema it
   references); the generated operation gets `CarriesValues`. `internal/kernel/adminapi/runtime.go`: in the branch
   of `json: unknown field` (`:458`), a body that carries a secret **or values** answers the field `body` with the
   message `has a member that is not part of this body`. Document the keyword in `docs/reference/admin-api.md`,
   "The accepted subset". T-1926.
3. The eight codes of §5.12 in the `ProblemCode` enumeration of the document and in
   `internal/kernel/admin/problem.go`, with these sentences:

   | Code | Status | Title | Detail |
   |---|---|---|---|
   | `scope_busy` | 503 | Scope busy | The scope is being changed by another request. Repeat the request. |
   | `scope_limit_reached` | 409 | Scope limit reached | The scope holds its maximum number of values, people or numbers. |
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
| `scope/property_test.go` | T-1914, T-1915, T-1917 |
| `scope/golden_test.go`, `scope/testdata/golden.jsonl` | T-1916 |
| `scope/scope_test.go` | T-1918 to T-1922 |
| `detect/detect_test.go` | T-1923, T-1924 |
| `test/pseudonymization/schema_db_test.go` | T-1928, T-1929 |
| `test/pseudonymization/store_db_test.go` | T-1930 to T-1932, T-1938 |
| `test/pseudonymization/concurrency_db_test.go` | T-1933 to T-1937 |
| `test/pseudonymization/api_db_test.go` | T-1939 to T-1950, T-1953, T-1954 |
| `test/pseudonymization/canary_db_test.go` | T-1951, T-1952 |
| `test/pseudonymization/lifecycle_db_test.go` | T-1955 to T-1958 |
| `test/isolation` (spec, fixtures), `test/dbtest/lifecycle.go` | T-1959; the populated tenant has a scope with entries, a person and a retired scope |
| `internal/telemetry/pseudonymization_reference_test.go` | T-1960 |
| `test/pseudonymization/budget_db_test.go` | T-1961 |
| `internal/modules/pseudonymization/module_test.go` | T-1963 |
| `internal/cli/pseudonymization_test.go` | T-1964 |
| `test/repo/pseudonymization_test.go` | T-R178 to T-R182 |

Notes for the tests:

- **The property tests** (T-1914, T-1915, T-1917, T-1919) use `math/rand/v2` with fixed seeds and print the seed and
  the index of the history on failure, never a text. The generator of histories is the one of `vault_model.py`
  ported: a small population of invented people, some sharing a word, some words ordinary, some one slip apart;
  calls drawn among protect, register, remove, erase, a typed token, a text already protected.
- **The golden file** (T-1916) is written by `experiments/pseudonymization/vault_golden.py`, a new script that runs
  `vault_model.py` on 300 seeded histories and writes one JSON line a call: the call and the tokens of its answer.
  The Go test replays the calls on `scope` and compares. The script and its command are in the README; the file is
  regenerated only on purpose, and the test says so in its failure message. Where the product goes beyond the model
  (kinds other than names, JSON, retired scopes) the golden does not go.
- **Seams**, all unexported and set through an `export_test.go`: a hook between the two phases of protect (T-1935),
  a switch that skips the lock (T-1932), the clock (T-1938, T-1957), the recognizer (the fake of 16.1).
- **The canary** searches the tables with a query built from `information_schema.columns`: every column of every
  table of the schema, cast to text, and `encode(col, 'escape')` for `bytea`. It must fail first on a deliberate
  leak (a debug line added and removed in the test's own setup proves the search works).

**Done when** every test compiles, fails for the right reason, and the commit holds tests only.

## Part C — Implementation

### C1. `vault.Session` in use; `names.Holders`; permissions and the role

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
`migrations.sum`, `migrations.go` (as the broker's). The probe of `test/probe` moves to `0041_probe.sql`.

```sql
CREATE TABLE pandokos.pseudonymization_settings (
    tenant_id             uuid        NOT NULL,
    default_restore       text        NOT NULL DEFAULT 'normalized',
    default_similar_words boolean     NOT NULL DEFAULT false,
    unused_retention_days integer,
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pseudonymization_settings_pkey PRIMARY KEY (tenant_id),
    CONSTRAINT pseudonymization_settings_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_settings_restore_valid CHECK (default_restore IN ('normalized', 'exact')),
    CONSTRAINT pseudonymization_settings_similar_normalized CHECK (default_restore <> 'exact' OR NOT default_similar_words),
    CONSTRAINT pseudonymization_settings_retention_range CHECK (unused_retention_days BETWEEN 1 AND 3650)
);

CREATE TABLE pandokos.pseudonymization_scope (
    tenant_id     uuid        NOT NULL,
    id            uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name          text        NOT NULL,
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
    CONSTRAINT pseudonymization_scope_name_format CHECK (name ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$'),
    CONSTRAINT pseudonymization_scope_restore_valid CHECK (restore IN ('normalized', 'exact')),
    CONSTRAINT pseudonymization_scope_similar_normalized CHECK (restore <> 'exact' OR NOT similar_words),
    CONSTRAINT pseudonymization_scope_retired_fkey FOREIGN KEY (tenant_id, retired_into)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT pseudonymization_scope_retired_other CHECK (retired_into IS NULL OR retired_into <> id),
    CONSTRAINT pseudonymization_scope_counts CHECK (entries BETWEEN 0 AND 10000 AND people BETWEEN 0 AND 1000)
);

CREATE TABLE pandokos.pseudonymization_counter (
    tenant_id uuid    NOT NULL,
    scope_id  uuid    NOT NULL,
    series    text    NOT NULL,
    last      integer NOT NULL,
    CONSTRAINT pseudonymization_counter_pkey PRIMARY KEY (tenant_id, scope_id, series),
    CONSTRAINT pseudonymization_counter_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_counter_scope_fkey FOREIGN KEY (tenant_id, scope_id)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT pseudonymization_counter_series_format CHECK (series ~ '^([a-z_]{2,16}|other:[A-Z]{2,16})$'),
    CONSTRAINT pseudonymization_counter_last_range CHECK (last BETWEEN 0 AND 999999)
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
    alias_of     uuid,
    lookup       bytea       NOT NULL,
    key_version  integer     NOT NULL,
    sealed       bytea       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_on date        NOT NULL DEFAULT CURRENT_DATE,
    CONSTRAINT pseudonymization_entry_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT pseudonymization_entry_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_entry_scope_fkey FOREIGN KEY (tenant_id, scope_id)
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id) ON DELETE CASCADE,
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
    CONSTRAINT pseudonymization_entry_as_number CHECK (NOT as_number OR kind NOT IN ('name', 'text')),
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
        REFERENCES pandokos.pseudonymization_scope (tenant_id, id) ON DELETE CASCADE,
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
        REFERENCES pandokos.pseudonymization_person (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT pseudonymization_person_entry_entry_fkey FOREIGN KEY (tenant_id, entry_id)
        REFERENCES pandokos.pseudonymization_entry (tenant_id, id),
    CONSTRAINT pseudonymization_person_entry_form_range CHECK (form BETWEEN 0 AND 16),
    CONSTRAINT pseudonymization_person_entry_position_range CHECK (position BETWEEN 0 AND 127)
);
CREATE INDEX pseudonymization_person_entry_entry ON pandokos.pseudonymization_person_entry (tenant_id, entry_id);
```

Then, as 0028 does for each table: the `row_guard` trigger where 0028 has one, the `tenant_open` statement trigger,
`ENABLE` and `FORCE ROW LEVEL SECURITY`, the policy `tenant_isolation`, and the grants of §5.2 by column. And:

- `pandokos.pseudonymization_counter_monotonic()`, a `BEFORE UPDATE` row trigger on the counter: `RAISE EXCEPTION`
  with a fixed message and `ERRCODE = 'check_violation'` when `NEW.last < OLD.last`; `SECURITY INVOKER`, `SET
  search_path = pg_catalog`, as the functions the lint of the isolation harness accepts.
- A `BEFORE UPDATE` row trigger on the scope that refuses a change of `name`, `restore` (always) and of `id`.
- **Two points the SQL above leaves to check on the database, and to report**: (a) deleting a scope cascades to
  entries and to people in an order PostgreSQL chooses, while `person_entry` references the entry without cascade
  and `alias_of` references an entry: make both `DEFERRABLE INITIALLY DEFERRED`, or delete in the eraser in the
  order person_entry, entry (aliases first), person, counter, scope; take the explicit order if deferring does not
  pass T-1955, and keep the foreign keys strict in either case; (b) the retired scope's cascade on the successor
  (`ON DELETE CASCADE` on `retired_into`) is only for the deletion of the tenant: no operation deletes a scope row.

**Done when** T-1928 passes, `make migrations-sum` is clean, the schema test of rolling migrations passes.

### C3. `token`, `canon`, `role`, `jsontext`

```go
// token
type Word struct{ Label string; Number int }
type Token struct{ Person int; Words []Word }             // Person 0: a plain token of one word
type Span struct{ Start, End int; Token Token; Near bool } // byte offsets; Near: shaped like a token and not one
func Scan(text string) []Span                             // tokens and near misses, in order, not overlapping
func ScanBare(text string) []Span                         // LABEL_n without brackets, for check
func (t Token) String() string
const MaxWords, MaxDigits, MaxLen = 8, 6, 120

// canon
type Kind string                                          // the ten of §5.2
type Mode uint8                                           // Normalized, Exact
func Key(k Kind, m Mode, written string) string           // the key of identity
func Shown(k Kind, m Mode, written string) string         // the text to restore, fixed when the entry is created
func Fold(word string) string                             // case and accents removed: the search of known names
func Words(name string) []string                          // particles and apostrophes joined to their word

// role
type Role uint8                                           // Given, Family
func Decide(words []string, i int, afterTitle bool, l *names.Lists) Role

// jsontext
type View struct{ … }                                     // the decoded text and, for each byte, its source range
func Decode(text string) View
func (v View) Replace(spans []Replacement) string         // in the source characters
func IsDocument(text string) bool
func RewriteStrings(doc string, f func(s string, key bool) (string, bool)) (string, error) // keeps everything else byte for byte
```

`RewriteStrings` walks the document with `encoding/json`'s `Decoder.Token` only to validate; it rewrites by
positions (`InputOffset`), so spacing, the order of keys and numbers stay byte for byte. It checks the result
(`json.Valid`, distinct keys). NFC needs `golang.org/x/text/unicode/norm`: the module is in `go.mod` as an indirect
dependency (line 39) and becomes a direct one (O-17); no other dependency is added.

**Done when** T-1904 to T-1913 pass; the two fuzz targets run 30 s clean and are in `make fuzz`.

### C4. `scope`

```go
type State struct{ … }                 // entries, people, counters, options; built by psstore or by a test
type Options struct{ Restore canon.Mode; SimilarWords bool; Rules Rules }
type Rules struct{ … }                 // the eight switches, all on; a test turns one off

type Found struct{ Start, End int; Kind canon.Kind; Label string; Written string; AsNumber bool; NameRun int }
type Plan struct {                     // what a call would change; empty when nothing is new
    Entries  []NewEntry                // kind, label, number, role, alias target, key, shown
    People   []NewPerson
    Links    []Link
    Cleared  []int                     // entries whose alias ends
    Counters map[string]int
    Deleted  Deleted                   // by erase
}
func (s *State) Protect(texts []Text, found [][]Found) (out []string, p Plan, rep ProtectReport, err error)
func (s *State) Restore(texts []string, doc []bool) (out []string, rep RestoreReport)
func (s *State) Check(texts []string) RestoreReport
func (s *State) Register(people []Person) (Plan, RegisterReport, error)
func (s *State) Remove(ids []string) (Plan, int)
func (s *State) Erase(sel Selector) (Plan, EraseReport, error)
func (s *State) Apply(p Plan)          // the same change psstore writes; the property tests use it
func Retire(old, into *State) (Plan, error)
```

`Protect` is a function of its arguments and the state: no clock, no randomness, no I/O. The order of new numbers is
the order of first appearance in the texts, then in the people. `Plan` is what `psstore` writes, so the store adds no
rule. The errors are `*scope.Error{Code, Text int, Field string}`.

**Done when** T-1914 to T-1922 pass, each rule switched off fails T-1915 as the table of the test says.

### C5. `detect`

`detect.Pipeline{Recognizer *recognizer.Client; Lists *names.Lists}` with
`Find(ctx, mode, texts []jsontext.View, known scope.Known) ([][]scope.Found, error)`: token-shaped parts, known
values, the two empty slots (a `Stage` interface with no implementation, used by 16.3), the recognizer and
`rules.Find`, overlaps. The recognizer is called once for all the views; its errors are mapped by
`recognizer.Outcome` to the four codes of §5.6. The threshold of the second sign is the constant 0.15 with a comment
on where it was measured (X-5).

**Done when** T-1923, T-1924 pass.

### C6. `psstore`

Queries in `queries/sql/{scope,entry,person,settings,lifecycle}.sql`. Every parameter of type text is one of: a
scope name, an external id, a kind, a label, a role, a series, a restore mode (T-R179 holds the list).

```go
type Store struct{ … }                                    // db, sealer
func (s *Store) Load(ctx, tx, sess *vault.Session, name string, create *Defaults) (*scope.State, Meta, error)
func (s *Store) Write(ctx, t tenant.ID, sess *vault.Session, meta Meta, plan func(*scope.State) (scope.Plan, error),
    audit func(tx store.Tx, p scope.Plan) error) (scope.Plan, error)
func (s *Store) Touch(ctx, t tenant.ID, entries []uuid)   // last_used_on, outside the lock
```

`Write` is the second phase of §5.10: `SET LOCAL lock_timeout = '2s'`; lock the scope (`55P03` becomes
`ErrBusy`); if `version` differs from `meta`, `Load` again in this transaction; call `plan` on the current state;
write counters (`INSERT … ON CONFLICT … DO UPDATE SET last = EXCLUDED.last`), entries (the `id` from
`pandokos.uuid_v7()` asked in one statement for all, each value sealed by the session with that `id`), people and
links; `entries`, `people`, `version + 1`; the audit callback; commit. A unique violation runs the whole function
once more. `Load` opens every entry and compares the bound token (§5.3); a mismatch is `ErrIntegrity`. Opened
values live in the `State` of the request and are cleared when it ends.

**Done when** T-1930 to T-1938 pass.

### C7. The API document and the handlers

The document: the tag, the twelve operations of §5.11 with their schemas (every object `additionalProperties:
false`; request bodies marked `x-pandokos-values`; `maxItems` and `maxLength` from §5.12; responses 200, 400, 401,
403, 404, 409, 413, 422, 500, 503, 504 as each needs), then `make generate`. The count in
`test/repo/api_test.go:658` becomes 305.

Schemas to write (members as §5.11; all names in snake case; none called `token`, `hash` or `secret`):
`ProtectRequest`, `ProtectText`, `ProtectResponse`, `ValueCount`, `SimilarWord {given, taken_for}` (two tokens as
text), `RestoreRequest`, `RestoreResponse`, `CheckRequest`, `CheckResponse`, `RegisterRequest`, `DeclaredPerson`,
`DeclaredName`, `LabelledValue`, `RegisterResponse`, `RegisteredPerson`, `RemoveRequest`, `RemoveResponse`,
`EraseRequest`, `ErasedValue`, `EraseResponse`, `RetireRequest`, `ScopeConfigure`, `ScopeRef`,
`PseudonymizationScope`, `PseudonymizationScopeList`, `PseudonymizationSettings`, `PseudonymizationSettingsUpdate`.

`psadmin`: one file an operation group, over the kit (`admin.Kit`), as `cbadmin`. Each handler: the gate of §5.15
(`mapError` to `upgrade_pending`), the limits, one `vault.Session`, phase one, the pipeline, phase two, the answer.
`mapError` turns `scope.Error`, `psstore.ErrBusy`, `ErrLimit`, the recognizer's outcomes and `jsontext` errors
into `adminapi.RequestError` with the codes of §5.12 and field errors that name members and positions
(`texts[3]`, `people[0].names[1]`), never a content. `restoreTexts` follows §5.14: read, audit, commit, then open.
If A0b was not confirmed, the maintainer's decision replaces that paragraph before this step starts.

**Done when** T-1939 to T-1954 and T-R178 pass.

### C8. Lifecycle and retention

- `lifecycle.go`: `Erase` (the order of C2, in batches of the `batch` argument, returning what is left); `Move`
  with the six tables as `ClassRecord`, COPY statements with explicit columns as `movedTables` of the broker,
  orders after the broker's last (70 to 75), `Columns` and `CheckSecrets` for `pseudonymization_entry`.
- `test/isolation/erasure_test.go` (`moduleErased`), `test/isolation/spec.go`, the move inventory,
  `deploy/postgres/recover-lost-kek.sql`, `test/dbtest/lifecycle.go`.
- `retention.go`: the shape of `callRetention`; for each tenant with the setting, the scopes that have an entry
  older than the cut-off (the index of C2), each under its lock with a `lock_timeout` of 2 s (a busy scope waits for
  the next pass), 1,000 entries a transaction, `version` raised; M98 and the two lines.
- `module.go`: `Tables`, `Lifecycle`, the worker job, the gate.

**Done when** T-1955 to T-1959, T-1963 pass, and T-979 and T-1593 pass with the new tables.

### C9. Commands and telemetry

- `internal/cli/pseudonymization.go`: the commands of §5.11 over the generated client; `--file` or standard input
  for texts and people (a JSON document of the request body without the tenant); output as the other commands.
- `internal/telemetry/pseudonymization.go`: M93 to M98 with their closed attribute values; the catalogue count
  becomes 98; `docs/reference/metrics.md` and `logs.md`.

**Done when** T-1960, T-1961 (reported), T-1964 pass.

## Part D — CI, upgrade

- `make fuzz` and `TestFuzzRunsInCI` gain `FuzzParse` and `FuzzDocument`.
- The upgrade test from the previous release (`test/upgrade`) runs with a custom role named
  `pseudonymization-user` and with a vault created after `upgrade complete` (T-1929).
- The database tests of `test/pseudonymization` are in the job that runs the others; T-1961 and T-1962 report only.
- No change to the image, the recognizer or the release workflows.

## Part E — Documents

- **ADR 0103**, `docs/adr/0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md`, status
  `proposed`, in the index; it records S-4, S-5 and S-12 as built, D-1 to D-17 in short, the amendments of K-12 and
  P-9 the epic names, the open points as the maintainer closed them, and the honest statement on erasure of §6.
  Links from ADR 0033, 0088 and 0102.
- **The guide** `docs/operations/pseudonymization.md` (new, or the section 16.1 started): what a scope is and what
  must not be put in its name; the twelve operations with an invented example each; `normalized` and `exact`;
  declared people; similar words and their risk in plain words; retired scopes and the limit of O-4; every limit
  and code of §5.12; what erasure does and does not do; that pseudonymized data is still personal data; the
  recognizer's absence and `detect: known`.
- `docs/reference/`: permissions (generated), metrics, logs, the audit actions, the API reference (generated).
- `docs/architecture/`: `ownership.yaml`, `data-model.md` (six tables), the security model (the admin role opens
  the vault). `docs/operations/database.md` (sizes of §5.2, the retention job).
- `experiments/pseudonymization/README.md`: X-6 and the golden script.
- `planning/`: the epic's status line of 16.2, the roadmap if it lists sprints; §13 of sprint.md.

## Part F — Verification (an agent that wrote none of the parts)

1. Every test ID of §9 exists once and names its ID in its comment; none is skipped but those A0a allowed.
2. The checklist of `CONTRIBUTING.md`, "Modules".
3. Search the diff for a value printed anywhere: `%q`, `%v` and `%s` of request members in `scope`, `detect`,
   `psstore`, `psadmin`; `slog` calls with other fields than those of §5.13.
4. `EXPLAIN` of the read of a scope and of the retention query on a tenant with 3 million entries made by
   `generate_series` (sealed bytes random): index scans, no sequential scan; the figures to §13.
5. On the database: the head of migrations, the grants (`\dp`), the policies, an `UPDATE` that lowers a counter
   refused, as the role of each process.
6. The two measurements of A0 are in §13 with their decisions; the budget of §7 is in §13.
7. `make generate-check secrets`; `go test ./test/repo/ ./test/ownership/`; the full suite is CI's.
