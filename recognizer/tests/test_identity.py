"""T-2724: the digest of the recognizer is of everything an answer depends on, and of nothing else."""
import os
import shutil
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from _fakes import APP, MODULES, analysis, model

LISTS = ("modules/languages/it/first.txt", "modules/languages/it/last.txt", "modules/languages/it/common.txt")


class Identity(unittest.TestCase):
    def setUp(self):
        held = TemporaryDirectory()
        self.addCleanup(held.cleanup)
        self.root = Path(held.name)
        ignore = shutil.ignore_patterns("__pycache__", "modules")
        shutil.copytree(APP, self.root / "app", ignore=ignore)
        shutil.copytree(MODULES, self.root / "modules")
        (self.root / "model").mkdir()
        for name in model.MODEL_FILES:
            (self.root / "model" / name).write_text(name, encoding="utf-8")
        for name in LISTS:
            (self.root / name).write_text("zorvan\t3\n", encoding="utf-8")
        (self.root / "requirements.txt").write_text("regex==1\n", encoding="utf-8")

    def digest(self):
        r = self.root
        return analysis.identity(r / "app", r / "modules", r / "model", r / "requirements.txt")

    def test_it_is_the_same_for_the_same_bytes(self):
        first = self.digest()
        self.assertRegex(first, r"^sha256:[0-9a-f]{64}$")
        os.utime(self.root / "modules" / LISTS[0].removeprefix("modules/"), (1, 1))
        (self.root / "app" / "__pycache__").mkdir()
        (self.root / "app" / "__pycache__" / "server.cpython-313.pyc").write_bytes(b"compiled")
        self.assertEqual(self.digest(), first)

    def test_it_changes_with_one_byte(self):
        for name in ("model/model.onnx", "model/config.json", "model/tokenizer.json", "modules/countries/IT/rules.toml",
                     "modules/languages/it/words.toml", LISTS[0], "app/engine.py", "requirements.txt"):
            with self.subTest(file=name):
                before = self.digest()
                with open(self.root / name, "ab") as f:
                    f.write(b"#")
                self.assertNotEqual(self.digest(), before)
