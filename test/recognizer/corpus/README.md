# The corpus of the recognizer's tests

Everything here is invented: the names, addresses, codes, phones and sentences were written for this purpose and
combined by generators; no real conversation is included or paraphrased. Each line is
`{"id", "text", "style", "entities": [{"start", "end", "label", "tags"}]}`, positions in code points.

| File | How it is made |
|---|---|
| `holdout.jsonl` | a copy of the holdout half of `experiments/pseudonymization/corpus`: 2,767 messages, only to measure |
| `tuning.jsonl` | a copy of the tuning half of the same: 2,773 messages, to write rules |
| `structured.jsonl` | the 400 whole documents (JSON inside text) of `structured.py write`, its `truth` turned into entities, `name` to `person`; the phones have the prefix 395, which is not in use |
| `edge.jsonl` | written by the generator of the recognizer of v0.7: 2,000 texts around the names and addresses of `tuning.jsonl`, with apostrophes, emoji, combining accents, capitals, CRLF, tabs, placeholders and characters that languages treat differently; a fixed seed; then the texts written by hand, `edge-apart-*`, on which a port of the rules is likely to disagree with the prototype |
| `final.jsonl` | the sentences of one hand-written material, each many times with other names and addresses, in the styles of the holdout: the set of the gate, to measure only |
| `long.jsonl` | the same generator: 20 texts of about 1,500 characters, 20 of 6,000 and 20 of 15,000, made of one, four and ten long texts of the same material |
| `medical.jsonl` | the same generator: 300 sentences with medicines and diseases and no name, from a list written in the generator |
| `alphabets.jsonl` | the same generator: 200 messages in Italian with a name in Cyrillic, Greek, Arabic or Chinese writing |

The final set was prepared inside the project, apart from the rules of the recognizer of v0.7, and no person checked it.

These are the sets of the recognizer of v0.7. Its generator, its recorded answers and its review sample are in the
history of the repository; the tests read `final.jsonl` and `holdout.jsonl` to measure, and change no file here.
