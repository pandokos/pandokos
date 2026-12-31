# Lists of names for English, French, German and Spanish

Lists of first names and surnames from public sources, built as the Italian ones are, and what they do for two
functions: similar words, and saying whether a word is a first name or a surname. Run on 2026-12-31. **Neither the downloads nor
the lists are in the repository**: committing them waits for a decision on the licences. Figures are of the `measure` halves; what
was chosen (`decisions.json`) was chosen on `choose` and frozen before.

Two decisions came after the first run: **English is built from the British source alone**, and **a name needs a minimum of bearers**
(sections below). Unless a table says otherwise, its figures are without the minimum: it changes Italian only.

## Answers

- **Similar words can be offered in all four languages.** With 20 known people, another person's name takes a known one's token in
  0.01 to 0.02% of cases with the lists, against 1.2 to 3.6% without; Italian with the lists of v0.7: 0.03%. These people come from a source the
  lists have not seen.
- **The list of ordinary words is needed too.** Names alone leave 0.2 to 0.6 ordinary words in 1,000 replaced; with it, 0.01 or less.
- **The price is slips not recovered**: 86 to 87 in 100 for names of five letters or more, against 93 to 96 without lists. The longer the
  list, the more slips are themselves somebody's name.
- **Size: at least 30,000 entries a kind; all of them if the wrong person matters more than the slip.**
- **Roles**: as good as with the lists of Faker on names that come from Faker, and far better on real people.
- **Minimum: 3 bearers counted by an office.** The offices of the other languages already leave out what is below; only Italian loses names, and tells fewer surnames.
- **English pays for the British source in the roles**: 84 first names alone in 100 are right, against 91 with the US census.
- **German is the weakest**: no official German source was found. Its surnames are Swiss residents and people of Wikidata.

## How the Italian lists were made

`internal/modules/pseudonymization/names`: `sources.json` (address, publisher, licence, sum), `fetch.sh`, `namesgen`, `NOTICE.md`.

- Seven municipalities publish the names of their residents: six CC BY 4.0, one IODL 2.0. Labels of Wikidata (CC0) complete them.
- 7,848 first names and 75,410 surnames, 0.98 MB. **The count is the number of residents who have the name**, where the source gives it: 3,112 first names and
  70,182 surnames have one, the others are listed with 0.
- Lower case, accents kept. First names are divided into words; surnames stay whole, an apostrophe becomes a space, more than
  three words are left out. `common.txt` (37,705 words) counts how often a word is in lower case in Tatoeba.

`build.py` repeats these rules. Differences: INSEE and INE mostly give no accents (INSEE does for first names), so a word must be **looked up
without accents and with its parts joined**, as decided for known words; and `common-any.txt` counts words with a capital too, because German nouns have one.

## Sources

The words of each licence, read on its page, are in `sources.json` with addresses and sums. All are totals by name: no list links a first name to a surname.

| Language | Source | Holds | Count | Licence, as read | In an Apache-2.0 product |
|---|---|---|---|---|---|
| fr | INSEE, Fichier des prénoms, 2025 | 49,163 first names, births 1900-2025 | births, rounded | Licence Ouverte 2.0 | yes: name INSEE and the date |
| fr | INSEE, Fichier des noms, 2018 | 218,982 surnames, births 1891-2000, 30 or more | births | Licence Ouverte 2.0 | yes: the same |
| en | ONS, Baby names, 1996-2025 | 42,000 rows, 3 or more a year | births | Open Government Licence 3.0 | yes: attribution, link |
| en | ONS, Baby surnames, 1996-2025 | 74,026 surnames, 3 or more a year | births | Open Government Licence 3.0 | yes: the same |
| en | US Census 2020, first and last names | 53,615 and 156,621, about 100 or more | residents | **not found on the page of the data** | **not used**: only to compare with |
| es | INE, nombres (2022), apellidos (2025) | 55,761 and 86,512, 20 or more | residents | terms of INE: any use, also commercial | yes: cite INE and the date, no hint of support |
| de | Bundesamt für Statistik (Switzerland), 2025 | first names of the country, 178,206 surnames of its German-speaking part, 3 or more | residents | opendata.swiss "Freie Nutzung. Quellenangabe ist Pflicht", also commercial | yes: author, title, link |
| de | Wikidata, citizens of Germany | 10,046 and 59,992 names | people in Wikidata | CC0 1.0 | yes |
| all | Tatoeba, sentences | words only | | CC BY 2.0 FR | yes: attribution, as today for Italian |

