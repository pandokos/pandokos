"""Invented values of every kind, drawn from Faker and checked with python-stdnum.

A code is one real-world number or writing (`cf`, `iban`, `plate`...); a kind groups codes. Every code has a source:
a method of Faker, or, where Faker has none or a wrong one, a shape filled by Faker's own `bothify`. Where a public
check exists, a draw that fails it is thrown away and counted in `DRAWN`. No check digit is computed here.
"""

import ipaddress
import re
import string
import sys
import unicodedata
import zlib
from collections import Counter, namedtuple
from datetime import date, timedelta
from importlib import import_module
from pathlib import Path

import phonenumbers
from faker import Faker
from faker.providers.geo import Provider as Geo
from stdnum import iban, imei, luhn
from stdnum.de import idnr, stnr
from stdnum.de import vat as de_vat
from stdnum.es import ccc, cif, dni, nie
from stdnum.fr import nif as fr_nif
from stdnum.fr import nir, siren, siret, tva
from stdnum.gb import nhs, utr
from stdnum.gb import vat as gb_vat
from stdnum.it import codicefiscale, iva
from stdnum.us import ein, itin, ssn

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "languages"))

# (pieces, tags): a piece is (text, part), and the value is the pieces one after the other
Value = namedtuple("Value", "pieces tags code optional", defaults=(False,))
Code = namedtuple("Code", "weight draw check write", defaults=(None, ()))
DRAWN = Counter()

MONTHS = {
    "it": "gennaio febbraio marzo aprile maggio giugno luglio agosto settembre ottobre novembre dicembre",
    "en": "January February March April May June July August September October November December",
    "fr": "janvier février mars avril mai juin juillet août septembre octobre novembre décembre",
    "de": "Januar Februar März April Mai Juni Juli August September Oktober November Dezember",
    "es": "enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre",
}


def compact(s):
    return re.sub(r"[\s./()-]", "", s)


def groups(sizes, sep=" "):
    """Rewrites a value in groups of the given sizes; the last size repeats."""

    def write(s):
        s, out, i = compact(s), [], 0
        while s:
            n = sizes[min(i, len(sizes) - 1)]
            out.append(s[:n])
            s, i = s[n:], i + 1
        return sep.join(out)

    return write


def same(s):
    return s


def plain(text):
    return "".join(c for c in unicodedata.normalize("NFD", text) if not unicodedata.combining(c))


def slug(text):
    return re.sub(r"[^a-z]", "", plain(text).lower().replace("ß", "ss"))


# How often each writing of a code is used: (name, weight, function on the value)
FOURS = (
    ("groups", 45, groups([4])),
    ("compact", 41, compact),
    ("dashes", 5, groups([4], "-")),
    ("dots", 2, groups([4], ".")),
    ("nbsp", 3, groups([4], "\u00a0")),
    ("lower", 4, lambda s: compact(s).lower()),
)
SPACED = lambda *sizes: (("compact", 60, compact), ("groups", 32, groups(sizes)), ("dashes", 8, groups(sizes, "-")))
AS_IS = (("as-drawn", 1, same),)
DIGITS = (("compact", 1, compact),)


