"""Whether the texts repeat one of the training sets of the model: PUBLIC=folder python3 overlap.py   (needs pyarrow)

The set is gretelai/gretel-pii-masking-en-v1, from the publisher of the finance set: runs of eight words in common, and
values in common. The other two training sets were not downloaded.
"""
import ast
import re

import pyarrow.parquet as pq

from common_p import DATA, read


def runs(text, size=8):
    w = re.findall(r"\w+", text.lower())
    return {" ".join(w[i:i + size]) for i in range(len(w) - size + 1)}


train = pq.read_table(DATA / "raw" / "gretel-en" / "train.parquet", columns=["text", "entities"]).to_pylist()
seen = set().union(*(runs(r["text"]) for r in train))
values = {e["entity"].lower() for r in train for e in ast.literal_eval(r["entities"])}
texts = read(DATA / "texts.jsonl")
for name, lang in (("finance", "en"), ("finance", "it"), ("templates", "en"), ("encyclopedia", "en")):
    rows = [r for r in texts if r["set"] == name and r["lang"] == lang]
    own = [runs(r["text"]) for r in rows]
    found = [r["text"][e["start"]:e["end"]].lower() for r in rows for e in r["entities"] if e["row"] in ("person", "address")]
    print(name, lang, "| runs in common, %:", round(100 * sum(len(x & seen) for x in own) / sum(map(len, own)), 2),
          "| texts with half their runs in common:", sum(len(x & seen) > len(x) / 2 for x in own if x),
          "| names and addresses in common:", sum(v in values for v in found), "of", len(found))
