"""Shared setup of the trial: paths, corpora, Presidio with no language model, and the v0.7 patterns."""
import json
import os
import subprocess
from pathlib import Path

import tldextract

# The e-mail recognizer asks tldextract for the public suffix list, which by default is downloaded on first use.
# The list shipped inside the package is used instead: nothing goes on the network.
tldextract.extract = tldextract.TLDExtract(suffix_list_urls=())

from presidio_analyzer import AnalyzerEngine, PatternRecognizer, RecognizerRegistry
from presidio_analyzer import predefined_recognizers as predefined
from presidio_analyzer.nlp_engine.no_op_nlp_engine import NoOpNlpEngine

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
OUT = Path(os.environ.get("B_OUT", "/tmp/presidio-b"))
OUT.mkdir(parents=True, exist_ok=True)

KINDS = ["email", "iban", "card", "phone", "tax_code", "vat"]
ENTITY = {"EMAIL_ADDRESS": "email", "IBAN_CODE": "iban", "CREDIT_CARD": "card", "PHONE_NUMBER": "phone",
          "IT_FISCAL_CODE": "tax_code", "IT_VAT_CODE": "vat"}
SIX = ("EmailRecognizer", "IbanRecognizer", "CreditCardRecognizer", "PhoneRecognizer", "ItFiscalCodeRecognizer",
       "ItVatCodeRecognizer")
LANGS = ["it", "en", "fr", "de", "es"]


def load(path):
    with open(ROOT / path, encoding="utf-8") as f:
        return [json.loads(line) for line in f]


def engine(recognizers, langs):
    nlp = NoOpNlpEngine(models=[{"lang_code": x, "model_name": "none"} for x in langs])
    nlp.load()
    registry = RecognizerRegistry(supported_languages=langs)
    registry.recognizers = list(recognizers)
    return AnalyzerEngine(registry=registry, nlp_engine=nlp, supported_languages=langs)


def six(regions=("IT",), registry_flags=True, language="it"):
    """The six recognizers of the structured kinds.

    registry_flags: True gives the regex flags that a registry read from configuration sets on every pattern
    recognizer (ignore case, dot all, multiline); False leaves the flags of each class, as when it is built by hand.
    """
    out = []
    for name in SIX:
        args = {"supported_language": language}
        if name == "PhoneRecognizer":
            args["supported_regions"] = regions
        r = getattr(predefined, name)(**args)
        if registry_flags and isinstance(r, PatternRecognizer):
            r.global_regex_flags = RecognizerRegistry().global_regex_flags
        out.append(r)
    return out


def analyze(a, text, language="it"):
    return a.analyze(text=text, language=language, score_threshold=0)


def go(rows):
    """rows: [(id, text)] -> {id: {"all": [...], "alone": [...]}} from the v0.7 patterns."""
    data = "".join(json.dumps({"id": i, "text": t}) + "\n" for i, t in rows)
    p = subprocess.run(["go", "run", str((HERE / "gofind.go").relative_to(ROOT))], input=data, cwd=ROOT,
                       env={**os.environ, "GOMAXPROCS": "2"}, capture_output=True, text=True, check=True)
    return {r["id"]: r for r in map(json.loads, p.stdout.splitlines())}
