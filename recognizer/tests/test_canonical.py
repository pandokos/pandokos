"""T-2720: one value has one canonical form. The codes are made here: a value with a right check digit, of no one."""
import itertools
import string
import unittest
from importlib import import_module

from _fakes import MODULES
from modules import Modules

RULES = {r.name: r for r in Modules(MODULES).every}
# A code of each country: the rule, and the shape of an example; each ? is filled until the check accepts it.
CODES = {
    "IT": ("it_vat", "0000001001?", string.digits), "DE": ("de_ustid", "DE1000000??", string.digits),
    "ES": ("es_dni", "00000001?", string.ascii_uppercase), "FR": ("fr_siren", "00000001?", string.digits),
    "GB": ("gb_utr", "?000000001", string.digits), "US": ("us_ein", "10-000000?", string.digits),
}


def made(rule, shape, alphabet):
    check = import_module("stdnum." + rule.check)
    for chosen in itertools.product(alphabet, repeat=shape.count("?")):
        left = iter(chosen)
        value = "".join(next(left) if c == "?" else c for c in shape)
        if check.is_valid(value):
            return value
    raise AssertionError(f"no value of {rule.name} has this shape")


class Canonical(unittest.TestCase):
    def one(self, rule, ways, country, form):
        for way in ways:
            with self.subTest(rule=rule.name, way=way):
                self.assertEqual(rule.canonical(way, country), form)

    def test_phone(self):
        phone = next(r for r in RULES.values() if r.kind == "phone")
        ways = ["342 000 1234", "342.000.1234", "342-000-1234", "+39 342 0001234", "0039 342.000.1234", "3420001234"]
        self.one(phone, ways, "IT", "+393420001234")
        self.one(phone, ["+39 342 0001234", "+393420001234"], None, "+393420001234")
        self.one(phone, ["342 000 1234"], None, None)

    def test_a_phone_with_an_extension_has_none(self):
        phone = next(r for r in RULES.values() if r.kind == "phone")
        self.one(phone, ["+1 650-253-0000"], None, "+16502530000")
        self.one(phone, ["+1 650-253-0000 ext. 111", "+1 650-253-0000 ext. 222", "+1 650-253-0000 x222"], None, None)
        self.one(phone, ["342 000 1234 int. 12"], "IT", None)

    def test_iban_and_card(self):
        iban = "IT60X0542811101000000123456"  # the example of the register of IBAN
        ways = [iban, iban.lower(), " ".join(iban[i:i + 4] for i in range(0, len(iban), 4)), "-".join((iban[:2], iban[2:])),
                iban[:4] + "." + iban[4:], iban[:5] + " " + iban[5:]]
        self.one(RULES["iban"], ways, "IT", iban)
        self.one(RULES["iban"], [iban[:-1] + "7"], "IT", None)
        card = "4" + "1" * 15
        ways = [card, " ".join(card[i:i + 4] for i in range(0, 16, 4)), "-".join(card[i:i + 4] for i in range(0, 16, 4)),
                ".".join((card[:8], card[8:])), card[:4] + " " + card[4:], card[:12] + "-" + card[12:]]
        self.one(RULES["card"], ways, "IT", card)
        self.one(RULES["card"], [card[:-1] + "2"], "IT", None)

    def test_a_code_of_each_country(self):
        for country, (name, shape, alphabet) in CODES.items():
            with self.subTest(country=country):
                rule = RULES[name]
                value = made(rule, shape, alphabet)
                form = import_module("stdnum." + rule.check).compact(value.upper().replace("-", "").replace(" ", ""))
                middle = len(value) // 2
                ways = [value, value.lower(), value[:middle] + " " + value[middle:], value[:middle] + "." + value[middle:],
                        value[:middle] + "-" + value[middle:], value[:2] + " " + value[2:]]
                self.one(rule, ways, country, form)
        tax = RULES["it_cf"]
        code = "RSSMRA85T10A562S"  # the example of the documentation of the tax code
        self.one(tax, [code, code.lower(), "RSSMRA 85T10 A562S", "RSS MRA 85T10 A562 S"], "IT", code)
        self.one(tax, [code[:-1] + "X"], "IT", None)

    def test_a_wrong_check_digit_has_none(self):
        for country, (name, shape, alphabet) in CODES.items():
            if name == "us_ein":  # there is no check digit: the shape is all there is
                continue
            with self.subTest(country=country):
                rule = RULES[name]
                value = made(rule, shape, alphabet)
                check = import_module("stdnum." + rule.check)
                at = 0 if shape.startswith("?") else len(value) - 1
                wrong = next(value[:at] + c + value[at + 1:] for c in alphabet if not check.is_valid(value[:at] + c + value[at + 1:]))
                self.one(rule, [wrong], country, None)

    def test_email(self):
        ways = ["Mario.Bianchi@Example.com", "MARIO.BIANCHI@EXAMPLE.COM", "mario.bianchi@example.com",
                "Mario.bianchi@example.COM", "mario.Bianchi@Example.Com", "mARIO.bIANCHI@example.com"]
        self.one(RULES["email"], ways, None, "mario.bianchi@example.com")
