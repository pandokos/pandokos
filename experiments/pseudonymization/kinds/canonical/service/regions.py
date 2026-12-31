"""Which country wins when the phone recognizer has several, in the order they are listed."""
from ours import CanonicalPhoneRecognizer

for regions in (["IT", "GB", "FR", "DE", "ES"], ["FR", "IT", "GB", "DE", "ES"], ["ES", "DE", "FR", "GB", "IT"]):
    recognizer = CanonicalPhoneRecognizer(supported_regions=regions, supported_language="it")
    for text in ("tel 06 12 34 56 78", "tel 612 345 678", "tel 030 1234567"):
        found = recognizer.analyze(text, ["PHONE_NUMBER"])
        print(regions, repr(text), [(text[r.start:r.end], r.canonical, r.analysis_explanation.textual_explanation)
                                    for r in found])
