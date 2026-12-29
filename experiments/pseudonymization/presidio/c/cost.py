"""Time and peak memory of a configuration in a process of its own: python cost.py CONF messages.json [CODE]

The 300 messages of ../a/messages.py one at a time after 20 to warm up, 2 threads, in process.
"""
import json
import logging
import sys
import time

import pandokos_modules  # noqa: F401
from presidio_analyzer import AnalyzerEngineProvider

conf, messages, code = (sys.argv[1:] + ["it"])[:3]
logging.getLogger("presidio-analyzer").setLevel(logging.ERROR)
if "SummedModel" in open(conf, encoding="utf-8").read():
    import pandokos_model  # noqa: F401
began = time.perf_counter()
analyzer = AnalyzerEngineProvider(analyzer_engine_conf_file=conf).create_engine()
messages = json.load(open(messages, encoding="utf-8"))
for text in messages[:20]:
    analyzer.analyze(text, language=code)
loaded, times = time.perf_counter() - began, []
for text in messages:
    began = time.perf_counter()
    analyzer.analyze(text, language=code)
    times.append((time.perf_counter() - began) * 1000)
times.sort()
with open("/proc/self/status") as f:
    peak = next(int(line.split()[1]) for line in f if line.startswith("VmHWM:")) // 1024
print(json.dumps({"load_s": round(loaded, 1), "p50": round(times[149], 2), "p95": round(times[284], 2), "peak_mb": peak}))
