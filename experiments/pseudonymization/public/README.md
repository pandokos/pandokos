# Measure 5: texts this project did not write

How much do the figures seen so far depend on the project's own invented texts? The same model and the same two sets
of rules on three public sets, run on 2026-12-30. presidio-analyzer 2.2.366, onnxruntime 1.32, tokenizers 0.23,
Python 3.13. No rule, label group or threshold was changed.

- **P0**: Presidio's classes as they are, general (e-mail, IBAN, card, phone, IP, MAC, URL) and of the country of the
  text; phone regions of that country. **P**: the same with the v0.7 shapes (`../presidio/g/p1.py`). For English the
  countries are the United Kingdom and the United States; Presidio has nothing for France.
- **N**: the v0.7 patterns in plain Python (`../presidio/g/v07.py`), all of them on every text.
- **model**: our 8-bit `horizon-base`, probabilities of the labels of a kind added, 0.09, whole words. "Names and
  addresses" reads PERSON, STREET_ADDRESS, POSTCODE and LOCATION; "every kind" reads all 29 labels in the groups of
  step 3 of `planning/proposals/recognizer-on-presidio.md`.

## Answer

- **The project's texts did not flatter the model.** On names and addresses they are harder than the public ones of the
  same sort: 93.0 and 87.8 there, 98.4 and 98.4 on public financial documents.
- **They did flatter the v0.7 patterns**, outside Italy: phones 100% there, 51% on English documents and
  81% on Spanish. In Italian the phones hold: 98.8%.
- **They were unkind to stock Presidio** on IBANs (88.7% there, 99.1% here) and cards (61.6%, 76.4%).
- **With the model reading every kind, P and N are the same** within a point, but for phones (93.8 and 96.1), mostly
  numbers that do not exist, and Italian tax codes in texts of other languages, where P runs no Italian rule (40 values:
  97.5 and 100).
- **Two weaknesses the project's texts did not show**: the model leaves famous people in clear (43% found, against 97%
  of little-known ones), and the v0.7 patterns take ordinary prose for an IBAN.

## The sets

| Name here | Set | Languages | Texts used | How they were made | Licence |
|---|---|---|---|---|---|
| finance | `gretelai/synthetic_pii_finance_multilingual`, revision `7b844d16738527a04264f50214cb426a4cea0897` | all five | 1,000 a language | documents written by a language model with drawn values; annotated by a program and a recognition model, spot-checked by people | Apache-2.0 |
| encyclopedia | `Babelscape/multinerd`, test files, revision `2814b78e7af4b5a1f1886fe7ad49632de4d9dd25` | all five | 2,000 sentences a language | people wrote the sentences (Wikipedia, Wikinews); persons and places; annotated by a program (the paper also speaks of a manual test set, see the end) | CC BY-NC-SA 4.0, "only non-commercial research" |
| templates | `microsoft/presidio-research`, `data/synth_dataset_v2.json`, branch `master` | English | 1,500 (209 templates) | templates filled with drawn values; the sample data of Presidio's own evaluation | MIT |

Finance is the only one found with all five languages and most kinds that the model does not name as training. Encyclopedia is the
only text here written by people. Templates is the ground of Presidio, as ours is the ground of v0.7.

From finance: 500 texts drawn at random, and 500 among those with a value of fixed shape. Words outside the
annotations are counted on the first 500 only.

**The licence of encyclopedia** allows research that is not commercial. Whether a measure that guides a product is
that is for the maintainer to judge. If not, drop it: the rest stands without it.

### Was the model trained on them?

Its card names three training sets: `ai4privacy/pii-masking-openpii-1.5m`, `nvidia/Nemotron-PII`,
`gretelai/gretel-pii-masking-en-v1`. None of the three sets here is named. The third is by the publisher of finance, so
its texts were compared (`overlap.py`): 1.4% of the runs of eight words of the English documents are in common (0.1%
of the Italian), no text has half of them, and 3 names and no address are in common. No copy, then, but the same
sort of invented text, with values from the same sort of generator: **finance is likely to favour the model.** The other two training sets were
not compared. The base model may have read Wikipedia, without annotations.

