# Sprint 17.3 — Implementation plan

**Amended on 2027-01-01 (part R):** 1.0 has no backward compatibility with 0.x, and no row, token or kind of v0.7
is read. Withdrawn: in part V the forms of v0.7, `writtenByV07` and the row of v0.7 of T-2794 (one sealed form is left,
sprint.md §5.4); T-2799, in lane X2 and in the paragraph after its table; in part Z the limit about an address stored by
v0.7; and, among the decisions taken while building, the account held under `iban`: the kind does not exist.

- Design: [sprint.md](sprint.md). "§n", "D-n", "M-n", "T-n" and test IDs refer to it; "17.2 §n" is the design of
  sprint 17.2. Where this file and sprint.md disagree, sprint.md wins and the disagreement is reported.
- Branch: `sprint/recognition-s3`, realigned on `main` **after 17.2 is merged**. Nothing of parts I to Z starts
  before part 0 has passed on that `main`. Each part is run by an agent that reads sprint.md, this file and the
  rules below, and nothing of an earlier conversation.
- **Order.** Part 0, then I, alone. Then five lanes side by side, each in a work tree of its own: **K, V, S, F, D**.
  Then **N**, which needs V. Then **J**, the join, which needs all. Then **X** (two lanes) and the end of **D**.
  Then **Z**.

```
0 ──► I ──► K ─┐
            V ─┼──► N ──► J ──► X1 ║ X2 ──► Z
            S ─┤
            F ─┤
            D ─┴───────────────────(finished after J)
```

## What can run side by side, and why

A lane owns its files: no other lane opens them for writing. The orchestrator merges in the order K, V, S, F; by
the table no merge has a conflict. A lane that finds it must touch a file of another stops and reports.
Paths are under `internal/modules/pseudonymization/` unless they begin with another directory.

| Lane | Owns | Needs |
|---|---|---|
| I | `canon/compare.go` (new) and its test; the line of `FuzzForm` in `Makefile`; declarations only (part I) | part 0 |
| K | `detect/known.go`, `holding.go`, the terms and the allow list in `scan.go`; in `pipeline.go` only the member of `piece` that says "given" and the foldings used by `named`; their tests, with `fuzz_test.go` and `holding_filter_test.go` | I |
| V | `psstore/values.go`, `write.go`, `read.go`, `movecheck.go`, `export.go`, `restore.go`; `scope/scope.go`, `scope/erase.go`, `scope/answers.go`; their tests | I |
| S | `scope/similar.go`; `recognizer/`; `detect/similar.go` (new); their tests | I |
| F | `test/personal/recognizer.go` and its test | I |
| N | `scope/register.go`, `scope/protect.go`, `psadmin/people.go`, `api/openapi/admin.v1.yaml`, `internal/kernel/adminapi` (generated), their tests | V |
| J | the rest of `detect/` (where candidates are gathered and verdicts applied), `psgateway/`, `psadmin/protect.go` and `kinds.go`, `internal/telemetry/`, the deletions in `canon/`, `test/repo/kept_out_test.go`; after N, `scope/protect.go` (the link of a misspelled word), the OpenAPI document and its generated code (`similar_languages`) | K, V, S, F, N |
| X1 | `test/pseudonymization/`, `test/personal/` but the fake, `test/isolation/`, `test/apitest/`, `test/sdk/` | J |
| X2 | `test/upgrade/`, `test/recognizer/` (the tests of Pandokos with the image), `test/load/` | J |
| D | `docs/`, `README.md` | the design; finished after J |

The names are those of the code of 17.2: candidates are gathered and the second question is asked in
`detect/recognize.go` (`Recognize`, `candidates`, `take`), and a verdict is applied in `detect/pipeline.go`
(`claimAll`). The rule of the table: K owns how a known value is found, S how a similar word is found, J how the two
reach the recognizer and come back.

**A commit builds; the branch is green at Z.** After every commit `go build ./... && go vet ./...` pass and the
tests of the packages the part owns pass. Lanes K, V and S keep the old functions of `canon` compiling: they stop
calling them, and J deletes them when nothing does. The tests against both images can fail between J and the end
of X; nothing is skipped or weakened for it.

## Rules for the implementer

