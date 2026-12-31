"""The ways to divide a name, all with the same answer: [(role, [words])] and the words left in clear with the reason.

library   nameparser as configured in CONFIGS
baseline  spaces, a fixed list of particles, first word first name, last word surname
decide    the rule of v0.7 (internal/modules/pseudonymization/role) on parts already made, with lists
"""
import json
import math
import re
from functools import lru_cache

from nameparser import Lexicon, Locale, Parser, Policy, locales, parser_for
from nameparser.locales._es_given_names import GIVEN_NAMES

from cases import HERE, INITIAL, LISTS, WORD, faker_names

# internal/modules/pseudonymization/names/names.go
V07_PARTICLES = set("di de del dello della dei degli da dal dalla dalle lo la li le d dell dall el al ben bin van von san santa".split())
# One list for all the languages. Without "al", "ben", "bin" and "el", which are first names in English or Spanish texts.
SHORT = (V07_PARTICLES - {"al", "ben", "bin", "el"}) | set("der den du des las los vom zu zum zur ten ter do dos das".split())
V07_TITLE = re.compile(  # internal/modules/pseudonymization/scope/protect.go
    r"(?i)(?:^|[^\W\d_]*[\W\d_])(?:sig\.?(?:ra|na)?|signor[ae]?|signorina|dott\.?(?:ssa)?|dottor(?:e|essa)?|dr\.?(?:ssa)?|"
    r"prof\.?(?:ssa)?|professor(?:e|essa)?|avv\.?|avvocato|ing\.?|ingegnere?|geom\.?|geometra|arch\.?|architetto|rag\.?)[ \t]+$")


@lru_cache
def parser(config, lang):
    """default; choice: the vocabulary of the language is chosen; strict: that vocabulary and no other; pack: the pack of
    the library, which exists for Spanish only; +particles: the particles of v0.7 added to the vocabulary."""
    base, _, more = config.partition("+")
    pack = Locale(code=lang, lexicon=Lexicon.empty(), languages=frozenset({lang}))
    p = {"default": lambda: Parser(), "choice": lambda: parser_for(pack), "strict": lambda: parser_for(pack, strict=True),
         "pack": lambda: parser_for(locales.ES) if lang == "es" else Parser()}[base]()
    if more:
        known = {w for k in ("preposition", "article", "saint") for w in p.lexicon.words(kind=k)}
        lexicon = p.lexicon.add(*sorted(V07_PARTICLES - known - {"al", "ben", "bin", "el"}), kind="article")
        p = Parser(lexicon=lexicon, policy=p.policy)
    return p


def words_of(text):
    return [m.span() for m in WORD.finditer(text)]


COURTESY = {"salutation", "academic"}


@lru_cache(maxsize=4096)
def is_courtesy(config, lang, word):
    return bool({r.kind for r in parser(config, lang).lexicon.readings_of(word)} & COURTESY)


def library(text, config, lang, join="fields", titles="all"):
    """role of each word, and whether it goes on with the next. Roles: given, family, or a reason to stay in clear.

    join: "fields" takes the library at its word, a particle in another field than the next word is a part of its own;
    "tags" joins every word that the library marks as a particle to the next one ("von Berg", given "von" for it).
    titles: "all" leaves in clear every word read as a title; "courtesy" only those that its vocabulary calls salutation
    or academic, and those with a period: offices, clergy and nobility are surnames too (Bishop, Pope, Ritter)."""
    p = parser(config, lang)
    name = p.parse(text)
    words = words_of(text)
    role, joins = ["dropped"] * len(words), [False] * len(words)  # joins: goes on with the next word
    for t in name.tokens:
        for i, (a, b) in enumerate(words):
            if t.span and t.span.start < b and a < t.span.end:
                r = {"middle": "given", "nickname": "given", "maiden": "family"}.get(t.role.value, t.role.value)
                if titles == "courtesy" and r == "title" and "." not in t.text and not is_courtesy(config, lang, t.text.lower()):
                    r = "given"
                r = "initial" if "initial" in t.tags and r in ("given", "family") else r
                if role[i] in ("dropped", "title", "suffix", "initial"):  # a word cut in two keeps the role that protects
                    role[i] = r
                joins[i] = bool({"particle", "conjunction"} & t.tags)
    if join == "fields":
        joins = [j and i + 1 < len(role) and role[i + 1] == role[i] for i, j in enumerate(joins)]
    return role, joins, name


def baseline(text, particles=SHORT):
    words = words_of(text)
    low = [text[a:b].lower().replace("’", "'") for a, b in words]
    role = ["initial" if INITIAL.fullmatch(w) else "given" for w in low]
    joins = [w in particles or w.endswith("'") for w in low]
    names = [i for i, r in enumerate(role) if r == "given"]
    comma = text.find(",")
    if comma > 0:
        for i in names:
            role[i] = "family" if words[i][0] < comma else "given"
    elif len(groups(role, joins)) > 1:
        for i in groups(role, joins)[-1]:
            role[i] = "family"
    return role, joins


