"""The parts of the name of a person: what is one token each, what is a title and stays in clear, and in which role.

The structure (particles, initials, a comma) needs no language; the role needs the lists of names of one.
"""
import math
import re

import regex

WORD = re.compile(r"[^\s,]+")
NEXT = re.compile(r"\s*([^\s,]+)")
INITIAL = regex.compile(r"\p{Ll}\.?(?:-?\p{Ll}\.)*")  # of a word in lower case; a letter with no capitals is a word
CUT = re.compile(r"[\n\r\t;:|!?\"<>{}\[\]()\u00ab\u00bb\u201c\u201d\u201e]+")


def pieces(text, start, end):
    """The parts of [start, end) between signs that no name goes across."""
    for m in CUT.finditer(text, start, end):
        yield start, m.start()
        start = m.end()
    yield start, end


def people(text, start, end, language, particles):
    """The stretches of [start, end) that hold one name each: the pieces, divided at every comma but two. A comma
    directly before a suffix belongs to the name and is not counted. That of "Family, Given" is the only one counted,
    and has before it one part or no first name; without lists no first name is known, so a single comma never
    divides."""
    for a, b in pieces(text, start, end):
        commas = [i for i in range(a, b) if text[i] == "," and not (
            (word := NEXT.match(text, i + 1, b)) and word[1].lower().rstrip(".") in language.suffixes)]
        if len(commas) == 1:
            before = divide(text, a, commas[0], language, particles) if language.listed else None
            family = [text[p["start"]:p["end"]].lower() for p in before[2] if p["role"] != "title"] if before else []
            if len(family) <= 1 or not any(lean(w, language) > 0 for w in family):
                commas = []
        yield from zip([a] + [i + 1 for i in commas], commas + [b])


def simple(word):
    """A capital at the start and after everything that is no letter, the rest in lower case."""
    return re.sub(r"(^|[^\w])(\w)", lambda m: m[1] + m[2].upper(), word.lower())


def capitals(words):
    """A word in capitals is written again; one in lower case only when no word of the name has the usual capitals."""
    usual = any(not w.isupper() and not w.islower() for w in words)
    return [simple(w) if w.isupper() and len(w) > 1 or w.islower() and not usual else w for w in words]


def lean(word, language):
    """Above zero for a first name, below for a surname: the shares of people that have it as one and as the other."""
    from modules import key
    k = key(word)
    share = [names[k] / total + 1e-6 if k in names else 1e-7
             for names, total in zip((language.first, language.last), language.totals)]
    return math.log(share[0] / (share[1] + (1e-5 if " " in word or "'" in word else 0)))


def decide(words, after_title, language):
    """The role of each part of a name, in lower case: the rule of v0.7."""
    if len(words) == 1 or len(words) > 8:
        return ["family" if len(words) == 1 and after_title or lean(w, language) < 0 else "given" for w in words]
    leans, best = [lean(w, language) for w in words], None
    for cut in range(1, len(words)):
        for order, bonus in ((("given", "family"), 1.5), (("family", "given"), 0)):
            roles = [order[0]] * cut + [order[1]] * (len(words) - cut)
            value = bonus + sum(x if r == "given" else -x for x, r in zip(leans, roles)) - .5 * abs(roles.count("family") - 1)
            if best is None or value > best[0]:
                best = (value, roles)
    return best[1]


def joined(kinds, words, particles):
    """Each word of a name with the particles before it; particles at the end go with the word before."""
    out, held = [], []
    for i, kind in enumerate(kinds):
        if kind != "name":
            out, held = out + [held] * bool(held), []
            continue
        held.append(i)
        if words[i] not in particles and not words[i].endswith("'"):
            out, held = out + [held], []
    if held:
        out = out[:-1] + [out[-1] + held] if out else [held]
    return out


def divide(text, start, end, language, particles):
    """(start, end, parts) of the name that stands in [start, end), titles among the parts; None when it holds no name.
    The initials are in the name and in no part."""
    spans = [m.span() for m in WORD.finditer(text, start, end)]
    low = [text[a:b].lower().replace("\u2019", "'") for a, b in spans]
    kinds = []
    for w in low:
        bare = w.rstrip(".")
        named = "name" in kinds
        kinds.append("sign" if not any(c.isalpha() for c in w) else
                     "title" if bare in (language.suffixes if named else language.titles) else
                     "initial" if INITIAL.fullmatch(w) else "name")
    groups = joined(kinds, low, particles)
    if not groups:
        return None
    roles = ["name"] * len(groups)
    if language.listed:
        comma = text.find(",", start, end)
        before = [spans[g[0]][0] < comma for g in groups]
        if comma >= 0 and any(before) and not all(before):
            roles = ["family" if b else "given" for b in before]
        else:
            ahead = WORD.findall(text[max(0, start - 40):start])[-1:]
            titled = "title" in kinds or bool(ahead) and ahead[0].lower().rstrip(".") in language.titles
            roles = decide([" ".join(low[i] for i in g) for g in groups], titled, language)
    good = capitals([text[a:b] for a, b in spans])
    parts = [{"start": spans[i][0], "end": spans[i][1], "role": "title"} for i, kind in enumerate(kinds) if kind == "title"]
    for group, role in zip(groups, roles):
        a, b = spans[group[0]][0], spans[group[-1]][1]
        written = text[a:b]
        for i in reversed(group):  # only the words change, not what is between them
            s, e = spans[i]
            written = written[:s - a] + good[i] + written[e - a:]
        left = len(written) - len(re.sub(r"^[\W_]+", "", written))
        right = len(re.sub(r"[\W_]+$", "", written))
        part = {"start": a + left, "end": a + right, "role": role}
        form, found = written[left:right], text[a + left:a + right]
        # The same word in other capitals, or none: the capital of a dotless i belongs to another letter.
        if len(written) == b - a and form != found and form.lower() == found.lower():
            part["canonical"] = form
        parts.append(part)
    parts.sort(key=lambda p: p["start"])
    ends = [(p["start"], p["end"]) for p in parts] + [span for span, kind in zip(spans, kinds) if kind == "initial"]
    return min(a for a, _ in ends), max(b for _, b in ends), parts
