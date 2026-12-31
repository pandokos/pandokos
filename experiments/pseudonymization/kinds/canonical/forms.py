"""The canonical form of a value, taken from the library that checks it. Nothing of its own, except where there is none."""
from importlib import import_module

import phonenumbers
import regex

# the module of python-stdnum for each code; the codes that are not here have no library
MODULES = {
    "iban": "iban", "it_cf": "it.codicefiscale", "it_vat": "it.iva", "fr_nif": "fr.nif", "fr_siren": "fr.siren",
    "fr_siret": "fr.siret", "fr_tva": "fr.tva", "fr_nir": "fr.nir", "de_idnr": "de.idnr", "de_stnr": "de.stnr",
    "de_ustid": "de.vat", "es_dni": "es.dni", "es_nie": "es.nie", "es_cif": "es.cif", "es_iva": "es.nif",
    "es_ccc": "es.ccc", "gb_utr": "gb.utr", "gb_vat": "gb.vat", "gb_nhs": "gb.nhs", "us_ssn": "us.ssn",
    "us_itin": "us.itin", "us_ein": "us.ein",
}
LIBRARIES = {code: import_module("stdnum." + name) for code, name in MODULES.items()}


def strip(text):
    """Every sign and space out, upper case: what `codes.py` of m2 does before the check."""
    return regex.sub(r"[\W_]", "", text).upper()


def as_library(code, text):
    """`compact` of the module on the text as it was found; `strip` where no module exists."""
    library = LIBRARIES.get(code)
    return library.compact(text).upper() if library else strip(text)


def stripped_first(code, text):
    """`strip`, then `compact` of the module (which takes the country letters away from a VAT number)."""
    library = LIBRARIES.get(code)
    return library.compact(strip(text)) if library else strip(text)


def phone(text, region):
    """(E.164 or None if the text cannot be read, whether the numbering plan knows the number)"""
    try:
        number = phonenumbers.parse(text, region)
    except phonenumbers.NumberParseException:
        return None, False
    return phonenumbers.format_number(number, phonenumbers.PhoneNumberFormat.E164), phonenumbers.is_valid_number(number)
