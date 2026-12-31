"""The tables, from G_OUT/findings.json (measure.py) and G_OUT/model.jsonl (model_cache.py). Aggregates only."""
import collections
import json
import re

from common_g import KINDS, OUT, predefined
from inputs import sets
from p1 import DROP, TaxCode

WAYS = ["P0", "P1", "P1v", "N-go", "N-py"]
data = sets()
found = json.load(open(OUT / "findings.json"))


def spans_of(name):
    return {r["text"]: [s[:2] for s in r["spans"]] for r in map(json.loads, open(OUT / name))}


# "model": person and address, as the product reads it; "model+": with the labels of the fixed-shape kinds too
model, fixed = spans_of("model.jsonl"), spans_of("model-fixed.jsonl")
wide = {t: model[t] + fixed[t] for t in model}


def holds(findings, e, kind):
    return any(k == kind and a <= e["start"] and b >= e["end"] for a, b, k in findings)


def covered(text, spans, e):
    return all(any(a <= i < b for a, b in spans) for i in range(e["start"], e["end"]) if text[i].isalnum())


print("== values found, %")
print(f"{'input':30}{'kind':9}{'values':>7}" + "".join(f"{w:>9}" for w in WAYS)
      + "".join(f"{w:>9}" for w in ("model", "model+", "P1+M+", "N+M+")))
for name in ["structured-measure", "conversations", "structured-mistyped", "redrawn-structured-measure",
             "redrawn-conversations", "redrawn-structured-mistyped"]:
    n, k = collections.Counter(), collections.Counter()
    for (_, text, gold, _), f in zip(data[name], found[name]):
        for e in gold:
            kind = e["label"]
            if kind not in KINDS or name.startswith("redrawn") and kind != "tax_code":
                continue
            n[kind] += 1
            hit = {w: holds(f[w], e, kind) for w in WAYS}
            m, x = covered(text, model[text], e), covered(text, wide[text], e)
            hit.update({"model": m, "model+": x, "P1+M+": hit["P1"] or x, "N+M+": hit["N-go"] or x})
            for w, base in (("P1+M", "P1"), ("N+M", "N-go")):
                k[kind, w] += hit[base] or m
            for w, h in hit.items():
                k[kind, w] += h
    for kind in KINDS:
        if n[kind]:
            print(f"{name:30}{kind:9}{n[kind]:7}" + "".join(
                f"{100 * k[kind, w] / n[kind]:9.2f}" for w in WAYS + ["model", "model+", "P1+M+", "N+M+"]))
            if any(k[kind, w] != k[kind, base] for w, base in (("P1+M", "P1"), ("N+M", "N-go"))):
                print(f"{'':30}{'':9}  with person and address only: P1+M {100 * k[kind, 'P1+M'] / n[kind]:.2f}, "
                      f"N+M {100 * k[kind, 'N+M'] / n[kind]:.2f}")

GROUPS = {"structured-negative": ["structured-negative"],
          "structured measure+mistyped, conversations": ["structured-measure", "structured-mistyped", "conversations"],
          "other Italian": ["other-italian"],
          "five languages": [f"languages-{x}" for x in ("it", "en", "fr", "de", "es")]}
COLS = WAYS + ["model", "P1+M", "P1v+M", "N+M", "model+", "P1+M+", "N+M+"]
print("\n== harmless: findings (overlapping no labelled value), and harmless words marked per 100 harmless words")
for group, names in GROUPS.items():
    words, marked, count = 0, collections.Counter(), collections.defaultdict(collections.Counter)
    lines = 0
    for name in names:
        for (_, text, gold, _), f in zip(data[name], found[name]):
            lines += 1

            def free(a, b):
                return not any(a < e["end"] and e["start"] < b for e in gold)

            spans = {w: [(a, b) for a, b, k in f[w] if free(a, b)] for w in WAYS}
            for w in WAYS:
                count[w].update(k for a, b, k in f[w] if free(a, b))
            spans["model"] = model[text]
            spans["model+"] = wide[text]
            for w in ("P1", "P1v", "N"):
                spans[f"{w}+M"] = spans["N-go" if w == "N" else w] + model[text]
                spans[f"{w}+M+"] = spans["N-go" if w == "N" else w] + wide[text]
            for m in re.finditer(r"\S+", text):
                if free(*m.span()):
                    words += 1
                    marked.update(w for w in COLS if any(a < m.end() and m.start() < b for a, b in spans[w]))
    print(f"\n{group}: {lines} lines, {words} harmless words")
    print(f"  {'':22}" + "".join(f"{w:>9}" for w in COLS))
    for kind in KINDS:
        if any(count[w][kind] for w in WAYS):
            print(f"  {'findings ' + kind:22}" + "".join(f"{count[w][kind]:9}" for w in WAYS))
    print(f"  {'findings, all':22}" + "".join(f"{sum(count[w].values()):9}" for w in WAYS))
    print(f"  {'words per 100':22}" + "".join(f"{100 * marked[w] / words:9.3f}" for w in COLS))

print("\n== structured-negative, findings by category of the line (non-zero)")
table = collections.defaultdict(collections.Counter)
size = collections.Counter()
for (_, text, gold, category), f in zip(data["structured-negative"], found["structured-negative"]):
    size[category] += 1
    for w in WAYS:
        table[category].update((w, k) for a, b, k in f[w])
for category in size:
    print(f"  {str(category):28} {size[category]:5} lines  " + "  ".join(
        f"{w}:{k}={v}" for (w, k), v in sorted(table[category].items())))

print("\n== values one way finds and the other does not: why (P1 against N)")
checks = {"email": predefined.EmailRecognizer(), "iban": predefined.IbanRecognizer(replacement_pairs=DROP),
          "card": predefined.CreditCardRecognizer(replacement_pairs=DROP), "tax_code": TaxCode(),
          "vat": predefined.ItVatCodeRecognizer(replacement_pairs=[("IT", ""), ("it", ""), *DROP])}
why = collections.Counter()
for name in ["structured-measure", "conversations", "structured-mistyped", "redrawn-structured-measure",
             "redrawn-conversations", "redrawn-structured-mistyped"]:
    for (_, text, gold, _), f in zip(data[name], found[name]):
        for e in gold:
            kind = e["label"]
            if kind not in checks or name.startswith("redrawn") and kind != "tax_code":
                continue
            p, n = holds(f["P1"], e, kind), holds(f["N-go"], e, kind)
            if p == n:
                continue
            value = text[e["start"]:e["end"]]
            try:
                verdict = checks[kind].validate_result(value)
            except (ValueError, KeyError):
                verdict = "raises"
            accepted = verdict is True or verdict is None and kind in ("tax_code", "iban")
            why[name, kind, "N only" if n else "P1 only",
                "class check accepts the value" if accepted else "class check refuses the value"] += 1
for key, v in sorted(why.items()):
    print("  ", *key, v)
