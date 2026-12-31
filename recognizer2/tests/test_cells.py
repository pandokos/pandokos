"""T-2723: a run of address words does not go across the cells of a table."""
import unittest

from _fakes import read_by_model, row


def addresses(text):
    """The texts of the addresses read in text when the model is sure of every word."""
    reading = read_by_model(text, lambda word: row(address=0.9, near_an_address=0.9))
    return [text[reading.words[a][0]:reading.words[b - 1][1]] for a, b, kind, _ in reading.spans({"address"}) if kind == "address"]


class Cells(unittest.TestCase):
    def test_a_sign_of_a_cell_ends_an_address(self):
        for sign in ("\t", "|", ";", " | ", "; "):
            with self.subTest(sign=sign):
                self.assertEqual(addresses("via Roma 5" + sign + "Milano"), ["via Roma 5", "Milano"])

    def test_a_line_end_and_a_comma_do_not(self):
        for sign in ("\n", "\r\n", ", ", " - "):
            with self.subTest(sign=sign):
                self.assertEqual(addresses("via Roma 5" + sign + "Milano"), ["via Roma 5" + sign + "Milano"])
