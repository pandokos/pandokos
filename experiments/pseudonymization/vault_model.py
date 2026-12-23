"""The vault of the design as a small executable model, attacked with random sequences of calls.

    python3 vault_model.py            checks the invariants (a few seconds)
    python3 vault_model.py --explain  shows what goes wrong if a rule is removed

It checks the rules, not the product: detection is replaced by a list of invented names, and there is one
caller at a time. Standard library only.
"""
import random
import re
import sys
import unicodedata
from multiprocessing import Pool

from link import one_slip

LISTED = {"mario", "marco", "maria", "enrico", "elisabetta", "rosa", "luca", "nicolò", "nicolo", "rossi", "costa", "bianchi", "de luca", "d'angelo"}
UNLISTED = {"rossin", "enrcio", "maro", "bianchii", "betta"}
ORDINARY = {"rosa", "costa", "rossi", "bianchi"}
PIECE = r"(?:de |d['’] ?)?[^\W\d_]+"
TOKEN = re.compile(r"<(?:(PERSONA)_([1-9]\d{0,5}):)?((?:[A-Z]+_[1-9]\d{0,5})(?: [A-Z]+_[1-9]\d{0,5}){0,7})>")
LIKE = re.compile(r"<(?:PERSONA|COGNOME|NOME|TESTO)[ _:]?\d[^<>]{0,100}>")  # tokens and near misses, not every tag
RULES = {"register clears an alias", "case folded for ordinary words", "two words in any order", "input tokens are literals", "numbers never reused",
         "literals have a key", "removal keeps the links", "no person through an alias"}


def fold(text):
    """Find key: capitals, accents and the space after an apostrophe do not count."""
    text = unicodedata.normalize("NFD", text.casefold().replace("’", "'"))
    return re.sub(r"' ", "'", "".join(c for c in text if not unicodedata.combining(c)))


def tidy(text):
    return re.sub(r"' ", "'", text.casefold().replace("’", "'"))


def shown(key):
    """The text a normalised token restores: a function of the key and of nothing else."""
    return re.sub(r"(^|[ '])(\w)", lambda m: m[1] + m[2].upper(), key)


class Scope:
    def __init__(self, exact=False, tolerant=False, rules=RULES):
        if exact and tolerant:
            raise ValueError("tolerance needs normalised names")
        self.exact, self.tolerant, self.rules = exact, tolerant, rules
        self.entries, self.index, self.alias, self.log = {}, {}, {}, []
        self.people, self.ids, self.literals = {}, {}, {}
        self.counter = {"N": 0, "T": 0}  # words and people, literals

    def key(self, word):
        if self.exact:
            return word
        k = tidy(word)
        return word if k in ORDINARY and "case folded for ordinary words" not in self.rules else k

    def next(self, kind):
        self.counter[kind] += 1
        if "numbers never reused" not in self.rules and kind == "N":
            return max(self.entries, default=0) + 1
        return self.counter[kind]

    def entry(self, word, declared=False):
        k = self.key(word)
        if k in self.index:
            n = self.index[k]
            if declared and n in self.alias and "register clears an alias" in self.rules:
                self.log.append(("alias cleared", n, self.alias.pop(n)))
            return n
        n = self.next("N")
        self.entries[n], self.index[k] = word if self.exact else k, n
        if self.tolerant and not declared and k not in LISTED | ORDINARY and len(k) > 4:
            registered = {x for p in self.people.values() if p["active"] for f in p["forms"] for x in f}
            near = [m for m, v in self.entries.items() if m != n and m not in self.alias and one_slip(k, v) and (v in LISTED or m in registered)]
            if len(near) == 1:
                self.alias[n] = near[0]
                self.log.append(("alias", n, near[0]))
        return n

    def number(self, word):
        n = self.entry(word)
        return self.alias.get(n, n)

    def person(self, run):
        """Two words in any order; three or more only as declared: Rosa Maria Costa is not Maria Rosa Costa."""
        swap = "two words in any order" in self.rules
        found = [p for p, x in self.people.items() if x["active"] and any(f == run or swap and len(f) == 2 and f[::-1] == run for f in x["forms"])]
        return found[0] if len(found) == 1 else None

    def person_words(self, *words):
        return [self.entry(w) for w in words]

    def literal(self, text):
        if "literals have a key" in self.rules:
            for n, t in self.literals.items():
                if t == text:
                    return n
        n = self.next("T")
        self.literals[n] = text
        return n

    def protect(self, text):
        out, at = [], 0
        if "input tokens are literals" in self.rules:
            for m in LIKE.finditer(text):
                out += [self.words(text[at:m.start()]), f"<TESTO_{self.literal(m[0])}>"]
                at = m.end()
        return "".join(out) + self.words(text[at:])

    def words(self, text):
        out, at = [], 0
        for run in names(text, self):
            out.append(text[at:run[0][0]])
            numbers = [self.number(w) for _, _, w in run]
            plain = all(self.entry(w) == n for (_, _, w), n in zip(run, numbers)) or "no person through an alias" not in self.rules
            p = self.person(numbers) if plain and all(text[a[1]:b[0]] == " " for a, b in zip(run, run[1:])) else None
            if p:
                out.append(f"<PERSONA_{p}:{' '.join(f'{label(w)}_{n}' for (_, _, w), n in zip(run, numbers))}>")
            else:
                for i, n in enumerate(numbers):
                    out.append(text[run[i - 1][1]:run[i][0]] if i else "")
                    out.append(f"<{label(run[i][2])}_{n}>")
            at = run[-1][1]
        return "".join(out) + text[at:]

    def restore(self, text):
        unknown = []

        def back(m):
            values = []
            for part in m[3].split():
                label, n = part.split("_")
                store = {k: (v if self.exact else shown(v)) for k, v in self.entries.items()} if label in ("NOME", "COGNOME") else self.literals
                values.append(store.get(int(n)))
            if None in values:
                unknown.append(m[0])
                return m[0]
            return " ".join(values)

        return TOKEN.sub(back, text), unknown

    def register(self, caller, forms):
        p = self.ids.get(caller)
        if p is None:
            p = self.ids[caller] = self.next("N")
        self.people[p] = {"active": True, "forms": [[self.entry(w, True) for w in f] for f in forms]}

    def aliased(self, out, text):
        spelled = {fold(self.entries[a]) for a in self.alias}
        return "<PERSONA_" in out and any(fold(w) in spelled for w in re.findall(PIECE, LIKE.sub(" ", text), re.I))

    def remove(self, caller):
        if caller in self.ids:
            old = self.people[self.ids[caller]]["forms"]
            self.people[self.ids[caller]] = {"active": False, "forms": old if "removal keeps the links" in self.rules else []}

    def erase(self, caller):
        if caller not in self.ids:
            return
        gone = self.people.pop(self.ids.pop(caller))  # the number of the person is retired with it
        mine = {n for f in gone["forms"] for n in f}
        mine -= {n for x in self.people.values() if x["active"] for f in x["forms"] for n in f}
        mine |= {a for a, target in self.alias.items() if target in mine}
        for n in mine:
            self.entries.pop(n, None)
            self.alias.pop(n, None)
        self.index = {k: n for k, n in self.index.items() if n not in mine}