None is share-alike. Whether each of these licences sits well inside an Apache-2.0 product is a reading of their words, not legal advice.

- **US census.** The general page of the government says that works of its officers have no copyright in the United States, that some material on its sites is
  not of that kind, and that other countries may protect it. It was left out for this.
- **US Social Security, baby names**: the site refused the connection here (403). The catalogue of the government declares CC0 1.0 for it. Not used either.
- **Surnames in the United Kingdom**: the ONS answered a request for all surnames in use that it could not provide them; the births above are what it publishes. Scotland and Northern Ireland have
  offices of their own, not examined.
- **Germany**: no official count of surnames was found, by a search and in the catalogue govdata.de (0 results for "Nachnamen"). That none exists is not proven.
  Cities publish the first names of newborns only (Cologne, Munich, Leipzig, Bonn, seen in searches); Berlin's site refused the connection, Cologne's did not answer. The best known ranking of surnames rests on telephone connections of 2005; no licence was looked up.
- Zurich (CC0, only surnames with 50 people or more) and Basel (CC BY 4.0) are already inside the Swiss totals.
- **Not to be used: `names-dataset`.** Its page says that it was "generated from the massive Facebook Leak (533M accounts)".

**Rare names.** A name with one or two bearers can point at a person. The offices already leave out names below 3 (the ONS, Switzerland) to 30 (INSEE, surnames); the Italian towns and Wikidata go down to one. See the minimum below.

## The lists

| | First names | Surnames | MB, with words | gzipped | Surnames also first names | Of 1,000 frequent words, also names |
|---|---|---|---|---|---|---|
| it (v0.7) | 7,848 | 75,410 | 1.4 | | 2.3% | 253 |
| en | 39,414 | 74,026 | 1.7 | 0.7 | 9.9% | 264 |
| fr | 49,119 | 218,026 | 3.6 | 1.3 | 3.8% | 392 |
| de | 70,590 | 208,101 | 3.8 | 1.4 | 6.7% | 173 |
| es | 19,292 | 86,228 | 1.7 | 0.6 | 6.0% | 280 |

French counts are births since 1941, a stand-in for people alive. In German the two sources weigh the same.

Whose name is in the list, in 100 people or names:

| | it | en | fr | de | es |
|---|---|---|---|---|---|
| official: bearers the source itself lists, surnames | - | not known | 92.5 | - | about 93 |
| people of Wikidata, first name | 96.7 | 95.7 | 99.0 | 99.2 | 98.9 |
| people of Wikidata, surname | **79.7** | 85.1 | 88.6 | 88.7 | 96.8 |
| names of Faker, first / surnames | 92 / 71 | 100 / 100 | 99 / 100 | 99 / 82 | 97 / 100 |

The names of the corpus come from Faker: that row says nothing of real people. Spanish is the sum of the list over a population of 49.9 million of October 2026, a later date.
The new lists cover more surnames than the Italian ones.

## Similar words

Rule, slips, texts and scopes are those of `../known/similar.py`; without lists and with the Italian ones the same figures come out.
Italian: names and words of v0.7. Others: all the names and `common-any`. "Other people" are drawn from three places:

- **Wikidata**: citizens of the country, each as often as they are there. Independent of the lists; for German the list is built without them.
- **official**: from the counts of the list itself. Realistic frequencies, but **every name is in the list by construction**: the rate of another person must be near 0 and proves nothing. In English half of them are drawn from the US census, which the list does not hold.
  The "residents" of `../known` have the same defect.
- **Faker**: the names of the corpus.

Another person's name taken, %, without lists -> with:

