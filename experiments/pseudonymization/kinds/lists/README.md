# Lists of names for English, French, German and Spanish

Lists of first names and surnames from public sources, built as the Italian ones are, and what they do for two
functions: similar words, and saying whether a word is a first name or a surname. Run on 2026-12-31. **Neither the downloads nor
the lists are in the repository**: committing them waits for a decision on the licences. Figures are of the `measure` halves; what
was chosen (`decisions.json`) was chosen on `choose` and frozen before.

## Answers

- **Similar words can be offered in all four languages.** With 20 known people, another person's name takes a known one's token in
  0.00 to 0.02% of cases with the lists, against 1.2 to 3.6% without; Italian with the lists of v0.7: 0.03%. These people come from a source the
  lists have not seen.
- **The list of ordinary words is needed too.** Names alone leave 0.2 to 0.6 ordinary words in 1,000 replaced; with it, 0.01 or less.
- **The price is slips not recovered**: 79 to 87 in 100 for names of five letters or more, against 93 to 96 without lists. The longer the
  list, the more slips are themselves somebody's name. English pays most.
- **Size: at least 30,000 entries a kind; all of them if the wrong person matters more than the slip.**
- **Roles**: as good as with the lists of Faker on names that come from Faker, and far better on real people.
- **German is the weakest**: no official German source was found. Its surnames are Swiss residents and people of Wikidata.

## How the Italian lists were made

`internal/modules/pseudonymization/names`: `sources.json` (address, publisher, licence, sum), `fetch.sh`, `namesgen`, `NOTICE.md`.

- Seven municipalities publish the names of their residents: six CC BY 4.0, one IODL 2.0. Labels of Wikidata (CC0) complete them.
- 7,848 first names and 75,410 surnames, 0.98 MB. **The count is the number of residents who have the name**, where the source gives it: 3,112 first names and
  70,182 surnames have one, the others are listed with 0.
- Lower case, accents kept. First names are divided into words; surnames stay whole, an apostrophe becomes a space, more than
  three words are left out. `common.txt` (37,705 words) counts how often a word is in lower case in Tatoeba.

`build.py` repeats these rules. Differences: INSEE, INE and the US census mostly give no accents (INSEE does for first names), so a word must be **looked up
without accents and with its parts joined**, as decided for known words; and `common-any.txt` counts words with a capital too, because German nouns have one.

## Sources

The words of each licence, read on its page, are in `sources.json` with addresses and sums. All are totals by name: no list links a first name to a surname.

| Language | Source | Holds | Count | Licence, as read | In an Apache-2.0 product |
|---|---|---|---|---|---|
| fr | INSEE, Fichier des prénoms, 2025 | 49,163 first names, births 1900-2025 | births, rounded | Licence Ouverte 2.0 | yes: name INSEE and the date |
| fr | INSEE, Fichier des noms, 2018 | 218,982 surnames, births 1891-2000, 30 or more | births | Licence Ouverte 2.0 | yes: the same |
| en | ONS, Baby names, 1996-2025 | 42,000 rows, 3 or more a year | births | Open Government Licence 3.0 | yes: attribution, link |
| en | ONS, Baby surnames, 1996-2025 | 74,026 surnames, 3 or more a year | births | Open Government Licence 3.0 | yes: the same |
| en | US Census 2020, first and last names | 53,615 and 156,621, about 100 or more | residents | **not found on the page of the data** | to be confirmed (below) |
| es | INE, nombres (2022), apellidos (2025) | 55,761 and 86,512, 20 or more | residents | terms of INE: any use, also commercial | yes: cite INE and the date, no hint of support |
| de | Bundesamt für Statistik (Switzerland), 2025 | first names of the country, 178,206 surnames of its German-speaking part, 3 or more | residents | opendata.swiss "Freie Nutzung. Quellenangabe ist Pflicht", also commercial | yes: author, title, link |
| de | Wikidata, citizens of Germany | 10,046 and 59,992 names | people in Wikidata | CC0 1.0 | yes |
| all | Tatoeba, sentences | words only | | CC BY 2.0 FR | yes: attribution, as today for Italian |

None is share-alike. Whether each of these licences sits well inside an Apache-2.0 product is a reading of their words, not legal advice.

- **US census.** The general page of the government says that works of its officers have no copyright in the United States, that some material on its sites is
  not of that kind, and that other countries may protect it. English with England and Wales alone also works (below).
- **US Social Security, baby names**: the site refused the connection here (403). The catalogue of the government declares CC0 1.0 for it. With the census it is not needed.
- **Surnames in the United Kingdom**: the ONS answered a request for all surnames in use that it could not provide them; the births above are what it publishes. Scotland and Northern Ireland have
  offices of their own, not examined.
