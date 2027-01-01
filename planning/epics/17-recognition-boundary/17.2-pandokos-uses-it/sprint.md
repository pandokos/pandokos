---
id: SPRINT-17.2
title: Pandokos uses it
epic: EPIC-17
release: v1.0
status: done
design: accepted 2027-01-01
---

# Sprint 17.2 — Pandokos uses it

- Epic: [17 — Recognition boundary](../epic.md), section 17.2, which is the authority on scope.
- Implementation plan: [plan.md](plan.md)
- Decided already and not reopened here: the accepted [recognition design](../../../proposals/recognition-design.md)
  ("step n" below), [ADR 0113](../../../../docs/adr/0113-the-recognizer-finds-and-pandokos-replaces.md),
  [ADR 0114](../../../../docs/adr/0114-kinds-their-levels-language-and-country.md),
  [contract version 2](../../../../docs/reference/recognizer-contract.md) and what
  [sprint 17.1](../17.1-the-new-recognizer/sprint.md) built (its §11 and §13).
- Decided by the maintainer for this sprint: PSN-12 is amended here (1,000 MB; 100 ms at the 95th percentile for a
  chat message of 85 characters; the time of 1,500 characters published with no bar). The new image takes the place
  of the old, directories included. Pandokos obeys a verdict without exception. No policy means known values only.
  A policy always lists its kinds.
- Every point of §11 marked **T** was decided in this design, with its reason. The points marked **M** are the
  maintainer's: each is a requirement or costs something that cannot be taken back, and each has the conservative
  choice already taken, so the work does not wait.
- References to code are `file:line` at the commit this branch was cut from; the implementer checks each before
  building on it (plan, rule 5).

## 1. Outcome

Pandokos speaks contract version 2 and finds nothing by itself. A policy lists kinds with the names of the
contract; the recognizer finds them, says what each value is, and judges the name words that a scope already
knows. Language and country reach the recognizer from the tenant, the request or a marker. Tokens carry a label
for each of the nineteen kinds in five languages.

The recognizer of v0.7, its tests, its CI job, and the Go packages that find data are deleted: about **200,000
lines leave the repository** (§4), most of them lists and a vocabulary, against a few thousand written. The new image is the only one: it is built for
two platforms, released, attested, and named in the Compose file and the chart.

`main` works after this sprint for a new installation. For a database carried over from v0.7 it **fails closed**:
protected calls are refused until the policies are written with the new names (§5.4). Sprint 17.4 automates that.

## 2. Scope

### In scope

1. The client of contract version 2, its catalogue, the pin on `digest`, the memory of answers (§5.1, §5.2).
2. Language and country: two settings of the tenant, two members of the direct API, two headers of a model call,
   two attributes of a marker (§5.3).
3. Policies: `kinds` required, with the nineteen names; what is refused when written and when used; the operation
   and the command that list what the installation finds (§5.4).
4. Findings, parts, roles and verdicts turned into tokens (§5.5, §5.6); the labels by kind and language (§5.7).
5. Names of tools and members, metadata headers, the parts of a body that are never changed (§5.8).
6. Migration 0056 (§5.9), the administration API and the configuration (§5.10).
7. The deletions of §4 and the repository test that keeps them out (T-R277).
8. Deploy: Compose, chart, CI, the release workflow, the version the engine reports (§5.11).
9. The amended texts of PSN-02, PSN-03, PSN-11 and PSN-12; ADR 0115; ADR 0114 points 5 and 6 marked as built;
   the page of the contract; the operations guide of the recognizer.

### Not in scope

- How a known value is compared (canonical form, whole words, punctuation), declared people given as one text,
  similar words through `similar` candidates, the tenant's terms: **17.3**. Until then the comparison of known
  values is the one of v0.7 (`canon`, `detect/known.go`), and similar words are off for new words (§5.6).
- `it` and `IT` written for the tenants of v0.7, stored policies translated, the command to run before the
  upgrade, two old values that become one, the dropped columns and checks: **17.4**.
- The published figures measured again, the load repeated, the review, the stability page, ADR 0112: **17.4**.
- A second recognizer, a recognizer without a model, a language or country more.

## 3. Requirements

| ID | What this sprint does |
|---|---|
| PSN-02 | Amended: the kinds are the nineteen of the contract; a policy lists its kinds and a kind the installation cannot find is refused; without a policy only known values are replaced. T-2753, T-2754, T-2767, T-2769 |
| PSN-03 | Amended: personal data is found by the recognizer, all kinds; Pandokos finds by itself only what a scope knows and the tenant's own expressions and terms. T-2758, T-R277 |
| PSN-04 | Unchanged text; the labels by language are added to it. Tokens of v0.7 go on being restored. T-2756, T-2773 |
| PSN-09 | Kept: canonical forms and parts are new personal values in the answers of the recognizer. T-2750, T-2771 |
| PSN-11 | Amended: without a recognizer nothing new is found, also no e-mail address or card number |
| PSN-12 | Amended, text below. T-2774 and the tests of 17.1 that move (T-2741, T-2742) |
| PSN-13 | Kept, and wider: a policy that names what the installation cannot find refuses its calls. T-2754, T-2770 |
| PSN-14 | Kept for values; a known **name word** is judged by the recognizer when there is one (step 5). T-2760, T-2761 |

**PSN-12, amended.** "Personal data is found in free text by a statistical recognizer, for the kinds, languages
and countries its catalogue lists; a policy can protect each of them (PSN-02). The recognizer runs in a separate
container and is optional: without it only known values and the tenant's own rules are replaced. A kind is
*measured* for a language and a country when at least 90 values in 100 are replaced and at most 3 harmless words
in 100 are marked, on texts written by the project; the other kinds are *declared*, with no figure. The recognizer
stays within 1,000 MB and answers a chat message of 85 characters within 100 ms at the 95th percentile, on 2 vCPU
of a machine the release names; the time for 1,500 characters is published beside it, for prose and for text full
of codes, with no bar. The release states the figures by kind, language and country. Neither a text nor a found
value appears in any output of the recognizer (PSN-09). Amended on 2027-01-01."

## 4. What goes

Counted with `git ls-files <path> | xargs cat | wc -l` at the commit this branch was cut from.

| Path | Files | Lines | Note |
|---|---|---|---|
| `recognizer/` (v0.7) | 25 | 62,812 | replaced by `recognizer2/`, renamed |
| `test/recognizer/` but `corpus/` and `coverage/` | 22 | about 3,900 | `corpus/` (9 files, the Italian sets of v0.7) and `coverage/` (1 file, 307 lines) stay: T-2734 reads them (`test/recognizer2/italian_test.go:10`) |
| `internal/modules/pseudonymization/names/` | 12 | 130,026 | lists of names, towns and common words, their generator and notices |
| `internal/modules/pseudonymization/pattern/` | 17 | 2,133 | e-mail, phone, card, IBAN, tax code, VAT |
| `internal/modules/pseudonymization/rules/` | 19 | 1,609 | what a span of the model becomes |
| `internal/modules/pseudonymization/role/` | 3 | 253 | given or family, from the lists |
| `internal/modules/pseudonymization/recognizer/` | — | 1,591, rewritten | the client of version 1 |
| In `detect/` | — | of 7,091, what reads `rules`, `pattern`, `names`: the tie of `Recognize` to `rules` (`pipeline.go:271-283`; its three readings of a text with backslashes stay, ADR 0104 D-30), the second-sign rule (`pipeline.go:582-613`), `checked` (`scan.go:281-289`), `allowKeys` for the six checked kinds (`allow.go:326-340`), their tests and `testdata/` | counted in the as-built section |
| In `scope/` | — | the Italian titles (`protect.go:17-25`), `role.Decide` (`protect.go:162`, `register.go:235`), the guards of similar words on the lists (`similar.go:97-128`) | |
| In `canon/` | — | the particle list in `Words` (`canon.go:143`) | |
| CI job `recognizer` (`ci.yml:706-827`), Makefile targets `recognizer-*` of v0.7 (`Makefile:286-312`), `names-raw` (`Makefile:371`), the fuzz target of the old client (`Makefile:236`, replaced) | | about 170 | |
| `docs/reference/recognizer-contract.md` (version 1) | 1 | — | the page of version 2 takes its name |
| Policy members `ordinary_words`, `labels`; request member `detect`; configuration key `model_digest` | | | §5.4, §5.10 |

`experiments/` is not product: what imports a deleted package there (`experiments/pseudonymization/presidio/b`,
`experiments/pseudonymization/kinds/known`) is deleted with it if it does not build, and the as-built section says so.

**What stays on purpose, and goes in 17.3.** `canon` still knows how a phone, a tax code, an IBAN, a card and a
VAT number are written (`canon.go:56-115`, `168-382`), and `detect/known.go:62-79` cuts candidates with it. That
code finds nothing: it compares a text with a value somebody gave. It is still knowledge of forms in the binary,
and the Italian phone prefix is in it (`canon.go:98-115`). Step 1 replaces it with one comparison for every kind;
the epic puts that in 17.3. T-R277 names `canon` as its one exception, and 17.3 empties the exception.

## 5. Design

### 5.1 One question, one answer

