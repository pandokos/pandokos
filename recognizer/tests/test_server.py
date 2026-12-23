"""T-1902: the server's reading of requests: an old protocol, peers that are slow and too many of them."""

import json
import socket
import threading
import time
import unittest
from unittest import mock

import support  # noqa: F401


class FakeEngine:
    digest = "sha256:" + "0" * 64
    part_tokens = 512

    def __init__(self):
        self.entered, self.go = threading.Event(), threading.Event()
        self.go.set()

    def analyse(self, text, deadline=None, waited=None):
        self.entered.set()
        self.go.wait(10)
        return []


class Listener(unittest.TestCase):
    def setUp(self):
        import limits
        import server

        self.limits, self.server = limits, server
        self.lines = []
        patcher = mock.patch.object(server, "log", lambda message, level="info", **fields: self.lines.append((level, message)))
        patcher.start()
        self.addCleanup(patcher.stop)

    def start(self, listener="api", **patched):
        for name, value in patched.items():
            patcher = mock.patch.object(self.limits, name, value)
            patcher.start()
            self.addCleanup(patcher.stop)
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        service = self.server.Service(self.limits.parse({}), {"name": "fake", "digest": FakeEngine.digest})
        service.engine = self.engine = FakeEngine()
        listener = self.server.Server(f"127.0.0.1:{port}", listener, service)
        threading.Thread(target=listener.serve_forever, daemon=True).start()
        self.addCleanup(listener.server_close)
        self.addCleanup(listener.shutdown)
        return ("127.0.0.1", port)

    def connect(self, address):
        s = socket.create_connection(address, timeout=10)
        self.addCleanup(s.close)
        return s

    def answer(self, s):
        out = b""
        while True:
            try:
                read = s.recv(65536)
            except ConnectionError:
                return out
            if not read:
                return out
            out += read

    def request(self, address, data):
        s = self.connect(address)
        s.sendall(data)
        return self.answer(s)

    def errors(self):
        return [line for line in self.lines if line[0] != "info"]

    def test_a_request_without_a_version(self):
        address = self.start()
        for line in (b"GET /v1/info\r\n\r\n", b"GET /canary\r\n\r\n"):
            with self.subTest(line=line):
                body = self.request(address, line)
                self.assertEqual(json.loads(body)["error"]["code"], "invalid_request")
        time.sleep(0.1)
        self.assertEqual(self.errors(), [])

    def trickle(self, s, data, pause=0.2):
        """Sends data a byte at a time until the server closes; the seconds it took, or None."""
        began = time.monotonic()
        s.settimeout(pause)
        for byte in data:
            try:
                s.sendall(bytes([byte]))
                if not s.recv(65536):
                    return time.monotonic() - began
            except TimeoutError:
                continue
            except OSError:
                return time.monotonic() - began
        return None

    def test_one_deadline_for_the_whole_reading(self):
        address = self.start(READ_SECONDS=1)
        head = b"POST /v1/analyze HTTP/1.1\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n"
        for name, first, rest in (
            ("request line", b"", b"GET /v1/info HTTP/1.1\r\n\r\n"),
            ("headers", b"GET /v1/info HTTP/1.1\r\n", b"X-Slow: " + b"a" * 100),
            ("body", head, b"a" * 100),
        ):
            with self.subTest(name):
                s = self.connect(address)
                s.sendall(first)
                took = self.trickle(s, rest)
                self.assertIsNotNone(took, "the connection stays open")
                self.assertLess(took, 3)
        with self.subTest("the drain of a refused body"):
            s = self.connect(address)
            s.sendall(b"POST /v1/analyze HTTP/1.1\r\nContent-Type: application/json\r\nContent-Length: 2000000\r\n\r\n")
            began = time.monotonic()
            self.assertIn(b"413", s.recv(65536))
            s.settimeout(0.2)
            while time.monotonic() - began < 6:
                try:
                    s.sendall(b"a")
                    time.sleep(0.2)
                except OSError:
                    break
            self.assertLess(time.monotonic() - began, 3)
        self.assertEqual(self.errors(), [])

    def test_the_headers_are_bounded_in_bytes(self):
        address = self.start()
        line = b"X-Canary: " + b"a" * 8000 + b"\r\n"
        for name, data in (("many lines", b"GET /v1/info HTTP/1.1\r\n" + line * 99), ("a long request line", b"GET /" + b"a" * 60000)):
            with self.subTest(name):
                body = self.request(address, data)
                self.assertIn(b" 400 ", body)
                self.assertIn(b'"invalid_request"', body)
                self.assertNotIn(b"aaaa", body)
        with self.subTest("under the limit"):
            self.assertIn(b" 200 ", self.request(address, b"GET /v1/info HTTP/1.1\r\n" + line * 3 + b"\r\n"))
        with self.subTest("a body far larger than the headers may be"):
            body = json.dumps({"texts": ["a" * 20000] * 3}).encode()
            head = b"POST /v1/analyze HTTP/1.1\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n" % len(body)
            self.assertIn(b" 200 ", self.request(address, head + body))
        self.assertEqual(self.errors(), [])

    def test_silent_peers_do_not_shut_a_listener(self):
        for listener, path in (("health", b"/healthz"), ("api", b"/v1/info")):
            with self.subTest(listener):
                address = self.start(listener, HEAD_SECONDS=1)
                held = [self.connect(address) for _ in range(40)]
                time.sleep(0.2)
                self.assertIn(b" 200 ", self.request(address, b"GET " + path + b" HTTP/1.1\r\n\r\n"))
                began = time.monotonic()
                for s in held:
                    self.answer(s)
                self.assertLess(time.monotonic() - began, 3, "a silent peer is held longer than its headers may take")
        self.assertEqual(self.errors(), [])

    def test_the_bodies_being_read_are_bounded(self):
        address = self.start(READING=2, READ_SECONDS=2, HEAD_SECONDS=1)
        head = b"POST /v1/analyze HTTP/1.1\r\nContent-Type: application/json\r\nContent-Length: 15\r\n\r\n"
        held = [self.connect(address) for _ in range(2)]
        for s in held:
            s.sendall(head + b"{")
        time.sleep(0.2)
        refused = self.request(address, head + b'{"texts":["a"]}')
        self.assertIn(b" 503 ", refused)
        self.assertIn(b'"overloaded"', refused)
        self.assertIn(b"Retry-After: 1", refused)
        self.assertIn(b" 200 ", self.request(address, b"GET /v1/info HTTP/1.1\r\n\r\n"))
        for s in held:
            self.answer(s)
        self.assertIn(b" 200 ", self.request(address, head + b'{"texts":["a"]}'))

    def test_the_connections_being_read_are_bounded(self):
        address = self.start(CONNECTIONS=2, HEAD_SECONDS=2)
        held = [self.connect(address) for _ in range(2)]
        for s in held:
            s.sendall(b"GET /v1/in")
        time.sleep(0.2)
        refused = self.request(address, b"GET /v1/info HTTP/1.1\r\nConnection: close\r\n\r\n")
        self.assertIn(b" 503 ", refused)
        self.assertIn(b'"overloaded"', refused)
        self.assertIn(b"Retry-After: 1", refused)
        for s in held:
            self.answer(s)
        self.assertIn(b" 200 ", self.request(address, b"GET /v1/info HTTP/1.1\r\nConnection: close\r\n\r\n"))

    def test_a_request_that_was_read_holds_no_place(self):
        address = self.start(READING=1, CONNECTIONS=1)
        self.engine.go.clear()
        body = b'{"texts":["a"]}'
        s = self.connect(address)
        s.sendall(b"POST /v1/analyze HTTP/1.1\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s" % (len(body), body))
        self.assertTrue(self.engine.entered.wait(5))
        self.assertIn(b" 200 ", self.request(address, b"GET /v1/info HTTP/1.1\r\nConnection: close\r\n\r\n"))
        self.engine.go.set()
        self.assertIn(b" 200 ", self.answer(s))


if __name__ == "__main__":
    unittest.main()
