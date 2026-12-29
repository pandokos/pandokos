"""Run the analyzer over one half of the five-language corpus and keep what it returns.

    cd MODELS && python analyze.py CONF OUT {choose|measure} [--every N] [--ort] [--authors redact.py]

One line per message: {"id": ..., "spans": [[start, end, type, score], ...]}. All messages are sent with the
language "en": the recognizer is the same for every language.
"""
import argparse
import importlib.util
import json
import sys
import time
from pathlib import Path

CORPUS = Path(__file__).resolve().parent.parent.parent / "languages" / "corpus"
LANGS = ("it", "en", "fr", "de", "es")


def engine(conf, ort=False, authors=None):
    if authors:
        from presidio_analyzer import AnalyzerEngine, RecognizerRegistry
        from presidio_analyzer.nlp_engine import NlpEngineProvider
        spec = importlib.util.spec_from_file_location("redact", authors)
        redact = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(redact)
        nlp = NlpEngineProvider(nlp_configuration={"nlp_engine_name": "no_op",
                                                   "models": [{"lang_code": "en", "model_name": "no_op"}]}).create_engine()
        registry = RecognizerRegistry(supported_languages=["en"])
        # threshold 0 keeps every span; their merge runs before their threshold, so filtering later is the same
        registry.add_recognizer(redact.presidio_recognizer("pii-redactor-base", threshold=0.0))
        return AnalyzerEngine(registry=registry, nlp_engine=nlp, supported_languages=["en"])
    if ort:
        import ort_hook  # noqa: F401
    from presidio_analyzer import AnalyzerEngineProvider
    return AnalyzerEngineProvider(analyzer_engine_conf_file=conf).create_engine()


def main():
    p = argparse.ArgumentParser()
    p.add_argument("conf")
    p.add_argument("out")
    p.add_argument("half", choices=("choose", "measure"))
    p.add_argument("--every", type=int, default=1)
    p.add_argument("--ort", action="store_true")
    p.add_argument("--authors")
    a = p.parse_args()
    analyzer = engine(a.conf, a.ort, a.authors)
    with open(a.out, "w", encoding="utf-8") as out:
        for lang in LANGS:
            began = time.monotonic()
            rows = [json.loads(x) for x in open(CORPUS / f"{lang}-{a.half}.jsonl", encoding="utf-8")][::a.every]
            for row in rows:
                found = analyzer.analyze(row["text"], language="en")
                out.write(json.dumps({"id": row["id"], "spans": [[r.start, r.end, r.entity_type, round(float(r.score), 6)]
                                                                for r in found]}) + "\n")
            out.flush()
            print(f"{lang}: {len(rows)} rows in {time.monotonic() - began:.0f} s", file=sys.stderr, flush=True)


if __name__ == "__main__":
    main()