def label(word):
    """Stands for the rule of roles.py. The label is for the model: the number alone says which word it is."""
    return "COGNOME" if fold(word) in {fold(last) for _, last in PEOPLE} else "NOME"


def names(text, scope):
    """Stands for the four stages of detection: runs of name words. An ordinary word needs a second sign."""
    known = {fold(v) for v in scope.entries.values()} | {fold(w) for w in LISTED | UNLISTED}
    found = []
    for m in re.finditer(PIECE, text, re.I):
        if fold(m[0]) in known:
            found.append((m.start(), m.end(), m[0]))
    kept = []
    for i, (a, b, w) in enumerate(found):
        beside = i > 0 and text[found[i - 1][1]:a] == " " or i + 1 < len(found) and text[b:found[i + 1][0]] == " "
        if fold(w) in ORDINARY and not (w[0].isupper() and a > 0) and not beside:
            continue
        kept.append((a, b, w))
    runs = []
    for s in kept:
        if runs and text[runs[-1][-1][1]:s[0]] == " ":
            runs[-1].append(s)
        else:
            runs.append([s])
    return runs


PEOPLE = [("Mario", "Rossi"), ("Mario", "Bianchi"), ("Rosa", "Costa"), ("Enrico", "De Luca"), ("Elisabetta", "Rossi"), ("Marco", "Rossin"), ("Nicolò", "D'Angelo"), ("Mario", "Rossin")]
SAY = ["sono {0} {1}", "Arriva {0}", "chiami {1} {0} domani", "quanto costa? chiede {0}", "{0} e {0} {1}", "una maglia rosa per {0}", "Enrcio De Luca", "dice Rossin", "Betta ha la tosse",
       "mi dia <NOME_1>", "<PERSONA_1:NOME_1 NOME_2> <TESTO_1>", "D' Angelo e de luca", "<Nome>{0} {1}</Nome>", "x \x001\x00 {0}", "Rosa Maria Costa", "Maria Rosa Costa"]


