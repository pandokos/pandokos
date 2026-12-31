"""National codes of six countries: what to search, and which module of python-stdnum says that it is right.

A shape is a regular expression, without case; `_` stands for one separator or none. Where nothing can be checked and
the writing is not distinctive, the shape asks for the name of the code just before (NAMED).
"""
from importlib import import_module

import regex  # the engine that Presidio uses, so that both solutions read a shape in the same way

SEPARATOR = r"[ .\-\u00a0\u202f]?"
# no piece of a longer number, amount, date or path
START, END = r"(?<![\w])(?<!\d[.,/\-])", r"(?!\w)(?![.,/\-]\d)"
NAMED = r"(?<=\b(?:%s)\D{0,30})"
SSN = NAMED % "ssn|social security|itin|ein|tin|tax (?:id|number|payer)|taxpayer|employer (?:id|number)"
STNR = NAMED % r"steuer\w*|st\.?\W?nr"

ROWS = [
    # country, code, kind, module of stdnum ("": the shape is all there is), shape
    ("IT", "cf", "tax_code", "it.codicefiscale", r"(?:[A-Z]_){6}(?:[\dL-NP-V]_){2}[A-EHLMPR-T]_(?:[\dL-NP-V]_){2}[A-M]_(?:[\dL-NP-V]_){3}[A-Z]"),
    ("IT", "vat", "vat", "it.iva", r"(?:IT_)?\d{3}_\d{3}_\d{3}_\d{2}"),
    ("FR", "nif", "tax_code", "fr.nif", r"[0-3]\d_\d{2}_\d{3}_\d{3}_\d{3}"),
    ("FR", "siren", "tax_code", "fr.siren", r"\d{3}_\d{3}_\d{3}"),
    ("FR", "siret", "tax_code", "fr.siret", r"\d{3}_\d{3}_\d{3}_\d{3}_\d{2}"),
    ("FR", "tva", "vat", "fr.tva", r"FR_[\dA-Z]{2}_\d{3}_\d{3}_\d{3}"),
    ("FR", "nir", "identity_document", "fr.nir", r"[1-478]_\d{2}_\d{2}_\d[\dAB]_\d{3}_\d{3}_\d{2}"),
    ("DE", "idnr", "tax_code", "de.idnr", r"[1-9]\d_\d{3}_\d{3}_\d{3}"),
    ("DE", "stnr", "tax_code", "de.stnr", r"\d{2,3}/\d{3,4}/\d{4,5}"),
    ("DE", "stnr_named", "tax_code", "de.stnr", STNR + r"(?:\d{2,3} \d{3,4} \d{4,5}|\d{10,11}|\d{13})"),
    ("DE", "ustid", "vat", "de.vat", r"DE_\d{3}_\d{3}_\d{3}"),
    ("ES", "dni", "identity_document", "es.dni", r"\d{2}_\d{3}_\d{3}_[A-Z]"),  # for a person it is also the tax number
    ("ES", "nie", "identity_document", "es.nie", r"[XYZ]_\d{7}_[A-Z]"),       # the same
    ("ES", "cif", "tax_code", "es.cif", r"[A-HJNP-SUVW]_\d{7}_[\dA-J]"),
    ("ES", "iva", "vat", "es.nif", r"ES_[A-Z\d]_\d{7}_[A-Z\d]"),
    ("ES", "ccc", "bank_account", "es.ccc", r"\d{4}_\d{4}_\d{2}_\d{10}"),
    ("GB", "nino", "tax_code", "", r"(?!BG|GB|NK|KN|NT|TN|ZZ)[A-CEGHJ-PR-TW-Z][A-CEGHJ-NPR-TW-Z]_\d{2}_\d{2}_\d{2}_[A-D]"),
    ("GB", "utr", "tax_code", "gb.utr", r"\d{5}_\d{5}"),
    ("GB", "vat", "vat", "gb.vat", r"(?:GB_)?\d{3}_\d{4}_\d{2}(?:_\d{3})?|GB_(?:GD|HA)\d{3}"),
    ("GB", "nhs", "identity_document", "gb.nhs", r"\d{3}_\d{3}_\d{4}"),
    ("GB", "licence", "identity_document", "", r"(?!9{5})[A-Z9]{5}_\d[0156]\d[0-3]\d\d_[A-Z9]{2}[A-Z\d]_[A-Z]{2}"),
    ("US", "ssn", "tax_code", "us.ssn", r"\d{3}([ \-])\d{2}\1\d{4}|" + SSN + r"\d{9}"),
    ("US", "itin", "tax_code", "us.itin", r"9\d{2}([ \-])\d{2}\1\d{4}|" + SSN + r"9\d{8}"),
    ("US", "ein", "tax_code", "us.ein", r"\d{2}-\d{7}|" + SSN + r"\d{9}"),
    ("US", "mbi", "identity_document", "", r"[1-9][AC-HJKMNP-RT-Y][\dAC-HJKMNP-RT-Y]\d_[AC-HJKMNP-RT-Y][\dAC-HJKMNP-RT-Y]\d_[AC-HJKMNP-RT-Y]{2}\d{2}"),
]


class Code:
    def __init__(self, country, code, kind, module, shape):
        self.country, self.name, self.kind = country, f"{country}_{code}".lower(), kind
        self.regex = f"{START}(?:{shape.replace('_', SEPARATOR)}){END}"
        self.check = import_module("stdnum." + module).is_valid if module else lambda value: True

    def valid(self, value):
        return self.check(regex.sub(r"[\W_]", "", value).upper())


CODES = {code.name: code for code in (Code(*row) for row in ROWS)}
