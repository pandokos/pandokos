"""Shared by the scripts of this folder: the model read one label at a time, and the `choose` halves.

MODEL names the folder with model.onnx, config.json and tokenizer.json (the 8-bit model of ../../languages),
KINDS_DATA the folder written by ../build.py, KINDS_OUT the folder for the probabilities. Only `*-choose.jsonl` is
ever opened: these scripts choose groupings and thresholds, so the other half must stay unseen.
"""
import json
import os
import re
import sys
from pathlib import Path

import numpy

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[1] / "languages"))
sys.dont_write_bytecode = True
import run  # noqa: E402
from score import base  # noqa: E402

whole_words = base.whole_words

PAIRS = ("it-IT", "en-GB", "en-US", "fr-FR", "de-DE", "es-ES")
DATA = Path(os.environ.get("KINDS_DATA", "/tmp/pandokos-kinds"))
OUT = Path(os.environ.get("KINDS_OUT", "/tmp/pandokos-kinds/m3-out"))


def labels():
    """The names of the model's labels, without B- and I-, without O."""
    config = json.loads((Path(os.environ["MODEL"]) / "config.json").read_text(encoding="utf-8"))["id2label"]
    return sorted({v.split("-", 1)[1] for v in config.values() if v != "O"})


def model(groups, threads):
    """The model of ../../languages, giving for each token one summed probability for each group of labels."""
    run.folder = lambda key: Path(os.environ["MODEL"])
    run.MODELS["groups"] = (tuple(tuple(g) for g in groups), 512, 64)
    return run.Model("groups", threads)


def rows(pair):
    with open(DATA / f"{pair}-choose.jsonl", encoding="utf-8") as f:
        return [json.loads(line) for line in f]


# The grouping of planning/proposals/recognizer-on-presidio.md, "Passo 3. I kind": the hypothesis under test.
# An address is read with LOCATION joined to it; how is in `Corpus.spans`.
PROPOSED = {
    "person": ("PERSON",), "address": ("STREET_ADDRESS", "POSTCODE"), "place": ("LOCATION",), "email": ("EMAIL",),
    "phone": ("PHONE",), "card": ("CREDIT_CARD", "CREDIT_CARD_CVV"), "bank_account": ("BANK_ACCOUNT",),
    "tax_code": ("TAX_ID",), "vat": (),
    "identity_document": ("NATIONAL_ID", "PASSPORT", "DRIVER_LICENSE", "MEDICAL_ID", "LICENSE_NUMBER"),
    "birth_date": ("DATE_OF_BIRTH", "AGE"), "date": ("DATE",), "organization": ("ORGANIZATION",),
    "account": ("USERNAME", "ACCOUNT_ID"), "secret": ("PASSWORD", "SECRET"),
    "network_address": ("IP_ADDRESS", "MAC_ADDRESS", "DEVICE_ID"), "url": ("URL",), "coordinates": ("COORDINATE",),
    "vehicle": ("VEHICLE_ID",),
}


