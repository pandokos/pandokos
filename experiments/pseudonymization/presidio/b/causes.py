"""Part 1, the causes of the misses. Run after kinds.py.

Two invented shapes of the corpora are refused by Presidio on purpose: the town code A000 of the tax codes, which
does not exist, and e-mail domains under the reserved suffix .example. This script draws the tax codes again with
another town code that does not exist, M999, which Presidio's expression accepts, keeping a right check character
right and a wrong one wrong, and measures again. Then it breaks the other misses down by how the value is written.
"""
import collections
import json
import re

from common import ENTITY, OUT, analyze, engine, go, load, predefined, six

C = "experiments/pseudonymization/corpus/"
check = predefined.ItFiscalCodeRecognizer()


def right_check(first15):
    return next(c for c in "ABCDEFGHIJKLMNOPQRSTUVWXYZ" if check.validate_result(first15 + c) is True)


def redraw(value):
    at = [i for i, c in enumerate(value) if c.isalnum()]
    if len(at) != 16:
        return value
    code = "".join(value[i] for i in at).upper()
    new = code[:11] + "M999"
    delta = (ord(code[15]) - ord(right_check(code[:15]))) % 26
    new += chr(65 + (ord(right_check(new)) - 65 + delta) % 26)
    out = list(value)
    for n in range(11, 16):
        out[at[n]] = new[n].lower() if value[at[n]].islower() else new[n]
    return "".join(out)


a = engine(six(), ["it"])
print("tax code, town code M999 in place of A000")
for name, files in {"structured-measure": ["structured-measure"], "structured-mistyped": ["structured-mistyped"],
                    "conversations": ["holdout", "test"]}.items():
    rows = []
    for f in files:
        for r in load(C + f + ".jsonl"):
            values = [e for e in r["entities"] if e["label"] == "tax_code"]
            if not values:
                continue
            text = r["text"]
            for e in values:
                text = text[:e["start"]] + redraw(text[e["start"]:e["end"]]) + text[e["end"]:]
            rows.append((f"{f}#{r['id']}", text, values, r.get("writing") or r.get("style")))
    v07 = go([(i, t) for i, t, _, _ in rows])
    hit, n, missed = collections.Counter(), 0, collections.Counter()
    for i, text, values, writing in rows:
        found = {"presidio": [(x.start, x.end) for x in analyze(a, text) if x.entity_type == "IT_FISCAL_CODE"],
                 "go": [(x["start"], x["end"]) for x in v07[i]["all"] if x["kind"] == "tax_code"]}
        for e in values:
            n += 1
            for c, spans in found.items():
                ok = any(s <= e["start"] and t >= e["end"] for s, t in spans)
                hit[c] += ok
                if c == "presidio" and not ok:
                    value = text[e["start"]:e["end"]]
                    missed["written in groups" if re.search(r"\s", value) else "other"] += 1
    print(f"  {name:20} n={n}  " + "  ".join(f"{c} {100 * hit[c] / n:.2f}% ({n - hit[c]})" for c in ("presidio", "go"))
          + f"  presidio misses: {dict(missed)}")

NAMES = {" ": "space", "-": "hyphen", "\t": "tab", "\n": "line break", "\u00a0": "no-break space",
         "\u202f": "narrow no-break space"}
print("\nstructured-measure, how the values are written (Presidio, registry flags): missed/all")
found = {x["id"]: x["findings"] for x in map(json.loads, open(OUT / "kinds-structured-measure-presidio.jsonl"))}
table = collections.defaultdict(lambda: [0, 0])
for r in load(C + "structured-measure.jsonl"):
    for e in r["entities"]:
        kind, value = e["label"], r["text"][e["start"]:e["end"]]
        if kind not in ("card", "iban", "phone", "vat"):
            continue
        seps = sorted({NAMES[c] for c in value if c in NAMES})
        how = " + ".join(seps) or "no separator"
        if kind == "vat" and value.upper().startswith("IT"):
            how = "with the IT prefix"
        if kind == "card":
            digits = re.sub(r"\D", "", value)
            how += f", {'18-19' if len(digits) >= 18 else '13-17'} digits" + (", first digit 2" if digits[0] == "2" else "")
        ok = any(x["kind"] == kind and x["start"] <= e["start"] and x["end"] >= e["end"]
                 for x in found[f"{C}structured-measure.jsonl#{r['id']}"])
        table[kind, how][0] += not ok
        table[kind, how][1] += 1
for (kind, how), (miss, n) in sorted(table.items()):
    print(f"  {kind:6} {how:45} {miss:4}/{n}")
card = [v for (k, how), v in table.items() if k == "card" and how in
        ("no separator, 13-17 digits", "space, 13-17 digits", "hyphen, 13-17 digits")]
print("card, 13-17 digits, not starting with 2, no/space/hyphen separator: missed", sum(x for x, _ in card), "of",
      sum(y for _, y in card))
