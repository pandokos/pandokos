"""How far can a written word be from a registered name? python3 tolerance.py folder-of-knowledge.py
python3 tolerance.py foreign    measures foreign names against the lists of the product, with no download

Each word of a name has its token. A scope has registered a few names; a new word arrives. Fixed rules say
whether it is a slip or a short form of one of them. Standard library only, a few seconds.
"""
import csv
import io
import json
import random
import sys
from pathlib import Path

from link import one_slip, plain, words_of

R = random.Random(16)
SCOPES = 20000
KEYS = ["qwertyuiop", "asdfghjkl", "zxcvbnm"]
SHORT = """ale alessandro alessandra|sandro alessandro|sandra alessandra|betta elisabetta|lisa elisabetta|
beppe giuseppe|peppe giuseppe|pino giuseppe|giusy giuseppina|pina giuseppina|gigi luigi|gianni giovanni|
nino antonino antonio|tonino antonio|toni antonio|totò salvatore antonio|turi salvatore|ciccio francesco|
franco francesco|fra francesco francesca|franci francesca francesco|chicco francesco enrico|dani daniele daniela|
fede federico federica|gabri gabriele gabriella|lella raffaella gabriella|raffa raffaele raffaella|
lele raffaele gabriele daniele|vale valentina valeria valerio|vero veronica|ste stefano stefania|
simo simone simona|cri cristina cristiano cristian|cristi cristina|manu manuel manuela emanuele emanuela|
lele emanuele|robi roberto roberta|berto roberto alberto umberto|albi alberto|ricky riccardo|ricki riccardo|
nico nicola nicolò nicoletta|nicole nicoletta|mimmo domenico|mimma domenica|enzo vincenzo lorenzo|
lollo lorenzo|cenzo vincenzo|max massimo massimiliano|mino giacomo domenico|tina martina cristina|
marti martina|giuli giulia giuliana|giulio giuliano|vitto vittorio vittoria|vicky vittoria|patti patrizia|
pat patrizia patrizio|dona donatella|lori loredana lorenzo lorena|marghe margherita|rita margherita|
ila ilaria|ele eleonora elena|nora eleonora|ludo ludovica ludovico|cami camilla camillo|bea beatrice|
ali alice alida|ange angela angelo|lina angela carmela|mary maria|mari maria marina mario|
antonella antonia|anto antonio antonella antonia antonietta|tommy tommaso|tom tommaso|matte matteo|
teo matteo|andre andrea|gio giovanni giorgio giovanna giorgia|giò giovanni giorgio giovanna giorgia|
lalla laura|lau laura|barbi barbara|sere serena|sam samuele samuel|samu samuele|leo leonardo|
miky michele michela|michi michele michela|mike michele|pippo filippo giuseppe|filo filippo filomena|
edo edoardo|gu guido|bart bartolomeo|rosi rosa rosaria|rosy rosa rosaria|assu assunta|tere teresa|
cate caterina|kate caterina|rina caterina|checco francesco|gianlu gianluca|luca gianluca|piero pietro"""
shorts = {}
for line in SHORT.replace("\n", "").split("|"):
    a, *b = line.split()
    shorts.setdefault(plain(a), set()).update(plain(x) for x in b)


def counted(path):
    text = io.StringIO(path.read_bytes().decode("latin-1"))
    head = text.readline()
    rows = [r for r in csv.reader(text, delimiter=";" if ";" in head else ",") if len(r) > 1 and r[1].strip().isdigit()]
    rows = [(plain(r[0].strip()), int(r[1])) for r in rows]
    rows = [(n, c) for n, c in rows if n.isalpha() and len(n) > 2]
    return [n for n, _ in rows], [c for _, c in rows]


def typo(w, R=R):
    """Swap, missing, doubled, or neighbouring key."""
    kind, i = R.choice(["swap", "missing", "double", "key"]), R.randrange(len(w))
    if kind == "swap":
        i = R.randrange(len(w) - 1)
        out = w[:i] + w[i + 1] + w[i] + w[i + 2:]
    elif kind == "missing":
        out = w[:i] + w[i + 1:]
    elif kind == "double":
        out = w[:i] + w[i] + w[i:]
    else:
        row = next((k for k in KEYS if w[i] in k), "ee")
        j = row.index(w[i]) if w[i] in row else 0
        out = w[:i] + row[j + 1 if j == 0 or j < len(row) - 1 and R.random() < .5 else j - 1] + w[i + 1:]
    return out if out != w else typo(w, R)


