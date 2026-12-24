# Sprint 16.4 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. This plan adds the contracts (signatures, SQL) and the order
  of work; where the two disagree, sprint.md wins and the disagreement is reported.
- **Two halves, two pull requests.** 16.4a, the pseudonymized call: parts A0 to F. 16.4b, the export: parts G1 to
  G4, started when 16.4a is merged. Each half ends with every test of its tables in §14 passing.
- **The open points are decided** (§13) but **O-1, which waits for the maintainer and is not built**: readable
  reasoning blocks are searched and never changed (§6.4). If O-1 is accepted before C3 closes, it is one row of
  the table of C3 and of T-2067.
- The design was corrected after a review (§13.1). Where a line of this plan and §13.1 disagree, §13.1 wins and
  the disagreement is reported.
- Branch: created by the orchestrator from the branch that holds sprint 16.3 closed. Before anything else part
  A1 checks that the identifiers of the design are still free there (tests T-2016 to T-2074 and T-R189, metrics
  M100 to M110, ADR 0105 and 0106, migrations 0042 to 0044, T-2075) and that the lines of §4 are where the design says,
  and stops with a report if one is taken or a point moved.
- **Held by sprint 16.5, and not to be taken here**: tests T-2076 to T-2097 and T-R190 to T-R192, ADR 0107, the
  orders 190 to 230 of export kinds, the rank 1300 of a permission. A part of this sprint that needs a new
  identifier takes one after those.
- Each part is by one agent that reads sprint.md, this file and the rules below, and nothing of an earlier
  conversation.

**The parts and their size.** Lines are of Go and SQL written by hand, tests apart: an estimate to split the
work, not a budget.

| Part | What | Size | Needs | Beside |
|---|---|---|---|---|
| A0 | Three trials: the audit row on the gateway path; cold prompts at the recognizer; the SDKs on modified streams. Nothing of the product | medium: 500 lines of test programs | | A1 |
| A1 | Five codes; empty packages; the port, and the error at start when it is nil; `gateSchema`; the guards; the check of §4 and of the item types of §6.4 | small: 250 lines | | A0 |
| B1 | Tests of the pure packages and of the streams (T-2016 to T-2051, T-R189), failing | large: 3,200 lines; the recorded streams and the checks of X-5 are their base | A1 | B2 |
| B2 | Tests with the database and of the whole path (T-2052 to T-2069, T-2075), failing | large: 2,000 lines | A1 | B1 |
| C1 | Migrations 0042 and 0043; grants; triggers; the two functions; the move's columns and preflight; the isolation fixtures | medium: 300 lines | B2 | C2, C3 |
| C2 | `token.Viable`; the restorer of a text (`psgateway/text.go`): prose, document, bare tokens | medium: 450 lines | B1 | C1, C3 |
| C3 | `family/text.go` and the request texts of the five operations, by path; reasoning by type; writing the texts back | large: 900 lines | B1 | C1, C2 |
| C4 | The answer texts and the stream restorers of both families; `StreamError`; the member, where A0 kept it | large: 800 lines | A0, C2, C3 | C5a, C5b |
| C5a | `psgateway`, the recognizer side: cuts, batches, the cache by text, the limit with fair shares | medium: 500 lines | B1 | C4, C5b |
| C5b | `psgateway`, the call: the policy and its age, the decision, markers, the search of reasoning and metadata, `Begin`, `End`, the audit; the policy columns | large: 800 lines | C1, C2, C5a | C4 |
| C6 | The gateway: the step, `restoreBody`, the restoring mode of `streamBody`, headers, the bytes sent; the adapter | medium: 550 lines | C4, C5b | |
| C7 | The usage record's five columns in their 13 places; metrics; logs; the wiring in `cmd/pandokos` | medium: 400 lines | C6 | D |
| D | CI: the fuzz target; the upgrade test; the import guard | small | C6 | C7 |
| E | ADR 0105; the guide of the gateway; the references (errors, headers, metrics, usage) | medium: documents only | C6 for the references | C7 |
| F | Verification, by an agent that wrote none of the parts | medium: reads and runs, writes nothing but §18 | all | |
| G1 | Tests of the export (T-2070 to T-2074), failing | small: 500 lines | 16.4a merged | |
| G2 | Migration 0044; the setting, its operations and audit | medium: 350 lines | G1 | G3 |
| G3 | `psexport`: the queue, the worker, the exporter, the spans; the copy in the gateway | medium: 550 lines | G1 | G2 |
| G4 | ADR 0106, the guide, verification | small | G2, G3 | |

