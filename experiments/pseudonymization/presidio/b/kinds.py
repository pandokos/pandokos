"""Part 1: recall and false positives of each kind, Presidio's recognizers beside the v0.7 patterns."""
import collections
import json
import sys

from common import ENTITY, KINDS, OUT, analyze, engine, go, load, six

C = "experiments/pseudonymization/corpus/"
T = "test/recognizer/corpus/"
L = "experiments/pseudonymization/languages/corpus/"
SETS = {
    "structured-measure": [C + "structured-measure.jsonl"],
    "structured-mistyped": [C + "structured-mistyped.jsonl"],
    "structured-negative": [C + "structured-negative.jsonl"],
    "conversations": [C + "holdout.jsonl", C + "test.jsonl"],
    "other-italian": [L + "it-choose.jsonl", L + "it-measure.jsonl", T + "final.jsonl", T + "medical.jsonl",
                      T + "long.jsonl", T + "edge.jsonl", T + "alphabets.jsonl"],
}
# presidio: flags of a registry read from configuration; presidio-hand: recognizers built by hand, as in ../rules.py
CONFIGS = ["presidio", "presidio-hand", "go", "go-alone"]

engines = {"presidio": engine(six(), ["it"]), "presidio-hand": engine(six(registry_flags=False), ["it"])}
scores = collections.Counter()
result = {}
for name, files in SETS.items():
    rows = [(f"{path}#{r['id']}", r) for path in files for r in load(path)]
    found = {c: {} for c in CONFIGS}
    for i, r in rows:
        for c, a in engines.items():
            found[c][i] = [{"start": x.start, "end": x.end, "kind": ENTITY[x.entity_type], "score": x.score}
                           for x in analyze(a, r["text"])]
        scores.update((x["kind"], x["score"]) for x in found["presidio"][i])
    for i, v in go([(i, r["text"]) for i, r in rows]).items():
        found["go"][i], found["go-alone"][i] = v["all"], v["alone"]
    for c in CONFIGS:
        with open(OUT / f"kinds-{name}-{c}.jsonl", "w") as f:
            for i, r in rows:
                f.write(json.dumps({"id": i, "findings": found[c][i]}, ensure_ascii=False) + "\n")
        n, k, fp = collections.Counter(), collections.Counter(), collections.defaultdict(list)
        groups = collections.defaultdict(lambda: [0, 0])
        misses = collections.defaultdict(list)
        for i, r in rows:
            gold = r.get("entities", [])
            for e in gold:
                kind = e["label"]
                if kind not in KINDS:
                    continue
                ok = any(x["kind"] == kind and x["start"] <= e["start"] and x["end"] >= e["end"] for x in found[c][i])
                n[kind] += 1
                k[kind] += ok
                w = r.get("writing") or r.get("style") or ""
                unseen = "unseen" if w.startswith("unseen") else w
                groups[f"{kind}|{unseen}"][0] += ok
                groups[f"{kind}|{unseen}"][1] += 1
                if not ok:
                    misses[kind].append({"writing": w, "value": r["text"][e["start"]:e["end"]], "text": r["text"][:160]})
            for x in found[c][i]:
                if not any(x["start"] < e["end"] and e["start"] < x["end"] for e in gold):
                    fp[x["kind"]].append({"category": r.get("category"), "value": r["text"][x["start"]:x["end"]],
                                          "text": r["text"][:160]})
        result[f"{name}|{c}"] = {
            "lines": len(rows), "n": n, "k": k, "fp": {a: len(b) for a, b in fp.items()},
            "fp_examples": {a: b[:10] for a, b in fp.items()},
            "fp_by_category": {a: collections.Counter(x["category"] for x in b) for a, b in fp.items()},
            "groups": groups, "misses": {a: b for a, b in misses.items()},
        }
json.dump(result, open(OUT / "kinds.json", "w"), ensure_ascii=False, indent=1)

print("scores given by each recognizer:", sorted(scores.items()))
for name in SETS:
    print(f"\n== {name} ({result[name + '|go']['lines']} lines)")
    print("kind      values | recall: " + "  ".join(CONFIGS) + " | false positives: " + "  ".join(CONFIGS))
    for kind in KINDS:
        rs = [result[f"{name}|{c}"] for c in CONFIGS]
        n = rs[0]["n"][kind]
        recall = "  ".join(f"{100 * r['k'][kind] / n:6.2f}% ({n - r['k'][kind]})" if n else "-" for r in rs)
        print(f"{kind:9} {n:6} | {recall} | " + "  ".join(str(r["fp"].get(kind, 0)) for r in rs))
