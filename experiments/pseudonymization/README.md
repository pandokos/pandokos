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
| `corpus/dialogues.jsonl` | 480 short lists of mentions with the true person, for joining the forms of a name |
| `score.py` | coverage of a recognizer on the test half |
| `link.py` | compares ways of deciding who is who |

The test half has 1,362 names, 997 addresses and 1,000 structured values. The names include common words
(Viola, Stella), foreign names, short forms, surnames alone or written first, lower case, capitals and typing
errors, in shares chosen to be difficult rather than to resemble real traffic. So the results compare
engines; they do not predict the coverage of an installation.

```
python3 generate.py
python3 score.py predictions.jsonl 0.5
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
