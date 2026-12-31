"""The recognizer of the contract: model, modules and engine, from a request to its answer."""
import hashlib
import time
from pathlib import Path

import resolve
from engine import Engine, TooSlow
from model import KINDS, MODEL_FILES, WORD, Model, Timeout
from modules import NATIONAL, Modules

def identity(code_dir, modules_dir, model_dir, requirements):
    """The digest of everything an answer depends on: the SHA-256 of the lines that sha256sum writes for the files of
    the model, the modules with their lists, the code and the list of packages, in the order of the paths."""
    files = {f"model/{name}": Path(model_dir, name) for name in MODEL_FILES}
    files |= {f"modules/{p.relative_to(modules_dir).as_posix()}": p for p in Path(modules_dir).rglob("*")
              if p.is_file() and "__pycache__" not in p.parts}
    files |= {f"app/{p.name}": p for p in Path(code_dir).glob("*.py")}
    files["requirements.txt"] = Path(requirements)
    lines = hashlib.sha256()
    for name, path in sorted(files.items()):
        with open(path, "rb") as f:
            lines.update(f"{hashlib.file_digest(f, 'sha256').hexdigest()}  {name}\n".encode())
    return "sha256:" + lines.hexdigest()


class Unknown(Exception):
    """A part of the request that this recognizer does not have: the code of the error and what to name."""

    def __init__(self, code, value):
        super().__init__(code)
        self.code, self.value = code, value


class Recognizer:
    def __init__(self, settings, modules_dir):
        self.modules = Modules(modules_dir)
        self.engine = Engine(self.modules)
        self.model = Model(settings.model_dir, settings.threads)
        kinds = (*KINDS, *NATIONAL)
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
            try:
                found, spans = self.engine.find(text, rules, country, spans) if words else ([], [])
            except TimeoutError:  # the caller of this one would take it for a connection that stopped
                raise TooSlow from None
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
            pairs = self.modules.measured.get(kind)
            entry = {"level": "measured" if pairs else "declared"}
            if pairs:
                entry["measured"] = sorted(pairs)
            if self.kinds[kind]:
                entry["countries"] = sorted(self.kinds[kind])
            return entry
        return {
            "languages": {name: {"similar": lang.listed, "roles": lang.listed} for name, lang in self.modules.languages.items()},
            "countries": self.modules.countries,
            "kinds": {k: one(k) for k in self.kinds},
        }
