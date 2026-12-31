"""The model: the probability of each kind for each word of a text, and the spans that pass the thresholds."""
import collections
import hashlib
import json
import re
import threading
import time
from itertools import pairwise

import numpy
import onnxruntime
from tokenizers import Tokenizer

import limits

MODEL_FILES = ("config.json", "model.onnx", "tokenizer.json")
WORD = re.compile(r"[^\W_]+")
# What stands between two cells of a table.
CELL = re.compile(r"[\t|;]")

CODE = ("TAX_ID", "NATIONAL_ID", "PASSPORT", "DRIVER_LICENSE", "MEDICAL_ID", "LICENSE_NUMBER")
# The labels of the model that make each kind, and the lowest probability at which a word is taken: the model reads
# national codes as one kind. An address is read at two thresholds, below.
KINDS = {
    "person": (("PERSON",), .005), "address": (("STREET_ADDRESS", "POSTCODE"), None), "place": (("LOCATION",), .01),
    "email": (("EMAIL",), .01), "phone": (("PHONE",), .01), "card": (("CREDIT_CARD", "CREDIT_CARD_CVV"), .02),
    "bank_account": (("BANK_ACCOUNT", "CREDIT_CARD"), .02), "date": (("DATE", "DATE_OF_BIRTH"), .93),
    "organization": (("ORGANIZATION",), .01), "account": (("USERNAME", "ACCOUNT_ID"), .45),
    "secret": (("PASSWORD", "SECRET"), .05), "network_address": (("IP_ADDRESS", "MAC_ADDRESS", "DEVICE_ID"), .03),
    "url": (("URL",), .01), "coordinates": (("COORDINATE",), .01), "vehicle": (("VEHICLE_ID",), .01), "id_code": (CODE, .51),
}
# A run of words that are likely a street, a postcode or a town is an address if one of them is surely a street or postcode.
ADDRESS_HIGH, ADDRESS_LOW = .65, .01
# A known word is no name when the model is this sure that it is not; a similar one is a name written wrong only when
# the model is this sure that it is one.
KNOWN_BAR, SIMILAR_BAR = 1.77828e-05, .8
# A similar word that is not sure to be written wrong is another name from this on; under it, it is no name. A bar of
# the verdicts, which does not move with the bar of the kind.
SIMILAR_NAME_BAR = .01

COLUMNS = (*KINDS, "near an address", "bank account alone")
LABELS = (*(labels for labels, _ in KINDS.values()), (*KINDS["address"][0], *KINDS["place"][0]), ("BANK_ACCOUNT",))


class Timeout(Exception):
    """The deadline of a request passed."""


def digest(directory):
    """The SHA-256 of the lines that sha256sum writes for the three files of the model."""
    lines = hashlib.sha256()
    for name in MODEL_FILES:
        with open(f"{directory}/{name}", "rb") as f:
            lines.update(f"{hashlib.file_digest(f, 'sha256').hexdigest()}  {name}\n".encode())
    return "sha256:" + lines.hexdigest()


class _Turns:
    """A lock that is given to those who wait in the order in which they came."""

    def __init__(self):
        self._guard = threading.Lock()
        self._waiting = collections.deque()
        self._busy = False

    def acquire(self, timeout):
        with self._guard:
            if not self._busy:
                self._busy = True
                return True
            turn = threading.Event()
            self._waiting.append(turn)
        if turn.wait(timeout):
            return True
        with self._guard:
            if turn.is_set():  # given just as the time ran out
                return True
            self._waiting.remove(turn)
            return False

    def release(self):
        with self._guard:
            if self._waiting:
                self._waiting.popleft().set()
            else:
                self._busy = False


def runs(flags):
    """The runs of true values, as (first, end)."""
    out, start = [], None
    for i, on in enumerate([*flags, False]):
        if on and start is None:
            start = i
        elif not on and start is not None:
            out.append((start, i))
            start = None
    return out


class Reading:
    """What the model says of one text: a row of probabilities, by COLUMNS, for each word; and the words before which a
    cell of a table ends."""

    def __init__(self, words, exact, cells=()):
        self.words, self.exact, self.cells = words, exact, cells
        self.score = exact.round(6)

    def column(self, name):
        return self.score[:, COLUMNS.index(name)]

    def person(self, first, end):
        """How likely one of these words is of a person, not rounded."""
        return float(self.exact[first:end, COLUMNS.index("person")].max())

    def spans(self, kinds):
        """[(first word, end, kind, how likely)] of the kinds asked."""
        out, inside = [], numpy.zeros(len(self.words), bool)
        if "address" in kinds and self.words:
            street = self.column("address")
            near = runs(self.column("near an address") >= ADDRESS_LOW)
            for a, b in (piece for a, b in near for piece in pairwise([a, *(c for c in self.cells if a < c < b), b])):
                if street[a:b].max() >= ADDRESS_HIGH:
                    out.append((a, b, "address", float(street[a:b].max())))
                    inside[a:b] = True
        for kind, (_, low) in KINDS.items():
            if kind in kinds and low is not None and self.words:
                marked = self.column(kind) >= low
                sure = self.column("bank account alone" if kind == "bank_account" else kind)
                out += [(a, b, kind, float(sure[a:b].max())) for a, b in runs(marked & ~inside if kind == "place" else marked)]
        return out


