# Can `nameparser` divide a name into its parts?

`nameparser` 3.2.2 on the names of `../texts`, in Italian, English, French, German and Spanish. The question: given the
words of a person as written, which words form one part, which part is a first name and which a surname, what stays in
clear (titles, suffixes, initials), and with which capitals to write it.

**Answer: not as the thing that divides names.** If each word with its particles is a part, a fixed list of about 40
particles does as well in Italian, French, German and Spanish; in English the library is 2.5 to 2.8 points better on
supplementary names and up to 1.6 on the texts. If a double surname must be one part, both need lists of names, and
English still favours the library (8 points on supplementary names). The roles come from the lists, not from the library.
The library is better on titles and suffixes, which the simple way does not know at all.

## Running it

```sh
pip install nameparser==3.2.2 Faker==40.83.0
export KINDS_DATA=/tmp/pandokos-kinds NAMES_OUT=/tmp/pandokos-kinds/names-out   # the defaults
python3 choose.py             # every configuration, on `choose` only
python3 spans.py measure      # the people as the model returns them; needs what ../m4 needs
python3 measure.py measure    # every table; about 2.5 minutes
python3 cost.py
```

| File | What it does |
|---|---|
| `cases.py` | the names: from the texts, supplementary, and whole lists |
| `parts.py` | the ways to divide a name, and the rule of v0.7 brought to Python |
| `judge.py` | compares with the truth |
| `decisions.json` | the settings, chosen on `choose` and fixed before the first run on `measure` |

## What is compared

- **library as it comes**: default settings, Spanish pack for Spanish. The library has no pack for the other languages.
- **library chosen**: every word it marks as a particle goes on with the next; a title stays in clear only if it is a
  salutation, an academic title or has a period; for Italian, the particles of v0.7 are added.
- **baseline**: spaces, a fixed list of particles, first word first name, last word surname, a comma turns the order.
- **+ lists**: the parts as above, the roles by the rule of v0.7. **Italian: the open lists of v0.7. Other languages:
  Faker's lists, from which most of the names were drawn too: circular, an indication of a ceiling and not a result.**
- **v0.7**: its particles and rule, Italian only.

Percentages of names, never of words. *Texts*: 253, 263, 250, 265, 267, 271 different names, so one name is
about 0.4 points. *Supplementary*: names put together for the cases that the texts lack or have rarely (titles,
suffixes, double surnames, particles); their mix is invented, so only differences between methods mean something.

## Boundaries

As the design wants them: a surname is one part, however many words; each first name is one.

Texts:

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 98.8 | 99.6 | 99.6 | 99.6 | 97.4 | 87.8 |
| library chosen | 99.6 | 100.0 | 100.0 | 99.6 | 97.4 | 88.2 |
| library + lists | 99.6 | 100.0 | 100.0 | 100.0 | 97.8 | 88.9 |
| baseline | 100.0 | 99.6 | 98.4 | 100.0 | 97.0 | 62.4 |
| baseline + lists | 100.0 | 99.6 | 98.4 | 100.0 | 98.1 | 88.9 |
| v0.7 | 100.0 | - | - | - | - | - |

Supplementary:

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 78.5 | 84.8 | 84.8 | 79.4 | 75.9 | 88.3 |
| library chosen | 84.9 | 88.2 | 87.9 | 82.7 | 80.8 | 91.0 |
| library + lists | 96.3 | 99.4 | 98.1 | 94.1 | 94.4 | 96.7 |
| baseline | 87.9 | 83.3 | 83.1 | 87.6 | 85.0 | 87.0 |
| baseline + lists | 95.7 | 91.7 | 90.4 | 98.3 | 97.8 | 96.7 |
| v0.7 | 95.7 | - | - | - | - | - |

Word by word: each word with its particles is a part, also in a double surname. It does not depend on the order.

Texts:

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 98.8 | 99.6 | 99.6 | 100.0 | 98.9 | 99.6 |
| library chosen | 99.6 | 100.0 | 100.0 | 100.0 | 98.9 | 100.0 |
| library + lists | 99.6 | 100.0 | 100.0 | 100.0 | 98.9 | 100.0 |
| baseline | 100.0 | 99.6 | 98.4 | 100.0 | 98.9 | 100.0 |
| baseline + lists | 100.0 | 99.6 | 98.4 | 100.0 | 98.9 | 100.0 |
| v0.7 | 100.0 | - | - | - | - | - |

Supplementary:

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 90.7 | 96.1 | 96.0 | 92.0 | 88.8 | 97.3 |
| library chosen | 99.8 | 100.0 | 99.8 | 95.3 | 95.0 | 100.0 |
| library + lists | 99.8 | 100.0 | 99.8 | 95.3 | 95.0 | 100.0 |
| baseline | 99.9 | 97.5 | 97.2 | 100.0 | 96.9 | 100.0 |
| baseline + lists | 99.9 | 97.5 | 97.2 | 100.0 | 96.9 | 100.0 |
| v0.7 | 99.9 | - | - | - | - | - |

