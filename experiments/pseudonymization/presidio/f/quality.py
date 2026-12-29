"""python quality.py VARIANT OUT [--aggregation max]: the five `measure` halves, every span the variant returns.

Variant 0 gets every text as "en", as in trial A; variants 1 and 2 get the language of the text.
Thresholds are 0 here and applied by tables.py.
"""
import argparse
import json
import sys
import time

import torch

import engine

torch.set_num_threads(2)
p = argparse.ArgumentParser()
p.add_argument("variant")
p.add_argument("out")
p.add_argument("--aggregation", default="simple")
p.add_argument("--lang", choices=engine.LANGS, help="one language per run; OUT is then appended to")
p.add_argument("--no-rules", action="store_true", help="only the model, as trial A configured it")
a = p.parse_args()
out = open(a.out, "a" if a.lang else "w", encoding="utf-8")
corpus = engine.HERE.parent.parent / "languages" / "corpus"
langs = ("en",) if a.variant == "0" else engine.LANGS
analyzer = engine.build(a.variant, langs, threshold=0.0, aggregation=a.aggregation, shared=True, rules=not a.no_rules)
for lang in [a.lang] if a.lang else engine.LANGS:
    began = time.monotonic()
    for line in open(corpus / f"{lang}-measure.jsonl", encoding="utf-8"):
        row = json.loads(line)
        found = analyzer.analyze(row["text"], language="en" if a.variant == "0" else lang,
                                 return_decision_process=True)
        out.write(json.dumps({"id": row["id"], "spans": [
            [r.start, r.end, r.entity_type, round(float(r.score), 6),
             r.recognition_metadata["recognizer_name"],
             r.analysis_explanation.supportive_context_word if r.analysis_explanation else ""] for r in found]}) + "\n")
    out.flush()
    print(lang, round(time.monotonic() - began), "s", file=sys.stderr, flush=True)
