"""Checks built texts and prints their counts: python3 check.py FOLDER [other folder built with the same command]."""

import json
import re
import sys
from collections import Counter, defaultdict
from pathlib import Path

import phonenumbers
from stdnum import iban, imei, luhn
from stdnum.de import idnr, stnr
from stdnum.de import vat as de_vat
from stdnum.es import ccc, cif, dni, nie
from stdnum.fr import nif, nir, siren, siret, tva
from stdnum.gb import nhs, utr
from stdnum.gb import vat as gb_vat
from stdnum.it import codicefiscale, iva
from stdnum.us import ein, itin, ssn

from build import ABSENT, HALVES, KINDS, PAIRS, read_texts
from values import compact

STDNUM = {
    "cf": codicefiscale,
    "utr": utr,
    "nhs": nhs,
    "ssn": ssn,
    "itin": itin,
    "ein": ein,
    "spi": nif,
    "siren": siren,
    "siret": siret,
    "nir": nir,
    "idnr": idnr,
    "stnr": stnr,
    "nif": dni,
    "dni": dni,
    "nie": nie,
    "cif": cif,
    "ccc": ccc,
    "iban": iban,
    "iban_foreign": iban,
    "card": luhn,
    "imei": imei,
}
VAT = {
    "IT": iva.is_valid,
    "GB": gb_vat.is_valid,
    "FR": tva.is_valid,
    "DE": de_vat.is_valid,
    "ES": lambda s: cif.is_valid(re.sub("^ES", "", s)) or dni.is_valid(re.sub("^ES", "", s)),
}
problems = []


def valid(country, e):
    """What python-stdnum (phonenumbers for a phone) says of a value; None where neither knows the code."""
    text = re.sub(r"[\s\-./]", "", e["value"]).upper()
    if e["label"] == "phone":
        try:
            return phonenumbers.is_valid_number(phonenumbers.parse(e["value"], country))
        except phonenumbers.NumberParseException:
            return False
    if e["label"] == "vat":
        return VAT[country](text)
    return STDNUM[e["code"]].is_valid(text) if e["code"] in STDNUM else None


def table(head, rows):
    print("| " + " | ".join(head) + " |\n|" + "---|" * len(head))
    for row in rows:
        print("| " + " | ".join(map(str, row)) + " |")
    print()


