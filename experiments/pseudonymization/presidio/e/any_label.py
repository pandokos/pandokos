"""A diagnostic, NOT a result of the trial: the spaCy model alone, counting an entity of ANY label (also the
ORG and MISC that the stock configuration drops). It tells a missed span from a span with another label.

    python any_label.py {lg|sm}
"""
import collections
import json
import sys
from pathlib import Path

import spacy

sys.dont_write_bytecode = True
from engine import LANGS, model_name  # noqa: E402

CORPUS = Path(__file__).resolve().parent.parent.parent / "languages" / "corpus"


def covered(row, entity, spans):
    """All letters and digits inside a span, after widening each span to whole words."""
    text, marked = row["text"], set()
    for start, end in spans:
        while start and text[start - 1].isalnum() and text[start].isalnum():
            start -= 1
        while end < len(text) and text[end].isalnum() and text[end - 1].isalnum():
            end += 1
        marked.update(range(start, end))
    return all(i in marked for i in range(entity["start"], entity["end"]) if text[i].isalnum())


def main(size):
    shares = collections.defaultdict(list)
    for lang in LANGS:
        nlp = spacy.load(model_name(lang, size))
        got = collections.Counter()
        total = collections.Counter()
        for line in open(CORPUS / f"{lang}-measure.jsonl", encoding="utf-8"):
            row = json.loads(line)
            spans = [(e.start_char, e.end_char) for e in nlp(row["text"]).ents]
            for e in row["entities"]:
                total[e["label"]] += 1
                got[e["label"]] += covered(row, e, spans)
        for label in total:
            shares[label].append(100 * got[label] / total[label])
    for label, values in shares.items():
        print(label, "any label, mean of five: %.1f" % (sum(values) / len(values)),
              dict(zip(LANGS, (round(v, 1) for v in values))))


if __name__ == "__main__":
    main(sys.argv[1])
