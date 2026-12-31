"""Engine P: Presidio's analyzer as a library, with no language model of its own and nothing read from the network.

Each rule of the modules is a recognizer whose entity is the name of the rule, so that a request selects by entity what
its kinds and its country need. The language of Presidio is one fixed label. The model is a recognizer too.
"""
import logging
import os
import threading

os.environ["TLDEXTRACT_PUBLIC_SUFFIX_LIST_URLS"] = ""  # the list in the package, not a download at the first e-mail
os.environ.setdefault("REGEX_TIMEOUT_SECONDS", "5")

from presidio_analyzer import (AnalyzerEngine, LocalRecognizer, Pattern, PatternRecognizer, RecognizerRegistry,  # noqa: E402
                               RecognizerResult)
from presidio_analyzer import predefined_recognizers as predefined  # noqa: E402
from presidio_analyzer.nlp_engine.no_op_nlp_engine import NoOpNlpEngine  # noqa: E402

LABEL = "xx"
SCORE, LEAST = .5, .35  # of a shape that matches, before its check; what Presidio's classes give under the second is dropped
MODEL = "model:"
SIGNS = [(c, "") for c in (".", "-", "_", " ", "\t", "\r\n", "\n", "\r", "\u00a0", "\u1680", *map(chr, range(0x2000, 0x200b)), "\u202f", "\u205f", "\u3000")]


class Silent(logging.Handler):
    """Presidio only warns when it skips a pattern that takes too long, or an entity it does not know, and some of its
    messages hold a part of the text. Nothing is written, and the request that caused it fails."""

    def __init__(self):
        super().__init__(logging.WARNING)
        self.request = threading.local()

    def emit(self, record):
        self.request.failed = True


class ShapeRecognizer(PatternRecognizer):
    """A rule of the modules: only a value that passes its check is returned."""

    def __init__(self, rule):
        self.rule = rule
        super().__init__(supported_entity=rule.name, name=rule.name, supported_language=LABEL,
                         patterns=[Pattern(rule.name, shape, SCORE) for shape in rule.shapes])

    def validate_result(self, pattern_text):
        return self.rule.accepts(pattern_text)


class ModelRecognizer(LocalRecognizer):
    """What the model said, which comes with the artifacts of the text. Its entities have names of their own: Presidio
    drops a finding inside another of the same entity."""

    def __init__(self, kinds):
        super().__init__(supported_entities=[MODEL + k for k in kinds], supported_language=LABEL, name="model")

    def load(self):
        pass

    def analyze(self, text, entities, nlp_artifacts=None):
        return [RecognizerResult(MODEL + kind, a, b, 1.0) for a, b, kind, _ in nlp_artifacts.entities if MODEL + kind in entities]


def recognizer(rule):
    if rule.stock:
        return getattr(predefined, rule.stock)(supported_language=LABEL, supported_entity=rule.name, name=rule.name)
    ours = {"supported_language": LABEL, "supported_entity": rule.name, "name": rule.name,
            "patterns": [Pattern(rule.name, shape, SCORE) for shape in rule.shapes]}
    if rule.name == "email":
        return predefined.EmailRecognizer(**ours)
    if rule.name == "iban":
        return predefined.IbanRecognizer(replacement_pairs=SIGNS, **ours)
    if rule.name == "card":
        return predefined.CreditCardRecognizer(replacement_pairs=SIGNS, **ours)
    return ShapeRecognizer(rule)


class Engine:
    name = "presidio"

    def __init__(self, modules):
        from model import KINDS
        self.rules = {r.name: r for r in modules.every}
        found = [recognizer(r) for r in modules.every if r.kind != "phone"]
        for r in found:  # a registry read from a file would give them these: no case, every line
            r.global_regex_flags = RecognizerRegistry().global_regex_flags
        found += [predefined.PhoneRecognizer(supported_language=LABEL, supported_regions=(country,), leniency=1,
                                             supported_entity=self.phone(country), name=self.phone(country))
                  for country in (None, *modules.countries)]
        registry = RecognizerRegistry(recognizers=[*found, ModelRecognizer(KINDS)], supported_languages=[LABEL])
        self.nlp = NoOpNlpEngine(models=[{"lang_code": LABEL, "model_name": "none"}])
        self.nlp.load()
        self.analyzer = AnalyzerEngine(registry=registry, nlp_engine=self.nlp, supported_languages=[LABEL])
        self.warned = Silent()
        logger = logging.getLogger("presidio-analyzer")
        logger.handlers, logger.propagate = [self.warned], False

    @staticmethod
    def phone(country):
        return f"phone:{country or 'any'}"

    def find(self, text, rules, country, spans):
        entities = {self.phone(country) if r.kind == "phone" else r.name: r for r in rules}
        artifacts = self.nlp.process_text(text, LABEL)
        artifacts.entities = spans
        asked = [*entities, *{MODEL + s[2] for s in spans}]
        if not asked:
            return [], spans
        self.warned.request.failed = False
        got = self.analyzer.analyze(text=text, language=LABEL, entities=asked, nlp_artifacts=artifacts, score_threshold=LEAST)
        if self.warned.request.failed:
            raise RuntimeError("Presidio left something out")
        sure = {s[:3]: s for s in spans}
        return ([(r.start, r.end, entities[r.entity_type]) for r in got if r.entity_type in entities],
                [sure[r.start, r.end, r.entity_type[len(MODEL):]] for r in got if r.entity_type.startswith(MODEL)])
