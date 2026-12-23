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

## Recorded answers and golden files

`../recorded/<digest of the model>/<set>.jsonl.gz` holds what the recognizer answered, spans in code points and no
text: `go run ./test/recognizer/gen record` against a running image. Beside them `expected.json` holds the counts of
the holdout. The golden files of the rules, `rules/testdata/parity` of the module, are what `rules.py` of the
prototype returned on those answers: `python3 experiments/pseudonymization/golden.py <digest, 64 hexadecimal digits>`
writes them and prints the counts of `expected.json`.

A new model, or a new list of names, means new answers, new golden files and new counts, in one change.
