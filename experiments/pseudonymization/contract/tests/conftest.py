"""The recognizer under test: the one at RECOGNIZER_PORT, or one started here with RECOGNIZER_ENGINE.

A test reads only what comes over HTTP. The tests of a failure need a recognizer that fails: they start one with
faulty.py, which breaks the model or the engine from outside. MODEL and NAMES are those of ../measure/serve.sh.
"""
import os
import subprocess
import sys
import time
from pathlib import Path

import pytest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "measure"))
from client import call  # noqa: E402

ENGINE = os.environ.get("RECOGNIZER_ENGINE", "presidio")
PORTS = iter(range(int(os.environ.get("TEST_PORTS", "18190")), 65000, 2))


class Started:
    def __init__(self, fault, log):
        self.port, self.log = next(PORTS), log
        env = {**os.environ, "RECOGNIZER_ENGINE": ENGINE, "RECOGNIZER_ADDRESS": f"127.0.0.1:{self.port}", "FAULT": fault,
               "RECOGNIZER_HEALTH_ADDRESS": f"127.0.0.1:{self.port + 1}", "RECOGNIZER_THREADS": "2", "PYTHONDONTWRITEBYTECODE": "1",
               "RECOGNIZER_MODEL_DIR": os.environ["MODEL"], "RECOGNIZER_LISTS_DIR": os.environ.get("NAMES", "")}
        with open(log, "w") as out:
            self.process = subprocess.Popen([sys.executable, str(HERE / "faulty.py")], env=env, stdout=out, stderr=out)
        for _ in range(600):
            try:
                if call(self.port + 1, "/readyz")[0] == 200:
                    return
            except OSError:
                pass
            if self.process.poll() is not None:
                break
            time.sleep(.1)
        self.stop()
        raise RuntimeError(log.read_text())

    def stop(self):
        self.process.terminate()
        self.process.wait(20)


@pytest.fixture(scope="session")
def server(tmp_path_factory):
    """(port, file of the log or None)"""
    if port := os.environ.get("RECOGNIZER_PORT"):
        yield int(port), None
        return
    s = Started("", tmp_path_factory.mktemp("log") / "log")
    yield s.port, s.log
    s.stop()


@pytest.fixture(scope="session")
def port(server):
    return server[0]


@pytest.fixture
def faulty(tmp_path):
    held = []

    def start(fault):
        held.append(Started(fault, tmp_path / fault))
        return held[-1]
    yield start
    for s in held:
        s.stop()
