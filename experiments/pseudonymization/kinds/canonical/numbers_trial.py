"""Trial 1: do the canonical forms of numbers join the writings of one value and keep two values apart?

    python3 numbers_trial.py [OUT]      # default /tmp/pandokos-kinds; writes canonical.md and canonical.json there
"""
import json
import sys
import timeit
from collections import Counter, defaultdict
from itertools import combinations
from pathlib import Path

import phonenumbers
import regex

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE.parent), str(HERE.parent / "m2")]
from codes import CODES  # noqa: E402
from forms import LIBRARIES, as_library, phone, stripped_first, strip  # noqa: E402
from values import Source, groups  # noqa: E402

N = 300
COUNTRIES = {"IT": "it-IT", "FR": "fr-FR", "DE": "de-DE", "ES": "es-ES", "GB": "en-GB", "US": "en-US"}
# (country, name in the generator: kind, code) -> name here
NAMES = {
    ("IT", "cf"): "it_cf", ("IT", "vat"): "it_vat", ("FR", "spi"): "fr_nif", ("FR", "siren"): "fr_siren",
    ("FR", "siret"): "fr_siret", ("FR", "vat"): "fr_tva", ("FR", "nir"): "fr_nir", ("DE", "idnr"): "de_idnr",
    ("DE", "stnr"): "de_stnr", ("DE", "vat"): "de_ustid", ("ES", "dni"): "es_dni", ("ES", "nie"): "es_nie",
    ("ES", "cif"): "es_cif", ("ES", "vat"): "es_iva", ("ES", "ccc"): "es_ccc", ("GB", "nino"): "gb_nino",
    ("GB", "utr"): "gb_utr", ("GB", "vat"): "gb_vat", ("GB", "nhs"): "gb_nhs", ("GB", "licence"): "gb_licence",
    ("GB", "account_number"): "gb_account", ("GB", "sort_account"): "gb_sort_account", ("US", "ssn"): "us_ssn",
    ("US", "itin"): "us_itin", ("US", "ein"): "us_ein", ("US", "medicare"): "us_mbi",
    ("US", "account_number"): "us_account",
}
VAT = {"it_vat": "IT", "fr_tva": "FR", "de_ustid": "DE", "es_iva": "ES", "gb_vat": "GB"}
USUAL = {  # the grouping that people usually write
    "iban": [4], "card": [4], "it_cf": [3, 3, 5, 5], "it_vat": [3, 3, 3, 2], "fr_nif": [2, 2, 3, 3, 3],
    "fr_siren": [3], "fr_siret": [3, 3, 3, 5], "fr_tva": [2, 3], "fr_nir": [1, 2, 2, 2, 3, 3, 2],
    "de_idnr": [2, 3, 3, 3], "de_stnr": [3, 3, 5], "de_ustid": [3], "es_dni": [2, 3, 3, 1], "es_nie": [1, 7, 1],
    "es_cif": [1, 7, 1], "es_iva": [1, 7, 1], "es_ccc": [4, 4, 2, 10], "gb_nino": [2, 2, 2, 2, 1], "gb_utr": [5],
    "gb_vat": [3, 4, 2, 3], "gb_nhs": [3, 3, 4], "gb_licence": [5, 6, 3, 2], "gb_account": [4],
    "gb_sort_account": [2, 2, 2, 8], "us_ssn": [3, 2, 4], "us_itin": [3, 2, 4], "us_ein": [2, 7], "us_mbi": [4, 3, 4],
    "us_account": [4],
}
SEPARATORS = {"space": " ", "nbsp": "\u00a0", "nnbsp": "\u202f", "dot": ".", "dash": "-", "slash": "/"}
FAMILIES = ["compact", *SEPARATORS, "lower", "no-prefix", "prefix", "prefix-space", "prefix-dash", "prefix-dot",
            "generator"]
out = []


def say(*lines):
    out.extend(lines)


def table(head, rows):
    say("", "| " + " | ".join(head) + " |", "|" + "---|" * len(head))
    say(*("| " + " | ".join(str(c) for c in r) + " |" for r in rows), "")


def pct(a, b):
    return "-" if not b else "100" if a == b else "0" if not a else f"{min(max(100 * a / b, 0.1), 99.9):.1f}"


