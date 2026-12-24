# The corpus of the live measure

The cases that the measure with real models sends through the product. Every name, telephone number, e-mail address
and street is invented by the generator of the experiments; nothing comes from a real conversation.

Written once, before the first run, and **not changed after it**: a test holds the digests.

```
cd experiments/pseudonymization
python3 models_api.py copies --emit ../../test/live/corpus --start 2000 --runs 43
python3 models_api.py tools --emit ../../test/live/corpus --start 2000 --runs 60
```

The second corpus, chosen with `LIVE_CORPUS=2`, is for a measure that follows a change: the same command on seeds that
nothing used before, the same number of cases.

```
python3 models_api.py copies --emit DIR --start 2100 --runs 43
python3 models_api.py tools --emit DIR --start 2100 --runs 60
```

`DIR/copies.jsonl` and `DIR/tools.jsonl` are kept here as `copies2.jsonl` and `tools2.jsonl`.

The command calls nobody. Python 3.13, standard library only. No seed from 2000 on was used by an experiment before the first corpus, and none from 2100 on before the second.

| File | What | Seeds | Cases | Answers | SHA-256 |
|---|---|---|---|---|---|
| `copies.jsonl` | prose: 14 cases a seed | 2000 to 2042 | 602 | 602 | `4d2bc3d6be148469b6682dde5960d07b700ff8265eb67ebb9cda27955c494795` |
| `tools.jsonl` | tool calls: 8 cases a seed, two of them with a second answer after a search | 2000 to 2059 | 480 | 600 | `ad5f5a7a5642005d703bca302f2cebe11f8524f21de73a3aa40c25ff64ba44f2` |
| `copies2.jsonl` | prose, as `copies.jsonl` | 2100 to 2142 | 602 | 602 | `9a13213387b6f7d1da82513ef8adaa50a44d3ba91edba8180eab1a0ee356077b` |
| `tools2.jsonl` | tool calls, as `tools.jsonl` | 2100 to 2159 | 480 | 600 | `8713efc1cec6b361e284373f67ffd2ed38936319aa24fc212610be34d285540c` |

A line is one case: the system text and the messages with the real values, the tools, the people to declare in the
scope before the call, the result of the search where there is one, and what a right answer holds. The sentence that
tells the model how to write the tokens is not in the lines: the first corpus is asked with `../sentence.txt`, the
second with `../sentence2.txt`, which the integration guide gives.
