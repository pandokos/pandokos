"""The recognizer of the contract: model, modules and one engine, from a request to its answer."""
import time

import engines
import resolve
from model import KINDS, WORD, Model, Timeout
from modules import NATIONAL, Modules

# Where the design calls each kind measured, by language and country: from figures in which a word could have several kinds.
SIX = ("it-IT", "en-GB", "en-US", "fr-FR", "de-DE", "es-ES")
MEASURED = {k: SIX for k in ("person", "email", "phone", "card", "address", "id_code")}
MEASURED |= {"place": tuple(p for p in SIX if p != "en-GB"), "tax_code": SIX, "vat": tuple(p for p in SIX if p != "en-US")}


class Unknown(Exception):
    """A part of the request that this recognizer does not have: the code of the error and what to name."""

    def __init__(self, code, value):
        super().__init__(code)
        self.code, self.value = code, value


class Recognizer:
    def __init__(self, settings, modules_dir):
        self.modules = Modules(modules_dir, settings.lists_dir)
        self.engine = engines.build(settings.engine, self.modules)
        self.model = Model(settings.model_dir, settings.threads)
        kinds = dict.fromkeys((*KINDS, *NATIONAL, *(r.kind for r in self.modules.every)))
        # The countries of each kind that only the rules of a country find; None for the others.
        self.kinds = {k: None if k in KINDS else self.modules.countries_of(k) for k in kinds}
        self.particles = frozenset(self.modules.names["particles"].split())

    def check(self, request):
        """Raises Unknown for the first thing that is asked and that this recognizer cannot do."""
        language, country, kinds = request["language"], request["country"], request["kinds"]
        if language is not None and language not in self.modules.languages:
            raise Unknown("unknown_language", language)
        if country is not None and country not in self.modules.countries:
            raise Unknown("unknown_country", country)
        for kind in kinds:
            if kind not in self.kinds:
                raise Unknown("unknown_kind", kind)
        for kind in kinds:
            if self.kinds[kind] and country is None:
                raise Unknown("country_required", kind)
            if self.kinds[kind] and country not in self.kinds[kind]:
                raise Unknown("kind_unavailable", kind)
        if any(c["mark"] == "similar" for text in request["candidates"] for c in text) and \
                not (language and self.modules.languages[language].listed):
            raise Unknown("similar_unavailable", language)

    def analyze(self, request, deadline=None, waited=None):
        self.check(request)
        kinds, country = set(request["kinds"]), request["country"]
        language = self.modules.languages.get(request["language"], self.modules.no_language)
        rules = self.modules.rules(country, kinds | set(NATIONAL) if "id_code" in kinds else kinds)
        by_model = kinds & set(KINDS)
        out = []
        for text, candidates in zip(request["texts"], request["candidates"]):
            if deadline is not None and time.monotonic() >= deadline:
                raise Timeout
            words = [m.span() for m in WORD.finditer(text)]
            reading = self.model.read(text, words, deadline, waited) if words and (by_model or candidates) else None
            spans = reading.spans(by_model) if reading else []
            found, spans = self.engine.find(text, rules, country, spans) if words else ([], [])
            found = resolve.settle(text, words, found, spans, kinds, country)
            verdicts = []
            if candidates:
                pointed = [{**c, "word": text[c["start"]:c["end"]]} for c in candidates]
                verdicts, found = resolve.judge(pointed, words, reading, found, language)
            out.append({"findings": resolve.written(text, words, found, language, self.particles)}
                       | ({"verdicts": verdicts} if request["pointed"] else {}))
        return out

    def info(self):
        def one(kind):
            entry = {"level": "measured" if kind in MEASURED else "declared"}
            if kind in MEASURED:
                entry["measured"] = list(MEASURED[kind])
            if self.kinds[kind]:
                entry["countries"] = sorted(self.kinds[kind])
            return entry
        return {
            "languages": {name: {"similar": lang.listed, "roles": lang.listed} for name, lang in self.modules.languages.items()},
            "countries": self.modules.countries,
            "kinds": {k: one(k) for k in self.kinds},
        }
