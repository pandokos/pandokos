# Trial C: how a local module hooks into Presidio, and what the Italian rules yield

Run on 2026-12-29: `presidio-analyzer` 2.2.366, onnxruntime 1.32.0, torch 2.16.0 (CPU), transformers 5.27.1, Python 3.13, a shared
4-core virtual machine. Texts of `../../languages/corpus`: `choose` was read, `measure` was only scored. No rule was
written or changed.

## Answer

- **Of eleven families, one earns its place clearly: the street pattern** (addresses 91.5 -> 99.4). It is YAML, no code.
- **The name lists earn it narrowly** (names 91.0 -> 93.2, 11 names of 500). They need one class of ours, 40 lines.
- Titles, apostrophes, particles, the address tail, the uncertain words: under one point each, or already covered.
- **The context enhancement carries nothing**: the rule that suited it (an uncertain word that is in a list) gains
  0 names. Adding the probabilities with a threshold of 0.09 already takes those words.
- **How the model is read matters more than the module for names**: reading it our way gives +5.8 names, the lists +2.2.
- A module never takes away if it is a recognizer that returns only its own findings. The earlier collapse came from
  rules that **rewrote** the output of the model.
- `language` alone selects both language and country: Presidio accepts `en-IT`.

## 1. Yield per family (Italian, `measure`: 500 names, 330 addresses)

Percent; harmless: words marked per 100. "sum": probabilities of a kind added, threshold 0.09. "stock":
`HuggingFaceNerRecognizer` at 0.3, as in trial A. The rules only add to what the model found. `families.py` is a copy
of `../../rules.py` with switches; with all of them on it gives the same words on every text (asserted by `yield.py`).

