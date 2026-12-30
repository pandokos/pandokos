"""Shared setup of the trial: trial B's inputs and counting, imported from its folder."""
import os
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "b"))
os.environ.setdefault("B_OUT", "/tmp/presidio-g/b")
OUT = Path(os.environ.get("G_OUT", "/tmp/presidio-g"))
OUT.mkdir(parents=True, exist_ok=True)

from common import ENTITY, KINDS, LANGS, ROOT, analyze, engine, go, load, predefined, six  # noqa: E402,F401
