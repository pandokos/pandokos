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
| `score.py` | coverage of a recognizer on the test half |
| `rules.py` | rules and lists of names around a recognizer |
| `knowledge.py` | downloads the lists of names from open data; the data stay out of the repository |
| `shrink.py` | Rizzo-PII in 8 bits with a vocabulary reduced to Italian |
| `link.py` | compares ways of deciding who is who |
| `tolerance.py` | measures how far a written word can be from a registered name |
| `foreign.py`, `foreign.txt` | first names and surnames of the languages of foreign residents, from open data, for that measure |
| `roles.py` | first name or surname? Position alone (`nameparser`) or position and lists; needs `nameparser` 1.1.3 |
| `structured.py` | texts with JSON inside: whole text or only the values? |
| `golden.py` | what `rules.py` returns on the corpus of the product's tests, for the parity of the Go rules |
| `vault_model.py` | the rules of the vault as an executable model, attacked with random sequences of calls |
| `vault_golden.py` | the traces of that model, which the Go tests of the vault read; from this folder, `python3 -B vault_golden.py` |
| `models.py` | asks a language model the same questions with real names and with three shapes of token |
| `models_api.py` | the same with tool calls, long histories and gender, through the providers' APIs; `wire.py` speaks their protocols |
| `streams.py`, `streams/` | raw streams of answers with tokens, in three protocols, for the experiment on streams (X-5) |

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
