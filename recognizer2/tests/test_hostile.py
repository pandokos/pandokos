"""T-2718: no shape of any module, and no phone matcher, is slow on hostile text."""
import time
import unittest

import regex

from _fakes import MODULES, limits, serving, words_of
import engine
import names
import resolve
from modules import Modules, Rule

# Each is repeated up to the longest text of a request.
UNITS = ("1", "12", "1-", "1.", "1 ", "1/", "0 1", "a", "ab", "a.", "a-", "a1", "A", "AB1", ".", "-", "/", ":", "@", "a@",
         "@a.", "a.b-", "1, ", "+39 ", "IT60 ", "www.a", "via ", "Str. 1 ", "rue a ", "a 1 ")
# White space, as a padded table has it, alone and after the words that start a shape or may stand before its number.
BLANKS = (" ", "\n", "\t", " \n")
OPENINGS = ("", "via ", "via Roma", "via Roma 1", "via Roma, n.", "calle ", "calle Mayor", "calle Mayor 1", "rue ", "rue de",
            "rue de la Paix", "12 rue", "12, bis rue des", "Am", "Hauptstraße", "Hauptstraße 1", "http://", "www.a", "+39",
            "IT", "ES", "FR", "DE", "GB", "SSN", "Steuernummer", "1", "a", "a@")
BOUND = 0.25


def hostile(size=limits.MAX_TEXT_CHARS):
    """(what is repeated and after what, the text) up to a size."""
    return [(f"{unit!r} repeated after {opening!r}", (opening + unit * (size // len(unit) + 1))[:size])
            for opening, unit in [("", u) for u in UNITS] + [(o, b) for o in OPENINGS for b in BLANKS]]


class Hostile(unittest.TestCase):
    def test_every_shape_of_every_module(self):
        self.assertEqual((len(UNITS), max(map(len, UNITS)) <= 9), (30, True))
        for rule in Modules(MODULES).every:
            for i, shape in enumerate(rule.shapes):
                with self.subTest(rule=rule.name, shape=i):
                    compiled = regex.compile(shape, engine.FLAGS)
                    for what, text in hostile():
                        began = time.monotonic()
                        try:
                            list(compiled.finditer(text, timeout=1))
                        except TimeoutError:
                            self.fail(f"on {what}: over 1 s")
                        took = time.monotonic() - began
                        self.assertLess(took, BOUND, f"on {what}")

    def test_the_phone_matcher(self):
        """A library, used as it is: what is held is that its time grows as the text does."""
        modules = Modules(MODULES)
        phone = next(r for r in modules.every if r.kind == "phone")
        for country in (None, *modules.countries):
            with self.subTest(country=country):
                def best(text):
                    times = []
                    for _ in range(3):
                        began = time.perf_counter()
                        engine.phones(text, country, phone)
                        times.append(time.perf_counter() - began)
                    return min(times)

                for (what, half), (_, text) in zip(hostile(limits.MAX_TEXT_CHARS // 2), hostile()):
                    self.assertLessEqual(best(text), 3 * best(half), f"on {what}")

    def test_settle_on_as_many_values_as_a_text_holds(self):
        text = ("1/1/11 " * limits.MAX_TEXT_CHARS)[:limits.MAX_TEXT_CHARS]
        modules = Modules(MODULES)
        found = engine.Engine(modules).find(text, modules.rules("IT", {"date"}), "IT")
        words = words_of(text)
        began = time.monotonic()
        resolve.settle(text, words, found, [], {"date"}, "IT")
        self.assertLess(time.monotonic() - began, 0.5)
        self.assertGreater(len(found), 2000)

    def test_people_on_as_many_commas_as_a_text_holds(self):
        modules = Modules(MODULES)
        for unit in ("Anna,", "Anna Rossi, ", ","):
            for code, language in modules.languages.items():
                with self.subTest(unit=unit, language=code):
                    text = (unit * limits.MAX_TEXT_CHARS)[:limits.MAX_TEXT_CHARS]
                    began = time.monotonic()
                    self.assertGreater(len(list(names.people(text, 0, len(text), language, frozenset()))), 1000)
                    self.assertLess(time.monotonic() - began, BOUND)

    def test_a_shape_that_passes_its_time_is_internal(self):
        self.assertEqual(engine.SHAPE_SECONDS, 1)
        slow = Rule("slow", "email", shapes=("[a-z]*[a-z]*[a-z]*[a-z]*[0-9]",))
        with serving() as (service, ask, _):
            recognizer = service.recognizer
            recognizer.modules.every.append(slow)
            recognizer.engine.shapes[slow] = [regex.compile(s, engine.FLAGS) for s in slow.shapes]
            began = time.monotonic()
            status, answer = ask({"texts": ["a" * limits.MAX_TEXT_CHARS], "kinds": ["email"]})
            took = time.monotonic() - began
        self.assertEqual((status, answer["error"]["code"]), (500, "internal"))
        self.assertLess(took, 3)
