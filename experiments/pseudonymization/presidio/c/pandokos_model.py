"""Our reading of the model as one recognizer: the probabilities of a kind added, 0.09, whole words. It is the base the
modules are measured on, not a part of a module. One session serves every language. Needs MULTI (see run.py)."""
import sys
from functools import lru_cache
from pathlib import Path

from presidio_analyzer import LocalRecognizer, RecognizerResult

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "languages"))
import run  # noqa: E402

model = lru_cache(run.Model)


class SummedModelRecognizer(LocalRecognizer):
    def __init__(self, supported_language, **kwargs):
        super().__init__(supported_entities=["PERSON", "ADDRESS"], supported_language=supported_language, **kwargs)

    def load(self):
        self.model = model("horizon-base")

    def analyze(self, text, entities, nlp_artifacts=None):
        found = []
        for a, b, person, street, place in self.model.tokens(text):
            kind, value = max(("PERSON", person), ("ADDRESS", street + place), key=lambda x: x[1])
            if value < .09:
                continue
            while a and text[a].isalnum() and text[a - 1].isalnum():
                a -= 1
            while b < len(text) and text[b - 1].isalnum() and text[b].isalnum():
                b += 1
            last = found[-1] if found else None
            if last and last.entity_type == kind and not text[last.end:a].strip():
                last.end, last.score = max(b, last.end), max(value, last.score)
            else:
                found.append(RecognizerResult(kind, a, b, value))
        return [r for r in found if r.entity_type in entities]