def main(folder, twin=None):
    files = {
        (p, h): [json.loads(x) for x in open(folder / f"{p}-{h}.jsonl", encoding="utf-8")]
        for p in PAIRS
        for h in HALVES
    }
    counts, codes, words = {}, defaultdict(Counter), {}
    for name, rows in files.items():
        c = counts[name] = Counter()
        pair = name[0]
        if len({r["id"] for r in rows}) != len(rows) or len({r["text"] for r in rows}) != len(rows):
            problems.append(f"{name}: repeated text or id")
        for r in rows:
            text, end = r["text"], 0
            spans = sorted(r["entities"] + r["harmless"], key=lambda e: e["start"])
            for e in spans:
                if not e["start"] >= end or not e["end"] > e["start"] or e["end"] > len(text):
                    problems.append(f"{r['id']}: overlap or empty span {e}")
                end = e["end"]
            if re.search(r"\{\w+(:\w+)?\}", text):
                problems.append(f"{r['id']}: slot left")
            for e in r["entities"]:
                value = text[e["start"] : e["end"]]
                if value != e["value"] or value != value.strip():
                    problems.append(f"{r['id']}: value {e['value']!r} is not at its place")
                around = text[max(e["start"] - 1, 0) : e["start"]], text[e["end"] : e["end"] + 1]
                if around[0].isalnum() and value[0].isalnum() or around[1].isalnum() and value[-1].isalnum():
                    problems.append(f"{r['id']}: {value!r} is glued to a word")
                if e["label"] not in KINDS:
                    problems.append(f"{r['id']}: kind {e['label']}")
                for p in e.get("parts", []):
                    if not e["start"] <= p["start"] < p["end"] <= e["end"]:
                        problems.append(f"{r['id']}: part outside its value")
                c["style " + r["style"]] += 0
                if e.get("optional"):
                    c["optional"] += 1
                    continue
                wrong = "mistyped" in e["tags"]
                c[e["label"], r["form"]] += 1
                c[e["label"], "long"] += "long" in r.get("tags", [])
                c[e["label"], "mistyped" if wrong else "right"] += 1
                if e["code"] == "timestamp":
                    c["date", "timestamp"] += 1
                if "side-by-side" in e["tags"]:
                    c[e["label"], "side-by-side"] += 1
                c[e["label"], "style " + r["style"]] += 1
                ok = valid(r["country"], e)
                codes[pair, e["label"], e["code"]][("mistyped " if wrong else "") + str(ok)] += 1
                codes[pair, e["label"], e["code"]]["bare"] += "bare" in e["tags"]
            c["form " + r["form"]] += 1
            c["style " + r["style"]] += 1
            c["long"] += "long" in r.get("tags", [])
            c["over 2000"] += len(text) > 2000
            c["negative"] += not r["entities"]
            known = {i for e in r["entities"] for i in range(e["start"], e["end"])}
            c["harmless words"] += sum(not known & set(range(*m.span())) for m in re.finditer(r"\w+", text))
            c["harmless planted"] += len(r["harmless"])
        for kind in KINDS:
            if (pair, kind) not in ABSENT and c[kind, "right"] - (
                c["date", "timestamp"] if kind == "date" else 0
            ) < 150:
                problems.append(f"{name}: only {c[kind, 'right']} right values of {kind}")
        words[name] = {
            (e["label"], p["part"], text_of(r, p).lower())
            for r in rows
            for e in r["entities"]
            for p in e.get("parts", [])
            if p["part"] in ("given", "family", "street")
        }

    print("## Texts\n")
    keys = (
        "form conversation",
        "form structured",
        "form mixed",
        "long",
        "over 2000",
        "negative",
        "style as-written",
        "style lower",
        "style upper",
        "style no-accents",
        "harmless words",
        "harmless planted",
        "optional",
    )
    table(
        ["set", "texts", *(k.replace("form ", "").replace("style ", "") for k in keys), "MB"],
        [
            [
                "-".join(n),
                len(rows),
                *(counts[n][k] for k in keys),
                f"{(folder / ('-'.join(n) + '.jsonl')).stat().st_size / 1e6:.2f}",
            ]
            for n, rows in files.items()
        ],
    )
    print("## Values of each kind: right / mistyped\n")
    table(
        ["kind", *("-".join(n) for n in files)],
        [
            [k] + [f"{c[k, 'right']} / {c[k, 'mistyped']}" if c[k, "right"] else "-" for c in counts.values()]
            for k in KINDS
        ],
    )
    print("## Values of each kind by form: conversation / structured / mixed\n")
    table(
        ["kind", *("-".join(n) for n in files)],
        [
            [k] + [" / ".join(str(c[k, f]) for f in ("conversation", "structured", "mixed")) for c in counts.values()]
            for k in KINDS
        ],
    )
    print(
        "## Values of each kind by style (all sets): as-written / lower / upper / no-accents; side by side; in long texts\n"
    )
    total = sum(counts.values(), Counter())
    table(
        ["kind", "styles", "side by side", "in long texts"],
        [
            [
                k,
                " / ".join(str(total[k, "style " + s]) for s in ("as-written", "lower", "upper", "no-accents")),
                total[k, "side-by-side"],
                total[k, "long"],
            ]
            for k in KINDS
        ],
    )
    print("## Codes: values, share that the public check accepts, mistyped ones it still accepts\n")
    rows = []
    for (pair, kind, code), c in sorted(codes.items()):
        n, bad = c["True"] + c["False"] + c["None"], sum(v for k, v in c.items() if k.startswith("mistyped"))
        rows.append(
            [
                pair,
                kind,
                code,
                n + bad,
                c["bare"],
                "no check" if c["None"] else f"{100 * c['True'] / max(n, 1):.1f}%",
                bad,
                c["mistyped True"],
            ]
        )
        if c["False"] or c["mistyped True"] and kind != "phone":
            problems.append(f"{pair} {code}: {c['False']} right values refused, {c['mistyped True']} mistyped accepted")
    table(["pair", "kind", "code", "values", "bare", "accepted", "mistyped", "of these accepted"], rows)
    print("## Draws thrown away\n")
    table(
        ["pair", "code", "kept", "dropped", "dropped %"],
        [[d["pair"], d["code"], d["kept"], d["dropped"], f"{100 * d['dropped'] / (
        d['kept'] + d['dropped']):.1f}"] for d in json.loads((folder / "drawn.json").read_text()) if d["dropped"]],
    )

    print("## Halves\n")
    rows = []
    for pair in PAIRS:
        one, two = (words[pair, h] for h in HALVES)
        a, b = (
            {
                (k, x)
                for k, v in read_texts(pair[:2], h).items()
                if isinstance(v, list) and k not in ("orgs", "public")
                for x in v
            }
            for h in HALVES
        )
        same = [x for k, x in a & b if len(re.sub(r"\{.*?\}|\W", "", x)) > 0]
        rows.append(
            [
                pair,
                *(sum(k == p for _, k, _ in one & two) for p in ("given", "family", "street")),
                len(one),
                len(two),
                same or 0,
            ]
        )
        texts = [{r["text"].lower() for r in files[pair, h] if len(r["text"]) > 15} for h in HALVES]
        if texts[0] & texts[1]:
            problems.append(f"{pair}: texts in both halves {list(texts[0] & texts[1])[:5]}")
    table(
        [
            "pair",
            "given names in both",
            "surnames in both",
            "streets in both",
            "words choose",
            "words measure",
            "templates in both",
        ],
        rows,
    )
    if twin:
        for path in sorted(folder.glob("*.json*")):
            if path.read_bytes() != (twin / path.name).read_bytes():
                problems.append(f"{path.name} differs between two runs")
        print("Compared with a second run, byte by byte.\n")
    print("## Problems\n")
    print("\n".join(problems) or "none")
    return bool(problems)


def text_of(row, part):
    return row["text"][part["start"] : part["end"]]


if __name__ == "__main__":
    sys.exit(main(*map(Path, sys.argv[1:3])))