| People | From | it | en | fr | de | es |
|---|---|---|---|---|---|---|
| 5 | Wikidata | 0.82 -> 0.00 | 0.34 -> 0.00 | 0.35 -> 0.00 | 0.40 -> 0.01 | 1.17 -> 0.00 |
| 20 | Wikidata | 2.60 -> 0.03 | 1.20 -> 0.02 | 1.27 -> 0.01 | 1.41 -> 0.01 | 3.60 -> 0.02 |
| 100 | Wikidata | 6.66 -> 0.15 | 4.51 -> 0.14 | 3.53 -> 0.01 | 5.92 -> 0.09 | 6.95 -> 0.02 |
| 500 | Wikidata | 11.0 -> 0.61 | 11.5 -> 0.85 | 9.2 -> 0.00 | 12.5 -> 0.30 | 11.5 -> 0.08 |
| 20 | Faker | 1.14 -> 0.01 | 1.97 -> 0.00 | 2.24 -> 0.00 | 1.16 -> **0.15** | 0.95 -> 0.00 |
| 100 | Faker | 3.29 -> 0.06 | 6.34 -> 0.03 | 7.86 -> 0.00 | 4.81 -> **0.57** | 3.71 -> 0.00 |
| 20 | official | 2.80 -> 0.00 | 1.12 -> 0.03 | 1.12 -> 0.00 | 1.48 -> 0.00 | 2.49 -> 0.00 |

With 20 people the cells of Wikidata rest on 0 to 5 cases in about 19,000 (95% upper bound 0.02 to 0.07%); those of 500 on about 1,500 draws.

Slips recovered, names of five letters or more / of any length, 20 people, %:

| From | | it | en | fr | de | es |
|---|---|---|---|---|---|---|
| Wikidata | without lists | 94.6 / 89.9 | 92.8 / 78.9 | 95.5 / 89.3 | 94.0 / 83.3 | 92.7 / 82.2 |
| | with | 90.1 / 85.6 | 87.1 / 74.0 | 86.9 / 81.3 | 85.8 / 76.0 | 86.5 / 76.6 |
| | 30,000 entries | 90.9 / 86.4 | 89.1 / 75.7 | 91.0 / 85.1 | 88.9 / 78.8 | 87.9 / 77.9 |
| Faker | without lists | 95.5 / 92.2 | 92.1 / 78.8 | 94.5 / 88.0 | 93.7 / 83.6 | 94.2 / 84.2 |
| | with | 92.0 / 88.7 | 85.4 / 73.1 | 83.3 / 77.7 | 85.8 / 76.6 | 88.5 / 79.0 |

Ordinary words taken in 1,000, corpus / public sentences, people of Wikidata:

| People | | it | en | fr | de | es |
|---|---|---|---|---|---|---|
| 20 | without lists | 2.0 / 1.6 | 0.4 / 0.9 | 0.7 / 1.1 | 0.9 / 1.3 | 0.5 / 1.1 |
| | names only | 0.5 / 0.6 | 0.2 / 0.4 | 0.1 / 0.2 | 0.5 / 0.6 | 0.2 / 0.4 |
| | names and words of the public sentences (stand-in) | 0.3 / 0.2 | 0.1 / 0.2 | 0.05 / 0.1 | 0.3 / 0.2 | 0.1 / 0.2 |
| | names and words of Tatoeba | 0.02 / 0.03 | 0.00 / 0.00 | 0.00 / 0.00 | 0.00 / 0.00 | 0.01 / 0.01 |
| 100 | without lists | 7.2 / 6.1 | 1.9 / 3.4 | 2.8 / 4.3 | 3.6 / 5.4 | 2.6 / 4.4 |
| | names and words of Tatoeba | 0.08 / 0.12 | 0.00 / 0.03 | 0.01 / 0.02 | 0.02 / 0.03 | 0.05 / 0.06 |

In German a list of words in lower case only, as in Italian, leaves 0.54 public words in 1,000 with 100 people, against 0.03.

### How long must a list be?

The most frequent names, so many first names and so many surnames, people of Wikidata. Another person taken, % / slips of five letters or more recovered, %.

