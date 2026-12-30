"""The table inside Presidio: one recognizer for each code. `python3 on_presidio.py` prints the entries of the configuration."""
from presidio_analyzer import Pattern, PatternRecognizer

from codes import CODES


class NationalCodeRecognizer(PatternRecognizer):
    """The code of the table with the name of the entry. It only adds: a value that fails the check is not returned."""

    def __init__(self, name, supported_language, **kwargs):
        self.code = CODES[name]
        super().__init__(supported_entity=self.code.kind, name=name, supported_language=supported_language,
                         patterns=[Pattern(name, self.code.regex, 0.5)])

    def validate_result(self, pattern_text):
        return self.code.valid(pattern_text)


def entries(languages=("it", "en", "fr", "de", "es")):
    """A code of a country serves whatever language is written about it; `en` alone does not say which country."""
    for code in CODES.values():
        served = [f"{x}-{code.country}" for x in languages]
        served += [code.country.lower()] if code.country not in ("GB", "US") else []
        yield (f"    - {{name: {code.name}, class_name: NationalCodeRecognizer, type: predefined, "
               f"supported_languages: [{', '.join(served)}]}}")


if __name__ == "__main__":
    print("\n".join(entries()))
