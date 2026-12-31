"""T-2719: what is found in one place gives one finding, decided on whole words."""
import unittest

from _fakes import words_of
import resolve
from modules import Rule

# Two rules that verify nothing and stand in no order of kinds.
ORGANIZATION, ACCOUNT = Rule("a", "organization"), Rule("b", "account")
ADDRESS, VEHICLE = Rule("street", "address"), Rule("plate", "vehicle")
PHONE, EMAIL, URL, CARD = Rule("phone", "phone"), Rule("email", "email"), Rule("url", "url"), Rule("card", "card", check="luhn")
TAX = Rule("it_cf", "tax_code", "IT", check="it.codicefiscale")
CF = "RSSMRA85T10A562S"  # the example of the documentation of the tax code
ALL = {"person", "address", "vehicle", "phone", "email", "url", "card", "tax_code", "id_code", "organization", "account", "place"}


def settle(text, rules=(), spans=(), asked=ALL, country="IT"):
    """[(text, kind, canonical)]. A rule is (piece, rule); a span of the model is (first word, end, kind, how likely)."""
    words = words_of(text)
    at = [(text.index(piece), text.index(piece) + len(piece), rule) for piece, rule in rules]
    out = resolve.settle(text, words, at, list(spans), asked, country)
    return [(text[slice(*(f.span or (words[f.first][0], words[f.end - 1][1])))], f.kind, f.canonical) for f in out]


class Contests(unittest.TestCase):
    def test_a_rule_wins_over_the_model(self):
        self.assertEqual(settle("uno due tre", [("uno due tre", ADDRESS)], [(0, 3, "person", .99)]),
                         [("uno due tre", "address", None)])

    def test_the_words_around_a_value_of_a_rule_take_its_kind(self):
        got = settle("uno due tre quattro", [("due tre", ADDRESS)], [(0, 4, "person", .9)])
        self.assertEqual([k for _, k, _ in got], ["address"] * len(got))
        self.assertEqual(" ".join(t for t, _, _ in got), "uno due tre quattro")

    def test_between_two_rules_the_longer_wins(self):
        self.assertEqual(settle("uno due tre", [("due", ADDRESS), ("uno due tre", VEHICLE)]), [("uno due tre", "vehicle", None)])

    def test_on_equal_length_the_verified_value_wins(self):
        text = "chiama 342 000 1234"
        got = settle(text, [("342 000 1234", CARD), ("342 000 1234", PHONE)])
        self.assertEqual(got, [("342 000 1234", "phone", "+393420001234")])

    def test_then_the_order_of_the_kinds(self):
        self.assertEqual(settle("uno due", [("uno due", VEHICLE), ("uno due", ADDRESS)]), [("uno due", "address", None)])
        self.assertEqual(settle("uno due", [("uno due", URL), ("uno due", ADDRESS)]), [("uno due", "url", None)])

    def test_then_the_order_of_the_rules(self):
        for first, second in ((ORGANIZATION, ACCOUNT), (ACCOUNT, ORGANIZATION)):
            self.assertEqual(settle("uno due", [("uno due", first), ("uno due", second)]), [("uno due", first.kind, None)])

    def test_between_two_kinds_of_the_model_the_longer_then_the_more_likely(self):
        self.assertEqual(settle("uno due", spans=[(0, 1, "place", .99), (0, 2, "person", .02)]), [("uno due", "person", None)])
        self.assertEqual(settle("uno due", spans=[(0, 2, "place", .2), (0, 2, "person", .3)]), [("uno due", "person", None)])

    def test_the_loser_keeps_the_words_it_had_alone(self):
        got = settle("uno due tre quattro cinque", [("uno due tre", ADDRESS), ("tre quattro cinque", VEHICLE)])
        self.assertEqual(got, [("uno due tre", "address", None), ("quattro cinque", "vehicle", None)])

    def test_a_code_no_rule_verified_is_id_code_or_nothing(self):
        wrong = CF[:-1] + "X"
        self.assertEqual(settle(wrong, [(wrong, TAX)]), [(wrong, "id_code", None)])
        self.assertEqual(settle(wrong, [(wrong, TAX)], asked={"tax_code"}), [])

    def test_the_kind_returned_is_one_asked(self):
        self.assertEqual(settle(CF, [(CF, TAX)]), [(CF, "tax_code", CF)])
        self.assertEqual(settle(CF, [(CF, TAX)], asked={"id_code"}), [(CF, "id_code", CF)])
