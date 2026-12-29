"""Time and peak memory of the analyzer in a process of its own, as ../../languages/cost.py measures the model.

    cd MODELS && python latency.py CONF messages.json [--ort] [--share]

The 300 messages one at a time, after 20 to warm up, 2 threads. With several languages in CONF every language is
warmed up, so that every copy of the model is used. Run it alone on the machine.
"""
import argparse
import json
import os
import sys
import time

os.environ.setdefault("OMP_NUM_THREADS", "2")
sys.dont_write_bytecode = True


def status(key):
    with open("/proc/self/status") as f:
        return next(int(line.split()[1]) for line in f if line.startswith(key + ":")) // 1024


def main():
    p = argparse.ArgumentParser()
    p.add_argument("conf")
    p.add_argument("messages")
    p.add_argument("--ort", action="store_true")
    p.add_argument("--share", action="store_true")
    a = p.parse_args()
    chosen = json.load(open(a.messages, encoding="utf-8"))
    began = time.perf_counter()
    import torch
    torch.set_num_threads(2)
    if a.ort:
        import ort_hook  # noqa: F401
    if a.share:
        import share_hook  # noqa: F401
    from presidio_analyzer import AnalyzerEngineProvider
    analyzer = AnalyzerEngineProvider(analyzer_engine_conf_file=a.conf).create_engine()
    loaded = time.perf_counter() - began
    languages = analyzer.supported_languages
    for language in languages:
        for text in chosen[:20]:
            analyzer.analyze(text, language=language)
    times = []
    for text in chosen:
        began = time.perf_counter()
        analyzer.analyze(text, language=languages[0])
        times.append((time.perf_counter() - began) * 1000)
    times.sort()
    models = {id(r.ner_pipeline.model) for r in analyzer.registry.recognizers}
    print(json.dumps({"load_s": round(loaded, 1), "p50": round(times[149], 1), "p95": round(times[284], 1),
                      "peak_mb": status("VmHWM"), "rss_mb": status("VmRSS"), "languages": len(languages),
                      "models": len(models), "threads": torch.get_num_threads()}))


if __name__ == "__main__":
    main()
