"""Two recognizers of ours that try to hand the canonical form to the stock service."""
import phonenumbers
from on_presidio import NationalCodeRecognizer  # m2, on PYTHONPATH
from presidio_analyzer.predefined_recognizers import PhoneRecognizer

from forms import stripped_first  # ../forms.py, on PYTHONPATH

PROBE = "Città € +39 \U0001f4de"


class CanonicalCodeRecognizer(NationalCodeRecognizer):
    """Puts the form in three places, to see which of them reaches the HTTP answer."""

    def analyze(self, text, entities, nlp_artifacts=None, regex_flags=None):
        results = super().analyze(text, entities, nlp_artifacts, regex_flags)
        for result in results:
            form = stripped_first(self.code.name, text[result.start:result.end])
            result.recognition_metadata = {**(result.recognition_metadata or {}), "canonical": form}
            result.canonical = form
            result.probe = PROBE
            if result.analysis_explanation:
                result.analysis_explanation.append_textual_explanation_line("canonical=" + form)
        return results


# --- the phone subclass: these lines are all that is needed
class CanonicalPhoneRecognizer(PhoneRecognizer):
    def _get_recognizer_result(self, match, text, region, nlp_artifacts):
        result = super()._get_recognizer_result(match, text, region, nlp_artifacts)
        result.canonical = phonenumbers.format_number(match.number, phonenumbers.PhoneNumberFormat.E164)
        return result
