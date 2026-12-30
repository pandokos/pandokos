# The postal address: two thresholds and a street shape

Written on 2026-12-30. In `../m4` the address is the one core kind under the limit (at least 90 values in 100 out as one
span, at most 3 harmless words in 100, in every pair): 77.6 on average, never missed but cut or split. Here only the
address changes; the rules, the other thresholds and the union are those of `../m4`.

**Answer.** Two thresholds and one street shape a country bring it over the limit in six pairs of six, with Presidio and
without: 97.9 on average, lowest 96.4, at most 1.9 harmless words in 100. It costs one more number, 74 lines of data and
no class. Two things to know first: `place` in the United Kingdom goes from 91.2 to 89.2, just under its own limit; and on
public texts the two thresholds do nearly all the work, the shapes little.

## The variants

A run of adjacent words that reach `low` as street, postcode or place is an address when one of them reaches `high` as
street or postcode. One threshold is `high` = `low`, as in `../m4`.

| Variant | high | low | |
|---|---|---|---|
| 0 | 0.54 | 0.54 | the baseline |
| 1 | 0.16; 0.05 | the same | budget of 2 and of 3 harmless words in 100, six pairs together |
| 2 | 0.65 | 0.01 | two thresholds, budget 3 |
| 3 | 0.54 | 0.54 | with the findings of `shapes.yaml` |
| 4 | 0.05; 0.65 | 0.05; 0.01 | 1 and 2 with the shapes; also 0.65 and 0.10, to see what a higher `low` changes |
| 5 | 0.65 | 0.01 | not asked for: in place of the shapes, a word of one or two letters before a number is taken too ("n", "nº", "in") |

Chosen on `choose` by `choose.py`: one threshold is the lowest within the budget; for two, the most addresses in one span
and, within half a point, the fewest harmless words. The budget of 3 is never used up: 0.65 and 0.01 mark 1.08.

## Results on `measure`

One span in 100; harmless words in 100 marked `address`. Design P-b of `../m4`, 249-257 addresses a pair. Bold passes.

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES | mean | pass |
|---|---|---|---|---|---|---|---|---|
| 0 baseline | 62.7; 1.45 | **92.2; 0.50** | 89.9; 0.38 | 71.4; 1.33 | 86.2; 1.47 | 63.3; 1.16 | 77.6 | 1 of 6 |
| 1 budget 2 | 78.7; 2.54 | **98.4; 1.36** | **96.5; 1.29** | 81.2; 2.55 | 87.7; 2.56 | 73.8; 2.19 | 86.1 | 2 |
| 1 budget 3 | 83.9; 3.80 | **98.4; 2.21** | **97.7; 2.15** | 86.3; 3.67 | 88.5; 3.65 | 81.2; 3.28 | 89.4 | 2 |
| 2 two thresholds | 85.5; 1.66 | **96.9; 0.57** | **96.9; 0.52** | **95.7; 1.48** | 88.5; 1.75 | 87.5; 1.33 | 91.8 | 3 |
| 3 shapes | 75.1; 1.68 | **95.7; 0.52** | **93.0; 0.40** | 86.7; 1.37 | **96.0; 1.47** | 87.5; 1.22 | 89.0 | 3 |
| 4 budget 3 and shapes | 95.2; 4.01 | **98.4; 2.23** | **98.8; 2.17** | 93.3; 3.70 | 97.6; 3.65 | 97.7; 3.34 | 96.8 | 2 |
| **4 two thresholds and shapes** | **96.4; 1.89** | **98.4; 0.59** | **97.7; 0.54** | **98.4; 1.51** | **97.6; 1.75** | **98.8; 1.40** | **97.9** | **6** |
| 95% by sentences | 94-98 | 96-100 | 95-99 | 96-100 | 96-99 | 98-100 | | |
| 4 low 0.10 and shapes | **92.4; 1.69** | **98.8; 0.49** | **97.7; 0.41** | **91.4; 1.36** | **97.6; 1.51** | **96.1; 1.22** | 95.7 | 6 |
| 5 two thresholds, bridge | **96.0; 1.76** | **96.9; 0.60** | **97.7; 0.53** | **96.1; 1.49** | **98.4; 1.75** | 87.5; 1.33 | 95.4 | 5 |

