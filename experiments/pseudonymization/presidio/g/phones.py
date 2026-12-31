"""Phones: the listed writings of trial B, dates and times taken as phones, and the leniency setting of the library.

The writings are the invented ones of b/phones.py. Over the corpora, only counts are printed.
"""
import collections
import re

import phonenumbers

from common_g import KINDS, analyze, engine, go, predefined
from inputs import of_b, sets
from v07 import find

(PHONES,) = of_b("phones.py", "PHONES")
(OTHERS,) = of_b("phones.py", "OTHERS")
LENIENCY = {0: "POSSIBLE", 1: "VALID (default)", 2: "STRICT_GROUPING", 3: "EXACT_GROUPING"}
E164 = {"02 1234 5678": "+390212345678", "+44 20 7946 0958": "+442079460958"}
engines = {n: engine([predefined.PhoneRecognizer(supported_language="it", supported_regions=("IT",), leniency=n)],
                     ["it"]) for n in LENIENCY}


def e164(written):
    try:
        return phonenumbers.format_number(phonenumbers.parse(written, "IT"), phonenumbers.PhoneNumberFormat.E164)
    except phonenumbers.NumberParseException:
        return None


texts = [(f"{n}:{w}", t) for n, s in enumerate(PHONES + OTHERS)
         for w, t in (("alone", s), ("sentence", f"ecco {s} come detto"))]
g = go(texts)


def phones_in(way, key, text):
    if way == "N-go":
        return [text[f["start"]:f["end"]] for f in g[key]["all"] if f["kind"] == "phone"]
    if way == "N-py":
        return [text[a:b] for a, b, k in find(text) if k == "phone"]
    return [text[x.start:x.end] for x in analyze(engines[way], text)]


WAYS = [*LENIENCY, "N-go", "N-py"]
print("== the listed writings (alone and in a sentence), ways 0-3 are Presidio's leniency")
right, wrong = collections.Counter(), collections.defaultdict(list)
for key, text in texts:
    n = int(key.split(":")[0])
    s = (PHONES + OTHERS)[n]
    for way in WAYS:
        hits = phones_in(way, key, text)
        if n < len(PHONES):
            expected = E164.get(s, "+393420001234")
            right[way, "found"] += bool(hits)
            right[way, "E.164 right"] += any(e164(h) == expected for h in hits)
        elif hits and key.endswith("alone"):
            wrong[way].append(s)
for way in WAYS:
    print(f"  {way!s:5} phones {right[way, 'found']}/{2 * len(PHONES)}, E.164 right {right[way, 'E.164 right']}; "
          f"taken among the non-phones: {wrong[way]}")

data = sets()
DATE = re.compile(r"\d{1,4}[./-]\d{1,2}[./-]\d{1,4}")
TIME = re.compile(r"\d{1,2}[.:]\d{2}(?:[.:]\d{2})?(?:-\d{1,2}[.:]\d{2})?")
STAMP = re.compile(r"\d{6}(?:\d{2})?")
harmless = [n for n in data if not n.startswith("redrawn")]
print("\n== findings on harmless text by the phone way alone, all non-redrawn inputs, by the form of what is taken")
print("   (the line's category in structured-negative, for those that have one)")
for way in WAYS:
    form, category, hit, total = collections.Counter(), collections.Counter(), collections.Counter(), collections.Counter()
    for name in harmless:
        rows = data[name]
        if way == "N-go":
            res = go([(str(i), t) for i, (_, t, _, _) in enumerate(rows)])
        for i, (_, text, gold, cat) in enumerate(rows):
            if way == "N-go":
                spans = [(f["start"], f["end"]) for f in res[str(i)]["all"] if f["kind"] == "phone"]
            elif way == "N-py":
                spans = [(a, b) for a, b, k in find(text) if k == "phone"]
            else:
                spans = [(x.start, x.end) for x in analyze(engines[way], text)]
            for e in gold:
                if e["label"] == "phone" and name in ("structured-measure", "conversations"):
                    total[name] += 1
                    hit[name] += any(a <= e["start"] and b >= e["end"] for a, b in spans)
            for a, b in spans:
                if any(a < e["end"] and e["start"] < b for e in gold):
                    continue
                v = text[a:b].strip()
                form["date" if DATE.fullmatch(v) else "time" if TIME.fullmatch(v) else
                     "6 or 8 digits alone" if STAMP.fullmatch(v) else "other"] += 1
                if name == "structured-negative":
                    category[cat] += 1
    print(f"  {way!s:5} {LENIENCY.get(way, ''):17} all {sum(form.values()):4}  {dict(form)}\n"
          f"        by category: {dict(category.most_common())}\n        phones found: "
          + ", ".join(f"{n} {100 * hit[n] / total[n]:.2f}% ({total[n] - hit[n]} of {total[n]} missed)" for n in total))
