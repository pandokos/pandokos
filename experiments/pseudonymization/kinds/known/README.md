# Words the product already knows as names

Trials 3, 4 and 5 of `planning/proposals/recognizer-on-presidio.md`, "Passo 5", run on 2026-12-30. What it costs to replace a
known name word everywhere; whether the numbers of the model can say "a name here" about a word that is pointed at; whether
similar words work without the two Italian lists. No rule is designed here. Figures are of the `measure` halves; bars were set
on `choose` and frozen before.

## Answers

**3. The default holds for scopes of a few people, less for hundreds.** With 20 known people, 0.2 to 1.7% of the texts have an
ordinary word replaced (0.1 to 0.8 words in 1,000); with 500 people 1.3 to 14.5%. No guard earns a place: up to 3 letters it changes
almost nothing, at 4 and 5 it loses short names, a capital loses every name written in lower case.

**4. The verdict on known words can be computed, at a bar near zero.** At 0.00002 the model keeps 99.7% of the names that
are also ordinary words and releases 47% of their ordinary uses (71% where the word is in lower case). At the 0.005 that separates best, 1 name in 10
stays in clear, 1 in 6 in lower case. For slips the reading separates name from ordinary word well, but it cannot
tell a slip from another real name (0.56, where 0.5 is chance).

**5. Without lists and without a recognizer, similar words do not hold.** With 20 people, 0.3 to 1.6 ordinary words in 1,000 and 1 to 2% of
other people's names (2.6% with Italian residents) take the token of somebody else. The reading removes the ordinary words and none of the names.

## Trial 3: every occurrence

People are drawn into scopes and each part of their names is looked for where they do not appear: about 2,500 corpus texts a pair
with no person, 1,000 public sentences a language. **Parts**: the words of a first name or surname; a particle goes with the
next word ("De Luca"); a hyphen does not divide; initials are left out; two Spanish surnames are two parts. **Comparison**: no
capitals, no accents, and whole words that, joined, are the name, whatever spaces and punctuation divide them.

Public sentences, free words (outside every annotated value): texts hit in 100 / wrong replacements in 1,000 words.

| People | it | it, residents | en | fr | de | es |
|---|---|---|---|---|---|---|
| 5 | 0.14 / 0.07 | 0.18 / 0.08 | 0.06 / 0.03 | 0.04 / 0.02 | 0.15 / 0.10 | 0.25 / 0.12 |
| 20 | 0.64 / 0.30 | 0.87 / 0.40 | 0.21 / 0.12 | 0.17 / 0.08 | 0.75 / 0.53 | 0.90 / 0.45 |
| 100 | 2.9 / 1.4 | 2.8 / 1.3 | 1.0 / 0.6 | 0.7 / 0.4 | 3.4 / 2.4 | 3.9 / 1.9 |
| 500 | 10.0 / 4.9 | 12.4 / 6.2 | 3.1 / 1.8 | 1.3 / 0.8 | 6.4 / 4.6 | 14.5 / 7.7 |

Names as Faker draws them; "residents": first names and surnames of the product's Italian lists, by number of bearers.
With the names of the corpus, one in eight chosen because it is an ordinary word, the row of 100 is 5.6, -, 2.2, 0.9, 2.0, 4.1 texts in 100.

- **It depends on who is in the scope.** With 20 people the mean in German is 0.75% and the worst scope in ten is at 6%: the one with
  a person called Auch. Most of the damage of a language comes from one to three words.
- **The words are ordinary, mostly of 4 to 7 letters, in lower case** (both halves). it: dalla, delle, volta, durante, perla; en: long, ball, ward, may,
  will, day; de: auch, kurz, lang, Mai, August; es: más, julio, abril, real, rey; fr: rivière, petit, pierre, victoire. Names of three
  letters or fewer make 0 to 3%, except es (28%, "mas") and residents (31%, "dei", "su", "fu").
- **Ignoring spaces has a price of its own.** "per la" becomes Perla and "P. IVA" becomes Piva: where Perla is likely (names of the corpus), 1.2 of the 2.6
  wrong replacements in 1,000 words. v0.7 compares names with their spaces.
