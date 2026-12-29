"""Part 3: how Presidio's phone recognizer, and the v0.7 patterns, read a list of writings."""
import phonenumbers

from common import analyze, engine, go, predefined

PHONES = ["342 000 1234", "342-000-1234", "(342) 000.1234", "342/0001234", "0039 342 000 1234", "+39 342 000 1234",
          "02 1234 5678", "+44 20 7946 0958"]
OTHERS = ["ordine 3420001", "1.234,56", "12/03/2024", "2024-03-12 10:30", "4111 1111 1111 1111", "01234567897",
          "IT60X0542811101000000123456"]
# A region list of ("ZZ",), the code of no region, finds only numbers written with a leading +. An empty list runs
# no search at all.
CONFIGS = {"IT": ("IT",), "international only (ZZ)": ("ZZ",), "empty list": (), "Presidio default": None}


def recognizer(regions):
    args = {"supported_language": "it"}
    if regions is not None:
        args["supported_regions"] = regions
    return predefined.PhoneRecognizer(**args)


def e164(found, region):
    try:
        n = phonenumbers.parse(found, None if region == "ZZ" else "IT")
    except phonenumbers.NumberParseException:
        return "does not parse"
    return phonenumbers.format_number(n, phonenumbers.PhoneNumberFormat.E164)


engines = {name: engine([recognizer(regions)], ["it"]) for name, regions in CONFIGS.items()}
texts = [(f"{n}:{where}", t) for n, s in enumerate(PHONES + OTHERS)
         for where, t in (("alone", s), ("sentence", f"ecco {s} come detto"))]
v07 = go(texts)
for n, s in enumerate(PHONES + OTHERS):
    print(f"\n{'PHONE' if s in PHONES else 'NOT A PHONE'}: {s!r}")
    for where, text in (("alone", s), ("sentence", f"ecco {s} come detto")):
        for name, a in engines.items():
            found = [text[x.start:x.end] for x in analyze(a, text)]
            region = "ZZ" if "ZZ" in name else "IT"
            print(f"  {where:8} presidio {name:24}", ", ".join(f"{f!r} -> {e164(f, region)}" for f in found) or "-")
        print(f"  {where:8} v0.7 (all kinds)        ",
              ", ".join(f"{f['kind']} {text[f['start']:f['end']]!r}" for f in v07[f"{n}:{where}"]["all"]) or "-")