- **Germany**: no official count of surnames was found, by a search and in the catalogue govdata.de (0 results for "Nachnamen"). That none exists is not proven.
  Cities publish the first names of newborns only (Cologne, Munich, Leipzig, Bonn, seen in searches); Berlin's site refused the connection, Cologne's did not answer. The best known ranking of surnames rests on telephone connections of 2005; no licence was looked up.
- Zurich (CC0, only surnames with 50 people or more) and Basel (CC BY 4.0) are already inside the Swiss totals.
- **Not to be used: `names-dataset`.** Its page says that it was "generated from the massive Facebook Leak (533M accounts)".

**Rare names.** A name with one or two bearers can point at a person. The offices already leave out names below 2 to 100 bearers, except the Swiss first names and Wikidata, which go down to one.

## The lists

| | First names | Surnames | MB, with words | gzipped | Surnames also first names | Of 1,000 frequent words, also names |
|---|---|---|---|---|---|---|
| it (v0.7) | 7,848 | 75,410 | 1.4 | | 2.3% | 253 |
| en | 74,034 | 194,621 | 3.7 | 1.5 | 9.6% | 402 |
| fr | 49,119 | 218,026 | 3.6 | 1.3 | 3.8% | 392 |
| de | 70,590 | 208,101 | 3.8 | 1.4 | 6.7% | 173 |
| es | 19,292 | 86,228 | 1.7 | 0.6 | 6.0% | 280 |

French counts are births since 1941, a stand-in for people alive. In German the two sources weigh the same.

Whose name is in the list, in 100 people or names:

| | it | en | fr | de | es |
|---|---|---|---|---|---|
| official: bearers the source itself lists, surnames | - | US 87.9 | 92.5 | - | about 93 |
| people of Wikidata, first name | 96.7 | 98.7 | 99.0 | 99.2 | 98.9 |
| people of Wikidata, surname | **79.7** | 95.8 | 88.6 | 88.7 | 96.8 |
| names of Faker, first / surnames | 92 / 71 | 100 / 100 | 99 / 100 | 99 / 82 | 97 / 100 |

The names of the corpus come from Faker: that row says nothing of real people. Spanish is the sum of the list over a population of 49.9 million of October 2026, a later date.
The new lists cover more surnames than the Italian ones.

## Similar words

Rule, slips, texts and scopes are those of `../known/similar.py`; without lists and with the Italian ones the same figures come out.
Italian: names and words of v0.7. Others: all the names and `common-any`. "Other people" are drawn from three places:

- **Wikidata**: citizens of the country, each as often as they are there. Independent of the lists; for German the list is built without them.
- **official**: from the counts of the list itself. Realistic frequencies, but **every name is in the list by construction**: the rate of another person must be near 0 and proves nothing.
  The "residents" of `../known` have the same defect.
- **Faker**: the names of the corpus.

Another person's name taken, %, without lists -> with:

| People | From | it | en | fr | de | es |
|---|---|---|---|---|---|---|
| 5 | Wikidata | 0.82 -> 0.00 | 0.34 -> 0.00 | 0.35 -> 0.00 | 0.40 -> 0.01 | 1.17 -> 0.00 |
| 20 | Wikidata | 2.60 -> 0.03 | 1.20 -> 0.00 | 1.27 -> 0.01 | 1.41 -> 0.01 | 3.60 -> 0.02 |
| 100 | Wikidata | 6.66 -> 0.15 | 4.51 -> 0.01 | 3.53 -> 0.01 | 5.92 -> 0.09 | 6.95 -> 0.02 |
| 500 | Wikidata | 11.0 -> 0.61 | 11.5 -> 0.06 | 9.2 -> 0.00 | 12.5 -> 0.30 | 11.5 -> 0.08 |
| 20 | Faker | 1.14 -> 0.01 | 1.97 -> 0.00 | 2.24 -> 0.00 | 1.16 -> **0.15** | 0.95 -> 0.00 |
| 100 | Faker | 3.29 -> 0.06 | 6.34 -> 0.00 | 7.86 -> 0.00 | 4.81 -> **0.57** | 3.71 -> 0.00 |
| 20 | official | 2.80 -> 0.00 | 1.12 -> 0.00 | 1.12 -> 0.00 | 1.48 -> 0.00 | 2.49 -> 0.00 |

With 20 people the cells of Wikidata rest on 0 to 5 cases in about 19,000 (95% upper bound 0.02 to 0.07%); those of 500 on about 1,500 draws.

Slips recovered, names of five letters or more / of any length, 20 people, %:

