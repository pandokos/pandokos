"""T-1902: the tokens of the model are merged into spans, and its 22 labels give the three kinds."""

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


if __name__ == "__main__":
    unittest.main()