The eleven rules of the [plan of 17.2](../17.2-pandokos-uses-it/plan.md#rules-for-the-implementer) hold here as
they are written: commits signed off in the maintainer's name and attributed to nobody else; tests first, in a
commit of their own, seen to fail for the right reason; measure files never opened; no rule comes back; no gap
filled silently; fail closed; no secret and no personal value in a committed line or in any output; nothing real;
no figure that was not verified in this run; a generic product; the checks before closing a part. Four more:

12. **No kind in the comparison.** `canon`, `detect/known.go` and `detect/holding.go` never name a kind but `name`
    and `text`. If a test seems to need "what a phone is", the test is wrong or the design is: stop and report.
13. **A wrong token is worse than a value in clear.** Any change to what makes two writings one value (§5.3, §5.4)
    is made with T-2780, T-2781, T-2783 and T-2794 written first, and is reported by name.
14. **Nothing stored is rewritten.** No statement of this sprint updates `lookup` or `sealed` of an existing row,
    and no migration is added. A part that finds it needs one stops.
15. **What rests on 17.2 is checked, not assumed.** A mark **[17.2]** in sprint.md is a question until part 0
    has answered it. The answers are in the report of part 0, and every later part reads that report.

## Environment

As the plan of 17.2: `make db-up` before a test that needs PostgreSQL; `make generate` after a change of the
OpenAPI document, and `make generate-check` before closing; slow commands in the background, one at a time; only
the containers you started are stopped or removed; test output filtered
(`go test … 2>&1 | grep -E '^(\s*---|FAIL|ok|panic)' | head -100`). The image is `pandokos-recognizer:local`
(`make recognizer-image`), built once by the orchestrator before X.

---

## Part 0 — Facts, before anything is built on them (no commit)

1. `git log --oneline -1 origin/main` holds the merge of 17.2, and the branch is on it. `go build ./...`,
   `go test ./internal/modules/pseudonymization/...` and `go test ./test/repo/` pass.
2. **The sixteen claims of §12**, one by one, each with the `file:line` that proves or disproves it. For a claim
   that is not so, the third column of §12 says what to do; claim 3 not being so stops the sprint.
3. Every `file:line` of sprint.md §4 and §5, found again in the code of 17.2: a table of old place, new place.
4. In `detect/`: the function that finds known name words and makes candidates; the function that applies a
   verdict; the function that asks the second question. Their files decide the table of lanes above.
5. `git grep -n 'canon\.' -- internal cmd | grep -v _test.go`: every use of `canon` that is left. It is the list J
   empties.
6. The sections 12 ("as built") of the sprint.md of 17.2, read whole: every deviation it declares is compared with
   §12 here.
7. `sed -n 20,30p` and `58,110p` of `psstore/values.go`: the two forms of a sealed value and the message of the
   index are as §5.4 says. If 17.2 changed either, stop.

The report of part 0 is a file the orchestrator gives to every later part. If 2, 4 or 7 changes the design, the
orchestrator decides before I.

---

## Part I — The words the lanes share

Commit 1, tests: `canon/compare_test.go` with T-2777 (table, idempotence, `FuzzForm`).
Commit 2: `canon/compare.go`.

```go
func Written(s string) string // §5.1
func Form(s string) string    // §5.1
```

Commit 3, declarations with no behaviour, so that the lanes compile against one shape:

```go
// package scope
type Found struct {
	// … as 17.2 left it, with Canonical
	Given      bool // somebody gave this value: it was found by a declared value or a term, or has a canonical form
	Misspelled bool // a name word judged to be a known one written wrong: State.Protect takes it for State.Similar
}
type NewEntry struct {
	// …
	AsWritten bool // the value is compared as written (§5.3)
}
// KnownValue gets AsWritten too. The second key of a value is a second KnownValue, as 17.2 gives it.
type SimilarWord struct{ Given, TakenFor string } // two tokens, as v0.7
// ProtectReport gets SimilarWords []SimilarWord; State gets the index of similar words, nil until asked.
// Similar gives the number of the one stored name word that is one slip from word, and whether there is one.
func (s *State) Similar(word string) (number int, ok bool)

// package recognizer
type Mark uint8 // Known, Similar
type Candidate struct{ Start, End int; Mark Mark } // the zero Mark is Known
```

`Similar` returns zero values here; the new members are read by nobody yet. `State` already drops the index
of similar words (`slips`) when a name word comes or goes: S gives the type its members and builds it when asked.

Verification: `go build ./... && go vet ./... && go test ./internal/modules/pseudonymization/canon/`.

---

## Part K — Finding a known value

Tests first (one commit): T-2778, T-2779, the finding half of T-2780, T-2790 for terms, T-2795, T-2796, in
`detect/known_test.go`, `holding_test.go`, `scan_test.go`. The tests of v0.7 that held the cut by kind
(`canon.Candidates`) are deleted in the commit that stops using it, and the message lists them.

1. `detect/known.go`. The foldings become: `asWritten`, `composed` (an exact scope, unchanged), `words`, `joined`
   (§5.2). `fold` makes the two new views in one pass each, with the place of every byte as today (`:246-290`);
   in `joined` a run of other characters is dropped when it is at most 3 characters with no line break, else it is
   one space. A percent escape is such a run of its own that is never dropped. A mark belongs to its letter as in
   `canon.Form`, and U+02BC is an apostrophe, although Unicode calls it a letter.
2. `newSearch` (`:47-114`): no `switch` on a kind. A name word and a value go to `words` when the key holds no
   digit or the value is kept as written, else to `joined`; the key is folded with `canon.Plain`. A value with a
   canonical form is looked for by both its keys (§5.3). `scope.KnownValue` carries what is needed
   (`AsWritten`, declared by part I; the second key is a second `KnownValue` of the same `Ref`): V fills them, K
   reads them; until V is merged K's tests build their own `scope.Known`.
3. `search.read` (`:155-169`): the loop over `canon.Candidates` goes; only the walk is left. `spelled` is not
   changed but for the two lists of name words and of values in each view.
4. What is found carries the value it was found by (`piece.rank`, as today) and whether that value is given:
   J turns it into `scope.Found.Given`.
5. `detect/holding.go`: `apart` (`:114-135`, the comment and the function) says "a number can go on before a phone": the sentence and the case
   go; the class of a character is enough. T-2796 holds the filter to the search.
6. `detect/scan.go:222-244`: `listed` puts a term in `words` or `joined` by the same rule; the trim of `, . ;` and
   the case for `+` go. `valueList.in` is unchanged.
7. The allow list (`scan.go:118`) is compared as `Written` and no wider: accents count, there is no joined view
   (§5.8).

Verification: `go test ./internal/modules/pseudonymization/detect/ -run 'Known|Holding|Scan|Hostile' -count=1`,
and the fuzz targets of the package for 30 s each.

---

## Part V — The vault and the identity of a value

Tests first: T-2780 (the e-mail addresses), T-2781 (identity half), T-2783, T-2793 in `scope/` and `psstore/`; T-2794 with PostgreSQL
(`make db-up`). T-2794 builds its row of v0.7 with the message of v0.7 written out in the test, not with a copy
of old code.

1. `psstore/values.go`. A third form `0x03`, the only one written from now on: the head, one byte of flags
   (given or as written; a key follows or not), the key with its length when there is one, the text. `plaintext`
   takes the nature and the key of the entry and never writes `0x01` or `0x02`. `bound` gives back key, second
   key, text and nature:
   - `0x03`: as the flags say. Given: `Form` of the key held, else of the text. As written: `Written` of the key
     held, else of the text. The second key, when a key is held, is the one the text has by the same function.
   - `0x01`, `0x02` (rows of v0.7, and of 17.2): by **one function** `writtenByV07(kind) (given bool)`, true for
     `phone`, `tax_code`, `iban`, `card`, `vat` and `name`, with a comment that says why: v0.7 dropped the
     separators of these five (`canon.go:67-77` at the tag v0.7.0) and of no other kind. The key is `Form` or
     `Written` of the text accordingly; the key a row of `0x02` holds goes through the same function and is the
     first key. `text` stays exact. This list is named nowhere else, and T-R280 lets it stand in `psstore` only.
   - An exact scope: the text as it is, in every form, as today. An unknown first byte, or unknown flags, stay
     unreadable.
   `identityOf` (`:58-65`) goes. An exact scope keeps the writing; the key of a name word there is in NFC, as today:
   the caller composes it.
2. `lookupMessage` (`:103-109`) begins with `0x03`. Nothing else of the message changes. A comment says why a row
   of v0.7 has another first byte and why no row is rewritten.
3. `write.go:446-462`, `read.go:183-197`, `movecheck.go`, `export.go:122`, `restore.go:134`: pass and read the
   nature. `movecheck` accepts the three forms.
   `scope.NewEntry` carries the nature and the canonical key to the store; a `State` is filled with what `bound`
   gave.
4. `scope/scope.go`. `entry` gets `asWritten` and `second` (the second key, empty for most). `keyOf` (`:332-341`)
   becomes the one place a key is made:

   ```go
   // keyOf is the key of a value in a scope that keeps its values normalized, and whether the value is given; an
   // exact scope keeps the writing. declared says the application or the tenant gave the value. A canonical form
   // with a sign inside makes the value as written, whoever gave it; one without makes it given.
   func keyOf(m canon.Mode, declared bool, canonical, written string) (key string, given bool)
   // signInside reports whether s holds a character that is no letter and no digit between two that are.
   func signInside(s string) bool
   ```

   `signInside` is written on `Written(s)`, counts a mark as part of its letter and knows no kind. T-2781 holds its table: `+393420001234` no,
   `j.doe1@example.com` yes, `IT60X0542811101000000123456` no, `a b` yes.

   `State.add` (`:436-457`): both keys of an entry go to the index (`writtenKey`, `:345-351`, is the second); an entry never takes the place of one with a
   lower number for the same identity, and `delete` gives the place to the next lowest. `Known` (`:305-322`)
   gives `AsWritten` and the second key. `kindOrder` and the constants of the kinds are as 17.2 left them.
5. `scope/erase.go:193-202`: `keysOf` gives, for a value to erase, its `Form` and its `Written`; every entry that
   has either as a key is erased. `selectTokens` (`:217-237`) takes every entry with the key of the token's.
6. `scope/answers.go:90-102`: the case of a phone goes.

The callers in `scope/register.go` and `scope/protect.go` are N's. So that the package builds at every commit, V
keeps the old `keyOf` under the name `keyOfKind` for those callers, and N deletes it.

Verification: `go test ./internal/modules/pseudonymization/{scope,psstore}/ -count=1`; with the database,
`go test ./test/pseudonymization/ -run 'T2794' -count=1`.

---

## Part S — Similar words

Tests first: T-2788, and the storing half of T-2789, in `scope/similar_test.go` and `detect/similar_test.go`;
the encoding of the mark in the tests of `recognizer/`.

1. `scope/similar.go`: 17.2 deleted the file of v0.7 (`git show v0.7.0:` gives it). Of it come back `variants`,
   `add`, `near`, `oneSlip`, `letters`; `similarTo` becomes `State.Similar` (part I): the index of the stored name
   words, built once a call; exactly one word one slip away; that word not taken for another; 5 to 39 letters. No
   list, no guard.
2. The words of the call are not indexed: `scope/draft.go` needs nothing.
3. `recognizer/`: a candidate is written with `"mark": "known"` or `"similar"`; a question with a `similar`
   candidate and a language for which the catalogue held does not say `similar` is refused **before** it is sent,
   as a broken question (an error of the program, not of the call).
4. `detect/similar.go`, new, one function:

   ```go
   // similar gives the words of a view that may be a known name word written wrong: §5.7, conditions 3 and 4.
   // taken are the places already found, sorted.
   func similar(text string, taken [][2]int, state *scope.State) [][2]int
   ```

   It walks the runs of letters on the boundaries of `canon.Joined`, skips what is in `taken`, and asks
   `state.Similar`. One pass; a word costs one lookup for each letter.

Verification: `go test ./internal/modules/pseudonymization/{scope,recognizer,detect}/ -run 'Similar|Mark|Candidate' -count=1`.

---

## Part F — The double knows the mark

`test/personal/recognizer.go` (the fake of 17.2, D-13 there): a test says, for a place and a mark, which verdict to
answer; the fake records the marks it was sent; a `similar` candidate in a question without a language is answered
`similar_unavailable`, as the image does. No rule: rule 4. Its own test first.

---

## Part N — Declared values

After V is merged. Tests first: T-2784, T-2791, T-2792, the second half of T-2781, T-2782, in
`scope/register_test.go` and `scope/protect_test.go`.

1. `scope/register.go:185-223`, `declaredName`: a `text` is one word, whole; `given` and `family` one each; no
   call of `canon.Words`. The role of a text is the unknown one, stored as `given`, as 17.2 stores `name`.
2. `:141-146` and `:167-174`: the check of a phone and `digits` go. `declaredValue` (`:260-271`) makes a given
   value, `keyOf(mode, true, "", written)`, for every member **but `emails`**, whose values are as written:
   `keyOf(mode, false, "", written)`. The table of members (`:132-139`) gets one more column for it, with the
   reason in a comment: the member says what the value is. It is the only member so marked.
3. A declared bank account is stored as 17.2's kind `bank_account`, if part 0 found it is not already.
4. `scope/protect.go`: `value` (`:214-241`) looks for the value by the key of the writing and then by that of the
   canonical form, in this order, as 17.2 does (`:226-232`): both from `keyOf` with `f.Given`. It makes a new entry
   under the second when there is a canonical form, and a new entry with `AsWritten` the opposite of what `keyOf` said. A place found by a stored value takes that
   value's token only when `keyOf`, with the nature of that value, gives that value's key (§5.3). What is shown is the writing with its white
   space joined; a canonical form of a part of a person is shown as 17.2 decided. `canon.Shown` for names is no
   longer called.
5. `personNamed` (`:179-203`) and `run` (`:101-143`) are unchanged in what they write.
6. `keyOfKind` (part V) is deleted.
7. `api/openapi/admin.v1.yaml`: the descriptions of §5.9 for `DeclaredName`, `DeclaredPerson` and
   `ProtectResponse.ordinary_left`; `make generate`. `psadmin/people.go` changes only if a refusal it mapped is
   gone.

Verification: `go test ./internal/modules/pseudonymization/{scope,psadmin}/ -count=1`, `make generate-check`.

---

## Part J — The join

After K, V, S, F and N are merged. Tests first, in one commit, failing: T-2785, T-2786, T-2787, the verdict half
of T-2789, T-2797, and T-R280 in `test/repo/kept_out_test.go`.

1. **Candidates.** 17.2 asks two questions: the kinds, with no candidate; then, with no kinds, the verdicts of the
   known and the learnt words that no finding touches. Every name word is a `Known` candidate, as 17.2, also one of
   several words (a name given as one text); there is no stage for whole names, and the `State.Whole` that part I
   declared is deleted. When §5.7 conditions 1 and 2 hold for
   the text, `similar` adds its places to the second question as `Similar` candidates, **under a finding or not**
   (the role of §5.7 needs them). The candidates of a text stay sorted and do not overlap. `Request` gets what
   `similar` and condition 2 need: the state and the catalogue held. `psgateway/cut.go` keeps the mark of a
   candidate, and `memory.go` hashes it.
2. **`Found.Given`** is set from what K's search says of the value a place was found by, and is true for a term
   and false for a match of an expression.
3. **Verdicts.** `Known`: as 17.2. `Similar`: `misspelled` → a name word found with `Misspelled`, which
   `State.Protect` takes for the word `State.Similar` gives **on the state it computes** (a number of the state of
   the question may name another word there): `AliasOf` that number, replaced with the token of that word, reported
   in `ProtectReport.SimilarWords`; with no such word, a new name word. `name` → a name word like a part of a
   finding; `not_a_name` → nothing. A place that was not asked gets none of the three. The code of v0.7 that wrote a
   link (`name` of `scope/protect.go` at v0.7.0) is the model; it now runs on a verdict and not on a guess.
4. **A `person` finding over a declared name** needs no rule of its own: T-2786 proves the one between stages.
5. **With no recognizer configured**: no `Similar` candidate is made, and every name word is replaced, as 17.2.
   **Configured and down**: a call is refused when it has a candidate of either mark.
6. `psadmin/protect.go`: `ordinary_left` counts the `Known` candidates judged `not_a_name`; `protectAnswer` fills
   `similar_words` again; the record `pseudonymization.similar_word` is written as it is (`:142-150`).
   `psadmin/kinds.go`: `similar_languages` (§5.9).
7. `internal/telemetry/`: the counter `pandokos.pseudonymization.verdicts` (§5.9), with its row in the test that
   lists every metric.
8. **The deletions of `canon`** (§4): everything but `NFC`, `Plain`, `Joined` with its tables, `Mode` and
   `compare.go`. The constants of the kinds go to `scope` if 17.2 left them in `canon`. `go build ./...` says what
   still called them; nothing is kept for a caller, the caller is changed.
9. `test/repo/kept_out_test.go`: T-R277 loses its exception; T-R280 as §8.

Commits, in this order, each building: `detect: a name given as one text is judged`, `detect: similar words are judged by
the recognizer`, `admin API: the words left and the languages of similar words`, `telemetry: verdicts`,
`canon: no form of a value is left`, `repo: nothing in the comparison names a kind`.

Verification: `go test ./internal/... -count=1`, `go test ./test/repo/`, and the command of the definition of done
(`git grep … phoneKey|nationalKey|…`) gives nothing outside `planning/` and `docs/history/`.

---

## Part X — The tests outside the module

Side by side; each lane reports the tests of v0.7 and 17.2 it changed, one line each with the reason.

| Lane | Does | Runs |
|---|---|---|
| X1 | T-2798, T-2800, T-2801 (the canary widened). The tests that expected a name given as text to be found word by word, a declared phone to be refused, or capitals added to a declared name: each is changed to the new rule, never deleted without its reason | `go test ./test/pseudonymization/ ./test/personal/ ./test/isolation/ -count=1`, `make test-sdk` |
| X2 | T-2799 on the fixture of T-2773, with the table of §10 written in the test as what is and is not found; T-2802, T-2803, T-2804 against the images. T-2803 generates its sets at run time from lists of invented words in the test, and writes a report, no assertion but that every request was answered | `make previous-binary test-upgrade`, `make test-recognizer` |

T-2799 does not assert that a phone of v0.7 without a prefix meets its international form: that is 17.4. It
asserts that the case is the one §10 names, so that 17.4 finds the test and turns it.

---

## Part D — Documents

Started with the design, finished after J (the names of members and metrics are final then).

1. `docs/requirements/README.md`: PSN-04, PSN-11, PSN-14 as §3, each with "Amended on" and the date of the commit;
   the paragraph at the end of the file that lists the amendments gets its line.
2. `docs/adr/0115-…`: the second section, "What the module does alone": D-1 to D-12 of §7 as decisions, the
   alternatives of the open points M-1 and M-2 under "Alternatives considered", and in "History" that ADR 0103
   (points 2, 5, 6, 7) and ADR 0104 are amended. If part 0 found no ADR 0115, it is written whole, with the
   decisions of 17.2 taken from its sprint.md §7.
3. `docs/adr/0103-…` and `0104-…`: one line each under "History", pointing at 0115. Their text is not rewritten.
4. `docs/operations/pseudonymization.md`: a section "What is found without the recognizer" (the comparison, with
   the examples of §5.1 and §5.2; given values and values as written, with the two dates); `ordinary_left` and
   `similar_words` as they now are; the metric.
5. `docs/operations/pseudonymization-integration.md`: "How to declare a person": pieces or whole, with the three
   nicknames as the example, and **beside it**: without a recognizer, a single word of a name declared as one
   text stays in clear; a declared name that is an ordinary word can be judged not a name, and a term of the policy
   or `others` gives a value with no judgement; a value alone in its member; an e-mail address is compared with every sign; an exact
   scope for the other values where a sign matters (M-1).
6. `docs/reference/admin-api.md`, `metrics.md`: as generated or listed.
7. The limits, in the section the guide already has for them: a name given as one text is not found word by word,
   and without a recognizer a single word of it stays in clear; an address stored by v0.7 is found only with the
   signs it was stored with;
   similar words need a recognizer and a language with lists; a declared value is not checked for its form; a
   declared name can stay in clear on a verdict, with the figures of §5.6.

No document names a sprint, a plan or this design but the ADR's history, and none gives a figure of §11 as a
figure of the product: they are measures of a design. Where the guide states the cost of the verdict it gives the
figures of §5.6 and says so.

Verification: `go test ./test/repo/` (the tests of links and of the documents), `make secrets`.

---

## Part Z — Verification and close

1. Everything of §9, in order, with the output kept.
2. `go test ./... -count=1` with the database; `make test-recognizer`; both canaries; `make generate-check`;
   `make secrets`; `go test ./test/repo/`.
3. `git diff --shortstat` against the start of the sprint, for code and for tests apart: the first must delete
   more than it adds.
4. sprint.md gets its section 13, "As built": the answers of part 0 to §12; every deviation a part declared; the
   lines; the figures of T-2803 and T-2804 with the machine they ran on; what 17.4 must know that §10 does not
   say.
5. The board: `status: done` in sprint.md, the epic's table if this sprint changed what 17.4 does.

The orchestrator then sends the design and the result to the reviewer, who wrote none of it, with one question
first: can any text make a token restore to a value other than the one it replaced?

---

## Decisions after part 0 (2027-01-01)

- **Every similar word goes in the second question**, under a finding or not; only the known and learnt words that
  a finding touches are left out of it. Without this a misspelled name inside a person's finding is never judged.
- **A declared account that the vault holds under `iban`**, the kind v0.7 wrote, with that key, uses that entry
  (`scope/register.go`, one place): a second entry would outlive the erasure of the person (PSN-08).
- **`Form` keeps every number**, not only the decimal digits.
- **The maintainer rejected "a whole declared name is always replaced"** (M-3): a name given as one text is judged
  like any known word (sprint.md §5.6, T-2785, T-2786, T-2798). No setting (M-3b).
