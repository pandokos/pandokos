"""Do context words change anything? The rule recognizers on trial B's inputs, without and with spaCy sm.

python context.py SET ...        findings of both engines to $F_OUT/context-SET-{recognizers}.jsonl

recognizers: "six", trial B's six structured kinds as ../b/common.py builds them (phone region IT, language it);
"default", what load_predefined_recognizers gives each language. No model. it-choose.jsonl, which trial B also
read, is left out.
"""
import ast
import json
import os
import re
import sys
from pathlib import Path

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
OUT = Path(os.environ.setdefault("F_OUT", "/tmp/presidio-f"))
os.environ["B_OUT"] = str(OUT)
sys.path.insert(0, str(HERE.parent / "b"))

from common import load, six  # noqa: E402  (also keeps tldextract off the network)
from presidio_analyzer import AnalyzerEngine, RecognizerRegistry, predefined_recognizers as predefined  # noqa: E402
from presidio_analyzer.nlp_engine import NlpEngineProvider  # noqa: E402
from presidio_analyzer.predefined_recognizers import SpacyRecognizer  # noqa: E402

from engine import LANGS, spacy_model  # noqa: E402

C = "experiments/pseudonymization/corpus/"
T = "test/recognizer/corpus/"
L = "experiments/pseudonymization/languages/corpus/"
SETS = {
    "structured-measure": [C + "structured-measure.jsonl"],
    "structured-mistyped": [C + "structured-mistyped.jsonl"],
    "structured-negative": [C + "structured-negative.jsonl"],
    "conversations": [C + "holdout.jsonl", C + "test.jsonl"],
    "other-italian": [L + "it-measure.jsonl", T + "final.jsonl", T + "medical.jsonl", T + "long.jsonl",
                      T + "edge.jsonl", T + "alphabets.jsonl"],
    **{f"five-{x}": [L + f"{x}-measure.jsonl"] for x in LANGS},
    # what ../b/causes.py draws: the tax codes again with a town code that the expression accepts
    "redrawn-measure": [C + "structured-measure.jsonl"],
    "redrawn-mistyped": [C + "structured-mistyped.jsonl"],
    "redrawn-conversations": [C + "holdout.jsonl", C + "test.jsonl"],
    # the invented strings of ../b/phones.py and ../b/protect.py, without labels
    "b-lists": ["phones.py", "protect.py"],
}


def from_script(name, wanted):
    """Functions and values of a script of trial B that measures when imported."""
    tree = ast.parse((HERE.parent / "b" / name).read_text(encoding="utf-8"))
    tree.body = [x for x in tree.body if isinstance(x, ast.FunctionDef) and x.name in wanted
                 or isinstance(x, ast.Assign) and any(getattr(t, "id", getattr(getattr(t, "elts", [None])[0], "id", ""))
                                                      in wanted for t in x.targets)]
    space = {"predefined": predefined, "re": re}
    exec(compile(tree, name, "exec"), space)
    return space


def rows_of(name, path):
    if name == "b-lists":
        if path == "phones.py":
            got = from_script(path, ("PHONES", "OTHERS"))
            texts = [t for s in got["PHONES"] + got["OTHERS"] for t in (s, f"ecco {s} come detto")]
        else:
            got = from_script(path, ("check", "tax", "vat", "bad", "spaced", "omocodia", "TAX", "u1", "VAT"))
            texts = got["TAX"] + got["VAT"]
        return [{"id": i, "text": t, "entities": []} for i, t in enumerate(texts)]
    if not name.startswith("redrawn-"):
        return load(path)
    redraw = from_script("causes.py", ("check", "right_check", "redraw"))["redraw"]
    rows = []
    for row in load(path):
        values = [e for e in row["entities"] if e["label"] == "tax_code"]
        for e in values:
            row["text"] = row["text"][:e["start"]] + redraw(row["text"][e["start"]:e["end"]]) + row["text"][e["end"]:]
        if values:
            rows.append(row)
    return rows


def engines(langs=LANGS):
    out = {}
    for name, conf in (("noop", {"nlp_engine_name": "no_op",
                                  "models": [{"lang_code": x, "model_name": "no_op"} for x in langs]}),
                       ("spacy", {"nlp_engine_name": "spacy",
                                  "models": [{"lang_code": x, "model_name": spacy_model(x)} for x in langs]})):
        nlp = NlpEngineProvider(nlp_configuration=conf).create_engine()
        default = RecognizerRegistry(supported_languages=list(langs))
        default.load_predefined_recognizers(languages=list(langs), nlp_engine=nlp)
        sets = {"default": [r for r in default.recognizers if not isinstance(r, SpacyRecognizer)],
                "six": six(language="it") if "it" in langs else []}
        built = {}
        for which, recognizers in sets.items():
            registry = RecognizerRegistry(supported_languages=list(langs) if which == "default" else ["it"])
            registry.recognizers = recognizers
            if which == "six":
                built[which] = AnalyzerEngine(registry=registry, nlp_engine=nlp, supported_languages=["it"])
            else:
                built[which] = AnalyzerEngine(registry=registry, nlp_engine=nlp, supported_languages=list(langs))
        out[name] = (nlp, built)
    return out


def findings(results, text):
    return [{"start": r.start, "end": r.end, "type": r.entity_type, "score": round(float(r.score), 4),
             "word": (r.analysis_explanation.supportive_context_word if r.analysis_explanation else "") or "",
             "value": text[r.start:r.end]} for r in results]


def main(names):
    both = engines()
    for name in names:
        italian = not name.startswith("five-")
        lang = "it" if italian else name[5:]
        ways = ["six", "default"] if name == "structured-negative" else ["six"] if italian else ["default"]
        files = {w: open(OUT / f"context-{name}-{w}.jsonl", "w", encoding="utf-8") for w in ways}
        for path in SETS[name]:
            for row in rows_of(name, path):
                got = {w: {"id": f"{path}#{row['id']}", "lang": lang, "text": row["text"],
                           "gold": row.get("entities", [])} for w in ways}
                for engine_name, (nlp, built) in both.items():
                    artifacts = nlp.process_text(row["text"], lang)
                    for w in ways:
                        got[w][engine_name] = findings(built[w].analyze(
                            row["text"], language=lang, score_threshold=0, nlp_artifacts=artifacts,
                            return_decision_process=True), row["text"])
                for w in ways:
                    files[w].write(json.dumps(got[w], ensure_ascii=False) + "\n")
        print("done", name, flush=True)


if __name__ == "__main__":
    main(sys.argv[1:] or list(SETS))
