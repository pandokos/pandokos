"""The data of the modules: one folder for each country and language, one for what holds everywhere. No rule is in the
code.

A rule is a list of regular expressions with the check that says whether what they find is right. The name of a folder
is the name of its module: the code of the country, which is also the region of its phones, or of the language.
"""
import dataclasses
import ipaddress
import re
import tomllib
import unicodedata
from importlib import import_module
from pathlib import Path

import phonenumbers
from stdnum import iban, luhn

SEPARATOR = r"[ .\-\u00a0\u202f]?"
# A national code is no piece of a longer number, amount, date or path.
START, END = r"(?<![\w])(?<!\d[.,/\-])", r"(?!\w)(?![.,/\-]\d)"
NAMED = r"(?<=\b(?:%s)\D{0,30})"
# The borders of a run of letters and digits, also after an escape as %20, and one separator or line end.
PIECES = {"{B}": r"(?:(?<![^\W_])|(?<=%[0-9A-Fa-f]{2}))", "{E}": r"(?![^\W_])",
          "{S}": "(?:\r\n|[.\\- \t\n\r\u00a0\u1680\u2000-\u200a\u202f\u205f\u3000])"}
NATIONAL = ("tax_code", "vat", "identity_document")  # the kinds that exist only with a country, and are also id_code


def strip(value):
    """Every sign and space out, upper case."""
    return re.sub(r"[\W_]", "", value).upper()


def _is_ip(value):
    try:
        ipaddress.ip_interface(value.strip("[]"))
        return True
    except ValueError:
        return False


CHECKS = {"iban": lambda v: iban.is_valid(strip(v)), "luhn": lambda v: luhn.is_valid(strip(v)), "ip": _is_ip}


@dataclasses.dataclass(frozen=True, eq=False)
class Rule:
    name: str
    kind: str
    country: str | None = None
    shapes: tuple = ()
    check: str | None = None  # a check above, or a module of python-stdnum

    def accepts(self, value):
        if self.check in CHECKS:
            return CHECKS[self.check](value)
        return not self.check or not self.country or import_module("stdnum." + self.check).is_valid(strip(value))

    def canonical(self, value, country):
        """The one way to write a value that this rule verifies; None when it does not, or when there is no such way."""
        if self.kind == "email":
            return value.lower()
        if self.kind == "phone":
            try:
                number = phonenumbers.parse(value, country)
            except phonenumbers.NumberParseException:
                return None
            known = phonenumbers.is_valid_number(number)
            return phonenumbers.format_number(number, phonenumbers.PhoneNumberFormat.E164) if known else None
        if self.kind not in ("bank_account", "card", *NATIONAL) or not self.accepts(value):
            return None
        value = strip(value)
        return import_module("stdnum." + self.check).compact(value) if self.country and self.check else value


PHONE = Rule("phone", "phone")


def _rules(path, country=None):
    data = tomllib.loads(path.read_text(encoding="utf-8"))
    for r in data.get("codes", ()):
        shape = r["shape"].replace("{before}", NAMED % r["named"] if "named" in r else "").replace("_", SEPARATOR)
        yield Rule(r["name"], r["kind"], country, (f"{START}(?:{shape}){END}",), r.get("check"))
    for r in data.get("rules", ()):
        shapes = [s.strip("\n") for s in r["shapes"]]
        for piece, written in {**PIECES, "{T}": r.get("T", "").replace("\n", "")}.items():
            shapes = [s.replace(piece, written) for s in shapes]
        if "n" in r:
            low, high = r["n"]
            shapes = [s.replace("{n}", str(n)) for s in shapes for n in range(low, high + 1)]
        yield Rule(r["name"], r["kind"], country, tuple(shapes), r.get("check"))


def key(word):
    """What two ways to write a name share: lower case, no accents, only the letters."""
    word = "".join(c for c in unicodedata.normalize("NFD", word.lower()) if not unicodedata.combining(c))
    return unicodedata.normalize("NFC", "".join(c for c in word if c.isalpha()))


class Language:
    """The words of a language: titles, and names with how many people have them when the lists are installed."""

    def __init__(self, folder, particles):
        data = tomllib.loads((folder / "words.toml").read_text(encoding="utf-8")) if folder else {}
        self.titles, self.suffixes = frozenset(data.get("titles", ())), frozenset(data.get("suffixes", ()))
        self.first, self.last, self.common = {}, {}, frozenset()
        if folder and (folder / "first.txt").exists():
            self.first = self._counts(folder / "first.txt", lambda w: w not in particles and len(w) > 1)
            self.last = self._counts(folder / "last.txt")
            self.common = frozenset(key(line.partition("\t")[0]) for line in self._lines(folder / "common.txt"))
        self.totals = sum(self.first.values()), sum(self.last.values())
        self.listed = bool(self.first)

    @staticmethod
    def _lines(path):
        with open(path, encoding="utf-8") as f:
            yield from (line.rstrip("\n") for line in f)

    def _counts(self, path, keep=lambda w: True):
        out = {}
        for line in self._lines(path):
            word, _, count = line.partition("\t")
            k = key(word)
            if k and keep(word):
                out[k] = out.get(k, 0) + int(count or 1)
        return out

    def holds(self, word):
        return any(key(word) in names for names in (self.first, self.last, self.common))


class Modules:
    def __init__(self, folder):
        folder = Path(folder)
        self.names = tomllib.loads((folder / "international" / "names.toml").read_text(encoding="utf-8"))
        countries = sorted(p for p in (folder / "countries").iterdir() if p.is_dir())
        self.countries = [c.name for c in countries]
        self.every = [PHONE, *_rules(folder / "international" / "rules.toml"),
                      *(r for c in countries for r in _rules(c / "rules.toml", c.name))]
        # The pairs of language and country where each kind passes the bar.
        self.measured = {}
        for c in countries:
            if (c / "measured.toml").exists():
                for language, listed in tomllib.loads((c / "measured.toml").read_text(encoding="utf-8")).items():
                    for kind in listed["kinds"]:
                        self.measured.setdefault(kind, []).append(f"{language}-{c.name}")
        particles = frozenset(self.names["particles"].split())
        self.languages = {p.name: Language(p, particles)
                          for p in sorted((folder / "languages").iterdir()) if p.is_dir()}
        self.no_language = Language(None, particles)
        self.no_language.titles = frozenset()

    def rules(self, country, kinds):
        return [r for r in self.every if r.kind in kinds and r.country in (None, country)]

    def countries_of(self, kind):
        """The countries whose rules find a kind; None when a rule of no country finds it, or none at all does."""
        found = {r.country for r in self.every if r.kind == kind}
        return None if None in found or not found else found