The interval draws again the 50 sentences of a pair, as in `../m4`. The stricter bound of `../m4`, one observation a
sentence, is 87 to 91 for the recommended variant: no pair is proved to be over 90 by that one.

| | one span | several tags | cut | missed | goes on beyond the address | shares its span with another address |
|---|---|---|---|---|---|---|
| 0 baseline, six pairs | 77.6 | 7.1 | 15.3 | 0 | 8.3 | 62 of 1527 |
| 4 two thresholds and shapes | 97.9 | 0.9 | 1.2 | 0 | **19.8** | 87 |
| 4 low 0.10 and shapes | 95.7 | 2.1 | 2.2 | 0 | 13.6 | 75 |

By form (conversation, structured, mixed): 75.5, 80.9, 81.5 before; 97.8, 97.6, 99.1 after. Harmless words: `address`
0.94, 1.70, 1.21 before and 1.21, 1.86, 1.21 after; all kinds together 4.9, 22.7, 8.7 before and 5.1, 22.8, 8.8 after.
Streets without a number: 75.4 before, 92.2 after.

### What the other kinds lose

- **`place`** (right, in 100; its harmless words stay under 0.7):

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES | pass |
|---|---|---|---|---|---|---|---|
| 0 baseline | 91.2 | 91.2 [85-98] | 96.1 | 97.2 | 96.0 | 96.5 | 6 of 6 |
| 4 budget 3 and shapes | 83.5 | 77.9 | 90.2 | 85.7 | 93.2 | 90.2 | 3 |
| 4 two thresholds and shapes | 91.2 | **89.2** [81-99] | 95.7 | 96.4 | 95.6 | 97.3 | 5 |
| 4 low 0.10 and shapes | 91.6 | 90.4 [82-99] | 95.7 | 96.8 | 95.6 | 97.3 | 6 |

  On `choose` the places lost are nearly all in tables: the town in the cell beside or below an address joins it, because
  any run of blanks and punctuation joins, a tab, a `;` and a new line too.
- **The other kinds keep their figures**: right values move by 0.1 at most. But an address span touches more of them:
  `organization` 1.6 before, 5.2 after (2.9 with `low` 0.10); `person` 0.7, 1.9 (1.0); `identity_document` 1.0, 1.9;
  phones 0.1 as before; `vehicle` 19.3, 18.0. With one threshold at 0.05, `organization` 16.5 and `vehicle` 44.4.

### Without Presidio (N)

The shapes give the same findings through Presidio and with `re` on all the 32,530 texts of both halves (`same.py`; findings inside
another left out, as both designs do). The tables of N differ by at most 1.2 points, because the other rules differ: 96.4,
98.4, 97.7, 98.4, 98.0, 99.2 for the recommended variant, six of six, and `place` in en-GB 89.2 as well.

## On public texts

`public.py`: finance and templates of `../../public`, by other hands; address reading alone. Whole in one span; in brackets the
addresses.

| | it (905) | en (875) | fr (904) | de (735) | es (801) | templates, en (359) |
|---|---|---|---|---|---|---|
| 0 baseline | 90.2 | 87.4 | 95.0 | 96.2 | 93.1 | 71.9 |
| 2 two thresholds | 99.6 | 96.2 | 99.1 | 99.3 | 98.5 | 87.5 |
| 3 shapes | 92.4 | 89.9 | 97.8 | 96.2 | 93.4 | 75.8 |
| 4 two thresholds and shapes | 99.7 | 96.2 | 99.1 | 99.3 | 98.5 | 92.8 |

Words outside the annotations marked address go from 0.36-0.73 to 0.57-0.91 in finance and from 0.17 to 0.27 in
templates: ceilings, since finance does not annotate every address.

## What earns its place