def groups(role, joins):
    """Each name word with the particles before it; particles at the end go with the word before."""
    out, held = [], []
    for i, r in enumerate(role):
        if r not in ("given", "family"):
            out, held = out + [held] * bool(held), []
            continue
        held.append(i)
        if not joins[i]:
            out, held = out + [held], []
    if held:
        out = out[:-1] + [out[-1] + held] if out else [held]
    return out


def units(role, joins):
    """Parts as the design wants them: a surname is one, each first name is one."""
    out = []
    for g in groups(role, joins):
        r = "family" if any(role[i] == "family" for i in g) else "given"
        if r == "family" and out and out[-1][0] == "family" and out[-1][1][-1] == g[0] - 1:
            out[-1][1].extend(g)
        else:
            out.append((r, list(g)))
    return out


# ---- the rule of v0.7

@lru_cache
def lists(source):
    """(first names, surnames) with their holders. it: the lists of v0.7. A pair: Faker's. es-INE: the library's own."""
    if source == "it":
        read = lambda f: {n: int(c) for n, _, c in (x.partition("\t") for x in (LISTS / f).read_text("utf-8").splitlines())}
        return {n: c for n, c in read("first.txt").items() if n not in V07_PARTICLES and len(n) > 1}, read("last.txt")
    if source == "es-INE":
        return {n: 1 for n in GIVEN_NAMES}, {}
    first = {w: 1 for n in faker_names(source, "first") for w in n.lower().split()}
    return first, {n.lower().replace("'", " "): 1 for n in faker_names(source, "last")}


@lru_cache
def totals(source):
    return tuple(sum(x.values()) for x in lists(source))


def lean(word, source):
    key = word.replace("'", " ").replace("’", " ")
    share = [(names[key] / total if names[key] and total else 0) + 1e-6 if key in names and total else 1e-7
             for names, total in zip(lists(source), totals(source))]
    return math.log(share[0] / (share[1] + (1e-5 if " " in key else 0)))


def decide(words, after_title, source):
    """The roles of the parts of one name, in lower case. The same as role.Decide in Go."""
    if len(words) == 1 or len(words) > 8:
        return ["family" if len(words) == 1 and after_title or lean(w, source) < 0 else "given" for w in words]
    leans, best = [lean(w, source) for w in words], None
    for cut in range(1, len(words)):
        for order, bonus in ((("given", "family"), 1.5), (("family", "given"), 0)):
            roles = [order[0]] * cut + [order[1]] * (len(words) - cut)
            value = bonus
            for x, r in zip(leans, roles):
                value += x if r == "given" else -x
            value -= .5 * abs(roles.count("family") - 1)
            if best is None or value > best[0]:
                best = (value, roles)
    return best[1]


def with_lists(text, role, joins, source, before="", keep_comma=True):
    """The structure given, the roles decided again by the lists; after a comma the order is already known."""
    comma = text.find(",")
    sides = {role[i] for i, (a, _) in enumerate(words_of(text)) if a < comma and role[i] in ("given", "family")}
    if keep_comma and comma > 0 and sides == {"family"} and "given" in role:
        return role, joins
    found = groups(role, joins)
    if not found:
        return role, joins
    spans = words_of(text)
    keys = [" ".join(text[a:b].lower().replace("’", "'") for a, b in (spans[i] for i in g)) for g in found]
    title = "title" in role or bool(V07_TITLE.search(before))
    role = list(role)
    for g, r in zip(found, decide(keys, title, source)):
        for i in g:
            role[i] = r
    return role, joins


# ---- capitals

def shown_v07(word):
    """canon.Shown: a capital at the start and after an apostrophe, the rest in lower case."""
    return re.sub(r"(^|')(\w)", lambda m: m[1] + m[2].upper(), word.lower())


def simple(word):
    """A capital at the start and after everything that is no letter, the rest in lower case."""
    return re.sub(r"(^|[^\w])(\w)", lambda m: m[1] + m[2].upper(), word.lower())


def capitals(text, config, lang, way):
    """The text of each word, for the words of WORD. WAY is a writer and when it is used:
    library, simple, v0.7      who writes
    /name                      the library's own condition: nothing changes in a name that has both cases
    /always                    every word is written again
    /word                      a word in capitals always; a word in lower case only when no word has the usual capitals
    """
    writer, when = way.split("/")
    spans = words_of(text)
    old = [text[a:b] for a, b in spans]
    if writer == "library":
        p, new = parser(config, lang), [list(w) for w in old]
        for t in p.capitalized(p.parse(text), force=when != "name").tokens:
            for i, (a, b) in enumerate(spans):
                if t.span and a <= t.span.start and t.span.end <= b:
                    new[i][t.span.start - a] = t.text  # a word can hold more than one token: "J.R."
                    new[i][t.span.start - a + 1:t.span.end - a] = [""] * (t.span.end - t.span.start - 1)
        new = ["".join(w) for w in new]
    else:
        new = [{"v0.7": shown_v07, "simple": simple}[writer](w) for w in old]
    if when != "word":
        return new
    usual = any(not w.isupper() and not w.islower() for w in old)
    return [n if w.isupper() and len(w) > 1 or w.islower() and not usual else w for w, n in zip(old, new)]


def decisions():
    return json.loads((HERE / "decisions.json").read_text())