Everything Pandokos asks the recognizer is one type. Package `internal/modules/pseudonymization/recognizer`:

```go
type Question struct {
	Texts      []string
	Kinds      []string      // names of the contract; empty asks for verdicts alone
	Language   string        // "" for none
	Country    string        // "" for none
	Candidates [][]Candidate // nil, or as long as Texts
}
type Candidate struct{ Start, End int }       // byte offsets; 17.2 sends `known` alone, 17.3 adds the mark
type Finding struct {
	Start, End int                            // byte offsets
	Kind       string
	Canonical  string                         // "" when the recognizer gave none
	Parts      []Part                         // of a person
}
type Part struct {
	Start, End int
	Role       Role                           // Given, Family, Name, Title
	Canonical  string
}
type Verdict uint8                            // VerdictName, VerdictMisspelled, VerdictNotAName
type Result struct {
	Findings []Finding
	Verdicts []Verdict                        // as many as the candidates of the text
}
type Answer struct {
	Digest  string
	Results []Result
}
type Catalogue struct {
	Digest    string
	Languages map[string]Language             // Roles, Similar
	Countries []string
	Kinds     map[string]KindInfo             // Measured []Pair; Countries []string, nil for a kind that is not national
	Limits    Limits
}

func (c *Client) Ask(ctx context.Context, q Question, options ...AskOption) (Answer, error) // one request, never retried, never divided; WithRequestID as today
func (c *Client) Info(ctx context.Context) (Catalogue, error)
func (c *Client) Catalogue() (Catalogue, bool)                       // the last one read; false before the first
```

- **Positions.** The contract counts code points; the client turns them into byte offsets, as the client of
  version 1 did, and the rest of Pandokos never sees a code point.
- **An answer is checked before it is used.** As many results as texts; findings sorted, not overlapping, inside
  the text; `kind` one of those asked; parts sorted, inside their finding, with a known role, only on `person`;
  as many verdicts as candidates, none when there were none; `digest` of the form `sha256:` and 64 digits; the
  body within 4 MiB (`contract.go:17`). Anything else is `invalid_response`, and nothing of the answer is used.
- **Nothing of a request or an answer is in an error or a log line**, as today (`errors.go`). An error of the
  contract can carry `value`, the name the recognizer did not know: the client drops it.
- **Time.** `timeout_ms` is what is left of the call and of `request_timeout`, less the margin of 200 ms
  (`client.go:241-244`), as today.

**Outcomes.** The words of the metric `pandokos.recognizer.requests` (`internal/telemetry/recognizer.go:15`):

| Outcome | When | A protected call |
|---|---|---|
| `ok` | | goes on |
| `too_large`, `timeout`, `unavailable`, `overloaded`, `blocked`, `invalid_response` | as in v0.7 | refused |
| `contract_mismatch` | `/v2/info` is not there (a recognizer of v0.7 answers 404), or `contract` is not `2.x` | refused, as unavailable |
| `digest_mismatch` (was `model_mismatch`) | a pin is set and another digest answered | refused; the answer is not used |
| `refused` (new) | `unknown_kind`, `unknown_language`, `unknown_country`, `country_required`, `similar_unavailable`, `invalid_request` | refused; the catalogue held is dropped and read again |

`refused` should not happen: Pandokos checks a question against the catalogue before it asks (§5.4). It happens
when the recognizer was replaced by one with other modules between two probes. The call fails closed and the next
one sees the new catalogue.

**The catalogue** is read at start, by the probe every 30 s (`cmd/pandokos/serve_pseudonymization.go:88-104`),
and again whenever an answer carries another digest than the one held. The last one read is kept while the
recognizer is down: it is what a policy is checked against (§5.4). The probe logs `recognizer available` and
`recognizer unavailable` as today, and `recognizer changed` with the two digests, which are not secrets.

**The pin.** `pseudonymization.recognizer.digest` replaces `model_digest` (§5.10): when set, it is the only
`digest` accepted, in the catalogue and in every answer.

### 5.2 Long texts, time, and what is remembered

The wrapper of v0.7 stays as it is built (`psgateway/recognize.go`, `cut.go`, `memory.go`): it is what answers the
limits of the new contract, and no new mechanism is added.

- **A text is cut by Pandokos, not by the recognizer's limit.** Parts of at most 3,000 characters that share 200
  (`cut.go:13-25`), asked in batches of at most 3,000 characters and 256 texts, one batch after the other, in the
  turn of the tenant (`recognize.go:147-206`). So a request never comes near the 20,000 characters of the contract,
  and the direct API keeps its 60,000 characters a call (`psadmin/protect.go:26`) and 20,000 a text.
- **A call that runs out of time is refused, and made again it gets further.** Each batch is remembered as it is
  answered; no batch is started that cannot end in time (`recognize.go:158-161`). This is the answer to "20 s of
  Pandokos against 30 s of the recognizer": `protect_timeout` stays 20 s by default (1 s to 120 s,
  `internal/config/pseudonymization.go:73`), `request_timeout` 10 s. With the times of 17.1 §13 on 2 CPUs, 14,000
  new characters of prose with every kind need from 11 to 20 s: the first call may be refused with
  `protection_unavailable` and the second passes. An installation that sends long new texts raises
  `protect_timeout`. T-2776 publishes the figure; there is no bar.
- **Joining the parts** (`cut.go:95-129`, same rule, findings instead of spans). A finding at a cut is taken from
  the part that holds it whole with something around it. Two findings of two parts that still overlap become one:
  the ends of both, and the kind and parts of the longer; the canonical form only when it still covers the whole.
  Two persons keep the words of both. A person and another kind become that other kind, whose whole span is
  replaced: of a person only the parts are. *Corrected on 2027-01-01, while building.* A candidate is sent in every part that holds
  it whole; of two verdicts on one word, `name` wins: the one that protects.
- **What is remembered** is the answer to one question about one part: the key is an HMAC, under a key made when
  the process starts, of tenant, `digest`, language, country, the kinds sorted, the candidates and the text
  (`memory.go:241-361` has tenant, model digest and text today). An entry holds places, kinds, roles, verdicts and,
  new, **canonical forms, which are characters of personal values**. v0.7 holds no character there. To keep that
  true in substance, an entry is sealed with AES-256-GCM under a key derived, by a second HMAC, from the same
  question: who reads the memory without the text opens nothing. 64 MiB and one hour as today
  (`recognize.go:14-18`); emptied when the digest changes.

*Corrected on 2027-01-01, while building: the candidates do not travel in the question that looks for values (§5.6),
so the entry of that question is keyed by the text and stays good whatever the scope learns. With the candidates in it,
each word learnt made it a question never asked, and a call made again took as long as the first (T-2776: 14,000
characters, 13.6 s and then 13.9 s).*

### 5.3 Language and country

`language` is two lower-case letters, `country` two capitals. Each is optional at every level, and the nearest
to the text wins (step 4):

| Level | Where | Refused when |
|---|---|---|
| Tenant | `pseudonymization_settings.language`, `.country`; members `language`, `country` of the settings, `null` clears | see below |
| Direct API | members `language`, `country` of the request of `protect` | `400 invalid_request` naming the member |
| Model call | headers `X-Pandokos-Language`, `X-Pandokos-Country`, read and removed where `X-Pandokos-Scope` is (`llmgateway/gateway/protect.go:20-25`, `62-63`) | `invalid_request` naming the header; a header given twice is joined and so invalid |
| Part of a text | `<<pandokos:CODE:protect language=it country=IT>>` … `<<pandokos:CODE:end>>` | `content_not_protectable`, reason `marker`, as a marker without its other one (`psgateway/protect.go:116-150`) |

- **The marker.** After `protect` come none, one or both of ` language=xx` and ` country=XX`, each once, in either
  order, each after exactly one space; then `>>`. Anything else between `<<pandokos:CODE:protect` and `>>` makes
  the marker malformed. Attributes are read where markers are read: under `analyse: marked`.
- **Where a value is checked.** The form, always. Against the catalogue held, when there is one: a language or a
  country the recognizer does not list is refused at the place that gave it. With a recognizer configured and no
  catalogue yet, the settings answer `503 recognizer_unavailable`; a call is refused as for any recognizer that is
  down. With no recognizer configured only the form is checked: the values then choose the labels and nothing else.
- **A text with its own pair is asked separately.** The parts of a call are grouped by language and country, and
  each group is a question of its own.
- **The labels follow the language of the call** (tenant, then request), not of a marker: one call writes one
  vocabulary, and a value has one token in it. This keeps decision D-16 of ADR 0104.
- **A tenant without language and country** gets the model and the international rules: every role is `name`, so
  every name word is written `NAME`; no title is known; phones are found by the rule only with `+`; no national
  code has its own kind. This is what a new tenant gets until it sets the two values, and what a tenant of v0.7
  gets on `main` until 17.4 writes `it` and `IT`. It works, with less.
- `register`, `restore` and `check` take neither value: a token is read in every language.

### 5.4 Policies

- **`kinds` is required.** A policy without it is refused (`400 invalid_request`, member `kinds`); `policy.Normalize` no longer
  reads a missing list as all (`policy/policy.go:62-63`). An empty list is a policy: known values and the tenant's
  expressions and terms.
