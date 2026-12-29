"""usage: bench.py PORT [calls]. Times /analyze with invented texts of about 150 characters. Standard library only."""
import http.client, json, sys, time
from concurrent.futures import ThreadPoolExecutor
from threading import local

PORT, CALLS = int(sys.argv[1]), int(sys.argv[2]) if len(sys.argv) > 2 else 500
T = ("Buongiorno, sono Anna Rossi: per la pratica {:04d} chiamatemi al 342 000 1234 o scrivete ad "
     "anna.rossi@example.com, IBAN IT60X0542811101000000123456.")
texts = [T.format(i) for i in range(40)]
state, closed = local(), []

def post(text):
    if not hasattr(state, "c"):
        state.c = http.client.HTTPConnection("127.0.0.1", PORT)
    t = time.perf_counter()
    body = json.dumps({"text": text, "language": "it"})
    for attempt in (1, 2):  # a kept-alive connection that was idle may have been closed
        try:
            state.c.request("POST", "/analyze", body, {"Content-Type": "application/json"})
            r = state.c.getresponse()
            r.read()
            break
        except (ConnectionError, http.client.HTTPException):
            state.c.close()
            if attempt == 2:
                raise
    assert r.status == 200, r.status
    closed.append(r.will_close)  # the server closed the connection: the next call opens another
    return (time.perf_counter() - t) * 1000

def pct(v, p):
    return sorted(v)[min(len(v) - 1, int(len(v) * p))]

for t in texts:
    post(t)  # warm up
times = [post(texts[i % 40]) for i in range(CALLS)]
print(f"length {len(texts[0])}; {CALLS} calls one at a time: p50 {pct(times, .5):.2f} ms, p95 {pct(times, .95):.2f} ms; "
      f"connection closed by the server: {closed[-1]}")

def wall(f, n=21):
    out = []
    for _ in range(n):
        t = time.perf_counter(); f(); out.append((time.perf_counter() - t) * 1000)
    return f"median {pct(out, .5):.1f} ms, worst {max(out):.1f} ms"

with ThreadPoolExecutor(8) as pool:
    print("40 texts, one after the other:", wall(lambda: [post(t) for t in texts]))
    print("40 texts, 8 connections:      ", wall(lambda: list(pool.map(post, texts))))
    print("40 texts, one request (list): ", wall(lambda: post(texts)))
