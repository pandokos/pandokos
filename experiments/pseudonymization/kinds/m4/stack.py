"""Words, spans and the union of rules and model, on one file. Everything is counted on words (runs of letters and digits).

A word is marked when a finding touches it, for rules and model alike, as in ../m3 and ../../languages.

The union, exactly:
1. A rule finding that lies strictly inside another rule finding is dropped (as v0.7 does); equal ones both stay.
2. A model span that shares no word with a rule finding stays, with its kind.
3. A model span that shares a word with rule findings disappears: each of those findings takes all the words of the
   span that no rule finding holds. So the kind of the rule wins, and the extent is the union of the two.
"""
import bisect
import json

import numpy

from halves import M4, use

# Labels of the model for each kind it can give. A: ../m3 (`FINAL`), a word may have several kinds.
# B: each label in one group only, so that one kind wins; an IBAN that the model calls a card stays a card without a rule.
CODE = ("TAX_ID", "NATIONAL_ID", "PASSPORT", "DRIVER_LICENSE", "MEDICAL_ID", "LICENSE_NUMBER")
ONE_EACH = {
    "person": ("PERSON",), "address": ("STREET_ADDRESS", "POSTCODE"), "place": ("LOCATION",), "email": ("EMAIL",),
    "phone": ("PHONE",), "card": ("CREDIT_CARD", "CREDIT_CARD_CVV"), "bank_account": ("BANK_ACCOUNT",), "code": CODE,
    "date": ("DATE", "DATE_OF_BIRTH", "AGE"), "organization": ("ORGANIZATION",), "account": ("USERNAME", "ACCOUNT_ID"),
    "secret": ("PASSWORD", "SECRET"), "network_address": ("IP_ADDRESS", "MAC_ADDRESS", "DEVICE_ID"), "url": ("URL",),
    "coordinates": ("COORDINATE",), "vehicle": ("VEHICLE_ID",),
}
SHARED = {"tax_code": "code", "vat": "code", "identity_document": "code", "birth_date": "date"}
FINDINGS = [*ONE_EACH, "tax_code", "vat", "identity_document"]  # every kind that a finding can have
WAYS = {"P-a": ("stock", "phone{}", "own"), "P-b": ("stock", "phone{}", "table"),
        "P-b+module": ("stock", "phone{}", "table", "module"), "N": ("plain", "library{}")}


