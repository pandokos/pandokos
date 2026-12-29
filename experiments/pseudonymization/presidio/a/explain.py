"""Where the difference with the earlier measure comes from: python explain.py diagnose.jsonl PRESIDIO.jsonl

First the same scoring on the token probabilities of diagnose.py, read in two ways. Then the values that the
added probabilities find at 0.09 and the analyzer misses at 0.3, by the top label of their tokens.
"""
import collections
import json
import sys

sys.dont_write_bytecode = True
import report  # noqa: E402
import score  # noqa: E402  (put on the path by report)

KINDS = {"PERSON": 2, "STREET_ADDRESS": 3, "POSTCODE": 3, "LOCATION": 4}


def added(tokens):
    """The earlier measure: the probabilities of the labels of a kind, added."""
    return [t[:5] for t in tokens]


def top_only(tokens):
    """What a transformers pipeline keeps: the probability of the top label, the rest is dropped."""
    out = []
    for a, b, _, _, _, label, p in tokens:
        value = [0.0, 0.0, 0.0]
        if label[2:] in KINDS:
            value[KINDS[label[2:]] - 2] = p
        out.append([a, b, *value])
    return out


def main(diagnosed, analyzed):
    rows = score.read_rows("measure")
    tokens = {p["id"]: p["tokens"] for p in map(json.loads, open(diagnosed, encoding="utf-8"))}
    spans = {p["id"]: p["spans"] for p in map(json.loads, open(analyzed, encoding="utf-8"))}
    lines = []
    for name, way in (("probabilities of a kind added", added), ("top label only", top_only)):
        records = [score.record(r, *score.chars(r["text"], {r["id"]: way(tokens[r["id"]])}[r["id"]], "A+P"))
                   for r in rows]
        for t in (0.09, 0.3, 0.5):
            m = score.measures(records, t)
            lines.append([name, t, score.pct(score.mean(m["person"][0])), score.pct(score.mean(m["address"][0])),
                          score.pct(*m["false"])])
    print(score.table(["tokens of the full-precision model, no Presidio", "t", "names mean", "addr mean",
                       "harmless /100"], lines))

    causes, examples = collections.Counter(), collections.defaultdict(list)
    presidio = report.records(rows, spans, False)
    for row, got in zip(rows, presidio):
        best = score.record(row, *score.chars(row["text"], added(tokens[row["id"]]), "A+P"))
        for e, x, y in zip(row["entities"], best["entities"], got["entities"]):
            if x[2] < 0.09 or y[2] >= 0.3:
                continue
            inside = [t for t in tokens[row["id"]] if t[0] < e["end"] and t[1] > e["start"]]
            weak = [t for t in inside if t[5][2:] not in KINDS]
            if not weak:
                cause = "every token has a top label of a name or an address (join or width)"
            elif any(t[5] == "O" for t in weak):
                cause = "a token has O as top label"
            else:
                cause = "a token has another type as top label"
            causes[e["label"], cause] += 1
            shown = [[row["text"][t[0]:t[1]], t[5], t[6], round(t[2 if e["label"] == "person" else 3]
                                                              + (0 if e["label"] == "person" else t[4]), 3)]
                     for t in inside]
            examples[e["label"], cause].append((row["id"], row["text"], row["text"][e["start"]:e["end"]], shown,
                                                [[row["text"][a:b], k, s] for a, b, k, s in spans[row["id"]]]))
    print(score.table(["value", "cause", "missed"], [[*k, v] for k, v in sorted(causes.items())]))
    for key, found in sorted(examples.items()):
        print(key)
        for x in found[::max(1, len(found) // 4)][:4]:
            print(json.dumps(x, ensure_ascii=False))


if __name__ == "__main__":
    main(*sys.argv[1:])
