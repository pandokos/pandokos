"""One loaded model for all the languages of the configuration: import it before the analyzer is built.

Presidio makes one recognizer for each language and each one asks for a pipeline with the same arguments.
"""
import functools

from presidio_analyzer.predefined_recognizers.ner import huggingface_ner_recognizer

huggingface_ner_recognizer.hf_pipeline = functools.lru_cache(maxsize=None)(huggingface_ner_recognizer.hf_pipeline)
