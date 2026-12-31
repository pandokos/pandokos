"""Texts through Presidio, built from a configuration: python through.py CONF OUT.jsonl {choose|measure} CODE [LANG ...]

Every text is sent with the language CODE, whatever it is written in: this is how the Italian module is tried on the
texts of another language. One line a text: {"id", "spans": [[start, end, type, score, recognizer], ...]}.
"""
import json
import logging
import sys
from pathlib import Path

import pandokos_modules  # noqa: F401  (the line that the service needs too)
from presidio_analyzer import AnalyzerEngineProvider

CORPUS = Path(__file__).resolve().parents[2] / "languages/corpus"


def main(conf, out, half, code, langs):
    logging.getLogger("presidio-analyzer").setLevel(logging.ERROR)
    if "SummedModel" in Path(conf).read_text(encoding="utf-8"):
        import pandokos_model  # noqa: F401
    analyzer = AnalyzerEngineProvider(analyzer_engine_conf_file=conf).create_engine()
    with open(out, "w", encoding="utf-8") as f:
        for lang in langs:
            for row in map(json.loads, open(CORPUS / f"{lang}-{half}.jsonl", encoding="utf-8")):
                spans = [[r.start, r.end, r.entity_type, float(r.score), r.recognition_metadata["recognizer_name"]]
                         for r in analyzer.analyze(row["text"], language=code)]
                f.write(json.dumps({"id": row["id"], "spans": spans}) + "\n")


if __name__ == "__main__":
    main(*sys.argv[1:5], sys.argv[5:] or ["it", "en", "fr", "de", "es"])