- **The names are those of the contract.** `name` and `iban` are unknown kinds like any other misspelling.
- **Written, a kind is refused** (`400 invalid_request`, member `kinds[i]`) when the catalogue held does not list it, when Pandokos
  has no label for it (§5.7), or when it is national (`countries` in the catalogue) and the tenant has no country.
  A national kind that the tenant's country does not have (`vat` for `US`) is accepted: there is nothing to find,
  and the catalogue says so (decision B of step 6).
- **Written while the recognizer is down**, a policy is checked against the catalogue last read. If none was read
  since the process started: `503 recognizer_unavailable`. With no recognizer configured and a kind listed:
  `409 recognizer_not_configured`, as today (`psadmin/policies.go:110-111`).
- **`ordinary_words` and `labels` leave the policy.** The verdict replaces the first (§5.6), the language the
  second (§5.7). They are refused as any unknown member. The columns stay until 17.4.
- **`address` no longer needs `name`** (`policy/validate.go:287`): the recognizer finds an address by itself.
- **Used, a policy is checked again**, by one function, before anything is asked:

  ```go
  // Installation is what is known of the recognizer when a policy is checked.
  type Installation struct {
  	Configured, Held bool
  	Kinds            map[string]bool // the kinds of the catalogue held; true for a national one
  }
  // Usable says why the policy cannot be applied now: "" when it can.
  func Usable(p *Compiled, in Installation, country string) (reason string)
  ```

  | Reason | When | Model call | Direct API |
  |---|---|---|---|
  | `recognizer_not_configured` | kinds listed, no recognizer | `protection_unavailable` | `409 recognizer_not_configured` |
  | `recognizer_unavailable` | kinds listed, no catalogue held | `protection_unavailable` | `503 recognizer_unavailable` |
  | `kind_unknown` | a kind is not in the catalogue, or has no label | `protection_unavailable` | `409 policy_unusable` |
  | `country_required` | a national kind, and no country at any level | `protection_unavailable` | `409 policy_unusable` |
  | `label_reserved` | a custom label of the policy is now a reserved one (§5.7) | `protection_unavailable` | `409 policy_unusable` |

  Nothing is forwarded, nothing is written, and the reason is in the metric and the record of the call, never a
  value. **This one check is what makes a stored policy of v0.7 fail closed**: `name` and `iban` are not in the
  catalogue. No kind is dropped silently and no policy is read as another.
- **Without a policy** the direct API replaces what the scope knows and nothing else: `policy.Baseline()` has no
  kinds (`policy/compile.go:76-77`, `psadmin/protect.go:185-186`). The member `detect` is removed
  (`psadmin/protect.go:90-99`). A model call without a policy is not protected, as today (`gateway.go:132-184`).
- **Protects less.** `policy.Weaker` compares no policy as no kinds (`policy/weaker.go:19`). Before comparing it
  reads `name` as `person` and `iban` as `bank_account`, from one table `policy.Renamed` that 17.4 uses to
  translate: writing a policy of v0.7 again with the new names is not a weakening. Replacing `tax_code` with
  `id_code` counts as one, although it protects more: the function compares names, and the permission covers it.
- **What the installation finds.** `GET /v1/tenants/{tenant}/pseudonymization/kinds` (§5.10) and
  `pandokos pseudonymization kinds`: the catalogue held, and for each kind whether this tenant can list it.

### 5.5 From findings to tokens

Order in a text: what the scope knows that is no name word; the tenant's expressions and terms; the findings of
the recognizer; the known name words the recognizer judged. Containment between stages and the allow list are
those of v0.7 (ADR 0104, D-14 and D-15).

- **A known value wins, on its own span.** Where a finding overlaps a known value that is no name, the known value
  keeps its token and the finding gives way there (step 6, "who decides"); what is left of the finding outside that
  span is still replaced, as a part, as v0.7 does with a partial overlap. So "Via Roma 3", known, inside "Via Roma
  3, 20100 Milano", found, leaves no "20100 Milano" in the text. *Corrected on 2027-01-01, while building: the first
  text discarded the whole finding.* A known value is therefore not taken by a finding that contains it, which is
  the one exception to D-14 of ADR 0104.
- **A finding becomes a value of its kind.** Its key is computed as today from the canonical form when the
  recognizer gave one, else from the text: `scope.Found` gets a member `Canonical` (`scope/scope.go:116-124`). So
  a phone written in two ways is one token when the recognizer read both. What is restored is the text as written,
  or the normalized form, as the scope says.
- **The kinds in the vault are those of the contract**, with three differences that keep v0.7 readable:
  `name` stays the kind of a name word (a `person` finding is made of them); `iban`, `text` and `other` stay as
  they are. A bank account found from now on is `bank_account`, with its own label and numbers; an `iban` of v0.7
  is still known, found and restored as `<IBAN_n>`, and no new one is created. Whether the two become one value
  is 17.4.
- The allow list compares as written from now on, for every kind (`detect/allow.go:326-340` goes).

### 5.6 Names, roles and verdicts

- **A `person` finding is one token of a person**, made of its parts. A part is one name word: `given` and `name`
  are written `NAME`, `family` is written `SURNAME`, in the language of the call. A `title` part stays in clear,
  and so does what is in no part (initials, signs). Parts with only white space between them are one run, and one
  token; anything else between two parts ends the run.
- **A part is looked up whole**, by its key ("De Luca" is one word, as the recognizer says). A part that the scope
  does not know whole, and that is made only of words it knows, takes those words. Otherwise it is a new word. The
  canonical form of a part is what is shown in the normalized mode.
- **The role is the one of the first time.** The vault keeps `given` or `family` (`0041_pseudonymization.sql:92`);
  `name` is stored as `given`. Only a declaration changes a role, as today.
- **Known name words are candidates.** Pandokos finds the words a scope knows, on word boundaries as today
  (`detect/known.go:158`), and sends their places with the question. `name`: the word is replaced with its own
  token, inside or outside a person. `not_a_name`: the word is left, and what the recognizer found at that place
  holds. Candidates travel even when the policy does not list `person`, and with `kinds` empty.
- **A word learnt in this call is known in this call.** When the first answers created name words that occur
  elsewhere in the texts outside any finding, those places are asked once more, with `kinds` empty. There is no
  third time: a verdict creates no word.
  *Corrected on 2027-01-01, while building: two questions, and not the words learnt alone in the second. The first has
  the kinds and no candidate. The second has `kinds` empty and, as candidates, the words known before and those learnt
  now, where no finding of the first touches them, for the texts that have one; with none there is no second question.
  A word inside a finding gets no verdict: the finding holds, or the known value takes its span (§5.5). The cost: a new
  text with a known word that the model did not find is read twice. The gain: nothing already asked is asked again.*
- **Without a recognizer configured** no verdict exists, and every occurrence of a known name word is replaced
  (step 7). With one configured and down, a call that has a candidate is refused.
- **Declared names.** `given` and `family` are each one word, whole. A name given as `text` is divided at white
  space, and a part that ends with an apostrophe goes with the next (`canon.go:143` without the list); each word
  is `NAME`. Pandokos no longer guesses a role (`scope/register.go:235`). **This is weaker than v0.7 for one
  case**: "Paolo De Luca" given as one text makes "De" a known word. With a recognizer its verdict decides each
  occurrence; without one, every "De" of a text is replaced. 17.3 replaces this rule (a person given as one text).
- **Similar words** (`scope/similar.go`) were guarded by the lists. Without the lists nothing guards them, so no
  new word is taken for a known one in this sprint; links already stored go on restoring. The setting stays and is
  accepted. 17.3 builds it again on `similar` candidates.

### 5.7 Labels

The table of step 3 is the table of `token` (`token/token.go:60-81`): 21 rows (the nineteen kinds, with `person`
written as the person, the given name and the family name) by five languages, 87 different words, none for two
kinds (checked). `IBAN`, `TEXT` and `TESTO` stay reserved and read. `token.Language` takes the five codes; a
language without a column, or none, writes English.

| Kind | en | it | fr | de | es |
|---|---|---|---|---|---|
| `person` | PERSON | PERSONA | PERSONNE | PERSON | PERSONA |
| given name, or unknown | NAME | NOME | PRENOM | VORNAME | NOMBRE |
| family name | SURNAME | COGNOME | NOM | NACHNAME | APELLIDO |
| `address` | ADDRESS | INDIRIZZO | ADRESSE | ADRESSE | DIRECCION |
| `place` | PLACE | LUOGO | LIEU | ORT | LUGAR |
| `email` | EMAIL | EMAIL | EMAIL | EMAIL | EMAIL |
| `phone` | PHONE | TELEFONO | TELEPHONE | TELEFON | TELEFONO |
| `card` | CARD | CARTA | CARTE | KARTE | TARJETA |
| `bank_account` | BANKACCOUNT | CONTO | COMPTE | KONTO | CUENTA |
| `tax_code` | TAXCODE | CODICEFISCALE | NUMEROFISCAL | STEUERNUMMER | NUMEROFISCAL |
| `vat` | VAT | PARTITAIVA | TVA | USTID | IVA |
| `identity_document` | DOCUMENT | DOCUMENTO | DOCUMENT | AUSWEIS | DOCUMENTO |
| `id_code` | IDCODE | CODICE | CODE | KENNZAHL | CODIGO |
| `date` | DATE | DATA | DATE | DATUM | FECHA |
| `organization` | ORGANIZATION | ORGANIZZAZIONE | ORGANISATION | ORGANISATION | ORGANIZACION |
| `account` | ACCOUNT | UTENZA | IDENTIFIANT | KENNUNG | USUARIO |
| `secret` | SECRET | SEGRETO | SECRET | GEHEIMNIS | SECRETO |
| `network_address` | NETADDRESS | INDIRIZZORETE | ADRESSERESEAU | NETZADRESSE | DIRECCIONRED |
| `url` | URL | URL | URL | URL | URL |
| `coordinates` | COORDINATES | COORDINATE | COORDONNEES | KOORDINATEN | COORDENADAS |
| `vehicle` | VEHICLE | VEICOLO | VEHICULE | FAHRZEUG | VEHICULO |

