"""Time and memory of one engine: PY=python of the engine; python3 cost.py ENGINE PORT

Starts the server (serve.sh), so it needs MODEL and NAMES. The texts are of the `choose` halves of KINDS_DATA, one a request.
"""
import os
import random
import subprocess
import sys
import time
from pathlib import Path

from client import analyze, call, every_kind
from collect import PAIRS, rows

HERE = Path(__file__).resolve().parent


def memory(pid):
    lines = dict(x.split(":", 1) for x in Path(f"/proc/{pid}/status").read_text().splitlines())
    return "/".join(str(round(int(lines[k].split()[0]) / 1024)) for k in ("VmRSS", "VmHWM"))


def times(port, texts, kinds, n=None):
    out = []
    for pair, text in texts[:n]:
        began = time.perf_counter()
        analyze(port, [text], [k for k in every_kind_of[pair[3:]] if k in kinds or kinds == "all"], *pair.split("-"), timeout_ms=120000)
        out.append(1000 * (time.perf_counter() - began))
    out.sort()
    return f"{out[len(out) // 2]:.1f} | {out[int(len(out) * .95)]:.1f}"


def main(engine, port):
    began = time.perf_counter()
    pid = int(subprocess.run([str(HERE / "serve.sh"), engine, str(port), f"/tmp/cost-{engine}.log"], capture_output=True, text=True, check=True).stdout)
    try:
        ready = time.perf_counter() - began
        first = memory(pid)
        every_kind_of.update({p[3:]: every_kind(port, p[3:]) for p in PAIRS})
        r = random.Random("cost")
        texts = [(p, t["text"]) for p in PAIRS for t in r.sample(rows(p, "choose"), 50)]
        r.shuffle(texts)
        short = [t for t in texts if len(t[1]) <= 200]
        line = "\n".join(t for _, t in texts)
        long = [("it-IT", line[i * 1000:i * 1000 + 20000]) for i in range(5)]
        print(f"load average {os.getloadavg()[0]:.2f}, {engine}: ready in {ready:.1f} s; memory at start (now/highest) {first} MB")
        print("| engine | request | p50 ms | p95 ms |\n|---|---|---|---|")
        for what, some, kinds in (("short, every kind", short, "all"), ("short, person", short, ["person"]), ("short, tax_code", short, ["tax_code"]),
                                  ("20,000 characters, every kind", long, "all"), ("20,000 characters, tax_code", long, ["tax_code"])):
            print(f"| {engine} | {what} ({len(some)}) | {times(port, some, kinds)} |", flush=True)
        print(f"memory at the end (now/highest) {memory(pid)} MB; {call(port + 1, '/readyz')[1]}")
    finally:
        os.kill(pid, 15)


every_kind_of = {}
if __name__ == "__main__":
    main(sys.argv[1], int(sys.argv[2]))
