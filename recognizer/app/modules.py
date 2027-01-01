"""The data of the modules: one folder for each country and language, one for what holds everywhere. No rule is in the
code.

A rule is a list of regular expressions with the check that says whether what they find is right. The name of a folder
is the name of its module: the code of the country, which is also the region of its phones, or of the language.
"""
import contextlib
import dataclasses
import ipaddress
import re
import tomllib
import unicodedata
from importlib import import_module
from pathlib import Path

import phonenumbers
from stdnum import iban, luhn

from model import KINDS

SEPARATOR = r"[ .\-\u00a0\u202f]?"
# A national code is no piece of a longer number, amount, date or path.
START, END = r"(?<![\w])(?<!\d[.,/\-])", r"(?!\w)(?![.,/\-]\d)"
NAMED = r"(?<=\b(?:%s)\D{0,30})"
# The borders of a run of letters and digits, also after an escape as %20, and one separator or line end.
PIECES = {"{B}": r"(?:(?<![^\W_])|(?<=%[0-9A-Fa-f]{2}))", "{E}": r"(?![^\W_])",
          "{S}": "(?:\r\n|[.\\- \t\n\r\u00a0\u1680\u2000-\u200a\u202f\u205f\u3000])"}
NATIONAL = ("tax_code", "vat", "identity_document")  # the kinds that exist only with a country, and are also id_code
# The codes of languages and countries, as a request gives them and as the folders of the modules are named.
CODES = {"language": re.compile(r"[a-z]{2,3}"), "country": re.compile(r"[A-Z]{2}")}


class Broken(ValueError):
    """A module that cannot be loaded. The message names the file, and is of the modules alone."""


@contextlib.contextmanager
def _file(root, path):
    """The name of a file of the modules, which whatever fails while it is read is reported under."""
    name = path.relative_to(root).as_posix()
    try:
        yield name
    except Broken:
        raise
    except Exception as error:
        raise Broken(f"{name}: {type(error).__name__}: {error}") from None


def _known(table, *keys):
    """table, once it has no key, or a set of names no name, but these."""
    if unknown := set(table) - set(keys):
        raise ValueError(f"unknown {sorted(unknown)}")
    return table


def _toml(path, *keys):
    return _known(tomllib.loads(path.read_text(encoding="utf-8")), *keys)


def _kind(kind):
    if kind not in (*KINDS, *NATIONAL):
        raise ValueError(f"unknown kind {kind!r}")
    return kind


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
    file: str | None = None  # where the shapes are written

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
            # The form has no place for an extension: two numbers that differ in it alone would be one value.
            known = phonenumbers.is_valid_number(number) and not number.extension
            return phonenumbers.format_number(number, phonenumbers.PhoneNumberFormat.E164) if known else None
        if self.kind not in ("bank_account", "card", *NATIONAL) or not self.accepts(value):
            return None
        value = strip(value)
        return import_module("stdnum." + self.check).compact(value) if self.country and self.check else value


PHONE = Rule("phone", "phone")


def _check(name, country):
    """The check of a rule, once it is known to exist: the modules of python-stdnum are for the rules of a country."""
    if name is not None and name not in CHECKS:
        if not country:
            raise ValueError(f"unknown check {name!r}")
        import_module("stdnum." + name).is_valid
    return name


def _rules(root, path, country=None):
    with _file(root, path) as file:
        data = _toml(path, "codes", "rules")
        for r in data.get("codes", ()):
            _known(r, "name", "kind", "shape", "check", "named")
            shape = r["shape"].replace("{before}", NAMED % r["named"] if "named" in r else "").replace("_", SEPARATOR)
            yield Rule(r["name"], _kind(r["kind"]), country, (f"{START}(?:{shape}){END}",), _check(r.get("check"), country), file)
        for r in data.get("rules", ()):
            _known(r, "name", "kind", "shapes", "check", "n", "T")
            shapes = [s.strip("\n") for s in r["shapes"]]
            for piece, written in {**PIECES, "{T}": r.get("T", "").replace("\n", "")}.items():
                shapes = [s.replace(piece, written) for s in shapes]
            if "n" in r:
                low, high = r["n"]
                shapes = [s.replace("{n}", str(n)) for s in shapes for n in range(low, high + 1)]
            yield Rule(r["name"], _kind(r["kind"]), country, tuple(shapes), _check(r.get("check"), country), file)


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
        lists = [name for name in ("first.txt", "last.txt", "common.txt") if folder and (folder / name).exists()]
        if lists:
            if len(lists) != 3:
                raise ValueError("the lists of a language are three or none")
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


def _folders(root, parent, code, *files):
    """The folders of the modules of one sort, once each is named by a code and holds no other file than these."""
    folders = sorted(p for p in (root / parent).iterdir() if p.is_dir())
    for folder in folders:
        with _file(root, folder):
            if not CODES[code].fullmatch(folder.name):
                raise ValueError(f"the name is not a code of a {code}")
            _known({p.name for p in folder.iterdir()}, *files)
    return folders


class Modules:
    def __init__(self, folder):
        folder = Path(folder)
        names = folder / "international" / "names.toml"
        with _file(folder, names):
            self.names = _toml(names, "particles")
            particles = frozenset(self.names["particles"].split())
        countries = _folders(folder, "countries", "country", "rules.toml", "measured.toml", "NOTICE.md")
        self.countries = [c.name for c in countries]
        self.every = [PHONE, *_rules(folder, folder / "international" / "rules.toml"),
                      *(r for c in countries for r in _rules(folder, c / "rules.toml", c.name))]
        self.languages = {}
        for language in _folders(folder, "languages", "language", "words.toml", "first.txt", "last.txt", "common.txt",
                                 "SOURCES.md"):
            with _file(folder, language / "words.toml"):
                _toml(language / "words.toml", "titles", "suffixes")
            with _file(folder, language):
                self.languages[language.name] = Language(language, particles)
        self.no_language = Language(None, particles)
        # The pairs of language and country where each kind passes the bar.
        self.measured = {}
        for c in countries:
            if (c / "measured.toml").exists():
                with _file(folder, c / "measured.toml"):
                    for language, listed in _toml(c / "measured.toml", *self.languages).items():
                        for kind in _known(listed, "kinds")["kinds"]:
                            self.measured.setdefault(_kind(kind), []).append(f"{language}-{c.name}")

    def rules(self, country, kinds):
        return [r for r in self.every if r.kind in kinds and r.country in (None, country)]

    def countries_of(self, kind):
        """The countries whose rules find a kind; None when a rule of no country finds it, or none at all does."""
        found = {r.country for r in self.every if r.kind == kind}
        return None if None in found or not found else found