**Seventy words become reserved that a tenant of v0.7 could use as a label of its own** (`CODE`, `DATE`, `DATA`,
`URL`, `ACCOUNT`, `SECRET`, `DOCUMENT`, `PLACE`, `ORT`, `CONTO` and sixty more). The design did not see this. A
value of the tenant's label `CODE` and a French `id_code` would both be `<CODE_1>`, from two series of numbers.
This sprint refuses such a label when a policy is written (the rule exists: a label must not be reserved,
`policy/validate.go`) and refuses the calls of a stored policy that has one (§5.4, `label_reserved`). What to
do with values already stored under such a label is **M-3**, for 17.4.

The labels of French, German and Spanish were not reviewed by native speakers (issues 266 to 269). A label can be
changed before 1.0 and not after: a stored token must go on being read.

### 5.8 What cannot be replaced

Three things of a model call are read and never changed: the names of participants (`Identifiers`), the parts of a
body that are kept as they are (`Searched`), and the values of metadata headers, which go to the usage record and not
to the provider (`llmgateway/gateway/protect.go:65-67`). In v0.7 a call is refused when one of them holds a known
value or something the Go patterns, expressions and terms find (`psgateway/protect.go:360-408`), and a name also when
it is of the lists (`410-433`).

*Corrected on 2027-01-01, while building: this section, M-5 and the design (step 7) said that the names of tools and of
their members are identifiers too. They are not, in v0.7 neither: the only identifiers the families give are the names
of participants (`llmgateway/family/text.go`, `ruleParticipant`). The names of tools, of functions and of their
members, and ids such as `tool_call_id`, are never read and go to the provider as they are; a term does not help.*

**From this sprint only what is certain refuses there**: a value the scope knows; what an expression or a term of
the tenant finds; and, in kept parts and metadata values, a finding of the recognizer that a **rule verified**, that
is one with `canonical`. What only the model says is not certain, and refuses nothing.

The design moved the check of identifiers to the recognizer (step 7), and said nothing of the other two. It was
measured (§11). A false finding in a text that is replaced costs one token; in a place that cannot be replaced it
costs the call, every time that place comes back. Asked about a name of a tool alone, the model marks 3 harmless
English names in 100 written as words, 24 as they are written, and 18 Italian ones; a call with thirty names would
be refused six times in ten. Asked about an identifier-like value alone, it marks 65 UUIDs in 100 and 95 timestamps
in 100 as phones. Verified findings are another thing: 1 UUID in 200, no timestamp, and one random number of 10 to
13 digits in ten, about the share that passes the check digit of a card. v0.7 refused on checked patterns in the
same way, so this keeps what it did.

- **Kept parts and metadata values are texts of the question** the call asks anyway, with the same kinds, language
  and country: no question of their own, and nothing new to remember. With no kinds in the policy nothing is asked.
  Of their findings only those with `canonical` count, and each refuses the call; the others are dropped.
- **`identifiers()` (`psgateway/protect.go:410-433`) is deleted** with the lists it read. `firstValue` (`:401-408`)
  stays, with the stages that are left: known values, expressions, terms.
- **The name of a participant** (`messages[].name`) is usually a person. It is sent with the kept parts, and there a
  finding refuses when a rule verified it or when it is a `person`; an unverified one of another kind does not, since
  participants are often numbers. A policy that allows a name lets it pass, as everywhere. *Added on 2027-01-01, while
  building: without it the name of an undeclared person reached the provider in the one field made for it, where v0.7
  refused.*
- **M-5 is withdrawn** (2027-01-01): nothing is lost against v0.7 on the names of tools, which v0.7 did not read.
- **A known name word in the name of a participant refuses, and no verdict is asked.** Measured on identifiers: on a
  known word inside one the verdict is `name` 48 times in 48, and also 12 times in 12 where the word is an ordinary one
  (`mark_as_read`). The question would cost a request and change nothing. So a scope that knows a person called Mark
  refuses a participant called `mark_bot`.
- Under `analyse: marked` the identifiers are still searched for known values, and `Searched` is not, as today
  (`psgateway/protect.go:148`).

### 5.9 Migration 0056

`internal/modules/pseudonymization/migrations/sql/0056_recognition_kinds.sql`. It widens three checks and adds two
columns. It only widens: every row of v0.7 stays valid, and nothing is dropped or rewritten. **It declares its own
version**, as `0045` did: a binary of v0.7 must not run beside one of 1.0 (it cannot read a scope that holds a
value of a new kind, and it speaks version 1 to a recognizer that answers 404). The upgrade is stop, migrate,
start; the traffic test reads the header and does so (ADR 0082). This is **M-1**.

```sql
-- pandokos:compatible-from 56
-- The kinds of personal data are those of the recognizer's contract, version 2, and a tenant has a language and a
-- country. The checks are widened and nothing is rewritten: the kinds, settings and labels of v0.7 stay valid until
-- the upgrade translates them. Not compatible with an earlier binary, which cannot read a value of a new kind.

ALTER TABLE pandokos.pseudonymization_settings
    ADD COLUMN language text
        CONSTRAINT pseudonymization_settings_language_format CHECK (language ~ '^[a-z]{2}$'),
    ADD COLUMN country text
        CONSTRAINT pseudonymization_settings_country_format CHECK (country ~ '^[A-Z]{2}$');
GRANT UPDATE (language, country) ON pandokos.pseudonymization_settings TO pandokos_admin;

ALTER TABLE pandokos.pseudonymization_policy
    DROP CONSTRAINT pseudonymization_policy_kinds_valid,
    ADD CONSTRAINT pseudonymization_policy_kinds_valid CHECK (kinds <@ ARRAY[
        'person', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
        'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address', 'url',
        'coordinates', 'vehicle',
        'name', 'iban']::text[]);  -- the last two are of v0.7: stored, never written again

ALTER TABLE pandokos.pseudonymization_entry
    DROP CONSTRAINT pseudonymization_entry_kind_valid,
    ADD CONSTRAINT pseudonymization_entry_kind_valid CHECK (kind IN (
        'name', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
        'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address', 'url',
        'coordinates', 'vehicle',
        'iban', 'text', 'other'));

ALTER TABLE pandokos.pseudonymization_counter
    DROP CONSTRAINT pseudonymization_counter_series_format,
    ADD CONSTRAINT pseudonymization_counter_series_format
        CHECK (series ~ '^([a-z_]{2,24}|other:[A-Z]{2,16})$');  -- identity_document has 17 letters
```

- The gateway reads the two columns with the right it has (`0043_pseudonymization_gateway.sql:65`); the worker
  needs nothing more. The query `AppliedPolicy` returns them with the policy, in the one statement it is
  (`psstore/policy.go:222-247`), so a call reads them with no further query and they live as long as the policy
  does in the memory of the gateway (30 s, `gateway.go:21`).
- `ordinary_words` and `labels` keep their columns, defaults and checks; nothing writes or reads them. 17.4 drops
  them with the old names.
- The token check of the restoration record (`0055_restoration_tokens.sql`) takes any label of 2 to 16 capitals:
  unchanged.
- The implementer copies the two lists from the contract and the as-built check of `0041` and `0042`, and T-R279
  holds them equal to the table of §5.7.

### 5.10 The administration API and the configuration

`api/openapi/admin.v1.yaml`:

| Schema | Change |
|---|---|
| `PseudonymizationPolicyKind` (`:11123`) | the nineteen names |
| `PseudonymizationPolicyRequest` (`:11165`) | `kinds` in `required`; `ordinary_words`, `labels` removed; the description of `kinds` says: required, an empty list means known values and the tenant's rules only |
| `PseudonymizationPolicy` (`:11147`) | `ordinary_words`, `labels` removed; `kinds` is an array of strings (a stored policy of v0.7 may hold `name` or `iban`); new `usable: boolean` and `unusable_reason` (the reasons of §5.4), computed when read |
| `PseudonymizationOrdinaryWords`, `PseudonymizationLabels`, `PseudonymizationDetect` | removed |
| `PseudonymizationKind` (`:11122`, counts of `protect`) | the kinds of the vault (§5.9) |
| `ProtectRequest` (`:11272`) | `detect` removed; `language` (`^[a-z]{2}$`), `country` (`^[A-Z]{2}$`) added |
| `PseudonymizationSettings`, `…Update` (`:11497`, `:11525`) | `language`, `country`: a string or `null` |
| `VaultValue.token` (`:11204`) | the description names the language of the labels no more |
| new `PseudonymizationCatalogue` | below |

