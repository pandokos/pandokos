"""T-2725: a failure says its class and nothing of what it was reading."""
import sys
import unittest
from unittest import mock

from _fakes import PLANTED, FakeModel, serving


class Failures(unittest.TestCase):
    def internal(self, broken):
        with serving() as (service, ask, log):
            broken(service.recognizer)
            status, answer = ask({"texts": ["Sono " + PLANTED + ", scrivi a x@example.com"], "kinds": ["person", "email"]})
        self.assertEqual((status, answer), (500, {"error": {"code": "internal", "message": "the recognizer failed"}}))
        self.assertIn('"error": "RuntimeError"', log.text)
        for word in PLANTED.split():
            self.assertNotIn(word, log.text)

    def test_a_model_with_another_digest_does_not_start(self):
        with serving() as (service, _, log), mock.patch.object(FakeModel, "digest", "sha256:" + "0" * 64), \
                mock.patch.object(sys, "stdout", log), self.assertRaisesRegex(ValueError, "model.lock"):
            service.load()

    def test_the_model(self):
        def broken(recognizer):
            recognizer.model.fails = True

        self.addCleanup(setattr, FakeModel, "fails", False)
        self.internal(broken)

    def test_a_rule(self):
        def fail(*_):
            raise RuntimeError(PLANTED)

        def broken(recognizer):
            recognizer.engine.find = fail

        self.internal(broken)
