"""What rules.py returns on a corpus, for the parity test of the Go rules: from the repository's root,

    python3 experiments/pseudonymization/golden.py MODEL_DIGEST_HEX

It reads test/recognizer/corpus, the recorded answers of that model and the product's lists of names, writes
rules/testdata/parity/<set>.golden.jsonl.gz and holdout-nospans, and prints the holdout's counts for expected.json.
Spans are [start, end, "name" or "address"], one for each word, in code points."""
import gzip, json, sys
from pathlib import Path
sys.dont_write_bytecode = True
import rules, score

module, corpus = Path("internal/modules/pseudonymization"), Path("test/recognizer/corpus")
read = lambda f: [line.split("\t") for line in (module / "names/data" / f).read_text(encoding="utf-8").split("\n")[:-1]]
lists = rules.Lists({"first": [r[0] for r in read("first.txt")], "last": [r[0] for r in read("last.txt")],
                     "comuni": [r[0] for r in read("towns.txt")], "vocab": {w: int(n) for w, n in read("common.txt")}})

def find(text, spans):
    """rules.find, and for each word it returns whether it is part of an address, which it does not say."""
    seen = {}
    def watch(frame, event, _):
        if event == "return" and frame.f_code is rules.find.__code__:
            seen.update({m: p for m, p in zip(frame.f_locals["marks"], frame.f_locals["place"])})
    sys.setprofile(watch)
    found = rules.find(text, spans, lists)
    sys.setprofile(None)
    return [[a, b, "address" if seen[a, b] else "name"] for a, b, _ in found]

for name in ("tuning", "holdout", "structured", "edge", "holdout-nospans"):
    rows = [json.loads(line) for line in open(corpus / f"{name.removesuffix('-nospans')}.jsonl", encoding="utf-8", newline="\n")]
    answers = {}
    if not name.endswith("-nospans"):
        with gzip.open(f"test/recognizer/recorded/{sys.argv[1]}/{name}.jsonl.gz", "rt", encoding="utf-8") as f:
            answers = {r["id"]: [(a, b, s) for a, b, _, s in r["spans"]] for r in map(json.loads, f)}
    out = {row["id"]: find(row["text"], answers[row["id"]] if answers else []) for row in rows}
    content = "".join(json.dumps({"id": i, "spans": s}) + "\n" for i, s in out.items())
    (module / "rules/testdata/parity" / f"{name}.golden.jsonl.gz").write_bytes(gzip.compress(content.encode(), mtime=0))
    if name == "holdout":
        hit, false, _ = score.score(rows, {i: [(a, b, 1.0) for a, b, _ in s] for i, s in out.items()}, .5)
        print(json.dumps({"names": dict(zip(("covered", "total"), hit["person"])),
                          "addresses": dict(zip(("covered", "total"), hit["address"])), "harmless_words": false}))
        for key, (k, n) in sorted(hit.items()):
            if key in ("person", "address") or key.startswith("person:"):
                print(f"{key:26} {k:5}/{n:<5} at least {score.low(k, n):.1%}", file=sys.stderr)
        print("harmless words", false, file=sys.stderr)