```yaml
  /v1/tenants/{tenant}/pseudonymization/kinds:
    get:
      operationId: getPseudonymizationKinds
      summary: List the kinds of personal data this installation finds
      x-pandokos-permission: pseudonymization:manage
      # 200 PseudonymizationCatalogue; 400, 401, 403, 404, 500 as the settings
PseudonymizationCatalogue:
  type: object
  additionalProperties: false
  required: [recognizer, languages, countries, kinds]
  properties:
    recognizer: {type: string, enum: [not_configured, unavailable, available]}
    digest: {type: string, description: 'The identity of the recognizer; absent when none was read.'}
    languages: {type: array, items: {type: string}}
    countries: {type: array, items: {type: string}}
    kinds:
      type: array
      items:
        type: object
        additionalProperties: false
        required: [kind, level, listable]
        properties:
          kind: {type: string}
          level: {type: string, enum: [measured, declared]}
          measured: {type: array, items: {type: string}, description: 'Pairs as it-IT.'}
          countries: {type: array, items: {type: string}, description: 'Of a national kind: where it exists.'}
          listable: {type: boolean, description: 'Whether a policy of this tenant can list it now.'}
```

Without a recognizer configured the answer is `200` with `not_configured` and empty lists: it is the truth about
the installation. The permission is the one of the settings.

Problem codes: none is new. `policy_unusable`, `recognizer_not_configured`, `recognizer_unavailable`,
`recognizer_timeout`, `recognizer_too_large` exist (`psadmin/errors.go:46-51`, and `unusable()` above them). Codes of a model call: none is new
(`llmgateway/gateway/protect.go:131-138`).

Declarative documents (`psdeclare/sections.go:42-44`): `kinds` required; `ordinary_words` and `labels` are
refused like any unknown key; the tenant's `language` and `country` are members of the settings section where it
has one, else the implementer reports it and the maintainer decides where they go.

Configuration (`internal/config/pseudonymization.go`):

| Key | Change |
|---|---|
| `pseudonymization.recognizer.digest` | new: "When set, the only recognizer accepted: sha256: and 64 hexadecimal digits" |
| `pseudonymization.recognizer.model_digest` (`:126`) | removed, and refused at start by `internal/config/removed.go` with the name of the new key |
| every other key, and every `PANDOKOS_PSEUDONYMIZATION_*` variable | unchanged |

Telemetry: the stages of `internal/telemetry/pseudonymization.go:35` become `known`, `custom`, `term`,
`recognizer`, `allowed` (`pattern` and `ordinary_left` go); the outcomes are those of §5.1; the reasons of §5.4 are
values of the existing reason of a refusal. No value, kind by kind or otherwise, is a label of a metric.

### 5.11 Deploy

- **Directories.** `git mv recognizer2 recognizer` and `git mv test/recognizer2 test/recognizer`, after the old
  ones are deleted (but `test/recognizer/corpus` and `coverage`). The build tag is `recognizer`; the variables are
  `PANDOKOS_TEST_RECOGNIZER_IMAGE`, `PANDOKOS_TEST_TEXTS`, `PANDOKOS_TEST_BUDGET`; the targets are
  `recognizer-model`, `-deps`, `-image`, `-texts`, `-measure`, `-budget` and `test-recognizer`; the local image is
  `pandokos-recognizer:local`. No name holds a `2` any more (T-R277).
- **The version the engine reports is the release, `1.0.0`**, not `2.0.0`. T-R266 wants the recognizer to name the
  newest release page (`test/repo/release_test.go:281-282`), which is `docs/releases/v1.0.0.md`. The image is
  published with Pandokos under one tag, so one number is the honest one; `contract` says `2.0`. One line of
  `recognizer/app/server.py`, the page of the contract, and the tests of 17.1 that read it. The `digest` changes
  with it, as with any change of the code.
- **The page of the contract.** `docs/reference/recognizer-contract-v2.md` takes the name
  `recognizer-contract.md`; version 1 is in the history of the repository and in the reference of v0.7.
- **Compose** (`deploy/compose/recognizer/compose.yaml`): `mem_limit: 1000m`. Nothing else changes: the listeners
  and the health check are those of v0.7.
- **Chart** (`deploy/helm/pandokos/values.yaml:36-44`): memory request and limit `1000Mi`; the CPU request stays
  1 with no limit (T-5); the comment names the variables of the new server (`RECOGNIZER_THREADS`,
  `RECOGNIZER_QUEUE`), and `values.schema.json`, the README of the chart and `ci/recognizer.yaml` follow.
- **CI** (`.github/workflows/ci.yml`): the job `recognizer` of v0.7 (`:706-827`) is deleted; the job `recognizer2`
  (`:828-`) takes its name, its cache scope and its artifact names, builds `linux/arm64` as well in the group
  `image`, and runs the Compose tests of the recognizer that the old job ran (`:797-802`).
- **Release** (`.github/workflows/release.yml`): the paths are already `recognizer/Dockerfile` and
  `recognizer/model.lock`; the image is built for two platforms, signed, and its SBOM attested as today
  (`:138-268`). The step "Verify the model of the recognizer" (`:346-362`) reads the model the new image reports.
  `scheduled.yml:194-207` scans the newest released image and needs no change.
- **The lists** are taken by sum from the archive `recognizer-lists-1` (17.1, O-1). Part R checks that the
  release and its asset are there before it builds on them: `gh release view recognizer-lists-1`.
- **Mixed versions during a deploy.** Pandokos 1.0 with a recognizer of v0.7: `contract_mismatch`, calls that need
  it refused, a log line that says which contract answered. Pandokos of v0.7 with the new recognizer: 404 on
  `/v1/info`, which v0.7 treats as unavailable. Neither sends a text in clear. Both images are upgraded together,
  as the design says.

## 6. Security

- **Fail closed, in one place.** `policy.Usable` runs before a question is built; an answer is validated whole
  before a finding of it is used; an error of the recognizer never becomes "nothing found". A call that is refused
  forwards nothing and writes nothing.
- **Tenants.** The memory of answers is keyed and sealed by tenant (§5.2); language and country are columns of a
  table under row-level security, read in the statement that reads the policy; the turns at the recognizer stay
  per tenant. T-2772.
- **Values.** New places a value could appear, each with a test: `canonical` and the parts (T-2750, T-2771); the
  `value` of an error of the contract (T-2747); a header or an attribute that is refused (the refusal names the
  header, never what it held: a caller may have put a name there); `unusable_reason` (a fixed word).
- **Egress.** The client keeps the transport of `egress.Guard.Recognizer`, no redirect, and the size limits
  (`client.go:158-167`, `295`). The two new headers are removed before a call is forwarded, also when no policy
  applies (T-2770).
- **Nothing finds data in the binary**, so nothing in it can disagree with the recognizer on what a value is.
  T-R277.

## 7. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | One question type, one client method; the wrapper of v0.7 cuts, batches, remembers | The limits of the contract are met by code that exists and is tested |
| D-2 | The memory keys on the whole question and seals each entry under a key made from it | Canonical forms are characters; v0.7 promised none in memory |
| D-3 | A policy is checked when written and again when used, by one function; a stored policy of v0.7 is refused by it | No special case for the old names; fail closed |
| D-4 | `ordinary_words`, `labels`, `detect` and `model_digest` are removed, not deprecated | 1.0 is the release that removes; each has one replacement |
| D-5 | Labels follow the language of the call, never of a marker | One vocabulary a call; ADR 0104 D-16 |
| D-6 | The vault keeps `name`, `iban`, `text`, `other`; new kinds are added beside them | Nothing stored is rewritten; tokens of v0.7 stay unambiguous |
| D-7 | The key of a found value comes from the canonical form when there is one | Two writings, one token; the comparison of known values itself is 17.3 |
| D-8 | Where nothing can be replaced, a known value, a rule of the tenant or a finding verified by a rule (`canonical`) refuses; what only the model says does not, and identifiers are not sent | Measured: the model's findings there would refuse most calls with tools or identifiers; the verified ones keep what the checked patterns of v0.7 did (§11, M-5) |
| D-9 | Pandokos no longer guesses a role or joins a particle | Both needed a list; 17.3 gives declared names their rule |
| D-10 | Migration 0056 does not roll | Two versions cannot share a scope |
| D-11 | The engine reports the version of the release | One number for two images published together; the test of the release stays as it is |
| D-12 | No new error code, for the API or for a model call | The existing ones say it; the reason is in the record |
| D-13 | One fake recognizer for the tests, which finds what a test told it to | A fake with rules would be the deleted code again |

## 8. Tests

IDs continue from T-2744 and T-R276. Tests first: plan, rule 2.

### Unit (Go, no database)