| From | | it | en | fr | de | es |
|---|---|---|---|---|---|---|
| Wikidata | without lists | 94.6 / 89.9 | 92.8 / 78.9 | 95.5 / 89.3 | 94.0 / 83.3 | 92.7 / 82.2 |
| | with | 90.1 / 85.6 | 79.4 / 67.5 | 86.9 / 81.3 | 85.8 / 76.0 | 86.5 / 76.6 |
| | 30,000 entries | 90.9 / 86.4 | 85.6 / 72.9 | 91.0 / 85.1 | 88.9 / 78.8 | 87.9 / 77.9 |
| Faker | without lists | 95.5 / 92.2 | 92.1 / 78.8 | 94.5 / 88.0 | 93.7 / 83.6 | 94.2 / 84.2 |
| | with | 92.0 / 88.7 | 76.9 / 65.9 | 83.3 / 77.7 | 85.8 / 76.6 | 88.5 / 79.0 |

Ordinary words taken in 1,000, corpus / public sentences, people of Wikidata:

| People | | it | en | fr | de | es |
|---|---|---|---|---|---|---|
| 20 | without lists | 2.0 / 1.6 | 0.4 / 0.9 | 0.7 / 1.1 | 0.9 / 1.3 | 0.5 / 1.1 |
| | names only | 0.5 / 0.6 | 0.1 / 0.2 | 0.1 / 0.2 | 0.5 / 0.6 | 0.2 / 0.4 |
| | names and words of the public sentences (stand-in) | 0.3 / 0.2 | 0.05 / 0.1 | 0.05 / 0.1 | 0.3 / 0.2 | 0.1 / 0.2 |
| | names and words of Tatoeba | 0.02 / 0.03 | 0.00 / 0.00 | 0.00 / 0.00 | 0.00 / 0.00 | 0.01 / 0.01 |
| 100 | without lists | 7.2 / 6.1 | 1.9 / 3.4 | 2.8 / 4.3 | 3.6 / 5.4 | 2.6 / 4.4 |
| | names and words of Tatoeba | 0.08 / 0.12 | 0.00 / 0.03 | 0.01 / 0.02 | 0.02 / 0.03 | 0.05 / 0.06 |

In German a list of words in lower case only, as in Italian, leaves 0.54 public words in 1,000 with 100 people, against 0.03.

### How long must a list be?

The most frequent names, so many first names and so many surnames, people of Wikidata. Another person taken, % / slips of five letters or more recovered, %.

| Entries of each | it | en | fr | de | es |
|---|---|---|---|---|---|
| 20 people: none | 2.60 / 95 | 1.20 / 93 | 1.27 / 96 | 1.41 / 94 | 3.60 / 93 |
| 1,000 | 0.29 / 94 | 0.23 / 92 | 0.25 / 95 | 0.28 / 93 | 0.23 / 92 |
| 10,000 | 0.09 / 92 | 0.06 / 90 | 0.06 / 93 | 0.09 / 91 | 0.03 / 90 |
| 30,000 | 0.05 / 91 | 0.02 / 86 | 0.01 / 91 | 0.03 / 89 | 0.02 / 88 |
| 100,000 | 0.03 / 90 | 0.01 / 81 | 0.01 / 89 | 0.02 / 87 | 0.02 / 87 |
| all | 0.03 / 90 | 0.00 / 80 | 0.01 / 87 | 0.01 / 86 | 0.02 / 87 |
| 100 people: 1,000 | 1.55 | 1.16 | 0.75 | 1.68 | 1.24 |
| 10,000 | 0.53 | 0.25 | 0.33 | 0.50 | 0.23 |
| 30,000 | 0.26 | 0.07 | 0.12 | 0.24 | 0.06 |
| 100,000 | 0.14 | 0.01 | 0.05 | 0.11 | 0.02 |
| all | 0.14 | 0.01 | 0.01 | 0.09 | 0.02 |

- **1,000 names already remove four fifths of the errors or more** with 20 people; the rest needs the tail. A list of 1,000 is not enough for the guard: 1 in 400 with 20 people.
- Entries beyond 30,000 buy little with 20 people and cost 1 to 6 slips in 100. All of them were frozen here; 30,000 is a fair choice too, above all in English.
- **The size is not the constraint**: all the names and words of a language are 0.6 to 1.5 MB compressed.
- England and Wales alone, without the US census: 0.02% with 20 people and 0.14% with 100 (US and British people alike), 87% of slips recovered. It would do.
- Swiss sources alone in German: 0.01% and 0.19%; Wikidata improves scopes of 100.
- The names of the five languages together: 0.00 to 0.01% with 20 people, but 3 to 9 slips in 100 more are lost. Not worth it.

## Roles

The rule of v0.7 on the parts of `../names` ("baseline + lists"), with these lists in place of Faker's. Names right, %:

