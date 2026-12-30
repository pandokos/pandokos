"""The code of ../m3 pointed at one half of the texts: `use(half)` before anything else of ../m3 is imported.

KINDS_DATA is the folder of ../build.py, M4_OUT the folder of everything written here, MODEL the 8-bit model of
../../languages. The probabilities of the `choose` halves are those of ../m3 (KINDS_OUT), read and not made again.
"""
import json
import os
import sys
from pathlib import Path

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
M4 = Path(os.environ.get("M4_OUT", "/tmp/pandokos-kinds/m4-out"))
DATA = Path(os.environ.get("KINDS_DATA", "/tmp/pandokos-kinds"))
PAIRS = ("it-IT", "en-GB", "en-US", "fr-FR", "de-DE", "es-ES")
HALVES = ("choose", "measure")


def rows(pair, half):
    with open(DATA / f"{pair}-{half}.jsonl", encoding="utf-8") as f:
        return [json.loads(line) for line in f]


def use(half, pairs=PAIRS):
    """The module `common` of ../m3 on one half. Imported here and not above: ../../presidio has a `common` too."""
    sys.path.insert(0, str(HERE.parent / "m3"))
    sys.modules.pop("common", None)
    import common as m3
    m3.rows = lambda pair: rows(pair, half)
    if half == "measure":
        m3.OUT = M4 / "probs"
    m3.PAIRS = tuple(pairs)
    return m3


def m3_out():
    return Path(os.environ.get("KINDS_OUT", "/tmp/pandokos-kinds/m3-out"))
