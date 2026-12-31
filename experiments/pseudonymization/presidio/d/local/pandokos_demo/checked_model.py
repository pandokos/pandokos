"""The model recognizer of Presidio, but a model that fails is an error, not an empty answer. YAML keys still work."""
from threading import local

from presidio_analyzer.input_validation.yaml_recognizer_models import CONFIG_MODEL_MAP, HuggingFaceRecognizerConfig
from presidio_analyzer.predefined_recognizers import HuggingFaceNerRecognizer


class CheckedHfRecognizer(HuggingFaceNerRecognizer):
    def load(self):
        super().load()
        run, self.failed = self.ner_pipeline, local()

        def checked(text):
            try:
                return run(text)
            except Exception:
                self.failed.yes = True
                raise
        self.ner_pipeline = checked

    def analyze(self, text, entities, nlp_artifacts=None):
        self.failed.yes = False
        results = super().analyze(text, entities, nlp_artifacts)
        if self.failed.yes:
            raise RuntimeError("the model failed")
        return results


# Without this line the loader drops model_name, label_mapping and the rest for any class it does not know.
CONFIG_MODEL_MAP["CheckedHfRecognizer"] = HuggingFaceRecognizerConfig
