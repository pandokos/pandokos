"""T-2715: the request."""
import json
import unittest

from _fakes import limits, recognizer, request, server

GOOD = {"texts": ["Mario Rossi 12"], "kinds": ["person"]}


def refused(body):
    """(code, value) of the refusal of a body; a dict is written as JSON."""
    try:
        server.decode(body if isinstance(body, bytes) else json.dumps(body).encode())
    except server.Refused as r:
        return r.code, r.value
    return None


class Invalid(unittest.TestCase):
    def test_a_body_that_is_not_a_request(self):
        for body in (b"", b"[]", b"1", b"null", b"{", b"\xff", b'{"texts": [], "texts": [], "kinds": []}',
                     b'{"texts": [], "kinds": [], "timeout_ms": NaN}', b'{"texts": ["\\ud800"], "kinds": []}',
                     b'{"texts": ["a"], "kinds": [], "candidates": [[{"start": 0, "start": 0, "end": 1, "mark": "known"}]]}',
                     json.dumps({"texts": []}).encode(), json.dumps({"kinds": []}).encode()):
            with self.subTest(body=body):
                self.assertEqual(refused(body), ("invalid_request", None))

    def test_a_member_that_is_not_the_one_of_the_contract(self):
        for change in ({"kinds": None}, {"kinds": "person"}, {"kinds": ["person", "person"]}, {"kinds": [1]},
                       {"kinds": ["Mario Rossi"]}, {"kinds": ["a" * 41]}, {"language": "italiano"}, {"language": None},
                       {"country": "it"}, {"country": "Mario Rossi"}, {"country": None}, {"timeout_ms": 0}, {"timeout_ms": 1.5},
                       {"timeout_ms": None}, {"timeout_ms": True}, {"timeout_ms": 120001}, {"other": 1}, {"texts": "ok"},
                       {"texts": [1]}, {"texts": None}, {"candidates": None}, {"candidates": []}, {"candidates": [[], []]},
                       {"candidates": [{"start": 0}]}):
            with self.subTest(change=change):
                self.assertEqual(refused({**GOOD, **change}), ("invalid_request", None))

    def test_a_candidate_that_points_at_nothing(self):
        for c in ((0, 6, "maybe"), (0, 0, "known"), (3, 2, "known"), (-1, 3, "known"), (0, 99, "known"), (True, 3, "known"),
                  (5, 6, "known"), (12, 14, "known"), (0.0, 3, "known")):
            with self.subTest(candidate=c):
                body = {**GOOD, "candidates": [[dict(zip(("start", "end", "mark"), c))]]}
                self.assertEqual(refused(body), ("invalid_request", None))
        more = {"start": 0, "end": 5, "mark": "known", "value": "x"}
        self.assertEqual(refused({**GOOD, "candidates": [[more]]}), ("invalid_request", None))

    def test_candidates_are_in_order_and_do_not_overlap(self):
        a, b = {"start": 0, "end": 5, "mark": "known"}, {"start": 6, "end": 11, "mark": "known"}
        self.assertIsNone(refused({**GOOD, "candidates": [[a, b]]}))
        for wrong in ([b, a], [a, a], [a, {**b, "start": 4}]):
            with self.subTest(candidates=wrong):
                self.assertEqual(refused({**GOOD, "candidates": [wrong]}), ("invalid_request", None))

    def test_over_each_limit(self):
        n = limits.MAX_CANDIDATES + 1
        many = [{"start": i, "end": i + 1, "mark": "known"} for i in range(0, 2 * n, 2)]
        quarter = limits.MAX_TOTAL_CHARS // 4 + 1  # four of them are over the total, and none over one text
        for body in ({"texts": ["a" * (limits.MAX_TEXT_CHARS + 1)]}, {"texts": [""] * (limits.MAX_TEXTS + 1)},
                     {"texts": ["a" * quarter] * 4}, {"texts": ["a " * n], "candidates": [many]}):
            with self.subTest(members=sorted(body), texts=len(body["texts"])):
                self.assertEqual(refused({"kinds": [], **body}), ("too_large", None))


class Unknown(unittest.TestCase):
    def unknown(self, r, **more):
        try:
            r.check(request(["ok"], **more))
        except Exception as error:  # noqa: BLE001
            return error.code, error.value
        return None

    def test_the_first_in_the_order_language_country_kinds(self):
        with recognizer() as r:
            self.assertEqual(self.unknown(r, kinds=["horoscope"], language="pt", country="PT"), ("unknown_language", "pt"))
            self.assertEqual(self.unknown(r, kinds=["horoscope"], country="PT"), ("unknown_country", "PT"))
            self.assertEqual(self.unknown(r, kinds=["person", "horoscope"]), ("unknown_kind", "horoscope"))
            self.assertEqual(self.unknown(r, kinds=["person", "vat"]), ("country_required", "vat"))
            self.assertIsNone(self.unknown(r, kinds=["id_code"]))

    def test_a_kind_that_the_country_does_not_have_finds_nothing(self):
        with recognizer() as r:
            text = "P.IVA e VAT GB 123 4567 89"
            self.assertEqual(r.analyze(request([text], ["vat"], country="US")), [{"findings": []}])

    def test_a_value_that_is_not_a_name_is_not_repeated(self):
        for member, value in (("kinds", ["Mario Rossi"]), ("language", "Mario"), ("country", "Rossi")):
            with self.subTest(member=member):
                self.assertEqual(refused({**GOOD, member: value}), ("invalid_request", None))
