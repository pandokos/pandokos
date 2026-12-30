# Fixed-shape kinds: Presidio stock, Presidio with the v0.7 shapes, and no Presidio

Trial G, run on 2026-12-30, on the inputs and the counting of [trial B](../b/README.md). presidio-analyzer 2.2.366,
phonenumbers 9.0.46, Python 3.13, Go 1.27.5. Nothing was tuned: the shapes were written and checked on invented
strings before the first measure, and the first result is the one reported.

- **P0**: Presidio's stock recognizers (trial B's "presidio" configuration; the figures of trial B come out again).
- **P1**: the same classes with the v0.7 shapes as `patterns=[...]` (`p1.py`). Phone stays stock.
- **P1v**: P1, with a wrong check digit returned with a low score and not dropped (IBAN, card, VAT; the tax-code
  class already does it).
- **N**: the v0.7 patterns, in Go (`pattern.Find`) and ported to plain Python (`v07.py`, `v07_checks.py`). The two
  give the same findings on every input of the trial and on 420,000 random invented strings (`fuzz.py`), so one
  column stands for both.
- **model**: `Horizon-Labs/pii-redactor-base` (our 8-bit ONNX), probabilities added, 0.09, whole words, person and
  address, as in `../c`. **model+**: the same reading with the model's own labels for fixed-shape values added
  (EMAIL, PHONE, CREDIT_CARD, BANK_ACCOUNT, TAX_ID, NATIONAL_ID, ACCOUNT_ID). model+ was not asked for; its label
  list was fixed before its first run.

## Values found, %

A rule finds a value when one finding of its kind holds all of it. The model finds it when its spans, of any type,
cover all its letters and digits. A union finds it when either does.

| Input | Kind | Values | P0 | P1 | P1v | N | model | model+ | P1+model | N+model | P1+model+ | N+model+ |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| structured-measure | e-mail | 2,000 | 100 | 100 | 100 | 100 | 0.00 | 98.50 | 100 | 100 | 100 | 100 |
| | IBAN | 2,000 | 88.70 | 100 | 100 | 100 | 0.15 | 97.00 | 100 | 100 | 100 | 100 |
| | card | 2,000 | 61.55 | 100 | 100 | 99.50 | 0.15 | 99.30 | 100 | 99.50 | 100 | 100 |
| | phone | 2,000 | 95.80 | 95.80 | 95.80 | 100 | 1.20 | 99.40 | 97.00 | 100 | 100 | 100 |
| | tax code | 2,000 | 0.00 | 100 | 100 | 100 | 0.25 | 47.10 | 100 | 100 | 100 | 100 |
| | VAT | 2,000 | 83.00 | 100 | 100 | 100 | 0.00 | 100 | 100 | 100 | 100 | 100 |
| conversations | e-mail | 500 | 74.00 | 74.00 | 74.00 | 100 | 0.00 | 98.60 | 74.00 | 100 | 99.60 | 100 |
| | IBAN | 498 | 100 | 100 | 100 | 100 | 0.00 | 96.39 | 100 | 100 | 100 | 100 |
| | phone | 504 | 100 | 100 | 100 | 100 | 0.40 | 100 | 100 | 100 | 100 | 100 |
| | tax code | 498 | 0.00 | 100 | 100 | 100 | 0.20 | 71.08 | 100 | 100 | 100 | 100 |
| mistyped | IBAN | 2,000 | 0.00 | 0.55 | 100 | 100 | 0.20 | 97.25 | 0.75 | 100 | 97.25 | 100 |
| | tax code | 2,000 | 0.00 | 100 | 100 | 100 | 0.25 | 45.90 | 100 | 100 | 100 | 100 |
| | card | 300 | 0.00 | 0.00 | 100 | 0.00 | 0.00 | 99.00 | 0.00 | 0.00 | 99.00 | 99.00 |
| | VAT | 300 | 0.00 | 0.00 | 100 | 0.00 | 0.00 | 100 | 0.00 | 0.00 | 100 | 100 |
| tax codes redrawn: measure | tax code | 2,000 | 83.00 | 100 | 100 | 100 | 0.30 | 57.05 | 100 | 100 | 100 | 100 |
| conversations | tax code | 498 | 100 | 100 | 100 | 100 | 1.81 | 74.50 | 100 | 100 | 100 | 100 |
| mistyped | tax code | 2,000 | 70.85 | 100 | 100 | 100 | 0.40 | 56.10 | 100 | 100 | 100 | 100 |

