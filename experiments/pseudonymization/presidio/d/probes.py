"""What the YAML loader does and does not do. usage: probes.py [FOLDER of make_tiny_model.py]. Run from this folder."""
import logging, os, sys, tempfile, warnings
logging.disable(logging.CRITICAL); warnings.filterwarnings("ignore")
import yaml
from presidio_analyzer import AnalyzerEngineProvider

def build(conf, mutate=lambda c: None):
    c = yaml.safe_load(open(conf)); mutate(c)
    f = tempfile.NamedTemporaryFile("w", suffix=".yaml", delete=False); yaml.safe_dump(c, f); f.close()
    return AnalyzerEngineProvider(f.name).create_engine()

def show(title, f):
    try: print(f"{title}: {f()}")
    except Exception as e: print(f"{title}: REFUSED {str(e.__cause__ or e).split('For further')[0].strip()[:300]!r}")

def add(entry): return lambda c: c["recognizer_registry"]["recognizers"].append(entry)
def of(a, name): return [r for r in a.registry.recognizers if r.name == name]
RULES = "conf/rules.yaml"
show("phone regions asked IT,GB,FR,DE,ES, got", lambda: of(build(RULES), "PhoneRecognizer")[0].supported_regions)
show("supported_countries", lambda: build(RULES, lambda c: c["recognizer_registry"].update(supported_countries=["gb"])) and "loaded")
show("enhancer window", lambda: build(RULES, lambda c: c.update(context_aware_enhancer={"context_prefix_count": 8})).context_aware_enhancer.context_prefix_count)
show("enhancer class", lambda: build(RULES, lambda c: c.update(context_aware_enhancer={"class_name": "X"})) and "loaded")
show("unknown key of a predefined recognizer", lambda: build(RULES, add({"name": "EmailRecognizer", "nonsense": 1})) and "loaded, key ignored")
sys.path.insert(0, "local")
show("local class not imported", lambda: build(RULES, add({"name": "DemoTicketRecognizer"})) and "loaded")
import pandokos_demo  # noqa: F401
entry = {"name": "DemoTicketRecognizer", "prefix": "ZZZ", "supported_languages": ["it"]}
show("local class imported, asked prefix ZZZ, pattern", lambda: of(build(RULES, add(entry)), "DemoTicketRecognizer")[0].patterns[0].regex)
show("local class by dotted path", lambda: build(RULES, add({"name": "x", "class_name": "pandokos_demo.DemoTicketRecognizer"})) and "loaded")

# One line per class makes the loader pass the extra keys through (not a public API).
from presidio_analyzer.input_validation.yaml_recognizer_models import CONFIG_MODEL_MAP, LangExtractRecognizerConfig
CONFIG_MODEL_MAP["PhoneRecognizer"] = LangExtractRecognizerConfig  # any model that allows extra keys
show("phone regions after registering the class", lambda: of(build(RULES), "PhoneRecognizer")[0].supported_regions)

from pandokos_demo import DemoTicketRecognizer
class Boost(DemoTicketRecognizer):
    def enhance_using_context(self, text, raw_recognizer_results, other_raw_recognizer_results, nlp_artifacts=None, context=None):
        for r in other_raw_recognizer_results:
            if text[:r.start].endswith("dott. "): r.score = 1.0
        return raw_recognizer_results
a = build(RULES); a.registry.add_recognizer(Boost(supported_language="it"))
show("a module's hook raising another recognizer's result", lambda: [(r.entity_type, r.score) for r in a.analyze("dott. 342 000 1234", "it")])

if len(sys.argv) > 1:
    MODEL = "conf/model.yaml"
    def model(**kw): return lambda c: c["recognizer_registry"]["recognizers"][-1].update(model_name=sys.argv[1], **kw)
    hf = lambda a: [r for r in a.registry.recognizers if hasattr(r, "ner_pipeline")]
    show("loaded models, one per language", lambda: [(r.supported_language, id(r.ner_pipeline.model)) for r in hf(build(MODEL, model()))])
    chunker = {"chunker_type": "tokenizer", "max_tokens": 48, "overlap_tokens": 8}
    show("name after 100 tokens, tokenizer chunker", lambda: [(r.entity_type, r.start) for r in build(MODEL, model(text_chunker=chunker)).analyze("a " * 100 + "anna rossi", "it", entities=["PERSON"])])
    show("renamed instance", lambda: [r.name for r in hf(build(MODEL, model(name="model_it", class_name="HuggingFaceNerRecognizer")))])
    from presidio_analyzer.predefined_recognizers import HuggingFaceNerRecognizer
    class PlainSubclass(HuggingFaceNerRecognizer): pass
    show("subclass of the model recognizer", lambda: build(MODEL, model(name="PlainSubclass")) and "loaded")
