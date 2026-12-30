"""Invented examples, no corpus: every writing is found by both forms of the table, whole, and a wrong digit is not.

python3 examples.py prints what fails and the time for each text. The values are examples of the documentation of
python-stdnum, or were completed with its check digit.
"""
import statistics
import time

import yaml
from presidio_analyzer.recognizer_registry import RecognizerRegistryProvider

import on_presidio
import plain

FOUND = {  # country: (code, text before, value, text after)
    "IT": [("cf", "Il codice è ", "RCCMNL83S18D969H", "."), ("cf", "", "RCC MNL 83S18 D969H", ""), ("cf", "", "rccmnl-83s18-d969h", ""),
           ("vat", "P. IVA ", "IT 00743110157", ","), ("vat", "", "007 431 101 57", "")],
    "FR": [("nif", "numéro fiscal ", "30 23 217 600 053", ""), ("nif", "", "3023217600053", ""),
           ("siren", "SIREN ", "552 008 443", "."), ("siret", "", "732 829 320 00074", ""), ("siret", "", "73282932000074", ""),
           ("tva", "TVA ", "FR 40 303 265 045", ""), ("tva", "", "fr40303265045", ""), ("tva", "", "FR 40 303\u202f265\u202f045", ""),
           ("nir", "", "2 95 10 99 126 111 93", ""), ("nir", "", "253072B07300470", ""), ("nir", "", "2951099126111 93", "")],
    "DE": [("idnr", "", "36 574 261 809", ""), ("stnr", "", "181/815/08155", ""), ("stnr_named", "Steuernummer: ", "181 815 08155", ""),
           ("ustid", "", "DE 136,695 976".replace(",", " "), ""), ("ustid", "", "de136695976", "")],
    "ES": [("dni", "", "54.362.315-K", ""), ("dni", "", "54362315 k", ""), ("nie", "", "X-2482300-W", ""),
           ("cif", "", "J-99216582", ""), ("iva", "", "ES J99216582", ""), ("iva", "", "ES-54362315K", ""),
           ("ccc", "", "1234-1234-16 1234567890", "")],
    "GB": [("nino", "", "AB 12 34 56 C", ""), ("utr", "", "19558 39661", ""), ("vat", "", "GB 980 7806 84", ""), ("vat", "", "GBGD123", ""),
           ("nhs", "", "943 476 5870", ""), ("licence", "", "MORGA 753116 SM9 IJ", "")],
    "US": [("ssn", "", "536-90-4399", ""), ("ssn", "", "536 90 4399", ""), ("ssn", "SSN: ", "536904399", ""), ("itin", "", "912-90-3456", ""),
           ("ein", "", "91-1144442", ""), ("mbi", "", "1EG4-TE5-MK73", "")],
}
NOTHING = {
    "IT": ["Ordine 12345678901", "IT00743110158", "RCCMNL83S18D969A"],
    "FR": ["2 95 10 99 126 111 99", "FR41303265045", "552 008 444", "3 023 217 600 054 €"],
    "DE": ["DE136695978", "Bestellung 18181508155", "36574261890"],
    "ES": ["54362315Z", "J99216583", "1234-1234-17-1234567890"],
    "GB": ["GB802311781", "2955839661", "9434765871", "BG123456C"],
    "US": ["order 536904399", "666-12-3456", "12/05/2024"],
}


def in_presidio(country):
    entries = yaml.safe_load("\n".join(on_presidio.entries()))
    registry = RecognizerRegistryProvider(registry_configuration={
        "supported_languages": sorted({x for e in entries for x in e["supported_languages"]}),
        "global_regex_flags": 26, "recognizers": entries}).create_recognizer_registry()
    mine = registry.get_recognizers(language=f"en-{country}", all_fields=True)
    return lambda text: [(r.start, r.end, r.entity_type, x.name) for x in mine
                         for r in x.analyze(text, x.supported_entities, None)]


if __name__ == "__main__":
    wrong, times = 0, {"plain": [], "presidio": []}
    for country, examples in FOUND.items():
        inside = in_presidio(country)
        cases = [(a + v + b, (len(a), len(a) + len(v), f"{country}_{code}".lower())) for code, a, v, b in examples]
        for text, wanted in cases + [(text, None) for text in NOTHING[country]]:
            t = time.perf_counter()
            one = plain.find(text, country)
            u = time.perf_counter()
            two = inside(text)
            times["plain"].append(1000 * (u - t))
            times["presidio"].append(1000 * (time.perf_counter() - u))
            places = [(a, b, name) for a, b, _, name in one]
            if sorted(one) != sorted(two) or (wanted not in places if wanted else places):
                wrong += 1
                print("WRONG", country, repr(text), wanted, one, two)
    print(f"{len(times['plain'])} texts, {wrong} wrong;", {k: f"{statistics.mean(v):.3f} ms" for k, v in times.items()})