def draw(source, code):
    return source.until("x", code.draw, code.check) if code.check else code.draw()


def distinct(source, code, identity=strip, n=N):
    found, tries = {}, 0
    while len(found) < n and tries < n * 100:
        value, tries = draw(source, code), tries + 1
        found.setdefault(identity(value), value)
    return found


def writings(name, value, native):
    """(family, text) for the writings of one value. `value` is compact and upper case; a VAT number has its country."""
    prefix, body = (value[:2], value[2:]) if name in VAT else ("", value)
    if name == "de_stnr":
        usual = [("generator", t) for t in native]
    else:
        usual = [("generator", write(v)) for v, write in native]
    result = [("compact", body if name not in VAT else value), ("lower", value.lower())]
    sizes = [[2], [3], [4]] + [USUAL[name]]
    for family, sep in SEPARATORS.items():
        result += [(family, groups(s, sep)(body)) for s in sizes]
    result.append(("lower", groups(USUAL[name])(body).lower()))
    if prefix:
        for b in (body, groups(USUAL[name])(body)):
            result += [("no-prefix", b), ("prefix", prefix + b), ("prefix-space", f"{prefix} {b}"),
                       ("prefix-dash", f"{prefix}-{b}"), ("prefix-dot", f"{prefix}.{b}"),
                       ("lower", f"{prefix} {b}".lower())]
    return result + usual


def sources():
    for country, pair in COUNTRIES.items():
        source = Source(pair, "measure", {})
        source.f.seed_instance(f"canonical-{country}")
        yield country, source


def codes_of():
    """(country, name, source, the generator's code) for every code that is a number and not a phone."""
    for country, source in sources():
        for kind, table_ in source.codes.items():
            if kind not in ("tax_code", "vat", "identity_document", "bank_account"):
                continue
            for code, entry in table_.items():
                if (country, code) in NAMES:
                    yield country, NAMES[country, code], source, entry
                elif code == "iban":
                    yield country, "iban", source, entry
        if country == "US":
            yield country, "iban", source, source.codes["foreign_iban"]
        yield country, "card", source, source.codes["card"]["card"]


# ---------------------------------------------------------------- codes: same value, different values, mistyped, time
drawn, same_rows, apart_rows, wrong_rows, time_rows, examples = {}, [], [], [], [], defaultdict(dict)
for country, name, source, code in codes_of():
    values = distinct(source, code)
    drawn[country, name] = list(values)
    totals, good = Counter(), {"lib": Counter(), "pre": Counter()}
    forms = {"lib": defaultdict(set), "pre": defaultdict(set)}
    identities = {}
    for key, value in values.items():
        if name == "de_stnr":
            native = [value]
        else:
            native = [(value, w[2]) for w in code.write]
        # one number whatever the country letters
        identity = key[2:] if name in VAT and key.startswith(VAT[name]) else key
        full = VAT[name] + identity if name in VAT else key
        identities[identity] = full
        reference = {"lib": as_library(name, full), "pre": stripped_first(name, full)}
        for family, text in writings(name, full, native):
            totals[family] += 1
            for way, function in (("lib", as_library), ("pre", stripped_first)):
                got = function(name, text)
                forms[way][got].add(identity)
                if got == reference[way]:
                    good[way][family] += 1
                else:
                    examples[name].setdefault(f"{way}:{family}", [text, got, reference[way]])
    shown = len(identities)
    for way in ("lib", "pre"):
        same_rows.append([country, name, "library" if way == "lib" else "strip first", shown,
                          sum(totals.values()), pct(sum(good[way].values()), sum(totals.values()))]
                         + [pct(good[way][f], totals[f]) for f in FAMILIES])
    pairs = {w: len({p for v in forms[w].values() for p in combinations(sorted(v), 2)}) for w in forms}
    library = LIBRARIES.get(name)
    check = library.is_valid if library else (__import__("stdnum.luhn").luhn.is_valid if name == "card" else None)
    valid = pct(sum(check(v) for v in identities.values()), shown) if check else "no check"
    apart_rows.append([country, name, shown, valid, pairs["lib"], pairs["pre"]])

    # one wrong character, in the compact and in the usual writing
    n = accepted = formed = changed = 0
    for identity, full in identities.items():
        for text in (full, groups(USUAL[name])(full)):
            wrong, _ = source.typo(text, digits_only=name == "card")
            if strip(wrong) == strip(text):
                continue
            n += 1
            got = stripped_first(name, wrong)
            formed += bool(got)
            changed += got != stripped_first(name, text)
            accepted += bool(check and check(strip(wrong)))
    wrong_rows.append([country, name, n, pct(formed, n), pct(changed, n),
                       pct(n - accepted, n) if check else "no check", pct(accepted, n) if check else "-"])

    texts = [groups(USUAL[name])(v) for v in identities.values()]
    for way, function in (("library", as_library), ("strip first", stripped_first)):
        t = min(timeit.repeat(lambda: [function(name, x) for x in texts], number=20, repeat=5)) / 20 / len(texts)
        time_rows.append([country, name, way, f"{t * 1e6:.1f}"])
    if library:
        t = min(timeit.repeat(lambda: [library.is_valid(x) for x in texts], number=10, repeat=3)) / 10 / len(texts)
        time_rows.append([country, name, "is_valid (for comparison)", f"{t * 1e6:.1f}"])

