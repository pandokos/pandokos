"""Every text of a half through the contract: python3 collect.py PORT ENGINE HALF [PAIR...]

Writes CONTRACT_OUT/findings-ENGINE-PAIR-HALF.json: for each text its findings, positions and kinds only, no text.
KINDS_DATA is the folder of ../../kinds/build.py. All the kinds that the country has are asked.
"""
import json
import os
import sys
from pathlib import Path

from client import analyze, batches, every_kind

DATA = Path(os.environ.get("KINDS_DATA", "/tmp/pandokos-kinds"))
OUT = Path(os.environ.get("CONTRACT_OUT", "/tmp/pandokos-kinds/contract-out"))
PAIRS = tuple(os.environ.get("PAIRS", "it-IT en-GB en-US fr-FR de-DE es-ES").split())


def rows(pair, half):
    with open(DATA / f"{pair}-{half}.jsonl", encoding="utf-8") as f:
        return [json.loads(line) for line in f]


def main(port, engine, half, *pairs):
    OUT.mkdir(parents=True, exist_ok=True)
    for pair in pairs or PAIRS:
        language, country = pair.split("-")
        kinds, out = every_kind(port, country), []
        for some in batches(rows(pair, half)):
            for r in analyze(port, [t["text"] for t in some], kinds, language, country):
                out.append([[f["start"], f["end"], f["kind"], bool(f.get("canonical")),
                             [[p["start"], p["end"], p["role"]] for p in f.get("parts", ())]] for f in r["findings"]])
        (OUT / f"findings-{engine}-{pair}-{half}.json").write_text(json.dumps(out))
        print(pair, len(out), "texts", sum(map(len, out)), "findings", flush=True)


if __name__ == "__main__":
    main(int(sys.argv[1]), *sys.argv[2:])