### Sets left out

| Set | Why |
|---|---|
| ai4privacy, every version | the model was trained on one, and the versions are one family |
| Nemotron-PII, gretel-pii-masking-en-v1 | the model was trained on them |
| WikiNEural | same source, authors and licence as MultiNERD, fewer kinds of text |
| MEDDOCAN (Spanish clinical cases, CC BY 4.0) | one language; expert annotation of names, addresses, phones: **the next to measure** |
| TAB (English court judgments, MIT) | one language, no contact data; the card of the model already reports it |
| `JaqueBill/fr-pii-bench` (300 French texts) | one language, small; the card reports it |
| `piimb/mapa-eur-lex-pii` | two source documents, labels carried to the other languages by a language model |
| CoNLL-style sets of one language | names only, which encyclopedia covers |

## How the values were counted

A value is found when every letter and digit of it is covered: by one finding of the right kind for a rule, by tokens
of any label for the model, by either for the two together, as in trial G. "Right kind": the label too is right.
Harmless words are `\w+`, as in `../languages/score.py`.

| Habit of a set | What was done |
|---|---|
| finance labels as names roles and blanks ("titolare", "[Nome del Cliente]", "Mustermann GmbH") | not counted, nor harmless: 947 names and 187 addresses out, by the rules at the top of `prepare.py` |
| title inside the name ("Dott.ssa Maria Rossi", "Rodrigues MD") | the name without the title |
| country inside the address ("..., 00100 Roma, Italia") | the address without it; the count with it is given too. Decided after seeing the first Italian misses, the only choice made after a run |
| town outside the address | the shorter value is what must be covered |
| address with no number (finance: "München, Deutschland") | not counted |
| pieces of an address on their own (templates: "Suite 279", "79367") | a row apart |
| first name or surname on its own | a row apart, and "one word" in encyclopedia |
| a firm named after a person | labelled a person in finance: most of the misses of the names reading in English |
| spans inside other spans (finance) | the longest |
| IBAN and card | two rows, right and wrong check, computed here |
| `ssn` of finance: numbers of many countries | `tax_code` and `identity_document` are both right; the Italian tax codes among them have a row |

No counterpart among our kinds: BIC, time of day, job title, nationality, animals, diseases and the other classes of
MultiNERD. No set has VAT numbers or vehicles: **`vat` and `vehicle` were not measured.**

## Names and addresses

Rules look for neither, so the columns "rules alone" would be 0 and "together" the same as the model. Found whole, %.

| Set | Value | it | en | fr | de | es | all | n | any overlap |
|---|---|---|---|---|---|---|---|---|---|
| finance | person | 98.7 | 97.0 | 99.0 | 98.9 | 98.8 | 98.4 | 5,593 | 99.2 |
| | one word | 98.5 | 73.4 | 98.4 | 95.7 | 95.0 | 92.3 | 323 | 93.5 |
| | address | 98.7 | 98.6 | 98.1 | 99.0 | 97.5 | 98.4 | 4,220 | 99.8 |
| | address, country included | 88.6 | 98.6 | 92.4 | 96.7 | 96.0 | 94.3 | 4,220 | |
| encyclopedia | person | 89.9 | 90.4 | 87.2 | 89.9 | 83.6 | 88.2 | 3,721 | 94.2 |
| | one word | 70.7 | (27 of 28) | 75.5 | 79.2 | 80.5 | 76.8 | 517 | 76.8 |
| | place | 55.8 | 86.7 | 59.8 | 78.5 | 76.1 | 72.6 | 5,632 | 80.3 |
| templates | person | | 99.8 | | | | | 426 | 99.8 |
| | one word | | 98.6 | | | | | 431 | 98.6 |
| | address | | 82.2 | | | | | 359 | 100 |

Reading every kind changes one figure: names in finance go to 99.2, one-word ones to 99.7, because names of firms are marked as
organizations. With the right kind: 97.3 (finance), 86.8 (encyclopedia), 97.7 (templates). Each different value counted
once, the figures move by less than two points.

**Encyclopedia, by how often its test files name the person** (names of two words or more; a grouping made after
seeing the misses):

