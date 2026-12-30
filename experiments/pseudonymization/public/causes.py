"""Why some figures are what they are: PUBLIC=folder python3 causes.py      (needs phonenumbers)"""
import collections
import json
import re
import sys

import phonenumbers

from common_p import DATA, LANGS, OUT, read
from report import chars, every_kind, names_only, pct, table, with_places

texts = {t["id"]: t for t in read(DATA / "texts.jsonl")}
rules = {r["id"]: r for r in read(OUT / "rules.jsonl")}
model = {r["id"]: r["tokens"] for r in read(OUT / "model.jsonl")}
REGIONS = {"it": ["IT"], "en": ["US", "GB"], "fr": ["FR"], "de": ["DE"], "es": ["ES"]}


def valid(value, region):
    try:
        return phonenumbers.is_valid_number(phonenumbers.parse(value, region))
    except phonenumbers.NumberParseException:
        return False


def group(value, lang):
    if value.startswith("+"):
        return "valid, with +" if valid(value, None) else "not a valid number"
    regions = REGIONS[lang] if lang != "en" else ["GB"] if value.startswith("0") else ["US"]
    return "valid, national" if any(valid(value, r) for r in regions) else "not a valid number"


phones, repeated = collections.defaultdict(collections.Counter), collections.defaultdict(list)
labels = collections.defaultdict(collections.Counter)
names = collections.defaultdict(collections.Counter)
corner, cards = collections.Counter(), collections.defaultdict(list)
often = collections.Counter()
for lang in LANGS:
    with open(DATA / "raw" / "multinerd" / f"test_{lang}.jsonl", encoding="utf-8") as f:
        for r in map(json.loads, f):
            value = []
            for word, tag in [*zip(r["tokens"], r["ner_tags"]), ("", 0)]:
                if value and tag != 2:
                    often[" ".join(value)] += 1
                    value = []
                if tag in (1, 2):
                    value.append(word)
for i, t in texts.items():
    text = t["text"]
    first = chars(text, model[i], names_only)
    kind = with_places(text, chars(text, model[i], every_kind))
    for e in t["entities"]:
        a, b = e["start"], e["end"]
        need = [x for x in range(a, b) if text[x].isalnum()]
        rule = {w: any(k in e["kinds"] and x <= a and y >= b for x, y, k, *_ in rules[i][w]) for w in ("P0", "P", "N")}
        if e["row"] == "phone":
            c = phones[t["set"], t["lang"], group(text[a:b], t["lang"])]
            whole = all(kind[x] for x in need)
            c.update(["n", *(w for w in rule if rule[w]), *(["model"] if whole else []),
                      *(w + "+model" for w in rule if rule[w] or whole)])
            repeated[t["set"], t["lang"], text[a:b]].append([rule["P"], rule["N"], whole, rule["P"] or whole, rule["N"] or whole])
        if t["set"] == "finance":
            most = collections.Counter(kind[x] or "not marked" for x in need).most_common(1)[0][0]
            labels[e["row"]][most] += 1
        if t["set"] == "encyclopedia" and e["row"] == "person":
            value = text[a:b]
            told = "a ruler or a title" if re.search(r"\b[IVX]+\b", value) or value[0].islower() else \
                "in the set once or twice" if often[value] < 3 else "in the set 3 to 9 times" if often[value] < 10 else \
                "in the set 10 times or more"
            names[told, t["lang"]].update(["n"] + ["hit"] * all(first[x] for x in need))
        if t["set"] == "templates" and e["row"] == "address":
            key = "the corner of ..." if "corner of" in text[a:b].lower() else \
                "military post" if re.search(r"\b(?:APO|FPO|DPO)\b", text[a:b], re.I) else "the others"
            corner[key, "n"] += 1
            corner[key, "hit"] += all(first[x] for x in need)
        if e["row"] == "card, right check digit":
            for w in ("P0", "P", "N"):
                if not rule[w]:
                    digits = re.sub(r"\D", "", text[a:b])
                    cards[t["set"], w].append(f"{len(digits)} digits, {digits[:2]}..")

print("## Phones\n")
table(["set", "language", "number", "n", "P0", "P", "N", "model", "P+model", "N+model"], [
    [*k, c["n"], *(pct(c[x], c["n"]) for x in ("P0", "P", "N", "model", "P+model", "N+model"))] for k, c in sorted(phones.items())])
print("Every different number counted once:\n")
by = collections.defaultdict(list)
for (s, lang, _), hits in repeated.items():
    by[s, lang].append([sum(h[j] for h in hits) / len(hits) for j in range(5)])
table(["set", "language", "different numbers", "P", "N", "model", "P+model", "N+model"], [
    [*k, len(v), *(f"{100 * sum(x[j] for x in v) / len(v):.1f}" for j in range(5))] for k, v in sorted(by.items())])
print("## The kind most of the value is given by the model, finance, %\n")
table(["value", "n", "kinds"], [[row, sum(c.values()), ", ".join(f"{k} {100 * v / sum(c.values()):.0f}" for k, v in c.most_common(6))]
                                for row, c in sorted(labels.items())])
print("## Names of two words or more in the encyclopedia, by how often the whole test files name the person\n")
table(["group", *LANGS, "all"], [[g, *(f"{pct(names[g, x]['hit'], names[g, x]['n'])} [{names[g, x]['n']}]" for x in LANGS), pct(
    sum(names[g, x]["hit"] for x in LANGS), sum(names[g, x]["n"] for x in LANGS)) + f" [{sum(names[g, x]['n'] for x in LANGS)}]"]
    for g in ("a ruler or a title", "in the set once or twice", "in the set 3 to 9 times", "in the set 10 times or more")])
print("## Addresses of the templates\n")
table(["shape", "n", "found"], [[g, corner[g, "n"], pct(corner[g, "hit"], corner[g, "n"])] for g in ("the corner of ...", "military post", "the others")])
print("## Valid cards the rules miss\n")
for k, v in sorted(cards.items()):
    print("-", *k, len(v), dict(collections.Counter(v).most_common(12)))
