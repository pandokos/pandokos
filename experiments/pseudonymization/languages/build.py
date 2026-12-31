"""Builds the invented corpus in five languages: python3 build.py [output directory].

Standard library only. One seed for each language and half, so changing one language leaves the others as they are.
"""
import json
import random
import re
import sys
from importlib import import_module
from pathlib import Path

LANGS = ("it", "en", "fr", "de", "es")
HALVES = ("choose", "measure")
MATERIAL = {lang: import_module(f"material_{lang}").M for lang in LANGS}
FIRST_KINDS = ("common", "word", "foreign", "short")
SURNAME_KINDS = ("common", "word", "foreign", "particle")
PERSONS, ADDRESSES = 420, 330


def items(text):
    return text.split("|")


def slip(r, value):
    """One pair of letters swapped, as when typing fast. The length does not change."""
    spots = [i for i in range(1, len(value) - 2) if value[i:i + 2].isalpha() and value[i].lower() != value[i + 1].lower()]
    if not spots:
        return value
    i = r.choice(spots)
    return value[:i] + value[i + 1] + value[i] + value[i + 2:]


def person(r, half, slot):
    """Returns (value, tags, parts) for {G} first name, {S} surname or {P} both."""
    famous = set(items(half["famous"]))
    while True:
        first_kind = r.choices(FIRST_KINDS, [45, 20, 17, 18])[0]
        last_kind = r.choices(SURNAME_KINDS, [55, 17, 16, 12])[0]
        name = r.choice(items(half[first_kind]))
        surname = r.choice(items(half["s_" + last_kind]))
        if slot != "P" or f"{name} {surname}" not in famous:
            break
    given, family = (name, "given"), (surname, "family")
    if slot == "G":
        words, tags = [given], [first_kind, "given-only"]
    elif slot == "S":
        words, tags = [family], ["surname-" + last_kind, "surname-only"]
    else:
        reverse = r.random() < .3
        words = [family, given] if reverse else [given, family]
        tags = [first_kind, "surname-" + last_kind, "surname-first" if reverse else "full"]
    value, parts = "", []
    for word, role in words:
        value += " " if value else ""
        parts.append({"start": len(value), "end": len(value) + len(word), "part": role})
        value += word
    if r.random() < .04:
        swapped = slip(r, value)
        if swapped != value:
            value, tags = swapped, tags + ["typo"]
    return value, tags, parts


def address(r, half):
    """Returns (value, tags, parts) following one of the national writing orders."""
    region = r.choice(half["regions"])
    street = r.choice(items(region["streets"]))
    tags = []
    if r.random() < .25:
        for pair in items(region["abbrev"]):
            long, short = pair.split("=")
            # Whole word, except the German suffix, which is glued to the name.
            pattern = long if long.lower() == "straße" else rf"\b{long}\b"
            changed = re.sub(pattern, short, street, count=1)
            if changed != street:
                street, tags = changed, ["abbrev"]
                break
    city, code = r.choice(items(region["cities"])).split(":")
    code = "".join(r.choice("0123456789") if c == "#" else r.choice("ABDEFGHJLNPQRSTUWXYZ") if c == "?" else c for c in code)
    number = re.sub(r"\{n\}", lambda _: str(r.randint(1, 180)), r.choice(items(region["numbers"])))
    values = {"s": (street, "street"), "n": (number, "number"), "z": (code, "postcode"), "c": (city, "city")}
    layout = r.choice(items(region["layouts"]))
    value, parts = "", []
    for piece in re.split(r"(\{[snzc]\})", layout):
        if re.fullmatch(r"\{[snzc]\}", piece):
            word, part = values[piece[1]]
            parts.append({"start": len(value), "end": len(value) + len(word), "part": part})
            value += word
        else:
            value += piece
    found = {p["part"] for p in parts}
    tags += [f"no-{part}" for part in ("number", "city", "postcode") if part not in found]
    return value, tags, parts


def fill(r, half, template):
    text, entities = "", []
    for piece in re.split(r"(\{[GSPA]\})", template):
        if not re.fullmatch(r"\{[GSPA]\}", piece):
            text += piece
            continue
        value, tags, parts = address(r, half) if piece == "{A}" else person(r, half, piece[1])
        at = len(text)
        for p in parts:
            p["start"] += at
            p["end"] += at
        label = "address" if piece == "{A}" else "person"
        entities.append({"start": at, "end": at + len(value), "label": label, "tags": tags, "parts": parts})
        text += value
    return text, entities


def styled(r, text):
    style = r.choices(["as-written", "lower", "upper"], [55, 41, 4])[0]
    changed = {"as-written": text, "lower": text.lower(), "upper": text.upper()}[style]
    return (changed, style) if len(changed) == len(text) else (text, "as-written")


def build(lang, name):
    """The rows of one language and half, and the templates that were used."""
    r = random.Random(f"languages-{lang}-{name}")
    half = MATERIAL[lang][name]
    rows, seen, used = [], set(), set()

    def add(text, style, entities, tags=None):
        if text in seen:
            return False
        seen.add(text)
        row = {"lang": lang, "text": text, "style": style, "entities": entities}
        if tags:
            row["tags"] = tags
        rows.append(row)
        return True

    for kind, count in (("person", PERSONS), ("address", ADDRESSES)):
        templates = half[kind]
        done = tries = 0
        while done < count:
            template = templates[done % len(templates)]
            text, entities = fill(r, half, template)
            text, style = styled(r, text)
            tries += 1
            assert tries < 20 * count, f"cannot fill {template}"
            if add(text, style, entities):
                used.add(template)
                done += 1
    for tag in ("trap", "plain", "city"):
        for sentence in half[tag]:
            add(sentence, "as-written", [], [tag])
            add(sentence.lower(), "lower", [], [tag])
            used.add(sentence)
    r.shuffle(rows)
    return [{"id": f"{lang}-{name}-{i:04}", **row} for i, row in enumerate(rows)], used


if __name__ == "__main__":
    target = Path(sys.argv[1] if len(sys.argv) > 1 else Path(__file__).parent / "corpus")
    target.mkdir(exist_ok=True)
    for lang in LANGS:
        for name in HALVES:
            rows, _ = build(lang, name)
            with open(target / f"{lang}-{name}.jsonl", "w", encoding="utf-8", newline="\n") as f:
                f.writelines(json.dumps(row, ensure_ascii=False) + "\n" for row in rows)
            labels = [e["label"] for row in rows for e in row["entities"]]
            print(f"{lang}-{name}: {len(rows)} lines, {labels.count('person')} person, {labels.count('address')} address, "
                  f"{sum(not row['entities'] for row in rows)} negative")