- **Ignoring accents** makes a quarter of the Spanish ones ("más" and Mas, "nació" and Nacio), nothing or little elsewhere.
- Not in the table: the same name borne by somebody else, 1.6 to 3.3 more in 1,000 words with 100 people. Protected rightly,
  but with the wrong token.

Guards, scopes of 100, public sentences, names of Faker. Left: wrong replacements in 1,000 words. Lost: names in clear, in 100, when every person written in the
corpus is taken as known.

| Guard | it left / lost | en | fr | de | es | Lost in lower-case texts |
|---|---|---|---|---|---|---|
| none | 1.40 / 0 | 0.58 / 0 | 0.37 / 0 | 2.35 / 0 | 1.94 / 0 | 0 |
| 2 letters | 1.40 / 0 | 0.58 / 0 | 0.37 / 0 | 2.35 / 0 | 1.94 / 0 | 0 |
| 3 letters | 1.40 / 0 | 0.58 / 0.2 | 0.37 / 0 | 2.32 / 0.3 | 1.94 / 0 | 0 - 0.5 |
| 4 letters | 1.40 / 0.3 | 0.56 / 8.5 | 0.37 / 1.2 | 2.32 / 7.6 | 1.39 / 0.7 | 0.6 - 32 |
| 5 letters | 1.33 / 3.0 | 0.26 / 21 | 0.37 / 6.5 | 0.27 / 27 | 1.12 / 17 | 5 - 40 |
| capital | 0.04 / 14 | 0.10 / 16 | 0.05 / 24 | 0.48 / 22 | 0.05 / 20 | **100** |
| 4 letters and capital | 0.04 / 14 | 0.10 / 24 | 0.05 / 25 | 0.45 / 23 | 0.04 / 21 | 100 |
| the model at 0.01 (contrast) | 0.02 / 1.1 | 0.01 / 0.4 | 0.02 / 4.2 | 0.03 / 3.0 | 0.02 / 1.1 | 1.4 - 17 |

What a capital loses is the share of lower-case texts, which the author of the corpus decided. In German it leaves a fifth of the damage on public
sentences, half on the corpus: nouns have it too. On names in public sentences 2 letters lose 0.1 to 1.6%, 3 letters 0.1 to 3.2%.

## Trial 4: the verdict

The number is the summed PERSON probability at the pointed word, its highest token. 57,413 cases (`cases.py`), a third
to a half of them names put in conversations of the corpus in place of another name. Words, sentences and names of the two halves differ.

| Bar | Set on `choose` as | Names kept | As written / lower / upper | Ordinary uses released | Of words in lower case |
|---|---|---|---|---|---|
| 0.00002 | highest that keeps 99% | **99.7** | 99.9 / 99.4 / 99.9 | **47** | 71 |
| 0.0005 | (not chosen) | 95.7 | - / 93.0 / - | 80 | 97 |
| 0.005 | best sum of the two | **89.5** | 97.6 / 84.2 / 86.8 | **90** | 99.4 |
| 0.01 | the bar of the unaided search | 87.4 | - / 82.2 / - | 92 | 99.6 |

- The first grid stopped at 0.001, where 94% are kept; it was extended on `choose`.
- **The hard case is a first name or surname alone, in lower case**: at 0.005, 82% (words chosen by hand) and 58% (frequent words that Faker
  has as names) are kept, against 94 and 89 beside the other part of the name. As people write: 98 and 90 alone, 99 beside.
- By language at 0.00002: kept 99.4 to 99.9, released 37 (fr) to 52 (it). At 0.005: kept 85 (en) to 93 (de), released 74 (fr) to 94 (en).
- The word cut to stand first in a text, with a capital, is what the reading gets wrong most: 26% released at 0.00002, 78% at 0.005.
- **Rare and invented names in lower case**: kept 100% at 0.00002, 99.3% at 0.005, by the reading alone. The list of ordinary words protects
  little here; it protects common names (names of Faker of five letters or more at 0.005: 96.7 to 99.6% without a list; 97.5 to 99.4 with one, in Italian).

