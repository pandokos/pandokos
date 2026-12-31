"""T-2718: no shape of any module, and no phone matcher, is slow on hostile text."""
import time
import unittest

import regex

from _fakes import MODULES, limits, serving
import engine
from modules import Modules, Rule

# Each is repeated up to the longest text of a request.
UNITS = ("1", "12", "1-", "1.", "1 ", "1/", "0 1", "a", "ab", "a.", "a-", "a1", "A", "AB1", ".", "-", "/", ":", "@", "a@",
         "@a.", "a.b-", "1, ", "+39 ", "IT60 ", "www.a", "via ", "Str. 1 ", "rue a ", "a 1 ")
BOUND = 0.25
# The phone matcher is a library, used as it is: its time grows as the text does, and it has twice the time.
PHONE_BOUND = 0.5


def hostile():
    return [(unit, (unit * (limits.MAX_TEXT_CHARS // len(unit) + 1))[:limits.MAX_TEXT_CHARS]) for unit in UNITS]


class Hostile(unittest.TestCase):
    def test_every_shape_of_every_module(self):
        self.assertEqual((len(UNITS), max(map(len, UNITS)) <= 9), (30, True))
        for rule in Modules(MODULES).every:
            for i, shape in enumerate(rule.shapes):
                with self.subTest(rule=rule.name, shape=i):
                    compiled = regex.compile(shape, engine.FLAGS)
                    for unit, text in hostile():
                        began = time.monotonic()
                        try:
                            list(compiled.finditer(text, timeout=1))
                        except TimeoutError:
                            self.fail(f"on {unit!r} repeated: over 1 s")
                        took = time.monotonic() - began
                        self.assertLess(took, BOUND, f"on {unit!r} repeated")

    def test_the_phone_matcher(self):
        modules = Modules(MODULES)
        phone = next(r for r in modules.every if r.kind == "phone")
        for country in (None, *modules.countries):
            with self.subTest(country=country):
                for unit, text in hostile():
                    began = time.monotonic()
                    engine.phones(text, country, phone)
                    self.assertLess(time.monotonic() - began, PHONE_BOUND, f"on {unit!r} repeated")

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
