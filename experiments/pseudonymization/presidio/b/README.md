# Presidio's rule recognizers against the v0.7 patterns

Trial B of [`recognition-design.md`](../../../../planning/proposals/recognition-design.md), run on 2026-12-29.
presidio-analyzer 2.2.366, no language model (`NoOpNlpEngine`), score threshold 0; the Go side is `pattern.Find`
with the six kinds asked together. All data is invented.

## Verdict

Rule: adopt a recognizer as it is if its recall is at most one point under v0.7 and it marks no more harmless text.

| Recognizer | Recall, Presidio / v0.7 | Harmless findings, Presidio / v0.7 | Verdict | Visible cause |
|---|---|---|---|---|
| E-mail | 100 / 100; conversations 74.00 / 100 | 0 / 0 | **not met on the conversations**, met on the structured corpus | every miss is a domain under `.example`: a domain with no public suffix is refused (`.local`, `.lan`, `.internal` too) |
| IBAN | 88.70 / 100 | 0 / 1 | **no** (-11.3) | tab, line break, no-break and narrow no-break space inside the value |
| Card | 61.55 / 99.50 | 0 / 0 | **no** (-38) | 18-19 digits, numbers that start with 2, the same four separators, some grouped 13-17 digits |
| Phone | 95.80 / 100 | 118 / 66 | **no** (-4.2, and 52 more) | tab, line break, narrow no-break space; dates, times and ticket codes are taken as phones |
| Tax code | 0 / 100 as the corpus is; 83.00 / 100 redrawn | 0 / 0 | **no** (-17) | town code `A000` refused (corpus artifact); a code written in groups is never found |
| VAT number | 83.00 / 100 | 4 / 0 | **no** (-17, and 4 more) | the `IT` prefix; eleven-digit order numbers with a right check digit and an office code that does not exist |

Recall is on `structured-measure.jsonl` (2,000 values of each kind). That corpus was made for the v0.7 patterns, and
they were corrected on earlier draws of it until they passed: it favours v0.7.

## Recall and harmless findings

A value is found when one finding of its kind holds all of it. A finding is harmless text when it overlaps no
labelled value of any kind. "By hand": the recognizers built in Python, as in `../rules.py`, and not from a
configuration; the only difference is that the IBAN expression is then case-sensitive.

| Corpus | Kind | Values | Presidio | Presidio by hand | v0.7 |
|---|---|---|---|---|---|
| structured-measure | e-mail | 2,000 | 100.00 | 100.00 | 100.00 |
| | IBAN | 2,000 | 88.70 | 80.20 | 100.00 |
| | card | 2,000 | 61.55 | 61.55 | 99.50 |
| | phone | 2,000 | 95.80 | 95.80 | 100.00 |
| | tax code | 2,000 | 0.00 | 0.00 | 100.00 |
| | VAT | 2,000 | 83.00 | 83.00 | 100.00 |
| structured-mistyped (one character wrong) | IBAN | 2,000 | 0.00 | 0.00 | 100.00 |
| | tax code | 2,000 | 0.00 (70.85 redrawn) | | 100.00 |
| | card | 300 | 0.00 | 0.00 | 0.00 |
| | VAT | 300 | 0.00 | 0.00 | 0.00 |
| conversations (holdout + test) | e-mail | 500 | 74.00 | 74.00 | 100.00 |
| | IBAN | 498 | 100.00 | 58.03 | 100.00 |
| | phone | 504 | 100.00 | 100.00 | 100.00 |
| | tax code | 498 | 0.00 (100.00 redrawn) | | 100.00 |

v0.7 asked one kind at a time gives the same figures, except card on structured-measure: 100.00 and not 99.50.

| Harmless findings | Lines | Presidio | v0.7 |
|---|---|---|---|
| structured-negative | 2,400 | 118 phone, 4 VAT | 66 phone, 1 IBAN |
| structured-measure, mistyped, conversations | 22,137 | 0 | 0 |
| other Italian texts (names, addresses, medicines, long texts, edge cases) | 6,749 | 0 | 0 |

The 118 phones of Presidio by category: wrong VAT number 47, order number 22, date 20, time 16, other shapes 13.
The 66 of v0.7: order number 37, wrong VAT number 28, other 1. Examples:

| Who | Kind | Marked |
|---|---|---|
| Presidio | phone | `08.07.2027`, `03-08-24`, `09.02.2023`, `04.00-08.00`, `064000` (in `20190125_064000`), `32866058652` |
| Presidio | VAT | `22524597634`, `10376861349`, `08043508590`, `08994419540` (the finding takes the space that follows) |
| v0.7 | phone | `810924540`, `8896964271`, `314209412`, `3204603607`, `07103321794` |
| v0.7 | IBAN | a piece of a UUID |

Scores: e-mail, card and VAT 1.0; IBAN 1.0, or 0.5 when only the upper-case form passes the format; phone 0.4 always;
tax code 1.0 with a right check character and 0.3 with a wrong one. A threshold above 0.3 would lose the wrong ones,
and one that removes the phone's false positives removes all phones. Context words change no score with this engine.

### Misses by writing (structured-measure)

| Kind | Writing | Missed / all |
|---|---|---|
| card | 18-19 digits, any writing | 558 / 558 |
| card | 13-17 digits, starting with 2 | 33 / 33 |
| card | 13-17 digits with tab, line break or a no-break space | 148 / 148 |
| card | 13-17 digits with plain space or hyphen | 30 / 75 |
| card | 13-17 digits, no separator | 0 / 1,186 |
| IBAN | tab, line break, no-break or narrow no-break space | 226 / 226 |
| IBAN | none, space, hyphen | 0 / 1,774 |
| phone | tab, line break, narrow no-break space | 84 / 84 |
| VAT | `IT` in front | 340 / 340 |
| tax code (redrawn) | in groups | 340 / 340 |

