"""The rules of the two designs, assembled from the trials; no rule is written here.

    P  Presidio: ../../presidio/g/p1.py for email, card and IBAN, the phone recognizer with the country as region,
       the stock url, IP, MAC and date classes and those of vehicles, banks and postcodes of the country; for national
       codes either Presidio's own classes (a) or ../m2/on_presidio.py (b).
    N  no Presidio: ../../presidio/g/v07.py, `phonenumbers` outside Italy, ../m2/plain.py.

`sources(pair)` gives name -> function(text) -> [(start, end, kind, score, recognizer)].
"""
import sys

from halves import HERE

ROOT = HERE.parents[1]
for folder in (HERE.parent / "m2", ROOT / "presidio" / "g"):
    sys.path.insert(0, str(folder))

IDENTITY, TAX = "identity_document", "tax_code"
# Presidio's classes for the codes of each country (variant a), and the kind each answers for.
OWN = {
    "IT": {"ItFiscalCodeRecognizer": TAX, "ItVatCodeRecognizer": "vat", "ItDriverLicenseRecognizer": IDENTITY,
           "ItIdentityCardRecognizer": IDENTITY, "ItPassportRecognizer": IDENTITY},
    "GB": {"UkNinoRecognizer": TAX, "NhsRecognizer": IDENTITY, "UkDrivingLicenceRecognizer": IDENTITY,
           "UkPassportRecognizer": IDENTITY},
    "US": {"UsSsnRecognizer": TAX, "UsItinRecognizer": TAX, "UsProviderTaxIdRecognizer": TAX,
           "UsLicenseRecognizer": IDENTITY, "UsPassportRecognizer": IDENTITY, "UsMbiRecognizer": IDENTITY},
    "FR": {},
    "DE": {"DeTaxIdRecognizer": TAX, "DeTaxNumberRecognizer": TAX, "DeVatIdRecognizer": "vat",
           "DePassportRecognizer": IDENTITY, "DeIdCardRecognizer": IDENTITY, "DeFuehrerscheinRecognizer": IDENTITY,
           "DeSocialSecurityRecognizer": IDENTITY, "DeHealthInsuranceRecognizer": IDENTITY},
    "ES": {"EsNifRecognizer": IDENTITY, "EsNieRecognizer": IDENTITY, "EsPassportRecognizer": IDENTITY},
}
# Stock classes of both variants: those of no country, and those of the country that are no code of a person or firm.
STOCK = {"UrlRecognizer": "url", "IpRecognizer": "network_address", "MacAddressRecognizer": "network_address",
         "DateRecognizer": "date"}
MORE = {"GB": {"UkVehicleRegistrationRecognizer": "vehicle", "UkPostcodeRecognizer": "address"},
        "US": {"UsBankRecognizer": "bank_account"},
        "DE": {"DeKfzRecognizer": "vehicle", "DePlzRecognizer": "address"}}
P1_KIND = {"EMAIL_ADDRESS": "email", "IBAN_CODE": "bank_account", "CREDIT_CARD": "card"}
V07_KIND = {"iban": "bank_account"}


def presidio(recognizers, language, kind_of):
    """A function that runs these recognizers in one analyzer; every finding is kept, with its score."""
    from common_g import engine
    analyzer = engine(recognizers, [language])

    def find(text):
        return [(r.start, r.end, kind_of(r), round(r.score, 3), r.recognition_metadata["recognizer_name"])
                for r in analyzer.analyze(text=text, language=language, score_threshold=0)]
    return find


def stock(names, language):
    from common_g import predefined
    from presidio_analyzer import RecognizerRegistry
    out = []
    for name, kind in names.items():
        r = getattr(predefined, name)(supported_language=language, supported_entity=kind, name=name)
        if hasattr(r, "global_regex_flags"):
            r.global_regex_flags = RecognizerRegistry().global_regex_flags
        out.append(r)
    return out


def shapes(language):
    """Email, card and IBAN of p1.py, which builds them for Italian: the language is only a label of the engine."""
    from p1 import build
    keep = [r for r in build() if r.supported_entities[0] in P1_KIND]
    for r in keep:
        r.supported_language = language
    return keep


def phones(language, country, leniency):
    from common_g import predefined
    return predefined.PhoneRecognizer(supported_language=language, supported_regions=(country,), leniency=leniency,
                                      supported_entity="phone", name=f"phone{leniency}")


def table(language, country):
    from codes import CODES
    from on_presidio import NationalCodeRecognizer
    from presidio_analyzer import RecognizerRegistry
    out = [NationalCodeRecognizer(c.name, language) for c in CODES.values() if c.country == country]
    for r in out:
        r.global_regex_flags = RecognizerRegistry().global_regex_flags
    return out


def italian_module():
    """The street pattern and the name lists of trial C, through its own class and its YAML entry."""
    import yaml
    sys.path.insert(0, str(ROOT / "presidio" / "c" / "modules"))
    from pandokos_modules import NameListRecognizer
    from presidio_analyzer import Pattern, PatternRecognizer, RecognizerRegistry
    entries = yaml.safe_load((ROOT / "presidio/c/modules/pandokos_modules/it/recognizers.yaml").read_text("utf-8"))
    street = next(e for e in entries if e["name"] == "it_streets")
    streets = PatternRecognizer(supported_entity="address", name="it_streets", supported_language="it",
                                patterns=[Pattern(p["name"], p["regex"], p["score"]) for p in street["patterns"]])
    streets.global_regex_flags = RecognizerRegistry().global_regex_flags
    return [streets, NameListRecognizer("it", supported_entity="person", name="it_names")]


def plain(country):
    """Design N but the phones outside Italy, where the port keeps only the kinds of no country, before it settles overlaps."""
    import plain as codes
    import v07
    every = getattr(v07.candidates, "every", v07.candidates)  # the function of the port, also when called twice
    chosen = every if country == "IT" else lambda text: [c for c in every(text) if c[2] in ("iban", "card", "email")]
    chosen.every = every

    def find(text):
        v07.candidates = chosen
        out = [(a, b, V07_KIND.get(k, k), 1.0, "v07_" + k) for a, b, k in v07.find(text)]
        out += [(a, b, k, 1.0, name) for a, b, k, name in codes.find(text, country)]
        return out
    return find


def sources(pair):
    language, country = pair.split("-")
    entity = lambda r: P1_KIND.get(r.entity_type, r.entity_type)
    run = lambda recognizers: presidio(recognizers, language, entity)
    out = {"stock": run(shapes(language) + stock(STOCK | MORE.get(country, {}), language)),
           "phone1": run([phones(language, country, 1)]), "phone2": run([phones(language, country, 2)]),
           "table": run(table(language, country)), "plain": plain(country)}
    if OWN[country]:
        out["own"] = run(stock(OWN[country], language))
    if country == "IT":
        out["module"] = run(italian_module())
    else:
        out |= {"library1": library(country, 1), "library2": library(country, 2)}
    return out


def library(country, leniency):
    """The phones of N outside Italy: the library that Presidio's class calls, called directly."""
    import phonenumbers
    return lambda text: [(m.start, m.end, "phone", 1.0, "phonenumbers")
                         for m in phonenumbers.PhoneNumberMatcher(text, country, leniency=leniency)]
