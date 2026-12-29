"""Names found in the lists of a language. The lists are the folder of the language: first.txt, last.txt, towns.txt,
particles.txt, common.txt (one entry a line, a count after a tab). Everything else of a module is YAML."""
import re
from functools import lru_cache
from pathlib import Path

from presidio_analyzer import LocalRecognizer, RecognizerResult


@lru_cache
def lists(language):
    read = lambda name: dict(line.split("\t") if "\t" in line else (line, 0) for line in
                             (Path(__file__).parent / language / name).read_text("utf-8").splitlines())
    common = {word: int(count) for word, count in read("common.txt").items()}
    particles = read("particles.txt").keys()
    first = {w for w in read("first.txt") if len(w) > 1} - particles
    last = {re.sub(r"['’]\s*", " ", w) for w in read("last.txt")}
    sure = {w for w in first if len(w) > 2} - common.keys() - read("towns.txt").keys()
    return first, {w for w in last if w.split()[-1] not in particles}, common, sure


class NameListRecognizer(LocalRecognizer):
    """A first name that is no ordinary word, and a first name beside a surname in either order. It returns only what it
    finds itself: it cannot change what another recognizer found."""

    def __init__(self, supported_language, supported_entity="PERSON", **kwargs):
        self.first, self.last, self.common, self.sure = lists(supported_language[:2])
        super().__init__(supported_entities=[supported_entity], supported_language=supported_language, **kwargs)

    def load(self):
        pass

    def analyze(self, text, entities, nlp_artifacts=None):
        words = [(m[0].lower(), m[0][0].isupper() and not text.isupper(), *m.span()) for m in re.finditer(r"\w+", text)]
        found = {(a, b) for w, _, a, b in words if w in self.sure}
        for i in range(len(words)):
            for run in (words[i:j] for j in range(i + 2, min(i + 4, len(words)) + 1)):
                if not re.search(r"[.,;:!?\n]", text[run[0][3]:run[-1][2]]) and (
                        self.pair(run[0], run[1:]) or self.pair(run[-1], run[:-1])):
                    found.add((run[0][2], run[-1][3]))
        return [RecognizerResult(self.supported_entities[0], a, b, 1.0) for a, b in found]

    def pair(self, first, last):
        """Two words that are both ordinary need a capital each, and more so the more ordinary they are."""
        end = last[-1][0]
        if first[0] not in self.first or " ".join(w[0] for w in last) not in self.last:
            return False
        seen = max(self.common.get(first[0], 0), self.common.get(end, 0))
        return first[1] and last[-1][1] and seen < 2000 or seen < 300 and not (first[0] in self.common and end in self.common)
