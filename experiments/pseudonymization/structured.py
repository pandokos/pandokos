"""Texts with JSON inside. Is it better to give the recognizer the whole text or only the values?

    python3 structured.py write out.jsonl                      400 invented documents, one line for each piece to analyse
    python3 structured.py score out.jsonl predictions.jsonl lists.json

A piece is analysed in three ways: `whole` (the text as it is), `value` (each string value alone) and `keyed`
(each value after its key, "full_name: Mario Rossi"; what is found in the key is ignored). Standard library only.
"""
import json
import random
import re
import sys
from collections import defaultdict

import words as w

R = random.Random(16)
FIRST = [n for k in ("common", "word", "foreign") for n in w.FIRST["test"][k]]
NOTE = ["{G} ha telefonato, richiamare dopo le 15", "allergia al lattice", "la mamma {P} chiede un certificato", "ha disdetto due volte", "parlare solo con {G}",
        "porta gli esami del sangue", "accompagnato da {P}", "paga con bonifico", "preferisce il mattino", "test di Coombs da ripetere"]
KIND = ["visita di controllo", "Prima visita", "consulenza", "vaccino esavalente", "Bilancio di salute"]


def street():
    s = R.choice(w.STREET["test"] if isinstance(w.STREET, dict) else w.STREET)
    return f"{s} {R.randint(1, 180)}"


class Document:
    def __init__(self):
        self.people = [(R.choice(FIRST), R.choice(w.LAST["test"])) for _ in range(4)]

    def name(self):
        return " ".join(R.choice(self.people))

    def note(self):
        return R.choice(NOTE).replace("{P}", self.name()).replace("{G}", R.choice(self.people)[0])

    def card(self):
        return {"id": f"c{R.randrange(16**8):08x}", "full_name": self.name(), "phone": f"+39 333 {R.randint(1000000, 9999999)}", "status": "active",
                "created_at": "2026-11-03T09:15:00+01:00", "address": street(), "notes": self.note()}

    def slots(self):
        return {"type": R.choice(KIND), "slots": [{"start": f"2026-12-{d:02} 09:{m}", "available": R.random() < .5, "resource": "studio_1"} for d, m in ((3, "00"), (4, "30"), (9, "15"))]}

    def agenda(self):
        return {"appointments": [{"appointment_id": R.randrange(9999), "customer": self.name(), "type": R.choice(KIND), "duration_minutes": 30, "note": self.note()} for _ in range(3)],
                "next_cursor": None, "timezone": "Europe/Rome"}

    def split(self):
        a, b = R.choice(self.people)
        return {"contact": {"first_name": a, "last_name": b, "city": "Bari", "channel": "whatsapp"}, "error": None, "retry": False}

    def children(self):
        return {"parent": self.name(), "children": {n: {"age": R.randint(1, 14), "notes": self.note()} for n in dict.fromkeys(f for f, _ in self.people[1:])}}

    def thread(self):
        return [{"role": "customer", "text": f"Buongiorno, sono {self.name()}"}, {"role": "assistant", "text": "Come posso aiutarla?"}, {"role": "customer", "text": self.note()}]

    def text(self):
        what = R.choice(["card", "slots", "agenda", "split", "children", "thread"])
        data = getattr(self, what)()
        body = json.dumps(data, ensure_ascii=False, indent=R.choice([None, None, 2]))
        around = R.choice(["{J}", "{J}", "Risultato del tool:\n{J}", "Ecco i dati del cliente:\n```json\n{J}\n```\nRispondi in modo cortese."])
        return what, around.replace("{J}", body)


STRING = re.compile(r'"((?:[^"\\]|\\.)*)"(\s*:)?')


def strings(text):
    """Position of every string: (start, end, is a key, key it belongs to)."""
    out, key = [], ""
    for m in STRING.finditer(text):
        if m[2]:
            key = m[1]
        out.append((m.start(1), m.end(1), bool(m[2]), key))
    return out


def write(path):
    with open(path, "w", encoding="utf-8") as f:
        for i in range(400):
            d = Document()
            what, text = d.text()
            values = [s for s in strings(text) if not s[2]]
            truth = []
            for a, b, key, _ in strings(text):
                for first, last in d.people:
                    truth += [(a + m.start(), a + m.end(), "name in a key" if key else "name") for m in re.finditer(rf"\b{re.escape(first)}(?: {re.escape(last)})?\b", text[a:b])]
                    if text[a:b] == last:
                        truth.append((a, b, "name"))
            truth += [(m.start(1), m.end(1), "address") for m in re.finditer(r'"address": "([^"]+)"', text)]
            truth = [t for t in set(truth) if not any(o != t and o[0] <= t[0] and t[1] <= o[1] for o in truth)]
            f.write(json.dumps({"id": f"{i}/whole", "text": text, "what": what, "truth": sorted(truth)}, ensure_ascii=False) + "\n")
            for n, (a, b, _, key) in enumerate(values):
                f.write(json.dumps({"id": f"{i}/value/{n}", "text": text[a:b], "at": a, "skip": 0}, ensure_ascii=False) + "\n")
                f.write(json.dumps({"id": f"{i}/keyed/{n}", "text": f"{key}: {text[a:b]}", "at": a, "skip": len(key) + 2}, ensure_ascii=False) + "\n")


def score(path, predictions, lists):
    import rules
    known = rules.Lists(json.load(open(lists, encoding="utf-8")))
    rows = {r["id"]: r for r in map(json.loads, open(path, encoding="utf-8"))}
    spans = {p["id"]: p["spans"] for p in map(json.loads, open(predictions, encoding="utf-8"))}
    covered = defaultdict(set)
    for i, r in rows.items():
        doc, how = i.split("/")[:2]
        for start, end, _ in rules.find(r["text"], spans[i], known):
            if how == "whole":
                covered[doc, how].update(range(start, end))
            elif end > r["skip"]:
                covered[doc, how].update(range(r["at"] + max(start, r["skip"]) - r["skip"], r["at"] + end - r["skip"]))
    print(f"{'':8}{'names':>14}{'names in keys':>16}{'addresses':>14}{'broken keys':>14}{'harmless words':>16}{'dates, numbers':>16}")
    for how in ("whole", "value", "keyed"):
        hit, keys, harmless, digits = defaultdict(lambda: [0, 0]), [], 0, 0
        for i in range(400):
            r = rows[f"{i}/whole"]
            c, truth = covered[str(i), how], r["truth"]
            for a, b, kind in truth:
                hit[kind][0] += all(x in c for x in range(a, b) if r["text"][x].isalnum())
                hit[kind][1] += 1
            personal = {x for a, b, _ in truth for x in range(a, b)}
            for a, b, key, _ in strings(r["text"]):
                wrong = [m for m in re.finditer(r"\w+", r["text"][a:b]) if a + m.start() in c and a + m.start() not in personal]
                keys += [r["text"][a:b]] if key and wrong else []
                numbers = sum(any(x.isdigit() for x in m[0]) for m in wrong)
                digits += 0 if key else numbers
                harmless += 0 if key else len(wrong) - numbers
        cell = lambda k: f"{hit[k][0]}/{hit[k][1]}"
        print(f"{how:8}{cell('name'):>14}{cell('name in a key'):>16}{cell('address'):>14}{len(keys):>14}{harmless:>16}{digits:>16}", *set(keys))


if __name__ == "__main__":
    write(sys.argv[2]) if sys.argv[1] == "write" else score(*sys.argv[2:5])
