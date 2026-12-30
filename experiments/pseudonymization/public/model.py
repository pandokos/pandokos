"""Our reading of the model on the public texts, once: PUBLIC=folder MULTI=folder python3 model.py [texts to read]

For each token the probabilities of the labels of a kind added (GROUPS); kinds under 0.01 are left out. Writes
PUBLIC/out/model.jsonl, and goes on from where it stopped. MULTI: see ../languages/run.py.
"""
import json
import sys
import time

from common_p import DATA, GROUPS, NAMES, OUT, read
import run

_, window, overlap = run.MODELS["horizon-base"]
run.MODELS["horizon-base"] = (tuple(GROUPS.values()), window, overlap)

if __name__ == "__main__":
    model = run.Model("horizon-base", threads=3)
    path = OUT / "model.jsonl"
    done = {r["id"] for r in read(path)} if path.exists() else set()
    rows = [r for r in read(DATA / "texts.jsonl") if r["id"] not in done]
    if sys.argv[1:]:
        rows = rows[:int(sys.argv[1])]
    start = time.monotonic()
    with open(path, "a", encoding="utf-8") as f:
        for r in rows:
            tokens = [[a, b, {NAMES[i]: round(v, 4) for i, v in enumerate(p) if v >= .01}] for a, b, *p in model.tokens(r["text"])]
            f.write(json.dumps({"id": r["id"], "tokens": [t for t in tokens if t[2]]}) + "\n")
            f.flush()
    print(len(rows), "texts in", round(time.monotonic() - start), "s")