| | sum: names | addresses | harmless | stock: names | addresses | harmless |
|---|---|---|---|---|---|---|
| **the model alone** | **91.0** | **91.5** | **1.73** | **85.2** | **82.4** | **0.50** |
| + titles (dott., sig.ra, cognome:, mi chiamo) | 91.6 | 91.5 | 1.73 | 86.2 | 82.4 | 0.50 |
| + street word, words, number, then postcode and town | 91.0 | 99.4 | 2.23 | 85.2 | 95.5 | 1.05 |
| + street word and capitalised words | 91.0 | 97.3 | 1.84 | 85.2 | 89.7 | 0.61 |
| + tail (number, staircase, town) of an address found | 91.0 | 98.5 | 1.81 | 85.2 | 91.5 | 0.57 |
| + uncertain word (0.15-0.5) that is in the lists | 91.0 | 91.5 | 1.88 | 85.2 | 82.4 | 0.50 |
| + listed first name, not an ordinary word or a town | 92.2 | 91.5 | 1.77 | 86.6 | 82.4 | 0.53 |
| + the same for surnames, with a capital | 91.2 | 91.5 | 1.75 | 85.4 | 82.4 | 0.52 |
| + capitalised listed word inside a sentence | 91.4 | 91.5 | 1.84 | 85.6 | 82.4 | 0.61 |
| + first name and surname side by side | 92.2 | 91.5 | 1.99 | 87.6 | 82.4 | 0.83 |
| + apostrophes (Dell'Olio) | 91.0 | 91.5 | 1.73 | 85.2 | 82.4 | 0.50 |
| + particles joined to a name | 91.0 | 91.5 | 1.77 | 85.4 | 82.4 | 0.52 |
| + the five list families | 93.6 | 91.5 | 2.21 | 89.2 | 82.4 | 0.90 |
| **+ all** | **94.2** | **99.7** | **2.73** | **90.4** | **95.8** | **1.51** |
| all without titles | 93.6 | 99.7 | 2.73 | 89.4 | 95.8 | 1.51 |
| all without street and number | 94.2 | 99.1 | 2.38 | 90.4 | 92.1 | 1.07 |
| all without street and capitals | 94.2 | 99.4 | 2.73 | 90.4 | 95.5 | 1.51 |
| all without tail | 94.2 | 99.7 | 2.71 | 90.4 | 95.8 | 1.49 |
| all without uncertain words | 94.2 | 99.7 | 2.63 | 90.4 | 95.8 | 1.51 |
| all without first names | 93.2 | 99.7 | 2.73 | 89.2 | 95.8 | 1.51 |
| all without surnames | 94.2 | 99.7 | 2.73 | 90.4 | 95.8 | 1.51 |
| all without capitalised listed words | 94.0 | 99.7 | 2.65 | 90.2 | 95.8 | 1.44 |
| all without pairs | 93.2 | 99.7 | 2.52 | 88.2 | 95.8 | 1.23 |
| all without apostrophes | 94.2 | 99.7 | 2.73 | 90.4 | 95.8 | 1.51 |
| all without particles | 94.2 | 99.7 | 2.69 | 90.2 | 95.8 | 1.47 |
| all without the lists | 91.6 | 99.7 | 2.28 | 86.4 | 95.8 | 1.09 |
| the output of the rules in place of the model's (v0.7) | 94.2 | 99.7 | 2.27 | 90.4 | 95.8 | 1.36 |

One name is 0.2 points; one address 0.3. The earlier 94.0 / 99.1 used the top label with moved scores; same rules.

**Which earn their place** (more than about one point on our reading):

| Family | Names or addresses gained, `choose` / `measure` | |
|---|---|---|
| street and number | 46 of 330 / 26 of 330 addresses | **yes** |
| street and capitals; tail | the same addresses: 0 / 1 more beside the first | no, covered |
| first names + pairs | 6 of 492 / 11 of 500 names | **yes, narrowly**: 1.7 points over the two halves |
| titles | 3 / 3 names | no (0.6; 1.0 on the stock reading) |
| surnames, capitalised, uncertain, apostrophes, particles | 0-1 / 0-2 names each | no |

On `choose` the first names alone gave 1 name and the pairs 5; on `measure` 6 and 6. The two are kept together because the
class and the lists are the same. Which of the two matters more is within the noise.

**Could a lower threshold buy the same?** No (`budget.py`; the threshold is chosen on `it-choose` for equal harmless words):

| `it-measure` | names | addresses | harmless |
|---|---|---|---|
| model + the two street families | 91.0 | 99.7 | 2.23 |
| model alone at 0.035 | 92.0 | 92.4 | 2.99 |
| model + the five list families | 93.6 | 91.5 | 2.21 |
| model alone at 0.039 | 92.0 | 92.1 | 2.87 |

## 2. A local module never takes away

The Italian rules on the texts of the other languages (`measure`, sum):

| Texts | | names | addresses | harmless | found: gained / lost / cut |
|---|---|---|---|---|---|
| en | model alone | 94.6 | 97.0 | 1.50 | |
| | v0.7 way: the rules rewrite | 95.4 | **6.1** | 3.89 | 4 / **300** / 310 |
| | adding, all families | 95.4 | 97.0 | 4.52 | 4 / 0 / 0 |
| fr | model alone | 91.5 | 89.4 | 0.89 | |
| | v0.7 way | 92.5 | 10.6 | 1.08 | 5 / 260 / 285 |
| | adding | 92.5 | 89.4 | 1.33 | 5 / 0 / 0 |
| de | model alone | 93.7 | 81.2 | 1.65 | |
| | v0.7 way | 94.5 | 10.9 | 2.91 | 6 / 234 / 290 |
| | adding | 94.5 | 81.8 | 3.34 | 6 / 0 / 0 |
| es | model alone | 94.3 | 80.0 | 1.62 | |
| | v0.7 way | 95.1 | 30.0 | 2.87 | 12 / 173 / 227 |
| | adding | 95.1 | 82.4 | 3.14 | 12 / 0 / 0 |

Each family alone, on either reading of the model and on every language: 0 lost, 0 cut.

**The mechanism of the collapse is two rules together.** `rules.find` receives spans without their kind. (1) It decides
the kind again: an address only if the span starts with an Italian street word, otherwise a name. (2) It drops from names
every word with a digit. `12 Baker Street, LS1 4AB` becomes a name and loses `12`, `LS1` and `4AB`. Without either one of
the two, English addresses are back at 97.0. No street or list family takes part.

**The design that makes it impossible.** `EntityRecognizer.analyze(text, entities)` does not receive the findings of the
others, and the analyzer adds up what each returns. A pattern, a deny list, or a class that implements only `analyze`
can add and nothing else. No check is needed. Running model and module together gave exactly the union of the
two runs on all 4,950 texts. The one door is `enhance_using_context`, which sees and can change the findings of every
recognizer (trial D). **Rule: a module does not implement it, and does not derive from the recognizer of the model.**

**What a module can still do is mark too much.** On English: the names mark 1.6 more harmless words per 100 (the list of ordinary words
to leave out is Italian), the street pattern 1.25. The latter is one fault of the existing pattern: nothing says that the street
word must end, so `p.le` (piazzale) matches the start of `please`, and `please send it to 44` is an address. In `en-choose`
all 25 matches are this. Left as it is, since no rule was to be changed.

## 3. The hook

| Family | Hook | Python of ours |
|---|---|---|
| street and number | (a) pattern recognizer in YAML: the regex of v0.7, unchanged | 0 |
| first names + pairs | (d) a class, `NameListRecognizer`, that only adds | 40 lines, for every language |
| first names alone | (b) a deny list in YAML works, same 6 names, but slow (below) | 0 |
| uncertain words | (c) context enhancement: nothing to gain | - |
| titles, if ever wanted | not tried; a pattern with a lookbehind looks possible | - |

**Why the lists are not a YAML deny list.** Presidio makes one regular expression of the list. Pairs cannot be expressed,
and the time grows with the list (module alone, 300 messages, no model):

| | p50 ms | p95 ms | peak MB |
|---|---|---|---|
| no module | 0.01 | 0.02 | 99 |
| street pattern | 0.07 | 0.21 | 99 |
| `NameListRecognizer`: 7,838 first names, 75,386 surnames | 0.20 | 0.31 | 117 |
| both | 0.28 | 0.54 | 117 |
| deny list, 7,314 first names | 6.6 | 10.5 | 128 |
| deny list, 54,884 surnames | 63 | 96 | 262 (8.7 s to load) |

### The prototype

`modules/` is one installable package. A module is a folder of data: `it/recognizers.yaml` (two entries) and the
lists (links to those of the product; the wheel holds the files). The class is generic: it takes the folder of its language. A second language is a
folder, with no Python. The configuration of an image is `cat base.yaml it/recognizers.yaml`.

| | Lines (not empty, not comments) |
|---|---|
| `pandokos_modules/__init__.py` | 40 Python |
| `it/recognizers.yaml` | 12 YAML |
| `gunicorn.conf.py`, to import the class | 1 Python |
| `pandokos_model.py`, our reading of the model (the base, not the module; it also uses `../../languages/run.py`) | 30 Python |

Through Presidio, `measure`, texts of all languages sent with `language: it`:

| Texts | | names | addresses | harmless | found: gained / lost / cut |
|---|---|---|---|---|---|
| it, sum | model | 91.0 | 91.5 | 1.73 | |
| | + streets | 91.0 | 99.4 | 2.23 | 26 / 0 / 0 |
| | + names | 93.2 | 91.5 | 2.05 | 11 / 0 / 0 |
| | **model and module** | **93.2** | **99.4** | **2.54** | 37 / 0 / 0 |
| it, stock | model | 85.2 | 82.4 | 0.50 | |
| | **model and module** | **88.8** | **95.5** | **1.44** | 61 / 0 / 0 |
| en, sum | model and module | 95.4 | 97.0 | 4.34 | 4 / 0 / 0 |
| fr, sum | model and module | 92.5 | 89.4 | 1.28 | 5 / 0 / 0 |
| de, sum | model and module | 94.3 | 81.8 | 2.34 | 5 / 0 / 0 |
| es, sum | model and module | 95.1 | 82.1 | 2.78 | 11 / 0 / 0 |

It gives the names and addresses of the same three families in `families.py` (93.2 / 99.4). Harmless words are 0.05
higher: the class does not know that a word is inside an address. Against all the families it gives up 1.0 names and 0.3 addresses.

### Overlaps

Presidio removes a finding only when one **of the same type** contains it with an equal or higher score. So `v. enrico fermi 89, 43180 Parma`
came back from the service three times: address `v. enrico fermi 89` (with the space before it) from the model, address to the end from the pattern,
person `enrico fermi` from the lists.

- **A module can rely on**: everything it returns arrives, except a duplicate; an inner finding goes away in Pandokos
  (`outermost` in `detect/pipeline.go`); nothing found ends up in clear because of an overlap.
- **It must not rely on**: the order of recognizers, its score deciding against another, seeing what others found, or
  Presidio choosing between types.

Pandokos' rule is not enough as it is, in three points:

1. **Same type, partial overlap must become one value.** The rule was written for word-by-word findings that never overlap. From
   reading the code (not run), `pieces` and `joins` assume it, and an overlapping address would slice the text backwards.
2. **Of two that overlap, the leftmost wins.** `di Via Leonardo` (a pair in the lists) starts one word before `Via Leonardo da
   Vinci 178/2` and cuts it. Nothing goes out in clear, but one address becomes two values.
3. **Two equal spans of different types have no order.** Here the address wins.

Values that come out whole and of the right type, Italian, with points 1 and 3 done (a Python copy of the rule, `evaluate.py`):

| `it-measure`, sum | right | gained / lost against the model alone |
|---|---|---|
| model alone | 88.0 | |
| model and module, leftmost first | 92.9 | 45 / 4 |
| model and module, longest first | 93.4 | 45 / 0 |

Longest first is what Pandokos already does for the values it knows. All the losses come from the names, none from the street pattern.

## 4. Language and country

**Presidio's language code may be `xx-YY`** (its own validation: `^[a-z]{2}(-[A-Z]{2})?$`), and it only compares
strings. So the pair is the language: `en-IT` is "writes English, speaks of Italy".

- **A module declares** what it serves in `supported_languages` of each entry, by what the entry knows. An address or a code of Italy:
  `[it, it-IT, en-IT, ...]`. A list whose exceptions are Italian words: `[it, it-IT]`, and any other `it-XX` in use.
- **An installation** lists the pairs it serves in `supported_languages` of the configuration. Entries for others are skipped with a warning.
- **A request** carries one string, made by Pandokos: `language` if there is no country, `language-COUNTRY` otherwise.
- **A marked part of the text** is a call of its own: the service takes one language per call, also with a list of texts.

Seen on the stock service over HTTP (`select.sh`, rules only), with Italy's tax code recognizer listed the same way:

| `language` | Recognizers that run |
|---|---|
| `it`, `it-IT` | `it_names`, `it_streets`, `ItFiscalCodeRecognizer` |
| `en-IT` | `it_streets`, `ItFiscalCodeRecognizer` |
| `en`, `en-GB` | none here (with the model: the model) |
| `pt`, not configured | `500`: `No matching recognizers` |

There is no fallback from `en-IT` to `en`: each pair is listed, and an unlisted one is an error, which suits "no protection only promised".
Thirty pairs, the street pattern and three recognizers of Presidio on all: 117 MB and 0.42 ms, no more memory than eight. The model needs one session shared by all (`lru_cache`, in
`pandokos_model.py`); the stock recognizer would load one copy per pair (trial A).

`country_code` is not used: from YAML it selects nothing (trial D). Choosing by entity type does not work here: an Italian address is `ADDRESS`
like any other.

## 5. Verdict

**Recommended.** One package of ours with two generic classes: our reading of the model and `NameListRecognizer`. A module is data:
a few YAML entries and, if it has them, lists. The Italian module is the street pattern and the name lists. Modules add recognizers and never
touch the findings of others. The pair language-country travels in Presidio's `language`. The image joins the YAML with `cat`. Overlaps are settled in
Pandokos, with one value for overlapping findings of one type, the longest first, and an order for equal spans.

If only one thing is kept, it is the street pattern: most of the gain, no Python, no data, no licence, no value cut.
The lists are the maintainer's call: 11 names of 500 for 40 lines, 1.5 MB of data with licences to follow, and 0.3 harmless words per 100. Without them
names stay at 91.0 against 95.2 of v0.7; with them 93.2.

**What it costs** (in process, 2 threads, the 300 messages of `../a/messages.py`, median of three interleaved runs):

| | p50 ms | p95 ms | peak MB |
|---|---|---|---|
| model | 127 | 185 | 805 |
| + streets | 127 | 187 | 805 |
| + names | 134 | 197 | 805 |
| + both | 125 | 183 | 805 |

The differences are noise; two short jobs ran on the machine meanwhile (single runs of the model alone: 183 to 217 ms at p95); measured alone the module takes 0.3 ms. The lists take 18 MB,
hidden here under the peak of loading the model.

**What I would not build**: one package per module, a plugin registry or a tool that merges configurations; a context enhancer; a recognizer derived
from the model's per language; titles, particles, apostrophes, tails; per-country selection in the service; YAML deny lists over a few hundred words.

**The strongest argument against it.** The gain of the street pattern may be a property of these texts. The corpus and the rules come from the
same project, and its Italian addresses are a street word, a name and a number in all their variety of abbreviations, which is what the pattern
describes. On the older `holdout` set the same model with all the rules found 93.6% of addresses, not 99 (`../../languages/README.md`). And
half of what is recommended is one regular expression and one list: the right name for that may be "Italian entries of the configuration", not "module".
The answer is that nothing here is built *for* modules, so nothing is lost if the word goes away.

## Not done, not verified

- The street pattern with the end of the street word fixed; titles as a pattern; a list of ordinary words for other languages.
- Our reading of the model through the HTTP service (only in process). The stock recognizer with the module was tried over HTTP with two texts.
- Real modules for other languages: whether a French or German one would yield anything is not known. Spanish and French addresses are the lowest (80.0, 89.4; German 81.2).
- The Go code was read, not run; `evaluate.py` copies its rule by hand. In the first run equal spans of two types were ordered at random. The order was
  fixed (address first) **after** seeing the first `measure` figures of the "right" column: it moved by up to 0.9, and the values lost in Italian went from
  7 to 4 (leftmost first) and from 5 to 0 (longest first). No other column was affected.
- `measure` was used for many comparisons, and the choice of families looks at it: differences of a few names are not evidence.
- Long texts, concurrent requests, the reference server, Python 3.12.

## Files and how to run

| File | What it does |
|---|---|
| `families.py`, `yield.py`, `budget.py` | sections 1 and 2 |
| `modules/` | the package with the Italian module |
| `conf/sum.yaml`, `conf/stock.yaml`, `pandokos_model.py` | the two bases inside Presidio |
| `through.py`, `evaluate.py` | texts through Presidio, and their tables |
| `select.sh`, `gunicorn.conf.py` | the stock service, language and country |
| `cost.py` | time and memory |

```sh
# from this folder. MULTI: as in ../../languages/README.md, after `run.py horizon-base`; STOCK: a folder with choose.jsonl and
# measure.jsonl, the output of ../a/analyze.py at threshold 0. V: presidio-analyzer, onnxruntime, tokenizers, numpy
export MULTI=/some/folder STOCK=/other/folder O=/tmp/presidio-c PYTHONDONTWRITEBYTECODE=1
pip install --no-deps -e modules
python yield.py measure; python budget.py
M=modules/pandokos_modules/it/recognizers.yaml
cat conf/sum.yaml $M > $O/sum+it.yaml; sed /SummedModel/d conf/sum.yaml > $O/none.yaml; cat $O/none.yaml $M > $O/module.yaml
python through.py conf/sum.yaml $O/sum.jsonl measure it
python through.py $O/sum+it.yaml $O/sum+it.jsonl measure it
python through.py $O/module.yaml $O/module.jsonl measure it
python evaluate.py measure model=$O/sum.jsonl "model and module=$O/sum+it.jsonl" [--longest]
python cost.py $O/sum+it.yaml messages.json        # messages.json: ../a/messages.py
APP_DIR=/the/app VENV=/the/venv LOG=$O sh select.sh $O/none.yaml $M 3931      # APP_DIR as in ../d
```
