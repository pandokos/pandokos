"""The three variants, built from trial A's configuration (../a/conf/recognizer.yaml).

0  NoOp NLP engine, the stock HuggingFaceNerRecognizer with our model.
1  SpacyNlpEngine with the *_sm model of each language, for tokens and lemmas: SpacyRecognizer is listed with
   `enabled: false`, so what spaCy's own NER finds is never returned. The same HuggingFaceNerRecognizer.
2  Presidio's TransformersNlpEngine: spaCy sm plus our model in Presidio's own spaCy component, read back by
   TransformersRecognizer. No HuggingFaceNerRecognizer.
In all three the default recognizers of each language are added (all of them rules once the NLP one is left out).

The working directory must hold the folder pii-redactor-base: build() changes to $F_MODELS.
"""
import copy
import functools
import os
import sys
from pathlib import Path

import tldextract
import yaml

sys.dont_write_bytecode = True
# The e-mail recognizer would download the public suffix list: use the one shipped with the package.
tldextract.extract = tldextract.TLDExtract(suffix_list_urls=())

HERE = Path(__file__).resolve().parent
OUT = Path(os.environ.get("F_OUT", "/tmp/presidio-f"))
MODELS = Path(os.environ.get("F_MODELS", "/tmp/presidio-f/models")).resolve()
LANGS = ("it", "en", "fr", "de", "es")
BASE = yaml.safe_load((HERE.parent / "a" / "conf" / "recognizer.yaml").read_text())
MODEL = "pii-redactor-base"


def spacy_model(lang):
    return "en_core_web_sm" if lang == "en" else f"{lang}_core_news_sm"


def configuration(variant, langs, threshold, aggregation):
    conf = copy.deepcopy(BASE)
    conf["supported_languages"] = list(langs)
    registry = conf["recognizer_registry"]
    hf = registry["recognizers"][0]
    hf["supported_languages"] = list(langs)
    hf["threshold"] = threshold
    if variant == "0":
        conf["nlp_configuration"]["models"] = [{"lang_code": x, "model_name": "no_op"} for x in langs]
    elif variant == "1":
        conf["nlp_configuration"] = {"nlp_engine_name": "spacy",
                                     "models": [{"lang_code": x, "model_name": spacy_model(x)} for x in langs]}
        registry["recognizers"].append({"name": "SpacyRecognizer", "type": "predefined", "enabled": False,
                                        "supported_languages": list(langs)})
    else:
        conf["nlp_configuration"] = {
            "nlp_engine_name": "transformers",
            "models": [{"lang_code": x, "model_name": {"spacy": spacy_model(x), "transformers": MODEL}} for x in langs],
            # the sample configuration of the package (conf/transformers.yaml) with trial A's labels
            "ner_model_configuration": {"labels_to_ignore": ["O"], "aggregation_strategy": aggregation,
                                        "stride": 16, "alignment_mode": "expand",
                                        "model_to_presidio_entity_mapping": hf["label_mapping"]},
        }
        registry["recognizers"] = [{"name": "TransformersRecognizer", "type": "predefined",
                                    "supported_languages": list(langs),
                                    "supported_entities": sorted(set(hf["label_mapping"].values()))}]
    return conf


def share():
    """One loaded pipeline for all the languages (not stock: an lru_cache on a module-level name)."""
    from presidio_analyzer.nlp_engine import huggingface_token_pipe
    from presidio_analyzer.predefined_recognizers.ner import huggingface_ner_recognizer
    for module in (huggingface_token_pipe, huggingface_ner_recognizer):
        module.hf_pipeline = functools.lru_cache(maxsize=None)(module.hf_pipeline)


def build(variant, langs, threshold=0.3, aggregation="simple", shared=False, rules=True):
    from presidio_analyzer import AnalyzerEngineProvider, RecognizerRegistry
    from presidio_analyzer.predefined_recognizers import SpacyRecognizer
    if shared:
        share()
    OUT.mkdir(parents=True, exist_ok=True)
    path = OUT / f"conf-{variant}-{len(langs)}-{threshold}-{aggregation}.yaml"
    path.write_text(yaml.safe_dump(configuration(variant, langs, threshold, aggregation), sort_keys=False))
    os.chdir(MODELS)
    analyzer = AnalyzerEngineProvider(analyzer_engine_conf_file=path).create_engine()
    if rules:
        defaults = RecognizerRegistry(supported_languages=list(langs))
        defaults.load_predefined_recognizers(languages=list(langs), nlp_engine=analyzer.nlp_engine)
        analyzer.registry.recognizers.extend(r for r in defaults.recognizers if not isinstance(r, SpacyRecognizer))
    return analyzer