**What can run in parallel.** A0 with A1. B1 with B2. After them C1, C2 and C3 with each other: they touch
disjoint files, and C5a with them. C4 needs C2, C3 and the answer of A0 on the SDKs, and runs beside C5b, which
needs C1, C2 and C5a. C6 needs both. E can start beside
C7.

**The order is by risk.** A0 can change the design (§6.12, §6.13) and costs two days. C2 and C4 are the part X-5 tried;
their tests exist before them. C3 is where a leak would be: it has the most tests of B1 and is reviewed alone.

## Rules for the implementer

The rules of the plans of 16.2 and 16.3 hold as they are written there (commits signed off with the repository's
identity and no other trailer, naming no tool; tests first; a gap is a question; nothing real; no line that the
secret scan reports; simple English with no label of the design in code; errors that never hold a text; what to
run before closing a part). Four are added:

13. **No provider is called.** The provider of every test is a fake that answers a recorded stream of
    `experiments/pseudonymization/streams` or a body of the test. No key is read from the environment.
14. **The prototype is read, not copied.** `experiments/pseudonymization/x5` shows that the design works and is
    the base of the tests of B1. The product's restorers are written for the product: on `family/sse`,
    `family/jsonbody` and `jsontext`, with the state of the reading kept between pieces (§10), and with the
    bounds of §6.8. The experiment stays where it is and is not imported.
15. **A refusal is the default.** Where the design is silent about a part of a body, a kind of event or a
    failure, the code refuses or leaves tokens, and the silence is reported as a question. It never forwards in
    clear to make a test pass.
16. **A test of an earlier sprint is not edited to pass.** T-2028 holds that an account without a policy is
    served as before. The one change allowed is in the helpers that build a gateway for a test: they name
    `NoPseudonymizer`, because a nil port is an error (§6.2). No expectation of a test of sprints 2 to 15
    changes.

## Environment

As the plan of 16.2: the test database of `local/testdb/env`, two cores, no heavy suite in a part (the whole
suite is CI's and F's). No recognizer container: the fake of `recognizertest`.

## Part A0 — Three trials (nothing of the product)

Test programs under `experiments/pseudonymization/` and `test/sdk`, not shipped.

1. **The audit row on the gateway path.** A function with the rights of its owner that appends one row to the
   chain of a tenant (a copy of the function of the failures of authentication, with a list of 20 tokens as its
   detail), called from the gateway role, by 1, 8, 32 and 64 callers for 30 s each, for one tenant and for eight.
   Report rows a second and the 50th, 95th and 99th percentile of one call. **If one tenant holds less than 200
   rows a second, or the 95th percentile with 8 callers is over 100 ms, stop and report**: §6.13 is then decided
   again (O-3) before B.
2. **Cold prompts at the recognizer** (the built image of 16.1, 2 CPUs, 600 MB). Prompts of 50,000 and 200,000
   characters, of prose and of JSON (tool results), cut and sent in batches as §6.7 says, by one caller and with
   a second tenant sending chat messages meanwhile. Report characters a second, the time of each prompt, the
   retries a bound of 20 s would need, and the wait of the chat messages. Then a conversation of 30 turns through
   one process and through two taken in turn, with the cache and without (O-7). **The figures replace those of
   §6.7 and go in the guide.**
3. **The SDKs on modified streams.** A local server answers the recorded streams of the three protocols as the
   design would restore them: with the added events at the end of a text, the renumbering of `responses`, the
   member of §6.12 in `message_delta` and `response.completed`, and the added chunk with empty choices before
   `[DONE]`, also with `n` of 3. The official SDKs of `test/sdk` (Go, Python, TypeScript), installed locally,
   read them in streaming mode. Report, for each SDK and protocol: reads the text, reads the member or ignores it,
   or fails. **A protocol in which any SDK fails on the member loses the member** (§6.12): the report says so,
   C4 does not build it there and T-2051 is corrected in the same commit. A failure on the added event at the
   end of a text is not decided by the agent: stop and report.

The figures go in §18 and, where they differ, §6.7, §6.13 and §11 are corrected in the same commit.

## Part A1 — Scaffolding (no behaviour)

- `family/family.go`: the five codes of §6.15 with status and message; `Retry-After` for
  `protection_unavailable`.
- `gateway/ports.go`: the types of §6.1 as written there. `Options.Pseudonymizer` is required: `gateway.New`
  returns an error when it is nil, and `cmd/pandokos` does not start. `NoPseudonymizer` (state `none` for every
  call) is in a package of test helpers and the existing tests of the gateway name it.
