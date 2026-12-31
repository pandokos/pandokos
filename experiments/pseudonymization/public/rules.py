"""Findings of the rules on the public texts: PUBLIC=folder python3 rules.py

P0  Presidio's classes as they are: the general ones (e-mail, IBAN, card, phone, IP, MAC, URL) and those of the country
    of the text. Phones: the regions of that country.
P   the same with the shapes of v0.7 (../presidio/g/p1.py) for e-mail, IBAN, card, and for Italy tax code and VAT.
N   the v0.7 patterns in plain Python (../presidio/g/v07.py). They have no country: all of them run on every text.
English has two countries, United Kingdom and United States; Presidio has no recognizer for France.
"""
import inspect
import json
import sys
import time

from common_p import DATA, OUT, read
from common import engine, predefined
from presidio_analyzer import PatternRecognizer, RecognizerRegistry
from p1 import build
from v07 import find

COUNTRIES = {"it": ("it",), "en": ("us", "uk"), "fr": ("fr",), "de": ("de",), "es": ("es",)}
REGIONS = {"it": ("IT",), "en": ("US", "GB"), "fr": ("FR",), "de": ("DE",), "es": ("ES",)}
GENERAL = ("EmailRecognizer", "IbanRecognizer", "CreditCardRecognizer", "IpRecognizer", "MacAddressRecognizer", "UrlRecognizer")
FLAGS = RecognizerRegistry().global_regex_flags
# an entity of Presidio -> our kind
KIND = {
    "EMAIL_ADDRESS": "email", "IBAN_CODE": "bank_account", "CREDIT_CARD": "card", "PHONE_NUMBER": "phone",
    "IP_ADDRESS": "network_address", "MAC_ADDRESS": "network_address", "URL": "url", "IT_FISCAL_CODE": "tax_code",
    "IT_VAT_CODE": "vat", "DE_VAT_ID": "vat", "US_SSN": "tax_code", "US_ITIN": "tax_code", "UK_NINO": "tax_code",
    "ES_NIF": "tax_code", "ES_NIE": "tax_code", "DE_TAX_ID": "tax_code", "DE_TAX_NUMBER": "tax_code",
    "US_BANK_NUMBER": "bank_account", "ABA_ROUTING_NUMBER": "bank_account", "UK_POSTCODE": "address", "DE_PLZ": "address",
    "UK_VEHICLE_REGISTRATION": "vehicle", "DE_KFZ": "vehicle",
}
V07 = {"iban": "bank_account"}


def national(lang):
    found = []
    for _, c in inspect.getmembers(predefined, inspect.isclass):
        if getattr(c, "COUNTRY_CODE", None) and c.COUNTRY_CODE.lower() in COUNTRIES[lang]:
            found.append(c(supported_language=lang))
    return found


def flagged(recognizers, lang):
    for r in recognizers:
        r.supported_language = lang
        if isinstance(r, PatternRecognizer):
            r.global_regex_flags = FLAGS
    return recognizers


def ways(lang):
    phone = predefined.PhoneRecognizer(supported_language=lang, supported_regions=REGIONS[lang])
    general = [getattr(predefined, n)(supported_language=lang) for n in GENERAL]
    ours = [r for r in build() if type(r).__name__ != "PhoneRecognizer"
            and (lang == "it" or type(r).__name__ not in ("TaxCode", "ItVatCodeRecognizer"))]
    replaced = {c.__name__ for r in ours for c in type(r).__mro__}
    stock = general + national(lang)
    keep = [r for r in stock if type(r).__name__ not in replaced]
    return {"P0": engine(flagged(stock + [phone], lang), [lang]), "P": engine(flagged(ours + keep + [phone], lang), [lang])}


if __name__ == "__main__":
    engines = {lang: ways(lang) for lang in COUNTRIES}
    for lang, e in engines.items():
        for w, a in e.items():
            print(lang, w, ", ".join(sorted(type(r).__name__ for r in a.registry.recognizers)))
    start, spent, unknown = time.monotonic(), {"P0": 0, "P": 0, "N": 0}, set()
    with open(OUT / "rules.jsonl", "w", encoding="utf-8") as f:
        for r in read(DATA / "texts.jsonl"):
            out = {"id": r["id"]}
            for w, a in engines[r["lang"]].items():
                t = time.perf_counter()
                found = a.analyze(text=r["text"], language=r["lang"], score_threshold=0)
                spent[w] += time.perf_counter() - t
                unknown.update(x.entity_type for x in found if x.entity_type not in KIND)
                out[w] = [[x.start, x.end, KIND.get(x.entity_type, "identity_document"), x.entity_type, round(x.score, 2)]
                          for x in found]
            t = time.perf_counter()
            out["N"] = [[a, b, V07.get(k, k), k, 1] for a, b, k in find(r["text"])]
            spent["N"] += time.perf_counter() - t
            f.write(json.dumps(out) + "\n")
    print("counted as identity_document:", sorted(unknown))
    print("seconds:", {w: round(s) for w, s in spent.items()}, "whole", round(time.monotonic() - start))
