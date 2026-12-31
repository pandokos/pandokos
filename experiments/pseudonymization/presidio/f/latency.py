"""Time and peak memory of one variant in a process of its own, as ../a/latency.py measures.

    python latency.py {0|1|2} messages.json LANG [LANG ...] [--share]

The 300 messages of ../a/messages.py one at a time as "en" (or the first LANG), after 20 to warm up every language,
2 threads. Rules and model, the model's recognizer threshold 0.3. Run it alone on the machine.
"""
import json
import os
import sys
import time

for _name in ("OMP_NUM_THREADS", "OPENBLAS_NUM_THREADS", "BLIS_NUM_THREADS", "MKL_NUM_THREADS"):
    os.environ[_name] = "2"
sys.dont_write_bytecode = True


def status(key):
    with open("/proc/self/status") as f:
        return next(int(line.split()[1]) for line in f if line.startswith(key + ":")) // 1024


def main(args):
    shared = "--share" in args
    variant, path, *langs = [x for x in args if x != "--share"]
    chosen = json.load(open(path, encoding="utf-8"))
    began = time.perf_counter()
    import torch
    torch.set_num_threads(2)
    import engine
    analyzer = engine.build(variant, langs, shared=shared)
    loaded = time.perf_counter() - began
    for lang in langs:
        for text in chosen[:20]:
            analyzer.analyze(text, language=lang)
    first = "en" if "en" in langs else langs[0]
    times = []
    for text in chosen:
        began = time.perf_counter()
        analyzer.analyze(text, language=first)
        times.append((time.perf_counter() - began) * 1000)
    times.sort()
    if variant == "2":
        models = {id(analyzer.nlp_engine.nlp[x].get_pipe("presidio_hf_token_pipe").pipeline.model) for x in langs}
    else:
        models = {id(r.ner_pipeline.model) for r in analyzer.registry.recognizers
                  if type(r).__name__ == "HuggingFaceNerRecognizer"}
    print(json.dumps({"variant": variant, "languages": len(langs), "shared": shared, "models": len(models),
                      "load_s": round(loaded, 1), "p50": round(times[149], 1), "p95": round(times[284], 1),
                      "peak_mb": status("VmHWM"), "rss_mb": status("VmRSS")}))


if __name__ == "__main__":
    main(sys.argv[1:])
