"""python effect.py : tables from what context.py wrote: scores raised, words that fired, found and harmless at 0.5."""
import collections
import json
import os
from pathlib import Path

OUT = Path(os.environ.get("F_OUT", "/tmp/presidio-f"))
KIND = {"EMAIL_ADDRESS": "email", "IBAN_CODE": "iban", "CREDIT_CARD": "card", "PHONE_NUMBER": "phone",
        "IT_FISCAL_CODE": "tax_code", "IT_VAT_CODE": "vat"}


def covers(f, e):
    return f["start"] <= e["start"] and f["end"] >= e["end"]


def overlaps(f, e):
    return f["start"] < e["end"] and e["start"] < f["end"]


def one(path):
    n, hit, harmless = collections.Counter(), collections.Counter(), collections.Counter()
    total, raised, lost = collections.Counter(), collections.Counter(), collections.Counter()
    moves, words = collections.defaultdict(collections.Counter), collections.defaultdict(collections.Counter)
    examples = []
    for line in open(path, encoding="utf-8"):
        row = json.loads(line)
        before = {(f["start"], f["end"], f["type"]): f for f in row["noop"]}
        after = {(f["start"], f["end"], f["type"]): f for f in row["spacy"]}
        lost["only without"] += len(before.keys() - after.keys())
        lost["only with"] += len(after.keys() - before.keys())
        for key, f in after.items():
            kind = KIND.get(f["type"], f["type"])
            total[kind] += 1
            old = before.get(key)
            if old and f["score"] > old["score"]:
                raised[kind] += 1
                moves[kind][f"{old['score']:g}->{f['score']:g}"] += 1
                words[kind][f["word"]] += 1
                right = any(KIND.get(f["type"]) == e["label"] and covers(f, e) for e in row["gold"])
                clean = not any(overlaps(f, e) for e in row["gold"])
                examples.append({"kind": kind, "from": old["score"], "to": f["score"], "word": f["word"],
                                 "value": f["value"], "text": row["text"], "right": right, "harmless": clean,
                                 "lang": row["lang"], "id": row["id"]})
        for t in (0, 0.5):
            for way in ("noop", "spacy"):
                found = [f for f in row[way] if f["score"] >= t]
                for f in found:
                    if not any(overlaps(f, e) for e in row["gold"]):
                        harmless[KIND.get(f["type"], f["type"]), way, t] += 1
                for e in row["gold"]:
                    if e["label"] in KIND.values():
                        hit[e["label"], way, t] += any(KIND.get(f["type"]) == e["label"] and covers(f, e)
                                                       for f in found)
        n.update(e["label"] for e in row["gold"] if e["label"] in KIND.values())
    return n, hit, harmless, total, raised, moves, words, lost, examples


def main():
    everything = []
    for path in sorted(OUT.glob("context-*.jsonl")):
        name = path.stem[len("context-"):]
        n, hit, harmless, total, raised, moves, words, lost, examples = one(path)
        everything += [dict(e, set=name) for e in examples]
        print(f"\n== {name}   unmatched findings: {dict(lost)}")
        kinds = sorted(set(total) | set(n) | {k for k, _, _ in harmless})
        for k in kinds:
            cells = f"{k:18} findings {total[k]:5} raised {raised[k]:5}"
            if n[k]:
                cells += " | found % " + "  ".join(
                    f"t={t}: {100 * hit[k, 'noop', t] / n[k]:.2f}->{100 * hit[k, 'spacy', t] / n[k]:.2f}"
                    for t in (0, 0.5)) + f" (n={n[k]})"
            cells += " | harmless " + "  ".join(
                f"t={t}: {harmless[k, 'noop', t]}->{harmless[k, 'spacy', t]}" for t in (0, 0.5))
            print(cells)
            if raised[k]:
                print(f"{'':20}moves {dict(moves[k])}  words {dict(words[k])}")
    with open(OUT / "raised.jsonl", "w", encoding="utf-8") as f:
        for e in everything:
            f.write(json.dumps(e, ensure_ascii=False) + "\n")


if __name__ == "__main__":
    main()
