# Pseudonymization experiments

Material for the experiments of the [pseudonymization design](../../planning/proposals/pseudonymization-high-level-design.md),
section 9. It is not part of the product: nothing here is built, shipped or run by the tests. The product's copy of
the rules of `rules.py` is Go, in `internal/modules/pseudonymization/rules`, with the lists of names beside it in
`names`; `golden.py` writes what `rules.py` returns, which the Go rules must return too.

**Everything is invented.** Names, addresses and sentences were written for this purpose and combined by a
generator; no real conversation is included or paraphrased. Where a random value could belong to somebody,
its shape prevents it: tax codes use a town code that does not exist, IBANs a bank code that does not exist,
e-mails the reserved `example` domains, phones prefixes that are not in use as far as we know. **Do not add
real messages**, not even with the names replaced.

| File | Content |
|---|---|
| `words.py` | names, streets and sentence patterns, in two halves with nothing in common |
| `generate.py` | builds the corpus, always the same for the same Python version |
| `corpus/tuning.jsonl` | 2,773 messages, to choose thresholds, write rules or train |
| `corpus/test.jsonl` | 2,770 messages, **only** to measure: a rule written after looking at it makes it useless |
| `corpus/holdout.jsonl` | 2,767 messages, made before the rules to measure them; the names and sentences are in `holdout.py` |
| `corpus/dialogues.jsonl` | 480 short lists of mentions with the true person, for joining the forms of a name |
| `structured_corpus.py`, `structured_holdout.py` | the corpus of the structured kinds and its second set of sentences (below) |
| `corpus/structured-*.jsonl` | five files: two to write the patterns, three **only** to measure |
| `birthdates.py` | the trial of a custom expression for dates of birth (below) |
| `score.py` | coverage of a recognizer on the test half |
| `rules.py` | rules and lists of names around a recognizer |
| `knowledge.py` | downloads the lists of names from open data; the data stay out of the repository |
| `shrink.py` | Rizzo-PII in 8 bits with a vocabulary reduced to Italian |
| `link.py` | compares ways of deciding who is who |
| `tolerance.py` | measures how far a written word can be from a registered name |
| `foreign.py`, `foreign.txt` | first names and surnames of the languages of foreign residents, from open data, for that measure |
| `roles.py` | first name or surname? Position alone (`nameparser`) or position and lists; needs `nameparser` 1.1.3 |
| `structured.py` | texts with JSON inside: whole text or only the values? |
| `languages/` | the choice of a multilingual model: a corpus in five languages, ten models measured, and the Italian rules on them |
| `golden.py` | what `rules.py` returns on the corpus of the product's tests, for the parity of the Go rules |
| `vault_model.py` | the rules of the vault as an executable model, attacked with random sequences of calls |
| `vault_golden.py` | the traces of that model, which the Go tests of the vault read; from this folder, `python3 -B vault_golden.py` |
| `models.py` | asks a language model the same questions with real names and with three shapes of token |
| `models_api.py` | the same with tool calls, long histories and gender, through the providers' APIs; `wire.py` speaks their protocols |
| `streams.py`, `streams/` | raw streams of answers with tokens, in three protocols, for the experiment on streams (X-5) |
| `x5/` | the experiment on streams: a prototype of the rewriter that restores them, in Go, a module of its own (`cd x5 && go run . -streams ../streams`) |
| `a0/audit/` | trial A0 of sprint 16.4: rows a second of the audit chain through a function called by the gateway role (`go test -tags a0 -run TestAuditRow -v`, with a test database) |
| `a0/cold.py` | trial A0 of sprint 16.4: cold prompts, chat messages meanwhile and 30 turns at a running recognizer (`python3 cold.py prompts URL`, also `chat`, `turns`) |
| `a0/sdk/` | trial A0 of sprint 16.4: the streams as the design restores them (`cd x5 && go run . -streams ../streams -emit DIR`), served by `server.py` and read by the official SDKs of Python (`read.py`), TypeScript (`read.mjs`) and Go (`go/`); `summary.py` counts |

The test half has 1,362 names, 997 addresses and 1,000 structured values. The names include common words
(Viola, Stella), foreign names, short forms, surnames alone or written first, lower case, capitals and typing
errors, in shares chosen to be difficult rather than to resemble real traffic. So the results compare
engines; they do not predict the coverage of an installation.

```
python3 generate.py
python3 score.py predictions.jsonl 0.5
python3 knowledge.py /some/folder
python3 tolerance.py /some/folder
python3 foreign.py /some/folder   # rewrites foreign.txt from Wikidata, which changes over time
python3 tolerance.py foreign
python3 models.py --check      # then: OPENAI_API_KEY=... (or ANTHROPIC_API_KEY=...) python3 models.py MODEL --effort medium
python3 link.py /some/folder/lists.json   # with nameparser 1.1.3 it also measures the approach of the first integrator's service
```

