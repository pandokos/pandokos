# The corpus of the recognizer's tests

Everything here is invented: the names, addresses, codes, phones and sentences were written for this purpose and
combined by generators; no real conversation is included or paraphrased. Each line is
`{"id", "text", "style", "entities": [{"start", "end", "label", "tags"}]}`, positions in code points.

| File | How it is made |
|---|---|
| `holdout.jsonl` | a copy of the holdout half of `experiments/pseudonymization/corpus`: 2,767 messages, only to measure |
| `tuning.jsonl` | a copy of the tuning half of the same: 2,773 messages, to write rules |
| `structured.jsonl` | the 400 whole documents (JSON inside text) of `structured.py write`, its `truth` turned into entities, `name` to `person`; the phones have the prefix 395, which is not in use |
| `edge.jsonl` | `go run ./test/recognizer/gen edge`: 2,000 texts around the names and addresses of `tuning.jsonl`, with apostrophes, emoji, combining accents, capitals, CRLF, tabs, placeholders and characters that languages treat differently; a fixed seed; then the texts written by hand, `edge-apart-*`, on which a port of the rules is likely to disagree with the prototype |
| `final.jsonl` | `go run ./test/recognizer/gen final`: the sentences of `../final/material.json`, each many times with other names and addresses, in the styles of the holdout: the set of the gate, to measure only |
| `long.jsonl` | `... gen long`: 20 texts of about 1,500 characters, 20 of 6,000 and 20 of 15,000, made of one, four and ten long texts of the same material |
| `medical.jsonl` | `... gen medical`: 300 sentences with medicines and diseases and no name, from a list written in the generator |
| `alphabets.jsonl` | `... gen alphabets`: 200 messages in Italian with a name in Cyrillic, Greek, Arabic or Chinese writing |

The final set was prepared inside the project, apart from the rules, and no independent person checked it
(`../review/README.md`).

## Recorded answers and golden files

`../recorded/<digest of the model>/<set>.jsonl.gz` holds what the recognizer answered, spans in code points and no
text: `go run ./test/recognizer/gen record` against a running image. Beside them `expected.json` holds the counts of
the holdout, and, written from the measures of `T-1896` and `T-1898`, those of the final set and the harmless words of
the medical set, from which the floors of those tests come. The golden files of the rules, `rules/testdata/parity` of the module, are what `rules.py` of the
prototype returned on those answers: `python3 experiments/pseudonymization/golden.py <digest, 64 hexadecimal digits>`
writes them and prints the counts of `expected.json`.

A new model, or a new list of names, means new answers, new golden files and new counts, in one change.
