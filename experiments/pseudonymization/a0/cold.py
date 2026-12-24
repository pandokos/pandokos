"""Trial A0 of sprint 16.4: cold prompts at the recognizer, cut and asked in batches as section 6.7 says.

    python3 cold.py prompts  URL [--runs 3] [--batch 60000]     50,000 and 200,000 characters, prose and JSON
    python3 cold.py chat     URL [--runs 3]                     chat messages while two cold calls hold both places
    python3 cold.py turns    URL [--runs 3]                     30 turns, through one process and two, cache or not

URL is the API of a recognizer (the image of sprint 16.1). Standard library only; every text is made here from the
invented corpus of this folder.

The model of the gateway: a text over 20,000 characters is cut at white space into parts that overlap by 400; a
batch holds at most 256 texts and 60,000 characters (--batch, which also cuts texts longer than it); a call asks its batches one after the other; the
process has two places towards the recognizer, given to the tenants that wait in turn.
"""
import argparse
import collections
import hashlib
import json
import os
import random
import threading
import time
import urllib.request
from pathlib import Path

HERE = Path(__file__).resolve().parent
CORPUS = [json.loads(line)["text"] for line in (HERE.parent / "corpus" / "holdout.jsonl").read_text().splitlines()]
MAX_TEXT, OVERLAP, MAX_TEXTS = 20_000, 400, 256
TIMEOUT_MS = 120_000  # the most the contract allows; the product's request_timeout is 10 s by default

waited = 0.0  # of the 20 minutes that a trial may wait for a quiet machine


def load():
    """The load of the last minute, after waiting for one under 2.5 while there is time left to wait."""
    global waited
    while True:
        one = os.getloadavg()[0]
        if one < 2.5 or waited >= 1200:
            return round(one, 2)
        time.sleep(10)
        waited += 10


def prose(n, seed):
    """n characters of prose: the messages of the corpus one after the other, in documents of 25,000 characters."""
    rng, texts, left = random.Random(seed), [], n
    while left > 0:
        size, parts, have = min(25_000, left), [], 0
        while have < size:
            s = rng.choice(CORPUS) + ". "
            parts.append(s)
            have += len(s)
        texts.append("".join(parts)[:size])
        left -= size
    return texts


def tool_results(n, seed):
    """n characters of JSON: results of a tool of about 8,000 characters each, lists of records."""
    rng, texts, left = random.Random(seed), [], n
    while left > 0:
        size, records, have = min(8_000, left), [], 20
        while have < size:
            r = json.dumps({"id": f"PR-{rng.randrange(10**6):06d}", "stato": rng.choice(["aperta", "chiusa", "sospesa"]),
                            "lotto": f"{rng.randrange(10**4):04d}/{rng.choice('ABCDEF')}", "importo": rng.randrange(10**5) / 100,
                            "data": f"2026-{rng.randrange(1, 13):02d}-{rng.randrange(1, 29):02d}",
                            "nota": rng.choice(CORPUS)}, ensure_ascii=False)
            records.append(r)
            have += len(r) + 1
        texts.append(('{"pratiche": [' + ",".join(records) + "]}")[:size])
        left -= size
    return texts


def cut(text, limit=MAX_TEXT):
    """The parts of a text over the limit: cut at white space, each starting 400 characters before the last end."""
    parts, start = [], 0
    while len(text) - start > limit:
        end = text.rfind(" ", start + OVERLAP + 1, start + limit)
        end = start + limit if end < 0 else end
        parts.append(text[start:end])
        start = end - OVERLAP
    parts.append(text[start:])
    return parts


def batches(texts, size):
    out, batch, have = [], [], 0
    for t in (p for text in texts for p in cut(text, min(MAX_TEXT, size))):
        if batch and (len(batch) == MAX_TEXTS or have + len(t) > size):
            out.append(batch)
            batch, have = [], 0
        batch.append(t)
        have += len(t)
    return out + [batch] if batch else out


class Places:
    """The places of one process towards the recognizer: two, given to the tenants that wait, in turn."""

    def __init__(self, free=2):
        self.free, self.lock, self.waiting, self.turn = free, threading.Lock(), {}, collections.deque()

    def acquire(self, tenant):
        with self.lock:
            if self.free and not self.turn:
                self.free -= 1
                return
            event = threading.Event()
            if tenant not in self.waiting:
                self.waiting[tenant] = collections.deque()
                self.turn.append(tenant)
            self.waiting[tenant].append(event)
        event.wait()

    def release(self):
        with self.lock:
            if not self.turn:
                self.free += 1
                return
            tenant = self.turn.popleft()
            event = self.waiting[tenant].popleft()
            if self.waiting[tenant]:
                self.turn.append(tenant)
            else:
                del self.waiting[tenant]
            event.set()


def analyze(url, texts):
    body = json.dumps({"texts": texts, "timeout_ms": TIMEOUT_MS}, ensure_ascii=False).encode()
    req = urllib.request.Request(url + "/v1/analyze", body, {"content-type": "application/json"})
    with urllib.request.urlopen(req, timeout=TIMEOUT_MS / 1000 + 5) as resp:
        return json.load(resp)