class Source:
    """Draws the values of one language and country for one half. Halves use different names, streets and towns."""

    def __init__(self, pair, half, texts):
        self.pair, self.half, self.texts = pair, half, texts
        self.lang, self.country = pair.split("-")
        self.f = Faker(pair.replace("-", "_"))
        self.f.seed_instance(f"kinds-{pair}-{half}")
        self.r = self.f.random
        self.others = [Faker(x) for x in ("it_IT", "en_GB", "fr_FR", "de_DE", "es_ES") if x[3:] != self.country]
        for i, other in enumerate(self.others):
            other.seed_instance(f"kinds-other-{i}-{pair}-{half}")
        both = import_module(f"material_{self.lang}").M
        self.material = both[half]
        self.taken = {
            slug(name)
            for other in both
            if other != half
            for name in "|".join(
                both[other][k]
                for k in ("common", "word", "foreign", "short", "s_common", "s_word", "s_foreign", "s_particle")
            ).split("|")
        }
        regions = self.material["regions"]
        # The English material keeps the two countries apart: first Great Britain, then the United States
        self.regions = regions if self.lang != "en" else [regions[self.country == "US"]]
        self.towns = [x[2] for x in Geo.land_coords if x[3] == self.country and self.mine(x[2])]
        self.codes = getattr(self, self.country.lower())()
        self.codes.update(self.common())

    def mine(self, word):
        """Whether a word of Faker belongs to this half. The names of the other half's own list never do."""
        return slug(word) not in self.taken and zlib.crc32(slug(word).encode()) % 2 == (self.half == "measure")

    def pick(self, items):
        return self.r.choice(items)

    def weighted(self, pairs):
        return self.r.choices([p[0] for p in pairs], [p[1] for p in pairs])[0]

    def until(self, name, draw, good):
        """Draws until the value passes; what does not pass is counted."""
        for _ in range(20000):
            value = draw()
            DRAWN[self.pair, name, bool(good(value))] += 1
            if good(value):
                return value
        raise RuntimeError(f"no valid {name}")

    def fill(self, *shapes, letters=string.ascii_uppercase):
        return lambda: self.f.bothify(self.pick(shapes), letters=letters)

    # --- names, places, addresses -----------------------------------------------------------------------------------

    def half_word(self, draw):
        while True:
            word = draw()
            if self.mine(word):
                return word

    def given(self, kind=None):
        kind = kind or self.weighted((("faker", 62), ("common", 10), ("word", 12), ("foreign", 10), ("short", 6)))
        if kind == "faker":
            return self.half_word(self.f.first_name), []
        return self.pick(self.material[kind].split("|")), [] if kind == "common" else [kind]

    def family(self):
        kind = self.weighted((("faker", 66), ("common", 12), ("word", 12), ("foreign", 6), ("particle", 4)))
        if kind == "faker":
            return self.half_word(self.f.last_name), []
        return self.pick(self.material["s_" + kind].split("|")), [] if kind == "common" else ["surname-" + kind]

    def person(self, slot="P", table=False):
        given, tags = self.given()
        if slot == "G":
            return Value([(given, "given")], ["given-only"] + tags, "given")
        family, more = self.family()
        if self.country == "ES" and self.r.random() < 0.5:
            family += " " + self.family()[0]
            more = more + ["two-surnames"]
        if slot == "S":
            return Value([(family, "family")], ["surname-only"] + more, "family")
        tags = tags + more
        if self.country == "US" and self.r.random() < 0.12:
            given += f" {self.pick(string.ascii_uppercase)}."
            tags.append("initial")
        order = self.r.random()
        if table and order < 0.25:
            return Value(
                [(family, "family"), (", ", None), (given, "given")], tags + ["surname-first", "comma"], "full"
            )
        if order < 0.25:
            return Value([(family, "family"), (" ", None), (given, "given")], tags + ["surname-first"], "full")
        return Value([(given, "given"), (" ", None), (family, "family")], tags + ["full"], "full")

    def town(self):
        """(town, postcode, tags): real towns, except the ones Faker composes for GB, US and FR."""
        region = self.pick(self.regions)
        share = {"IT": (40, 0, 60), "DE": (40, 0, 60), "ES": (60, 40, 0)}.get(self.country, (50, 32, 18))
        kind = self.weighted((("material", share[0]), ("geo", share[1]), ("faker", share[2])))
        state = lambda: ", " + self.f.state_abbr() if self.country == "US" else ""
        if kind == "material":
            town, code = self.pick(region["cities"].split("|")).split(":")
            code = "".join(
                self.pick(string.digits) if c == "#" else self.pick("ABDEFGHJLNPQRSTUWXYZ") if c == "?" else c
                for c in code
            )
        elif kind == "geo":
            town, code = self.pick(self.towns) + state(), self.f.postcode()
        elif self.country == "IT":
            code, town = self.half_word(self.f.postcode_city_province).split(", ", 1)
        else:
            town, code = self.half_word(self.f.city) + state(), self.f.postcode()
        if self.country == "US" and self.r.random() < 0.1:
            code += self.f.numerify("-####")
        return town, code, [] if kind != "faker" or self.country in ("IT", "DE") else ["composed-town"]

    def address(self, lines=False):
        region = self.pick(self.regions)
        if self.r.random() < 0.5:
            street = self.half_word(self.f.street_name).strip()
        else:
            street = self.pick(region["streets"].split("|"))
        tags = []
        if self.r.random() < 0.25:
            for pair in region["abbrev"].split("|"):
                long, short = pair.split("=")
                changed = re.sub(long if long.lower() == "straße" else rf"\b{long}\b", short, street, count=1)
                if changed != street:
                    street, tags = changed, ["abbrev"]
                    break
        town, code, more = self.town()
        number = re.sub(r"\{n\}", lambda _: str(self.r.randint(1, 180)), self.pick(region["numbers"].split("|")))
        layout = self.pick(region["layouts"].split("|"))
        if lines:
            layout, tags = {"GB": "{n} {s}\n{c}\n{z}", "US": "{n} {s}\n{c} {z}", "FR": "{n} {s}\n{z} {c}"}.get(
                self.country, "{s} {n}\n{z} {c}"
            ), tags + ["lines"]
        values = {"s": (street, "street"), "n": (number, "number"), "z": (code, "postcode"), "c": (town, "city")}
        pieces = [
            values[x[1]] if re.fullmatch(r"\{[snzc]\}", x) else (x, None)
            for x in re.split(r"(\{[snzc]\})", layout)
            if x
        ]
        found = {part for _, part in pieces}
        tags += more + [f"no-{x}" for x in ("number", "postcode", "city") if x not in found]
        return Value(pieces, tags, "street-only" if not found & {"city", "postcode"} else "full")

    def place(self, code=None):
        code = code or "city"
        if code == "city":
            town, _, more = self.town()
            return self.one(re.sub(r"(, [A-Z]{2}| \([A-Z]{2}\))$", "", town), "city", ["city-alone"] + more)
        draw = {
            "region": {"GB": "county", "US": "state", "ES": "autonomous_community"}.get(
                self.country, "state" if self.country == "DE" else "region"
            ),
            "country": "country",
        }[code]
        name = self.until("name of a place", getattr(self.f, draw), lambda x: len(x) < 25 and "(" not in x)
        return self.one(name, code, [code])

    @staticmethod
    def one(text, code, tags=(), optional=False):
        return Value([(text, None)], list(tags), code, optional)

    # --- fixed shapes: codes of each country --------------------------------------------------------------------------

    def common(self):
        cards = (("visa16", 45), ("mastercard", 38), ("amex", 10), ("discover", 3), ("jcb16", 2), ("diners", 2))
        card = lambda: self.f.credit_card_number(card_type=self.weighted(cards))
        card_writes = (
            ("groups", 50, self.card_groups()),
            ("compact", 38, compact),
            ("dashes", 9, self.card_groups("-")),
            ("dots", 1, self.card_groups(".")),
            ("nbsp", 2, self.card_groups("\u00a0")),
        )
        foreign = lambda: self.pick(self.others).iban()
        return {
            "card": {"card": Code(100, card, luhn.is_valid, card_writes)},
            "phone": {"phone": Code(100, self.phone, self.dialled)},
            "foreign_iban": Code(8, foreign, iban.is_valid, FOURS),
            "vin": Code(22, self.f.vin, None, (("compact", 1, same),)),
            "imei": Code(5, self.fill("35############%"), imei.is_valid, SPACED(2, 6, 6, 1)),
        }

    @staticmethod
    def card_groups(sep=" "):
        return lambda s: groups([4, 6, 5] if len(s) == 15 else [4, 6, 4] if len(s) == 14 else [4], sep)(s)

    def it(self):
        iban_it = FOURS + (("national", 8, lambda s: " ".join((s[:2], s[2:4], s[4], s[5:10], s[10:15], s[15:]))),)
        bare = lambda s: compact(s)[2:]
        plate = self.no_letters("IOQU", self.f.license_plate, "plate")
        return {
            "tax_code": {
                "cf": Code(
                    100,
                    self.f.ssn,
                    codicefiscale.is_valid,
                    (
                        ("compact", 70, same),
                        ("lower", 14, str.lower),
                        ("groups", 9, groups([3, 3, 5, 5])),
                        ("groups-4", 4, groups([6, 5, 5])),
                        ("dashes", 3, groups([3, 3, 5, 5], "-")),
                    ),
                )
            },
            "vat": {
                "vat": Code(
                    100,
                    self.f.vat_id,
                    iva.is_valid,
                    (
                        ("no-prefix", 60, bare),
                        ("prefix", 30, same),
                        ("prefix-space", 7, lambda s: "IT " + s[2:]),
                        ("groups", 3, lambda s: groups([3, 3, 3, 2])(s[2:])),
                    ),
                )
            },
            "identity_document": {
                "cie": Code(35, self.f.cie, None, SPACED(2, 5, 2)),
                "id_card": Code(20, self.fill("A?#######"), None, SPACED(2, 7)),
                "passport": Code(20, self.f.passport_number, None, SPACED(2, 7)),
                "licence": Code(25, self.licence_it, None, DIGITS),
            },
            "bank_account": {"iban": Code(92, self.f.iban, iban.is_valid, iban_it)},
            "vehicle": {"plate": Code(78, plate, None, SPACED(2, 3, 2) + (("lower", 12, str.lower),))},
        }

    def licence_it(self):
        return self.f.bothify(
            "U1?##?###?" if self.r.random() < 0.65 else self.pick("MI RM TO NA BA FI BO VE PA GE".split()) + "#######?",
            letters="ABCDEFGHLMNPRSTVWXYZ",
        )

    def no_letters(self, bad, draw, name):
        return lambda: self.until(name, draw, lambda s: not set(s) & set(bad))

    def gb(self):
        nino = lambda: self.until(
            "nino",
            self.fill("??######"),
            lambda s: not (
                set(s[:2]) & set("DFIQUV") or s[1] == "O" or s[:2] in ("BG", "GB", "KN", "NK", "NT", "TN", "ZZ")
            ),
        ) + self.pick("ABCD")
        plate = lambda: self.until(
            "plate",
            self.f.license_plate,
            lambda s: not set(s[:2]) & set("IQZ")
            and not set(s[-3:]) & set("IQ")
            and (2 <= int(s[2:4]) <= 26 or 51 <= int(s[2:4]) <= 76),
        )
        number = self.fill("########")
        return {
            "tax_code": {
                "nino": Code(
                    60,
                    nino,
                    None,
                    (
                        ("groups", 50, groups([2, 2, 2, 2, 1])),
                        ("compact", 45, same),
                        ("dashes", 5, groups([2, 2, 2, 2, 1], "-")),
                    ),
                ),
                "utr": Code(
                    40, self.fill("##########"), utr.is_valid, (("compact", 60, same), ("groups", 40, groups([5])))
                ),
            },
            "vat": {
                "vat": Code(
                    100,
                    self.f.vat_id,
                    gb_vat.is_valid,
                    (
                        ("as-drawn", 45, same),
                        ("compact", 40, compact),
                        ("no-prefix", 15, lambda s: s if s[2:4] in ("GD", "HA") else s[2:]),
                    ),
                )
            },
            "identity_document": {
                "passport": Code(
                    35, lambda: self.until("passport", self.f.passport_number, str.isdigit), None, SPACED(3)
                ),
                "licence": Code(
                    35, self.licence_gb, None, (("compact", 60, same), ("groups", 40, groups([5, 6, 3, 2])))
                ),
                "nhs": Code(30, self.fill("##########"), nhs.is_valid, SPACED(3, 3, 4)),
            },
            "bank_account": {
                "iban": Code(42, self.f.iban, iban.is_valid, FOURS),
                "account_number": Code(30, number, None, (("compact", 85, same), ("groups", 15, groups([4])))),
                "sort_account": Code(
                    20,
                    lambda: self.f.numerify("##-##-## ########"),
                    None,
                    (
                        ("dashes", 60, same),
                        ("compact", 25, lambda s: s.replace("-", "")),
                        ("spaces", 15, lambda s: s.replace("-", " ")),
                    ),
                ),
            },
            "vehicle": {
                "plate": Code(
                    78,
                    plate,
                    None,
                    (
                        ("groups", 50, groups([4, 3])),
                        ("compact", 38, compact),
                        ("lower", 12, lambda s: compact(s).lower()),
                    ),
                )
            },
        }

    def licence_gb(self):
        """Surname, birth date and initials in the order of the DVLA; the last three characters are drawn."""
        d, surname = self.day(1945, 2007), slug(self.family()[0]).upper()
        women = 5 if self.r.random() < 0.5 else 0
        return (
            f"{surname:9<5}"[:5]
            + f"{d:%y}"[0]
            + str(d.month // 10 + women)
            + str(d.month % 10)
            + f"{d:%d}"
            + f"{d:%y}"[1]
            + self.f.bothify("?9#??" if self.r.random() < 0.4 else "??#??", letters=string.ascii_uppercase)
        )

    def us(self):
        licence = lambda: self.weighted(
            (
                (self.f.bothify("?#######").upper(), 40),
                (self.f.numerify("########"), 20),
                (self.f.numerify("#########"), 20),
                (self.f.bothify("?###-####-####").upper(), 20),
            )
        )
        plate = lambda: self.until(
            "plate", self.f.license_plate, lambda s: "•" not in s and re.search("[A-Z]", s) and len(compact(s)) > 4
        )
        return {
            "tax_code": {
                "ssn": Code(
                    60,
                    self.f.ssn,
                    ssn.is_valid,
                    (("dashes", 74, same), ("compact", 14, compact), ("spaces", 12, lambda s: s.replace("-", " "))),
                ),
                "itin": Code(15, self.f.itin, itin.is_valid, (("dashes", 85, same), ("compact", 15, compact))),
                "ein": Code(25, self.f.ein, ein.is_valid, (("dashes", 85, same), ("compact", 15, compact))),
            },
            "identity_document": {
                "passport": Code(35, self.f.passport_number, None, DIGITS),
                "licence": Code(40, licence, None, AS_IS),
                "medicare": Code(
                    25, self.medicare, None, (("dashes", 60, groups([4, 3, 4], "-")), ("compact", 40, same))
                ),
            },
            "bank_account": {
                "account_number": Code(
                    92,
                    self.fill("%#########", "%###########", "%########", "%#######"),
                    None,
                    (("compact", 88, same), ("groups", 7, groups([4])), ("dashes", 5, groups([4], "-"))),
                )
            },
            "vehicle": {
                "plate": Code(
                    78, plate, None, (("as-drawn", 80, same), ("compact", 10, compact), ("lower", 10, str.lower))
                )
            },
        }

    def medicare(self):
        """Position by position, as the public description of the Medicare beneficiary identifier says."""
        letters = "ACDEFGHJKMNPQRTUVWXY"
        kinds = {"C": "123456789", "A": letters, "N": string.digits, "X": letters + string.digits}
        return "".join(self.pick(kinds[k]) for k in "CAXNAXNAANN")

    def fr(self):
        plate = lambda: self.until(
            "plate",
            self.f.license_plate,
            lambda s: not set(s) & set("IOU") and "SS" not in s and (s[0].isalpha() or 1 <= int(s[-2:]) <= 95),
        )
        nir_groups = groups([1, 2, 2, 2, 3, 3, 2])
        return {
            "tax_code": {
                "spi": Code(
                    55,
                    self.fill("0############", "1############", "2############", "3############"),
                    fr_nif.is_valid,
                    (("compact", 60, same), ("groups", 40, groups([2, 2, 3, 3, 3]))),
                ),
                "siren": Code(25, self.f.siren, siren.is_valid, (("groups", 55, same), ("compact", 45, compact))),
                "siret": Code(20, self.f.siret, siret.is_valid, (("groups", 55, same), ("compact", 45, compact))),
            },
            "vat": {
                "vat": Code(
                    100,
                    self.f.company_vat,
                    tva.is_valid,
                    (
                        ("groups", 35, same),
                        ("compact", 50, compact),
                        ("prefix", 15, lambda s: compact(s)[:4] + " " + compact(s)[4:]),
                    ),
                )
            },
            "identity_document": {
                "cni": Code(
                    18, self.fill("?#?#??#?#", "??##?#??#", "?##?#?##?", letters="CFGHJKLMNPRTVWXYZ"), None, DIGITS
                ),
                "cni_old": Code(
                    14,
                    lambda: self.f.numerify("%s%02d%s" % (self.pick(["0#", "1#"]), self.r.randint(1, 12), "########")),
                    None,
                    DIGITS,
                ),
                "passport": Code(20, self.fill("##??#####", letters="ACDEFHKLPRTVXY"), None, SPACED(2, 2, 5)),
                "licence": Code(13, self.fill("############"), None, DIGITS),
                "nir": Code(
                    35,
                    self.f.ssn,
                    nir.is_valid,
                    (
                        ("groups", 55, nir_groups),
                        ("compact", 40, same),
                        ("key-apart", 5, lambda s: s[:13] + " " + s[13:]),
                    ),
                ),
            },
            "bank_account": {"iban": Code(92, self.f.iban, iban.is_valid, FOURS)},
            "vehicle": {
                "plate": Code(
                    78,
                    plate,
                    None,
                    (
                        ("dashes", 60, same),
                        ("compact", 16, compact),
                        ("spaces", 14, lambda s: s.replace("-", " ")),
                        ("lower", 10, str.lower),
                    ),
                )
            },
        }

    def de(self):
        letters = "CFGHJKLMNPRTVWXYZ"
        tax_number = self.fill("##/###/#####", "###/###/#####", "### ### #####", "## ### #####", "###/####/####")
        stnr_ok = lambda s: stnr.is_valid(compact(s))
        serial = lambda first: lambda: self.pick(first) + "".join(self.r.choices(letters + string.digits * 2, k=8))
        return {
            "tax_code": {
                "idnr": Code(
                    60,
                    self.fill("%##########"),
                    idnr.is_valid,
                    (("compact", 50, same), ("groups", 50, groups([2, 3, 3, 3]))),
                ),
                "stnr": Code(40, tax_number, stnr_ok, AS_IS),
            },
            "vat": {
                "vat": Code(
                    100,
                    self.f.vat_id,
                    de_vat.is_valid,
                    (
                        ("compact", 68, same),
                        ("prefix", 22, lambda s: "DE " + s[2:]),
                        ("groups", 10, lambda s: "DE " + groups([3])(s[2:])),
                    ),
                )
            },
            "identity_document": {
                "perso": Code(30, serial("LMNPRTVWXY"), None, DIGITS),
                "passport": Code(15, serial("CFGHJK"), None, DIGITS),
                "licence": Code(15, self.fill("?###???##??", letters="ABCDEFGHIKLMNPRSTXZ"), None, DIGITS),
                "rvnr": Code(
                    20,
                    lambda: self.f.rvnr(self.day(1945, 2007)),
                    None,
                    (("compact", 45, same), ("groups", 55, groups([2, 6, 1, 3]))),
                ),
                "kvnr": Code(20, lambda: self.f.kvnr()[:10], None, SPACED(4, 3, 3)),
            },
            "bank_account": {"iban": Code(92, self.f.iban, iban.is_valid, FOURS)},
            "vehicle": {
                "plate": Code(
                    78,
                    self.f.license_plate,
                    None,
                    (
                        ("dash-space", 40, lambda s: s.replace("-", " ", 2).replace(" ", "-", 1)),
                        ("spaces", 30, lambda s: s.replace("-", " ")),
                        ("dashes", 15, same),
                        ("compact", 8, compact),
                        ("lower", 7, lambda s: s.replace("-", " ").lower()),
                    ),
                )
            },
        }

    def es(self):
        id_writes = (
            ("compact", 62, same),
            ("dash", 20, lambda s: s[:-1] + "-" + s[-1]),
            ("space", 8, lambda s: s[:-1] + " " + s[-1]),
            (
                "dots",
                10,
                lambda s: f"{s[:2]}.{s[2:5]}.{s[5:8]}-{s[8]}" if s[0].isdigit() else f"{s[0]}-{s[1:8]}-{s[8]}",
            ),
        )
        cif_writes = (("compact", 80, same), ("dash", 20, lambda s: s[0] + "-" + s[1:]))
        company = self.f.cif
        vat = lambda: "ES" + (company() if self.r.random() < 0.7 else self.f.nif())
        plate = lambda: self.f.license_plate_unified() if self.r.random() < 0.85 else self.f.license_plate_by_province()
        return {
            "tax_code": {
                "nif": Code(60, self.f.nif, dni.is_valid, id_writes),
                "cif": Code(40, company, cif.is_valid, cif_writes),
            },
            "vat": {
                "vat": Code(
                    100,
                    vat,
                    lambda s: cif.is_valid(s[2:]) or dni.is_valid(s[2:]),
                    (
                        ("compact", 70, same),
                        ("prefix-space", 20, lambda s: "ES " + s[2:]),
                        ("prefix-dash", 10, lambda s: "ES-" + s[2:]),
                    ),
                )
            },
            "identity_document": {
                "dni": Code(45, self.f.nif, dni.is_valid, id_writes),
                "nie": Code(25, self.f.nie, nie.is_valid, id_writes),
                "passport": Code(12, self.fill("P??######", "???######"), None, DIGITS),
                "nuss": Code(
                    18,
                    self.f.nuss,
                    None,
                    (("compact", 45, same), ("groups", 30, groups([2, 8, 2])), ("slashes", 25, groups([2, 8, 2], "/"))),
                ),
            },
            "bank_account": {
                "iban": Code(78, self.f.iban, iban.is_valid, FOURS),
                "ccc": Code(
                    14,
                    self.f.bban,
                    ccc.is_valid,
                    (
                        ("groups", 60, groups([4, 4, 2, 10])),
                        ("compact", 25, same),
                        ("dashes", 15, groups([4, 4, 2, 10], "-")),
                    ),
                ),
            },
            "vehicle": {
                "plate": Code(
                    78,
                    plate,
                    None,
                    (
                        ("spaces", 50, same),
                        ("compact", 30, compact),
                        ("dashes", 10, lambda s: s.replace(" ", "-")),
                        ("lower", 10, lambda s: compact(s).lower()),
                    ),
                )
            },
        }

    # --- phones -------------------------------------------------------------------------------------------------------

    def dialled(self, digits):
        """A number that the public numbering plan of the country knows (phonenumbers), without extension."""
        try:
            return phonenumbers.is_valid_number(phonenumbers.parse(digits, self.country))
        except phonenumbers.NumberParseException:
            return False

    def phone(self):
        """National digits. Faker's own numbers where it makes real ones, its `numerify` where it does not."""
        c, x = self.country, self.r.random()
        if c == "GB":  # Faker has ten landline ranges, and only the mobile range reserved for films
            raw = (
                self.f.phone_number()
                if x < 0.25
                else self.f.numerify("07#########" if x < 0.75 else "01#########" if x < 0.9 else "020########")
            )
        elif c == "DE":  # Faker draws the mobile prefixes one time in fifty
            raw = (
                self.f.numerify(self.pick(["015#########", "016########", "017########"]))
                if x < 0.5
                else (
                    self.f.numerify(self.pick(["030#######", "040#######", "089########", "0221#######"]))
                    if x < 0.65
                    else self.f.phone_number()
                )
            )
        elif c == "US":
            raw = self.f.basic_phone_number()
        else:
            raw = self.f.phone_number()
        digits = re.sub(r"\(0\)", "", raw)
        digits = re.sub(r"\D", "", digits)
        prefix = {"IT": "39", "GB": "44", "FR": "33", "DE": "49", "ES": "34", "US": "1"}[c]
        if raw.startswith("+"):
            digits = digits[len(prefix) :]
        if c in ("GB", "FR", "DE") and not digits.startswith("0"):
            digits = "0" + digits
        return digits

    def phone_parts(self, d):
        """(area or operator, rest)"""
        c = self.country
        if c == "IT":
            n = 3 if d[0] == "3" else 2 if d[1] in "26" else 3 if d[2] in "0159" else 4
        elif c == "GB":
            n = 5 if d[1] == "7" else 3 if d[1] == "2" else 4 if d[2] == "1" or d[3] == "1" else 5
        elif c == "DE":
            n = (
                (5 if d[1:3] == "15" else 4)
                if d[1] == "1"
                else 3 if d[:3] in ("030", "040", "069", "089") else 4 if d[:4] == "0221" else 5
            )
        else:
            n = {"US": 3, "FR": 2, "ES": 3}[c]
        return d[:n], d[n:]

    def write_phone(self, d):
        """The writings that people of the country use: (text, name of the writing)."""
        a, b = self.phone_parts(d)
        c = self.country
        pairs = lambda s, sep=" ": sep.join(
            re.findall("..?", s) if len(s) % 2 == 0 else [s[:3]] + re.findall("..", s[3:])
        )
        abroad = self.r.random() < 0.33
        plus = {"IT": "39", "GB": "44", "FR": "33", "DE": "49", "ES": "34", "US": "1"}[c]
        if c == "US":
            x, y = b[:3], b[3:]
            forms = [
                (f"({a}) {x}-{y}", "brackets", 30),
                (f"{a}-{x}-{y}", "dashes", 30),
                (f"{a}.{x}.{y}", "dots", 8),
                (f"{a} {x} {y}", "spaces", 10),
                (d, "compact", 14),
                (f"({a}){x}-{y}", "brackets-tight", 4),
                (f"{a}-{x}-{y} ext. {self.f.numerify('###')}", "extension", 4),
            ]
            if abroad:
                forms = [
                    (f"+1 {a}-{x}-{y}", "plus", 30),
                    (f"+1 ({a}) {x}-{y}", "plus", 25),
                    (f"+1{d}", "plus-compact", 25),
                    (f"1-{a}-{x}-{y}", "one", 15),
                    (f"+1 {a} {x} {y}", "plus", 5),
                ]
        else:
            if c == "FR":
                body, tight = pairs(d), d
                forms = [
                    (body, "spaces", 50),
                    (d, "compact", 25),
                    (pairs(d, "."), "dots", 18),
                    (pairs(d, "-"), "dashes", 7),
                ]
            elif c == "ES":
                threes = f"{a} {b[:3]} {b[3:]}"
                forms = [
                    (threes, "spaces", 38),
                    (f"{a} {pairs(b)}", "spaces", 24),
                    (d, "compact", 28),
                    (threes.replace(" ", "-"), "dashes", 5),
                    (f"{a}.{b[:3]}.{b[3:]}", "dots", 5),
                ]
            elif c == "GB":
                mid = f"{b[:3]} {b[3:]}" if len(b) <= 7 else f"{b[:4]} {b[4:]}"
                forms = [
                    (f"{a} {b}", "spaces", 34),
                    (f"{a} {mid}", "spaces", 26),
                    (d, "compact", 26),
                    (f"({a}) {mid}", "brackets", 8),
                    (f"{a}-{mid.replace(' ', '-')}", "dashes", 6),
                ]
            elif c == "DE":
                forms = [
                    (f"{a} {b}", "spaces", 30),
                    (f"{a}/{b}", "slash", 24),
                    (d, "compact", 18),
                    (f"{a}-{b}", "dashes", 10),
                    (f"({a}) {b}", "brackets", 6),
                    (f"{a} {pairs(b)}", "pairs", 12),
                ]
            else:
                mid = f"{b[:3]} {b[3:]}"
                forms = [
                    (f"{a} {b}", "spaces", 26),
                    (f"{a} {mid}", "spaces", 22),
                    (d, "compact", 30),
                    (f"{a}-{b}", "dashes", 8),
                    (f"{a}/{b}", "slash", 5),
                    (f"{a}.{b}", "dots", 4),
                    (f"{a} {pairs(b)}", "pairs", 5),
                ]
            if abroad:
                text, name = self.weighted([((t, n), w) for t, n, w in forms if n not in ("brackets", "slash")])
                short = text if c in ("IT", "ES") else text[1:]
                start = self.weighted(
                    (
                        (f"+{plus} ", 62),
                        (f"+{plus}", 18),
                        (f"00{plus} ", 12),
                        (f"+{plus} (0)" if c in ("GB", "FR", "DE") else f"(+{plus}) ", 8),
                    )
                )
                if not start.endswith((" ", ")")):
                    return start + re.sub(r"\D", "", short), "abroad-compact"
                return start + short, "abroad-" + name
        return self.weighted([((t, n), w) for t, n, w in forms])

    # --- dates --------------------------------------------------------------------------------------------------------

    def day(self, first, last):
        a = date(first, 1, 1)
        return a + timedelta(days=self.r.randrange((date(last, 12, 31) - a).days + 1))

    def write_date(self, d, year=True):
        month = MONTHS[self.lang].split()[d.month - 1]
        n, y = d.day, d.year
        us = self.country == "US"
        a, b = (d.month, n) if us else (n, d.month)
        words = {
            "it": f"{n if n > 1 else '1°'} {month}",
            "fr": f"{n if n > 1 else '1er'} {month}",
            "de": f"{n}. {month}",
            "es": f"{n} de {month}",
            "en": f"{month} {n}" if us else f"{n} {month}",
        }[self.lang]
        full = {"es": f"{words} de {y}", "en": f"{words}, {y}" if us else f"{words} {y}"}.get(self.lang, f"{words} {y}")
        if not year:
            short = f"{a}.{b}." if self.lang == "de" else f"{a:02}/{b:02}"
            return self.weighted((((words, "words-no-year"), 65), ((short, "numbers-no-year"), 35)))
        numbers = f"{a:02}.{b:02}.{y}" if self.lang == "de" else f"{a:02}/{b:02}/{y}"
        forms = [
            ((numbers, "numbers"), 36),
            ((full, "words"), 32),
            ((f"{y}-{d.month:02}-{n:02}", "iso"), 8),
            ((f"{a}.{b}.{y % 100:02}" if self.lang == "de" else f"{a}/{b}/{y % 100:02}", "short-year"), 9),
            ((f"{a:02}-{b:02}-{y}", "dashes"), 8 if self.lang != "de" else 2),
            ((f"{a:02}.{b:02}.{y}", "dots"), 5 if self.lang != "en" else 1),
        ]
        if self.lang == "en":
            end = "th" if 10 < n < 14 else {1: "st", 2: "nd", 3: "rd"}.get(n % 10, "th")
            forms.append(((f"{month} {n}{end}, {y}" if us else f"{n}{end} {month} {y}", "words-ordinal"), 9))
            forms.append(((f"{month[:3]} {n}, {y}" if us else f"{n} {month[:3]} {y}", "words-short"), 7))
        return self.weighted(forms)

    # --- the rest -----------------------------------------------------------------------------------------------------

    def organization(self):
        x = self.r.random()
        fill = lambda s: re.sub(
            r"\{([GSC])\}",
            lambda m: {
                "G": lambda: self.given("faker")[0],
                "S": lambda: self.half_word(self.f.last_name),
                "C": lambda: self.place("city").pieces[0][0],
            }[m[1]](),
            s,
        )
        if x < 0.3:
            return self.one(fill(self.pick(self.texts["orgs"])), "named-after-person", ["named-after-person"])
        if x < 0.47:
            return self.one(fill(self.pick(self.texts["public"])), "public", ["public"])
        # A bare surname (common in the French provider) cannot be told from a person: it is not used
        name = self.until("company", self.f.company, lambda s: re.search(r"[ ,&-]", s))
        return self.one(name, "company", ["named-after-person"] if self.lang in ("it", "en", "de", "fr") else [])

    def email(self):
        # Faker's free and company domains mostly; one in eight on a domain reserved for examples
        draw = self.weighted(
            ((self.f.ascii_free_email, 52), (self.f.ascii_company_email, 36), (self.f.ascii_safe_email, 12))
        )
        value = draw()
        if self.r.random() < 0.3:
            value = f"{self.login()}@{value.split('@')[1]}"
        kind = {self.f.ascii_free_email: "free", self.f.ascii_company_email: "company"}.get(draw, "example")
        return self.one(value, "email", ["domain-" + kind])

    def login(self):
        """A username made of an invented name, as companies make them."""
        a, b = slug(self.half_word(self.f.first_name)), slug(self.half_word(self.f.last_name))
        return self.pick(
            (
                f"{a}.{b}",
                f"{a[0]}.{b}",
                f"{b}.{a}",
                f"{a[0]}{b}",
                f"{a}_{b}",
                f"{b}{a[0]}",
                f"{a}.{b}{self.r.randint(1, 99)}",
            )
        )

    def account(self, code=None):
        code = code or self.weighted((("username", 68), ("handle", 8), ("customer", 24)))
        if code == "customer":
            return self.one(
                self.f.bothify(
                    self.pick(("########", "#######", "C-######", "######", "????-####", "##########"))
                ).upper(),
                code,
            )
        like = self.r.random() < 0.4
        value = self.login() if like else self.f.user_name()
        return self.one("@" + value if code == "handle" else value, code, ["name-like"] if like else [])

    def secret(self, code=None):
        code = code or self.weighted((("password", 58), ("api_key", 30), ("pin", 12)))
        chars = string.ascii_letters + string.digits
        some = lambda n, among=chars: "".join(self.r.choices(among, k=n))
        if code == "pin":
            return self.one(self.f.numerify(self.weighted((("####", 75), ("#####", 15), ("######", 10)))), code)
        if code == "password":
            if self.r.random() < 0.45:
                return self.one(self.f.password(length=self.r.randint(8, 16)), code, ["random"])
            word = self.pick(
                (slug(self.given("faker")[0]).capitalize(), slug(self.half_word(self.f.last_name)), self.f.word())
            )
            return self.one(
                plain(word).replace(" ", "")
                + self.pick(("", "_", ".", "-"))
                + str(self.pick((self.r.randint(1950, 2026), self.r.randint(1, 99), 123)))
                + self.pick(("", "!", "?", "!!", "#")),
                code,
                ["human"],
            )
        # Shapes of the keys of well-known services, put together only here
        shape = self.weighted(
            (("hex", 30), ("uuid", 10), ("sk", 20), ("cloud", 10), ("forge", 12), ("jwt", 8), ("random", 10))
        )
        value = {
            "hex": lambda: some(self.pick((32, 40, 64)), "0123456789abcdef"),
            "uuid": lambda: str(self.f.uuid4()),
            "sk": lambda: self.pick(("sk", "pk", "rk"))
            + self.pick(("_live_", "_test_", "-"))
            + some(self.pick((24, 32, 48))),
            "cloud": lambda: "AK" + "IA" + some(16, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"),
            "forge": lambda: self.pick(("ghp", "gho", "glpat")) + self.pick("_-") + some(36),
            "jwt": lambda: "ey" + "J" + some(33) + "." + "eyJ" + some(60) + "." + some(43),
            "random": lambda: some(self.pick((22, 32, 43))),
        }[shape]()
        return self.one(value, code, ["shape-" + shape])

    def network_address(self, code=None):
        code = code or self.weighted((("ipv4", 55), ("ipv6", 18), ("mac", 20), ("imei", 7)))
        if code == "ipv4":
            private = self.r.random() < 0.4
            return self.one(
                self.f.ipv4_private() if private else self.f.ipv4_public(), code, ["private"] if private else []
            )
        if code == "ipv6":
            value = ipaddress.IPv6Address(self.f.ipv6())
            kind = self.weighted((("full", 45), ("short", 40), ("link-local", 15)))
            if kind != "full":  # real addresses have runs of zeros, Faker's have none
                n = int(value)
                n = (0xFE80 << 112 if kind == "link-local" else 0x2A00 << 112 | n >> 64 & 0xFFFFFFFFFFFF << 64) | n & (
                    0xFFFFFFFFFFFFFFFF if kind == "link-local" else 0xFFFF
                )
                value = ipaddress.IPv6Address(n)
            return self.one(str(value), code, [kind])
        if code == "mac":
            mac = self.f.mac_address()
            text, name = self.weighted(
                (
                    ((mac, "colons"), 50),
                    ((mac.upper(), "colons-upper"), 20),
                    ((mac.replace(":", "-").upper(), "dashes"), 22),
                    ((groups([4], ".")(mac.replace(":", "")), "dots"), 8),
                )
            )
            return self.one(text, code, ["written:" + name])
        return self.fixed("network_address", "imei", self.codes["imei"], typo=0)

    def url(self):
        kind = self.weighted((("site", 25), ("page", 30), ("no-scheme", 20), ("profile", 13), ("query", 12)))
        site = self.f.url()
        host = site.split("//")[1].strip("/")
        value = {
            "site": lambda: site if self.r.random() < 0.5 else site.rstrip("/"),
            "page": self.f.uri,
            "no-scheme": lambda: (host if host.startswith("www.") else "www." + host)
            + self.pick(("", "", "/" + self.f.uri_path())),
            "profile": lambda: site + self.pick(("user/", "profile/", "in/", "u/")) + self.login().replace(".", "-"),
            "query": lambda: site
            + self.f.uri_path()
            + "?id="
            + self.f.numerify("#####")
            + self.pick(("", "&lang=" + self.lang, "&ref=mail")),
        }[kind]()
        return self.one(value, kind, [kind])

    def point(self):
        lat, lon = self.f.local_latlng(self.country, coords_only=True)
        jitter = lambda x: float(x) + self.r.uniform(-0.2, 0.2)
        return jitter(lat), jitter(lon)

    def coordinates(self, code=None):
        lat, lon = self.point()
        if code:
            return self.one(f"{lat if code == 'lat' else lon:.6f}", code)
        n = self.pick((4, 4, 5, 6))

        def dms(v, sides, spaced):
            s = round(abs(v) * 3600, 1)
            gap = " " if spaced else ""
            return f"{int(s // 3600)}°{gap}{int(s % 3600 // 60):02}'{gap}{s % 60:04.1f}\"{gap}{sides[v < 0]}"

        east = "O" if self.lang in ("it", "fr", "es") else "W"
        spaced = self.r.random() < 0.4
        forms = (
            (f"{lat:.{n}f}, {lon:.{n}f}", "decimal", 50),
            (f"{lat:.{n}f},{lon:.{n}f}", "decimal-tight", 15),
            (f"{abs(lat):.4f}° N, {abs(lon):.4f}° {'E' if lon >= 0 else east}", "degrees", 12),
            (f"{lat:.{n}f} {lon:.{n}f}", "decimal-space", 6),
            (f"{dms(lat, 'NS', spaced)} {dms(lon, 'E' + east, spaced)}", "dms", 17),
        )
        text, name = self.weighted([((t, k), w) for t, k, w in forms])
        return self.one(text, "point", ["written:" + name])

    # --- drawing by kind ----------------------------------------------------------------------------------------------

    def typo(self, text, digits_only=False):
        """One slip of a finger on a letter or digit, never the first one: (text, name of the slip)."""
        spots = [i for i, c in enumerate(text) if c.isalnum() and c.isascii()]
        for _ in range(200):
            slip = self.weighted((("digit", 50), ("swap", 20), ("missing", 12), ("extra", 8), ("lookalike", 10)))
            i = self.pick(spots[1:])
            c = text[i]
            if slip == "digit" and c.isdigit():
                return text[:i] + self.pick([d for d in string.digits if d != c]) + text[i + 1 :], slip
            if slip == "swap" and i + 1 < len(text) and text[i + 1].isalnum() and text[i + 1] != c:
                return text[:i] + text[i + 1] + c + text[i + 2 :], slip
            if slip == "missing":
                return text[:i] + text[i + 1 :], slip
            if slip == "extra":
                return text[:i] + c + text[i:], slip
            twins = {"0": "O", "O": "0", "1": "I", "I": "1", "5": "S", "S": "5", "8": "B", "B": "8"}
            if slip == "lookalike" and not digits_only and c in twins:
                return text[:i] + twins[c] + text[i + 1 :], slip
        raise RuntimeError(text)

    def fixed(self, kind, name, code, typo=0.13):
        value = self.until(name, code.draw, code.check) if code.check else code.draw()
        if kind == "phone":
            text, writing = self.write_phone(value)
        else:
            _, writing, write = self.pick_writing(code.write)
            text = write(value)
        tags = ["written:" + writing]
        if (code.check or name == "phone") and self.r.random() < typo:
            for _ in range(100):
                wrong, slip = self.typo(text, digits_only=kind in ("phone", "card"))
                if kind == "phone" or not code.check(compact(wrong)):
                    text, tags = wrong, tags + ["mistyped", "mistyped:" + slip]
                    break
        return self.one(text, name, tags)

    def pick_writing(self, writes):
        name, weight, write = self.r.choices(writes, [w[1] for w in writes])[0]
        return weight, name, write

    def options(self, kind):
        """The codes of a kind of fixed shape, by name."""
        codes = dict(self.codes[kind])
        if kind == "bank_account":
            codes["iban_foreign"] = self.codes["foreign_iban"]
        if kind == "vehicle":
            codes["vin"] = self.codes["vin"]
        return codes

    def code_of(self, kind):
        if kind in ("account", "secret"):
            return None
        codes = self.options(kind)
        return self.weighted([(name, c.weight) for name, c in codes.items()])

    def value(self, kind, code=None, table=False):
        """One value of a kind. `table` allows the writings that only structured text has."""
        if kind in ("tax_code", "vat", "identity_document", "bank_account", "card", "phone", "vehicle"):
            codes = self.options(kind)
            if code == "iban" and "iban" not in codes:  # the United States have none
                code = "iban_foreign"
            code = code or self.code_of(kind)
            return self.fixed(kind, code, codes[code])
        if kind in ("G", "S", "P", "person"):
            return self.person("P" if kind == "person" else kind, table)
        if kind in ("A", "address"):
            return self.address()
        if kind == "birth_date":
            text, name = self.write_date(self.day(1935, 2023))
            return self.one(text, "day", ["written:" + name])
        if kind == "date":
            text, name = self.write_date(self.day(2019, 2028), year=table or self.r.random() < 0.62)
            return self.one(text, "day", ["written:" + name])
        if kind in ("place", "account", "secret", "network_address", "coordinates"):
            return getattr(self, kind)(code)
        return getattr(self, kind)()

    def optional(self, what):
        """Things that are close to a kind and that nobody should count for or against."""
        if what == "expiry":
            return "date", self.one(f"{self.r.randint(1, 12):02}/{self.r.randint(26, 32)}", "expiry", [], True)
        if what == "cvv":
            return "card", self.one(self.f.numerify("###"), "cvv", [], True)
        if what == "sort_code":
            return "bank_account", self.one(self.f.numerify("##-##-##"), "sort_code", [], True)
        if what == "routing":
            return "bank_account", self.one(self.f.aba(), "routing", [], True)
        return "birth_date", self.one(str(self.r.randint(18, 90)), "age", [], True)

    def harmless(self, what):
        n, pick, num = self.r.randint, self.pick, self.f.numerify
        if what == "amount":
            v = pick((n(5, 99), n(100, 999), n(1000, 9999), n(10000, 90000))) + pick((0, 0, 0.5, 0.9, n(1, 99) / 100))
            text = f"{v:,.2f}" if v % 1 or self.r.random() < 0.4 else f"{int(v):,}"
            if self.lang != "en":
                text = text.replace(",", "_").replace(".", ",").replace("_", " " if self.lang == "fr" else ".")
            sign = {"GB": "£", "US": "$"}.get(self.country, "€")
            return (
                sign + text
                if self.lang == "en"
                else pick((f"{text} €", f"{text} euro" if self.lang in ("it", "de") else f"{text} euros"))
            )
        if what == "time":
            h, m = n(7, 21), pick((0, 0, 15, 30, 45, n(0, 59)))
            if self.country == "US":
                return f"{(h - 1) % 12 + 1}:{m:02} {'AM' if h < 12 else 'PM'}"
            return f"{h}h{m:02}" if self.lang == "fr" else f"{h}:{m:02}" if self.r.random() < 0.8 else f"{h}.{m:02}"
        if what == "percent":
            v = pick((str(n(2, 90)), f"{n(1, 9)}.{n(1, 9)}"))
            return (v if self.lang == "en" else v.replace(".", ",")) + ("%" if self.lang in ("en", "it") else " %")
        if what in ("measure", "weight", "speed"):
            units = {"measure": ("cm", "m", "mm"), "weight": ("kg", "g"), "speed": ("km/h",)}
            if self.lang == "en":
                units = {
                    "measure": ("ft", "in") if self.country == "US" else ("cm", "m", "ft"),
                    "weight": ("lb", "oz") if self.country == "US" else ("kg", "g"),
                    "speed": ("mph",),
                }
            return f"{n(2, 250)} {pick(units[what])}"
        return {
            "order": lambda: num(pick(("#####", "######", "########", "##########", "###########", "4500######"))),
            "invoice": lambda: num(pick(("202%/####", "FT-202%-#####", "202%-###", "INV-#####", "####/A"))),
            "ticket": lambda: num(pick(("#######", "TK-#####", "INC000####", "#####"))),
            "product": lambda: self.f.bothify(
                pick(("??-####", "???###-?", "####.###", "??##?-##", "SKU-#####"))
            ).upper(),
            "version": lambda: (
                f"{n(0, 24)}.{n(0, 20)}.{n(0, 30)}" if self.r.random() < 0.7 else f"v{n(1, 9)}.{n(0, 12)}"
            ),
            "qty": lambda: str(n(2, 400)),
            "tracking": lambda: self.f.bothify(pick(("1Z######????????", "??#########??", "############"))).upper(),
            "uuid": lambda: str(self.f.uuid4()),
            "hash": lambda: "".join(self.r.choices("0123456789abcdef", k=pick((7, 8, 12)))),
            "ref": lambda: self.f.bothify(pick(("PRJ-####", "HR/###/2#", "??.###.##", "INT-####-?"))).upper(),
            "status": lambda: pick(self.texts["fields"]["statuses"]),
        }[what]()
