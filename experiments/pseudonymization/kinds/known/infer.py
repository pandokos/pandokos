"""Trial 4, the reading: python3 infer.py PART PARTS [SECONDS]   again until it says 0 left; one thread

For each case of cases.py, the summed probability of every label at the pointed word: the highest among its tokens.
Writes KNOWN_OUT/scores-<lang>-<half>-<first case>.npy, 500 cases each. Prints counts only.
"""
import json
import os
import sys
import time
from pathlib import Path

import numpy

from common import HALVES, HERE, LANGS, OUT, labels, whole_words

sys.path.insert(0, str(HERE.parents[1] / "languages"))
import run  # noqa: E402

SHARD = 500


def main(part, parts, seconds=10 ** 9):
    began = time.monotonic()
    run.folder = lambda key: Path(os.environ["MODEL"])
    run.MODELS["every"] = (tuple((x,) for x in labels()), 512, 64)
    model = None
    todo = []
    for half in HALVES:
        for lang in LANGS:
            with open(OUT / f"cases-{lang}-{half}.jsonl", encoding="utf-8") as f:
                cases = [json.loads(x) for x in f]
            todo += [(lang, half, i, cases[i:i + SHARD]) for i in range(0, len(cases), SHARD)]
    left = 0
    for lang, half, i, cases in todo[part::parts]:
        path = OUT / f"scores-{lang}-{half}-{i:05}.npy"
        if path.exists():
            continue
        if time.monotonic() - began > seconds:
            left += 1
            continue
        model = model or run.Model("every", 1)
        out = numpy.zeros((len(cases), len(labels())), numpy.float32)
        for n, case in enumerate(cases):
            for a, b, *p in model.tokens(case["text"]):
                a, b = whole_words(case["text"], a, b)
                if a < case["end"] and b > case["start"]:
                    out[n] = numpy.maximum(out[n], p)
        with open(str(path) + ".part", "wb") as f:
            numpy.save(f, out)
        os.replace(str(path) + ".part", path)
    print(f"part {part}: {left} left, {time.monotonic() - began:.0f} s", flush=True)


if __name__ == "__main__":
    main(*map(int, sys.argv[1:]))
