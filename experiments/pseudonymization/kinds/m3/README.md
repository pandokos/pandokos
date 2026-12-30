# Which labels of the model answer for which kind

The model (the 8-bit `horizon-base` of `../../languages`) has 29 labels. These scripts run it once over the `choose`
halves of the texts of `..`, then count what it calls each kind of value, what it marks among harmless words, what
each grouping of labels finds, and at which threshold. It tests the grouping of
`planning/proposals/recognizer-on-presidio.md`, "Passo 3. I kind". No rule or pattern runs: the model alone.

**Only `*-choose.jsonl` is read.** Groupings and thresholds are chosen here, so the numbers are not results: they
are measured on the half that chose them.

```sh
python3 ../build.py /tmp/pandokos-kinds          # the texts, outside the repository
export MODEL=folder-of-the-8-bit-model           # model.onnx, config.json, tokenizer.json; see ../../languages
for i in 0 1 2; do python3 -B infer.py $i 3 250 & done; wait   # again until no shard is left (about 20 minutes)
out=/tmp/pandokos-kinds/m3-out
python3 -B confusion.py  > $out/confusion.md     # about 1 minute
python3 -B thresholds.py > $out/thresholds.md    # also writes thresholds.json
python3 -B address.py    > $out/address.md
python3 -B cost.py       > $out/cost.md          # run it on an idle machine
```

Needs numpy, onnxruntime, tokenizers. `KINDS_DATA` and `KINDS_OUT` move the two folders.

| File | What it does |
|---|---|
| `common.py` | the two groupings, the texts as words, the summed reading, the joining of an address |
| `infer.py` | one pass of the model, every label kept, one thread a process |
| `confusion.py` | top label of each kind and code, whole values by single label, by group and by any label; harmless words by label |
| `thresholds.py` | one threshold a group, found and harmless by pair, code, `bare`, `mistyped`, text form; groupings not taken |
| `address.py` | one address or several or cut; a town alone as place or address |
| `cost.py` | time of a text with all groups and with names and addresses only |

## How it is counted

- The reading is that of `../../languages`: for each token the probabilities of the labels of a group are summed, a
  word takes the highest of its tokens, a value is found when every letter and digit is in a marked word.
- A group's threshold is the lowest of 0.01, 0.02 ... 0.99 at which it marks at most 1% of the harmless words, the
  six pairs together. The budget is for each group alone: all groups together mark more, and a group that seldom
  fires on harmless words gets a very low threshold and then also marks values of other kinds. Both are printed.
- Harmless words are all words outside the values, as in `../README.md`. `optional` values are left out. A value
  with `also` is found when the group of either kind marks it.
- An address: words that reach the threshold as STREET_ADDRESS, POSTCODE and LOCATION summed, and follow each other
  with only spaces and punctuation between, join; the run is an address if one of them reaches it without LOCATION.
