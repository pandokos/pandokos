"""The recognizer of personal data: two HTTP listeners, one for the API of the contract and one for health.

No text, no size and no count of a request is ever written: not to the log, not in an error.
"""

import datetime
import http.server
import io
import json
import os
import re
import signal
import socket
import ssl
import sys
import threading
import time

# python3 -I ignores PYTHONPATH and does not add the directory of the script.
_HERE = os.path.dirname(os.path.abspath(__file__))
sys.path[:0] = [_HERE, "/app/site-packages"]

import analysis  # noqa: E402
import limits  # noqa: E402
import model  # noqa: E402
import modules  # noqa: E402

CONTRACT = "2.0"
ENGINE = {"name": "pandokos-recognizer", "version": "1.0.0"}


def _beside(name):
    """The path of what stands in the directory of the code in the image, and beside that directory in the repository."""
    path = os.path.join(_HERE, name)
    return path if os.path.exists(path) else os.path.join(os.path.dirname(_HERE), name)


MODULES_DIR = _beside("modules")
REQUIREMENTS = _beside("requirements.txt")
MODEL_LOCK = _beside("model.lock")

SOCKET_TIMEOUT = 10
STOP_TIMEOUT = 10
# What is read and thrown away of a refused body, so that the caller can read the answer before the close.
DRAIN_BYTES = 4 * limits.MAX_BODY_BYTES

ERRORS = {
    "invalid_request": (400, "the request is not valid"),
    "unknown_kind": (400, "the recognizer does not know a kind"),
    "unknown_language": (400, "the recognizer does not know the language"),
    "unknown_country": (400, "the recognizer does not know the country"),
    "country_required": (400, "a kind needs a country"),
    "similar_unavailable": (400, "similar words cannot be judged without a language that has lists of names"),
    "not_found": (404, "no such path"),
    "method_not_allowed": (405, "the method is not allowed"),
    "too_large": (413, "the request is over a limit, or its length is not declared"),
    "unsupported_media_type": (415, "the content type is not application/json"),
    "not_ready": (503, "the model is not loaded"),
    "overloaded": (503, "too many requests are waiting"),
    "timeout": (504, "the time of the request passed"),
    "internal": (500, "the recognizer failed"),
}
ROUTES = {"api": {"/v2/info": "GET", "/v2/analyze": "POST"}, "health": {"/healthz": "GET", "/readyz": "GET"}}
REQUEST_ID = re.compile(r"[A-Za-z0-9_-]{1,64}")

_log_lock = threading.Lock()


def log(message, level="info", **fields):
    now = datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="milliseconds")
    line = json.dumps({"time": now, "level": level, "msg": message, **fields})
    with _log_lock:
        sys.stdout.write(line + "\n")
        sys.stdout.flush()


class Refused(Exception):
    def __init__(self, code, value=None):
        super().__init__(code)
        self.code, self.value = code, value


def _once(pairs):
    out = dict(pairs)
    if len(out) != len(pairs):
        raise ValueError("a member twice")
    return out


def _constant(_):
    raise ValueError("not a number of JSON")


# What a name of a kind, a language or a country looks like. One that does not is not a name, and is not repeated.
NAMES = {"kinds": re.compile(r"[a-z][a-z_]{0,39}"), **modules.CODES}
MEMBERS = {"texts", "language", "country", "kinds", "candidates", "timeout_ms"}


def _name(value, what):
    return isinstance(value, str) and NAMES[what].fullmatch(value)


def _candidates(given, texts):
    """The words pointed at in each text, once each is known to be in it, to hold a letter and to come after the one before."""
    if not isinstance(given, list) or len(given) != len(texts) or not all(isinstance(x, list) for x in given):
        raise Refused("invalid_request")
    if sum(map(len, given)) > limits.MAX_CANDIDATES:
        raise Refused("too_large")
    for text, words in zip(texts, given):
        past = 0
        for c in words:
            if not isinstance(c, dict) or set(c) != {"start", "end", "mark"} or c["mark"] not in ("known", "similar"):
                raise Refused("invalid_request")
            if type(c["start"]) is not int or type(c["end"]) is not int or not past <= c["start"] < c["end"] <= len(text):
                raise Refused("invalid_request")
            if not any(x.isalpha() for x in text[c["start"]:c["end"]]):
                raise Refused("invalid_request")
            past = c["end"]