## Harmless text

Findings that overlap no labelled value; and, in brackets, harmless words marked per 100.

| Input (lines) | P0 | P1 | P1v | N | model | P1+model | N+model | model+ | P1+model+ | N+model+ |
|---|---|---|---|---|---|---|---|---|---|---|
| structured-negative (2,400) | 122 (0.77) | 123 (0.78) | 996 (9.56) | 67 (0.44) | (6.25) | (7.01) | (6.65) | (14.84) | (15.08) | (14.85) |
| structured measure and mistyped, conversations (22,137) | 0 | 0 | 0 | 0 | (1.20) | (1.20) | (1.20) | (1.26) | (1.26) | (1.26) |
| other Italian (6,749) | 0 | 0 | 100 (0.62) | 0 | (1.64) | (1.64) | (1.64) | (1.69) | (1.69) | (1.69) |
| five languages (4,950) | 0 | 0 | 7 (0.11) | 0 | (1.83) | (1.83) | (1.83) | (1.84) | (1.84) | (1.84) |

By kind on structured-negative: P0 118 phone, 4 VAT; P1 118 phone, 5 VAT; P1v 398 card, 360 VAT, 120 IBAN, 118
phone; N 66 phone, 1 IBAN. structured-negative holds wrong VAT and card numbers and counts them as harmless, while
structured-mistyped counts a mistyped value as one to find: what P1v and model+ gain there they lose here.

## Phones, dates and times

P0 and P1 share the recognizer. `leniency` is a constructor argument of Presidio's `PhoneRecognizer`, so it is a
setting and no code. Regions: IT. Harmless findings are over all the non-redrawn inputs.

| Way | Harmless phones | of which dates / times | Found, measure | Found, conversations | Listed writings found, E.164 right |
|---|---|---|---|---|---|
| Presidio, leniency 0 (POSSIBLE) | 1,120 | 183 / 43 | 95.80 | 100 | 16/16, 16 |
| Presidio, leniency 1 (default) | 118 | 20 / 16 | 95.80 | 100 | 16/16, 16 |
| Presidio, leniency 2 (STRICT_GROUPING) | 82 | 0 / 0 | 95.80 | 100 | 16/16, 16 |
| Presidio, leniency 3 (EXACT_GROUPING) | 82 | 0 / 0 | 92.95 | 74.21 | 14/16, 14 |
| N (Go and Python) | 66 | 1 / 0 | 100 | 100 | 16/16, 16 |

Every way also takes the VAT number `01234567897` of the list as a phone; leniency 0 takes `ordine 3420001` too.
The E.164 form of a finding of N is what `phonenumbers` says of the text found: v0.7 itself gives no E.164.

## Where P1 and N differ, and why

| Difference | Values | Cause |
|---|---|---|
| e-mail, conversations: N only | 130 | the class refuses a domain with no public suffix (`.example`) |
| mistyped IBAN: N only | 1,989 | the class drops a wrong check digit; v0.7 keeps an Italian IBAN |
| card, measure: P1 only | 10 | v0.7 keeps one of two overlapping findings and names it by the longest; asked alone it finds them (trial B) |
| phone, measure: N only | 84 | stock phone recognizer: tab, line break, narrow no-break space |

## Size and cost

| | Code lines (no blank, comment, docstring) |
|---|---|
| P1 (`p1.py`) | 45, of which 6 are the P1v variant |
| plain port: patterns (`v07.py`) | 488 |
| plain port: checks and tables (`v07_checks.py`) | 138 |
| Go package `pattern` | 1,005; it also calls about 220 lines of `canon`, and its key function |