| ID | Test |
|---|---|
| T-2745 | Client: the body of a request, member by member; no `language`, `country` or `candidates` when there is none; `timeout_ms` from what is left; the two paths |
| T-2746 | Client: code points to bytes (astral characters, combining marks); each broken answer of §5.1 is `invalid_response` and gives no finding; an answer over 4 MiB; `FuzzDecode` kept |
| T-2747 | Client: each status and code of the contract gives its outcome (§5.1); `refused` drops the catalogue; no text, no `value` of an error and no canonical form is in an error or a log line (planted values) |
| T-2748 | Pin: another digest than the pinned one gives `digest_mismatch` and no result; without a pin a new digest empties the memory, reads the catalogue and logs once |
| T-2749 | Catalogue: every member of `/v2/info` read; held after a failed probe; none before the first; a recognizer of version 1 is `contract_mismatch` |
| T-2750 | Memory: two questions that differ in tenant, digest, language, country, one kind, one candidate or one character do not share an answer; the order of the kinds does not count; a planted canonical form is not in the bytes held; bound and age as before |
| T-2751 | Cut and join: a finding at a cut comes from the part that holds it; two that overlap become one with the parts of the longer; a candidate at a cut, two verdicts, `name` wins; a text that grows is cut as before |
| T-2752 | A call that ends at its time keeps what was answered; made again it asks only for the rest |
| T-2753 | Policy written: no `kinds` refused naming it; empty accepted; an unknown kind, `name`, `iban`, a kind twice; `ordinary_words`, `labels` refused; each of the 90 reserved words refused as a custom label; `address` alone accepted |
| T-2754 | `Usable`: each row of the table of §5.4, and `""` otherwise; `kinds` empty is usable with no recognizer; a national kind is usable with a country at any level |
| T-2755 | `Weaker`: no policy is no kinds; the two renamed kinds are not a weakening; a kind less is |
| T-2756 | Labels: the 105 cells of §5.7; every label of every language is read to its kind; `IBAN`, `TEXT`, `TESTO` read; no language and an unknown one write English; no word for two kinds; a list of tokens written by v0.7, each read to the value it named |
| T-2757 | Language and country: tenant, request, marker, the nearest wins; each malformed marker of §5.3 refused; parts grouped by pair, one question each; the labels are those of the call |
| T-2758 | Findings: each of the nineteen kinds gives a token with its label; two writings with one canonical form give one token; a finding over a known value gives way on that span and the rest of it is replaced; what is restored is what was written |
| T-2759 | Names: parts to one token, `NAME` and `SURNAME` by role; `name` is `NAME`; a title and initials in clear; initials end a run; a part made of known words takes them; the role of the first time stays |
| T-2760 | Verdicts: `name` replaces with the word's token; `not_a_name` leaves the word and keeps the finding there; a word inside an address; a word learnt in the call is asked once more with no kinds, and never a third time |
| T-2761 | No recognizer configured: every occurrence of a known name word replaced, nothing asked. Configured and down: a call with a candidate refused; a call with no candidate and no kinds passes |
| T-2762 | Identifiers: a known value, a known name word and a term of the tenant each refuse, naming the member and no value; a name the recognizer would find does not; nothing about an identifier that is no participant's name is asked; the name of a participant is asked with the kept parts, and refuses on a person or a verified finding (added on 2027-01-01) |
| T-2763 | Kept parts and metadata values: the same three refuse, and so does a finding with `canonical`; a finding without it does not; they are texts of the one question of the call; with no kinds nothing is asked; a refused call keeps no metadata, as today; under `analyse: marked` kept parts are not searched |
| T-2764 | Declared names: `given` and `family` whole; `text` at white space and apostrophes; no role guessed |

### With PostgreSQL and the API

| ID | Test |
|---|---|
| T-2765 | Migration 0056: rows of v0.7 of every kind stay valid; each new kind accepted and another refused, in policy and entry; a counter of `identity_document`; the two formats; the admin role updates the two columns, the gateway reads them, neither does more than before; the lint reads it as not rolling |
| T-2766 | Settings: language and country set, cleared with `null`, refused when not in the catalogue, `503` with no catalogue, form alone with no recognizer |
| T-2767 | Policy API: every refusal of §5.4 when written, with a recognizer up, down after a catalogue was read, never up, and none; a stored policy with `name` is read with `usable: false` and `kind_unknown` |
| T-2768 | The operation and the command of the catalogue: available, unavailable, not configured; `listable` follows the tenant's country |
| T-2769 | `protect`: `language`, `country`; `detect` refused; no policy replaces known values only and asks for no kind; an unusable policy is `409 policy_unusable`; the counts name the new kinds |
| T-2770 | A model call, each family: the two headers read, refused when malformed or given twice, never forwarded, also with no policy; under a stored policy of v0.7 the call is `protection_unavailable`, nothing is forwarded, no row is written |
| T-2771 | Canary (the existing one, widened): values of every kind, their canonical forms and parts, a header and an attribute that are refused; searched in logs, metrics, traces, audit, events, errors and the export |
| T-2772 | Two tenants, one text: two questions; the language of one does not reach the other; a refused header of one is in no record of the other |
| T-2773 | A vault written by v0.7 (the fixture of `test/upgrade`): every token restored, `<IBAN_1>` and `<NOME_1>` included; its values found as known with their tokens; no new `iban` |

### Against the built images (`-tags recognizer`)

| ID | Test |
|---|---|
| T-2774 | Pandokos and the recognizer, Compose: a chat message in each of the five languages protected and restored through a model call and through `protect`, labels in the language; the recognizer stopped: refused; started again with another digest: the memory is not used |
| T-2775 | The measures of §11 as a report, on sets generated at run time: names of tools, identifier-like values, and one more, a tool result in JSON with identifiers and times, counted for how many of them are replaced. No floor: it is the evidence for M-5, repeated on the final image |
| T-2776 | Time of a protected call with 1,500, 14,000 and 60,000 new characters, first call and second: reported, no bar |

The tests of 17.1 (T-2714 to T-2744) move with their directory and keep their IDs.

### Repository

| ID | Test |
|---|---|
| T-R277 | **Kept out.** None of `recognizer2`, `test/recognizer2`, `internal/modules/pseudonymization/{names,pattern,rules,role}` exists; no tracked file under `internal/modules/pseudonymization/` or `cmd/` is a list (`.txt`, `.tsv`, `.csv`, `.jsonl`); in the module only `migrations` embeds files; every regular expression compiled in the module's code that is not a test is on a list of twelve expressions: five of detection's own use and seven that check the shape of the recognizer's answers; one more is a conscious act; no product file names `/v1/analyze`; `canon` is the exception of §4, named with the sprint that ends it |
| T-R278 | Deploy: 1,000 MB in Compose and chart; no variable of the old server named; the job, the targets and the tag have no `2`; T-R266 and the supply-chain tests pass with the paths as they are |
| T-R279 | One list of kinds: the enum of the OpenAPI document, the rows of `token`, the two checks of migration 0056 and the kinds the modules of `recognizer/` declare are the same nineteen |
| T-R274 to T-R276 | Moved to the new paths |

## 9. Definition of done

- Every test of §8 passes in CI; the tests of 17.1 pass from their new directory; both canaries pass;
  `make secrets` passes.
- `go build ./...` has no package of §4; `git grep -n recognizer2` finds only history and planning.
- A new installation, with the Compose reference and the recognizer's override, protects and restores a message in
  each of the five languages (T-2774).
- A database of v0.7, migrated, refuses the calls of its policies and restores every stored token (T-2770, T-2773).
- `test/upgrade` passes with the procedure its headers choose.
- PSN-02, PSN-03, PSN-11 and PSN-12 are amended; ADR 0115 is written; ADR 0114 says points 5 and 6 are built;
  `docs/reference/recognizer-contract.md` is version 2; `docs/operations/recognizer.md` and the guide of
  pseudonymization describe what is there.
- The release workflow is changed and not run: a release is 17.4.
- `sprint.md` has its section 12, as built, with the lines deleted and added counted.

## 10. Consequences for later sprints

**17.3**
- Replaces `canon`'s forms and `detect/known.go` with the one comparison of step 1, and ends the exception of
  T-R277. Decides what the key of a value is when the recognizer gave no canonical form.
- Declared names: the rule of §5.6 is a stopgap. A nickname declared as a name and judged `not_a_name` is its
  question.
- Similar words are off for new words until it sends `similar` candidates; `Candidate` gets its mark.
- The second question of §5.6 (a word learnt in the call) may be what its "verdict is the default" turns off.

**17.4**
- Translates stored policies with `policy.Renamed`, writes `it` and `IT`, then drops `name` and `iban` from the
  check of the policy, and the columns `ordinary_words` and `labels`.
- Its command for before the upgrade lists, besides the policies with a kind the installation will not find: the
  policies and the stored values whose custom label became reserved (M-3), and the tenants whose policies list a
  national kind.
- `iban` and `bank_account`: one value stored under both is its rule of "two old values that become one".
- States in the upgrade guide: the upgrade does not roll (M-1); the recognizer needs 1,000 MB; a policy file
  without `kinds`, or with `ordinary_words` or `labels`, is refused; labels now follow the language, so a tenant
  of v0.7 that wrote English labels and gets `it` will see Italian ones in new tokens (old ones still restore).
- Measures T-2775 and T-2776 on the reference server.

