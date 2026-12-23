"""Builds the invented corpus: python3 generate.py [output directory]. Standard library only, fixed seed."""
import json
import random
import re
import sys
import unicodedata
from pathlib import Path

import holdout as h
import words as w

R = random.Random(16)
for pool in ("FIRST", "LAST", "STREET", "CITY", "NUMBER", "PERSON", "ADDRESS", "STRUCTURED", "NEGATIVE"):
    getattr(w, pool)["holdout"] = getattr(h, pool)


def first(split):
    kind = R.choices(["common", "word", "foreign", "short"], [45, 20, 17, 18])[0]
    return R.choice(w.FIRST[split][kind]), kind


def ascii_letters(text):
    return re.sub("[^A-Z]", "", unicodedata.normalize("NFD", text.upper()))


def tax_code(name, surname):
    """Right shape and check character, but town A000 does not exist: it can belong to nobody."""
    def three(text, is_name):
        s = ascii_letters(text)
        c = [x for x in s if x not in "AEIOU"]
        if is_name and len(c) > 3:
            c = [c[0], c[2], c[3]]
        return "".join(c + [x for x in s if x in "AEIOU"] + list("XXX"))[:3]
    code = f"{three(surname, False)}{three(name, True)}{R.randint(0, 99):02}{R.choice('ABCDEHLMPRST')}{R.choice([0, 40]) + R.randint(1, 28):02}A000"
    odd = dict(zip("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ", [1, 0, 5, 7, 9, 13, 15, 17, 19, 21, 1, 0, 5, 7, 9, 13, 15, 17, 19, 21, 2, 4, 18, 20, 11, 3, 6, 8, 12, 14, 16, 10, 22, 25, 24, 23]))
    total = sum(odd[c] if i % 2 == 0 else (int(c) if c.isdigit() else ord(c) - 65) for i, c in enumerate(code))
    return code + chr(65 + total % 26)


def iban():
    """Valid check digits, on bank 99999, which does not exist."""
    bban = f"{R.choice('ABCDEFGHIJKLMNOPQRSTUVWXYZ')}99999{R.randint(0, 99999):05}{R.randint(0, 10**12 - 1):012}"
    digits = "".join(str(int(c, 36)) for c in bban + "IT00")
    code = f"IT{98 - int(digits) % 97:02}{bban}"
    return code if R.random() < .6 else " ".join(code[i:i + 4] for i in range(0, 27, 4))


def phone():
    """Mobile prefixes 395 and 398, not in use as far as we know."""
    p, n = R.choice(["395", "398"]), f"{R.randint(0, 9999999):07}"
    return R.choice(["{p}{n}", "+39{p}{n}", "+39 {p} {a} {b}", "{p} {a} {b}", "{p}/{n}", "{p}-{n}", "0039{p}{n}", "{p}.{a}.{b}"]).format(p=p, n=n, a=n[:3], b=n[3:])


def slip(value):
    """One pair of letters swapped, as when typing fast."""
    spots = [i for i in range(1, len(value) - 2) if value[i:i + 2].isalpha() and value[i] != value[i + 1]]
    if not spots:
        return value
    i = R.choice(spots)
    return value[:i] + value[i + 1] + value[i] + value[i + 2:]


def fill(split, slot):
    name, kind = first(split)
    surname = R.choice(w.LAST[split])
    if slot == "G":
        value, label, tags = name, "person", [kind, "first"]
    elif slot == "S":
        value, label, tags = surname, "person", ["surname"]
    elif slot == "P":
        reverse = R.random() < .3
        value, label = (f"{surname} {name}" if reverse else f"{name} {surname}"), "person"
        tags = [kind, "surname-first" if reverse else "full"]
        if R.random() < .12:
            value = value.replace(surname, surname.lower())
            tags.append("surname-lower")
    elif slot == "A":
        value = R.choice(w.STREET[split])
        tags = []
        if R.random() < .88:
            value += R.choice([" ", " ", ", "]) + R.choice(w.NUMBER[split]).format(n=R.randint(1, 180))
        else:
            tags.append("no-number")
        city = R.choice(w.CITY[split])
        value, label = value + (R.choice([", ", " ", " - "]) + city if city else ""), "address"
    elif slot == "E":
        user = ascii_letters(name).lower() + R.choice([".", "_", ""]) + ascii_letters(surname).lower() + R.choice(["", "", str(R.randint(1, 99))])
        value, label, tags = f"{user}@{R.choice(['example.com', 'example.org', 'posta.example', 'mail.example.net'])}", "email", []
    elif slot == "T":
        value, label, tags = phone(), "phone", []
    elif slot == "C":
        value, label, tags = tax_code(name, surname), "tax_code", []
    else:
        value, label, tags = iban(), "iban", []
    if label == "person" and R.random() < .04:
        value, tags = slip(value), tags + ["typo"]
    return value, label, tags


