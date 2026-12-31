"""The contract from the side of the caller, for the measures and the tests."""
import http.client
import json

NATIONAL = ("tax_code", "vat", "identity_document")


def call(port, path, body=None, headers=None):
    """(status, answer) of one request."""
    c = http.client.HTTPConnection("127.0.0.1", port, timeout=130)
    try:
        data = body if body is None or isinstance(body, bytes) else json.dumps(body).encode()
        c.request("GET" if data is None else "POST", path, data, {"Content-Type": "application/json"} | (headers or {}) if data is not None else headers or {})
        r = c.getresponse()
        return r.status, json.loads(r.read())
    finally:
        c.close()


def analyze(port, texts, kinds, language=None, country=None, candidates=None, **more):
    request = {"texts": texts, "kinds": kinds, **more}
    request |= {k: v for k, v in (("language", language), ("country", country), ("candidates", candidates)) if v is not None}
    status, answer = call(port, "/v2/analyze", request)
    if status != 200:
        raise RuntimeError(f"{status} {answer}")
    return answer["results"]


def every_kind(port, country):
    """All the kinds that can be asked for a country."""
    kinds = call(port, "/v2/info")[1]["kinds"]
    return [k for k, v in kinds.items() if country in v.get("countries", [country])]


def batches(rows, count=64, size=50000):
    """Rows of texts in groups within the limits of a request."""
    held, total = [], 0
    for row in rows:
        if held and (len(held) == count or total + len(row["text"]) > size):
            yield held
            held, total = [], 0
        held.append(row)
        total += len(row["text"])
    if held:
        yield held
