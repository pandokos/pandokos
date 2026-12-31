"""Time of a text and peak memory of the whole of each design: python3 cost.py [ONE DESIGN]

Texts of the `choose` halves, 50 a pair. Without argument: three runs of each design in processes of their own, in
turns, and the median. 2 threads for the network. Prints what else was running: on a busy machine the times are not results.
"""
import json
import os
import resource
import statistics
import subprocess
import sys
import time

WAYS = ("P", "N", "model")


def one(way):
    from halves import PAIRS, rows
    import stacks
    if way == "model":
        model = stacks.the_model(2)
        find = lambda text, pair: stacks.read(text, model.tokens(text), stacks.D["reading_a"])
    else:
        find = stacks.presidio_stack(2) if way == "P" else stacks.plain_stack(2)
    texts = [(r["text"], p) for p in PAIRS for r in rows(p, "choose")[::len(rows(p, "choose")) // 50][:50]]
    for pair in PAIRS:
        find("warm up 02 1234 5678 a@b.it", pair)
    times = []
    for text, pair in texts:
        began = time.perf_counter()
        find(text, pair)
        times.append(1000 * (time.perf_counter() - began))
    times.sort()
    n = len(times)
    print(json.dumps({"texts": n, "p50": times[n // 2], "p95": times[int(.95 * n)], "mean": statistics.mean(times),
                      "peak_mb": resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / 1024}))


if __name__ == "__main__":
    if sys.argv[1:]:
        sys.exit(one(sys.argv[1]))
    print("load before:", *(f"{x:.1f}" for x in os.getloadavg()), "on", os.cpu_count(), "CPUs")
    top = subprocess.run(["ps", "-eo", "pcpu,args", "--sort=-pcpu"], capture_output=True, text=True).stdout.splitlines()[1:]
    for line in top:
        if float(line.split()[0]) > 20 and "cost.py" not in line:
            print("  also running:", line.split()[0], "%", os.path.basename(line.split()[1]), os.path.basename(line.split()[-2]))
    got = {w: [] for w in WAYS}
    for turn in range(3):
        for w in WAYS:
            p = subprocess.run([sys.executable, "-B", __file__, w], capture_output=True, text=True, check=True)
            got[w].append(json.loads(p.stdout.splitlines()[-1]))
            print(turn, w, {k: round(v, 1) for k, v in got[w][-1].items()}, flush=True)
    for w, r in got.items():
        print("median", w, {k: round(statistics.median(x[k] for x in r), 1) for k in r[0]})
    print("load after:", *(f"{x:.1f}" for x in os.getloadavg()))