| | Lists | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|---|
| texts | none, by position | 79.8 | 76.0 | 75.2 | 76.6 | 71.9 | 47.2 |
| | Faker (Italian: v0.7) | 96.4 | 96.6 | 95.2 | 98.1 | 94.4 | 86.7 |
| | **these** | 96.4 | 96.2 | 95.6 | 97.0 | 93.3 | 87.8 |
| supplementary | Faker | 89.7 | 92.2 | 89.0 | 96.4 | 97.1 | 94.7 |
| | **these** | 89.9 | 89.1 | 88.4 | 93.6 | 91.4 | 94.3 |
| the same, no title | Faker | 89.0 | 91.8 | 88.8 | 95.8 | 96.7 | 93.9 |
| | **these** | 89.2 | 89.9 | 88.7 | 94.5 | 93.0 | 94.1 |

Real people, of Wikidata, first names and surnames drawn apart:

| | Lists | it | en | fr | de | es |
|---|---|---|---|---|---|---|
| first name alone | Faker | 96.1 | 96.5 | 96.1 | 89.2 | 90.7 |
| | **these** | 96.8 | 90.6 | 96.1 | 98.2 | 88.4 |
| surname alone | Faker | 78.2 | 33.0 | 20.0 | 11.5 | 53.4 |
| | **these** | 79.0 | 87.7 | 87.2 | 85.6 | 94.7 |
| | these, 30,000 entries | 68.7 | 76.4 | 68.3 | 74.2 | 90.8 |
| first last | **these** | 99.0 | 97.3 | 98.7 | 99.4 | 98.1 |
| last first | Faker | 97.1 | 62.1 | 41.1 | 80.8 | 74.5 |
| | **these** | 97.5 | 94.1 | 97.0 | 98.3 | 96.7 |

- **Faker was circular, as `../names` said**: a third or less of real English, French and German surnames alone are told with its lists.
- **For the roles the whole list matters**: at 30,000 entries, 4 to 19 surnames alone in 100 more are taken for a first name.
- Titles must go before the rule is asked: "Herr" and "Frau" are surnames too, and a listed title changes the answer. In the design titles are data of the language.
- In the Spanish texts a surname alone is right 56 times in 100 (34 names).

## Verdict

| | Similar words | On condition |
|---|---|---|
| French | yes | |
| Spanish | yes | |
| English | yes | the maintainer confirms the terms of the US census, or England and Wales alone |
| German | yes, with the least margin | nobody has checked it against a real German register |

**The strongest argument against.** The rate of another person depends on the names nobody has listed, and these are exactly the ones measured worst: Wikidata holds notable people,
often dead, and few of the recent immigrants. For German, names of Faker that the list lacks (18% of its surnames) bring the rate back to 0.15% with 20 people and 0.57% with 100, some ten times that of Italian.
And the function gains little: the model marks 98.4 to 99.6% of slips by itself (`../known`), so the lists serve to give the right token to the four slips in five that are recovered.

## Run it

```sh
export LISTS_SRC=/tmp/pandokos-kinds/lists-src LISTS_OUT=/tmp/pandokos-kinds/lists-out     # the defaults
python3 -I fetch.py                                        # about 170 MB; some minutes of questions to Wikidata
pip install openpyxl xlrd && python3 -I build.py           # about 4 minutes
# the environment of ../known, its pools.py and cases.py done
for h in choose measure; do python3 -B similar.py $h > $LISTS_OUT/similar-$h.md; done
python3 -B sizes.py > $LISTS_OUT/sizes.md
# the environment of ../names (nameparser, Faker)
for h in choose measure; do python3 -B roles.py $h > $LISTS_OUT/roles-$h.md; done
```

`use.py` holds the cuts and the draws of people. `fetch.py --sums` says whether the files are those measured here.

## Limits

- **Wikidata is not a population**: more men, more of the past. First names and surnames are drawn apart, so couples are not real. The two halves are other draws, not other names.
- Its people of France, Spain and the United Kingdom were born where the offices counted: independent as a source, not as a population.
- The list of words comes from Tatoeba, not only from the stand-in asked for: the stand-in, 1,000 sentences a language, is too short to judge the guard.
- The row "England and Wales alone" was added after the first run on `measure`; nothing was chosen on it.
- The US census changes its counts slightly to protect people. Its names have no accents, spaces or hyphens.
- In German "ß" and "ss" stay two writings, and "ü" and "ue" too: Swiss lists write "ss". Not measured.
- Particles, relatives in one scope, two slips in a word: as in `../known`, not measured. Nor the time and memory of longer lists in the product.
- Nobody read the lists one by one: they hold a few entries that are no names.
- `fetch.py` was put together after the downloads: its parts were tried, not a whole run from an empty folder. The answers of Wikidata change from day to day.