| | it | en | fr | de | es | all | n |
|---|---|---|---|---|---|---|---|
| once or twice | 97.2 | 97.0 | 96.8 | 97.2 | 96.5 | **97.0** | 2,664 |
| 3 to 9 times | 86.1 | 81.1 | 81.9 | 65.9 | 78.9 | 79.1 | 709 |
| 10 times or more | (10 of 29) | (12 of 25) | 55.2 | 38.7 | 28.6 | **42.7** | 178 |
| rulers and titles ("Carlos II", "papa Francesco") | 35.5 | (2 of 9) | 37.0 | (7 of 11) | 32.9 | 35.9 | 170 |

**Addresses of the templates:** a street found in 95.3% of 297; military posts ("PSC 7951, Box 9972, APO AA") 28.6% of
42; "the corner of X and Y", where the words "the corner of" are inside the value, 0 of 20.

## The other kinds

Found whole, %. "model" reads every kind. All languages together.

| Set | Value | n | P0 | P | N | model | P0+model | P+model | N+model | model, right kind | N+model, any overlap |
|---|---|---|---|---|---|---|---|---|---|---|---|
| finance | e-mail | 811 | 99.5 | 99.5 | 99.8 | 98.4 | 99.8 | 99.8 | 99.8 | 97.9 | 100 |
| | phone | 1,875 | 69.3 | 69.3 | 83.9 | 92.8 | 93.8 | 93.8 | 96.1 | 92.2 | 99.6 |
| | IBAN, right check | 322 | 99.1 | 99.7 | 99.7 | 100 | 100 | 100 | 100 | 54.0 | 100 |
| | IBAN, wrong check | 173 | 0 | 0.6 | 13.3 | 97.7 | 97.7 | 97.7 | 97.7 | 49.1 | 99.4 |
| | account, no IBAN | 473 | 5.3 | 5.3 | 0 | 99.6 | 99.8 | 99.8 | 99.6 | 41.2 | 99.6 |
| | card, right check | 157 | 76.4 | 100 | 94.3 | 100 | 100 | 100 | 100 | 100 | 100 |
| | card, wrong check | 119 | 0 | 0 | 0 | 99.2 | 99.2 | 99.2 | 99.2 | 91.6 | 100 |
| | card security code | 101 | 0 | 0 | 0 | 78.2 | 78.2 | 78.2 | 78.2 | 54.5 | 78.2 |
| | Italian tax code | 40 | 27.5 | 27.5 | 100 | 97.5 | 97.5 | 97.5 | 100 | 5.0 | 100 |
| | other national number | 295 | 23.4 | 23.4 | 0 | 98.0 | 98.3 | 98.3 | 98.0 | 91.2 | 98.6 |
| | passport, licence | 670 | 20.0 | 20.0 | 0 | 99.1 | 99.1 | 99.1 | 99.1 | 78.4 | 99.4 |
| | IP address | 177 | 98.3 | 98.3 | 0 | 99.4 | 99.4 | 99.4 | 99.4 | 84.7 | 99.4 |
| | birth date | 318 | 0 | 0 | 0 | 100 | 100 | 100 | 100 | 11.0 | 100 |
| | date | 1,543 | 0 | 0 | 0 | 98.4 | 98.4 | 98.4 | 98.4 | 97.6 | 99.6 |
| | user name, customer or employee number | 381 | 0 | 0 | 0 | 98.2 | 98.2 | 98.2 | 98.2 | 68.8 | 99.5 |
| | password, key | 154 | 0 | 0 | 0 | 100 | 100 | 100 | 100 | 81.8 | 100 |
| | PIN | 103 | 0 | 0 | 0 | 89.3 | 89.3 | 89.3 | 89.3 | 49.5 | 89.3 |
| | coordinates | 61 | 0 | 0 | 0 | 98.4 | 98.4 | 98.4 | 98.4 | 86.9 | 100 |
| | organization | 4,744 | 0 | 0 | 0 | 37.4 | 37.4 | 37.4 | 37.4 | 32.9 | 56.7 |
| templates | card, right check | 136 | 77.2 | 92.6 | 77.2 | 100 | 100 | 100 | 100 | 99.3 | 100 |
| | phone | 92 | 27.2 | 27.2 | 48.9 | 100 | 100 | 100 | 100 | 82.6 | 100 |
| | e-mail | 49 | 100 | 100 | 100 | 100 | 100 | 100 | 100 | 100 | 100 |
| | URL | 37 | 100 | 100 | 0 | 100 | 100 | 100 | 100 | 100 | 100 |
| | age | 74 | 0 | 0 | 0 | 100 | 100 | 100 | 100 | 100 | 100 |
| | date (also "Monday", "1971") | 119 | 0 | 0 | 0 | 67.2 | 67.2 | 67.2 | 67.2 | 67.2 | 67.2 |
| | organization | 250 | 0 | 0 | 0 | 77.6 | 77.6 | 77.6 | 77.6 | 51.6 | 82.8 |

