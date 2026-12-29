"""Where the memory goes, and how it grows with the texts: cd MODELS && python memory.py CONF [--ort]

Resident memory (MB) after each step. The last step sends every token id of the model through it: the upper
bound of what traffic can make resident when the weights are a memory-mapped file.
"""
import json
import os
import sys
from pathlib import Path

os.environ.setdefault("OMP_NUM_THREADS", "2")
sys.dont_write_bytecode = True
CORPUS = Path(__file__).resolve().parent.parent.parent / "languages" / "corpus"


def rss():
    with open("/proc/self/status") as f:
        return next(int(line.split()[1]) for line in f if line.startswith("VmRSS:")) // 1024


steps = {"python": rss()}
import torch  # noqa: E402

torch.set_num_threads(2)
steps["import torch"] = rss()
import transformers  # noqa: E402, F401
from transformers import AutoTokenizer, pipeline  # noqa: E402, F401

steps["import transformers"] = rss()
from presidio_analyzer import AnalyzerEngineProvider  # noqa: E402

steps["import presidio_analyzer"] = rss()
tokenizer = AutoTokenizer.from_pretrained("pii-redactor-base")
steps["a tokenizer alone"] = rss()
del tokenizer
if "--ort" in sys.argv:
    import ort_hook  # noqa: E402, F401
    steps["import onnxruntime, optimum"] = rss()
analyzer = AnalyzerEngineProvider(analyzer_engine_conf_file=sys.argv[1]).create_engine()
steps["analyzer built"] = rss()
analyzer.analyze("mi chiamo Anna Rossi, via Roma 12", language="en")
steps["one message"] = rss()
for path in sorted(CORPUS.glob("*-measure.jsonl")):
    for line in open(path, encoding="utf-8").readlines()[::5]:
        analyzer.analyze(json.loads(line)["text"], language="en")
steps["990 messages of the corpus"] = rss()
if "--ort" not in sys.argv:  # ONNX Runtime has the whole file in memory from the start
    model = analyzer.registry.recognizers[0].ner_pipeline.model
    with torch.inference_mode():
        for start in range(0, model.config.vocab_size, 512):
            ids = torch.arange(start, min(start + 512, model.config.vocab_size))[None]
            model(input_ids=ids, attention_mask=torch.ones_like(ids))
    steps["every token id once, 512 at a time"] = rss()
print(json.dumps(steps))
