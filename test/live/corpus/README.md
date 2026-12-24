# The corpus of the live measure

The cases that the measure with real models sends through the product. Every name, telephone number, e-mail address
and street is invented by the generator of the experiments; nothing comes from a real conversation.

Written once, before the first run, and **not changed after it**: a test holds the digests.

```
cd experiments/pseudonymization
python3 models_api.py copies --emit ../../test/live/corpus --start 2000 --runs 43
python3 models_api.py tools --emit ../../test/live/corpus --start 2000 --runs 60
```

The command calls nobody. Python 3.13, standard library only. No seed from 2000 on was used by an experiment before.

| File | What | Seeds | Cases | Answers | SHA-256 |
|---|---|---|---|---|---|
| `copies.jsonl` | prose: 14 cases a seed | 2000 to 2042 | 602 | 602 | `4d2bc3d6be148469b6682dde5960d07b700ff8265eb67ebb9cda27955c494795` |
| `tools.jsonl` | tool calls: 8 cases a seed, two of them with a second answer after a search | 2000 to 2059 | 480 | 600 | `ad5f5a7a5642005d703bca302f2cebe11f8524f21de73a3aa40c25ff64ba44f2` |

A line is one case: the system text and the messages with the real values, the tools, the people to declare in the
scope before the call, the result of the search where there is one, and what a right answer holds. The sentence that
tells the model how to write the tokens is not in the lines: it is in `../sentence.txt`.
