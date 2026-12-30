"""Time of one text with 2 threads, all groups against names and addresses: python3 cost.py [TEXTS PER PAIR]

Both readings run the same network once; they differ only in the columns of probabilities that are summed. Each
text is timed with both, one after the other and in turns, so that other load on the machine falls on both.
"""
import os
import sys
import time

import numpy

from common import FINAL, PAIRS, model, rows, table

FEW = ("person", "address", "place")


def main(each=100):
    texts = [r["text"] for p in PAIRS for r in rows(p)[::len(rows(p)) // each][:each]]
    readers = {"all groups": model([g for g in FINAL.values()], 2), "names and addresses": model(
        [FINAL[k] for k in FEW], 2)}
    for reader in readers.values():
        reader.tokens(texts[0])
    times = {k: [] for k in readers}
    for i, text in enumerate(texts):
        for name in list(readers)[::1 if i % 2 else -1]:
            began = time.perf_counter()
            readers[name].tokens(text)
            times[name].append(1000 * (time.perf_counter() - began))
    print(f"{len(texts)} texts, mean {numpy.mean([len(t) for t in texts]):.0f} characters, longest "
          f"{max(map(len, texts))}; load average {os.getloadavg()[0]:.1f} on {os.cpu_count()} CPUs\n")
    print(table(["reading", "p50 ms", "p95 ms", "mean ms"],
                [[k, *(f"{numpy.percentile(v, q):.1f}" for q in (50, 95)), f"{numpy.mean(v):.1f}"]
                 for k, v in times.items()]))


if __name__ == "__main__":
    main(*map(int, sys.argv[1:]))