- The gate (§9) moves to C1: with no migration 0042 and 0043, a gate at 43 refuses every write of a policy.
- `gateway.Options` and `server.Options` gain the port. Until C6 `cmd/pandokos` gives the stand-in
  `unconnectedPseudonymizer` (every call `none`), so that the binary starts and serves as before.
- The codes' rows in the gateway guide and in the tables of the error contract of earlier sprints; the two sweeps
  that send a request for each code skip the five by name (`gateway/protection_codes_test.go`) until C6.
- The item and part types of §6.4, checked against the providers' references of the day (read, not called): a
  type without a row is reported before B.
- Empty packages `psgateway`, with `doc.go`.
- The import guard exists already (the depguard rules of each module and `test/repo/boundary_test.go`): nothing is
  added. `llmgateway` imports nothing of `pseudonymization`, and the reverse.
  `psgateway` has its own types; the adapter is in `cmd/pandokos/serve_pseudonymization.go` (written in C6).
- The check of §4, line by line.

## Part B — Tests (written first, failing, committed alone)

**B1.** T-2016 to T-2051 and T-R189. The recorded streams are read from `experiments/pseudonymization/streams`
by a helper of `test/` (the repository tests already skip `experiments`; the helper reads the files, it does not
import the module). The reader of a stream "as a client" and the whole-answer reference of X-5 (`check.go`,
`whole` in `restore.go`) are rewritten as test helpers: they must stay apart from the code under test, so the
reference reads a token with its own expression. T-2042 uses the method of X-5 for a cut at every byte (a copy
of the restorer's state before each event), so every restorer has a `clone` for tests. T-2050 lists the outputs
it searches in one table; a new output of a call is a new row.

**B2.** T-2052 to T-2069 and T-2075, with the fixtures of 16.2 and 16.3. T-2024 is in B1 and its expected
lists are typed by hand: the agent of C3 does not edit them, and a disagreement is a question. T-2057 makes each dependency fail through the
fakes that exist (`recognizertest`, the key service's fake) and by closing the pool for the store.

Both commit only tests and helpers. Every test fails or does not compile for the right reason; the report lists
each with its reason.

## Part C — Implementation

### C1. Migrations

`0042_pseudonymization_gateway.sql` (table and function names follow the module's: `pseudonymization_…`):

- `ALTER TABLE pseudonymization_policy ADD COLUMN analyse text NOT NULL DEFAULT 'all' CHECK (analyse IN
  ('all','marked')), ADD COLUMN scope_required boolean NOT NULL DEFAULT false`. `policy.Weaker` gets two rows:
  `all` to `marked`, and `true` to `false`, are weaker (16.3 §6.5). The API document and `psdeclare` get the two
  members. Both join `psstore.PolicyColumns`.
- Triggers after insert, update and delete on `pseudonymization_policy` and `pseudonymization_binding`:
  `pg_notify('pandokos_cache', 'pseudonymization:' || tenant_id)`, in the manner of
  `0011_limit_integrity.sql:89`. The payload is added to every `Invalidate` that lists the payloads of others,
  so that it flushes nothing there.
- Grants for the gateway role: `SELECT` on the policy, binding, settings, scope, entry, person and link tables;
  `INSERT`, `UPDATE` on those `psstore.Write` writes, and no more. The agent lists each statement of
  `psstore.Read`, `Write` and `AppliedPolicy` and the grant that serves it; a grant with no statement is removed.
- `pseudonymization_record_gateway_restoration(tenant uuid, request_id text, account text, scope uuid, operation
  text, tokens text[])` and `pseudonymization_record_exempt_traffic(tenant uuid, account text, provider text,
  model text, day date) RETURNS boolean`, `SECURITY DEFINER`, `EXECUTE` to the gateway role only. Both check that
  `tenant` is the tenant of the session. The second inserts into `pseudonymization_exempt_day` (primary key
  tenant, account, provider, model, day) and appends the audit row only when the insert made a row; it raises
  when the row cannot be appended.
- `tokens` is checked in the function: at most 200, each of the form of a token. A value cannot be passed as a
  token.
- `psadmin/psadmin.go:38`: `policyGateSchema = 43` (§9).
- `lifecycle.go`: the preflight of the move part (§9): a bundle with a row of policy or binding asks the
  destination for a completed upgrade at schema 43 or later. `pseudonymization_exempt_day` is not in
  `movedTables`, and is in the list of what the erasure of a tenant deletes.

`0043_usage_protection.sql` (the gateway's migrations): the five nullable columns of §6.14, with a `CHECK` on the
values of `protection`.

### C2. The restorer of a text

```go
// token/prefix.go
// Viable reports whether s, which starts with '<' and is not a token, can become one when more text follows.
func Viable(s string) bool

// psgateway/text.go
type Text struct{ … }                       // Feed(piece) (string, error); End() string
func (s *Session) NewText(document bool) *Text // issued tokens, the report and the 1 MiB of the call are the session's
```

Prose and document as §6.8. The escapes of the wire are the family's: a piece is JSON-decoded before `Feed` and
what comes back is encoded (the prototype carried them itself because it had no family layer). Escapes written
inside the text are read once for finding, as `jsontext` does for a whole text; T-2017 compares every result with
`scope.Restore` of the whole text. `budget` is the 1 MiB of the call, shared by its texts; over it `Feed` returns an error
value that the family turns into §6.11. Bare tokens are read only in a `Text` made for the arguments of a tool. (Changed by O-57: in every text.) `report` counts restored, bare, unknown, incomplete, and keeps the first
16 distinct tokens left.

### C3. The texts of a request

```go
// family/text.go
type TextKind uint8 // Prose, Document
type Text struct { Value string; Kind TextKind; Role string; at span } // at: where the string is in the body
type RequestTexts struct {
    Texts          []Text
    Unreadable     int      // parts that cannot be read, a value that is not a string where a text is expected included
    KeptAtProvider bool
    Reasoning      bool     // any reasoning block
    Searched       []string // readable reasoning: never changed, searched (§6.4)
}

// family/adapter.go, on Request
Texts() (RequestTexts, error)             // every string that is not structure (§6.4)
WithTexts(protected []string) ([]byte, error) // the body with each text replaced, every other byte kept
```

`WithTexts` writes with `<` and `>` as they are and returns a new parsed request: the handler assigns `body` and
`parsed` again (§6.5). Each family has one closed table for each operation: **paths from the root**, each
structure, text, document, unreadable, reasoning or "whole, never read" (`mcp_servers`); and one table of part
and item types with the same treatments for their members. A string at a path with no row is text; a part or an
item of a type with no row is unreadable. No rule matches a member name at any depth. T-2024 does not read these
tables.

### C4. The texts of an answer; the stream restorers

```go
// family/adapter.go, on Adapter
RestoreBody(op Operation, body []byte, newText func(kind TextKind, echo bool) TextRestorer) ([]byte, error)
NewStreamRestorer(op Operation, newText func(kind TextKind, echo bool) TextRestorer, usage StreamReader) StreamRestorer
StreamError(op Operation, code ErrorCode, sequence int) []byte

type StreamRestorer interface {
    StreamReader                       // Filter, Flush, the usage: the restorer feeds the usage reader what came
    Report(notRestored int, list []string) // sets what §6.12 writes into the last event
}
```

The order in a stream: the provider's bytes go to the usage reader, which removes the usage chunk the gateway
asked for; what it returns goes to the restorer. The member of §6.12 is built only for the protocols A0 kept.
In `chat.completions` it is an added chunk with empty choices before `[DONE]`.

One restorer for each of `messages`, `chat.completions`, `responses`, as §6.10; `embeddings` and `count_tokens`
have no text in the answer and use the wrappers of today. The usage is read from the provider's bytes, before
restoring. The member of §6.12 is written into the last event by the restorer, which is why the report is given
to it before that event leaves: `Protection` counts as it restores, so the count is complete when the last event
of the family arrives.

### C5a. `psgateway`, the recognizer side

```go
// detect/pipeline.go: Pipeline.Recognizer becomes
type Analyzer interface {
    Analyze(ctx context.Context, texts []string, options ...recognizer.AnalyzeOption) (recognizer.Answer, error)
}

// psgateway/recognize.go: an Analyzer for one tenant. It answers each text from memory or asks in batches; on an
// error what was answered stays in memory.
func (r *Recognizer) Of(tenant tenant.ID) detect.Analyzer
```

Cuts, batches, the cache and the limit as §6.7. The key of the cache is HMAC-SHA-256, under a key drawn at
start, of the model's digest (that of the last answer: the cache is emptied when it changes), the parameters of the
call and the text. The limit is one queue for the process: at most `recognizer_concurrency` batches out, the next
batch taken from the tenants that wait, in turn. A nil client stays a nil interface, so that `Recognize` still says
`recognizer_not_configured`.

### C5b. `psgateway`, the call

`Begin` in the order of §6.2. The policy of an account is kept for `cache.principal_ttl` at most, forgotten on
`pseudonymization:<tenant>` and when the listener starts again (a line in the flush list of
`cmd/pandokos/serve_gateway.go:106`). For a protected call: the markers (§6.4); the bounds (§6.7); the search of
`Searched` and of the metadata headers with `detect.Pipeline.Scan` and the known values, never the recognizer;
the views of `jsontext`; `Scan` under the bound of each text (§6.7: a new entry of `detect`), `Recognize` through
C5a when the policy has a kind of the recognizer, `Find`;
`psstore.Read` or an empty state; `scope.State.Protect` (a token the caller wrote becomes an entry of the kind
`text`, as `scope/protect.go:240` does); the cap on new values; `psstore.Write` when the plan is not empty. It
follows `psadmin/protect.go` step by step, and what the two share moves to a function that both call: the agent
reports the list before moving anything.

`End` writes the rows of §6.13 with a context that is not the request's and a bound of 5 s. The exempt row is
remembered for the day by tenant, account and model once the function answered.

The gateway process gets the module's store with the pool of the gateway role and an `Unsealer` of the vault's
domain (16.2 §11), built in `cmd/pandokos/serve_gateway.go`.

### C6. The gateway

- `cmd/pandokos/serve_pseudonymization.go`: the adapter, in place of `unconnectedPseudonymizer`, which is removed.
- A scenario for each of the five codes in the two sweeps; `gateway/protection_codes_test.go` is removed.
- `gateway/protect.go`: the step between the credential and `Prepare`, after which `body` and `parsed` are the
  protected ones; the two headers read and removed from
  what is logged; `treatments`; the outcome into `reqState` (`protection`, `sentBytes`, the report); the clear
  body dropped.
- `gateway/restore.go`: `restoreBody`; in `modifyResponse` the choice of the wrapper by the state of the call.
- `gateway/body.go`: the mode `restore` of `streamBody`. A panic or an error of the restorer writes
  `StreamError` and ends the body; it never forwards the chunk as it came.
- `Protection.End` is called once: by `restoreBody` for a whole answer, else by `Handler.finish`, on every path,
  before the usage record.

### C7. Usage, metrics, logs, wiring

The five columns in the places §4 lists. The five codes in the closed list of error codes of
`internal/telemetry/request.go`. M100 to M108 in `cmd/pandokos/metrics.go` and the reference. The log
fields. The line of wiring. The configuration keys of §6.7 with their bounds, refused at start when out of them.

## Part D — CI, upgrade

The fuzz target T-R189 in the nightly list. T-2061 in the upgrade job. The import guard of A1 in `make check`.

## Part E — Documents

ADR 0105: the port on texts; in process and what it costs (§7); restoring from the tokens of the call; documents
held; where a stream reports; the audit row and its ceiling. The guide of the gateway (`docs/operations/
gateway.md`) and of the module: the scope header, the marker header, the codes, the headers and the member, what
is not restored, the bounds, **the throughput of new text of a pod and what a cold long prompt does** (§6.7).
The upgrade guide: the gate and the one-way door of §9, in its words. The references: errors, headers, metrics, the
usage record, the event schema.

## Part F — Verification (an agent that wrote none of the parts)

- Every row of the tables of §7 and §8: the test named exists, fails when the guarantee is removed (the agent
  removes it, sees the failure, puts it back), and passes.
- The whole suite, the fuzz target for ten minutes, the upgrade test.
- The trial of A0 on the SDKs is run again, now on the streams the product restores. No provider is called.
- If a key and a budget are given for it, and only then: the prompt cache of §6.6 on one conversation of ten
  turns with each family, with a scope and without; the provider's figures of cached tokens go in §18. Without a
  key, §18 says "not measured".
- §18 gets the figures of A0, the sizes as built, and the list of what differs from the design.

## Parts G1 to G4 — The export (16.4b)

G1 writes T-2070 to T-2074, failing. G2: migration 0044 (`export_enabled`, `export_endpoint`, the sealed
headers, on the settings of the module; the organization's default), the operations on the settings, their
audit, the declarative member. G3: `psexport` as §6.17 (the queue with its two bounds, one worker for a process,
an OTLP client built from the tenant's setting alone and checked by `egress.Guard`), the copy of the texts in
`gateway/protect.go` and in the restorers (never what the tables of C3 mark "whole, never read": T-2070), M109 and M110. G4: ADR 0106, which states that ADR 0015 and 0055 stay
as they are for operational telemetry; the guide; the verification of T-2071 by an agent that wrote neither G2
nor G3.
