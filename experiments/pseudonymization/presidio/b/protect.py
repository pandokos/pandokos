"""Part 4: the two behaviours of v0.7 that protect more than a checksum would, on invented strings.

A tax code is taken although its check character is wrong; a VAT number whose office code is unknown is taken when a
word announces it. M999 is a town code that does not exist and that Presidio's expression accepts.
"""
from common import analyze, engine, go, predefined, six

check = predefined.ItFiscalCodeRecognizer()


def tax(first15, wrong=False):
    right = next(c for c in "ABCDEFGHIJKLMNOPQRSTUVWXYZ" if check.validate_result(first15 + c) is True)
    return first15 + (chr(65 + (ord(right) - 64) % 26) if wrong else right)


def vat(seven, office, wrong=False):
    body = seven + office
    total = 0
    for i, c in enumerate(body):
        d = int(c) * (2 if i % 2 else 1)
        total += d - 9 if d > 9 else d
    last = (10 - total % 10) % 10
    return body + str((last + 1) % 10 if wrong else last)


bad = [tax(x, wrong=True) for x in ("RSSMRA80A01M999", "BNCLCU75C45M999", "VRDGNN92T10M999")]
spaced = " ".join((bad[0][:3], bad[0][3:6], bad[0][6:11], bad[0][11:]))
omocodia = tax("RSSMRA80A01M99V", wrong=True)  # the last digit of the town code written as a letter
TAX = [bad[0], f"il mio codice fiscale è {bad[1]}", f"CF: {bad[2]}", bad[0].lower(), '{"cf": "' + bad[1] + '"}',
       f"codice {spaced} come da tessera", f"cf {omocodia}", f"{bad[2]}, da verificare", bad[1][:15] + "1",
       f"controllo: {tax('RSSMRA80A01M999')} (carattere giusto)"]
u1, u2, u3 = vat("6101943", "500"), vat("2570474", "700"), vat("6334616", "300")
VAT = [f"p.iva {u1}", f"partita iva: {u2}", f"P. IVA {u3}", f"vat={u1}", f'c.f. "{u2}"', f"il numero {u1}",
       f"rif. {u3}", f"p.iva {vat('6101943', '060', wrong=True)}", f"p.iva IT{u1}",
       f"{vat('6101943', '060')} (ufficio noto, nessuna parola)"]

a = engine(six(), ["it"])
v07 = go([(f"{kind}{n}", s) for kind, rows in (("tax", TAX), ("vat", VAT)) for n, s in enumerate(rows)])
for kind, entity, want, rows in (("tax", "IT_FISCAL_CODE", "tax_code", TAX), ("vat", "IT_VAT_CODE", "vat", VAT)):
    print(f"\n{entity}")
    for n, s in enumerate(rows):
        p = [f"{s[x.start:x.end]!r} {x.score:.2f}" for x in analyze(a, s) if x.entity_type == entity]
        g = [repr(s[f["start"]:f["end"]]) for f in v07[f"{kind}{n}"]["all"] if f["kind"] == want]
        other = [f"{x.entity_type}" for x in analyze(a, s) if x.entity_type != entity]
        print(f"  {s!r}\n      v0.7: {', '.join(g) or '-':24} presidio: {', '.join(p) or '-'}"
              + (f"   (also: {', '.join(other)})" if other else ""))