class File:
    """One file of texts with the model's probabilities and the findings of the rules."""

    def __init__(self, pair, half):
        self.m3 = use(half, [pair])
        self.c = self.m3.Corpus()
        self.pair, self.half, self.n = pair, half, len(self.c.words)
        self.text_of = numpy.array([w[0] for w in self.c.words] + [-1])
        self.values = [v for v in self.c.values if not v["optional"]]
        assert all(v["words"] for v in self.values)
        self.at = numpy.array([w for v in self.values for w in v["words"]])
        self.start = numpy.cumsum([0, *(len(v["words"]) for v in self.values)])[:-1]
        self.of_kind = {}  # kind -> the entries of `at` whose value is, or is also, of that kind
        at = 0
        for v in self.values:
            for k in {v["kind"], *v["also"]}:
                self.of_kind.setdefault(k, []).extend(range(at, at + len(v["words"])))
            at += len(v["words"])
        path = M4 / f"rules-{pair}-{half}.json"
        self.rules = json.loads(path.read_text()) if path.exists() else None

    # ---- the model

    def runs(self, mask):
        """[(first word, end)] of the runs of marked words that follow each other in one text."""
        m = mask[:self.n]
        if not m.any():
            return []
        first = m.copy()
        first[1:] &= ~(m[:-1] & (self.text_of[1:self.n] == self.text_of[:self.n - 1]))
        last = m.copy()
        last[:-1] &= ~first_of_next(m, self.text_of, self.n)
        return list(zip(numpy.flatnonzero(first).tolist(), (numpy.flatnonzero(last) + 1).tolist()))

    def reading_a(self, chosen):
        """One threshold a group. An address is street or postcode with the places beside it, as in ../m3."""
        final = self.m3.FINAL
        address, _, place = self.c.spans(chosen["address"], final, chosen["place"])
        masks = {k: self.c.score(g) >= chosen[k] for k, g in final.items() if k not in ("address", "place")}
        return masks | {"address": address, "place": place}

    def reading_b(self, t):
        """One threshold on the sum of all the labels; the kind of a word is its group with the highest sum."""
        marked = self.c.score(tuple(self.c.labels)) >= t
        names = list(ONE_EACH)
        best = numpy.stack([self.c.score(ONE_EACH[k]) for k in names]).argmax(0)
        masks = {k: marked & (best == i) for i, k in enumerate(names)}
        run_of = numpy.zeros(self.n + 1, int)
        for i, (a, b) in enumerate(self.runs(masks["address"] | masks["place"])):
            run_of[a:b] = i + 1
        in_address = numpy.isin(run_of, numpy.unique(run_of[masks["address"]])) & (run_of > 0)
        return masks | {"address": in_address, "place": masks["place"] & ~in_address}

    def spans(self, masks):
        return [(k, a, b) for k, m in masks.items() for a, b in self.runs(m)]

    # ---- the rules

    def findings(self, way, leniency, least):
        """Rule findings as (kind, first word, end), the ones inside another dropped."""
        out = []
        names = [n.format(leniency) for n in WAYS[way]]
        for i, text in enumerate(self.c.texts):
            a, b = text["words"]
            starts, ends = [w[1] for w in self.c.words[a:b]], [w[2] for w in self.c.words[a:b]]
            got = set()
            for name in names:
                for s, e, kind, score, _ in self.rules[name][i] if name in self.rules else ():
                    first, end = a + bisect.bisect_right(ends, s), a + bisect.bisect_left(starts, e)
                    if score >= least and first < end:
                        got.add((kind, first, end))
            out += [f for f in got if not any(g[1] <= f[1] and f[2] <= g[2] and g[1:] != f[1:] for g in got)]
        return out

    def masks(self, findings):
        out = {}
        for k, a, b in findings:
            out.setdefault(k, numpy.zeros(self.n + 1, bool))[a:b] = True
        return out

    def together(self, findings, spans, keep=False):
        """The union above. keep: the other rule tried on `choose`, where a model span keeps its kind on the words
        that no rule finding holds."""
        held = numpy.zeros(self.n + 1, bool)
        over = {}
        for f, (_, a, b) in enumerate(findings):
            held[a:b] = True
            for w in range(a, b):
                over.setdefault(w, []).append(f)
        out = self.masks(findings)
        for k, a, b in spans:
            hit = {f for w in range(a, b) for f in over.get(w, ())}
            free = [w for w in range(a, b) if not held[w]]
            for kind in {findings[f][0] for f in hit} if hit and not keep else {k}:
                out.setdefault(kind, numpy.zeros(self.n + 1, bool))[free] = True
        return out


def first_of_next(m, text_of, n):
    """For each word but the last: whether the next one is marked and of the same text."""
    return m[1:] & (text_of[1:n] == text_of[:n - 1])


def count(file, masks):
    """What a set of findings gives: per value whole under anything, under its kind, under its kind or the shared one, and
    which kinds touch it; per kind the harmless words marked."""
    none = numpy.zeros(file.n + 1, bool)
    anything = none.copy()
    for m in masks.values():
        anything |= m
    kinds = {k: masks.get(k, none) for k in FINDINGS}
    shared = {k + "+": kinds[k] | kinds[g] for k, g in SHARED.items() if k in kinds} | {"birth_date+": kinds["date"]}
    strict, generic = numpy.zeros((2, len(file.at)), bool)  # one entry for each word of each value
    for k, words in file.of_kind.items():
        strict[words] |= kinds.get(k, none)[file.at[words]]
        generic[words] |= (shared[k + "+"] if k in SHARED else kinds[k])[file.at[words]]
    harmless = {k: m[file.c.harmless] for k, m in (kinds | shared).items()} | {"all": anything[file.c.harmless]}
    amount = lambda m: numpy.add.reduceat(m[file.at].astype(int), file.start)
    size = numpy.diff([*file.start, len(file.at)])
    return {"any": numpy.logical_and.reduceat(anything[file.at], file.start),
            "strict": numpy.logical_and.reduceat(strict, file.start),
            "generic": numpy.logical_and.reduceat(generic, file.start),
            "touched": numpy.stack([amount(kinds[k]) > 0 for k in FINDINGS], 1),
            "state": numpy.stack([amount(kinds["address"]), amount(kinds["place"]), amount(anything), size], 1),
            "harmless": harmless}
