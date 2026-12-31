"""Run the stock analyzer over the `measure` half of each language: python analyze.py {lg|sm} OUT.jsonl

One line per message: {"id": ..., "spans": [[start, end, type, score], ...]}, the form of ../a/analyze.py.
Each text is sent with its own language, to the model of that language.
"""
import json
import sys
from pathlib import Path

sys.dont_write_bytecode = True
import engine  # noqa: E402

CORPUS = Path(__file__).resolve().parent.parent.parent / "languages" / "corpus"


def main(size, out_path):
    with open(out_path, "w", encoding="utf-8") as out:
        for lang in engine.LANGS:
            analyzer = engine.build([lang], size)
            print(lang, "recognizers asked:",
                  sorted({r.name for r in analyzer.registry.get_recognizers(language=lang, entities=engine.ENTITIES)}),
                  file=sys.stderr)
            for line in open(CORPUS / f"{lang}-measure.jsonl", encoding="utf-8"):
                row = json.loads(line)
                got = analyzer.analyze(row["text"], language=lang, entities=engine.ENTITIES)
                out.write(json.dumps({"id": row["id"], "spans": [[r.start, r.end, r.entity_type, float(r.score)]
                                                                for r in got]}) + "\n")


if __name__ == "__main__":
    main(*sys.argv[1:])
