"""T-1902: the tokens of the model are merged into spans, and its 22 labels give the three kinds."""

import time
import unittest

import support  # noqa: F401

PERSON = ("FULLNAME",)
ADDRESS = ("BUILDINGNUM", "CITY", "PROVINCE", "STREET", "ZIPCODE")
NEVER = ("AGE", "DATE", "TIME")
OTHER = ("AMOUNT", "CATASTO", "CF", "CREDITCARDNUMBER", "DOCID", "EMAIL", "GENDER", "IBAN", "ID_DOC", "ORG", "PIVA",
         "TARGA", "TELEPHONENUM")


class Labels(unittest.TestCase):
    def test_the_labels(self):
        import engine

        self.assertEqual(len(PERSON + ADDRESS + NEVER + OTHER), 22)
        for labels, kind in ((PERSON, "person"), (ADDRESS, "address"), (NEVER, None), (OTHER, "other")):
            for label in labels:
                with self.subTest(label=label):
                    self.assertEqual(engine.kind(label), kind)


class Merging(unittest.TestCase):
    """A token is (start, end, label, score), in characters of the text."""

    def spans(self, text, tokens, floor=0.05):
        import engine

        return [tuple(s) for s in engine.spans(text, tokens, floor)]

    def test_adjacent_tokens_of_one_label(self):
        text = "Sono Maria  Bianchi."
        tokens = [(4, 10, "FULLNAME", 0.9), (10, 19, "FULLNAME", 0.99)]
        # The leading white space of a token is not part of the span; the score is the highest.
        self.assertEqual(self.spans(text, tokens), [(5, 19, "person", 0.99)])

    def test_labels_that_differ(self):
        text = "via Roma 5"
        tokens = [(0, 8, "STREET", 0.9), (8, 10, "BUILDINGNUM", 0.8)]
        self.assertEqual(self.spans(text, tokens), [(0, 8, "address", 0.9), (9, 10, "address", 0.8)])

    def test_text_between_them(self):
        text = "Maria e Anna"
        tokens = [(0, 5, "FULLNAME", 0.9), (8, 12, "FULLNAME", 0.9)]
        self.assertEqual(self.spans(text, tokens), [(0, 5, "person", 0.9), (8, 12, "person", 0.9)])

    def test_two_sides_of_one_half(self):
        text = "Maria Bianchi"
        tokens = [(0, 5, "FULLNAME", 0.9), (5, 13, "FULLNAME", 0.3)]
        self.assertEqual(self.spans(text, tokens), [(0, 5, "person", 0.9), (6, 13, "person", 0.3)])

    def test_the_floor(self):
        text = "Maria Anna"
        tokens = [(0, 5, "FULLNAME", 0.049), (5, 10, "FULLNAME", 0.05)]
        self.assertEqual(self.spans(text, tokens), [(6, 10, "person", 0.05)])

    def test_dates_times_and_ages_are_never_returned(self):
        text = "3 marzo alle 10, 40 anni"
        tokens = [(0, 7, "DATE", 0.99), (13, 15, "TIME", 0.99), (17, 24, "AGE", 0.99)]
        self.assertEqual(self.spans(text, tokens), [])


class DenseParts(unittest.TestCase):
    """The deadline is read between the smaller parts of a dense one too."""

    def model(self, runs, deadline_after=None):
        import types

        import engine
        import numpy

        model = object.__new__(engine.Engine)
        model.part_chars, model.part_overlap, model.part_tokens, model.floor = 400, 80, 64, 0.05
        model._labels, model._outside, model._inputs = ["O", "B-FULLNAME"], 0, ["input_ids"]
        model._turns = engine._Turns()

        def encode(text):
            return types.SimpleNamespace(ids=[0] * (len(text) + 2), offsets=[(0, 0)] + [(i, i + 1) for i in range(len(text))] + [(0, 0)])

        def run(_, feed):
            tokens = feed["input_ids"].shape[1]
            runs.append(tokens)
            if deadline_after is not None and len(runs) == deadline_after:
                time.sleep(0.2)
            return [numpy.zeros((1, tokens, 2))]

        model._tokenizer = types.SimpleNamespace(encode=encode)
        model._session = types.SimpleNamespace(run=run)
        return engine, model

    def test_no_run_is_over_the_bound(self):
        runs = []
        _, model = self.model(runs)
        model.analyse("漢" * 1000)
        self.assertGreater(len(runs), 10)
        self.assertLessEqual(max(runs), 64)

    def test_the_deadline(self):
        runs = []
        engine, model = self.model(runs, deadline_after=2)
        with self.assertRaises(engine.Timeout):
            model.analyse("漢" * 300, time.monotonic() + 0.1)
        self.assertEqual(len(runs), 2)


if __name__ == "__main__":
    unittest.main()