def call(url, places, tenant, texts, size):
    """One cold call: the time of each batch at the recognizer and the whole time, waiting included."""
    took, began = [], time.monotonic()
    for batch in batches(texts, size):
        places.acquire(tenant)
        try:
            t = time.monotonic()
            analyze(url, batch)
            took.append(time.monotonic() - t)
        finally:
            places.release()
    return time.monotonic() - began, took


def retries(took, bound=20.0):
    """The retries that a bound on the call needs: each attempt goes on from the batches that were answered; the
    one in flight when the time passes is asked again. None: a batch is longer than the bound, so never."""
    if max(took) > bound:
        return None
    n, spent = 0, 0.0
    for d in took:
        if spent + d > bound:
            n, spent = n + 1, 0.0
        spent += d
    return n


def percentile(values, p):
    values = sorted(values)
    return values[min(len(values) - 1, int(len(values) * p / 100))]


def chatter(url, places, stop, waits, period=1.0):
    """A second tenant that sends one chat message a second, while the other is served."""
    rng = random.Random(7)
    while not stop.is_set():
        began = time.monotonic()
        places.acquire("chat")
        try:
            analyze(url, [rng.choice(CORPUS)])
        finally:
            places.release()
        waits.append(time.monotonic() - began)
        stop.wait(max(0.0, period - (time.monotonic() - began)))


def ms(values):
    return f"p50 {percentile(values, 50) * 1000:.0f} p95 {percentile(values, 95) * 1000:.0f} max {max(values) * 1000:.0f}"


def prompts(url, runs, size):
    idle, rng = [], random.Random(3)
    before = load()
    for _ in range(100):
        t = time.monotonic()
        analyze(url, [rng.choice(CORPUS)])
        idle.append(time.monotonic() - t)
    print(f"chat message with nothing else: ms {ms(idle)}, load {before}", flush=True)
    for run in range(1, runs + 1):
        for n in (50_000, 200_000):
            for kind, make in (("prose", prose), ("json", tool_results)):
                texts = make(n, seed=run * 1000 + n + len(kind))
                places, stop, waits = Places(), threading.Event(), []
                before = load()
                other = threading.Thread(target=chatter, args=(url, places, stop, waits))
                other.start()
                total, took = call(url, places, "cold", texts, size)
                stop.set()
                other.join()
                print(f"run {run} batch {size} {kind} {n}: {total:.1f} s, {n / total:.0f} chars/s, {len(took)} batches "
                      f"{min(took):.1f}-{max(took):.1f} s, retries at 20 s {retries(took)}, chat {len(waits)} messages "
                      f"ms {ms(waits)}, load {before}", flush=True)


def chat(url, runs, size):
    """Two cold calls of one tenant hold both places: what a chat message of another tenant waits."""
    for run in range(1, runs + 1):
        places, stop, waits = Places(), threading.Event(), []
        before = load()
        cold = [threading.Thread(target=call, args=(url, places, "cold", prose(50_000, run * 77 + i), size)) for i in range(2)]
        for t in cold:
            t.start()
        time.sleep(0.5)
        other = threading.Thread(target=chatter, args=(url, places, stop, waits))
        other.start()
        for t in cold:
            t.join()
        stop.set()
        other.join()
        print(f"run {run} batch {size}, two cold calls of 50000: chat {len(waits)} messages ms {ms(waits)}, load {before}", flush=True)


def conversation(seed, turns=30):
    """A system prompt of 4,000 characters; each turn a message of about 300 and an answer of about 800."""
    system = prose(4_000, seed)[0]
    return system, [(prose(300, seed * 100 + i)[0], prose(800, seed * 1000 + i)[0]) for i in range(turns)]


def turns(url, runs, size):
    for run in range(1, runs + 1):
        system, said = conversation(run)
        for processes, cached in ((1, True), (2, True), (1, False)):
            caches = [set() for _ in range(processes)]
            history, times, asked = [system], [], []
            before = load()
            for i, (user, answer) in enumerate(said):
                history.append(user)
                cache = caches[i % processes]
                keys = [hashlib.sha256(t.encode()).digest() for t in history]
                new = [t for t, k in zip(history, keys) if not cached or k not in cache]
                t = time.monotonic()
                for batch in batches(new, size):
                    analyze(url, batch)
                times.append(time.monotonic() - t)
                asked.append(sum(map(len, new)))
                cache.update(keys)
                history.append(answer)
            print(f"run {run} processes {processes} cache {'yes' if cached else 'no'}: 30 turns {sum(times):.1f} s, "
                  f"turn ms {ms(times)}, turn 30 {times[-1] * 1000:.0f} ms, characters asked {sum(asked)}, load {before}", flush=True)


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("what", choices=("prompts", "chat", "turns"))
    ap.add_argument("url")
    ap.add_argument("--runs", type=int, default=3)
    ap.add_argument("--batch", type=int, default=60_000)
    a = ap.parse_args()
    {"prompts": prompts, "chat": chat, "turns": turns}[a.what](a.url, a.runs, a.batch)
    print(f"waited for a quiet machine: {waited:.0f} s")