Rules only, in process, 26,686 texts of 69 characters on average, median of three interleaved runs, one thread:

| | mean ms | p50 ms | p95 ms | max ms | peak MB |
|---|---|---|---|---|---|
| P0 | 0.125 | 0.112 | 0.197 | 6.8 | 110 |
| P1 | 0.393 | 0.308 | 0.509 | 63 | 113 |
| Python port | 0.136 | 0.103 | 0.194 | 24 | 24 |

## What each side brings

In P1, Presidio gives, and the port had to write: the IBAN remainder and a format for each country (the port: the
remainder and a table of lengths), Luhn, the check character of the tax code, the VAT check digit, the public-suffix
check of an e-mail domain (the port has none, on purpose), the running of the expressions with a timeout, the removal
of results held by others, scores, the engine and registry, and the context enhancement (it changed nothing in trial
B). Phones: the `phonenumbers` library with its regions and E.164.

P1 still needs code or settings of ours: the expressions; one pattern for each length of IBAN and card, to stand for
"every shorter run of whole groups"; `replacement_pairs` with all the separators, and the `IT` prefix among them for
VAT; a subclass for the tax code, whose class has no `replacement_pairs` and raises on a space.

The port has, and Presidio's classes cannot do without overriding `analyze` (a `validate_result` sees only the text
matched): no card or VAT number cut from a date; a VAT number taken only if its office is known or a word announces
it; a wrong check digit kept for an Italian IBAN only; phones announced by a word, and dates, amounts, money, file
stamps and pieces of long numbers left out; runs of several phones split; every run of whole groups tried, from every
start; one finding where two kinds overlap. Card networks are in v0.7's card check; P1 keeps the class's Luhn alone.

## How the shapes were translated

v0.7 has no expression for a value: `pattern.Find` cuts runs of groups and judges their shape in code. `p1.py`
writes each shape as an expression, and the port ports the code. The only Go (RE2) expressions are the three of
dates, times and amounts: their text is unchanged, and Python uses `fullmatch` in place of `^...$`, since `$` also
matches before a final line break. Other changes of form:

- The spaces that Go maps to one (`unicode.Zs`, tab, line break) are listed, since `re` has no `\p{Zs}` and `\s`
  holds more.
- A group boundary is "no letter or digit goes on", or right after a percent escape. P1 does not have the rest of
  `canon.Joined` (combining marks, changes of alphabet).
- The port reads the alphabet of a letter from its Unicode name, and measures in characters some bounds that Go
  measures in bytes.
- A Presidio pattern gives non-overlapping matches: P1 loses a value that starts inside an earlier match of the same
  length.

## Run it

```sh
# from the root of the repository; V: presidio-analyzer 2.2.366, onnxruntime, tokenizers, numpy; and Go
export G_OUT=/tmp/presidio-g HF_HUB_OFFLINE=1 PYTHONDONTWRITEBYTECODE=1 MULTI=/some/folder   # MULTI: ../../languages
G=experiments/pseudonymization/presidio/g
python $G/fuzz.py 0 21                                   # the port against Go
python $G/measure.py                                     # rules on every input
python $G/model_cache.py; python $G/model_cache.py fixed # the model, about 30 minutes each on 2 threads
python $G/report.py; python $G/phones.py; python $G/cost.py
```

## Not measured, not verified

- A P1v that keeps a wrong check digit for Italian IBANs only, as v0.7 does; P1 with leniency 2 as a whole run; P1
  without the per-length patterns.
- The time and memory of the Go patterns, and of any way with the model.
- What model+ finds, kind by kind, on the right label: any span of the model counts.
- The port beyond equality of findings with Go: it has no test suite of its own.
- The corpora favour v0.7, whose patterns were corrected on earlier draws of `structured-measure` until they passed;
  P1 copies those shapes and inherits that advantage.