class Model:
    """One ONNX Runtime session; one run at a time, taken part by part."""

    def __init__(self, directory, threads):
        onnxruntime.disable_telemetry_events()
        self.digest = digest(directory)
        with open(f"{directory}/config.json", encoding="utf-8") as f:
            labels = json.load(f)["id2label"]
        names = [labels[str(i)].partition("-")[2] or labels[str(i)] for i in range(len(labels))]
        if missing := {x for group in LABELS for x in group} - set(names):
            raise ValueError(f"the model has no label {sorted(missing)}")
        self._columns = [[i for i, name in enumerate(names) if name in group] for group in LABELS]
        self._tokenizer = Tokenizer.from_file(f"{directory}/tokenizer.json")
        self._tokenizer.no_truncation()
        self._tokenizer.no_padding()
        empty = self._tokenizer.encode("").ids
        self._first, self._last = empty[:1], empty[1:]
        options = onnxruntime.SessionOptions()
        options.intra_op_num_threads = threads
        options.inter_op_num_threads = 1
        options.log_severity_level = 3
        self._session = onnxruntime.InferenceSession(f"{directory}/model.onnx", options, providers=["CPUExecutionProvider"])
        self._inputs = [i.name for i in self._session.get_inputs()]
        self._turns = _Turns()

    def read(self, text, words, deadline=None, waited=None):
        """The Reading of a text. deadline is on the clock of time.monotonic; past it, Timeout is raised before the
        next part. The seconds spent waiting for the model are added to waited[0]."""
        out = numpy.zeros((len(words), len(COLUMNS)))
        encoded = self._tokenizer.encode(text, add_special_tokens=False)
        ids, size = encoded.ids, limits.PART_TOKENS - 2
        best, edge = numpy.zeros((len(ids), len(COLUMNS))), numpy.full(len(ids), -1)
        for start in range(0, max(len(ids) - limits.PART_OVERLAP, 1) if ids else 0, size - limits.PART_OVERLAP):
            part = ids[start:start + size]
            found = self._run(part, deadline, waited)
            # A token that two parts read keeps the answer of the part where it is farther from an edge.
            mine = numpy.minimum(numpy.arange(len(part)), numpy.arange(len(part))[::-1])
            better = mine > edge[start:start + size]
            best[start:start + size][better], edge[start:start + size][better] = found[better], mine[better]
        w = 0
        for (a, b), row in zip(encoded.offsets, best):
            while a < b and text[a].isspace():
                a += 1
            while w and words[w - 1][1] > a:
                w -= 1
            while w < len(words) and words[w][1] <= a:
                w += 1
            i = w
            while i < len(words) and words[i][0] < b and a < b:
                numpy.maximum(out[i], row, out=out[i])
                i += 1
        cells = [i for i in range(1, len(words)) if CELL.search(text, words[i - 1][1], words[i][0])]
        return Reading(words, out, cells)

    def _run(self, part, deadline, waited):
        arrived = time.monotonic()
        left = None if deadline is None else deadline - arrived
        if left is not None and left <= 0 or not self._turns.acquire(left):
            raise Timeout
        try:
            began = time.monotonic()
            if waited is not None:
                waited[0] += began - arrived
            if deadline is not None and began >= deadline:
                raise Timeout
            ids = numpy.array([self._first + part + self._last], dtype=numpy.int64)
            feed = {"input_ids": ids, "attention_mask": numpy.ones_like(ids), "token_type_ids": numpy.zeros_like(ids)}
            logits = self._session.run(None, {name: feed[name] for name in self._inputs})[0][0]
        finally:
            self._turns.release()
        logits = logits[1:len(part) + 1].astype(numpy.float64)
        if not numpy.isfinite(logits).all():
            raise ValueError("the model gives no numbers")
        p = numpy.exp(logits - logits.max(-1, keepdims=True))
        p /= p.sum(-1, keepdims=True)
        return numpy.stack([p[:, c].sum(-1) for c in self._columns], -1)