- **Two thresholds: yes.** 14.2 points on ours, 3 to 16 on public texts, for one number and 0.2 harmless words.
- **One lower threshold: no.** The budget is chosen on the six pairs together, so four pairs go over 3, and it ruins `place`.
- **The shapes, over the two thresholds:** it-IT +10.9, es-ES +11.3, de-DE +9.1, fr-FR +2.7: yes. en-GB +1.5, en-US +0.8:
  no, by the measure of two points. What they add is mostly one small word before the number, which the model gives almost
  no probability: "n" (it, fr), "nº" (es), "in" before the postcode (de). The public documents gain nothing from them.
- **The bridge** does much of the same without any data for a language, but fails es-ES and merges a few more addresses.
- French has a second expression, for streets without a number (+1.9 on `choose`). The same one for Italian and Spanish
  gave 0.4 and was dropped, and so was the postcode after the number; the German one stays for "in 10115".

**Recommendation.** Two thresholds, 0.65 and 0.01, in the reading of the model, for everyone; the shapes in the local
modules of Italy, Spain, Germany and France; none for the two English ones. That exact mix was not run as one variant: its rows
are those of 4 for four countries and of 2 for en-GB and en-US (96.9 and 96.9, both pass). Next, before giving `place` its verdict: do not
join across the cells of a table.

**Against it.** One address span in five now goes on beyond its address, against one in twelve, and swallows firms, names
and the town of the next cell; the count of one span does not see it. And the shapes answer to markers that one author
wrote often in these texts, which the public ones hardly have.

`low` 0.10 is the one variant where `address` and `place` both pass everywhere. To prefer it now would be to
choose on `measure`.

## Faults found

- **`p.le` and "please".** In trial C's shape the dot is optional and the street word need not end. Here abbreviations keep
  their dot and the word must end: on the English `choose` texts the old shape gives 89 findings, 88 of them "please", the new one none.
- **A long word could stall the shape.** Trial C writes the name as `(?:letters\s*){1,6}?`: with no blank required between
  words the engine tries every split. "via" and one word of 50 letters take 2 seconds, and each letter more makes it worse.
  The first version here had copied it (6.5 s at 100 letters). It was seen after the first count on `measure`; now a blank
  is required, 5,000 letters take under 1 ms, the findings are the same on every text of both halves, and the tables came out
  identical. **Trial C's shape still has it and must not be used as it is.**

## Cost

One more comparison in the reading (`stack_words.py`, `read`), one number, 74 lines of `shapes.yaml` that Presidio reads
as recognizer data. Without Presidio, 6 lines of Python load and run them. Time a text: 0.03 to 0.06 ms in Presidio, 0.006
to 0.02 ms without, against about 40 ms of the model. The time of the second comparison was not measured.

## Run

```sh
# after ../m3 and ../m4 (probabilities, findings of the rules, templates), with their variables
mkdir -p /tmp/pandokos-kinds/address-out; out=/tmp/pandokos-kinds/address-out   # ADDRESS_OUT moves it
python3 -B choose.py > $out/choose.md        # `choose` only; decisions.json by hand
python3 -B freeze.py                         # time and digests; measure.py refuses other files
python3 -B measure.py && python3 -B report.py > $out/tables.md
python3 -B same.py > $out/same.md
PUBLIC=/tmp/pandokos-public python3 -B public.py > $out/public.md    # after ../../public
```

Needs what `../m4` needs, and PyYAML.

## How `measure` was used

Everything was frozen at 10:18:31 UTC, then counted. It was counted again twice, with the variants unchanged: once to add the
harmless words of `place` and its interval to the tables, once after the repair of the long word (frozen again at 10:22:41).
Every number present in more than one run is the same. No text or miss of `measure` was opened.

## Not done, not verified

- Two addresses, or an address and a cell, joined by mistake: counted, not repaired.
- How many of the words beyond an address are harmless and how many another value, on `measure` (on `choose`, most are
  another address or a firm).
- The shapes on texts of another country, but for the Italian one on English. Canada, Austria, Switzerland, Latin America.
- The shapes were written by the hand that read `choose`, whose sentences have the same author as `measure`. The word lists
  leave out odd street words that Faker draws ("Incrocio", "Stretto", "Vial").
- Real messages. The two expressions for streets are not in the syntax of Go's `regexp`, which has no lookaround.
- `stacks.py` and an HTTP service with these variants; memory.
