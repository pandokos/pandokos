"""Memory and time of one model, in a process of its own: MULTI=folder python3 cost.py KEY

300 messages of 100 to 400 characters, made of consecutive texts of the corpus, one at a time on 2 threads.
Adds a line to MULTI/costs.jsonl. Run it alone on the machine.
"""
import json
import os
import random
import sys
import time
from pathlib import Path

from run import Model, folder, rows


def messages(count=300):
    draw = random.Random(1)
    texts = (r["text"] for r in rows("choose"))
    out = []
    while len(out) < count:
        aim, message = draw.randint(100, 400), next(texts)
        while len(message) < aim:
            message += "\n" + next(texts)
        out.append(message[:400])
    return out


def main(key):
    chosen = messages()
    began = time.perf_counter()
    model = Model(key)
    loaded = time.perf_counter() - began
    for text in chosen[:20]:
        model.tokens(text)
    times = []
    for text in chosen:
        began = time.perf_counter()
        model.tokens(text)
        times.append((time.perf_counter() - began) * 1000)
    times.sort()
    with open("/proc/self/status") as f:
        peak = next(int(line.split()[1]) for line in f if line.startswith("VmHWM:"))
    result = {"key": key, "load_s": round(loaded, 1), "p50": round(times[149], 1), "p95": round(times[284], 1),
              "peak_mb": round(peak / 1024), "file_mb": round((folder(key) / "model.onnx").stat().st_size / 2 ** 20),
              "tokenizer_mb": round((folder(key) / "tokenizer.json").stat().st_size / 2 ** 20, 1)}
    print(json.dumps(result))
    with open(Path(os.environ["MULTI"]) / "costs.jsonl", "a") as f:
        f.write(json.dumps(result) + "\n")


if __name__ == "__main__":
    main(sys.argv[1])
