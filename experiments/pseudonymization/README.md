# Pseudonymization experiments

Material for the experiments of the [pseudonymization design](../../planning/proposals/pseudonymization-high-level-design.md),
section 9. It is not part of the product: nothing here is built, shipped or run by the tests.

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
| `link.py` | compares ways of deciding who is who |

The test half has 1,362 names, 997 addresses and 1,000 structured values. The names include common words
(Viola, Stella), foreign names, short forms, surnames alone or written first, lower case, capitals and typing
errors, in shares chosen to be difficult rather than to resemble real traffic. So the results compare
engines; they do not predict the coverage of an installation.

```
python3 generate.py
python3 score.py predictions.jsonl 0.5
python3 knowledge.py /some/folder
python3 link.py            # with nameparser 1.1.3 it also measures the approach of the first integrator's service
```

## First results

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

**Joining the forms of a name**, 40 dialogues for each of 12 cases. A dialogue is counted if it happens at
least once.

| Rule | One person split | Two people joined | Wrong value restored |
|---|---|---|---|
| first name as key, with `nameparser` | 240 | 160 | 123 |
| one token per written form | 400 | 0 | 0 |
| words contained, both ways | 80 | 40 | 0 |
| words contained, longer form first | 160 | 0 | 0 |
| the same, with the people declared by the caller | 120 | 0 | 0 |

The cases weigh the same whatever their frequency in real life, so the totals only rank the rules. "Words
contained" is the *word inclusion* rule of
[Lee et al., 2013](https://aclanthology.org/J13-4004.pdf), section 3.3.5.
