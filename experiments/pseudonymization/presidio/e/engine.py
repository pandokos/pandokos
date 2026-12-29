"""Presidio's stock spaCy set-up: the configuration shipped in the package (conf/default.yaml), with only the list
of models changed, and the default recognizers of the language."""
from pathlib import Path

import presidio_analyzer
import yaml
from presidio_analyzer import AnalyzerEngine
from presidio_analyzer.nlp_engine import NlpEngineProvider

LANGS = ("it", "en", "fr", "de", "es")
ENTITIES = ["PERSON", "LOCATION"]


def model_name(lang, size):
    return f"en_core_web_{size}" if lang == "en" else f"{lang}_core_news_{size}"


def build(langs, size):
    conf = yaml.safe_load((Path(presidio_analyzer.__file__).parent / "conf" / "default.yaml").read_text())
    conf["models"] = [{"lang_code": x, "model_name": model_name(x, size)} for x in langs]
    nlp = NlpEngineProvider(nlp_configuration=conf).create_engine()
    return AnalyzerEngine(nlp_engine=nlp, supported_languages=list(langs))