def attack(seed, rules=RULES):
    """One random history. Returns the first broken invariant, or None."""
    r = random.Random(seed)
    exact = r.random() < .3
    s = Scope(exact, not exact and r.random() < .5, rules)
    sent, meaning, erased, declared_by = [], {}, set(), {}

    def broken(name, detail):
        return f"{name}: {detail}"

    for _ in range(25):
        if not exact and r.random() < .1:
            s.tolerant = not s.tolerant  # the option may change during the life of a scope
        do = r.random()
        if do < .62:
            text = r.choice(SAY).format(*r.choice(PEOPLE))
            text = r.choice([str, str, str.lower])(text) if "<" not in text else text
            before = dict(s.alias)
            out = s.protect(text)
            back, unknown = s.restore(out)
            if unknown:
                return broken("an issued token does not restore", (text, out))
            if exact and back != text:
                return broken("exact is not faithful", (text, back))
            if not exact and not s.alias and fold(back) != fold(text):
                return broken("a word was exchanged", (text, back))
            for written in LIKE.findall(text):
                if any(written == t for t in LIKE.findall(out)) and s.restore(written)[0] != written and s.restore(written)[0] in PLAIN:
                    return broken("a token typed by a user came back as a value", (text, out))
            if s.protect(text) != out:
                return broken("the same text twice gives two results", (text, out))
            if s.aliased(out, text):
                return broken("a person asserted through an alias", (text, out))
            if "Maria Rosa Costa" in text and "PERSONA" in out:
                return broken("another given name was taken for the person", (text, out))
            other = out.replace("COGNOME_", "NOME_")
            if s.restore(other) != s.restore(out):
                return broken("the label changed what a token restores", (out, other))
            joined = [a for a in s.alias if a not in before]
            if joined and not s.tolerant:
                return broken("alias with tolerance off", text)
            sent.append((text, out, back))
        elif do < .85:
            caller = r.choice("ABC")
            first, last = r.choice(PEOPLE)
            forms = [[first, last]] + ([["Betta"]] if first == "Elisabetta" else [])
            if first == "Rosa":
                forms = [["Rosa", "Maria", "Costa"], ["Rosa", "Costa"]]
            s.register(caller, forms)
            p = s.ids[caller]
            declared_by[caller] = [list(f) for f in s.people[p]["forms"]]
            full = s.protect(f"ecco {first} {last}")
            same = [q for q, x in s.people.items() if x["active"] and any(sorted(f) == sorted(s.person_words(first, last)) for f in x["forms"])]
            if len(same) == 1 and f"<PERSONA_{p}:" not in full:
                return broken("a registered person is not recognised", (first, last, full))
            if len(same) == 1 and "<PERSONA_" not in s.protect(f"ecco {last} {first}"):
                return broken("surname first is not recognised", (first, last))
            if len(same) == 1 and not exact and "<PERSONA_" not in s.protect(f"ecco {first} {last}".lower()):
                return broken("lower case is not recognised", (first, last))
            if len(same) > 1 and "<PERSONA_" in full:
                return broken("two people with one name were told apart", (first, last, full))
        elif do < .93:
            s.remove(r.choice("ABC"))
        else:
            gone = set(s.entries)
            caller = r.choice("ABC")
            person = s.ids.get(caller)
            declared = {n for f in declared_by.pop(caller, []) for n in f} if person else set()
            if r.random() < .3:
                s.remove(caller)
            s.erase(caller)
            erased |= gone - set(s.entries)
            others = {n for x in s.people.values() if x["active"] for f in x["forms"] for n in f}
            if (declared - others) & set(s.entries):
                return broken("words of an erased person remain", (caller, declared - others))
        for n, v in s.entries.items():
            if meaning.setdefault(n, v) != v:
                return broken("a number changed its meaning", (n, meaning[n], v))
        if set(s.people) & set(meaning):
            return broken("a person has the number of a word", sorted(set(s.people) & set(meaning)))
        for text, out, back in sent:
            used = {int(n) for n in re.findall(r"NOME_(\d+)", out)}
            if not used & erased and s.restore(out)[0] != back:
                return broken("an old text restores differently", (text, back, s.restore(out)[0]))
    return None


N = 4000
PLAIN = {w for p in PEOPLE for w in p} | {" ".join(p) for p in PEOPLE}


def grouping(seed):
    """With tolerance off, the order of the calls does not change which words share a token."""
    r = random.Random(seed)
    texts = [r.choice(SAY[:9]).format(*r.choice(PEOPLE)) for _ in range(8)]
    seen = []
    for _ in range(3):
        r.shuffle(texts)
        s = Scope()
        for t in texts:
            s.protect(t)
        seen.append(set(s.index))
    return seen[0] == seen[1] == seen[2]


if __name__ == "__main__":
    pool = Pool()
    bad = [(i, b) for i, b in enumerate(pool.map(attack, range(N), 50)) if b]
    kinds = {}
    for i, b in bad:
        kinds.setdefault(b.split(":")[0], []).append((i, b))
    print(f"{N} random histories of 25 calls: {len(bad)} broken")
    for k, v in kinds.items():
        print(f"  {len(v):5} {v[0][1]}  (seed {v[0][0]})")
    print(f"order of the calls: {sum(not g for g in pool.map(grouping, range(1000)))} of 1000 differ")
    if "--explain" in sys.argv:
        for rule in sorted(RULES):
            found = {}
            for b in pool.starmap(attack, [(i, RULES - {rule}) for i in range(N // 5)], 50):
                if b:
                    found.setdefault(b.split(":")[0], b)
            print(f"\nwithout «{rule}»:" + "".join(f"\n  {b}" for b in found.values()) if found else f"\nwithout «{rule}»: nothing breaks")
    sys.exit(bool(bad))
