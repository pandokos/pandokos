import sys, time, resource
sys.path.insert(0, sys.argv[1])
import run
from presidio_analyzer import AnalyzerEngine, RecognizerRegistry, LocalRecognizer, RecognizerResult
from presidio_analyzer.nlp_engine.no_op_nlp_engine import NoOpNlpEngine
from presidio_analyzer.predefined_recognizers import PhoneRecognizer, EmailRecognizer, IbanRecognizer, ItFiscalCodeRecognizer

class OurModel(LocalRecognizer):
    """Our ONNX model as one recognizer among the others."""
    KINDS = ["PERSON", "ADDRESS", "ADDRESS"]
    def __init__(self, model, language):
        self.model = model
        super().__init__(supported_entities=["PERSON", "ADDRESS"], supported_language=language, name="OurModel")
    def load(self): pass
    def analyze(self, text, entities, nlp_artifacts=None):
        out, cur = [], None
        for a, b, *p in self.model.tokens(text):
            k = max(range(3), key=lambda i: p[i])
            kind = self.KINDS[k] if p[k] >= 0.5 else None
            if kind and cur and cur[0] == kind and a - cur[2] <= 2: cur[2] = b; cur[3] = min(cur[3], p[k])
            else:
                if cur: out.append(cur)
                cur = [kind, a, b, p[k]] if kind else None
        if cur: out.append(cur)
        return [RecognizerResult(k, a, b, s) for k, a, b, s in out if k in entities]

m = run.Model("horizon-base")
langs = ["it", "en"]
nlp = NoOpNlpEngine(models=[{"lang_code": l, "model_name": "none"} for l in langs]); nlp.load()
reg = RecognizerRegistry(supported_languages=langs)
for l in langs:
    for R in (EmailRecognizer, IbanRecognizer, ItFiscalCodeRecognizer): reg.add_recognizer(R(supported_language=l))
    reg.add_recognizer(PhoneRecognizer(supported_language=l, supported_regions=("IT",)))
    reg.add_recognizer(OurModel(m, l))
a = AnalyzerEngine(registry=reg, nlp_engine=nlp, supported_languages=langs)
texts = [("it", "Buongiorno, sono Anna Rossi e abito in via Garibaldi 12 a Bari. Chiamatemi al 342 000 1234, CF RSSMRA80A01H501U."),
         ("it", "Mi chiamo John Smith, vivo al 12 Baker Street, Leeds LS1 4AB, scrivetemi a john@example.com.")]
for l, t in texts:
    for r in sorted(a.analyze(text=t, language=l), key=lambda r: r.start):
        print(f"  {r.entity_type:15} {r.score:.2f} {t[r.start:r.end]!r}")
import spacy, sys
print("spaCy pipelines loaded:", nlp.nlp, "| torch imported:", "torch" in sys.modules, "| transformers imported:", "transformers" in sys.modules)
t0 = time.time()
for _ in range(20):
    for l, t in texts: a.analyze(text=t, language=l)
print("per text %.0f ms" % ((time.time() - t0) / 40 * 1000), "peak MB", resource.getrusage(resource.RUSAGE_SELF).ru_maxrss // 1024)