Too few in templates for a percentage: IBAN (21 of 21 by every way), US social security number (16; P 16, N 0), IP
address (14; P 14, N 0), US driving licence (5; P 4, N 0). The model finds all of them.

By language, where 30 values or more:

| Finance | | n | P0 | P | N | model | P+model | N+model |
|---|---|---|---|---|---|---|---|---|
| phone | it | 339 | 91.2 | 91.2 | 98.8 | 96.2 | 98.8 | 100 |
| | en | 411 | 33.3 | 33.3 | 51.3 | 73.7 | 74.9 | 83.5 |
| | fr | 384 | 91.4 | 91.4 | 98.4 | 98.7 | 99.5 | 99.7 |
| | de | 286 | 67.5 | 67.5 | 98.6 | 99.0 | 99.3 | 99.7 |
| | es | 455 | 68.1 | 68.1 | 80.7 | 98.7 | 98.7 | 99.3 |
| IBAN, right check | it | 65 | 98.5 | 98.5 | 98.5 | 100 | 100 | 100 |
| | en | 61 | 100 | 100 | 100 | 100 | 100 | 100 |
| | fr | 68 | 98.5 | 100 | 100 | 100 | 100 | 100 |
| | de | 76 | 100 | 100 | 100 | 100 | 100 | 100 |
| | es | 52 | 98.1 | 100 | 100 | 100 | 100 | 100 |
| IBAN, wrong check | it | 75 | 0 | 0 | 30.7 | 98.7 | 98.7 | 98.7 |
| | de | 64 | 0 | 1.6 | 0 | 100 | 100 | 100 |
| card, right check | en | 35 | 82.9 | 100 | 97.1 | 100 | 100 | 100 |
| | de | 44 | 59.1 | 100 | 90.9 | 100 | 100 | 100 |
| | es | 30 | 83.3 | 100 | 93.3 | 100 | 100 | 100 |

`report.py` prints every kind by language.

### Phones: a rule that asks whether the number exists

| Finance, five languages | n | P | N | model |
|---|---|---|---|---|
| Valid with a + | 1,000 | 100 | 99.5 | 99.3 |
| Valid, national form | 305 | 98.4 | 82.6 | 96.1 |
| Not a valid number ("(123) 456-7890", "0123 456780") | 570 | 0 | 57.2 | 79.6 |

Presidio finds what `phonenumbers` calls valid and nothing else. v0.7 does not ask, and misses the national forms of
Spain (0 of 20) and the United States and United Kingdom (48.1% of 54). The numbers of documents written by a language model are often invalid, so
**P's 69% is mostly the data**; in real messages the second line matters more. The model's 73.7% in English is mostly
two invented numbers in several writings, `1-800-123-4567` and `(123) 456-7890`: about nine in ten of the 107 it misses. Each different number counted once, it is 92.0%.

### Which kind the model gives (finance, % of the values)

| Value | Kinds |
|---|---|
| birth date | `date` 89, `birth_date` 11 |
| IBAN, right check | `bank_account` 54, `card` 31, `identity_document` 11 |
| account, no IBAN | `bank_account` 41, `card` 29, `identity_document` 20 |
| Italian tax code | `identity_document` 62, `vehicle` 15, `bank_account` 12, `tax_code` 5 |
| other national number | `identity_document` 87, `tax_code` 5 |
| passport, licence | `identity_document` 80, `vehicle` 12 |
| user name, customer or employee number | `account` 72, `identity_document` 22 |

