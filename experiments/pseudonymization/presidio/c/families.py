"""The Italian rules of ../../rules.py, divided into families that can be switched on one by one.

`find` is a copy of rules.find with a switch at each family: with every family on it gives the same words
(yield.py --check compares the two on every text). No rule was added or changed.
"""
import re

import rules
from rules import AFTER, NAMED, NUMBERED, PARTICLES, STARTS_STREET, TITLE, TOKEN, VERB_LIKE

# What a family adds, in one line.
ADD = {
    "titles": "one to three words after a title or a label (dott., sig.ra, cognome:, mi chiamo)",
    "street, number": "a street word, up to six words, a house number; then staircase, postcode, town, province",
    "street, capitals": "a street word and the capitalised words after it, also without a number",
    "address tail": "an address already found that starts with a street word takes its number, staircase, postcode, town",
    "weak + list": "a word the model is unsure of (0.15 to 0.5) is a name if it is in the lists",
    "first names": "a listed first name that is neither an ordinary word nor a town",
    "surnames": "the same for surnames, with a capital and not the first word",
    "capital + list": "a capitalised word inside a sentence that is in the lists, even if it is an ordinary word",
    "pairs": "first name and surname side by side, even when both are ordinary words",
    "apostrophe": "Dell'Olio, D'Amico",
    "particles": "De, Di, Della joined to the name beside them",
}
LISTS = ("weak + list", "first names", "surnames", "capital + list", "pairs")
# What a family takes away from what the model found.
REMOVE = {
    "kind by street word": "a span of the model is an address only if it starts with an Italian street word, else a name",
    "no digits in names": "a word with a digit that is not in an address is dropped",
}
ALL = frozenset(ADD) | frozenset(REMOVE)


def find(text, spans, lists, on=ALL, threshold=.5, weak=.15):
    """[(start, end, kind)] of words. spans: (start, end, score, kind)."""
    marks = [(m.start(), m.end()) for m in TOKEN.finditer(text)]
    words = [text[a:b] for a, b in marks]
    low = [w.lower() for w in words]
    n = len(words)
    shouted = text.isupper()

    def apart(i, j):
        return bool(re.search(r"[.,;:!?\n]", text[marks[i][1]:marks[j][0]]))

    name, place, hint = [False] * n, [False] * n, [0.0] * n
    for start, end, value, kind in spans:
        street = bool(STARTS_STREET.match(text[start:end])) if "kind by street word" in on else kind == "address"
        for i, (a, b) in enumerate(marks):
            if a < end and b > start:
                hint[i] = max(hint[i], value)
                if value >= threshold:
                    (place if street else name)[i] = True

    def cover(start, end):
        for i, (a, b) in enumerate(marks):
            if a < end and b > start:
                place[i] = True

    if "street, number" in on:
        for m in NUMBERED.finditer(text):
            cover(*m.span())
    if "street, capitals" in on:
        for m in NAMED.finditer(text):
            cover(*m.span())
            more = AFTER.match(text, m.end())
            if more:
                cover(m.start(), more.end())
    if "address tail" in on:
        for i in range(n):
            if place[i] and (i + 1 == n or not place[i + 1]):
                more = AFTER.match(text, marks[i][1])
                if more and more.end() > marks[i][1]:
                    cover(marks[i][0], more.end())

    def wordlike(i):
        return i < n and words[i][0].isalpha() and len(words[i]) > 1

    for m in TITLE.finditer(text) if "titles" in on else ():
        i = next((k for k, (a, _) in enumerate(marks) if a >= m.end()), n)
        taken = 0
        while wordlike(i) and taken < 3 and low[i] not in VERB_LIKE and not TITLE.match(text, marks[i][0]):
            if low[i] in PARTICLES:
                if not wordlike(i + 1):
                    break
            elif words[i][0].isupper() or (taken == 0 and not (low[i] in lists.common and not lists.known(low[i]))):
                taken += 1
            else:
                break
            name[i] = True
            i += 1
            if i < n and apart(i - 1, i):
                break

    for i in range(n):
        if place[i] or name[i] or len(low[i]) < 2:
            continue
        capital = words[i][0].isupper() and not words[i].isupper()
        inside = i and not re.search(r"[.!?:\n]", text[marks[i - 1][1]:marks[i][0]])
        if "weak + list" in on and hint[i] >= weak and lists.known(low[i]):
            name[i] = True
        elif "first names" in on and lists.sure_first(low[i]):
            name[i] = True
        elif "surnames" in on and lists.sure_last(low[i]) and (capital and i or n == 1):
            name[i] = True
        elif "capital + list" in on and capital and inside and lists.known(low[i]) and low[i] not in lists.towns \
                and low[i] not in PARTICLES:
            name[i] = True
    for i in range(n) if "pairs" in on else ():
        for j in (i + 1, i + 2, i + 3):
            if j < n and not any(place[i:j + 1]) and not apart(i, j):
                for a, b in ((range(i, i + 1), range(i + 1, j + 1)), (range(i, j), range(j, j + 1))):
                    for f, s in ((a, b), (b, a)):
                        if len(f) == 1 and lists.pair(low[f[0]], [low[k] for k in s],
                                                      not shouted and words[f[0]][0].isupper() and words[s[-1]][0].isupper()):
                            for k in (*f, *s):
                                name[k] = True

    for m in re.finditer(r"(?<!\w)(d|dell|dall|degl|dagl)['’](\w{3,})", text, re.I) if "apostrophe" in on else ():
        listed = f"{m[1]} {m[2]}".lower() in lists.last and m[2].lower() not in lists.common
        if listed or m[1][0].isupper() and m[2].istitle():
            for i, (a, b) in enumerate(marks):
                if a < m.end() and b > m.start() and not place[i]:
                    name[i] = True

    changed = "particles" in on
    while changed:
        changed = False
        for i in range(n):
            if name[i] or low[i] not in PARTICLES or i + 1 >= n:
                continue
            near = not apart(i, i + 1)
            glued = text[marks[i][1]] in "'’"
            if near and name[i + 1] and (words[i][0].isupper() and not shouted or glued or (i and name[i - 1])):
                name[i] = changed = True

    digits = "no digits in names" in on
    return [(a, b, "address" if place[i] else "person") for i, (a, b) in enumerate(marks)
            if place[i] or name[i] and not (digits and any(c.isdigit() for c in words[i]))]


def same_as_the_rules(text, spans, lists):
    mine = [(a, b) for a, b, _ in find(text, spans, lists)]
    return mine == [(a, b) for a, b, _ in rules.find(text, [s[:3] for s in spans], lists)]
