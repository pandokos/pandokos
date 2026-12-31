"""The table without Presidio: find(text, country) -> [(start, end, kind, code)]."""
import regex

from codes import CODES

COMPILED = [(code, regex.compile(code.regex, regex.I)) for code in CODES.values()]


def find(text, country):
    return [(*m.span(), code.kind, code.name) for code, shape in COMPILED if code.country == country
            for m in shape.finditer(text) if code.valid(m[0])]