A policy that protects `birth_date` and not `date` would let nine birth dates in ten out in clear.

## Words outside the annotations, marked per 100

| Set | Words | P0 | P | N | model, names and addresses | model, every kind | P+names | N+names | P+every | N+every |
|---|---|---|---|---|---|---|---|---|---|---|
| templates | 16,060 | 0.24 | 0.24 | 0.00 | 0.48 | 0.76 | 0.72 | 0.48 | 0.98 | 0.76 |
| encyclopedia | 177,969 | 0.10 | 0.10 | 0.05 | 0.85 | (2.99) | 0.94 | 0.90 | (3.03) | (3.03) |
| finance | 407,506 | (2.54) | (2.56) | (0.62) | (1.31) | (6.02) | (3.83) | (1.92) | (6.98) | (6.17) |

Without brackets the annotation is complete enough for the word "harmless". In brackets it is not: the figure is a
ceiling, not an error rate.

- **Templates**: complete by construction. Six in ten of the words the model marks are the "St.", "Street" and "Country Club"
  that the template writes after the value.
- **Encyclopedia**: complete for persons and places, not for dates. By language, names and addresses: it 0.59, en 0.85,
  fr 0.63, de 1.74, es 0.75. In a sample of 60 read by eye, about half are numbers and years taken for an address or a
  postcode, and one in seven Latin names of plants and animals taken for persons.
- **Finance**: many values are not annotated. In a sample of 60 words marked as names and addresses, about two thirds are
  names and places that the set did not annotate, 1 in 7 are blanks ("[City]"), and 1 in 8 is wrong. Of P0's 2.54, 1.96 are web addresses,
  which the set does not annotate; the rest comes mostly from the United States recognizers, which with no
  score limit, as in trials B and G, take any run of eight digits for a bank account and "A1" for a driving licence.

**The v0.7 patterns take prose for an IBAN.** "di 25 miliardi di lire", "of 203.19 points to", "el 28 de septiembre
de", "en 1801 hubo una gran": two letters, a space, two digits, and a tail that passes the remainder of 97 by chance,
since every length is tried. 13 of these in the 10,000 sentences and 13 in the 5,000 documents. The Go code is likely to do
the same: trial G found the port equal to it. P does it once: the class also asks for the format of the country.

## Beside the project's own figures

| | Own texts | Public texts | Reading |
|---|---|---|---|
| Names, mean of five languages | 93.0 | finance 98.4; encyclopedia 88.2, and 97.0 for people named once or twice; templates 99.8 | **confirmed, and our texts are the harder**: likely because they were built around hard names, and these mostly have a label or a full name |
| Addresses, mean | 87.8 | finance 98.4 (94.3 with the country); templates 82.2, and 95.3 for streets | **confirmed**. Spanish, our worst at 80.0, is 97.5 here |
| Harmless words, names and addresses | 1.5 | encyclopedia 0.85, templates 0.48 | confirmed, lower |
| E-mail, rules | P 74.0 to 100, N 100 | 99.5, 99.8 | confirmed. The 74.0 came from the domain `.example`, rare here |
| IBAN, P0 / P / N | 88.7 / 100 / 100 | 99.1 / 99.7 / 99.7 | v0.7 confirmed; **P0 was better than it looked**: here there are few odd separators |
| Card, P0 / P / N | 61.6 / 100 / 99.5 | 76.4 / 100 / 94.3; templates 77.2 / 92.6 / 77.2 | the order of P0 and P confirmed; **N lower**: v0.7 refuses networks it does not list (JCB, Maestro of 12 digits) |
| Phone, P / N | 95.8 / 100 | Italian 91.2 / 98.8; all 69.3 / 83.9 | Italian confirmed; **N not confirmed abroad**; P is low on invalid numbers |
| IBAN with a wrong check, N | 100 (Italian) | Italian 30.7, all 13.3 | **confirmed only for the right length**: v0.7 finds all 23 Italian ones of 27 characters and none of the 50 of another length; it keeps no foreign one, on purpose |
| Values with a wrong check, model | 97 to 100 | 97.7 and 99.2 | confirmed |
| Italian tax code, model alone | 46 to 74 | 97.5 (n = 40) | higher: here all the labels are read, there seven |
| Italian tax code, P / N | 100 / 100 | 27.5 / 100 | not recognition: P runs the Italian rule on Italian texts only, and 29 of the 40 are in others. It finds 11 of 11 there |
| VAT | 83.0 / 100 / 100 | none | not measured |

