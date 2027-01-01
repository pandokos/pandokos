"""A value of a rule starts and ends where a run of letters and digits does. Every name is invented."""
import unittest

from _fakes import recognizer, request, words_of
import resolve
from modules import Rule


class Borders(unittest.TestCase):
    def one(self, text, kind, country=None):
        """What the rules alone find of a kind."""
        with recognizer() as r:
            found = r.analyze(request([text], [kind], country=country))[0]["findings"]
        return [text[f["start"]:f["end"]] for f in found]

    def test_a_dotted_word_is_no_address_of_the_web(self):
        for text in ("giulia.romano", "Anna.Bianchi", "paolo.esposito", "api.internalsecretkey", "giulia.comò", "example.com2"):
            for written in (text, f"https://{text}", f"https://{text}/a", f"Scrivi a {text}, grazie."):
                with self.subTest(text=written):
                    self.assertEqual(self.one(written, "url"), [])

    def test_an_address_of_the_web_is_found_whole(self):
        for url in ("example.com", "example.community", "EXAMPLE.COM", "mail.example.co.uk", "http://example.community/a",
                    "https://example.com/caffè", "www.müller.de", "https://müller.de/a"):
            for before, after in (("", ""), ("Vedi ", "."), ("(", ")"), ("Vedi ", ", poi")):
                with self.subTest(text=before + url + after):
                    after = after if after == ")" or "/" not in url[8:] else " "
                    self.assertEqual(self.one(before + url + after, "url"), [url])

    def test_a_long_address_of_mail_is_found_whole(self):
        for address in ("a" * 80 + "@example.com", "reply-" + "0a1b" * 20 + "-giulia.romano+example.it@example.com"):
            self.assertEqual(self.one(f"Da {address}, ieri", "email"), [address])

    def test_a_writing_with_no_spaces_goes_up_to_a_value(self):
        self.assertEqual(self.one("请看example.com谢谢", "url"), ["请看example.com"])
        self.assertEqual(self.one("我的电话+39 342 000 1234谢谢", "phone"), ["+39 342 000 1234"])
        self.assertEqual(self.one("тел3420001234", "phone", "IT"), ["3420001234"])

    def test_an_escape_before_a_value_is_no_part_of_it(self):
        iban = "IT60X0542811101000000123456"  # the example of the register of IBAN
        self.assertEqual(self.one(f"q=%20{iban}%20", "bank_account"), [iban])

    def test_a_finding_of_any_rule_cut_inside_a_word_is_left_to_the_model(self):
        text, words = "uno giuliano tre", words_of("uno giuliano tre")
        rule, person = Rule("any", "address"), [(1, 2, "person", .9)]
        for start, end in ((4, 10), (6, 12), (0, 10), (6, 16)):
            with self.subTest(piece=text[start:end]):
                self.assertEqual(resolve.settle(text, words, [(start, end, rule)], [], {"address"}, None), [])
                got = resolve.settle(text, words, [(start, end, rule)], person, {"address", "person"}, None)
                self.assertEqual([(f.first, f.end, f.kind) for f in got], [(1, 2, "person")])
        self.assertEqual(len(resolve.settle(text, words, [(4, 12, rule)], [], {"address"}, None)), 1)
