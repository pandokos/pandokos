"""T-2722: a verdict for each candidate."""
import unittest

from _fakes import FakeModel, reading, recognizer, request, row, words_of
import resolve


class Lists:
    def __init__(self, *held):
        self.held = held

    def holds(self, word):
        return word.lower() in self.held


def judge(text, piece, mark, person, found=(), held=()):
    """(verdict, [(first word, end, kind)]) of the candidate piece; person is how likely each word of the text is one."""
    words = words_of(text)
    read = reading(words, *(row(person=person.get(text[a:b], 0.0)) for a, b in words))
    at = text.index(piece)
    candidate = {"start": at, "end": at + len(piece), "mark": mark, "word": piece}
    verdicts, left = resolve.judge([candidate], words, read, [resolve.Found(*f) for f in found], Lists(*held))
    return verdicts[0], [(f.first, f.end, f.kind) for f in left]


class Verdicts(unittest.TestCase):
    def test_each_cell_of_the_table(self):
        for mark, sure, held, expected in (
                ("known", 1.77828e-05, (), "name"), ("known", 1.7e-05, (), "not_a_name"), ("known", 0.99, ("rosa",), "name"),
                ("similar", 0.8, (), "misspelled"), ("similar", 0.8, ("rosa",), "name"), ("similar", 0.799, (), "name"),
                ("similar", 0.01, (), "name"), ("similar", 0.009, (), "not_a_name"), ("similar", 0.005, ("rosa",), "not_a_name")):
            with self.subTest(mark=mark, sure=sure, held=held):
                self.assertEqual(judge("viene Rosa oggi", "Rosa", mark, {"Rosa": sure}, held=held)[0], expected)

    def test_a_candidate_of_several_words(self):
        self.assertEqual(judge("viene De Luca oggi", "De Luca", "known", {"Luca": 0.5})[0], "name")

    def test_no_finding_of_another_kind_stays_on_a_name(self):
        verdict, left = judge("viene Rosa oggi", "Rosa", "known", {"Rosa": 0.9}, found=[(1, 2, "place")])
        self.assertEqual((verdict, left), ("name", []))
        verdict, left = judge("viene Rosa Conti", "Rosa", "known", {"Rosa": 0.9}, found=[(0, 1, "place")])
        self.assertEqual((verdict, left), ("name", [(0, 1, "place")]))
        verdict, left = judge("viene Rosa Conti", "Rosa Conti", "known", {"Rosa": 0.9}, found=[(1, 3, "organization")])
        self.assertEqual((verdict, left), ("name", []))
        # A finding that shares words with it loses those alone.
        verdict, left = judge("uno Rosa Conti", "Rosa Conti", "known", {"Rosa": 0.9}, found=[(0, 2, "place")])
        self.assertEqual((verdict, left), ("name", [(0, 1, "place")]))

    def test_one_word_of_a_longer_value_is_not_a_name(self):
        verdict, left = judge("via Rosa 3", "Rosa", "known", {"Rosa": 0.9}, found=[(0, 3, "address")])
        self.assertEqual((verdict, left), ("not_a_name", [(0, 3, "address")]))

    def test_a_person_may_contain_it_and_a_candidate_may_cut_a_part(self):
        verdict, left = judge("viene Anna De Luca", "Luca", "known", {"Luca": 0.9}, found=[(1, 4, "person")])
        self.assertEqual((verdict, left), ("name", [(1, 4, "person")]))

    def test_judged_when_no_person_is_asked(self):
        class Sure(FakeModel):
            def read(self, text, words, deadline=None, waited=None):
                return reading(words, *(row(person=0.99) for _ in words))

        with recognizer() as r:
            r.model = Sure(None, 1)
            out = r.analyze(request(["viene Rosa"], ["phone"], candidates=[[{"start": 6, "end": 10, "mark": "known"}]]))
        self.assertEqual(out, [{"findings": [], "verdicts": ["name"]}])