say("# Trial 1: canonical forms of numbers", "",
    f"At least {N} distinct values of each code and country. Shares are percentages. `library` is `compact` of the",
    "module on the text as found (upper-cased); `strip first` takes every sign out before it. Codes with no module",
    "(card, account numbers, NINO, GB licence, MBI) are only stripped in both.", "", "## Same value, same form")
table(["country", "code", "way", "values", "writings", "all"] + FAMILIES, same_rows)
say("## Different values, different forms", "", "Pairs of distinct values that share a form, over all their writings.")
table(["country", "code", "values", "valid %", "pairs, library", "pairs, strip first"], apart_rows)

say("## The same string as two codes of one country", "",
    "Of the compact values of the first code, the share that the check of the second accepts (shape alone where no check).")
rows = []
KIND = {n: c.kind for n, c in CODES.items() if n != "de_stnr_named"} | {
    "iban": "bank_account", "card": "card", "gb_account": "bank_account", "gb_sort_account": "bank_account",
    "us_account": "bank_account"}


def accepts(name, value):
    if name in LIBRARIES:
        return LIBRARIES[name].is_valid(value)
    if name == "card":
        return 13 <= len(value) <= 19 and value.isdigit() and __import__("stdnum.luhn").luhn.is_valid(value)
    if name in CODES:
        return bool(regex.fullmatch(CODES[name].regex, value, regex.I))
    sizes = {"gb_account": (8,), "gb_sort_account": (14,), "us_account": range(8, 13)}[name]
    return value.isdigit() and len(value) in sizes


for country in COUNTRIES:
    here = {name: [stripped_first(name, v) for v in vs] for (c, name), vs in drawn.items() if c == country}
    for a in here:
        for b in here:
            if a == b:
                continue
            count = sum(accepts(b, v) for v in here[a])
            met = len(set(here[a]) & set(here[b]))
            if count:
                rows.append([country, a, b, pct(count, len(here[a])), met, KIND[a], KIND[b],
                             "yes" if KIND[a] != KIND[b] else "NO"])
table(["country", "values of", "accepted also as", "%", "drawn in both", "kind", "other kind", "kind separates"], rows)

say("## A VAT number without its country letters", "",
    "The rows of the m2 table that find the bare number (shape and check, text `x VALUE`).")
rows = []
for name, prefix in VAT.items():
    country = prefix
    for label, lead in (("with letters", ""), ("bare", None)):
        hits = Counter()
        for v in drawn[country, name]:
            text = v if lead == "" else v[2:] if v.startswith(prefix) else v
            if lead == "" and not v.startswith(prefix):
                text = prefix + v
            found = [c for c in CODES.values() if c.country == country
                     and any(c.valid(m.group()) for m in regex.finditer(c.regex, "x " + text, regex.I))]
            hits[" + ".join(sorted(f"{c.name} ({c.kind})" for c in found)) or "none"] += 1
        rows.append([name, label, "; ".join(f"{k}: {v}" for k, v in hits.most_common())])
