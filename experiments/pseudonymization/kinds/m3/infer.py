"""One pass of the model over the `choose` halves, keeping every label: python3 infer.py PART PARTS [SECONDS]

Writes OUT/<pair>-<first row>.npz, 250 texts each: `counts` (tokens of each text), `offsets` (tokens x 2) and `probs`
(tokens x labels, B- and I- summed; O is what is left). Shards already there are skipped; with SECONDS it stops
before starting a shard after that time, so that it can be run again until nothing is left. Uses one thread.
"""
import os
import sys
import time

import numpy

from common import OUT, PAIRS, labels, model, rows

SHARD = 250


def main(part, parts, seconds=10 ** 9):
    began = time.monotonic()
    OUT.mkdir(parents=True, exist_ok=True)
    names = labels()
    every = {pair: rows(pair) for pair in PAIRS}
    shards = [(pair, a) for pair in PAIRS for a in range(0, len(every[pair]), SHARD)]
    reader = None
    for pair, a in shards[part::parts]:
        path = OUT / f"{pair}-{a:05d}.npz"
        if path.exists():
            continue
        if time.monotonic() - began > seconds:
            break
        reader = reader or model([(n,) for n in names], 1)
        got = [reader.tokens(r["text"]) for r in every[pair][a:a + SHARD]]
        flat = [t for tokens in got for t in tokens]
        with open(str(path) + ".part", "wb") as f:
            numpy.savez(f, counts=numpy.array([len(t) for t in got]),
                        offsets=numpy.array([t[:2] for t in flat], dtype=numpy.int32),
                        probs=numpy.array([t[2:] for t in flat], dtype=numpy.float32))
        os.replace(str(path) + ".part", path)
        print(path.name, f"{time.monotonic() - began:.0f} s", flush=True)
    left = sum(not (OUT / f"{p}-{a:05d}.npz").exists() for p, a in shards[part::parts])
    print(f"part {part}: {left} shards left")


if __name__ == "__main__":
    main(*map(int, sys.argv[1:]))
