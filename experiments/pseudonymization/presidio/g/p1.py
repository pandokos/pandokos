"""P1: Presidio's recognizer classes built with the shapes of the v0.7 patterns as `patterns=[...]`.

v0.7 has no regular expression for a value: it cuts every run of whole groups and judges its shape in code. Each
shape is written here as an expression. A pattern of Presidio gives one match for a stretch of text, so the kinds of
variable length have one pattern a length, which stands for "every shorter run of whole groups". The checks are those
of each class. The phone recognizer has no patterns and stays as it is.
"""
from common_g import predefined, six
from presidio_analyzer import Pattern, PatternRecognizer, RecognizerRegistry

# What the Go code reads as one space: tab, line break, and every space of any width (Unicode category Zs, listed
# because re has no \p{Zs}, and \s holds more). CRLF is one separator.
SPACES = [" ", "\t", "\n", "\r", "\u00a0", "\u1680", *map(chr, range(0x2000, 0x200b)), "\u202f", "\u205f", "\u3000"]
BLANK = "(?:\r\n|[" + "".join(SPACES) + "])"
SEP = "(?:\r\n|[.\\-" + "".join(SPACES) + "])"
# A run of whole groups starts and ends where no letter or digit goes on, or after a percent escape.
B = r"(?:(?<![^\W_])|(?<=%[0-9A-Fa-f]{2}))"
E = r"(?![^\W_])"

L, D = "[A-Za-z]", "[0-9LMNPQRSTUVlmnpqrstuv]"
TAX = f"{B}{L}{{3}}{BLANK}?{L}{{3}}{BLANK}?{D}{{2}}{L}{D}{{2}}{BLANK}?{L}{D}{{3}}{L}{E}"
IBAN = [f"{B}([A-Za-z]{SEP}?[A-Za-z]{SEP}?[0-9]{SEP}?[0-9](?:{SEP}?[A-Za-z0-9]){{{n - 4}}}){E}" for n in range(15, 35)]
CARD = [f"{B}[0-9](?:{SEP}?[0-9]){{{n - 1}}}{E}" for n in range(13, 20)]
VAT = f"{B}(?:IT{SEP}?)?[0-9](?:{SEP}?[0-9]){{10}}{E}"

# The e-mail address. Local part: letters, digits, combining marks, . _ % + -, and an apostrophe after an elided
# piece of a surname. Go reads it in code from the @ outwards; here, one expression.
WORD = "\\w\u0300-\u036f"
ELIDED = r"(?<![^\W_])(?:dell|dall|degl|dagl|sant|de|d|l|m|n|o)['\u2019](?=[" + WORD + "%+.\\-])"
LOCAL = f"(?:{ELIDED}|[{WORD}%+])(?:{ELIDED}|[{WORD}.%+\\-]){{0,63}}"
LABEL = r"[^\W_](?:(?:[^\W_]|-)*[^\W_])?"
EMAIL = (f"{LOCAL}@(?:(?:{LABEL}\\.)+[^\\W\\d_]{{2,24}}(?![^\\W_])|(?:{LABEL}\\.)+[^\\W\\d_]{{2,24}}\\d[^\\W_]*)")

# The separators that the checksums of the classes must be able to take out.
DROP = [(c, "") for c in [".", "-", "_", *SPACES]]


class TaxCode(predefined.ItFiscalCodeRecognizer):
    """The class has no replacement_pairs: a space inside the value makes its check raise KeyError."""

    def validate_result(self, pattern_text):
        return super().validate_result("".join(pattern_text.split()))


def patterns(name, regexes, score):
    return [Pattern(f"{name} {n}", x, score) for n, x in enumerate(regexes)]


def build(taken_when_wrong=False):
    """The six recognizers. taken_when_wrong: the variant in which a wrong check digit lowers the score only."""
    classes = {"iban": predefined.IbanRecognizer, "card": predefined.CreditCardRecognizer,
               "tax": TaxCode, "vat": predefined.ItVatCodeRecognizer}
    if taken_when_wrong:
        for k in ("iban", "card", "vat"):
            def check(self, pattern_text, parent=classes[k]):
                return parent.validate_result(self, pattern_text) or None

            classes[k] = type(f"Lenient{classes[k].__name__}", (classes[k],), {"validate_result": check})
    args = {"supported_language": "it"}
    ours = [
        predefined.EmailRecognizer(patterns=patterns("email", [EMAIL], .5), **args),
        classes["iban"](patterns=patterns("iban", IBAN, .5), replacement_pairs=DROP, **args),
        classes["card"](patterns=patterns("card", CARD, .3), replacement_pairs=DROP, **args),
        classes["tax"](patterns=patterns("tax code", [TAX], .3), **args),
        classes["vat"](patterns=patterns("vat", [VAT], .1),
                       replacement_pairs=[("IT", ""), ("It", ""), ("iT", ""), ("it", ""), *DROP], **args),
    ]
    flags = RecognizerRegistry().global_regex_flags  # as in trial B's "presidio" configuration
    for r in ours:
        if isinstance(r, PatternRecognizer):
            r.global_regex_flags = flags
    return ours + [r for r in six() if type(r).__name__ == "PhoneRecognizer"]