## 11. Verified, measured, risks

### Verified while designing (2027-01-01)

- The 87 labels of §5.7 are 2 to 16 capitals and none names two kinds; 70 are not reserved in v0.7.
- `identity_document` has 17 letters and the check of a counter takes 16 (`0041_pseudonymization.sql:62`).
- The newest release page is `v1.0.0.md` and the engine of 17.1 reports `2.0.0`: T-R266 fails after the rename
  unless one of the two changes.
- The gateway role already reads the settings of a tenant (`0043_pseudonymization_gateway.sql:65`).
- The last product migration is `0055`; `test/probe/sql/0056_probe.sql` is a probe of the tests and must be
  renumbered if the two collide (plan, part M).
- `test/recognizer2/italian_test.go:10` imports `test/recognizer/coverage` and reads the Italian sets of v0.7.

### Measured

On the image of 17.1 (`/v2/info` gave `contract` 2.0 and the digest `sha256:59e9dd4c40a9…`), on 2 of 4 cores of
an Intel Xeon at 2.60 GHz, not the reference server. Every value is invented and generated by a script; each was
asked as a text of its own.

**Identifier-like values** (200 of each): the share with at least one finding.

| Value | `phone` alone | The nine measured kinds, `it`, `IT` | Every kind, `it`, `IT` | With a verified finding (`canonical`) |
|---|---|---|---|---|
| UUID, version 4 | 65.0% | 65.0% | 100% | 0.5% |
| UUID, version 7 | 100% | 100% | 100% | 0 |
| UUID without hyphens | 59.0% | 59.5% | 100% | 0 |
| `req_` and 24 hexadecimal digits | 5.0% | 5.0% | 100% | 0 |
| `ORD-2026-000123` | 41.0% | 41.0% | 100% | 0 |
| A whole number of 10 to 13 digits | 97.5% | 100% | 100% | 10.5% |
| A SHA-256 sum | 19.0% | 27.5% | 99.5% | 0 |
| 26 characters of base 32 | 1.0% | 23.0% | 100% | 0 |
| A trace identifier (32 and 16 digits) | 65.0% | 69.0% | 100% | 0 |
| A time, as `2026-05-04T10:20:30Z` | 95.5% | 95.5% | 100% | 0 |
| Ten ordinary words (`production`, `eu-west`, …) | 11.0% | 20.5% | 20.5% | 0 |

With `id_code` alone: 1.5 to 3% of the UUIDs, 59.5% of the numbers, 22% of the base-32 values, none of the others. With
`person` alone: 0 to 2%, but 20.5% of the ordinary words (`west`, `v2`).

**Names of tools and members**, asked with `person` alone: the share with a finding.

| Set | Written as words, lower case | As written (`get_customer`) |
|---|---|---|
| 400 harmless English names | 3.0% | 24.2% |
| 250 harmless Italian names | 18.0% | 64.4% |
| 84 Italian names with a word that is also a first name (`franco`, `rosa`) | 88.1% | 92.9% |
| 48 names that hold an invented person | 93.8% | 100% |

- The language and the country change none of these figures. With a language every part came back `given` or
  `family`, also for `notes` and `book`: the role says the position, not that a list knows the word.
- Kept with its capitals (`lookupName` as "lookup Name"), 20.3% of 300 harmless English names had a finding.
- With the seven measured kinds that need no country, 33.5% of the English names had a finding (`send_address` as
  an e-mail address, `lookup_city` as a place).
- Verdicts on a known word inside an identifier: `name` 48 of 48. On a known word that is also an ordinary one,
  in a harmless identifier (12, such as `mark_as_read`): `name` 12 of 12 as written, 10 of 12 as words.
- 64 identifiers as 64 texts of one request, `person` alone: 1.2 s.

These are measures of a design, on a few hundred values, run once. T-2775 repeats them as a report.

### Risks

1. **The size of the tests.** `test/pseudonymization` (11,834 lines), `test/personal` (2,592), `test/sdk`,
   `test/apitest`, `test/load`, `test/compose`, `test/failures` and the unit tests of `detect` and `psgateway`
   plant e-mail addresses, phones and codes and expect the Go patterns to find them. Every such test must tell the
   fake recognizer what to find. It is mechanical and it is most of the work of this sprint. The plan gives it a
   lane of its own.
2. **Memory at the limit.** 17.1 measured a peak of 814 to 848 MiB and, once, 1,000 under a limit of 1,000 MB.
   The Compose file and the chart set exactly the 1,000 MB of PSN-12. A recognizer killed for memory refuses the
   calls until it is back; in the chart it also makes the pod not ready.
3. **What is replaced is replaced too often in structured content**: if the values of a tool result are marked at the
   rates of §11, a model reads `<PHONE_7>` where a time or an identifier was. They are restored in the answer, so
   nothing breaks, but the model works with less. The figures of §11 are for a value asked alone; inside a document
   they may be better. T-2775 measures it, and 17.1 measured 3 harmless words in 100 for the measured kinds on its
   texts. *Corrected on 2027-01-01: this risk also said that a name nobody declared is no longer refused in the name of
   a tool; v0.7 did not refuse it (§5.8).*
4. **`main` refuses a database of v0.7** between this sprint and 17.4. It is the fail-closed choice and it is
   what the maintainer asked; nobody should deploy `main` on such a database before 17.4.
5. **Two questions for one call** when a call brings new names (§5.6): the second is small, but a call at the
   edge of its time can be refused for it. Made again, it passes from memory.
6. **arm64.** The model in 8 bits may give other answers on another architecture. The measures are of `amd64`;
   on `arm64` the image is built and the contract tests run, and no figure is claimed.
7. **The labels can no longer change after 1.0**, and three languages are unreviewed.

### Open points

| | Point | Taken | Who |
|---|---|---|---|
| M-1 | The upgrade from v0.7 to 1.0 stops the service: migration 0056 does not roll | Stop, migrate, start. The other way is a second migration after the upgrade and a binary that refuses new kinds until then | maintainer, by 17.4 |
| M-2 | `ordinary_words`, `labels`, `detect` and `model_digest` are removed with no period of deprecation | Removed: each is refused with a message; nothing stored is lost (the columns stay until 17.4) | maintainer |
| M-3 | Seventy words become reserved labels; a tenant of v0.7 may have values under one | New policies refused, stored ones refuse their calls; the stored values are listed by the command of 17.4. The other ways: fewer languages in the table, or a prefix for the tenant's labels | maintainer, by 17.4 |
| M-4 | PSN-02, PSN-03 and PSN-11 are amended with the text of §3; PSN-12 as decided | Written as proposed texts in the requirements, marked with the date | maintainer |
| M-5 | *Withdrawn on 2027-01-01, while building.* It said that a name nobody declared is no longer refused in the name of a tool or of a member: v0.7 did not read those names either, so nothing is lost (§5.8) | — | — |
| T-1 | Memory entries sealed (D-2) | Sealed. Plain entries are 25 lines less and hold up to 64 MiB of canonical forms for an hour | reviewer of 17.4 |
| T-2 | A national kind in a country that does not have it is accepted in a policy | Accepted, as decision B of step 6 | — |
| T-3 | Clearing the country of a tenant whose policies list a national kind | Allowed; the calls are then refused with `country_required`. A check when the setting is written would be a second place for one rule | — |
| T-4 | Identifiers under `analyse: marked` | Still searched for known values, as v0.7 | — |
| T-5 | CPU request of the sidecar | 1, as v0.7; the figures of PSN-12 are for 2 | maintainer may raise it |
| T-6 | The memory request of the chart equals the limit, 1,000 MiB, in every pod that serves the gateway | As v0.7 did with 600 | — |

**Decided on 2027-01-01.** The maintainer delegated the open points. M-1 to M-4 and T-1 to T-6: as taken. M-5: the
first design asked the recognizer nothing about the three places; changed as §5.8 now says, because an e-mail address
or a card number in a metadata header was refused by v0.7 and would have been let through. M-1 to M-5 are listed for
the maintainer at the end of the epic, and each can still be changed in 17.4.

*Corrected on 2027-01-01, while building: M-5 is withdrawn (§5.8); M-1 to M-4 remain for the maintainer.*

### What the accepted design did not say, or said wrongly

1. **The check of identifiers cannot move to the recognizer** as one more text of the same request (step 7): a
   request has one list of kinds, and the kinds of a policy would refuse an identifier such as `get_weather_rome` for
   its place. *Corrected on 2027-01-01, while building: step 7 took the names of tools and of their members for
   identifiers; they are never read, in v0.7 neither (§5.8). The names of participants are read, and asked about with
   the kept parts.*
2. **The table of labels reserves words tenants may already use** (step 3): §5.7, M-3.
3. **`iban` is "translated" in one place and "not converted" in another** (step 7, the two tables). Both are true
   of different things: the kind of a policy is translated (17.4); a stored value is not converted (D-6).
4. **The canonical form makes the memory of answers hold characters** (step 6 keeps the memory, v0.7 promised it
   holds none): D-2.
5. **Step 7 says the kind is refused "when the policy is written"**, which cannot hold for a policy written by
   v0.7: the check must run again when the policy is used (D-3).