def decode(body):
    """The request of a body: every member, those that are not given with what they are then."""
    try:
        request = json.loads(body.decode("utf-8", errors="strict"), object_pairs_hook=_once, parse_constant=_constant)
    except (ValueError, RecursionError):
        raise Refused("invalid_request") from None
    if not isinstance(request, dict) or not {"texts", "kinds"} <= set(request) <= MEMBERS:
        raise Refused("invalid_request")
    texts, kinds, timeout = request["texts"], request["kinds"], request.get("timeout_ms", limits.DEFAULT_TIMEOUT_MS)
    if not isinstance(texts, list) or not all(isinstance(t, str) for t in texts):
        raise Refused("invalid_request")
    if type(timeout) is not int or not 1 <= timeout <= limits.MAX_TIMEOUT_MS:
        raise Refused("invalid_request")
    if not isinstance(kinds, list) or not all(_name(k, "kinds") for k in kinds) or len(set(kinds)) != len(kinds):
        raise Refused("invalid_request")
    if any(x in request and not _name(request[x], x) for x in ("language", "country")):
        raise Refused("invalid_request")
    if len(texts) > limits.MAX_TEXTS or any(len(t) > limits.MAX_TEXT_CHARS for t in texts) or sum(map(len, texts)) > limits.MAX_TOTAL_CHARS:
        raise Refused("too_large")
    # An unpaired surrogate escape decodes to a string that is not Unicode text.
    if any("\ud800" <= c <= "\udfff" for t in texts for c in t):
        raise Refused("invalid_request")
    pointed = "candidates" in request
    if pointed:
        _candidates(request["candidates"], texts)
    return {"texts": texts, "kinds": kinds, "language": request.get("language"), "country": request.get("country"),
            "pointed": pointed, "candidates": request["candidates"] if pointed else [[]] * len(texts), "timeout_ms": timeout}


class Service:
    """What the two listeners share: the settings, the model once it is loaded, and the count of requests."""

    def __init__(self, settings):
        self.settings = settings
        self.recognizer = None
        self.digest = self.model_name = None
        self.idle = threading.Condition()
        self.active = 0

    def load(self):
        s = self.settings
        with open(MODEL_LOCK, encoding="utf-8") as f:
            lock = dict(line.split(None, 1) for line in f if line.strip())
        self.model_name = lock["name"].strip()
        self.digest = analysis.identity(_HERE, MODULES_DIR, s.model_dir, REQUIREMENTS)
        loaded = analysis.Recognizer(s, MODULES_DIR)
        if loaded.model.digest != lock["digest"].strip():
            raise ValueError("the files of the model do not have the digest of model.lock")
        loaded.analyze({"texts": ["Buongiorno, sono Maria Bianchi."], "kinds": ["person"], "language": None, "country": None,
                        "candidates": [[]], "pointed": False})
        self.recognizer = loaded
        log("recognizer started", digest=self.digest, model=self.model_name, model_digest=loaded.model.digest,
            threads=s.threads, queue=s.queue)

    def model(self):
        return {"name": self.model_name, "digest": self.recognizer.model.digest}

    def info(self):
        return {
            "contract": CONTRACT,
            "engine": ENGINE,
            "digest": self.digest,
            "model": self.model(),
            **self.recognizer.info(),
            "limits": {
                "max_body_bytes": limits.MAX_BODY_BYTES,
                "max_texts": limits.MAX_TEXTS,
                "max_text_chars": limits.MAX_TEXT_CHARS,
                "max_total_chars": limits.MAX_TOTAL_CHARS,
                "max_candidates": limits.MAX_CANDIDATES,
            },
        }

    def admit(self):
        """Takes a place: one request is served and at most the queue wait."""
        with self.idle:
            if self.active > self.settings.queue:
                return False
            self.active += 1
            return True

    def leave(self):
        with self.idle:
            self.active -= 1
            self.idle.notify_all()

    def analyze(self, body, arrived, waited):
        request = decode(body)
        deadline = arrived + request["timeout_ms"] / 1000
        if not self.admit():
            raise Refused("overloaded")
        try:
            return {"digest": self.digest, "model": self.model(), "results": self.recognizer.analyze(request, deadline, waited)}
        except analysis.Unknown as unknown:
            raise Refused(unknown.code, unknown.value) from None
        except model.Timeout:
            raise Refused("timeout") from None
        finally:
            self.leave()