Names that leave a particle alone as a part, supplementary (the vault would learn "de" or "von"):

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 8.2 | 2.6 | 2.3 | 7.5 | 10.1 | 2.7 |
| library chosen | 0.0 | 0.0 | 0.0 | 4.2 | 3.9 | 0.0 |
| library + lists | 0.0 | 0.0 | 0.0 | 4.2 | 3.9 | 0.0 |
| baseline | 0.0 | 1.9 | 2.0 | 0.0 | 2.6 | 0.0 |
| baseline + lists | 0.0 | 1.9 | 2.0 | 0.0 | 0.5 | 0.0 |
| v0.7 | 0.0 | - | - | - | - | - |

The library does not know French "des", nor German "zum", "zur" and "ten". This was seen on `measure` and not repaired.
The particles of the baseline and those of the supplementary names were written by the same hand: its figures are
optimistic there.

## Leaks: words of a name left in clear

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| texts, library chosen | 0.0 | 0.0 | 0.0 | 0.0 | 0.7 | 0.0 |
| texts, baseline | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 |
| supplementary, library chosen | 0.1 | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 |
| supplementary, baseline | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 |
| model spans, library chosen | 0.4 | 0.4 | 0.4 | 0.4 | 0.8 | 0.4 |
| model spans, baseline | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 |
| model spans with two people, library chosen | 12.5 | 16.7 | 16.7 | 16.7 | 12.5 | 11.1 |
| model spans with two people, baseline | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 |

As it comes, the library also leaks surnames that are titles (Bishop, Pope): 0.1, 1.3, 1.5, 0.0, 0.3, 0.0 on the
supplementary names. Names that the model misses
entirely are not counted here. The leaks with two people did not appear on `choose`; there are 12 to 18 such spans a pair. With invented names: in "Mario Rossi, Anna
Bianchi, Luca Verdi" the library reads "Luca Verdi" as a suffix.

The opposite, a title taken as a name, supplementary:

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 2.5 | 0.0 | 0.0 | 2.1 | 0.0 | 3.1 |
| library chosen | 2.5 | 4.3 | 4.5 | 3.7 | 0.0 | 3.1 |
| library + lists | 2.5 | 4.3 | 4.5 | 3.7 | 0.0 | 3.1 |
| baseline | 13.3 | 19.4 | 19.1 | 13.9 | 13.6 | 14.0 |
| baseline + lists | 13.3 | 19.4 | 19.1 | 13.9 | 13.6 | 14.0 |
| v0.7 | 13.3 | - | - | - | - | - |

The baseline has no list of titles. Adding one was not measured.

## Roles

Texts:

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 79.4 | 76.4 | 76.4 | 77.0 | 73.0 | 72.7 |
| library chosen | 79.8 | 76.4 | 76.4 | 77.0 | 73.0 | 73.1 |
| library + lists | 96.4 | 97.0 | 96.8 | 98.1 | 94.0 | 86.7 |
| baseline | 79.8 | 76.0 | 75.2 | 76.6 | 71.9 | 47.2 |
| baseline + lists | 96.4 | 96.6 | 95.2 | 98.1 | 94.4 | 86.7 |
| v0.7 | 95.7 | - | - | - | - | - |

Texts, a surname alone:

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 0.0 | 0.0 | 0.0 | 3.2 | 2.9 | 0.0 |
| library chosen | 0.0 | 0.0 | 0.0 | 3.2 | 2.9 | 0.0 |
| library + lists | 100.0 | 87.1 | 83.9 | 87.1 | 70.6 | 47.1 |
| baseline | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 |
| baseline + lists | 100.0 | 87.1 | 80.6 | 87.1 | 70.6 | 47.1 |
| v0.7 | 100.0 | - | - | - | - | - |

Supplementary:

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 57.8 | 62.4 | 62.7 | 58.4 | 57.1 | 69.7 |
| library chosen | 62.4 | 62.4 | 62.7 | 58.4 | 57.1 | 69.7 |
| library + lists | 90.4 | 97.5 | 94.6 | 92.2 | 93.7 | 94.7 |
| baseline | 52.0 | 48.3 | 48.0 | 52.9 | 50.7 | 52.3 |
| baseline + lists | 89.7 | 92.2 | 89.0 | 96.4 | 97.1 | 94.7 |
| v0.7 | 88.9 | - | - | - | - | - |

Without lists a lone word is always a first name and "Rossi Mario" is always turned around.

## Everything right: boundaries, roles, nothing leaked, no title taken