table(["code", "writing", "found by"], rows)

say("## One wrong character", "",
    "Two writings of each value (compact, usual). `form` = `compact` still returns a string; `refused` = `is_valid` says no.")
table(["country", "code", "texts", "form %", "form differs from the right one %", "refused %", "accepted %"], wrong_rows)

# ---------------------------------------------------------------- phones
CC = {"IT": "39", "GB": "44", "FR": "33", "DE": "49", "ES": "34", "US": "1"}
TRUNK = {"GB", "FR", "DE"}
numbers = {}
for country, source in sources():
    code = source.codes["phone"]["phone"]
    found = {}
    while len(found) < N:
        d = draw(source, code)
        e164, valid = phone(d, country)
        if valid:
            found.setdefault(e164, (d, source.phone_parts(d), [source.write_phone(d) for _ in range(12)]))
    numbers[country] = found


def phone_writings(country, e164, d, parts, generated):
    """(family, text). National families first; `abroad-*` families carry the country code."""
    cc = CC[country]
    nsn = e164[1 + len(cc):]
    a, b = parts
    pairs = [b[i:i + 2] for i in range(0, len(b), 2)]
    result = []
    if country == "US":
        x, y = b[:3], b[3:]
        result += [("compact", d), ("spaces", f"{a} {x} {y}"), ("dots", f"{a}.{x}.{y}"), ("dashes", f"{a}-{x}-{y}"),
                   ("brackets", f"({a}) {x}-{y}"), ("brackets", f"({a}){x}-{y}"), ("leading-1", f"1 {a} {x} {y}"),
                   ("leading-1", f"1-{a}-{x}-{y}"), ("leading-1", f"1 ({a}) {x}-{y}"), ("leading-1", "1" + d)]
        spaced = [f"{a} {x} {y}", f"({a}) {x}-{y}", f"{a}-{x}-{y}", f"{a}.{x}.{y}"]
    else:
        result += [("compact", d), ("spaces", f"{a} {b}"), ("spaces", " ".join([a, *pairs])), ("dots", f"{a}.{b}"),
                   ("dashes", f"{a}-{b}"), ("slash", f"{a}/{b}"), ("brackets", f"({a}) {b}")]
        short = a[1:] if country in TRUNK else a
        spaced = [f"{short} {b}", " ".join([short, *pairs]), f"{short}-{b}", f"{short}.{b}"]
    result += [("abroad-plus-compact", "+" + cc + nsn)]
    result += [("abroad-plus", f"+{cc} {s}") for s in spaced]
    result += [("abroad-00", f"00{cc}{nsn}"), *[("abroad-00", f"00{cc} {s}") for s in spaced[:2]]]
    result += [("abroad-011", f"011 {cc} {spaced[0]}")] if country != "US" else []
    result += [("abroad-(+cc)", f"(+{cc}) {spaced[0]}")]
    result += [("abroad-bare-cc", f"{cc} {spaced[0]}")] if country != "US" else []
    if country in TRUNK:
        result += [("abroad-(0)", f"+{cc} (0){spaced[0]}"), ("abroad-(0)", f"+{cc} (0) {spaced[0]}"),
                   ("abroad-0-kept", f"+{cc} {d}"), ("abroad-0-kept", f"00{cc} {d}")]
    if country == "IT" and d.startswith("0"):
        result += [("abroad-0-dropped", f"+39 {d[1:]}")]
    for text, writing in generated:
        family = "generator-abroad" if text.startswith(("+", "00", "(+")) else "generator-national"
        if writing != "extension":
            result.append((family, text))
    return result


say("## Phones")
matrix = {}  # (country, mode) -> family -> Counter
family_order, phone_examples = [], {}
for country, found in numbers.items():
    for e164, (d, parts, generated) in found.items():
        for family, text in phone_writings(country, e164, d, parts, generated):
            if family not in family_order:
                family_order.append(family)
            for mode, regions in (("right", [country]), ("none", [None]), ("wrong", [w for w in CC if w != country])):
                for region in regions:
                    got, valid = phone(text, region)
                    outcome = ("unread" if got is None else "same" if got == e164
                               else "other-valid" if valid else "other-invalid")
                    matrix.setdefault((country, mode), defaultdict(Counter))[family][outcome] += 1
                    if outcome != "same":
                        phone_examples.setdefault(f"{country} {mode} {family} {outcome}", [text, region, got, e164])
