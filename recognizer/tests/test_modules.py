"""T-2717: a module is a folder of data."""
import shutil
import unittest
from contextlib import contextmanager
from pathlib import Path
from tempfile import TemporaryDirectory

from _fakes import MODULES, recognizer
from engine import Engine
from modules import Modules


@contextmanager
def copy():
    with TemporaryDirectory() as directory:
        yield Path(shutil.copytree(MODULES, Path(directory) / "modules"))


def load(folder):
    Engine(Modules(folder))


def append(path, text):
    with open(path, "a", encoding="utf-8") as f:
        f.write(text)


def prepend(path, text):
    old = path.read_text(encoding="utf-8") if path.exists() else ""
    path.write_text(text + old, encoding="utf-8")


class Load(unittest.TestCase):
    def test_every_folder_is_a_module(self):
        with recognizer() as r:
            info = r.info()
        self.assertEqual(info["countries"], sorted(p.name for p in (MODULES / "countries").iterdir()))
        self.assertEqual(sorted(info["languages"]), sorted(p.name for p in (MODULES / "languages").iterdir()))
        self.assertEqual(len(info["kinds"]), 19)

    def fails(self, file, change, named=None):
        with copy() as folder:
            change(folder / file)
            with self.assertRaises(Exception) as caught:
                load(folder)
            self.assertIn(named or file, str(caught.exception))

    def test_an_unknown_key_names_the_file(self):
        for file in ("countries/IT/rules.toml", "international/rules.toml", "international/names.toml",
                     "languages/it/words.toml"):
            with self.subTest(file=file):
                self.fails(file, lambda p: prepend(p, "surprise = 1\n"))
        rule = '\n[[rules]]\nname = "x"\nkind = "email"\nshapes = ["x"]\n'
        self.fails("countries/IT/rules.toml", lambda p: append(p, rule + "surprise = 1\n"))
        self.fails("countries/IT/measured.toml", lambda p: prepend(p, 'surprise = 1\n'))

    def test_a_check_that_does_not_resolve(self):
        code = '\n[[codes]]\nname = "x"\nkind = "tax_code"\ncheck = "it.nothing"\nshape = "x"\n'
        self.fails("countries/IT/rules.toml", lambda p: append(p, code))

    def test_a_shape_that_does_not_compile(self):
        self.fails("countries/IT/rules.toml", lambda p: append(p, '\n[[rules]]\nname = "x"\nkind = "email"\nshapes = ["("]\n'))

    def test_an_unknown_kind(self):
        self.fails("countries/IT/rules.toml", lambda p: append(p, '\n[[rules]]\nname = "x"\nkind = "horoscope"\nshapes = ["x"]\n'))
        self.fails("countries/IT/measured.toml", lambda p: p.write_text('[it]\nkinds = ["horoscope"]\n', encoding="utf-8"))

    def test_a_folder_whose_name_is_not_a_code(self):
        for parent, name in (("countries", "Italy"), ("countries", "it"), ("languages", "IT"), ("languages", "english")):
            with self.subTest(folder=f"{parent}/{name}"):
                self.fails(f"{parent}/{name}", Path.mkdir)

    def test_a_file_that_a_module_does_not_know(self):
        for file in ("countries/IT/measures.toml", "languages/it/firsts.txt"):
            with self.subTest(file=file):
                folder, _, name = file.rpartition("/")
                self.fails(file, lambda p: p.write_text("", encoding="utf-8"), named=name)
                self.fails(file, lambda p: p.write_text("", encoding="utf-8"), named=folder)

    def test_lists_of_a_language_are_three_or_none(self):
        for present in (("first.txt",), ("first.txt", "last.txt")):
            with self.subTest(present=present), copy() as folder:
                for name in ("first.txt", "last.txt", "common.txt"):
                    (folder / "languages" / "it" / name).unlink(missing_ok=True)
                for name in present:
                    (folder / "languages" / "it" / name).write_text("zorvan\t3\n", encoding="utf-8")
                with self.assertRaises(Exception) as caught:
                    load(folder)
                self.assertIn("languages/it", str(caught.exception))

    def test_a_new_folder_is_in_the_catalogue(self):
        with copy() as folder:
            shutil.copytree(folder / "countries" / "FR", folder / "countries" / "PT")
            (folder / "countries" / "PT" / "measured.toml").unlink(missing_ok=True)
            shutil.copytree(folder / "languages" / "fr", folder / "languages" / "pt")
            with recognizer(folder) as r:
                info = r.info()
            self.assertIn("PT", info["countries"])
            self.assertIn("pt", info["languages"])
            self.assertIn("PT", info["kinds"]["vat"]["countries"])
