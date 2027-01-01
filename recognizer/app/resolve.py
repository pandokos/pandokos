"""What rules and model found becomes one answer: findings that never overlap, and a verdict for each word pointed at.

Everything is decided on whole words. A rule wins over the model; among rules, and among what the model says, the longer
wins. Whoever loses keeps the words that the winner leaves, so that nothing found by one of them stays in clear.
"""
import bisect
import dataclasses

import regex

from model import KNOWN_BAR, SIMILAR_BAR, SIMILAR_NAME_BAR, runs
from names import divide, people

# Who wins when two rules find the same words.
ORDER = ("bank_account", "tax_code", "card", "vat", "identity_document", "phone", "email", "url", "network_address", "date",
         "address", "vehicle")

# A place inside a run of letters and digits, but after an escape as %20. A letter of another alphabet than the Latin
# ends a run: some writings set no space between a word and a number or an address.
INSIDE = regex.compile(r"(?<=[\p{Latin}\p{N}])(?<!%[0-9A-Fa-f]{2})(?=[\p{Latin}\p{N}])")


@dataclasses.dataclass
class Found:
    first: int  # words
    end: int
    kind: str
    span: tuple | None = None  # characters, when they are not those of the words
    canonical: str | None = None


def touched(words, start, end):
    """The words that share a character with [start, end), as (first, end); empty when none does."""
    first = bisect.bisect_right(words, start, key=lambda w: w[1])
    return first, max(first, bisect.bisect_left(words, end, key=lambda w: w[0]))


def asked_as(kind, asked):
    """The kind of the answer for what a rule verified: always one that was asked."""
    return kind if kind in asked else "id_code"


def length(span):
    return span[1] - span[0]


def settle(text, words, rules, spans, asked, country):
    """[Found] that share no word, from the findings of the rules [(start, end, rule)] and the spans of the model."""
    values = []
    for start, end, rule in rules:
        a, b = touched(words, start, end)
        if a == b or INSIDE.match(text, start) or INSIDE.match(text, end):  # no value of the rule: the model decides
            continue
        canonical = rule.canonical(text[start:end], country)
        values.append((Found(a, b, asked_as(rule.kind, asked), (start, end), canonical), rule.kind))
    values.sort(key=lambda v: (v[0].first - v[0].end, v[0].canonical is None, ORDER.index(v[1]) if v[1] in ORDER else len(ORDER), v[0].span[0] - v[0].span[1], v[0].first))
    owner, out = [None] * len(words), []

    def take(found):
        """Its words if they are free; else those that are, as findings of its kind with no canonical form."""
        free = [owner[i] is None for i in range(found.first, found.end)]
        parts = [found] if all(free) else [Found(found.first + a, found.first + b, found.kind) for a, b in runs(free)]
        for part in parts:
            owner[part.first:part.end] = [part] * (part.end - part.first)
        out.extend(parts)

    for found, _ in values:
        take(found)
    by_rule, late = list(owner), []
    for a, b, kind, sure in sorted(spans, key=lambda s: (-length(s), -s[3], s[0])):
        winner = next((w for w in by_rule[a:b] if w), None)
        late.append((winner is None, Found(a, b, winner.kind if winner else asked_as(kind, asked))))
    for _, found in sorted(late, key=lambda x: x[0]):  # first what goes with a value of a rule
        take(found)
    out.sort(key=lambda f: f.first)
    merged = []
    for f in out:
        last = merged[-1] if merged else None
        if last and last.end == f.first and last.kind == f.kind and last.canonical is None and f.canonical is None:
            last.span = (last.span or (words[last.first][0],))[0], (f.span or (words[f.end - 1][1],))[-1]
            last.end = f.end
        else:
            merged.append(f)
    return merged


def judge(candidates, words, reading, found, language):
    """A verdict for each candidate, and the findings that are left once the names among them have their words."""
    verdicts = []
    for c in candidates:
        a, b = touched(words, c["start"], c["end"])
        sure = reading.person(a, b)
        if c["mark"] == "known":
            verdict = "name" if sure >= KNOWN_BAR else "not_a_name"
        elif sure >= SIMILAR_BAR and not language.holds(c["word"]):
            verdict = "misspelled"
        else:
            verdict = "name" if sure >= SIMILAR_NAME_BAR else "not_a_name"
        if verdict != "not_a_name":
            over = [f for f in found if f.kind != "person" and f.first < b and a < f.end]
            if any(f.first <= a and b <= f.end and (f.first, f.end) != (a, b) for f in over):
                verdict = "not_a_name"  # one word of a longer value, which stays whole: "via Rosa 3"
            else:
                for f in over:
                    found.remove(f)
                    found += [Found(x, y, f.kind) for x, y in ((f.first, a), (b, f.end)) if x < y]
        verdicts.append(verdict)
    return verdicts, sorted(found, key=lambda f: f.first)


def written(text, words, found, language, particles):
    """The findings of the contract."""
    out, past = [], 0
    for f in found:
        start, end = f.span or (words[f.first][0], words[f.end - 1][1])
        start = max(start, past)
        if f.kind != "person":
            out.append({"start": start, "end": end, "kind": f.kind} | ({"canonical": f.canonical} if f.canonical else {}))
            past = end
            continue
        for a, b in people(text, start, end, language, particles):
            found_here = divide(text, a, b, language, particles)
            if found_here:
                out.append({"start": found_here[0], "end": found_here[1], "kind": "person", "parts": found_here[2]})
                past = found_here[1]
    return out
