# Sprint 16.3 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it; "16.2 §n" to the design of sprint 16.2. This plan adds the
  contracts (signatures, SQL, API content) and the order of work; where the two disagree, sprint.md wins and the
  disagreement is reported.
- **Not to be started before the maintainer has answered the open points of §13.** The plan is written for the
  recommendations. An answer that differs changes: O-1, the baseline of C5; O-2, one branch of C7; O-3, C1, C6 and
  the canaries; O-4, a kind and a migration of the vault; O-7, one condition of C5; O-8, a table of C2; O-9, one
  function of C5.
- Branch: created by the orchestrator from the branch that holds sprint 16.2 closed. Before anything else part A1
  checks that the identifiers of the design are still free there (tests from T-1976 and T-R183, M99, ADR 0104,
  migration 0041, ranks 1270 to 1290, 305 operations, move orders 77 and 78, declarative order and step 120) and
  that the lines of §4 are where the design says, and stops with a report if one is taken or a point moved.
- Parts: A0 (the corpus and its criterion; two small trials) → A1 (scaffolding) → B (tests) → C1 to C9
  (implementation) → D (CI, upgrade) → E (documents) → F (verification). Each part is by one agent that reads
  sprint.md, this file and the rules below, and nothing of an earlier conversation.

**What can run in parallel.** A0 with A1. After B: C1, C2, C3 and C4 with each other (the migration, `pattern`,
`policy` with the permissions, and the labels touch disjoint files). C5 (`detect`) needs C2 and C3 and runs beside
C6 (`psstore`), which needs C1 and C3. C7 (the API document and the handlers) needs C5 and C6. C8 (lifecycle) needs
C6 and runs beside C7. C9 (the declarative member, commands, telemetry) needs C7. E can start beside C7.

**The parts and their size.** Lines are of Go, SQL, YAML and Python written by hand, tests apart; an estimate to
split the work, not a budget.

| Part | What | Size | Needs | Beside |
|---|---|---|---|---|
| A0 | The corpus of §10 and its README; the trial of the dates of birth; nothing of the product | small: 250 lines of Python, four data files | | A1 |
| A1 | Four codes; empty packages; the guards; the check of §4 | small: 120 lines | | A0 |
| B | Every test of §14, failing | large: 3,000 lines of tests; two agents can split it, pure packages and database | A0, A1 | |
| C1 | Migration 0041, grants, the isolation fixtures, the probe | small: 130 lines of SQL | B | C2, C3, C4 |
| C2 | `pattern`; then the measurement | medium: 600 lines, two data tables | B | C1, C3, C4 |
| C3 | `policy`; the three permissions | medium: 650 lines | B | C1, C2, C4 |
| C4 | The language of the labels in `token` and `scope` | small: 60 lines | B | C1, C2, C3 |
| C5 | `detect`: the stages | medium: 450 lines | C2, C3 | C6 |
| C6 | `psstore`: policies, bindings, the content | medium: 500 lines, 14 statements | C1, C3 | C5 |
| C7 | The API document and `psadmin` | large: 450 lines of YAML, 600 of handlers | C5, C6 | C8, E |
| C8 | Lifecycle, move, the recovery script | small: 150 lines | C6 | C7 |
| C9 | `psdeclare`, commands, telemetry | medium: 550 lines | C7 | D |
| D | CI, fuzz, upgrade | small | C8 | C9 |
| E | ADR 0104, the guide, the references | medium: documents only | C7 for the references | C7 to C9 |
| F | Verification | medium: reads and runs, writes nothing but §18 | all | |

## Rules for the implementer

The nine rules of the plan of 16.2 hold as they are written there (commits signed off with the repository's
identity and no other trailer, naming no tool; tests first; a gap is a question; nothing real; no line that the
secret scan reports; a generic product in simple English with no label of the design in code; errors that never
hold a text; what to run before closing a part; the checklist of `CONTRIBUTING.md`). Three are added:

10. **The measure part of the corpus is not read.** Whoever writes `pattern` (C2) opens
    `structured-tuning.jsonl` and never `structured-measure.jsonl`, its copy in `detect/testdata`, or the output of
    T-1979 beyond the table of coverage and the positions of the misses. A miss is corrected by a writing added to
    the tuning part and found there. A0, which writes the generator, does not write `pattern`.
11. **An error never holds an expression, a term or an allow value**, nor the message of `regexp`, which quotes the
    expression. T-1980 and T-2004 look for it.
12. **With no policy the direct API is 16.2's.** No test of 16.2 is edited to pass, but for the six of
    "Changed tests of earlier sprints" in §14.

## Environment

As the plan of 16.2. No recognizer container: the fake of `recognizertest`. Python 3 with the standard library for
the corpus.

## Part A0 — The corpus and its criterion (before B; nothing of the product)

