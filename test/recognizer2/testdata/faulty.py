"""The recognizer with one part broken once it is loaded: FAULT is model, model-nan, engine or warning."""
import os
import sys

sys.path.insert(0, "/app/recognizer")
import server  # noqa: E402

FAULT = os.environ["FAULT"]
PIECE = "Ermenegilda Fantozzini"  # an invented name: an error whose message holds a piece of a text


def fail(*_, **__):
    # "warning" is a shape that passes its time.
    raise (TimeoutError if FAULT == "warning" else RuntimeError)(PIECE)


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


class Service(server.Service):
    def load(self):
        super().load()
        if FAULT.startswith("model"):
            self.recognizer.model._session = Session(self.recognizer.model._session)
        else:
            self.recognizer.engine.find = fail


if __name__ == "__main__":
    server.Service = Service
    sys.exit(server.main())
