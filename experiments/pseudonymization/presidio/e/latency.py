"""Time and peak memory of the stock analyzer, in a process of its own, as ../a/latency.py measures.

    python latency.py {lg|sm} messages.json LANG [LANG ...]

messages.json: written by ../a/messages.py. The 300 messages one at a time, after 20 to warm up (with several
languages, every model is warmed up; the times are those of the first language). Run it alone on the machine.
"""
import os

for _name in ("OMP_NUM_THREADS", "OPENBLAS_NUM_THREADS", "BLIS_NUM_THREADS", "MKL_NUM_THREADS"):
    os.environ[_name] = "2"

import json  # noqa: E402
import sys  # noqa: E402
import time  # noqa: E402

sys.dont_write_bytecode = True


def status(key):
    with open("/proc/self/status") as f:
        return next(int(line.split()[1]) for line in f if line.startswith(key + ":")) // 1024


def main(size, path, *langs):
    chosen = json.load(open(path, encoding="utf-8"))
    began = time.perf_counter()
    import engine
    analyzer = engine.build(langs, size)
    loaded = time.perf_counter() - began
    for lang in langs:
        for text in chosen[:20]:
            analyzer.analyze(text, language=lang, entities=engine.ENTITIES)
    times = []
    for text in chosen:
        began = time.perf_counter()
        analyzer.analyze(text, language=langs[0], entities=engine.ENTITIES)
        times.append((time.perf_counter() - began) * 1000)
    times.sort()
    print(json.dumps({"size": size, "languages": list(langs), "load_s": round(loaded, 1), "p50": round(times[149], 1),
                      "p95": round(times[284], 1), "peak_mb": status("VmHWM"), "rss_mb": status("VmRSS")}))


if __name__ == "__main__":
    main(*sys.argv[1:])