for mode, title in (("right", "right country"), ("none", "no country"), ("wrong", "a wrong country (the five others)")):
    say(f"### With {title}", "", "Each cell: same / other valid number / other invalid form / unreadable, in %.")
    rows = []
    for family in family_order:
        row = [family]
        for country in CC:
            c = matrix[country, mode].get(family)
            row.append("-" if not c else "/".join(pct(c[k], sum(c.values()))
                                                  for k in ("same", "other-valid", "other-invalid", "unread")))
        rows.append(row)
    for label, test in (("ALL national", lambda f: not f.startswith(("abroad", "generator-abroad"))),
                        ("ALL international", lambda f: f.startswith(("abroad", "generator-abroad")))):
        row = [label]
        for country in CC:
            c = sum((v for f, v in matrix[country, mode].items() if test(f)), Counter())
            row.append("/".join(pct(c[k], sum(c.values())) for k in ("same", "other-valid", "other-invalid", "unread")))
        rows.append(row)
    table(["writing", *CC], rows)

say("### National writings read with a wrong country, by pair", "",
    "% of national writings that give another number that the numbering plan knows / that give any other form.")
rows = []
for country, found in numbers.items():
    row = [country]
    for w in CC:
        if w == country:
            row.append("-")
            continue
        c = Counter()
        for e164, (d, parts, generated) in found.items():
            for family, text in phone_writings(country, e164, d, parts, generated):
                if not family.startswith(("abroad", "generator-abroad")):
                    got, valid = phone(text, w)
                    c["n"] += 1
                    c["valid"] += bool(got and got != e164 and valid)
                    c["other"] += bool(got and got != e164)
        row.append(f"{pct(c['valid'], c['n'])} / {pct(c['other'], c['n'])}")
    rows.append(row)
table(["number of \\ read with", *CC], rows)

say("### Distinct numbers, distinct forms")
rows = []
for country, found in numbers.items():
    forms = defaultdict(set)
    for e164, (d, parts, generated) in found.items():
        for _, text in phone_writings(country, e164, d, parts, generated):
            got, _ = phone(text, country)
            if got:
                forms[got].add(e164)
    pairs = {p for v in forms.values() for p in combinations(sorted(v), 2)}
    wrong = Counter()
    for e164, (d, parts, _) in found.items():
        text = d
        i = len(text) - 2
        text = text[:i] + str((int(text[i]) + 1) % 10) + text[i + 1:]
        got, valid = phone(text, country)
        wrong["n"] += 1
        wrong["formed"] += got is not None
        wrong["invalid"] += not valid
    times = [f"{a} {b}" for _, (a, b), _ in found.values()]
    t = min(timeit.repeat(lambda: [phone(x, country) for x in times], number=3, repeat=5)) / 3 / len(times)

    def bare(x):
        return phonenumbers.format_number(phonenumbers.parse(x, country), phonenumbers.PhoneNumberFormat.E164)

    t2 = min(timeit.repeat(lambda: [bare(x) for x in times], number=3, repeat=5)) / 3 / len(times)
    rows.append([country, len(found), len(pairs), pct(wrong["formed"], wrong["n"]), pct(wrong["invalid"], wrong["n"]),
                 f"{t2 * 1e6:.1f}", f"{t * 1e6:.1f}"])
table(["country", "numbers", "pairs sharing a form", "one digit changed: form %", "of which refused by is_valid %",
       "us parse+format", "us with is_valid"], rows)

say("## Time per canonicalisation (microseconds, one thread, shared machine)")
table(["country", "code", "way", "us"], time_rows)

target = Path(sys.argv[1] if len(sys.argv) > 1 else "/tmp/pandokos-kinds")
target.mkdir(parents=True, exist_ok=True)
(target / "canonical.md").write_text("\n".join(out) + "\n")
(target / "canonical.json").write_text(
    json.dumps({"codes": examples, "phones": phone_examples}, indent=1, ensure_ascii=False))
print("written", target)