def refusal(code, value=None):
    """The status and the body of an error of the contract, with the name that the caller wrote and that it is about, if any."""
    status, message = ERRORS[code]
    return status, {"error": {"code": code, "message": message} | ({"value": value} if value else {})}


class _LongHead(OSError):
    """The request line and the headers are more than HEAD_BYTES."""


class _Reading(io.RawIOBase):
    """The bytes of a connection, which all come before one deadline. A socket's own timeout bounds each read
    alone, and a peer that sends a byte at a time would be read for ever."""

    def __init__(self, connection, deadline):
        super().__init__()
        self.connection, self.deadline = connection, deadline
        self.idle = SOCKET_TIMEOUT  # the longest wait for the next bytes
        self.allowed = limits.HEAD_BYTES  # the bytes that may still come; None once the headers are read

    def readable(self):
        return True

    def readinto(self, buffer):
        left = self.deadline - time.monotonic()
        if left <= 0:
            raise TimeoutError
        if self.allowed == 0:  # not an end of file, which the library would take for the end of the headers
            raise _LongHead
        self.connection.settimeout(min(left, self.idle))
        if self.allowed is None:
            return self.connection.recv_into(buffer)
        read = self.connection.recv_into(buffer, min(len(buffer), self.allowed))
        self.allowed -= read
        return read


