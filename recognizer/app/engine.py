"""The model: what it finds in a text, as spans in code points."""

import collections
import hashlib
import json
import threading
import time

import numpy
import onnxruntime
from tokenizers import Tokenizer

import divide

MODEL_FILES = ("config.json", "model.onnx", "tokenizer.json")
ADDRESS_LABELS = frozenset(("BUILDINGNUM", "CITY", "PROVINCE", "STREET", "ZIPCODE"))
# Dates, times and ages are of no use to the caller and are never returned.
DROPPED_LABELS = frozenset(("AGE", "DATE", "TIME"))

Span = collections.namedtuple("Span", "start end kind score")


class Timeout(Exception):
    """The deadline of a request passed."""


def kind(label):
    """The kind of the contract for a label of the model; None for a label that is not returned."""
    if label == "FULLNAME":
        return "person"
    if label in ADDRESS_LABELS:
        return "address"
    return None if label in DROPPED_LABELS else "other"


def spans(text, tokens, floor):
    """The spans of the tokens (start, end, label, score), given in the order of the text.

    Tokens of one label with only white space between them, both under or both over one half, are one span whose
    score is the highest of theirs. Tokens under floor are left out, and so is a token that overlaps one already
    taken. The labels become kinds after the merging, so that a street and its number stay two spans.
    """
    merged, taken = [], 0
    for start, end, label, score in tokens:
        while start < end and text[start].isspace():
            start += 1
        if start >= end or start < taken:
            continue
        taken = end
        if score < floor:
            continue
        last = merged[-1] if merged else None
        if last and last[2] == label and not text[last[1] : start].strip() and (last[3] >= 0.5) == (score >= 0.5):
            last[1], last[3] = end, max(last[3], score)
        else:
            merged.append([start, end, label, score])
    return [Span(s, e, kind(label), round(score, 3)) for s, e, label, score in merged if kind(label)]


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


class Engine:
    """One ONNX Runtime session; one run at a time, taken part by part."""

    def __init__(self, directory, threads, part_chars, part_overlap, part_tokens, floor):
        onnxruntime.disable_telemetry_events()
        self.part_chars, self.part_overlap, self.part_tokens = part_chars, part_overlap, part_tokens
        self.floor = floor
        self.digest = digest(directory)
        with open(f"{directory}/config.json", encoding="utf-8") as f:
            labels = json.load(f)["id2label"]
        self._labels = [labels[str(i)] for i in range(len(labels))]
        self._outside = self._labels.index("O")
        self._tokenizer = Tokenizer.from_file(f"{directory}/tokenizer.json")
        options = onnxruntime.SessionOptions()
        options.intra_op_num_threads = threads
        options.inter_op_num_threads = 1
        options.log_severity_level = 3
        self._session = onnxruntime.InferenceSession(f"{directory}/model.onnx", options, providers=["CPUExecutionProvider"])
        self._inputs = [i.name for i in self._session.get_inputs()]
        self._turns = _Turns()

    def analyse(self, text, deadline=None, waited=None):
        """The spans of text. deadline is on the clock of time.monotonic; past it, Timeout is raised before the
        next part. The seconds spent waiting for the model are added to waited[0]."""
        if not text:
            return []
        found = {}  # (start, end) -> (distance from the nearer edge of its part, label, score)
        for first, last, encoded in self._parts(text):
            for start, end, label, score in self._run(text[first:last], encoded, deadline, waited):
                # A token that two parts read keeps the answer of the part where it is farther from an edge.
                edge = min(start, last - first - end)
                place = (first + start, first + end)
                if place not in found or edge > found[place][0]:
                    found[place] = (edge, label, score)
        return spans(text, [(s, e, label, score) for (s, e), (_, label, score) in sorted(found.items())], self.floor)

    def _parts(self, text):
        """(start, end, encoded) of each run of text: parts of characters, divided again where they hold too many
        tokens. They are made one at a time, so that the deadline is read between them."""
        for first, last in divide.parts(text, self.part_chars, self.part_overlap):
            yield from divide.fit(text, first, last, self.part_overlap, self.part_tokens, self._tokenizer.encode)

    def _run(self, part, encoded, deadline, waited):
        """The tokens of one part, as (start, end, label, score) in characters of the part."""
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
            ids = numpy.array([encoded.ids], dtype=numpy.int64)
            feed = {"input_ids": ids, "attention_mask": numpy.ones_like(ids)}
            logits = self._session.run(None, {name: feed[name] for name in self._inputs})[0][0]
        finally:
            self._turns.release()
        logits = logits - logits.max(-1, keepdims=True)
        probability = numpy.exp(logits)
        probability /= probability.sum(-1, keepdims=True)
        score = 1 - probability[:, self._outside]
        probability[:, self._outside] = -1
        label = probability.argmax(-1)
        out = []
        for (start, end), i, value in zip(encoded.offsets, label, score):
            while start < end and part[start].isspace():
                start += 1
            if start < end:
                out.append((start, end, self._labels[i].partition("-")[2], float(value)))
        return out
