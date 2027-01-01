"""What the unit tests share: where the code and the modules are, and a model that reads what a test says.

Every name, address and code here is invented.
"""
import json
import socket
import sys
import threading
import urllib.error
import urllib.request
from contextlib import contextmanager
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import mock

ROOT = Path(__file__).resolve().parents[1]
APP, MODULES = ROOT / "app", ROOT / "modules"
sys.path[:0] = [str(APP), "/deps"]

import numpy  # noqa: E402

import analysis  # noqa: E402
import limits  # noqa: E402
import model  # noqa: E402
import server  # noqa: E402

PLANTED = "Ermenegilda" + " " + "Fantozzini"


def row(**scores):
    """The probabilities of one word, by the columns of the model."""
    return [scores.get(c.replace(" ", "_"), 0.0) for c in model.COLUMNS]


def reading(words, *rows):
    return model.Reading(words, numpy.array(rows or [row() for _ in words], dtype=float).reshape(len(words), len(model.COLUMNS)))


def words_of(text):
    return [m.span() for m in model.WORD.finditer(text)]


def read_by_model(text, scores):
    """The Reading that Model.read makes of a text whose tokens are its words, each scored by scores(word)."""
    words = words_of(text)

    class Encoded:
        ids, offsets = list(range(len(words))), words

    class Tokens:
        def encode(self, _, add_special_tokens=False):
            return Encoded

    fake = model.Model.__new__(model.Model)
    fake._tokenizer = Tokens()
    fake._run = lambda part, deadline, waited: numpy.array([scores(text[a:b]) for a, b in (words[i] for i in part)])
    return fake.read(text, words)


# The digest of the files of the model that model.lock names.
LOCKED = next(line.split()[1] for line in (ROOT / "model.lock").read_text(encoding="utf-8").splitlines()
              if line.startswith("digest "))


class FakeModel:
    """In place of the model: it reads nothing in any text, or fails."""

    digest = LOCKED
    fails = False

    def __init__(self, directory, threads):
        pass

    def read(self, text, words, deadline=None, waited=None):
        if self.fails:
            raise RuntimeError(PLANTED)
        return reading(words)


def settings(directory="/nowhere"):
    return limits.parse({"RECOGNIZER_MODEL_DIR": str(directory), "RECOGNIZER_THREADS": "1"})


@contextmanager
def recognizer(modules=MODULES):
    """The recognizer with the real modules and engine and no model."""
    with mock.patch.object(analysis, "Model", FakeModel):
        yield analysis.Recognizer(settings(), modules)


def request(texts, kinds, language=None, country=None, candidates=None):
    """A request as server.decode gives it."""
    body = {"texts": texts, "kinds": kinds}
    body |= {k: v for k, v in (("language", language), ("country", country), ("candidates", candidates)) if v is not None}
    return server.decode(json.dumps(body).encode())


class Log:
    def __init__(self):
        self.text = ""

    def write(self, s):
        self.text += s

    def flush(self):
        pass


@contextmanager
def serving():
    """(service, ask, log): the server of the API on a free port, its recognizer loaded with no model."""
    with TemporaryDirectory() as directory, mock.patch.object(analysis, "Model", FakeModel):
        for name in model.MODEL_FILES:
            Path(directory, name).write_text("{}", encoding="utf-8")
        log = Log()
        with mock.patch.object(sys, "stdout", log):
            service = server.Service(settings(directory))
            service.load()
            with socket.socket() as s:
                s.bind(("127.0.0.1", 0))
                port = s.getsockname()[1]
            http = server.Server(f"127.0.0.1:{port}", "api", service)
            threading.Thread(target=http.serve_forever, daemon=True).start()

            def ask(body):
                post = urllib.request.Request(f"http://127.0.0.1:{port}/v2/analyze", json.dumps(body).encode(),
                                              {"Content-Type": "application/json"})
                try:
                    with urllib.request.urlopen(post, timeout=30) as answer:
                        return answer.status, json.loads(answer.read())
                except urllib.error.HTTPError as error:
                    return error.code, json.loads(error.read())

            try:
                yield service, ask, log
            finally:
                http.shutdown()
                http.server_close()