| Entries of each | it | en | fr | de | es |
|---|---|---|---|---|---|
| 20 people: none | 2.60 / 95 | 1.20 / 93 | 1.27 / 96 | 1.41 / 94 | 3.60 / 93 |
| 1,000 | 0.29 / 94 | 0.34 / 92 | 0.25 / 95 | 0.28 / 93 | 0.23 / 92 |
| 10,000 | 0.09 / 92 | 0.08 / 91 | 0.06 / 93 | 0.09 / 91 | 0.03 / 90 |
| 30,000 | 0.05 / 91 | 0.03 / 89 | 0.01 / 91 | 0.03 / 89 | 0.02 / 88 |
| 100,000 | 0.03 / 90 | 0.02 / 88 | 0.01 / 89 | 0.02 / 87 | 0.02 / 87 |
| all | 0.03 / 90 | 0.02 / 88 | 0.01 / 87 | 0.01 / 86 | 0.02 / 87 |
| 100 people: 1,000 | 1.55 | 1.32 | 0.75 | 1.68 | 1.24 |
| 10,000 | 0.53 | 0.35 | 0.33 | 0.50 | 0.23 |
| 30,000 | 0.26 | 0.20 | 0.12 | 0.24 | 0.06 |
| 100,000 | 0.14 | 0.14 | 0.05 | 0.11 | 0.02 |
| all | 0.14 | 0.14 | 0.01 | 0.09 | 0.02 |

- **1,000 names already remove seven tenths of the errors or more** with 20 people; the rest needs the tail. A list of 1,000 is not enough for the guard: 1 in 300 to 450 with 20 people.
- Entries beyond 30,000 buy little with 20 people and cost 1 to 4 slips in 100. All of them were frozen here; 30,000 is a fair choice too.
- **The size is not the constraint**: all the names and words of a language are 0.6 to 1.4 MB compressed.
- Swiss sources alone in German: 0.01% and 0.19%; Wikidata improves scopes of 100.
- The names of the five languages together: 0.00 to 0.01% with 20 people, but 3 to 9 slips in 100 more are lost. Not worth it.

## Roles

The rule of v0.7 on the parts of `../names` ("baseline + lists"), with these lists in place of Faker's. Names right, %:

| | Lists | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|---|
| texts | none, by position | 79.8 | 76.0 | 75.2 | 76.6 | 71.9 | 47.2 |
| | Faker (Italian: v0.7) | 96.4 | 96.6 | 95.2 | 98.1 | 94.4 | 86.7 |
| | **these** | 96.4 | 94.7 | 92.4 | 97.0 | 93.3 | 87.8 |
| supplementary | Faker | 89.7 | 92.2 | 89.0 | 96.4 | 97.1 | 94.7 |
| | **these** | 89.9 | 91.3 | 87.4 | 93.6 | 91.4 | 94.3 |
| the same, no title | Faker | 89.0 | 91.8 | 88.8 | 95.8 | 96.7 | 93.9 |
| | **these** | 89.2 | 91.8 | 88.0 | 94.5 | 93.0 | 94.1 |

Real people, of Wikidata, first names and surnames drawn apart:

| | Lists | it | en | fr | de | es |
|---|---|---|---|---|---|---|
| first name alone | Faker | 96.1 | 96.5 | 96.1 | 89.2 | 90.7 |
| | **these** | 96.8 | 83.5 | 96.1 | 98.2 | 88.4 |
| surname alone | Faker | 78.2 | 33.0 | 20.0 | 11.5 | 53.4 |
| | **these** | 79.0 | 80.1 | 87.2 | 85.6 | 94.7 |
| | these, 30,000 entries | 68.7 | 75.3 | 68.3 | 74.2 | 90.8 |
| first last | **these** | 99.0 | 94.5 | 98.7 | 99.4 | 98.1 |
| last first | Faker | 97.1 | 62.1 | 41.1 | 80.8 | 74.5 |
| | **these** | 97.5 | 90.5 | 97.0 | 98.3 | 96.7 |