## Misses that are real

"Left": what stays in clear, with the reading of names and addresses.

| # | Text | Value | Left |
|---|---|---|---|
| 1 | encyclopedia-en-1007 | Barack Obama | all |
| 2 | encyclopedia-it-663 | Saddam Hussein | all |
| 3 | encyclopedia-it-655 | Brendan Rodgers | "Rodgers" |
| 4 | encyclopedia-fr-840 | Marine Le Pen | "Le Pen" |
| 5 | encyclopedia-de-439 | Robert De Niro | all |
| 6 | encyclopedia-es-1436 | Christy Turlington, in a list of names | "Turlington" |
| 7 | encyclopedia-en-590 | Sandra Day O'Connor | "Connor": the apostrophe cuts the word |
| 8 | encyclopedia-fr-170 | Mussolini, first word of the sentence | all |
| 9 | finance-es-166 | MANON H. DUPUY, in a bank message | all |
| 10 | finance-it-569 | BRIGIDA R. PORRAS, in a bank message | "R" |
| 11 | finance-fr-772 | Nora Coreth von und zu Coredo und Starkenberg-Rehorst | "von", "und", "zu" |
| 12 | finance-fr-370 | 34, rue du Faubourg Saint-Honoré, 75008 Paris | "rue" |
| 13 | finance-de-370 | 6 Price branch, in a bank message | all |
| 14 | finance-it-736 | 8 Clark estate, Appartamento 10P | "Appartamento" |
| 15 | templates-en-1080 | PSC 7951, Box 9972, APO AA 69974 | "Box", "APO", "AA" |

Names in lists, messages of fields and codes, and particles are where a private person would be missed too.

## Run it

```sh
# from the root of the repository. PUBLIC: a folder outside it; MULTI: see ../languages
export PUBLIC=/tmp/pandokos-public MULTI=/some/folder PYTHONDONTWRITEBYTECODE=1
P=experiments/pseudonymization/public
# PUBLIC/raw/gretel/<Italian_train|France_train|German_train|Spanish_train|English_test>.parquet, from data/ of the
#   set, without "-00000-of-00001"; PUBLIC/raw/multinerd/test_<it|en|fr|de|es>.jsonl;
# PUBLIC/raw/presidio-research/synth_dataset_v2.json; PUBLIC/raw/gretel-en/train.parquet (overlap.py only)
python $P/prepare.py     # needs pyarrow
python $P/overlap.py     # needs pyarrow
python $P/rules.py       # needs presidio-analyzer
python $P/model.py 400   # again until it reads 0 texts
python $P/report.py > results.md
python $P/causes.py      # needs phonenumbers
```

The third-party texts are never committed.

## Not measured, not verified

- `vat` and `vehicle` (no set has them); MAC addresses; the module of Italian lists and address shapes of trial C, which
  both P and N could add.
- Real messages with real addresses and phones. Finance and templates are invented texts, by others: encyclopedia is
  the only human text, and it has names and places only.
- The annotations. That the MultiNERD test file is the manually annotated one the paper speaks of was not checked. Finance was filtered by our rules, and a role or a firm among the names may be left. The figures by
  eye come from 60 words a set and one reader.
- Whether the model saw OpenPII or Nemotron texts like these; why it leaves famous people out.
- English split into United Kingdom and United States: the sets do not say which country a text is of.
- P with a minimum score, or with Presidio's other phone settings; the Go patterns on these texts.
- Time and memory.
