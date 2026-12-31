import time, resource
t0=time.time()
from presidio_analyzer import AnalyzerEngine, RecognizerRegistry
from presidio_analyzer.nlp_engine.no_op_nlp_engine import NoOpNlpEngine
from presidio_analyzer.predefined_recognizers import (PhoneRecognizer, EmailRecognizer, IbanRecognizer, CreditCardRecognizer, ItFiscalCodeRecognizer, ItVatCodeRecognizer)
langs=["it","en"]
nlp=NoOpNlpEngine(models=[{"lang_code":l,"model_name":"none"} for l in langs]); nlp.load()
reg=RecognizerRegistry(supported_languages=langs)
for l in langs:
    for R in (EmailRecognizer, IbanRecognizer, CreditCardRecognizer, ItFiscalCodeRecognizer, ItVatCodeRecognizer):
        reg.add_recognizer(R(supported_language=l))
    reg.add_recognizer(PhoneRecognizer(supported_language=l, supported_regions=("IT",)))
a=AnalyzerEngine(registry=reg, nlp_engine=nlp, supported_languages=langs)
print("start %.1fs"%(time.time()-t0))
texts=["Sono Anna Rossi, chiamatemi al 342 000 1234 oppure 342/0001234 o (342) 000.1234, anche +44 20 7946 0958.",
 "Il mio codice fiscale è RSSMRA80A01H501U e la partita IVA 01234567897, ordine 3420001, importo 1.234,56.",
 "Scrivimi a anna.rossi@example.com, IBAN IT60X0542811101000000123456, carta 4111 1111 1111 1111.",
 "My tax code is RSSMRA80A01H501U, call me on 342 000 1234. I live at 12 Baker Street, Leeds LS1 4AB."]
for t,l in zip(texts,["it","it","it","en"]):
    for r in sorted(a.analyze(text=t, language=l), key=lambda r:r.start):
        print(f"  {l} {r.entity_type:15} {r.score:.2f} {t[r.start:r.end]!r}")
t0=time.time(); n=0
for _ in range(200):
    for t in texts: a.analyze(text=t, language="it"); n+=1
print("per text %.2f ms"%((time.time()-t0)/n*1000), "peak MB", resource.getrusage(resource.RUSAGE_SELF).ru_maxrss//1024)