class Handler(http.server.BaseHTTPRequestHandler):
    """One request of one connection: it is closed after the answer, so that none waits idle for a second."""

    protocol_version = "HTTP/1.1"
    timeout = SOCKET_TIMEOUT
    # What an answer looks at, when it is given before the request line is read.
    command, requestline, request_version = None, "", "HTTP/1.1"

    def setup(self):
        began = time.monotonic()
        self.whole = began + limits.READ_SECONDS
        # The handshake of TLS is bounded as a whole by the socket's timeout.
        self.timeout = min(limits.HEAD_SECONDS, limits.READ_SECONDS)
        super().setup()
        if isinstance(self.connection, ssl.SSLSocket):
            self.connection.do_handshake()
        self.reading = _Reading(self.connection, began + self.timeout)  # the headers; _serve gives it the rest
        self.rfile = io.BufferedReader(self.reading)

    def handle(self):
        try:
            self.handle_one_request()
        except _LongHead:
            self._read_on()
            self._answer(*refusal("invalid_request"))
            self._drain()

    def _read_on(self):
        """The headers are read: what follows has the rest of the time, and its own limits of size."""
        self.reading.deadline = self.whole
        self.reading.allowed = None

    def __getattr__(self, name):
        # Every method, known or not, is answered by the routes: the library's own answer would quote it.
        if name.startswith("do_"):
            return self._serve
        raise AttributeError(name)

    def version_string(self):
        return ENGINE["name"]

    def log_message(self, format, *args):
        pass  # the library's lines quote the request

    def send_error(self, code, message=None, explain=None):
        # The library calls this for a request line or headers that it cannot read, and quotes them: not here.
        self.close_connection = True
        self._answer(code, {"error": {"code": "invalid_request", "message": ERRORS["invalid_request"][1]}})

    def _answer(self, status, content, headers=()):
        self.close_connection = True
        self.connection.settimeout(SOCKET_TIMEOUT)
        body = json.dumps(content, ensure_ascii=False, separators=(",", ":")).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        for name, value in headers:
            self.send_header(name, value)
        self.send_header("Connection", "close")
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(body)

    def _serve(self):
        arrived = time.monotonic()
        self._read_on()
        waited = [0.0]
        listener = self.server.listener
        headers = []
        code = value = None
        if self.request_version == "HTTP/0.9":  # no version on the request line, and no headers
            self._answer(*refusal("invalid_request"))
            return
        # A body that is not read is thrown away after the answer, so that the caller can read it.
        unread = bool(self.headers.get_all("Transfer-Encoding")) or any(v.strip() != "0" for v in self.headers.get_all("Content-Length", []))
        try:
            method = ROUTES[listener].get(self.path)
            if method is None:
                raise Refused("not_found")
            if self.command != method:
                headers.append(("Allow", method))
                raise Refused("method_not_allowed")
            if listener == "health":
                status, content = self._health()
            elif method == "GET":
                if self.server.service.recognizer is None:
                    raise Refused("not_ready")
                status, content = 200, self.server.service.info()
            else:
                body = self._body()
                unread = False
                self.server.release(self.connection)  # it is read: what bounds it now is the queue
                if self.server.service.recognizer is None:
                    raise Refused("not_ready")
                status, content = 200, self.server.service.analyze(body, arrived, waited)
        except Refused as refused:
            code, value = refused.code, refused.value
        except (ConnectionError, TimeoutError):
            raise
        except Exception as error:  # noqa: BLE001 -- the class only: a message can hold a part of a text
            log("request failed", level="error", error=type(error).__name__)
            code = "internal"
        if code:
            status, content = refusal(code, value)
            if code == "overloaded":
                headers.append(("Retry-After", "1"))
        self._answer(status, content, headers)
        if listener == "api":
            fields = {}
            request_id = self.headers.get("X-Pandokos-Request-Id", "")
            if REQUEST_ID.fullmatch(request_id):
                fields["request_id"] = request_id
            log(
                "request",
                **fields,
                path=self.path if self.path in ROUTES[listener] else "other",
                status=status,
                **({"error": code} if code else {}),
                duration_ms=round((time.monotonic() - arrived) * 1000),
                queue_ms=round(waited[0] * 1000),
            )
        if unread:
            self._drain()

    def _health(self):
        if self.path == "/readyz" and self.server.service.recognizer is None:
            return 503, {"status": "loading"}
        return 200, {"status": "ok"}

    def _body(self):
        """The body of a POST, refused before it is read when its type or its length are not accepted."""
        if self.headers.get_content_type() != "application/json" or "Content-Type" not in self.headers:
            raise Refused("unsupported_media_type")
        lengths = self.headers.get_all("Content-Length", [])
        if self.headers.get_all("Transfer-Encoding") or not lengths:
            raise Refused("too_large")
        if len(lengths) != 1 or not re.fullmatch(r"[0-9]{1,19}", lengths[0].strip()):
            raise Refused("invalid_request")
        length = int(lengths[0])
        if length > limits.MAX_BODY_BYTES:
            raise Refused("too_large")
        if not self.server.bodies.acquire(blocking=False):
            raise Refused("overloaded")
        try:
            body = self.rfile.read(length)
        finally:
            self.server.bodies.release()
        if len(body) != length:
            raise Refused("invalid_request")
        return body

    def _drain(self):
        try:
            self.wfile.flush()
            self.connection.shutdown(socket.SHUT_WR)
            self.reading.idle = 1  # within the deadline of the request
            left = DRAIN_BYTES
            while left > 0:
                read = self.rfile.read1(65536)
                if not read:
                    return
                left -= len(read)
        except (OSError, ValueError):
            pass