- **Faker was circular, as `../names` said**: a third or less of real English, French and German surnames alone are told with its lists.
- **For the roles the whole list matters**: at 30,000 entries, 4 to 19 surnames alone in 100 more are taken for a first name.
- Titles must go before the rule is asked: "Herr" and "Frau" are surnames too, and a listed title changes the answer. In the design titles are data of the language.
- In the Spanish texts a surname alone is right 56 times in 100 (34 names).

## English from the British source alone

The people of Wikidata are half British, half American; the texts are of both.

| | without lists | ONS alone | with the US census |
|---|---|---|---|
| first names / surnames | | 39,414 / 74,026 | 74,034 / 194,621 |
| another person taken, 5 / 20 / 100 / 500 people, % | 0.34 / 1.20 / 4.51 / 11.5 | 0.00 / 0.02 / 0.14 / 0.85 | 0.00 / 0.00 / 0.01 / 0.06 |
| cases | 132 / 225 / 365 / 202 | 0 / 3 / 11 / 15 | 0 / 0 / 1 / 1 |
| slips recovered, 5 letters or more / any, 20 people, % | 92.8 / 78.9 | 87.1 / 74.0 | 79.4 / 67.5 |
| ordinary words in 1,000, 100 people, corpus / public | 1.9 / 3.4 | 0.00 / 0.03 | 0.00 / 0.03 |
| surname alone, British / American, % | | 87.7 / 72.6 | 87.0 / 88.3 |
| first name alone, British / American, % | | 85.5 / 81.5 | 91.6 / 89.6 |
| in the list: first name, British / American, % | | 95.6 / 92.8 | 97.0 / 96.7 |
| in the list: surname, British / American, % | | 94.1 / 76.6 | 96.3 / 95.1 |

- For similar words the British list is the better trade: 8 slips in 100 more, at the rate of Italian for another person.
- **Older names are in the list but weigh too little.** Births of 1996-2025 hold few people called Bill, Donald, Norman, Dennis or Keith, so the count of the surname
  wins and the first name alone is taken for a surname. Few are missing altogether: Dick, Wally, Vic, Chuck.
- **Surnames of immigrants to Britain are there, those of America are not**: Hoover, Auerbach, Roosevelt, Kellogg, Edelstein are missing. The source counts parents of today, so recent arrivals are
  well held; surnames of people who had no children there in thirty years are not. No measure separates immigrants.

## A minimum of bearers

**Rule: a name enters a list with at least 3 bearers counted by an office, the tables of a language added up, each in its own unit (residents or births);
a name that no office has counted enters only if Wikidata lists it.** `minimum.py` measures it. Chosen on `choose`: the highest of 1, 2, 3, 5, 10, 20, 50, 100 that keeps another person, with 20 known people, at 0.03% or less in every
language (3: 0.027% in Italian; 5: 0.054%).

`measure`, people of Wikidata; the lists with the words. "+": names without an official count are kept. A minimum that is not shown leaves nothing out.