Similar words, bar 0.8 (the lowest that at most 1% of ordinary words one slip from a name reach on `choose`; 1.3% on `measure`):

| At the word there is | As written | Lower | All |
|---|---|---|---|
| a slipped name, confirmed | 95.2 | 69.7 | 82.5 |
| the right name, seen | 91.9 | 71.0 | 81.5 |
| another real name one slip away, "confirmed" too | 92.3 | 72.1 | 82.2 |
| an ordinary word one slip away, in lower case | | 0.0 | |
| the same, cut to stand first / all upper case | 3.3 / 0.5 | | |

A slip over an ordinary word 0.993, a slip over another name 0.56. The 1% was decided by the words cut to stand first;
in running text 0.09 would do nearly as well (see trial 5) and confirms 94% in lower case. The bar was not changed.

**How often "does this word exist?" has to be asked.** Suppose new people are named as often as known ones, and r known names in 100 are
mistyped (a supposition, not a measure). Of the candidates the reading confirms, this share is another person:

| Known people | r = 1 | r = 2 | r = 5 |
|---|---|---|---|
| 5 | 21 - 35% | 11 - 21% | 5 - 10% |
| 20 | 49 - 70% | 32 - 54% | 16 - 32% |
| 100 | 77 - 89% | 62 - 80% | 40 - 62% |
| 20 / 100, Italian with the lists of v0.7 | 1 / 5% | 1 / 3% | 0 / 1% |

## Trial 5: similar words without the lists

`taken` in `similar.py` is `scope.similarTo` written again in Python. `equal.go` asks the product the same 4,000 questions, half with
its lists and half without: 1,221 taken, no difference. Names are given without accents, as decided for the new comparison;
v0.7 keeps them. Names as Faker draws them, reading at 0.8:

| | People | it | en | fr | de | es | it, lists of v0.7 | residents, no lists | residents, lists |
|---|---|---|---|---|---|---|---|---|---|
| slips recovered, names of 5 letters or more, % | 20 | 95.5 | 92.1 | 94.5 | 93.7 | 94.2 | 92.0 | 94.7 | 90.0 |
| names of any length, % | 20 | 92.2 | 78.8 | 88.0 | 83.6 | 84.2 | 88.7 | 88.2 | 83.8 |
| of those, confirmed by the reading: as written / lower, % | 20 | 93 / 63 | 95 / 58 | 98 / 79 | 98 / 77 | 94 / 73 | 93 / 63 | | |
| **another person's name taken, %** | 5 | 0.31 | 0.35 | 0.52 | 0.28 | 0.26 | 0.00 | 0.83 | 0.00 |
| | 20 | 1.14 | 1.97 | 2.24 | 1.16 | 0.95 | 0.01 | 2.64 | 0.01 |
| | 100 | 3.29 | 6.34 | 7.86 | 4.81 | 3.71 | 0.06 | 7.43 | 0.02 |
| | 500 | 7.73 | 13.5 | 17.9 | 14.3 | 11.2 | 0.69 | 11.9 | 0.18 |
| the same with the reading, % | 20 | 1.01 | 1.80 | 2.15 | 1.11 | 0.84 | 0.01 | 2.36 | 0.01 |
| | 100 | 2.93 | 5.79 | 7.56 | 4.59 | 3.28 | 0.05 | 6.62 | 0.02 |
| **ordinary words taken in 1,000, corpus / public** | 5 | 0.6 / 0.6 | 0.1 / 0.2 | 0.5 / 0.3 | 0.4 / 0.2 | 0.3 / 0.3 | 0.01 / 0.01 | 0.6 / 0.4 | 0.00 / 0.01 |
| | 20 | 1.6 / 1.5 | 0.3 / 0.8 | 1.6 / 1.0 | 1.3 / 0.8 | 0.9 / 1.0 | 0.03 / 0.05 | 2.0 / 2.0 | 0.02 / 0.03 |
| | 100 | 6.0 / 6.9 | 1.4 / 3.1 | 5.2 / 3.6 | 6.0 / 3.0 | 4.3 / 4.3 | 0.2 / 0.2 | 7.7 / 7.2 | 0.1 / 0.1 |
| | 500 | 11 / 16 | 3.5 / 7.5 | 10 / 6.4 | 15 / 9.1 | 14 / 12 | 0.6 / 0.5 | 20 / 21 | 0.2 / 0.5 |
| the same with the reading | up to 500 | 0 / 0 | 0 / 0 | 0 / 0 | 0 / 0.10 | 0.02 / 0 | 0 / 0 | 0.01 / 0 | 0 / 0 |

