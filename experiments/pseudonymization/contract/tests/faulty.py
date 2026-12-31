"""The recognizer with one part broken once it is loaded: FAULT is empty (nothing), model, model-nan, engine or warning."""
import logging
import os
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "recognizer"))
import server  # noqa: E402

FAULT, PIECE = os.environ.get("FAULT", ""), "Ermenegilda Fantozzini"  # an invented name: an error whose message holds a piece of a text


def fail(*_, **__):
    raise RuntimeError(PIECE)


class Session:
    """In place of the session of the network."""

    def __init__(self, real):
        self.real = real

    def run(self, *a):
        if FAULT == "model":
            fail()
        out = self.real.run(*a)
        out[0][:] = float("nan")
        return out


def broken(recognizer):
    if FAULT.startswith("model"):
        recognizer.model._session = Session(recognizer.model._session)
    elif FAULT and recognizer.engine.name == "presidio":
        rule = next(x for x in recognizer.engine.analyzer.registry.recognizers if x.name == "phone:IT")
        # "warning" is what Presidio does when a pattern takes too long: it says so and goes on without
        warn = lambda *_, **__: logging.getLogger("presidio-analyzer").warning("%s timed out", PIECE) or []  # noqa: E731
        rule.analyze = warn if FAULT == "warning" else fail
    elif FAULT:
        recognizer.engine.find = fail


class Service(server.Service):
    def load(self):
        super().load()
        broken(self.recognizer)


if __name__ == "__main__":
    server.Service = Service
    sys.exit(server.main())