| | Minimum | First names / surnames | Another person, 20 / 100 people, % | Slips recovered, 5 letters or more, % | Surname alone, % | Entries that are frequent words, % |
|---|---|---|---|---|---|---|
| it | none | 7,848 / 75,410 | 0.03 / 0.14 | 90.1 | 79.0 | 1.4 |
| it | 1 | 3,112 / 70,182 | 0.05 / 0.21 | 90.4 | 76.5 | 1.3 |
| it | 2 | 3,112 / 38,046 | 0.06 / 0.26 | 90.9 | 70.9 | 2.0 |
| it | 2+ | 7,848 / 43,274 | 0.03 / 0.19 | 90.5 | 73.4 | 1.9 |
| it | 3 | 2,600 / 28,153 | 0.08 / 0.31 | 91.3 | 68.0 | 2.3 |
| it | 3+ | 7,336 / 33,381 | 0.05 / 0.25 | 90.9 | 70.5 | 2.1 |
| it | 5+ | 7,118 / 23,823 | 0.05 / 0.28 | 91.4 | 65.9 | 2.3 |
| it | 10+ | 6,291 / 15,117 | 0.09 / 0.50 | 91.9 | 57.3 | 2.6 |
| it | 20+ | 5,701 / 10,509 | 0.16 / 0.75 | 92.4 | 48.0 | 2.6 |
| it | 50+ | 5,285 / 7,466 | 0.22 / 1.06 | 92.8 | 35.4 | 2.4 |
| it | 100+ | 5,097 / 6,177 | 0.30 / 1.37 | 93.0 | 26.3 | 2.0 |
| en | none | 39,414 / 74,026 | 0.02 / 0.14 | 87.1 | 80.1 | 1.1 |
| en | 5 | 29,174 / 52,655 | 0.02 / 0.15 | 87.9 | 78.8 | 1.4 |
| en | 10 | 23,401 / 42,177 | 0.02 / 0.16 | 88.4 | 77.4 | 1.5 |
| en | 20 | 18,217 / 32,827 | 0.04 / 0.19 | 88.9 | 75.9 | 1.8 |
| en | 50 | 12,448 / 22,677 | 0.04 / 0.19 | 89.4 | 73.4 | 2.2 |
| en | 100 | 8,597 / 15,940 | 0.06 / 0.21 | 89.8 | 70.8 | 2.6 |
| fr | none | 49,119 / 218,026 | 0.01 / 0.01 | 86.9 | 87.2 | 0.6 |
| fr | 10 | 35,962 / 218,026 | 0.01 / 0.01 | 87.3 | 87.2 | 0.6 |
| fr | 20 | 27,528 / 218,026 | 0.01 / 0.01 | 87.5 | 87.2 | 0.6 |
| fr | 50 | 18,843 / 158,171 | 0.01 / 0.05 | 88.5 | 84.5 | 0.7 |
| fr | 100 | 13,394 / 96,198 | 0.01 / 0.07 | 89.7 | 80.3 | 0.9 |
| de | none | 70,590 / 208,101 | 0.01 / 0.09 | 85.8 | 85.6 | 0.3 |
| de | 2 | 69,192 / 188,168 | 0.01 / 0.14 | 86.1 | 81.5 | 0.3 |
| de | 3 | 68,940 / 182,548 | 0.01 / 0.15 | 86.2 | 79.2 | 0.3 |
| de | 5+ | 47,900 / 140,728 | 0.02 / 0.16 | 86.9 | 81.4 | 0.3 |
| de | 10+ | 30,547 / 86,792 | 0.04 / 0.23 | 88.4 | 73.0 | 0.5 |
| de | 20+ | 20,019 / 60,138 | 0.06 / 0.38 | 89.4 | 64.2 | 0.5 |
| de | 50+ | 12,010 / 43,589 | 0.18 / 0.69 | 90.2 | 53.2 | 0.6 |
| de | 100+ | 8,401 / 37,681 | 0.21 / 0.98 | 90.8 | 44.9 | 0.5 |
| es | none | 19,292 / 86,228 | 0.02 / 0.02 | 86.5 | 94.7 | 1.1 |
| es | 50 | 11,205 / 44,930 | 0.02 / 0.06 | 87.9 | 92.8 | 1.8 |
| es | 100 | 7,574 / 27,602 | 0.02 / 0.09 | 88.8 | 90.5 | 2.3 |

Frequent words are the 5,000 most often in lower case in Tatoeba; they miss the German nouns.

- **A minimum does not clean the lists.** Frequent words that are names (Rossi, Bianchi, Brown, White) have many bearers: their share rises with the minimum. 980 entries just below the cuts (20 first names and 20 surnames a cut) were read by eye,
  one reader who is no native speaker: none clearly not a name, about 20 unsure ("verde", "renew", "arc", "adjacent", "glauben", "dalai"), 2 in Hebrew letters. 50 German entries are not in Latin letters or mix them.
- **It does not make the function better either**: no figure but the slips improves, by less than 1 in 100 at 3.
- **What it is for**: a surname with one resident points at that resident. Of the 32,136 Italian surnames with one, 32% have two or three words, mostly the double surname of one person.
- French, Spanish and English do not change: their offices leave out names below 30, 20 and 3 (first names in France below 5). German does not change: the Swiss office leaves out below 3.
- **What it costs, all in Italian**: 42,029 of 75,410 surnames and 512 of 7,848 first names go. Surnames alone told: 70.5% against 79.0%. In the texts all roles 96.0% against 96.4%, in the supplementary names 85.8% against 89.9%.
  Another person: 0.05% against 0.03% with 20 people (9 cases and 5), 0.25% against 0.14% with 100. On `measure` it is above the bar that chose it.

