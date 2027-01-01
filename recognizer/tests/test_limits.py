"""T-2714: the limits and the settings."""
import unittest

from _fakes import limits


class Settings(unittest.TestCase):
    def test_defaults(self):
        s = limits.parse({})
        self.assertEqual((s.address, s.health_address, s.queue, s.model_dir), ("0.0.0.0:8090", "0.0.0.0:8091", 16, "/model"))
        self.assertEqual((s.tls_cert_file, s.tls_key_file, s.tls_client_authority_file), (None, None, None))
        self.assertGreaterEqual(s.threads, 1)

    def test_every_variable(self):
        s = limits.parse({"RECOGNIZER_ADDRESS": "[::1]:9000", "RECOGNIZER_HEALTH_ADDRESS": ":9001", "RECOGNIZER_THREADS": "3",
                          "RECOGNIZER_QUEUE": "5", "RECOGNIZER_MODEL_DIR": "/m", "RECOGNIZER_TLS_CERT_FILE": "/c",
                          "RECOGNIZER_TLS_KEY_FILE": "/k", "RECOGNIZER_TLS_CLIENT_CA_FILE": "/a"})
        self.assertEqual((s.address, s.health_address, s.threads, s.queue, s.model_dir, s.tls_cert_file, s.tls_key_file,
                          s.tls_client_authority_file), ("[::1]:9000", ":9001", 3, 5, "/m", "/c", "/k", "/a"))

    def refused(self, variable, value, **others):
        with self.assertRaises(ValueError) as caught:
            limits.parse({variable: value, **others})
        self.assertIn("RECOGNIZER_", str(caught.exception))
        self.assertNotIn(value, str(caught.exception))
        return str(caught.exception)

    def test_an_error_names_the_variable_and_never_the_value(self):
        for variable, value in (("RECOGNIZER_ADDRESS", "nowhere-at-all"), ("RECOGNIZER_HEALTH_ADDRESS", "host:99999"),
                                ("RECOGNIZER_THREADS", "2000"), ("RECOGNIZER_THREADS", "many"), ("RECOGNIZER_QUEUE", "257")):
            with self.subTest(variable=variable, value=value):
                self.assertIn(variable, self.refused(variable, value))
        self.refused("RECOGNIZER_TLS_CERT_FILE", "/secret-place")

    def test_the_variables_of_the_trial_are_refused(self):
        for variable in ("RECOGNIZER_ENGINE", "RECOGNIZER_LISTS_DIR"):
            with self.subTest(variable=variable):
                self.assertIn(variable, self.refused(variable, "something-planted"))

    def test_the_limits_of_a_request(self):
        self.assertEqual((limits.MAX_BODY_BYTES, limits.MAX_TEXTS, limits.MAX_CANDIDATES), (1048576, 256, 4096))
        self.assertEqual((limits.DEFAULT_TIMEOUT_MS, limits.MAX_TIMEOUT_MS), (30000, 120000))
        # One text may be the whole request, and a request at the limit can be answered.
        self.assertEqual(limits.MAX_TEXT_CHARS, limits.MAX_TOTAL_CHARS)
        self.assertEqual(limits.MAX_TOTAL_CHARS % 1000, 0)