"Redrawn": `causes.py` puts the town code `M999` (also non-existent, but accepted) in place of `A000` and computes
the check character again, keeping a wrong one wrong. The other 243 misses of the mistyped tax codes have a wrong
character that breaks the shape of the code.

## Harmless findings in five languages

`languages/corpus/*-measure.jsonl`, 990 texts and 5,000-5,800 harmless words each. Findings, and per 100 harmless words.

- **default**: what `load_predefined_recognizers` gives for the language of the text.
- **every country**: all 83 recognizer classes that carry a country, also those off by default, on every text,
  with the international ones.
- **international + Italy**: the international ones on by default and Italy's five, on every text.

| Configuration | it | en | fr | de | es | all |
|---|---|---|---|---|---|---|
| default | 0 | 0 | 0 | 0 | 0 | 0 |
| every country | 56 (1.04) | 5 (0.09) | 11 (0.19) | 24 (0.48) | 30 (0.55) | 126 (0.46) |
| international + Italy (phone regions default or IT) | 0 | 0 | 0 | 0 | 0 | 0 |
| v0.7 | 0 | 0 | 0 | 0 | 0 | 0 |

| Type (every country) | it | en | fr | de | es | Score | Examples |
|---|---|---|---|---|---|---|---|
| IN_PAN | 34 | 3 | 9 | 22 | 24 | 0.01 | `attenzione`, `spedizione`, `neighbours`, `recommandé`, `Stammdaten` |
| DE_KFZ | 16 | 2 | 2 | 0 | 0 | 0.3 | `per le 16`, `pay is 80`, `est de 212` |
| US_DRIVER_LICENSE | 6 | 0 | 0 | 2 | 0 | 0.3 | `F24`, `e15` |
| UK_VEHICLE_REGISTRATION | 0 | 0 | 0 | 0 | 6 | 0.15 | `las 10 a` |

These texts hold few numbers (342 harmless words with a digit). The same configurations on `structured-negative.jsonl`
(2,400 Italian texts of dates, amounts, times, order numbers):

| Configuration | Texts with a finding | Findings | Largest types |
|---|---|---|---|
| default | 383 | 392 | date 246, phone 139, VAT 4, UUID 3 |
| every country | 1,507 | 2,911 | US driver license 735, US bank number 652, DE postcode 352, IN PAN 265, date 246, phone 139 |
| international + Italy | 383 | 392 | as default |
| international + Italy, phone IT | 360 | 371 | date 246, phone 118, VAT 4, UUID 3 |
| v0.7 | - | 67 | phone 66, IBAN 1 |

## Phones

Each writing alone and inside a sentence: same result.

| Writing | Presidio, IT | Presidio, only international | v0.7 | E.164 |
|---|---|---|---|---|
| `342 000 1234`, `342-000-1234`, `(342) 000.1234`, `342/0001234`, `0039 342 000 1234` | found | not found | phone | +393420001234 |
| `+39 342 000 1234` | found | found | phone | +393420001234 |
| `02 1234 5678` | found | not found | phone | +390212345678 |
| `+44 20 7946 0958` | found | found | phone | +442079460958 |
| `01234567897` (a VAT number) | **phone** | not found | **phone** | +3901234567897 |
| `ordine 3420001`, `1.234,56`, `12/03/2024`, `2024-03-12 10:30` | - | - | - | |
| 16-digit card, IBAN | - | - | card, IBAN (not phone) | |

`supported_regions=()` finds nothing, not even `+39`. "Only international" is `("ZZ",)`, the code of no region.
Presidio's default regions (no IT) gave the same results as IT on this list.

## The protective behaviours of v0.7

| Case (10 invented strings each) | v0.7 | Presidio |
|---|---|---|
| Tax code, wrong check character: plain, lower case, after `CF:`, in JSON, in a sentence, with a letter for a digit | taken | **taken too**, score 0.3 |
| Tax code, wrong check character, in groups | taken | missed |
| Right checksum, unknown office code, after `p.iva`, `partita iva:`, `P. IVA`, `vat=`, `c.f.` | taken | taken |
| The same, with no announcing word | left | **taken** (the word plays no part) |
| The same, `p.iva IT...` | taken | missed |
| Wrong check digit after `p.iva` | left | left |

So Presidio keeps the tax-code behaviour (except in groups). It has no VAT rule by announcing words: it takes every
eleven digits with a right check digit, announced or not.

## Run it

From the root of the repository, with a Python that has `presidio-analyzer` 2.2.366, and Go. `causes.py` reads what
`kinds.py` wrote. Raw findings go to `$B_OUT` (the default is a session scratch folder: set it).

```sh
export B_OUT=/tmp/presidio-b
B=experiments/pseudonymization/presidio/b
python -B $B/kinds.py          # part 1: recall and harmless findings
python -B $B/causes.py         # part 1: redrawn tax codes, misses by writing
python -B $B/fp_languages.py   # part 2
python -B $B/phones.py         # phones
python -B $B/protect.py        # protective behaviours
```

`gofind.go`, the Go side, asked the checked patterns of v0.7; it went with them, so what calls `go` of `common.py`
cannot be run again. `common.py` makes the e-mail recognizer
use the list of public suffixes shipped with `tldextract`, so that nothing is downloaded.

## Not measured

- Time and memory.
- The tuning parts of the corpora.
- Names and addresses, the language model, any change to a recognizer or a setting of one other than phone regions.
- Any other way of asking v0.7 than `pattern.Find` on the whole text: not the escapes of JSON strings, nor the whole
  pipeline of the module.
- A finding of the wrong kind on a labelled value is not counted anywhere.