Texts (their names have no titles):

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 79.4 | 76.4 | 76.4 | 77.0 | 73.0 | 72.7 |
| library chosen | 79.4 | 76.4 | 76.4 | 77.0 | 73.0 | 73.1 |
| library + lists | 96.0 | 97.0 | 96.8 | 98.1 | 94.0 | 86.7 |
| baseline | 79.8 | 76.0 | 75.2 | 76.6 | 71.9 | 47.2 |
| baseline + lists | 96.4 | 96.6 | 95.2 | 98.1 | 94.4 | 86.7 |
| v0.7 | 95.7 | - | - | - | - | - |

Supplementary:

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 55.6 | 62.4 | 62.7 | 56.5 | 57.1 | 67.3 |
| library chosen | 59.8 | 59.4 | 58.7 | 55.2 | 57.1 | 67.3 |
| library + lists | 88.1 | 93.2 | 90.3 | 88.9 | 93.7 | 91.6 |
| baseline | 38.6 | 35.7 | 35.6 | 39.0 | 38.0 | 38.3 |
| baseline + lists | 77.1 | 76.8 | 74.4 | 82.5 | 83.6 | 80.7 |
| v0.7 | 76.4 | - | - | - | - | - |

## People as the model returns them

Spans of `../m4`, cut at line ends, semicolons, colons, bars, quotes and brackets; per occurrence, missed ones included.

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 96.3 | 98.1 | 97.9 | 93.2 | 92.9 | 89.1 |
| library chosen | 96.6 | 98.6 | 98.1 | 93.2 | 92.9 | 89.1 |
| library + lists | 96.1 | 98.6 | 97.1 | 92.2 | 92.1 | 89.7 |
| baseline | 97.8 | 98.8 | 97.7 | 93.9 | 93.8 | 76.7 |
| baseline + lists | 96.8 | 98.8 | 96.7 | 92.6 | 92.7 | 90.5 |
| v0.7 | 96.6 | - | - | - | - | - |

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| library as it comes | 97.4 | 98.6 | 98.3 | 93.9 | 94.6 | 96.7 |
| library chosen | 97.6 | 99.0 | 98.5 | 93.9 | 94.6 | 96.5 |
| library + lists | 97.6 | 99.0 | 98.5 | 93.9 | 94.6 | 96.5 |
| baseline | 98.3 | 99.2 | 98.1 | 94.3 | 95.2 | 97.7 |
| baseline + lists | 98.3 | 99.2 | 98.1 | 94.3 | 95.2 | 97.7 |
| v0.7 | 98.3 | - | - | - | - | - |

## Capitals

Supplementary names. `name`: the library decides on the whole name, `word`: each word is corrected only if it is all
lower or all upper; `always`: as v0.7 does.

| | it-IT | en-GB | en-US | fr-FR | de-DE | es-ES |
|---|---|---|---|---|---|---|
| as-written, library/name | 100.0 | 100.0 | 100.0 | 100.0 | 100.0 | 100.0 |
| as-written, library/word | 100.0 | 100.0 | 100.0 | 100.0 | 100.0 | 100.0 |
| as-written, simple/word | 100.0 | 100.0 | 100.0 | 100.0 | 100.0 | 100.0 |
| as-written, v0.7/always | 87.5 | 75.9 | 75.3 | 73.3 | 62.5 | 64.5 |
| lower, library/name | 79.8 | 92.2 | 90.8 | 86.7 | 88.6 | 95.8 |
| lower, library/word | 79.8 | 92.2 | 90.8 | 86.7 | 88.6 | 95.8 |
| lower, simple/word | 100.0 | 87.4 | 86.8 | 85.8 | 75.0 | 77.0 |
| lower, v0.7/always | 87.5 | 75.9 | 75.3 | 73.3 | 62.5 | 64.5 |
| one part in capitals, library/name | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 | 0.0 |
| one part in capitals, library/word | 78.3 | 90.8 | 90.0 | 85.8 | 71.7 | 85.0 |
| one part in capitals, simple/word | 100.0 | 80.0 | 83.3 | 80.8 | 66.7 | 69.2 |
| one part in capitals, v0.7/always | 100.0 | 80.0 | 83.3 | 80.8 | 66.7 | 69.2 |

The library writes Italian "de Luca". On names already right, only `always` does damage.

## Cost

On a machine with other work running: import 65 ms and 8 MB (Spanish pack: 122 ms, 15 MB); 0.15 ms a name (median), 0.26
with capitals; the baseline 0.006 ms. 3.4 MB on disk, no dependencies. License: LGPL-2.1-or-later.

## Limits

- Titles, particles and double surnames of the supplementary names were chosen by one person, partly the same in the two
  halves, and no native speaker checked them.
- In Spanish the rule of v0.7 expects one surname, so lists make "first last" worse than the library alone.
- The Python copy of the v0.7 rule gave the same roles as the Go code on 13,711 names; the division into words was not
  compared.
- Not measured: a list of titles on the baseline, real lists of names for the other languages, names from outside these
  languages as a group, "de" as a word of the vault in real texts.