## Structured kinds

The corpus on which the checked patterns of e-mail, phone, tax code, IBAN, card and VAT number are measured, and the
criterion they must meet. It was written and committed before any pattern. The design is section 10 of
[sprint 16.3](../../planning/epics/16-pseudonymization/16.3-detection-and-policies/sprint.md); the "§" of the text
quoted below are those of that document.

```
python3 structured_corpus.py            # writes the five files and the product's copies of the three measure parts
python3 structured_corpus.py --check    # writes nothing: fails unless the files hold exactly these bytes
python3 birthdates.py
```

The copies, compressed, are in `internal/modules/pseudonymization/detect/testdata`. Each line is
`{"id", "text", "writing", "entities": [{"start", "end", "label"}]}`, positions in characters; a line of a negative
part has a `category` and no entity.

| File in `corpus/` | Lines | Holds | Used for |
|---|---|---|---|
| `structured-tuning.jsonl` | 6,000 | 1,000 values of each kind | writing the patterns |
| `structured-negative-tuning.jsonl` | 1,500 | 150 texts of each category, none with a value | writing the patterns |
| `structured-measure.jsonl` | 12,000 | 2,000 values of each kind: 1,700 in the writings of the tuning part, 300 in writings it does not have | the coverage |
| `structured-negative.jsonl` | 2,400 | 300 texts of each category but the two of a wrong tax code and a wrong IBAN | the ceiling of false positives |
| `structured-mistyped.jsonl` | 4,600 | one character wrong: 2,000 tax codes and 2,000 IBANs (1,700 in the writings of the tuning part, 300 in the others), 300 cards and 300 VAT numbers | the coverage of the near misses (tax code, IBAN); card and VAT number counted, no threshold |

**Whoever writes the patterns** opens the two tuning parts and nothing else of this corpus: not the other three
files, their copies, `structured_holdout.py`, the function `measure_only` of the generator, or the list of its
writings at the end of this section.

### Two draws

| Draw | Seeds of the measure and negative parts | |
|---|---|---|
| 1 | 1632, 1633 | run once; not in the folder any more, it is in the history of the repository |
| 2 | 1635, 1638 | the files of `corpus/`, on which the patterns are measured |

**Why there is a second.** On the first draw the patterns did not meet the criterion: they missed values written with
a line break, a tab, a no-break space or a narrow no-break space inside them, writings that only its measure part had.
As the design says for that case (below, "If a kind fails either half"), the patterns are corrected on the tuning
parts alone and measured on a new draw, because the first was seen. The criterion and the ceilings are unchanged.

In the second draw:

- the four writings are part of the tuning part and no longer count as unseen: the variation row of phone, tax code,
  IBAN and card takes them in turn with the separators it had, in the tuning part and in the measure part. The counts
  and the shares of the table are the same;
- the measure part has new writings of its own, at least three for each kind, chosen without looking at the code of
  the patterns, beside those of the first draw that were not missed (the list at the end);
- the mistyped part (seed 1634) and the two tuning seeds are the same as before.

**Since O-8** (2026-12-24: a tax code or an Italian IBAN with one wrong character is protected) the negative and the
mistyped parts are drawn again, once, with the seeds 1640 and 1641. The measure part and the tuning parts are the
same bytes; the negative tuning part still holds its wrong tax codes and IBANs, which are now values. The criterion of
the two new parts is under "O-8" below. The parts of the seeds 1638 and 1634 are in the history of the repository.

### The criterion

**What is measured, for each of the six kinds on its own.** `pattern.Find` is asked for **that kind alone**. A
value of the corpus is **covered** when one finding of that kind holds the whole value **and goes no further than
the ends of the words the value touches**, which is the extension of §6.6. A value found in two pieces is a miss. A
finding that runs past the value's words is a miss. Since one kind is asked, no rule of another kind can cover a
value: the first text counted a value "covered by a finding of another kind", and with it every VAT number that
starts with `0` passed as a phone before a rule for VAT numbers existed.

**The criterion has two halves, and each kind must pass both.** It is the test T-1979, asserted in CI: the corpus
and the code are both fixed.

1. **Coverage.** With `n = 2,000` and `k` values covered, the lower end of the 95% Wilson interval of `k / n` is
   **at least 0.99**: at most **11 misses** in 2,000 (a perfect result has its lower end at 0.998).