def product_lists():
    """The lists of the product, read as names.parse reads them: residents by word, and the ordinary words."""
    data = Path(__file__).parents[2] / "internal/modules/pseudonymization/names/data"

    def read(name):
        lines = (data / name).read_text(encoding="utf-8").split("\n")
        return {w: int(n) for w, n in (line.split("\t") for line in lines if line)}

    particles = set("di de del dello della dei degli da dal dalla dalle lo la li le d dell dall el al ben bin van von san santa".split())
    first = {w: n for w, n in read("first.txt").items() if w not in particles and len(w) > 1}
    return first, read("last.txt"), set(read("common.txt"))


def wilson(x, n, z=1.959964):
    mid, half = x / n + z * z / (2 * n), z * ((x / n * (1 - x / n) + z * z / (4 * n)) / n) ** .5
    return max(0, (mid - half) / (1 + z * z / n)), (mid + half) / (1 + z * z / n)


def share(x, n):
    low, high = wilson(x, n)
    return f"{x} of {n} = {100 * x / n:.3f}% ({100 * low:.3f} to {100 * high:.3f})"


def foreign_names():
    """Scopes of three first names and two surnames; one new word each, of another person or a slip."""
    first, last, ordinary = product_lists()
    known_word = set(first) | set(last)
    foreign = {"first": {}, "last": {}}
    for line in (Path(__file__).parent / "foreign.txt").read_text(encoding="utf-8").split("\n"):
        if line:
            kind, language, word = line.split("\t")
            foreign[kind].setdefault(language, []).append(word)
    every = {kind: sorted({w for words in by.values() for w in words}) for kind, by in foreign.items()}
    listed = {kind: (list(c), list(c.values())) for kind, c in (("first", first), ("last", last))}

    print("words of foreign.txt that the lists hold")
    for kind, by in foreign.items():
        for language, words in sorted(by.items()) + [("all", every[kind])]:
            held = sum(w in known_word for w in words)
            print(f"  {kind:5} {language:3} {held:5} of {len(words):5} = {100 * held / len(words):.1f}%")

    def rule(w, scope):
        """The word of the scope whose token the new word w takes, or None."""
        if w in known_word or w in ordinary or len(w) < 5:
            return None
        near = [k for k in scope if one_slip(w, k)]
        return near[0] if len(near) == 1 else None

    def measure(title, declared, new, pairs_wanted=0):
        r = random.Random(16)
        cases = taken = slips = recovered = wrong = 0
        pairs = {}
        for _ in range(SCOPES):
            language = r.choice(sorted(foreign["first"]))
            scope = set()
            for kind, n in (("first", 3), ("last", 2)):
                want = len(scope) + n
                while len(scope) < want:
                    scope.add(declared(r, kind, language))
            w = new(r, r.choice(["first", "last"]), language)
            if w not in scope:
                cases += 1
                k = rule(w, scope)
                if k:
                    taken += 1
                    pairs[w, k] = pairs.get((w, k), 0) + 1
            a = r.choice(sorted(scope))
            w = typo(a, r)
            slips += 1
            if w not in scope:
                k = rule(w, scope)
                recovered += k == a
                wrong += k is not None and k != a
        print(f"\n{title}\n  another person takes a registered token: {share(taken, cases)}")
        print(f"  typing slips recovered: {share(recovered, slips)}; given to another word: {wrong}")
        if pairs_wanted:
            top = sorted(pairs.items(), key=lambda p: (-p[1], p[0]))
            print(f"  {len(pairs)} different pairs, new word > registered: " + ", ".join(f"{w} > {k} ({n})" for (w, k), n in top[:pairs_wanted]))

    def mixed(r, kind, language):
        return r.choice(every[kind]) if r.random() < .5 else r.choices(*listed[kind])[0]

    def any_foreign(r, kind, language):
        return r.choice(every[kind])

    def one_language(r, kind, language):
        return r.choice(foreign[kind][language])

    measure("THE VERDICT. Scope: half of the words from foreign.txt, half from the lists. New word: from foreign.txt", mixed, any_foreign, 30)
    measure("new word from either, as the scope", mixed, mixed)
    measure("scope and new word all from foreign.txt, any language", any_foreign, any_foreign)
    measure("scope and new word all of one language (a family, a community)", one_language, one_language, 30)
    for code in sorted(foreign["first"]):
        measure(f"all of the language {code}", lambda r, kind, _: r.choice(foreign[kind][code]), lambda r, kind, _: r.choice(foreign[kind][code]))


