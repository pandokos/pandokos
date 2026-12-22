"""How far can a written word be from a registered name? python3 tolerance.py folder-of-knowledge.py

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


def typo(w):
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
    return out if out != w else typo(w)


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
    main(Path(sys.argv[1]))
