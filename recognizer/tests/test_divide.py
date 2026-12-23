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


if __name__ == "__main__":
    unittest.main()