def main(folder):
    lists = json.loads((folder / "lists.json").read_text(encoding="utf-8"))
    names = {w for n in lists["first"] + lists["last"] for w in words_of(n)}
    common = {plain(w) for w in lists["vocab"]}
    first, last = counted(folder / "first-reggio-emilia"), counted(folder / "last-reggio-emilia")
    rare = [n for n, c in zip(*last) if c <= 5]
    print(f"{len(first[0])} first names, {len(last[0])} surnames by frequency, {len(rare)} rare surnames")

    def draw(what, n):
        return R.choices(what[0], what[1], k=n)

    rules = {
        "same word only": lambda w, k, listed: False,
        "one slip": lambda w, k, listed: one_slip(w, k),
        "one slip, not a listed name": lambda w, k, listed: one_slip(w, k) and not listed,
        "the same, not an ordinary word": lambda w, k, listed: one_slip(w, k) and not listed and w not in common,
        "the same, five letters or more": lambda w, k, listed: one_slip(w, k) and not listed and w not in common and min(len(w), len(k)) > 4,
    }
    tests = {"typing error": [], "other person": [], "other, unlisted": []}
    for _ in range(SCOPES):
        known = set(draw(first, 3) + draw(last, 2))
        a = R.choice(sorted(known))
        w = typo(a)
        tests["typing error"].append((known, w, a, w in names))
        b = draw(R.choice([first, last]), 1)[0]
        if b not in known:
            tests["other person"].append((known, b, None, True))
        c = R.choice(rare)
        if c not in known:
            tests["other, unlisted"].append((known, c, None, False))
    print(f"\nscopes of 3 first names and 2 surnames; per cent of words\n{'':34}typing error           other person   other, unlisted")
    print(f"{'':34}right  wrong  not told  told by mistake")
    for name, rule in rules.items():
        cells = []
        for test, rows in tests.items():
            right = wrong = 0
            for known, w, truth, listed in rows:
                near = {w} if w in known else {k for k in known if rule(w, k, listed)}
                if len(near) == 1:
                    right += near == {truth}
                    wrong += near != {truth}
            n = len(rows) / 100
            cells += [f"{right / n:5.1f}  {wrong / n:5.2f}   {100 - (right + wrong) / n:5.1f}"] if test == "typing error" else [f"{wrong / n:12.2f}"]
        print(f"{name:34}" + "  ".join(cells))

    lengths = {}
    for known, w, a, listed in tests["typing error"]:
        r = lengths.setdefault(min(len(a), 9), [0, 0])
        r[0] += 1
        r[1] += rules["the same, not an ordinary word"](w, a, listed)
    print("\ntyping errors recovered by length of the name: " + ", ".join(f"{k}{'+' if k == 9 else ''}: {100 * v[1] / v[0]:.0f}%" for k, v in sorted(lengths.items())))

    count = dict(zip(*first))
    pool = [(s, f) for s, fs in shorts.items() for f in fs if f in count]
    n = clash = also = 0
    for s, f in R.choices(pool, [count[f] for _, f in pool], k=SCOPES):
        known = {f, *draw(first, 2)}
        n += 1
        clash += len(known & shorts[s]) > 1
        also += s in count
    print(f"short forms: {len(shorts)} in the list, for {len({f for _, f in pool})} names; ambiguous in {100 * clash / n:.1f}% of the scopes; "
          f"{100 * also / n:.0f}% are also a name by themselves")

    marked = total = 0
    seen = []
    for part in ("tuning", "holdout"):
        for line in open(Path(__file__).parent / "corpus" / f"{part}.jsonl", encoding="utf-8"):
            row = json.loads(line)
            if not any(e["label"] == "person" for e in row["entities"]):
                text = row["text"]
                for e in reversed(row["entities"]):
                    text = text[:e["start"]] + " " + text[e["end"]:]
                known = set(draw(first, 3) + draw(last, 2))
                for w in words_of(text):
                    total += 1
                    if w in known or any(rules["the same, not an ordinary word"](w, k, w in names) for k in known):
                        marked += 1
                        seen.append(w)
    print(f"searched in every word of {total} words without names: {marked} marked {sorted(set(seen))[:12]}")


if __name__ == "__main__":
    if sys.argv[1] == "foreign":
        foreign_names()
    else:
        main(Path(sys.argv[1]))
