"""python tables.py NAME=predictions.jsonl ... : names, addresses and harmless words per language, at 0.3 and 0.5.

Only what the model's recognizer returns is counted as a name or an address (PERSON; STREET_ADDRESS, POSTCODE,
LOCATION), with trial A's scorer. No rule recognizer returns these types.
"""
import json
import sys
from pathlib import Path

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "a"))
import report  # noqa: E402

score = report.score
rows = score.read_rows("measure")
for t in (0.3, 0.5):
    lines = []
    for arg in sys.argv[1:]:
        name, path = arg.split("=", 1)
        preds = {p["id"]: [s[:4] for s in p["spans"]] for p in map(json.loads, open(path, encoding="utf-8"))}
        got = report.records(rows, preds, False)
        for label, title in (("person", "names %"), ("address", "addresses %")):
            counts = score.by_language(got, label, t)
            lines.append([name, title] + [score.pct(*counts[x]) for x in score.LANGS] + [score.pct(score.mean(counts))])
        rates = [score.false_rate([r for r in got if r["lang"] == x], t) for x in score.LANGS]
        lines.append([name, "harmless /100"] + [score.pct(*r) for r in rates] + [score.pct(*score.false_rate(got, t))])
    print(f"threshold {t}\n" + score.table(["variant", "", *score.LANGS, "mean (harmless: pooled)"], lines))