2. **A ceiling of false positives**, so that a rule cannot buy coverage by taking everything. With the kind asked
   alone on the 3,000 negative texts, the texts with at least one finding are **at most 6 (0.2%) for `email`,
   `tax_code`, `iban`, `card` and `vat`**, and **at most 90 (3%) for `phone`**. The phone has a higher ceiling for
   a stated reason: categories 1 and 7 hold on purpose numbers that nobody can tell from a phone, and by the
   shares of the generator about 70 of the 3,000 texts hold a number that the numbering rules of §6.7 accept
   (about 13 in 100 of the order numbers, 10 in 100 of the eleven digits). The ceiling lets the rule take those and
   at most twenty others; a rule that takes every run of digits fails it by hundreds.

**Reported, with no threshold**: the false positives by category; those on the 8,310 messages of the corpus of
names; the coverage of the 300 writings that only the measure part has, apart from the rest; the coverage of the
mistyped values; the misses, as positions and writings, never as values.

**If a kind fails either half.** The patterns are corrected on the two tuning parts alone, and both halves are
measured again on a new draw of the two measure parts, seeds 1635 and 1638, then 1636 and 1639, because the first
was seen. After two repeats the maintainer decides: a stated lower figure, a narrower promise, or a higher ceiling
with its reason. Every run is in §18, the failed ones too.

**O-8**, accepted on 2026-12-24. The texts of categories 6 and 9, each an Italian tax code or IBAN with one wrong
character, are values to find: they are in the mistyped part and no longer in the negative one. Written before the new
parts were drawn: **the coverage of the mistyped tax codes and IBANs has the threshold of the well-written ones**
(lower end of the interval at least 0.99, at most 11 misses in 2,000); the negative part has 2,400 texts and holds **at
most 4 (0.2%)** with a finding for `email`, `tax_code`, `iban`, `card` and `vat`, **at most 90** for `phone`, whose
numbers are in categories that stayed. Card and VAT number with a wrong check are counted, with no threshold.

### The tuning part after the first draw

The patterns, run on the first draw, missed values written with a line break, a tab, a no-break space or a narrow
no-break space inside them. These four writings, until then in the measure part alone, are since part of the tuning
part: the variation row of phone, tax code, IBAN and card takes them in turn with the separators it had. The counts
and the shares of the table do not change, and neither does the criterion.

### Where every invented shape comes from

