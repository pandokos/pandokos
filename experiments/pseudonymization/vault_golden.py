"""The traces of the model, which the Go tests of the vault read: from this folder,

    python3 -B vault_golden.py          writes golden.jsonl.gz and the eight broken-<rule>.jsonl.gz

It runs the random histories of vault_model.py and writes one JSON line a call: the call, the tokens of its answer
and what the tokens restore after it (only what changed). golden.jsonl.gz has 300 seeded histories with every rule on;
each broken-<rule>.jsonl.gz has 200 with that rule off. The files are compressed with a fixed time stamp and no file
name, so that writing them again gives the same bytes. The key of a word is the product's here: NFC and then lower
case, letter by letter, not the model's case folding. Regenerate only on purpose. Standard library only.
"""
import gzip
import io
import json
import random
import re
import sys
import unicodedata
from pathlib import Path

sys.dont_write_bytecode = True
import vault_model as v

ROOT = Path(__file__).resolve().parents[2]
MODULE = ROOT / "internal/modules/pseudonymization"
HISTORIES, BROKEN, CALLS = 300, 200, 25


def tidy(text):
    return re.sub(r"' ", "'", unicodedata.normalize("NFC", text).lower().replace("’", "'"))


v.tidy = tidy


def found(text, scope):
    """What the model's stand-in for detection takes, as [start, end, run] in bytes; run 0 is a token-shaped part."""
    out, at, run = [], 0, 0
    byte = lambda i: len(text[:i].encode())

    def words(start, end):
        nonlocal run
        for names in v.names(text[start:end], scope):
            run += 1
            out.extend([byte(start + a), byte(start + b), run] for a, b, _ in names)

    for m in v.LIKE.finditer(text):
        words(at, m.start())
        out.append([byte(m.start()), byte(m.end()), 0])
        at = m.end()
    words(at, len(text))
    return out


def history(seed, rules, spans):
    """The lines of one history: the calls of vault_model.attack, with nothing judged and nothing stopping it."""
    r = random.Random(seed)
    exact = r.random() < .3
    s = v.Scope(exact, not exact and r.random() < .5, rules)
    lines, known = [], {}

    def line(op, **more):
        now = {}
        for n in range(1, s.counter["N"] + 1):
            now[f"name:{n}"] = s.restore(f"<NOME_{n}>")
        for n in range(1, s.counter["T"] + 1):
            now[f"text:{n}"] = s.restore(f"<TESTO_{n}>")
        now = {k: None if unknown else value for k, (value, unknown) in now.items()}
        changed = {k: x for k, x in now.items() if known.get(k) != x}
        changed |= {k: None for k, x in known.items() if k not in now and x is not None}
        known.clear()
        known.update(now)
        entry = {"h": seed, "i": len(lines), "op": op, "exact": exact, "similar": s.tolerant, **more, "restores": changed}
        lines.append({k: x for k, x in entry.items() if x not in (None, False, [], {})})

    def protect(text, probe=None):
        spots = found(text, s) if spans else None
        seen = len(s.log)
        out = s.protect(text)
        back, unknown = s.restore(out)
        given = [[n, target] for what, n, target in s.log[seen:] if what == "alias"]
        again = s.protect(text)
        line("protect", text=text, found=spots, out=out, back=back, unknown=unknown, given=given,
             again=None if again == out else again, probe=probe)

    for _ in range(CALLS):
        if not exact and r.random() < .1:
            s.tolerant = not s.tolerant
        do = r.random()
        if do < .62:
            text = r.choice(v.SAY).format(*r.choice(v.PEOPLE))
            protect(r.choice([str, str, str.lower])(text) if "<" not in text else text)
        elif do < .85:
            caller = r.choice("ABC")
            first, last = r.choice(v.PEOPLE)
            forms = [[first, last]] + ([["Betta"]] if first == "Elisabetta" else [])
            if first == "Rosa":
                forms = [["Rosa", "Maria", "Costa"], ["Rosa", "Costa"]]
            s.register(caller, forms)
            line("register", caller=caller, forms=forms, person=s.ids[caller])
            probe = [first, last]
            protect(f"ecco {first} {last}", probe)
            protect(f"ecco {last} {first}", probe)
            if not exact:
                protect(f"ecco {first} {last}".lower(), probe)
        elif do < .93:
            caller = r.choice("ABC")
            s.remove(caller)
            line("remove", caller=caller)
        else:
            caller = r.choice("ABC")
            if r.random() < .3:
                s.remove(caller)
                line("remove", caller=caller)
            try:
                s.erase(caller)
            except KeyError:  # only with numbers reused: two callers have one person, and the model cannot go on
                if "numbers never reused" in rules:
                    raise
                break
            line("erase", caller=caller)
    return lines


def write(name, count, rules, spans=False):
    path = MODULE / "scope/testdata" / name
    with open(path, "wb") as raw, gzip.GzipFile(filename="", mode="wb", compresslevel=9, fileobj=raw, mtime=0) as packed, \
            io.TextIOWrapper(packed, encoding="utf-8", newline="\n") as f:
        for seed in range(count):
            for entry in history(seed, rules, spans):
                f.write(json.dumps(entry, ensure_ascii=False, separators=(",", ":")) + "\n")
    print(f"{path.relative_to(ROOT)}: {path.stat().st_size} bytes")


if __name__ == "__main__":
    write("golden.jsonl.gz", HISTORIES, v.RULES, spans=True)
    for rule in sorted(v.RULES):
        write(f"broken-{rule.replace(' ', '-')}.jsonl.gz", BROKEN, v.RULES - {rule})
