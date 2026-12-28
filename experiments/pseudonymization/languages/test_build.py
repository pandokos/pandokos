"""python3 -m unittest test_build (from this folder)."""
import tempfile
import re
import subprocess
import sys
import unittest
from pathlib import Path

import build as b

HERE = Path(__file__).parent
BUILT = {(lang, name): b.build(lang, name) for lang in b.LANGS for name in b.HALVES}


def pool(half, what):
    if what == "names":
        values = [v for k in b.FIRST_KINDS for v in b.items(half[k])]
    elif what == "surnames":
        values = [v for k in b.SURNAME_KINDS for v in b.items(half["s_" + k])]
    elif what == "streets":
        values = [v for r in half["regions"] for v in b.items(r["streets"])]
    elif what == "cities":
        values = [v.split(":")[0] for r in half["regions"] for v in b.items(r["cities"])]
    else:
        values = half["person"] + half["address"] + half["trap"] + half["plain"] + half["city"]
    return [v.lower() for v in values]


class Corpus(unittest.TestCase):
    def test_list_sizes(self):
        sizes = {"common": 25, "word": 10, "foreign": 15, "short": 10, "s_common": 30, "s_word": 10, "s_foreign": 10, "s_particle": 5}
        for lang in b.LANGS:
            for name in b.HALVES:
                half = b.MATERIAL[lang][name]
                for key, n in sizes.items():
                    self.assertEqual(len(b.items(half[key])), n, (lang, name, key))
                for what, n in (("streets", 30), ("cities", 20)):
                    self.assertEqual(len(pool(half, what)), n, (lang, name, what))
                self.assertEqual(len(half["person"]), 70, (lang, name))
                self.assertEqual(len(half["address"]), 40, (lang, name))
                self.assertEqual(sum(len(half[k]) for k in ("trap", "plain", "city")), 120, (lang, name))

    def test_halves_are_disjoint(self):
        for lang in b.LANGS:
            for what in ("names", "surnames", "streets", "cities", "sentences"):
                one, two = (pool(b.MATERIAL[lang][name], what) for name in b.HALVES)
                self.assertFalse(set(one) & set(two), (lang, what))
                self.assertEqual(len(set(one)), len(one), (lang, what, [v for v in one if one.count(v) > 1]))
                self.assertEqual(len(set(two)), len(two), (lang, what, [v for v in two if two.count(v) > 1]))

    def test_spans(self):
        for (lang, name), (rows, _) in BUILT.items():
            for row in rows:
                end = 0
                for e in row["entities"]:
                    value = row["text"][e["start"]:e["end"]]
                    self.assertTrue(value and value == value.strip() and e["start"] >= end, row)
                    end = e["end"]
                    self.assertIn(e["label"], ("person", "address"))
                    allowed = {"given", "family"} if e["label"] == "person" else {"street", "number", "postcode", "city"}
                    for p in e["parts"]:
                        self.assertIn(p["part"], allowed)
                        self.assertTrue(e["start"] <= p["start"] < p["end"] <= e["end"], row)
                        part = row["text"][p["start"]:p["end"]]
                        self.assertEqual(part, part.strip(), row)
                self.assertNotRegex(row["text"], r"\{[A-Za-z]\}")

    def test_every_template_used(self):
        for (lang, name), (_, used) in BUILT.items():
            half = b.MATERIAL[lang][name]
            for key in ("person", "address", "trap", "plain", "city"):
                self.assertFalse(set(half[key]) - used, (lang, name, key))

    def test_counts(self):
        for (lang, name), (rows, _) in BUILT.items():
            with_entity = [row for row in rows if row["entities"]]
            self.assertEqual(len(with_entity), b.PERSONS + b.ADDRESSES)
            self.assertEqual(len(rows) - len(with_entity), 240, (lang, name))
            self.assertEqual(len({row["text"] for row in rows}), len(rows))
            self.assertEqual(len({row["id"] for row in rows}), len(rows))
            share = sum(row["style"] == "lower" for row in with_entity) / len(with_entity)
            self.assertTrue(.33 < share < .49, share)

    def test_same_output_twice(self):
        with tempfile.TemporaryDirectory() as one, tempfile.TemporaryDirectory() as two:
            for folder in (one, two):
                subprocess.run([sys.executable, "-B", str(HERE / "build.py"), folder], check=True, capture_output=True)
            for path in sorted(Path(one).iterdir()):
                self.assertEqual(path.read_bytes(), (Path(two) / path.name).read_bytes(), path.name)


if __name__ == "__main__":
    unittest.main()