6. **Nothing said what finds a value in metadata headers and in kept parts** once the patterns are gone: §5.8.
   The answer measured is: what a rule verified, and not what the model alone says.
7. **A word learnt during a call** is a known word with no verdict yet: the second question of §5.6.


## 12. As built

Written on 2027-01-01. Pandokos speaks contract version 2 and holds no list, rule or format that finds personal data.

### Count

From the merge of 17.1 (`52ec07fc`) to the end of this sprint: 479 files changed, 15,153 lines added and 207,872 deleted, documents and planning included. By path:

| Path | Before | After, or the change |
|---|---|---|
| `recognizer/` | 25 files, 62,812 lines (v0.7) | the recognizer of 17.1 under its name: 64 files; +3,683, −59,667 against v0.7 |
| `…/pseudonymization/names/` | 12 files, 130,026 lines | gone |
| `…/pseudonymization/pattern/` | 17 files, 2,133 lines | gone |
| `…/pseudonymization/rules/` | 19 files, 1,609 lines | gone (1,249 lines deleted; the rest moved) |
| `…/pseudonymization/role/` | 3 files, 253 lines | gone |
| `…/pseudonymization/recognizer/` | client of version 1 | +1,489, −836 |
| `…/pseudonymization/detect/` | | +1,558, −1,839 |
| `…/pseudonymization/scope/` | | +371, −452 |
| `…/pseudonymization/canon/` | | +55, −24 |
| `test/recognizer/` | | +3,585, −3,013 |
| `test/`, all | | +4,615, −5,372 |

In `experiments/`, `golden.py`, `kinds/known/equal.go` and `presidio/b/gofind.go` are deleted, as §4 says. The scripts
there that read the lists of names are kept: they need the tag `v0.7.0`, as their README says.

### What differs from the design, and why

The corrections dated in the text above say each in its place.

| Where | Built | Why |
|---|---|---|
| §5.2, §5.6 | The question that looks for values has no candidate; a second, with no kinds, judges the known words, those learnt in the call included, where no finding touches them | With the candidates in the first question, every word learnt made it a question never asked, and the memory did not serve a call made again |
| §5.2 | A candidate goes in every part that holds it whole; a person and another kind that overlap at a cut become the other kind | Found while building |
| §5.5 | A known value keeps its own span and the rest of the finding around it is replaced | The first text discarded the finding and left the rest in clear |
| §5.8 | The names of tools and of their members are not read; M-5 is withdrawn | v0.7 did not read them either: the design was wrong about what v0.7 did |
| §5.8 | The name of a participant is asked about, and a person there refuses | An undeclared name would have reached the provider, where v0.7 refused |
| §5.8 | A finding joined at a cut that lost its canonical form still counts as verified | Fail closed |
| §5.5 | A lower-case letter after a literal backslash is never trimmed from a finding, and a finding is not widened to word limits | The recognizer says where a value is |
| §5.5 | A known value with the span and kind of a finding takes its canonical form; identifiers are searched for known values before the recognizer is asked | A call that will be refused sends nothing |
| §5.8 | Under `analyse: marked` with a national kind, metadata values need a country from the header or the tenant | They have no marker to give one |
| §5.6 | A scope too busy to be read is not asked for verdicts: every known word is replaced | As v0.7: the recognizer is not asked under the lock |
| §5.3 | Without a policy the two headers are removed and not checked | The call is not protected |
| §5.2 | The memory is sealed through the vault (`vault.Ephemeral`) | One place for the cipher |
| T-R277 | Twelve compiled expressions, seven of which check the shape of the recognizer's answers | §8 first said five |
| Plan, rule 4 | `test/personal/values.go` computes the check characters of invented values | The recognizer verifies them when it runs from its image |

Of what is found, these stay in clear: in a name, a title, initials and the signs of no part; the signs beside a known
value; punctuation alone at the ends of what is left of a finding; a known word inside a longer name judged not a name.
The guide of pseudonymization says so.

### Tests first, and what was seen

- The tests of the interface were seen to fail before the code. In the part that changed `detect/` and `scope/` the
  new tests were **not** committed red: the old ones were already red, and no commit with the new tests alone built.
- **A measure file was seen by mistake.** A recursive search printed about ten lines of
  `test/recognizer/corpus/structured.jsonl`, a set of v0.7. Nothing was written from it. **17.4 does not count that
  set as unseen.**

### Measures

Taken with the built images on a virtual machine that was not the reference server (Intel Xeon at 2.30 GHz, 4 CPUs),
**while other builds and tests ran on it**: the figures of time in particular compare, and are not a claim.

**T-2776**, a protected model call of Italian prose with names, the recognizer on 2 CPUs, the times of Pandokos at their
defaults. Each cell is the calls made until one passed.

| New characters | The question that looks for values carries the candidates (first build) | As built |
|---|---|---|
| 1,500, first call | 1.52 s | 0.57 s |
| 1,500, made again | 1.26 s | 0.01 s |
| 14,000, first call | 13.57 s | 5.15 s |
| 14,000, made again | 13.92 s | 0.01 s |
| 60,000, first call | 6 calls of 14 to 19 s, 5 refused | 2 calls: 19.55 s refused, 4.12 s |
| 60,000, made again | 4 calls, 3 refused | 0.04 s |

With the two questions a call made again asks the recognizer nothing: the first call and the call made again together
took half the time of the first build or less. The two runs had different loads, so their first calls are not compared.

**T-2775**, values invented at run time, asked with `it`, `IT`.

- Names of tools, asked with `person` alone, share with a finding as words and as written: 400 English names 0.8 and
  15.0; 250 Italian 11.2 and 60.8; 84 Italian with a first name 88.1 and 94.0; 48 holding a person 100 and 100.
- Identifier-like values with every kind: 100 in 100 of each set but the ten ordinary words (30). Verified by a rule:
  12 in 100 whole numbers of 10 to 13 digits, 4.5 in 100 UUIDs of version 7, none of the other sets.
- Values of a tool result in JSON (500) that `protect` replaced: 89 with the measured kinds, mostly `event_id` and
  `sequence` (35 and 40 of 50); 400 with every kind. This is risk 3 of §11: a policy with every kind over structured
  content replaces most of it.

### Open

- M-1 to M-4 are the maintainer's.
- `test/live` runs under `kinds: []`: **the tokens of the kinds other than names are not tried with real models.**
- The declarative document has no language and no country of a tenant.
- `canon` still knows how some values are written, and is the exception of T-R277: 17.3.
- The time of a long first call: 60,000 new characters needed several calls. No bar; the guide says to retry or to
  raise `protect_timeout`. T-2776 is repeated on the reference server in 17.4.

### Not verified

- The release workflow was changed and not run.
- `arm64` is built; no figure is of it.
- No figure was taken on the reference server.
- The French, German and Spanish labels were not reviewed by native speakers.

### Definition of done (§9)

| Point | Evidence |
|---|---|
| The tests of §8 pass in CI; canaries; `make secrets` | `make secrets` passes. CI of pull request 281 at `9162e9a3`: `lint`, `generate`, `vuln`, `secrets`, `upgrade`, `chart`, `drill`, `sentinel`, `browser`, `idp`, `transit` and the SDK jobs succeeded. A test failed in `internal/kernel/adminapi` (the operation of the kinds was not counted nor called), corrected in `8d1fcad3` and `96553ea1`. **The run of the last commit had not been seen when this was written: the merge waits for it** |
| No package of §4; `recognizer2` only in history and planning | The four directories hold no file. `git grep recognizer2` also finds `test/repo/kept_out_test.go`, which keeps it out |
| A new installation protects and restores in five languages (T-2774) | `TestT2774Deployment` passes against both images, here (the image of Pandokos made from a binary built on the host) and in the CI job `recognizer` |
| A migrated database of v0.7 refuses and restores (T-2770, T-2773) | T-2770: `test/pseudonymization` passes here. T-2773, in `test/upgrade`: the `upgrade` job of CI at `9162e9a3` |
| `test/upgrade` passes | The `upgrade` job of CI, on `9162e9a3` |
| Documents | PSN-02, 03, 04, 11 and 12 amended in the requirements; ADR 0115; ADR 0114 points 5 and 6 marked built; the contract page is version 2; the guides of the recognizer and of pseudonymization rewritten, and their sentences checked against the code |
| The release workflow is changed and not run | As said |
| Section 12 | This |

Verified at the end on this machine: `go mod tidy -diff` empty, `make generate-check`, `make vuln`, golangci-lint 2.5.0
on the whole module, `-race` for the pseudonymization module and `cmd/pandokos` with their database and counter store, the suite in
`test/pseudonymization`, the chart tests with Helm 4 and Helm 3, `make fuzz` for 5 s on each target, `make secrets`, and
T-2774 and T-2776 against the built images.

`git grep` for what still names a deleted thing: `model_digest` and `ordinary_words` are in the refusals of the removed
key, in the columns that stay until 17.4, in the upgrade guide and in tests; `/v1/analyze` in the fake of the tests,
which serves version 1 to the binary of v0.7 in the upgrade test, and in experiments and tests that expect `404`;
`names/data` only in experiments; `detect` as a member of `protect` nowhere.