class Corpus:
    """The six halves as words (runs of letters and digits) and tokens, with the probabilities of every label."""

    def __init__(self):
        self.labels = labels()
        self.pairs = PAIRS
        offsets_of, probs, ti, wi = [], [], [], []
        self.words, self.values, self.texts = [], [], []
        harmless, harmless_pair, category, negative = [], [], [], []
        n_tokens = 0
        for p, pair in enumerate(PAIRS):
            every = rows(pair)
            shards = sorted(OUT.glob(f"{pair}-*.npz"))
            data = [numpy.load(s) for s in shards]
            counts = numpy.concatenate([d["counts"] for d in data])
            if len(counts) != len(every):
                raise SystemExit(f"{pair}: {len(counts)} texts read of {len(every)}; run infer.py again")
            offsets = numpy.concatenate([d["offsets"] for d in data])
            probs.append(numpy.concatenate([d["probs"] for d in data]))
            a = 0
            for row, count in zip(every, counts):
                text, first_word = row["text"], len(self.words)
                runs = [m.span() for m in re.finditer(r"[^\W_]+", text)]
                at = {}
                for n, (x, y) in enumerate(runs):
                    self.words.append((len(self.texts), x, y))
                    at.update((i, first_word + n) for i in range(x, y))
                tokens_of = {}
                for k in range(count):
                    s, e = offsets[a + k]
                    s, e = whole_words(text, int(s), int(e))
                    for w in sorted({at[i] for i in range(s, e) if i in at}):
                        ti.append(n_tokens + a + k)
                        wi.append(w)
                        tokens_of.setdefault(w, []).append(n_tokens + a + k)
                known = set()
                for v in row["entities"]:
                    known.update(range(v["start"], v["end"]))
                    inside = sorted({at[i] for i in range(v["start"], v["end"]) if i in at})
                    self.values.append({
                        "pair": pair, "kind": v["label"], "code": v["code"], "also": v.get("also", []),
                        "optional": v.get("optional", False), "tags": v.get("tags", []), "form": row["form"],
                        "words": inside, "parts": [(x["part"], sorted({at[i] for i in range(x["start"], x["end"]) if i in at}))
                                              for x in v.get("parts", [])],
                        "tokens": sorted({t for w in inside for t in tokens_of.get(w, [])}),
                        "text": len(self.texts)})
                planted = {i: h["category"] for h in row["harmless"] for i in range(h["start"], h["end"])}
                for m in re.finditer(r"\w+", text):
                    if known & set(range(*m.span())):
                        continue
                    harmless.append(at.get(m.start(), -1))
                    harmless_pair.append(p)
                    category.append(planted.get(m.start(), "not planted"))
                    negative.append("negative" in row.get("tags", []))
                self.texts.append({"pair": pair, "text": text, "words": (first_word, len(self.words))})
                a += count
            n_tokens += a
        self.probs = numpy.concatenate(probs)
        self.ti, self.wi = numpy.array(ti), numpy.array(wi)
        self.harmless = numpy.array(harmless)  # word of each harmless word, -1 where no token can mark it
        self.harmless_pair = numpy.array(harmless_pair)
        self.category, self.negative = numpy.array(category), numpy.array(negative)
        self.cache = {}

    def token_score(self, group):
        columns = [self.labels.index(x) for x in group]
        return self.probs[:, columns].sum(1) if columns else numpy.zeros(len(self.probs), numpy.float32)

    def score(self, group):
        """For each word the highest summed probability of the group among its tokens."""
        key = tuple(sorted(group))
        if key not in self.cache:
            out = numpy.zeros(len(self.words) + 1, numpy.float32)  # the last one stands for word -1
            numpy.maximum.at(out, self.wi, self.token_score(key)[self.ti])
            self.cache[key] = out
        return self.cache[key]

    def spans(self, t, groups=PROPOSED, place_t=None):
        """One address, one span. Words that reach t as street/postcode plus location join when only spaces and
        punctuation separate them; a run is an address if one of its words reaches t as street/postcode alone.

        Returns the words marked address, the run of each (0 for none), and the words marked place (location
        alone at place_t, outside every address).
        """
        seed = self.score(groups["address"]) >= t
        joined = self.score(groups["address"] + groups["place"]) >= t
        text_of = numpy.array([w[0] for w in self.words] + [-1])
        first = joined.copy()  # a run starts at a joined word that does not follow one of the same text
        first[1:] &= ~(joined[:-1] & (text_of[1:] == text_of[:-1]))
        run_of = numpy.cumsum(first) * joined
        marked = joined & numpy.isin(run_of, numpy.unique(run_of[seed & joined]))
        run_of = run_of * marked
        place = (self.score(groups["place"]) >= (place_t if place_t is not None else t)) & ~marked
        return marked, run_of, place


def accepted(value):
    return {value["kind"], *value["also"]}


def table(header, lines):
    return "\n".join(["| " + " | ".join(header) + " |", "|" + "---|" * len(header)]
                     + ["| " + " | ".join(map(str, x)) + " |" for x in lines]) + "\n"


def share(k, n):
    return f"{100 * k / n:.1f}" if n else "-"

# What the measure asks for instead: the labels of numbers that name a person or a firm are one group, since the
# model does not tell a tax number from a document or a VAT number; the birth date is read as a date; most IBANs
# are called a credit card, so bank_account reads that label too (the check digits tell the two apart).
CODE = ("TAX_ID", "NATIONAL_ID", "PASSPORT", "DRIVER_LICENSE", "MEDICAL_ID", "LICENSE_NUMBER")
FINAL = {**{k: v for k, v in PROPOSED.items() if k not in ("tax_code", "vat", "identity_document", "birth_date")},
         "code": CODE, "bank_account": ("BANK_ACCOUNT", "CREDIT_CARD"), "date": ("DATE", "DATE_OF_BIRTH")}
# The kinds of the data that each group of FINAL answers for.
ANSWERS = {k: (k,) for k in FINAL} | {"code": ("tax_code", "vat", "identity_document"), "date": ("date", "birth_date")}
