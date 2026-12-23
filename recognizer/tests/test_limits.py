"""T-1902: the limits of the contract and each variable of the environment."""

import unittest

import support  # noqa: F401


class Limits(unittest.TestCase):
    def setUp(self):
        import limits

        self.limits = limits

    def test_the_limits_of_the_contract(self):
        m = self.limits
        self.assertEqual((m.MAX_BODY_BYTES, m.MAX_TEXTS, m.MAX_TEXT_CHARS, m.MAX_TOTAL_CHARS, m.FLOOR),
                         (1048576, 256, 20000, 60000, 0.05))

    def test_the_bounds_of_a_run_and_of_reading(self):
        m = self.limits
        self.assertEqual((m.PART_TOKENS, m.CONNECTIONS, m.HEAD_SECONDS, m.HEAD_BYTES, m.READING, m.READ_SECONDS), (512, 256, 3, 32768, 32, 10))

    def test_defaults(self):
        s = self.limits.parse({})
        self.assertEqual((s.address, s.health_address, s.queue), ("0.0.0.0:8090", "0.0.0.0:8091", 16))
        self.assertGreaterEqual(s.threads, 1)
        self.assertGreater(s.part_chars, s.part_overlap)
        self.assertEqual((s.tls_cert_file, s.tls_key_file, s.tls_client_authority_file), (None, None, None))

    def test_each_variable(self):
        s = self.limits.parse({
            "RECOGNIZER_ADDRESS": "127.0.0.1:9000", "RECOGNIZER_HEALTH_ADDRESS": "127.0.0.1:9001",
            "RECOGNIZER_THREADS": "3", "RECOGNIZER_QUEUE": "256", "RECOGNIZER_PART_CHARS": "800",
            "RECOGNIZER_PART_OVERLAP": "100", "RECOGNIZER_TLS_CERT_FILE": "/t/c", "RECOGNIZER_TLS_KEY_FILE": "/t/k",
            "RECOGNIZER_TLS_CLIENT_CA_FILE": "/t/a",
        })
        self.assertEqual((s.address, s.health_address, s.threads, s.queue, s.part_chars, s.part_overlap),
                         ("127.0.0.1:9000", "127.0.0.1:9001", 3, 256, 800, 100))
        self.assertEqual((s.tls_cert_file, s.tls_key_file, s.tls_client_authority_file), ("/t/c", "/t/k", "/t/a"))

    def refused(self, env, variable):
        with self.assertRaises(ValueError) as raised:
            self.limits.parse(env)
        message = str(raised.exception)
        self.assertIn(variable, message)
        for value in env.values():
            if len(value) > 3:
                self.assertNotIn(value, message)

    def test_invalid_values(self):
        for variable, values in {
            "RECOGNIZER_ADDRESS": ("nowhere", "host:", "host:70000", "host:port"),
            "RECOGNIZER_HEALTH_ADDRESS": ("nowhere", "host:99999"),
            "RECOGNIZER_THREADS": ("0000", "-200", "many", "2.5000"),
            "RECOGNIZER_QUEUE": ("0000", "2570", "many"),
            "RECOGNIZER_PART_CHARS": ("0000", "-400", "many"),
            "RECOGNIZER_PART_OVERLAP": ("-800", "many", "100000"),
        }.items():
            for value in values:
                with self.subTest(variable=variable, value=value):
                    self.refused({variable: value}, variable)

    def test_the_tls_files_go_together(self):
        names = ("RECOGNIZER_TLS_CERT_FILE", "RECOGNIZER_TLS_KEY_FILE", "RECOGNIZER_TLS_CLIENT_CA_FILE")
        for missing in names:
            with self.subTest(missing=missing):
                self.refused({n: "/tls/file" for n in names if n != missing}, missing)


if __name__ == "__main__":
    unittest.main()