- No slip was given to a wrong name of the scope (under 0.005%).
- Words: della, carta, grazie, depuis, carte, bitte (Butte), weather (Heather), gracias. Even one frequent word is enough.
- The rate of v0.7 for another person, 0.06% at worst and 0.03% on foreign names, was for 5 name words, that is 2 or 3 people; its own table
  gives 0.47% with no list.
- Scopes of 100, words in 1,000 public words at other bars: 0.01 gives 0.00 to 0.05, 0.09 gives 0.00 to 0.03. At 0.09 the
  reading confirms 98 to 100% of the slips as written, 91 to 98% in lower case.
- **With a recognizer a slip is rarely in clear anyway**: the model alone marks 99.6% of them at its 0.01 as written, 98.4% in lower case. There the
  function gives the right token, not protection.

## Run it

```sh
python3 ../build.py /tmp/pandokos-kinds          # then ../m3/infer.py and ../m4/infer.py; ../../public for the sentences
export MODEL=folder-of-the-8-bit-model KINDS_OUT=... M4_OUT=... PUBLIC=... KNOWN_OUT=/tmp/pandokos-kinds/known-out
python3 pools.py                                 # needs Faker, as ../build.py
for h in choose measure; do python3 -B every.py $h > $KNOWN_OUT/every-$h.md; done
python3 -B cases.py
for i in 0 1; do python3 -B infer.py $i 2 240 & done; wait       # again until 0 left; about 35 minutes
for h in choose measure; do python3 -B verdict.py $h > $KNOWN_OUT/verdict-$h.md; done     # choose writes verdict.json
python3 -B similar.py equal                      # needs go
for h in choose measure; do python3 -B similar.py $h > $KNOWN_OUT/similar-$h.md; done
```

`common.py` holds the comparison, the parts, the slips and the reading of the texts.

## Limits

- **Faker's lists are short** (each half has 90 to 1,000 first names and 160 to 590 surnames), so scopes of 500 hold only 250 to 750 different
  words and their figures are too low. Its names have no true frequencies, except in part. Only Italian has real ones.
- The public sentences are an encyclopedia, not messages. Free words may hold names that nobody annotated. Its licence is for
  research that is not commercial (`../../public/README.md`).
- The corpus texts hold, on purpose, sentences where names are ordinary words: a hard case, not a rate. Addresses, firms and
  user names there hold names of the same lists, 2 to 12 matches in 1,000 words with 100 people, not counted above.
- **The names of trial 4 are put in**: 473 sentences by one author, so a gender or a sense can be odd. On the persons that the corpus itself
  tags as ordinary words the reading keeps 100% at 0.00002 and 77 (fr) to 100% at 0.005.
- **German has few ordinary uses with a capital** (26 nouns on `choose`, 6 on `measure`): not measured in earnest. The French ones rest on 26 occurrences.
- A bar of 0.00002 on an 8-bit model may not survive another model, another build or another processor. Not tried.
- `every.py` got two columns (accents; spaces, on free words only) and the free-words counts after a first run on `measure`. Nothing is chosen there.
- Slips are one a word, of four kinds as likely, with neighbours of an QWERTY keyboard. Slips in hyphenated names or in "De
  Luca", two slips, and the short forms of a name were not measured. Nor were relatives with similar names in one scope.
- With the reading, "another person" is a product of two rates and not a joint count. The other rates of trial 5 are joint counts.
- There is no list of ordinary words or of names outside Italian here: what such lists would give in the other languages is not measured.