def build(split, template, number):
    text, entities = "", []
    for piece in re.split(r"(\{[A-Z]\})", template):
        if re.fullmatch(r"\{[A-Z]\}", piece):
            value, label, tags = fill(split, piece[1])
            entities.append({"start": len(text), "end": len(text) + len(value), "label": label, "tags": tags})
            text += value
        else:
            text += piece
    style = R.choices(["as-written", "lower", "upper"], [55, 41, 4])[0]
    changed = {"as-written": text, "lower": text.lower(), "upper": text.upper()}[style]
    if len(changed) == len(text) and not template.startswith("{\""):
        text = changed
    else:
        style = "as-written"
    return {"id": f"{split}-{number:04}", "text": text, "style": style, "entities": entities}


def messages(split):
    rows = []
    for templates, count in ((w.PERSON, 760), (w.ADDRESS, 1000), (w.STRUCTURED, 1000), (w.NEGATIVE, 300)):
        pool = templates[split]
        for i in range(count):
            rows.append(build(split, pool[i % len(pool)], len(rows)))
    seen, unique = set(), []
    for row in rows:
        if row["text"] not in seen:
            seen.add(row["text"])
            unique.append(row)
    R.shuffle(unique)
    return unique


NICKNAMES = {"Alessandro": "Ale", "Giuseppe": "Peppe", "Lorenzo": "Lollo", "Matteo": "Teo", "Elisabetta": "Betta", "Francesca": "Franci"}


def dialogues():
    """Each mention carries the true person. `case` says what makes it hard."""
    out = []
    names = w.FIRST["tuning"]["common"] + w.FIRST["test"]["common"]
    surnames = w.LAST["tuning"] + w.LAST["test"]
    cases = {
        "one-person": lambda a, b, s, t: [(1, a), (1, f"{a} {s}"), (1, a)],
        "surname-first": lambda a, b, s, t: [(1, f"{s} {a}"), (1, a), (1, f"{a} {s}")],
        "siblings": lambda a, b, s, t: [(1, f"{a} {s}"), (2, f"{b} {s}"), (1, a), (2, b)],
        "siblings-surname-first": lambda a, b, s, t: [(1, f"{s} {a}"), (2, f"{s} {b}"), (1, a), (2, b)],
        "surname-after-siblings": lambda a, b, s, t: [(1, f"{a} {s}"), (2, f"{b} {s}"), (3, s)],
        "same-first-name": lambda a, b, s, t: [(1, f"{a} {s}"), (2, f"{a} {t}"), (1, f"{s} {a}"), (2, f"{a} {t}")],
        "first-name-then-namesake": lambda a, b, s, t: [(1, a), (1, f"{a} {s}"), (2, f"{a} {t}")],
        "bare-first-name-is-another": lambda a, b, s, t: [(1, a), (2, f"{a} {s}")],
        "parent-and-child": lambda a, b, s, t: [(1, f"{a} {s}"), (2, f"{b} {t}"), (2, b), (2, f"{t} {b}"), (1, a)],
        "two-first-names": lambda a, b, s, t: [(1, f"{a} {b} {s}"), (1, f"{a} {s}"), (1, a)],
        "nickname": lambda a, b, s, t: [(1, f"{a} {s}"), (1, NICKNAMES[a])],
        "typo": lambda a, b, s, t: [(1, f"{a} {s}"), (1, f"{slip(a)} {s}")],
    }
    for case, make in cases.items():
        for i in range(40):
            a, b = R.sample(names, 2)
            if case == "nickname":
                a = R.choice(list(NICKNAMES))
            s, t = R.sample(surnames, 2)
            mentions = [{"person": p, "text": v.lower() if R.random() < .3 else v} for p, v in make(a, b, s, t)]
            out.append({"id": f"{case}-{i:02}", "case": case, "mentions": mentions})
    return out


if __name__ == "__main__":
    target = Path(sys.argv[1] if len(sys.argv) > 1 else Path(__file__).parent / "corpus")
    target.mkdir(exist_ok=True)
    for name, rows in (("tuning", messages("tuning")), ("test", messages("test")), ("dialogues", dialogues()), ("holdout", messages("holdout"))):
        with open(target / f"{name}.jsonl", "w", encoding="utf-8", newline="\n") as f:
            f.writelines(json.dumps(r, ensure_ascii=False) + "\n" for r in rows)
        count = {}
        for r in rows:
            for e in r.get("entities", []):
                assert r["text"][e["start"]:e["end"]].strip()
                count[e["label"]] = count.get(e["label"], 0) + 1
        print(name, len(rows), count)
