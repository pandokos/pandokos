"""The rules of the modules on one text: the shapes of each, one after the other, and `phonenumbers` for the phone.

`find` returns [(start, end, rule)] and gives back what the model said as it is. What cannot be done is an exception,
never an empty answer.
"""
import phonenumbers
import regex

from modules import Broken

FLAGS = regex.DOTALL | regex.MULTILINE | regex.IGNORECASE
SHAPE_SECONDS = 5


class TooSlow(Exception):
    """A shape passed its time: the request fails, and is never answered as if the shape had found nothing."""


def phones(text, country, rule):
    return [(m.start, m.end, rule) for m in phonenumbers.PhoneNumberMatcher(text, country, leniency=phonenumbers.Leniency.VALID)]


def _compiled(shape, file):
    try:
        return regex.compile(shape, FLAGS)
    except regex.error as error:
        raise Broken(f"{file}: a shape does not compile: {error}") from None


class Engine:
    def __init__(self, modules, leave_out=lambda rule: False):
        self.shapes = {r: [_compiled(s, r.file) for s in r.shapes] for r in modules.every if not leave_out(r)}

    def find(self, text, rules, country, spans):
        found = []
        for rule in rules:
            if rule.kind == "phone":
                found += phones(text, country, rule)
            for shape in self.shapes.get(rule, ()):  # one that takes too long raises TimeoutError
                found += [(*m.span(), rule) for m in shape.finditer(text, timeout=SHAPE_SECONDS) if rule.accepts(m[0])]
        return found, spans