| Kind | Why it belongs to nobody |
|---|---|
| e-mail | the reserved domains `example.com`, `example.org`, `example.net` and their subdomains |
| phone | mobile numbers with the prefixes 395 and 398, not in use as far as we know (as `generate.py`) |
| tax code | the town code `A000`, which does not exist (as `generate.py`); the check character is right |
| IBAN | Italian, on the bank `99999`, which does not exist (as `generate.py`); the check digits are right |
| card | the first six digits of a test card number published by [Stripe](https://docs.stripe.com/testing) (read on 2026-12-24): 424242 and 400005 (Visa), 555555, 222300 and 510510 (Mastercard), 378282 and 371449 (American Express), 362272 (Diners), 601111 (Discover), 356600 (JCB), 620000 (UnionPay). The other digits are drawn, the last is the Luhn digit, and the length, 13 to 19, is one that the network uses. A prefix for tests is not a promise that no card carries a number drawn so |
| VAT number | the first digit from 2 to 7, then six digits, an office code (001 to 100, 120, 121, 888, 999) and the check digit |

**What guards the VAT numbers.** As far as is known, the numbers in use begin with 0 or 1, and the eleven-digit tax
codes of bodies without a VAT number with 8 or 9, so a number from 2 to 7 is of nobody. This is an observation and
not a rule of the tax office. The rule of the patterns must not look at the first digit. As a second guard, the text
of a VAT number never holds the name of a firm or of a person.

The "other case" of phone, card and VAT number, which have none, is a sentence with the words around the value in
capitals. A mistyped value keeps its invented prefix, town or bank.

### The ceiling of the phone, counted

On `structured-negative.jsonl` the generator counts the texts that hold a number that the numbering rules of §6.7
accept. The design expected about 70 written as a bare run of digits, which nobody can tell from a phone; the ceiling
is 90.

| | Draw 1 | Draw 2 |
|---|---|---|
| **a bare run of digits** | 88: 54 order numbers, 34 of eleven digits with a wrong VAT check | **77**: 45 order numbers, 32 of eleven digits |
| only with separators | 93: 47 dates, 26 amounts, 17 times, 3 others | 79: 32 dates, 28 amounts, 17 times, 2 others |

The numbering rules alone would take those with separators too; a rule has to refuse them by their shape (§6.7).

### Digests (SHA-256)

The files of `corpus/`:

```
01459f93d0526e6acc1a5487657d361f2e43312327eb68080ad5c62b94475181  structured-tuning.jsonl
3e4779dcdb01913571db148d38a033e6773de255e410a90887d1f78b5c048d0f  structured-negative-tuning.jsonl
33afbaa909517facc58f7d20b1f5b1af0e44a6997b642095e39f82cf0b41e46d  structured-measure.jsonl
7f05b393639e88b78974046b6506cd51489cdcf4668655567666131c2f11a47d  structured-negative.jsonl
f54c6cad7592b038a94156870a83d1f9dcc34ebf8782c038cbf110b2cc786e6b  structured-mistyped.jsonl
```

The negative and the mistyped parts of the seeds 1638 and 1634, on which draw 2 was measured:

```
911fbecb627cfd72222fd97d732e196f85eb83e26138c008edd5e6a46c8cdade  structured-negative.jsonl
024331f62d52150286629d0f3e1e974eb75e2ac4dc5757aff8e4f1da2082fbc9  structured-mistyped.jsonl
```

The two parts of the first draw, and the tuning part it was run with:

```
2316e1da16615d78008c0cd011bd40ef978e9935dbeab19758117b2cbec1ce27  structured-tuning.jsonl
2abbdf110684048ebb09700582497e75675054d6713a808652d79fb62b296189  structured-measure.jsonl
b3cb67c5d94002fe0eea35d0c18c9807ccfcc2d20fa73a8a3b193e31bef13110  structured-negative.jsonl
```

### Results

Measured with each kind asked alone (the test `T-1979`; every run is in section 18 of the sprint design).

| Run | Kind | Covered of 2,000 | Unseen of 300 | Passes |
|---|---|---|---|---|
| draw 1 | e-mail, VAT number | 2,000 | 300 | yes |
| draw 1 | phone, tax code, IBAN, card | 1,820, 1,880, 1,800, 1,760 | 120, 180, 100, 60 | no |
| draw 2 | the six kinds | 2,000 each (95% interval 0.99808 to 1.00000) | 300 each (0.98736 to 1.00000) | yes |

On the 3,000 negative texts of draw 2 a phone is found in 78 (ceiling 90) and no other kind finds anything (ceiling 6);
no mistyped value is covered. After draw 2 one change for phones in long runs of digits was made, and the same files
gave the same tables: a regression, not a third measure.

**O-8** (2026-12-24, seeds 1640 and 1641, run once): mistyped tax codes 2,000 of 2,000 and IBANs 2,000 of 2,000, the 300
of each in the unseen writings included; cards and VAT numbers with a wrong check 0 of 300 each. On the 2,400 negative
texts a phone is found in 66 (ceiling 90), an IBAN in 1 (ceiling 4) and no other kind finds anything. The measure part
gives what it gave.

### Dates of birth

Dates of birth are no kind: they stay in clear. `birthdates.py` tries one custom expression (171 instructions of
Go's `regexp`, 193 bytes) on 1,000 invented sentences with a date of birth, half announced by its words or keys, and
1,000 with another date, of which one in ten holds "nato il" or "nata a … il" about a club or a firm:

```
(?i)\b(?:nat[oa](?: a [a-zàèéìòù' ]{2,30}?)? il|data di nascita|data_nascita|birth_date|dob)[ :="']{0,4}(?P<value>\d{1,2}[/.-]\d{1,2}[/.-]\d{2,4}|\d{4}-\d\d-\d\d|\d{1,2} [a-z]{4,9} \d{4})
```

| | Share | 95% Wilson interval |
|---|---|---|
| announced dates of birth found | 500 of 500, 100% | 99.2% to 100% |
| all dates of birth found | 500 of 1,000, 50% | 46.9% to 53.1% |
| other dates taken | 100 of 1,000, 10% | 8.3% to 12.0% |

The figures say what the words can do and no more: every sentence is one of the few written in the script, the share
of dates found is the share that is announced, and the share of other dates taken is the share of the two sentences
that hold the words.

### The writings that only the measure part has

Not to be read while writing the patterns. 300 values of each kind, in numbers that differ by one at most between the
writings of a kind. Each has the value of `writing` `unseen-` and its name. **New** are those of the second draw; the
others were in the first and were not missed.

| Kind | From the first draw | **New in the second** |
|---|---|---|
| e-mail | `display-name` (and angle brackets), `equals`, `table-bar`, `bullet` | `chat-emphasis`, `csv-field`, `html-link`, `signature-line` |
| phone | `equals`, `table-bar` | `chat-emphasis`, `csv-field`, `emoji`, `hyphens`, `field-name` |
| tax code | `equals`, `bullet`, `table-bar` | `chat-emphasis`, `csv-field`, `html-cell`, `field-name` |
| IBAN | `equals`, `table-bar` | `chat-emphasis`, `csv-field`, `html-cell`, `field-name` |
| card | `table-bar` | `chat-emphasis`, `csv-field`, `html-cell`, `field-name` |
| VAT number | `table-bar`, `equals`, `bullet`, `slash`, `announced` (another announcing word) | `chat-emphasis`, `csv-field`, `html-cell` |

`chat-emphasis` is between asterisks; `csv-field` between semicolons; `html-cell` in a cell of a table; `html-link` in
the address of a `mailto` link; `signature-line` on a line of a signature; `emoji` after the sign of a telephone;
`hyphens` with a hyphen between all groups; `field-name` after the name of the field with no colon.

## Foreign names

**Source** of `foreign.txt`: [Wikidata](https://www.wikidata.org/), licence
[CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/), read on 2026-12-23 through its query service by
`foreign.py`. Names only, no person. For Romanian (`ro`), Albanian (`sq`), Arabic (`ar`), Ukrainian (`uk`),
Russian (`ru`), Chinese (`zh`), Hindi (`hi`), Bengali (`bn`), Spanish (`es`) and Tagalog (`tl`): the name items of
the language, and those borne by people with the citizenship of a country where it is spoken (Romania; Albania,
Kosovo; Morocco, Egypt, Tunisia; Ukraine; Russia; China; India; Bangladesh; Peru, Ecuador; the Philippines), with
their labels in `mul`, `en`, `it` and `fr`, so that the common spellings are in. Only Latin letters. At most 1,500
words of a kind for each language, chosen by their hash; Bengali has fewer. A language of this file says where a
word was found, not that it belongs to it: the citizens of a country bear names of many origins.

**How it is measured** (fixed before the first run, and not changed after). 20,000 scopes, seed 16, of 3 first
names and 2 surnames. Each word of a scope comes with equal chance from `foreign.txt` (any word alike, so rare
names are as likely as common ones) or from the lists of the product (as frequent as their residents). One word of
another person arrives, a first name or a surname of `foreign.txt`. It takes a registered token when it is in no
list (`names.Known`), is no ordinary word, has five letters or more, and exactly one word of the scope is one slip
away, comparing lower case with accents. **This case decides**: passed at most 0.2%, with the upper end of the 95%
interval (Wilson) at most 0.5%. The other populations that the script prints are to understand the figure and
decide nothing.

**Result** (2026-12-23): **passed**. The lists of the product hold 2,916 of the 10,775 different first names of
`foreign.txt` (27.1%) and 2,574 of the 12,729 surnames (20.2%), so most of the population is names they do not know.

| Population | Another person takes a registered token | Typing slips recovered |
|---|---|---|
| **scope half foreign, new word foreign (decides)** | **6 of 19,996 = 0.030% (0.014–0.065)** | **82.9% (82.4–83.5)** |
| new word from either, as the scope | 0 of 19,943 = 0% (0–0.019) | 82.4% (81.9–82.9) |
| all foreign, languages mixed | 4 of 19,994 = 0.020% (0.008–0.051) | 81.1% (80.5–81.6) |
| all of one language, drawn for each scope | 10 of 19,973 = 0.050% (0.027–0.092) | 80.1% (79.6–80.7) |
| the worst single language, `bn` | 22 of 19,921 = 0.110% (0.073–0.167) | 75.2% (74.6–75.8) |
| the other single languages | 0.015% to 0.075%; highest upper end 0.124% (`zh`) | 56.6% (`zh`, short names) to 87.8% (`uk`) |

No slip was given to a word other than the one mistyped. In the deciding population there were only 6 different
pairs, each once: *dutta* > *dutra*, *gremo* > *greco*, *lucía* > *luca*, *marma* > *maria*, *parves* > *parvesh*,
*żanna* > *anna* (new word > registered). Not measured: real traffic; how often the people of one scope have
similar names (relatives, "Ivanov" and "Ivanova" when neither is listed) beyond the draw above; names typed with
spellings that Wikidata does not carry.

## First results

**Language models and tokens** (`models.py`, 2026-12-23, medium effort; the design discusses them in S-5). Right answers of 308 for each model
and shape, with 22 runs; about 18 cents in all, first runs included.

| Model | One token per word | altered | Words and person | altered |
|---|---|---|---|---|
| `gpt-6-luna` | 286 | 3 | 306 | 1 |
| `claude-haiku-5-5` | 286 | 0 | 304 | 3 |

**Tokens in tools and long histories** (`models_api.py`, 2026-12-23, medium effort; 95% interval). People and words share one counter,
and the instructions ask to always write `<` and `>`. Measured again on new seeds (from 400) after being chosen on others. Haiku still
declines some value questions, saying it only has references. Without a hint in the text, gender cannot be known (base shape, 70
answers: agrees in 17% on Haiku, 40% on Luna). Spent: $4.29 and $1.93, all trials included.

| | `claude-haiku-5-5` | `gpt-6-luna` |
|---|---|---|
| Altered, prose (602 / 541) | 0.2% (0–0.9) | 0.6% (0.1–1.6) |
| Altered, tools (400) | 0.8% (0.2–2.2) | 0% (0–0.9) |
| the same, before the two changes (400 / 200) | 8.8% (6.2–12.0) | 0.5% (0–2.8) |
| the same, after, also accepting bare tokens (400) | 0% (0–0.9) | 0% (0–0.9) |
| Value right, about 5,000 tokens (120) | 87.5% (80.2–92.8) | 99.2% (95.4–100) |
| Value of another person (120) | 0% (0–3.0) | 0% (0–3.0) |

**Streams** (`streams.py`, same day): 38 answers as they arrived; signatures and encrypted reasoning are replaced by letters `A`.
A token comes in 1 to 5 pieces from Anthropic and 5 to 16 from OpenAI, and `<` often ends a piece. The protocol `responses` of
OpenAI repeats the text in four places, which all have to be restored.

**The stream rewriter (X-5)** (`x5/`, 2026-12-24, two cores, no network). The prototype restores a stream event by
event: prose is searched piece by piece and only the end that can still become a token is held; the arguments of a tool,
and any text that starts as JSON, are held until they end and restored as a document. The criterion: what a client reads
of the restored stream is the same answer restored whole, at every cut. The whole answer is restored by code written
apart, which reads a token with an expression and knows no pieces.

| Check | Cases | Cuts | Result |
|---|---|---|---|
| the 38 recorded streams (958,516 bytes, 3,005 events, 47 texts and arguments, 276 tokens) | 38 | | pass |
| the same, cut in two at every byte, and one byte at a time | 38 | 958,516 | pass |
| written with `\u003c`, with every character as `\uXXXX`, with CRLF; cut at every byte | 114 | 2,532,687 | pass |
| each of the 35 different texts cut in two at every character, in each protocol; then one character a piece | 34,491 | 1,441,851 | pass |
| each text ended at every character, with the last events of the stream and without | 51,264 | | pass |
| four texts at once (two choices, a text and two tool calls; four blocks; four items), pieces as recorded, 400 orders | 2,400 | 783,275 | pass |
| the brackets of the tokens written as escapes inside the text, cut at every character | 33,072 | | pass |
| values with a quote, a backslash, a new line, and values written as tokens | 25,632 | | pass |
| random texts made of the parts of tokens, escapes and JSON, in random pieces, against the whole | 2,000,000 | | pass |
| what is held; a megabyte of the worst texts | 44 | | pass |

A cut at every byte is run so: the stream is restored event by event, and for every byte of every event a copy of the
rewriter as it was before the event takes the event in two chunks; it must write the same bytes and be left in the same
state. One cut in 257 is also run from the first byte to the last.

- **What is held.** Prose: 27 bytes at most on the recordings, 42 on the random texts; the bound is one token. Arguments
  are held whole: the longest recorded is 228 bytes.
- **What changes.** 1,948 of 3,005 events: a piece of text, or in `responses` the number of the event. 18 events are
  added, each to carry the end of a text before the event that closes it. An event with no text is byte for byte.
- **Time.** A megabyte of plain text fed one byte at a time: 0.17 s. The worst text found (a bracket and 118 spaces,
  again and again, a byte at a time): 9 to 10 s a megabyte, because the prototype reads the held end again at every piece. The
  product keeps the state of the reading between pieces.
- **Not covered**: tokens without brackets; documents inside strings and numbers written back as numbers (`jsontext`
  has its own tests); a stream that is not valid SSE.

**Recognizers**, test half, threshold 0.5, spans extended to whole words. A value counts only if fully covered.

| Engine | Names | Addresses | Harmless words marked |
|---|---|---|---|
| spaCy `it_core_news_lg` | 68% | 3% | 467 |
| `Italian_NER_XXL_v2`, int8 | 78% | 94% | 185 |
| `deberta-base-italian-uncased-ner`, weights in 8 bits | 80% | 84% | 31 |
| the last two together | **91%** | **98%** | 212 |

Together they pass the target of 95% on addresses; nothing passes it on names. The weak points are the same for all: surnames alone, surname before name,
names that are common words.

**Rules and lists**, holdout half, used for this measure only. The rules were written on the tuning half; the
errors of the test half had been seen before. The same person wrote the rules and the holdout, so the
separation is not perfect.

| Engine | | Names | Addresses | Harmless words marked |
|---|---|---|---|---|
| `Italian_NER_XXL_v2`, int8 | alone | 78.3% | 94.0% | 110 |
| | with rules | 79.6% | 98.6% | 114 |
| | with rules and lists | 87.4% | 98.9% | 234 |
| `deberta-base-italian-uncased-ner`, 8 bits | alone | 75.5% | 95.7% | 117 |
| | with rules | 78.1% | 99.9% | 122 |
| | with rules and lists | **90.7%** | **100%** | 137 |
| both | alone | 88.4% | 99.7% | 212 |
| | with rules | 89.4% | 100% | 216 |
| | with rules and lists | **93.2%** | **100%** | 340 |
| none | with rules and lists | 72.3% | 36.1% | 10 |

The lists hold 7,848 first names and 76,311 surnames. They contain 43 of the 50 first names and 19 of the 20
surnames of the holdout: a population with more foreign names would gain less.
What is still missed with DeBERTa, rules and lists: surnames alone (75% found), names with a typing error
(62%), names that are common words (82%).

On 1,490 ordinary Italian sentences from Tatoeba, not used to build the lists, DeBERTa marks 23 harmless words
of 8,606 alone and 33 with rules and lists; the two engines together 38 and 62.

**Models already trained for this**, same holdout, 32-bit weights, threshold 0.5. `OpenMed` publishes a family of
models for personal data in Italian (Apache-2.0), trained on the synthetic
[AI4Privacy](https://huggingface.co/datasets/ai4privacy/pii-masking-400k) sentences; its cards report 96-97% F1
on that dataset. Only their labels for names and places are counted here.

| Model | Names, alone | Names, with rules and lists | as written | in lower case | Addresses, with rules and lists |
|---|---|---|---|---|---|
| `osiria/deberta-base-italian-uncased-ner` (8 bits) | 75.5% | **90.7%** | 95.4% | **84.8%** | **100%** |
| `OpenMed-PII-Italian-mSuperClinical-Large-279M` | **78.8%** | 87.7% | **98.7%** | 73.8% | 87.6% |
| `OpenMed-PII-Italian-SuperClinical-Base-184M` | 53.6% | 80.2% | 96.1% | 60.6% | 62.3% |
| `OpenMed-PII-Italian-EuroMed-Large-210M` | 36.3% | 80.7% | 94.4% | 64.1% | 53.5% |
| `OpenMed/privacy-filter-multilingual-v2` | 53.4% | 82.4% | 96.4% | 64.5% | 65.9% |
| the first two together | 90.0% | 94.1% | 99.7% | 87.2% | 100% |

`OpenMed-PII-Italian-SuperClinical-Large-434M` was tried on 692 messages: 84.8% of names with rules and lists,
against 93.8% for the first model on the same ones. The columns "as written" and "in lower case" split the one before by
the way the message is written: these models lose the names written without capitals, 42% of the messages here.

Separating punctuation with spaces, as the card of the first model does, changes little: 91.1% of names.
It makes surnames with an apostrophe worse, so the text is passed as it is. On 288 messages with 12 of them
("D'Amato", "Dell'Olio"), made apart and used to write one more rule, the model alone finds 75% with the text as
it is and 61% with separated punctuation. That rule came after the tables above.

**`rizzoaiacademy/rizzo-pii-0.3B`** (MIT, a ModernBERT from `mmBERT-base`, trained on about 745,000 rows, 45% of
them Italian, partly synthetic legal prose), weights in 8 bits, all its labels counted, same holdout:

| | Names | at least | Addresses | at least | Harmless words marked |
|---|---|---|---|---|---|
| alone | 87.7% | 85.8% | 53.3% | 50.2% | 154 |
| with rules | 88.5% | 86.6% | 97.2% | 96.0% | 169 |
| with rules and lists | **95.8%** | 94.5% | **98.4%** | 97.4% | 178 |
| the DeBERTa above, with rules and lists | 90.7% | 89.0% | 100% | 99.6% | 137 |

It is better than the DeBERTa on names in lower case (93% against 85%), surnames alone (94%, 75%), typing errors
(87%, 62%) and common words (91%, 82%). On 1,352 sentences without names it marks 45 harmless words of 7,796,
against 31. The 8-bit version loses nothing compared with the original.

`shrink.py` cuts its vocabulary from 256,000 to 58,882 entries: those used by Italian sentences, names, surnames
and towns, plus letters and bytes, so that any text can still be read. The rest of the network is untouched.
Quality on the holdout: 95.7% of names, 98.4% of addresses, 210 harmless words marked instead of 178.

Memory on 2 vCPU with ONNX Runtime, for the recognizer alone. The steady value is what stays in use; the peak is
reached while a text of 1,500 characters goes through, whole or in parts of about 400 characters.

| | On disk | Steady | Peak, whole | Peak, in parts | 1,500 characters, in parts |
|---|---|---|---|---|---|
| Rizzo-PII, 8 bits | 307 MB | 561 MB | 1,037 MB | 734 MB | 0.9 s |
| **the same, vocabulary cut** | **162 MB** | **352 MB** | 889 MB | **352 MB** | 0.8 s |
| DeBERTa, 8 bits | – | 597 MB | 758 MB | 597 MB | 0.9 s |

The whole-text peak changes by some 200 MB from one run to another. The effect on coverage of dividing a long text
has not been measured: the corpus has only short messages.

Two GLiNER trained for Italian were tried on 346 messages, with rules and lists:
`DeepMount00/GLiNER_PII_ITA` 94.8% of names, `19Peppe95/gliner2-base-ita-v3` 96.0%; both under 63% on addresses.

The design no longer joins names: each word has its token (S-5). The next table is one of the reasons.

**Joining the forms of a name**, 40 dialogues for each of 13 cases. A dialogue is counted if it happens at
least once. The last case, a full name followed by *another* person called by first name only, was added later:
without it "longer form first" looked free of wrong unions, and it is not.

| Rule | One person split | Two people joined | Wrong value restored |
|---|---|---|---|
| first name as key, with `nameparser` | 240 | 200 | 123 |
| one token per written form | 400 | 0 | 0 |
| same words in any order | 360 | 0 | 0 |
| **same words, or a form declared by the caller** | **120** | **0** | **0** |
| words contained, both ways | 80 | 80 | 0 |
| words contained, longer form first | 160 | 40 | 0 |
| the same, correcting typing errors with the lists | 121 | 40 | 0 |

"Declared" means that the caller gave the names of all the people of the dialogue. If the other person is not
declared, a first name alone is still attributed to the declared one.

The cases weigh the same whatever their frequency in real life, so the totals only rank the rules. A typing error is corrected only
when the word is no known name and one single word of the scope is one slip away from it. "Words
contained" is the *word inclusion* rule of
[Lee et al., 2013](https://aclanthology.org/J13-4004.pdf), section 3.3.5.

**Typing errors against registered names**, 20,000 invented scopes with three first names and two surnames, drawn
by their real frequency. A typing error is one letter exchanged, missing, doubled or hit beside. "Told by
mistake" means that the word of another person was taken for an error in a registered name.

| Rule | Errors recovered | Other person, told by mistake | The same, surname in no list |
|---|---|---|---|
| same word only | 0% | 0% | 0% |
| one slip | 99.9% | 0.47% | 0.08% |
| **one slip, neither a listed name nor an ordinary word** | **91.2%** | **0.00%** | **0.06%** |
| the same, five letters or more | 81.8% | 0.00% | 0.04% |

What is lost is mostly an error that gives another real name ("Mario", "Maria"), so short names suffer more: 78%
with four letters, 95% with seven. The figures say what happens once a word is compared; they do not say whether
the recognizer found it. Searching the registered names in all the words of messages without names marked one
word out of 8,563. Surnames "in no list" are rare surnames of Reggio Emilia treated as unknown; real foreign names
may behave differently. Two errors in one word are never recovered.

**Short forms** come from a list of 106 written by hand ("Betta", "Elisabetta"). In 0.8% of the scopes one fits
two registered names. About a quarter are also names by themselves ("Franco", "Lisa"). How many short forms in
real use the list misses was not measured.

**Texts with JSON inside**, 400 invented documents (customer cards, agendas, names used as keys, JSON inside a
sentence), reduced Rizzo-PII with rules and lists. Three ways to give them to the recognizer:

| | Names | Names used as keys | Addresses | Harmless words | Time, 2 vCPU |
|---|---|---|---|---|---|
| **the whole text** | 772 of 773 | 181 of 187 | 60 of 60 | 62 | 271 ms a document |
| each value alone | 768 of 773 | not analysed | 60 of 60 | 187 | 170 ms |
| each value after its key | 773 of 773 | not analysed | 60 of 60 | 127 | 200 ms |

The structure does not disturb the recognizer, it helps it: a value alone has no context. **Dates did**: 1,629
dates, times and numbers were taken for personal data. Two corrections, neither of which changes the coverage
of the holdout by more than one name: a word with a digit is no name (harmless words of the holdout go from 210
to 132), and the labels of the model for dates, times and ages do not count as a hint.

The same on what the first integrator really sends to a model, conversations of its test bench with invented people,
tool calls and tool results included: 579 of 579 occurrences of names, and 54 harmless words marked in 31,800,
40 of which are one word. There are only four different names, all common, so this confirms the handling of the
structure and not the coverage of names.

**The model of the vault**: 4,000 random histories of 25 calls (protect, register, remove, erase) break no
invariant. Removing any one of its eight rules breaks at least one (`--explain`). It has one caller at a time.

**First name or surname** (`roles.py`), first names of Vicenza with surnames of Matera, as frequent as they are there, 23,680 cases:

| | `nameparser` 1.1.3 | Position and lists | The same, without the lists of those two towns |
|---|---|---|---|
| first name first | 98.6% | 99.9% | 99.9% |
| surname first | 0% | 99.8% | 99.6% |
| first name alone | 100% | 100.0% | 100.0% |
| surname alone | 0% | 96.9% | 76.5% |
