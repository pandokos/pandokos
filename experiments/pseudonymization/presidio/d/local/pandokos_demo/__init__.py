"""A dummy local module: one recognizer outside Presidio, with its own context rule."""
from presidio_analyzer import Pattern, PatternRecognizer


class DemoTicketRecognizer(PatternRecognizer):
    def __init__(self, supported_language="it", supported_entity="TICKET_ID", prefix="TCK", **kwargs):
        super().__init__(supported_entity=supported_entity, supported_language=supported_language,
                         patterns=[Pattern(prefix, rf"\b{prefix}-\d{{4}}\b", 0.3)], **kwargs)

    # The hook a module has: its own results, with every other result and the text in view.
    def enhance_using_context(self, text, raw_recognizer_results, other_raw_recognizer_results,
                              nlp_artifacts=None, context=None):
        for result in raw_recognizer_results:
            if "ticket" in text[max(0, result.start - 30):result.start].lower():
                result.score = 0.9
        return raw_recognizer_results