**Names without a count.** 4,736 Italian first names and 5,228 surnames have 0. It means "not counted", not "nobody": they come from Wikidata and from four municipal tables that `namesgen` reads
without a count (first names of Vicenza and Vittorio Veneto, surnames of Barcellona and Matera). At least 749 surnames cannot come from Wikidata, which gave 4,479. The built list does not say which is which, so the rule was measured with all of them kept ("3+") and with all left
out ("3"): the true figure is between. In German a person of Wikidata is not a bearer: one citizen there stands for many residents, so these names are kept without a count. Asked as bearers ("3" in German) they cost 6 surnames alone in 100.

**The strongest argument against.** The unit is not the same thing everywhere. The Italian surnames count 593,322 residents of a few towns, one Italian in a hundred: one resident there may be a hundred in the country, while 3 births in England are nearly all there are.
The same number is strict in Italian and void elsewhere, it costs the only language already released, and it protects names that the towns have themselves published.

## Verdict

| | Similar words | On condition |
|---|---|---|
| French | yes | |
| Spanish | yes | |
| English | yes | first names alone get the wrong role 16 times in 100 |
| German | yes, with the least margin | nobody has checked it against a real German register |

**The strongest argument against.** The rate of another person depends on the names nobody has listed, and these are exactly the ones measured worst: Wikidata holds notable people,
often dead, and few of the recent immigrants. For German, names of Faker that the list lacks (18% of its surnames) bring the rate back to 0.15% with 20 people and 0.57% with 100, some ten times that of Italian.
And the function gains little: the model marks 98.4 to 99.6% of slips by itself (`../known`), so the lists serve to give the right token to the four slips in five that are recovered.

## Run it

```sh
export LISTS_SRC=/tmp/pandokos-kinds/lists-src LISTS_OUT=/tmp/pandokos-kinds/lists-out     # the defaults
python3 -I fetch.py                                        # about 170 MB; some minutes of questions to Wikidata
pip install openpyxl xlrd && python3 -I build.py; python3 -I build.py en-US en-both   # about 4 minutes; the second only to compare with
# the environment of ../known, its pools.py and cases.py done
for h in choose measure; do python3 -B similar.py $h > $LISTS_OUT/similar-$h.md; python3 -B minimum.py guard $h > $LISTS_OUT/minimum-$h.md; done
python3 -B sizes.py > $LISTS_OUT/sizes.md; python3 -B minimum.py lists; python3 -B minimum.py sample
# the environment of ../names (nameparser, Faker)
for h in choose measure; do python3 -B roles.py $h > $LISTS_OUT/roles-$h.md; python3 -B minimum.py roles $h; done
```

`use.py` holds the cuts and the draws of people. `fetch.py --sums` says whether the files are those measured here.

## Limits

- **Wikidata is not a population**: more men, more of the past. First names and surnames are drawn apart, so couples are not real. The two halves are other draws, not other names.
- Its people of France, Spain and the United Kingdom were born where the offices counted: independent as a source, not as a population.
- The list of words comes from Tatoeba, not only from the stand-in asked for: the stand-in, 1,000 sentences a language, is too short to judge the guard.
- The British list had been measured on `measure` before it was decided, and the first tables on Italian had been seen too: nothing was chosen on them, but the halves were not fresh.
- In German "ß" and "ss" stay two writings, and "ü" and "ue" too: Swiss lists write "ss". Not measured.
- Particles, relatives in one scope, two slips in a word: as in `../known`, not measured. Nor the time and memory of longer lists in the product.
- Nobody read the lists one by one: they hold a few entries that are no names.
- `fetch.py` was put together after the downloads: its parts were tried, not a whole run from an empty folder. The answers of Wikidata change from day to day.
