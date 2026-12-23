"""T-1902: a text is divided into parts that cover it, cut on white space and overlap as set."""

import unittest

import support  # noqa: F401


def words(n):
    return " ".join("parola%03d" % i for i in range(n))


class Parts(unittest.TestCase):
    def setUp(self):
        import divide

        self.parts = divide.parts

    def check(self, text, size, overlap):
        parts = self.parts(text, size, overlap)
        self.assertEqual(parts[0][0], 0)
        self.assertEqual(parts[-1][1], len(text))
        for start, end in parts:
            self.assertLess(start, end)
            self.assertLessEqual(end - start, size)
        for (start, end), (following, far) in zip(parts, parts[1:]):
            # No character is left out, the next part goes further, and the two share the overlap.
            self.assertEqual(end - following, overlap)
            self.assertGreater(following, start)
            self.assertGreater(far, end)
        return parts

    def test_covers_the_text(self):
        for size, overlap in ((400, 80), (800, 100), (1500, 100), (50, 10)):
            for text in (words(500), "x" * 3001, "a\r\n" * 900, "😀 Anna\t" * 300):
                with self.subTest(size=size, overlap=overlap, text=text[:8]):
                    self.check(text, size, overlap)

    def test_short_text_is_one_part(self):
        for text in ("a", "Sono Maria Bianchi", "x" * 400, words(40)):
            self.assertEqual(list(self.parts(text, 400, 80)), [(0, len(text))])

    def test_cut_on_white_space(self):
        text = words(500)
        for _, end in self.parts(text, 400, 80)[:-1]:
            self.assertTrue(text[end - 1].isspace() or text[end].isspace(), (end, text[end - 12 : end + 12]))

    def test_white_space_only_in_the_first_half_is_not_used(self):
        text = "a " + "x" * 1000
        self.assertEqual(self.parts(text, 400, 80)[0], (0, 400))


class Encoded:
    def __init__(self, ids):
        self.ids = ids


def encoder(cost):
    """A tokenizer that makes cost(character) tokens of each character, and two special ones around them."""
    return lambda text: Encoded([0] * (sum(map(cost, text)) + 2))


class Fit(unittest.TestCase):
    """A part with more tokens than the bound is divided again."""

    def fit(self, text, overlap, limit, cost, first=0, last=None):
        import divide

        last = len(text) if last is None else last
        return [(s, e, len(encoded.ids)) for s, e, encoded in divide.fit(text, first, last, overlap, limit, encoder(cost))]

    def check(self, text, overlap, limit, cost, first=0, last=None):
        parts = self.fit(text, overlap, limit, cost, first, last)
        last = len(text) if last is None else last
        self.assertEqual(parts, self.fit(text, overlap, limit, cost, first, last))  # the same each time
        self.assertEqual(parts[0][0], first)
        self.assertEqual(parts[-1][1], last)
        for start, end, tokens in parts:
            self.assertLess(start, end)
            self.assertEqual(tokens, sum(map(cost, text[start:end])) + 2)
            if end - start > 1:
                self.assertLessEqual(tokens, limit)
        for (start, end, _), (following, far, _) in zip(parts, parts[1:]):
            self.assertLessEqual(following, end)  # every character is read
            self.assertGreater(following, start)
            self.assertGreater(far, end)
        return parts

    def test_a_part_within_the_bound_is_itself(self):
        self.assertEqual(self.fit("Sono Maria Bianchi", 80, 512, lambda c: 1), [(0, 18, 20)])

    def test_a_dense_part_is_divided(self):
        for text in ("漢" * 1500, "😀 " * 700, "word " * 300, " " * 900):
            for overlap, limit in ((80, 512), (100, 64), (0, 16)):
                with self.subTest(text=text[:5], overlap=overlap, limit=limit):
                    parts = self.check(text, overlap, limit, lambda c: 4)
                    self.assertGreater(len(parts), 1)

    def test_uneven_density(self):
        text = "abc " * 100 + "漢" * 400 + " abc" * 100
        self.check(text, 80, 128, lambda c: 3 if c == "漢" else 1)
        self.check(text, 80, 128, lambda c: 3 if c == "漢" else 1, first=50, last=900)

    def test_a_character_over_the_bound_alone_still_ends(self):
        parts = self.check("abcdefgh ij", 80, 4, lambda c: 9)
        self.assertTrue(all(end - start <= 2 for start, end, _ in parts), parts)

    def test_dense_parts_share_a_fifth_at_most(self):
        # The overlap is in characters: a whole one in a short part would be read twice over.
        parts = self.check("漢" * 3000, 80, 512, lambda c: 3)
        for start, end, _ in parts[:-1]:
            following = next(s for s, _, _ in parts if s > start)
            self.assertLessEqual(end - following, (end - start) // 5)
            self.assertGreater(end - following, 0)

    def test_parts_share_the_overlap_when_they_are_long_enough(self):
        parts = self.check("x" * 2000, 80, 512, lambda c: 1)
        for (_, end, _), (following, _, _) in zip(parts, parts[1:]):
            self.assertEqual(end - following, 80)


if __name__ == "__main__":
    unittest.main()
