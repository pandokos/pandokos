"""Single cases behind the text: which context words fire, whether a model finding can be raised, and what a
language without a spaCy model gives. python probes.py [rules|words|model|blank]"""
import logging
import sys
import warnings

sys.dont_write_bytecode = True
warnings.filterwarnings("ignore")
logging.disable(logging.WARNING)

import engine  # noqa: E402
from presidio_analyzer import AnalyzerEngine, RecognizerRegistry, predefined_recognizers as pre  # noqa: E402
from presidio_analyzer.nlp_engine import NlpEngineProvider  # noqa: E402

VAT, CF = "61019435009", "RSSMRA80A01M999A"  # invented


def built(recognizers, lang, conf):
    nlp = NlpEngineProvider(nlp_configuration=conf).create_engine()
    registry = RecognizerRegistry(supported_languages=[lang])
    registry.recognizers = recognizers
    return AnalyzerEngine(registry=registry, nlp_engine=nlp, supported_languages=[lang])


def show(analyzer, text, lang, **more):
    found = analyzer.analyze(text, language=lang, return_decision_process=True, **more)
    print(f"  {text!r} {more or ''} -> " + (", ".join(
        f"{r.entity_type} {text[r.start:r.end]!r} {r.score:.2f} [{r.analysis_explanation.supportive_context_word}]"
        for r in found) or "-"))


def spacy(lang, model=None):
    return {"nlp_engine_name": "spacy", "models": [{"lang_code": lang, "model_name": model or engine.spacy_model(lang)}]}


def noop(lang):
    return {"nlp_engine_name": "no_op", "models": [{"lang_code": lang, "model_name": "no_op"}]}


def rules():
    r = [pre.PhoneRecognizer(supported_language="it", supported_regions=("IT",)),
         pre.ItVatCodeRecognizer(supported_language="it"), pre.ItFiscalCodeRecognizer(supported_language="it")]
    for name, conf in (("spaCy it", spacy("it")), ("NoOp", noop("it"))):
        print(name)
        a = built(r, "it", conf)
        for text in ("telefono 342 000 1234", "numero 342 000 1234", "cellulare 342 000 1234",
                     "phone 342 000 1234", "342 000 1234 cellulare", "ha cancellato l'ordine 342 000 1234",
                     f"codice fiscale {CF}", f"cf {CF}", f"partita iva {VAT}", f"piva {VAT}",
                     f"per spiegare: {VAT}"):
            show(a, text, "it")
        show(a, "342 000 1234", "it", context=["cellulare"])


def words():
    """The everyday word before a phone number in each language, with that language's spaCy model and recognizer."""
    for lang, said in (("it", ("telefono", "cellulare", "numero", "chiamami al")),
                       ("en", ("phone", "my number is", "call me on", "mobile")),
                       ("fr", ("téléphone", "portable", "mon numéro", "appelez le")),
                       ("de", ("Telefon", "Handy", "meine Nummer", "Mobil")),
                       ("es", ("teléfono", "móvil", "mi número", "llámame al"))):
        a = built([pre.PhoneRecognizer(supported_language=lang, supported_regions=("IT",))], lang, spacy(lang))
        print(lang + ": " + ", ".join(
            f"{w!r} {a.analyze(w + ' 342 000 1234', language=lang)[0].score:.2f}" for w in said))


def model():
    text = "il mio nome: anisa ferretti, telefono 342 000 1234"
    for words in (None, ["nome"]):
        a = engine.build("1", ("it",), rules=False)
        hf = a.registry.recognizers[0]
        print(f"HuggingFaceNerRecognizer, context words of the recognizer: {words or 'none (stock)'}")
        hf.context = words or []  # the `context` argument of the recognizer
        show(a, text, "it")
        show(a, text, "it", context=["nome"])


def blank():
    import spacy as sp
    for code, text in (("pt", "cell 342 000 1234"), ("it", "cellulare 342 000 1234"), ("xx", "phone 342 000 1234"),
                       ("xx", "phones 342 000 1234")):
        folder = engine.OUT / f"blank_{code}"
        sp.blank(code).to_disk(folder)
        r = [pre.PhoneRecognizer(supported_language=code, supported_regions=("IT",))]
        for name, conf in (("spacy engine, blank", spacy(code, str(folder))),
                           ("slim engine, blank", {"nlp_engine_name": "slim",
                                                   "models": [{"lang_code": code, "model_name": str(folder)}]})):
            try:
                a = built(r, code, conf)
                art = a.nlp_engine.process_text(text, code)
                print(f"{name} {code}: lemmas {art.lemmas}")
                show(a, text, code)
                show(a, "342 000 1234", code, context=["phone"])
            except Exception as e:
                print(f"{name} {code}: {type(e).__name__}: {str(e)[:200]}")
    a = built([pre.PhoneRecognizer(supported_language="it")], "it", noop("it"))
    for lang in ("pt",):
        try:
            a.analyze("x", language=lang)
        except Exception as e:
            print(f"language not configured: {type(e).__name__}: {e}")


engine.OUT.mkdir(parents=True, exist_ok=True)
for name in sys.argv[1:] or ["rules", "words", "model", "blank"]:
    {"rules": rules, "words": words, "model": model, "blank": blank}[name]()
