"""The two designs as they would run, in one process, text in and findings out: `presidio_stack()`, `plain_stack()`.

Each gives a function (text, pair) -> [(start, end, kind)] with rules, model (reading A) and the union of stack.py.
`python3 stacks.py [PAIR ...]` checks on texts of the `choose` halves that both give the words that the cached count gives.
"""
import json
import os
import re
import sys
from pathlib import Path

from halves import HERE, PAIRS
from rules import (MORE, OWN, P1_KIND, STOCK, italian_module, library, phones, plain, shapes, stock, table)  # noqa: F401
from stack_words import ADDRESS, GROUPS, read, union

D = json.loads((HERE / "decisions.json").read_text())


def the_model(threads=2):
    sys.path.insert(0, str(HERE.parents[1] / "languages"))
    import run
    run.folder = lambda key: Path(os.environ["MODEL"])
    run.MODELS["groups"] = ((*GROUPS.values(), ADDRESS), 512, 64)
    return run.Model("groups", threads)


def presidio_stack(threads=2, module=False):
    from common_g import engine
    from presidio_analyzer import LocalRecognizer, RecognizerResult
    model = the_model(threads)

    class ModelRecognizer(LocalRecognizer):
        """The model as one more recognizer. Its kinds have a name of their own, so that Presidio does not drop a rule
        finding for lying inside a finding of the model."""

        def __init__(self, language):
            super().__init__(supported_entities=["model:" + k for k in GROUPS], supported_language=language)

        def load(self):
            pass

        def analyze(self, text, entities, nlp_artifacts=None):
            return [RecognizerResult("model:" + k, a, b, 1.0) for a, b, k in read(text, model.tokens(text), D["reading_a"])]

    recognizers = []
    for pair in PAIRS:
        language, country = pair.split("-")
        mine = shapes(language) + stock(STOCK | MORE.get(country, {}), language) + [phones(language, country, D["leniency"])]
        mine += table(language, country) + (italian_module() if module and country == "IT" else [])
        for r in mine:
            r.supported_language = pair
        recognizers += [*mine, ModelRecognizer(pair)]
    analyzer = engine(recognizers, list(PAIRS))

    def find(text, pair):
        got = analyzer.analyze(text=text, language=pair, score_threshold=D["least_score"])
        rules = [(r.start, r.end, P1_KIND.get(r.entity_type, r.entity_type)) for r in got if r.entity_type[:6] != "model:"]
        return union(text, rules, [(r.start, r.end, r.entity_type[6:]) for r in got if r.entity_type[:6] == "model:"])
    return find


def plain_stack(threads=2):
    model = the_model(threads)
    rules = {p: [plain(p[3:])] + ([library(p[3:], D["leniency"])] if p != "it-IT" else []) for p in PAIRS}

    def find(text, pair):
        found = [f[:3] for rule in rules[pair] for f in rule(text)]
        return union(text, found, read(text, model.tokens(text), D["reading_a"]))
    return find


def check(*pairs, each=60):
    """Against the counting: the same words under the same kinds, from the cached probabilities and findings."""
    from halves import rows
    ways = {"P-b": presidio_stack(1), "N": plain_stack(1)}
    from stack import File
    for pair in pairs or PAIRS:
        f, texts = File(pair, "choose"), rows(pair, "choose")
        spans, wrong = f.spans(f.reading_a(D["reading_a"])), 0
        cached = {w: f.together(f.findings(w, D["leniency"], D["least_score"] if w == "P-b" else 0), spans) for w in ways}
        for i in range(0, len(texts), len(texts) // each):
            a, b = f.c.texts[i]["words"]
            for way, find in ways.items():
                mine = {(k, w) for s, e, k in find(texts[i]["text"], pair) for w in range(a, b)
                        if f.c.words[w][1] < e and s < f.c.words[w][2]}
                wrong += mine != {(k, w) for k, m in cached[way].items() for w in range(a, b) if m[w]}
        print(pair, "texts that differ:", wrong, flush=True)


if __name__ == "__main__":
    check(*sys.argv[1:])