class Server(http.server.ThreadingHTTPServer):
    daemon_threads = True
    request_queue_size = 128

    def __init__(self, address, listener, service, tls=None):
        host, port = limits.split_address(address)
        if ":" in host:
            self.address_family = socket.AF_INET6
        self.listener, self.service, self.tls = listener, service, tls
        self._places = threading.Lock()
        self._reading = set()  # the connections whose request is being read
        self._refusing = threading.BoundedSemaphore(limits.READING)
        self.bodies = threading.BoundedSemaphore(limits.READING)
        super().__init__((host, port), Handler)

    def server_bind(self):
        # HTTPServer looks up the name of the host here, which this process has no use for.
        http.server.socketserver.TCPServer.server_bind(self)
        self.server_name, self.server_port = self.server_address[:2]

    def get_request(self):
        connection, address = super().get_request()
        if self.tls:
            # The handshake is made by the thread of the request, under its socket timeout.
            connection = self.tls.wrap_socket(connection, server_side=True, do_handshake_on_connect=False)
        return connection, address

    def process_request(self, request, client_address):
        with self._places:
            admitted = len(self._reading) < limits.CONNECTIONS
            if admitted:
                self._reading.add(request)
        if admitted:
            super().process_request(request, client_address)
        elif self._refusing.acquire(blocking=False):
            threading.Thread(target=self._refuse, args=(request,), daemon=True).start()
        else:
            self.shutdown_request(request)

    def release(self, request):
        with self._places:
            self._reading.discard(request)

    def finish_request(self, request, client_address):
        try:
            super().finish_request(request, client_address)
        finally:
            self.release(request)

    def _refuse(self, connection):
        """Says overloaded without reading the request, throws away what comes of it for a second and closes."""
        status, content = refusal("overloaded")
        body = json.dumps(content, separators=(",", ":")).encode()
        head = (f"HTTP/1.1 {status} Service Unavailable\r\nContent-Type: application/json\r\n"
                f"Content-Length: {len(body)}\r\nRetry-After: 1\r\nConnection: close\r\n\r\n")
        try:
            end = time.monotonic() + 1
            connection.settimeout(1)
            if self.tls:
                connection.do_handshake()
            connection.sendall(head.encode() + body)
            connection.shutdown(socket.SHUT_WR)
            while (left := end - time.monotonic()) > 0:
                connection.settimeout(left)
                if not connection.recv(65536):
                    break
        except (OSError, ValueError):
            pass
        finally:
            self.shutdown_request(connection)
            self._refusing.release()

    def handle_error(self, request, client_address):
        error = sys.exc_info()[1]
        if not isinstance(error, OSError):  # a caller that goes away or fails the handshake is not an error
            log("connection failed", level="error", error=type(error).__name__)


def tls_context(settings):
    """Mutual TLS, when the three files are set."""
    if not settings.tls_cert_file:
        return None
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.minimum_version = ssl.TLSVersion.TLSv1_2
    context.verify_mode = ssl.CERT_REQUIRED
    try:
        context.load_cert_chain(settings.tls_cert_file, settings.tls_key_file)
    except (OSError, ssl.SSLError):
        raise ValueError("RECOGNIZER_TLS_CERT_FILE, RECOGNIZER_TLS_KEY_FILE: not a readable certificate and key") from None
    try:
        context.load_verify_locations(cafile=settings.tls_client_authority_file)
    except (OSError, ssl.SSLError):
        raise ValueError("RECOGNIZER_TLS_CLIENT_CA_FILE: not a readable certificate authority") from None
    return context


def main():
    try:
        settings = limits.parse(os.environ)
        service = Service(settings)
        servers = [
            Server(settings.address, "api", service, tls_context(settings)),
            Server(settings.health_address, "health", service),
        ]
    except ValueError as error:  # the messages of the settings name a variable and no value
        log("recognizer did not start", level="error", reason=str(error))
        return 1
    except OSError as error:
        log("recognizer did not start", level="error", error=type(error).__name__)
        return 1

    stop = threading.Event()
    for number in (signal.SIGTERM, signal.SIGINT):
        signal.signal(number, lambda *_: stop.set())
    for server in servers:
        threading.Thread(target=server.serve_forever, daemon=True).start()

    failed = []

    def load():
        try:
            service.load()
        except Exception as error:  # noqa: BLE001
            why = {"reason": str(error)} if isinstance(error, modules.Broken) else {}
            log("recognizer did not start", level="error", error=type(error).__name__, **why)
            failed.append(True)
            stop.set()

    threading.Thread(target=load, daemon=True).start()
    stop.wait()
    log("recognizer stopping")
    for server in servers:
        server.shutdown()
        server.server_close()
    with service.idle:
        service.idle.wait_for(lambda: service.active == 0, timeout=STOP_TIMEOUT)
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