1. `experiments/pseudonymization/structured_corpus.py`: writes the four files of §10 into `corpus/`, each line
   `{"id", "text", "writing", "entities": [{"start", "end", "label"}]}` with positions in characters, as the files
   that exist. One function for each kind, reusing `tax_code`, `iban` and `phone` of `generate.py:26-51`. New:
   `email`, on the reserved domains `example.com`, `example.org` and `example.net` only; `card`, a Luhn digit
   computed on a prefix that the README names as published for tests, lengths 13 to 19; `vat`, seven digits below
   `0001000`, an office code of §6.7 and the check digit. The seeds, the shares and the two sets of sentences and
   key names are those of §10; the second set is written in the same commit as the first and used only by the
   measure part. The negative texts and the mistyped values as §10 says.
2. `README.md` of the experiments: a section "Structured kinds" with §10 word for word in what concerns the
   criterion, the source of every invented shape, the command, and the SHA-256 of the four files.
3. Copy the measure part, compressed, to `internal/modules/pseudonymization/detect/testdata/
   structured-measure.jsonl.gz`, with the negative and the mistyped parts beside it. No Go file reads
   `experiments/` (T-R176).
4. **The trial of the dates of birth** (O-4), reported and nothing more: a script `birthdates.py` generates 1,000
   invented sentences with a date of birth, half announced by the words of §6.8 and half not ("sono del …", "ho
   compiuto … anni il …"), and 1,000 with another date; it applies the expression of §6.8 and prints, with their
   Wilson intervals, the share of announced dates found, of all dates of birth found, and of other dates taken. The
   expression and the figures go to the README and, in part E, to the guide.
5. Commit. **This commit is the baseline of the measurement**: part F checks that it comes before the first commit
   of `pattern` that is not a test.

**Done when** the files, their digests and the criterion are committed, and the report has the three figures of
step 4.

## Part A1 — Scaffolding (no behaviour)

1. Check §4 on the branch: every `file:line` of the two tables, and the free identifiers. Report what moved.
2. The four codes in the `ProblemCode` enumeration and in `internal/kernel/admin/problem.go`:

   | Code | Status | Title | Detail |
   |---|---|---|---|
   | `weakening_refused` | 403 | Weakening refused | The change lowers a protection and needs the permission to weaken. Nothing was changed. |
   | `policy_in_use` | 409 | Policy in use | Service accounts are bound to the policy. Bind them to another or clear their bindings first. |
   | `policy_limit_reached` | 409 | Policy limit reached | The tenant holds its maximum number of policies. |
   | `policy_unusable` | 409 | Policy unusable | The policy of this account cannot be applied. Nothing was protected. Write the policy again. |

3. Empty packages with their `doc.go`: `pattern`, `policy`, `psdeclare`. `docs/architecture/ownership.yaml`;
   `.golangci.yml`: `pattern` and `policy` join the pure packages (`:318-322`: no `store`, `vault`, `net/http`,
   `log/slog`); `psdeclare` imports no package of the module but `policy`.

**Done when** `go build ./...` and `go test ./test/repo/ ./test/ownership/` pass and the report of step 1 is
written.

## Part B — Tests (written first, failing, committed alone)

| File | Tests |
|---|---|
| `pattern/pattern_test.go`, `pattern/fuzz_test.go` | T-1976 to T-1978 |
| `detect/measure_test.go` | T-1979 |
| `policy/policy_test.go`, `policy/weaker_test.go`, `policy/fuzz_test.go` | T-1980 to T-1983, T-1991 |
| `detect/stages_test.go` | T-1984 to T-1989 |
| `token/token_test.go`, `scope/labels_test.go` | T-1990 |
| `test/pseudonymization/policy_schema_db_test.go` | T-1992, T-1993 |
| `test/pseudonymization/policy_api_db_test.go` | T-1994 to T-1998, T-2000 to T-2003 |
| `test/pseudonymization/policy_store_db_test.go` | T-1999, T-2012 |
| `test/pseudonymization/canary_db_test.go` (extended) | T-2004 |
| `test/pseudonymization/lifecycle_db_test.go` (extended) | T-2005, T-2006 |
| `test/isolation` (spec, fixtures), `test/dbtest/lifecycle.go` | T-2007; the populated tenant has a default policy with content, a second policy, a bound and an exempt account |
| `internal/modules/pseudonymization/psdeclare/sections_test.go`, `apply_db_test.go` | T-2008 |
| `internal/cli/pseudonymization_test.go` (extended) | T-2009 |
| `internal/telemetry/pseudonymization_reference_test.go` (extended) | T-2010 |
| `test/pseudonymization/budget_db_test.go` (extended) | T-2011 |
| `internal/modules/pseudonymization/module_test.go` | T-2013 |
| `test/repo/pseudonymization_test.go` (extended) | T-R183 to T-R187 |

Notes for the tests:

- **T-1979** reads the three compressed files, calls `pattern.Find(text, 0, len(text), pattern.All)` on each text,
  and for each kind prints `n`, the covered, the Wilson interval (z = 1.959964) and the criterion; it fails when a
  lower end is under 0.99. On failure it prints for each miss the identifier of the line, the writing and the
  positions, never the text. The false positives and the mistyped values are printed with `t.Log` and assert
  nothing. The Wilson function is in the test file, with its own small table as a test (0 misses of 2,000 gives
  0.99808; 11 give 0.99018; 12 fail).
- **T-1982** draws its policies with `math/rand/v2` and a fixed seed from small sets (three kinds, three labels,
  four values), so that pairs are often comparable; on failure it prints the seed and the index.
- **T-1984 to T-1989** build `scope.Known` and a `*policy.Compiled` by hand and need no database. The texts of
  T-1985's last clause are the texts of 16.2's T-1923 and T-1954, with their expected findings copied.
- **T-1997** is one table: for each row of §6.5 a weakening change and the opposite change, through each of the
  three places, as a principal with `write` and as one with `write` and `weaken`. It asserts the status, the words
  in the field errors, the absence of any write (the `version` of the policy, the row of the binding) and the audit
  row.
- **T-2004** extends the canary of 16.2 with the plants of §7 and keeps its proof that the search works.
- **T-2012**: eight goroutines protect one text that holds an e-mail and a term; a ninth alternates two contents of
  the policy (the kind `email` on and off with the term list empty and full, as one who may weaken). Every answer
  has both tokens or neither: never one.
- **Seams**, unexported and set through `export_test.go`: a hook between the read of a policy and the write of
  `putPolicy` (T-1995); the opener of a content (T-1999, T-2004); the clock is not needed.

**Done when** every test compiles, fails for the right reason, and the commit holds tests only.

## Part C — Implementation

### C1. Migration 0041

`internal/modules/pseudonymization/migrations/sql/0041_pseudonymization_policies.sql`, `migrations.sum`. The probe
of `test/probe` moves to `0042_probe.sql`.

```sql
-- pandokos:compatible-from 38
-- The policies of pseudonymization: what a tenant protects, and which of its service accounts follow which policy.
-- Additive: a binary of the previous release ignores these tables.

CREATE TABLE pandokos.pseudonymization_policy (
    tenant_id      uuid        NOT NULL,
    id             uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    name           text        NOT NULL,
    description    text        NOT NULL DEFAULT '',
    is_default     boolean     NOT NULL DEFAULT false,
    kinds          text[]      NOT NULL,
    ordinary_words text        NOT NULL DEFAULT 'second_sign',
    labels         text        NOT NULL DEFAULT 'en',
    unreadable     text        NOT NULL DEFAULT 'refuse',
    exempt_models  text[]      NOT NULL DEFAULT '{}',
    patterns       integer     NOT NULL DEFAULT 0,
    terms          integer     NOT NULL DEFAULT 0,
    allowed        integer     NOT NULL DEFAULT 0,
    key_version    integer,
    sealed         bytea,
    content_lost   boolean     NOT NULL DEFAULT false,
    version        bigint      NOT NULL DEFAULT 1,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pseudonymization_policy_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT pseudonymization_policy_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_policy_name_key UNIQUE (tenant_id, name),
    CONSTRAINT pseudonymization_policy_name_format CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    CONSTRAINT pseudonymization_policy_description_length CHECK (char_length(description) <= 500),
    CONSTRAINT pseudonymization_policy_kinds_valid CHECK (kinds <@ ARRAY['email', 'phone', 'tax_code', 'iban',
        'card', 'vat', 'name', 'address']::text[]),
    CONSTRAINT pseudonymization_policy_ordinary_valid CHECK (ordinary_words IN ('second_sign', 'always')),
    CONSTRAINT pseudonymization_policy_labels_valid CHECK (labels IN ('en', 'it')),
    CONSTRAINT pseudonymization_policy_unreadable_valid CHECK (unreadable IN ('refuse', 'allow')),
    CONSTRAINT pseudonymization_policy_models_count CHECK (cardinality(exempt_models) <= 50),
    CONSTRAINT pseudonymization_policy_counts CHECK (patterns BETWEEN 0 AND 20 AND terms BETWEEN 0 AND 2000
        AND allowed BETWEEN 0 AND 200),
    CONSTRAINT pseudonymization_policy_sealed_whole CHECK ((sealed IS NULL) = (key_version IS NULL)),
    CONSTRAINT pseudonymization_policy_sealed_length CHECK (sealed IS NULL OR octet_length(sealed) BETWEEN 30 AND 786432),
    CONSTRAINT pseudonymization_policy_key_version_positive CHECK (key_version >= 1),
    CONSTRAINT pseudonymization_policy_lost CHECK (NOT content_lost OR sealed IS NULL),
    CONSTRAINT pseudonymization_policy_content CHECK (patterns + terms + allowed = 0 OR sealed IS NOT NULL OR content_lost)
);
CREATE UNIQUE INDEX pseudonymization_policy_default ON pandokos.pseudonymization_policy (tenant_id) WHERE is_default;

CREATE TABLE pandokos.pseudonymization_binding (
    tenant_id          uuid        NOT NULL,
    service_account_id uuid        NOT NULL,
    policy_id          uuid,
    exempt             boolean     NOT NULL DEFAULT false,
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pseudonymization_binding_pkey PRIMARY KEY (tenant_id, service_account_id),
    CONSTRAINT pseudonymization_binding_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES pandokos.tenant (id),
    CONSTRAINT pseudonymization_binding_account_fkey FOREIGN KEY (tenant_id, service_account_id)
        REFERENCES pandokos.service_account (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT pseudonymization_binding_policy_fkey FOREIGN KEY (tenant_id, policy_id)
        REFERENCES pandokos.pseudonymization_policy (tenant_id, id),
    CONSTRAINT pseudonymization_binding_one CHECK ((policy_id IS NULL) = exempt)
);
CREATE INDEX pseudonymization_binding_policy ON pandokos.pseudonymization_binding (tenant_id, policy_id)
    WHERE policy_id IS NOT NULL;
```

Then, in the form of 0040 (`:140-215`): the function and trigger `pseudonymization_policy_fixed` (`id` and `name`
never change; `version` never goes down; `check_violation`, with `REVOKE ALL … FROM PUBLIC`); the two `tenant_open`
statement triggers; `ENABLE` and `FORCE ROW LEVEL SECURITY` and the policy `tenant_isolation` on both; the grants
of §6.2, column by column (the worker's `SELECT` on the policy names every column but `sealed`). `test/isolation/
spec.go` and `erasure_test.go` gain the two tables.

**Done when** T-1992 and T-2007 pass, and the head of the migrations is 41 on the test database.

### C2. `pattern`, then the measurement

```go
package pattern

// Kinds is a set of the six kinds that have a checked pattern.
type Kinds uint8

// All is the six kinds.
const All Kinds = …

// Of gives the set of the kinds listed; a kind without a checked pattern is left out.
func Of(kinds ...canon.Kind) Kinds
func (k Kinds) Has(kind canon.Kind) bool

// Match is a value found: byte offsets in the text given to Find.
type Match struct {
    Start, End int
    Kind       canon.Kind
}

// Find gives the values of the kinds asked for in text[start:end], sorted and not overlapping. It reads the text
// before start only for a word that announces a phone or a VAT number.
func Find(text string, start, end int, kinds Kinds) []Match

// The checks, each on the key of a value (canon.Key of its kind).
func TaxCodeChecked(key string) bool
func IBANChecked(key string) bool
func CardChecked(key string) bool
func VATChecked(key string) bool
```

- Candidates: `canon.Candidates(canon.Phone, canon.Normalized, …)` for phones; `canon.Candidates` of a group kind
  for tax codes, IBANs, cards and VAT numbers (one cut of the text serves the four); an e-mail scan of its own,
  from each `@` outwards. Shapes and checks are §6.7, one row each. No regular expression is needed; if one is
  used it is compiled once at package level.
- Two tables as Go data in the package, each with its source and date in a comment: the lengths of an IBAN by
  country (the registry of the standard), and the prefixes and lengths of the card networks.
- The words that announce a phone or a VAT number are a list in the package, compared in lower case, with an
  optional full stop or colon and at most three characters of space or punctuation before the number.
- Rule 10: only the tuning part. **Then run T-1979 once**, and put its table, the false positives and the mistyped
  values in §18 of sprint.md, whatever the result. A failed kind follows §10: correct on the tuning part, ask the
  orchestrator for the next draw (A0's script with the next seed, by an agent that is not this one), run again,
  record both.

**Done when** T-1976 to T-1979 pass and §18 has every run.

### C3. `policy`; the permissions

```go
package policy

// Policy is what a tenant protects. Kinds are in the order of AllKinds.
type Policy struct {
    Name, Description string
    Default           bool
    Kinds             []canon.Kind
    OrdinaryWords     string // "second_sign", "always"
    Labels            token.Language
    Unreadable        string // "refuse", "allow"
    ExemptModels      []string
    Content           Content
}

// Content is the part of a policy that is sealed.
type Content struct {
    Patterns []Pattern
    Terms    []Terms
    Allow    []string
}
type Pattern struct{ Label, Expression string }
type Terms struct {
    Label  string
    Values []string
}

// AllKinds are the kinds a policy can list, in their order.
var AllKinds = []canon.Kind{canon.Email, canon.Phone, canon.TaxCode, canon.IBAN, canon.Card, canon.VAT, canon.Name, canon.Address}

// Fault is one rule that a policy breaks: the path of the member and a fixed sentence. It never holds a value.
type Fault struct{ Field, Message string }

// Normalize gives the policy as it is stored: defaults filled, kinds sorted and without repeats, values trimmed,
// lists of one label joined, repeats dropped. Validate checks a normalized policy.
func Normalize(p Policy) Policy
func Validate(p Policy) []Fault

// NeedsRecognizer reports whether the policy lists names or addresses.
func (p *Policy) NeedsRecognizer() bool

// Exempts reports whether calls to the model are not protected.
func (p *Policy) Exempts(model string) bool

// Weaker says in which members next protects less than prev; nil when in none. A nil policy is no policy.
func Weaker(prev, next *Policy) []string

// Encode writes a content as the bytes that are sealed; Decode reads them.
func (c Content) Encode() []byte
func Decode(sealed []byte) (Content, error)

// Compiled is a policy ready for a call.
type Compiled struct {
    Kinds          pattern.Kinds
    Names, Address bool
    Patterns       []Expression
    Terms          []Term   // Label; Written, as the policy writes it
    Allow          []string
    OrdinaryAlways bool
    Labels         token.Language
}

// Expression is a compiled custom pattern. Value is the index of the group named "value", 0 for the whole match.
type Expression struct {
    Label string
    Re    *regexp.Regexp
    Value int
}

// Compile compiles a valid policy. An expression that does not compile is an error with its index and no text.
func Compile(p *Policy) (*Compiled, error)

// Baseline is what a call without a policy looks for: names and addresses.
func Baseline() *Compiled
```

- The bounds of an expression (§6.8) are one function over `regexp/syntax`: parse with `syntax.Perl`; the shortest
  and the longest match by a walk of the tree (a literal its length, a class 1, concatenation the sums,
  alternation the least and the greatest, `?` from 0, `{n,m}` the products, `*`, `+` and `{n,}` no upper bound);
  `syntax.Compile` of the simplified tree for the count of instructions. The messages are those of §6.8.
- The sentences of `Validate` for the other members are of the form "has more than 20 items", "is not one of …",
  "must be 2 to 16 capital letters", "is a reserved label" (`token.Reserved`), "is repeated", "is shorter than 2
  bytes", "is longer than 128 bytes", "must hold a letter or a digit". Field paths as §7 writes them.
- `Encode`: the byte `0x10`, then `encoding/json` of `{"patterns":[{"label","expression"}],"terms":[{"label",
  "values"}],"allow":[]}` with `SetEscapeHTML(false)`. `Decode` refuses another first byte, unknown members and
  trailing bytes.
- `perm/perm.go`: `PolicyRead`, `PolicyWrite`, `PolicyWeaken` (§6.16; `InTenant` true, `Support` false;
  `PolicyRead` with `Roles: []string{authz.RoleAuditor}`). The golden of roles and
  `docs/reference/permissions.md` regenerated.

**Done when** T-1980 to T-1983 and T-1991 pass.

### C4. The language of the labels

- `token`: `type Language string` with `English`, `Italian`; `Label(kind string, family bool, l Language) string`;
  `Person(l Language) string`; both read the table `reserved` (`token.go:50-71`), which already has the language of
  each label. `Token.String` takes what the caller built: check how a person's token gets its label and pass the
  language there.
- `scope`: `Options` gains `Labels token.Language` (empty is English); the two calls `protect.go:97`, `:219`. It is
  set by the caller of each call and is in no stored row.

**Done when** T-1990 passes and every test of 16.2 on `token` and `scope` passes unchanged.

### C5. `detect`

```go
// Find gives what is to be replaced in each view. rules is the policy of the call, compiled; policy.Baseline()
// when no policy applies.
func (p *Pipeline) Find(views []jsontext.View, spans Spans, known scope.Known, near func(string) bool,
    rules *policy.Compiled) ([][]scope.Found, Report)

// Report gains what the allow list left and the findings of each stage.
type Report struct {
    OrdinaryLeft int
    Allowed      int
    Stages       map[string]int // "known", "pattern", "custom", "term", "recognizer"
}
```

- `Recognize` keeps its signature; its caller passes `ModeKnown` when the rules do not need the recognizer.
- In `Find` (`pipeline.go:96-113`), per view and per region: tokens; `wanted.in(f)`; **`pattern.Find` with
  `rules.Kinds`**; **each expression of `rules.Patterns`** (`FindAllStringSubmatchIndex`, the group `Value`,
  extended to whole words with `canon.Joined`); **the terms**, with `spelled` (`known.go:133`) on a list folded as
  addresses are; the recognized pieces, with those of a kind that the rules do not list dropped; `signed`, skipped
  when `rules.OrdinaryAlways`; `claimAll`; **the allow list**; `done`.
- `claimAll` (`:332`) takes the lists in the order of §6.10. Before claiming, a piece that lies wholly inside a
  longer piece of any list is dropped (today's `:345-353`, for every pair). The rest is as it is: an earlier claim
  keeps its bytes and `claim` (`:373`) makes a `part` of what is left.
- A custom pattern's and a term's piece has `kind: canon.Other` and its label. A term's `Written` is the policy's
  writing when `known.Mode` is `canon.Normalized`, the text's otherwise; `scope.Found.Written` is set from the
  piece instead of the text for that case alone (`add`, `:399-407`).
- The allow list: the occurrences of each allow value, found as terms are; then, in `done`, a finding is removed
  when it lies wholly inside an occurrence, where a run of name words (`NameRun`) is removed whole or not at all;
  and a finding of a kind with a key is removed when `canon.Key(kind, mode, written)` equals the key of an allow
  value read as that kind. `Report.Allowed` counts values, a run as one.
- The limit of 16.2 on a value (512 bytes) cannot be passed by a custom match (128 characters) or a term.

**Done when** T-1984 to T-1989 pass, T-1979 still passes, and every test of 16.2 on `detect` passes with
`policy.Baseline()` in place of the missing argument.

### C6. `psstore`

`queries/sql/policy.sql`, 14 statements: `AppliedPolicy` (below), `GetPolicy` by name, `GetPolicyForUpdate`,
`ListPolicies`, `CountPolicies`, `InsertPolicy`, `UpdatePolicy`, `ClearDefault`, `DeletePolicy`, `CountBindings` of
a policy, `GetBinding`, `UpsertBinding`, `DeleteBinding`, `ListBindings` (joined to the names of the accounts).

```sql
-- name: AppliedPolicy :one
-- The policy of an account in one statement: its binding, the policy it names or the default, and why.
SELECT b.service_account_id IS NOT NULL AS bound, coalesce(b.exempt, false) AS exempt, p.*
  FROM (SELECT sqlc.narg(account)::uuid AS account) a
  LEFT JOIN pandokos.pseudonymization_binding b ON b.service_account_id = a.account
  LEFT JOIN pandokos.pseudonymization_policy p
         ON p.id = b.policy_id OR (b.service_account_id IS NULL AND p.is_default);
```

```go
// Applied is the policy that applies to an account, and how it was reached.
type Applied struct {
    Source  string         // "binding", "default", "exempt", "none"
    ID      string         // of the policy; empty with none
    Version int64
    Policy  *policy.Policy // nil with none
}

// AppliedPolicy reads the policy of an account with its content opened. account is empty for a principal that is
// no service account. A content that cannot be opened is ErrPolicyUnusable, with the line of §6.18.
func (s *Store) AppliedPolicy(ctx context.Context, t tenant.ID, account string) (Applied, error)

// Change is what a write of a policy or a binding did, for the audit row and the answer.
type Change struct {
    Created, Changed bool
    Before, After    *policy.Policy // of the policy written, or of the account's protection
    Weakened         []string
    DefaultMovedFrom string         // the name of the policy that lost the default, if any
}

// PutPolicy creates or replaces a policy. mayWeaken says that the caller holds the permission; without it a
// change that weakens returns ErrWeakening with the words and writes nothing. record runs in the transaction.
func (s *Store) PutPolicy(ctx context.Context, t tenant.ID, p policy.Policy, mayWeaken bool, record Record) (Change, error)
func (s *Store) DeletePolicy(ctx context.Context, t tenant.ID, name string, mayWeaken bool, record Record) (Change, error)

// Target is what an account is bound to: a policy by name, or exempt; the zero value clears the binding.
type Target struct {
    Policy string
    Exempt bool
}
func (s *Store) SetBinding(ctx context.Context, t tenant.ID, account string, to Target, mayWeaken bool, record Record) (Change, error)

func (s *Store) Policy(ctx context.Context, t tenant.ID, name string, content bool) (PolicyRow, error)
func (s *Store) Policies(ctx context.Context, t tenant.ID, after string, limit int) ([]PolicyRow, error)
func (s *Store) Bindings(ctx context.Context, t tenant.ID, after string, limit int) ([]Binding, error)

type Record func(ctx context.Context, tx store.Tx, c Change) error
```

- **Sealing**: `Sealer.Seal(ctx, tx, tenant, policyID, content.Encode())` in the transaction of the write
  (`internal/kernel/vault/sealer.go:153`); a content with nothing in it is stored as nulls. The creation of the
  tenant's data key is audited as 16.2 does (`admin.RecordDataKey`). **Opening**: `Unsealer.Unseal` with the row's
  `id` and `key_version`, then `policy.Decode`.
- **`PutPolicy`**, one transaction with `lock_timeout` 2 s: lock the tenant's policies (`SELECT … FOR UPDATE ORDER
  BY id`); read the one named, open its content; `policy.Weaker` of the policy before and after; if `p.Default` and
  another policy has the default, `Weaker` of that one against `p` too, and `ClearDefault` before the write; if the
  policy had the default and `p.Default` is false, the word `removed`; the limit of 50 on creation; insert or
  update with `version + 1`; `record`. Nothing is written, and no `version` raised, when the normalized policy
  equals the stored one.
- **`SetBinding`**: lock the binding row if any and read the policies it concerns `FOR SHARE`; the policy that
  applies before and after by the rule of §6.4; `Weaker`; upsert or delete.
- **`DeletePolicy`**: a foreign-key violation of `pseudonymization_binding_policy_fkey` is `ErrPolicyInUse`.
- Errors are values with a code and no text: `ErrWeakening{Words}`, `ErrPolicyInUse`, `ErrPolicyLimit`,
  `ErrPolicyUnusable{Cause}`, and "not found" as the store of 16.2 reports it.

**Done when** T-1995, T-1999 and T-2012 pass against the store, and T-R184.

### C7. The API document and `psadmin`

- `api/openapi/admin.v1.yaml`: the nine operations of §6.15 with the tag and `x-pandokos-owner`; the parameters
  `Policy` (the schema `Name`) and the existing service-account parameter; schemas `PseudonymizationPolicy` (the
  members of §6.1 without the content, plus `patterns`, `terms`, `allow` as counts named `pattern_count`,
  `term_count`, `allow_count`, and `content_lost`, `version`, `bound_accounts`, `created_at`, `updated_at`),
  `PseudonymizationPolicyContent` and `PseudonymizationPolicyRequest` (both `x-pandokos-values: true`; the request
  is the members of §6.1 but `name`, with `patterns`, `terms`, `allow` as lists), `PseudonymizationPolicyKind`
  (the eight), `AccountPolicy`, `AccountPolicyRequest`, the two lists. `ProtectResponse` gains the optional
  `policy` and the required `allowed`. `make generate`.
- `psadmin/policies.go`, `accounts.go`: over the kit as the twelve handlers are (`run`, `record`, `refusal`,
  `invalid`). Each handler: the gate at 41; `policy.Normalize` and `Validate`, faults as field errors; for
  `putPolicy` with `NeedsRecognizer` and no recognizer in the options, `409 recognizer_not_configured`; `mayWeaken`
  is `authz.Decide(admin.PrincipalOf(ctx), perm.PolicyWeaken, target) == authz.Allow`; `ErrWeakening` is `403
  weakening_refused` with one field error for each word (field the member, message "would protect less"); the
  audit rows of §6.18 in `record`; the info line when something was weakened.
- A service account in a path is its ID; a name in a `putPolicy` is never resolved. The handlers of accounts check
  that the ID is a service account of the tenant with the kernel's query, as `cbadmin/connections.go:143-147` does
  by name, and answer `404` otherwise.
- `psadmin/protect.go`: before the loop of `:99`, `AppliedPolicy` for the principal (`admin.PrincipalOf(ctx)`; its
  `ID` when it is a service account of the tenant, empty otherwise); with a policy and `detect: known`, the refusal
  of §6.14; `policy.Compile`, an error being `policy_unusable`; the mode of `Recognize` from `NeedsRecognizer`;
  `state.Options.Labels`; the rules to `Find`; `policy` and `allowed` in the answer; M99 from `Report.Stages`.
  With no policy: `policy.Baseline()` and the request's `detect`, as today.
- `module.go`: `Tables` (eight), `Sections`, the store to the handlers.

**Done when** T-1994, T-1996 to T-1998, T-2000 to T-2004 and T-2013 pass, and T-R183.

### C8. Lifecycle

- `psstore/lifecycle.go`: `EraseBindings` and `ErasePolicies` first in `EraseTenant`, each limited to the batch.
- `lifecycle.go`: the two tables in `movedTables` with explicit columns, orders 77 and 78, and in `movedColumns`;
  `psstore/movecheck.go` opens the content of each policy row that has one and decodes it.
- `deploy/postgres/recover-lost-kek.sql`: for the policies sealed under a lost data key, `sealed` and `key_version`
  null and `content_lost` true; a row of its report with the count. The operations guide gains the paragraph.
- The move inventory and `test/dbtest/lifecycle.go`.

**Done when** T-2005 and T-2006 pass, and T-979 and T-1593 pass with the new tables.

### C9. The declarative member, commands, telemetry

- `psdeclare/sections.go`, in the shape of `cbdeclare/sections.go`: one section `{Key: "pseudonymization", Kind:
  declare.KindTenant, Order: 120, New: func() any { return new(*Document) }, Validate, Read, Export, Steps:
  []declare.Step{{Order: 120, Plan: plan}}}`. `Document{Policies []Policy; ExemptServiceAccounts []string}`; a
  `Policy` has the members of §6.17 with `yaml` tags. `Validate` uses `policy.Normalize` and `Validate` and the
  rules of the document (a name once; an account in one place only). `Read` lists policies, their contents where
  the caller may, and bindings. `plan` compares normalized policies and writes with `putPolicy`,
  `setAccountPolicy`; it never deletes. `Export` builds the member, with the content or the list of what it left
  out.
- `internal/cli/pseudonymization.go`: the commands of §6.15. `policy apply --tenant T --file F` reads one policy
  in the shape of a member of `policies` without `service_accounts`, and calls `putPolicy`; `policy content`
  prints the content; `account bind --policy NAME`, `account exempt`, `account clear` take the account by ID or by
  name (resolved with the list of accounts, as the other commands that take an account do).
- `internal/telemetry`: M99 with its closed values; the count becomes 99; `docs/reference/metrics.md`, `logs.md`.

**Done when** T-2008 to T-2011 pass (T-2011 reported).

## Part D — CI, upgrade

- `make fuzz` and `TestFuzzRunsInCI` gain `FuzzFind` and `FuzzExpression`.
- The upgrade test (`test/upgrade`) writes a policy and a binding after `upgrade complete`, and checks the gate
  before it (T-1993).
- T-1979 runs with the unit tests: it needs no database and reads 300 KB.
- No change to the image, the recognizer or the release workflows.

## Part E — Documents

- **ADR 0104**, `docs/adr/0104-detection-policies-and-refusal.md`, status `proposed`, in the index, linked from ADR
  0102 and 0103: S-2, S-3, S-6 and S-13 as built; D-1 to D-22 in short; the answers to O-1 to O-10; the measured
  figures of §10 with what they do not say.
- **The proposal**, one line in S-6: how the allow list reads "exact whole values" (O-9), and that containment
  holds between any two stages. If O-8 was accepted, its line too.
- **The guide** `docs/operations/pseudonymization.md`: section 1 no longer says that structured kinds are not
  found; a new part "Policies": what a policy is, an example in YAML with invented values, the kinds and what each
  pattern accepts and does not, custom expressions with the bounds and three worked examples (a practice code, a
  number after a label with the group `value`, **a date of birth after the announcing words, with the figures of
  A0 and the warning that a model can no longer compute an age**), terms, the allow list and what it leaves, the
  three settings, exempt accounts and models, the table of what weakens, the permissions, every limit and code of
  §6.16, the refusals of §6.14, what a declarative file with terms is worth, and the limits in plain words (a
  value with a wrong check; an order number that looks like a phone; identifiers of other countries).
- `docs/reference/`: permissions (generated), metrics, logs, the audit actions, the API reference (generated), the
  reference of the declarative document.
- `docs/architecture/`: `ownership.yaml`, `data-model.md` (two tables), the security model (the content of a
  policy; who may weaken). `docs/operations/recognizer.md`: a policy without names does not need it.
- `experiments/pseudonymization/README.md`: the results of §10 beside its criterion.
- `planning/`: the epic's open point on dates of birth, as answered; §18 of sprint.md.

## Part F — Verification (an agent that wrote none of the parts)

1. Every test ID of §14 exists once and names its ID in its comment; none is skipped.
2. **The order of the commits**: the commit of A0 (corpus, digests, criterion) comes before the first commit of
   `pattern` that is not a test; the digests in the README are those of the files; `detect/testdata` holds the
   measure, negative and mistyped parts byte for byte (compare by hand: no Go file may name `experiments/`, T-R176).
3. The checklist of `CONTRIBUTING.md`, "Modules".
4. Search the diff for a value printed anywhere: `%q`, `%v` and `%s` of a policy's members in `policy`, `pattern`,
   `detect`, `psstore`, `psadmin`, `psdeclare`; an `err.Error()` of `regexp` passed on; `slog` calls with other
   fields than those of §6.18.
5. On the database, as the role of each process: the head of migrations; the grants (`\dp`); a second default
   refused; a `SELECT sealed` of a policy refused to the worker; any statement on either table refused to the
   gateway role; the cascade from a deleted account; a policy in use not deleted.
6. `EXPLAIN` of `AppliedPolicy` on a tenant with 50 policies and 10,000 bindings: index scans.
7. With statement logging and its parameters on, run the suite of the API and search the log of PostgreSQL for
   the canaries: no term, allow value or expression.
8. 16.2's own tests pass with no edit but those of §14.
9. `make generate-check secrets`; `go test ./test/repo/ ./test/ownership/`; the full suite is CI's.
