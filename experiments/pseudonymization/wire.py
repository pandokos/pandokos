"""One call to a language model, whatever the family: used by `models_api.py` and `streams.py`. Standard library only.

Three protocols: `messages` (Anthropic), `chat` and `responses` (OpenAI, or an address that speaks its formats). A conversation is
a list of neutral entries, translated for each of them:

    {"role": "user" | "assistant", "text": ...}
    {"role": "model", "raw": ...}                    an answer of the model, given back exactly as it came
    {"role": "results", "results": [(id, text)]}     what the tools returned

The keys come from the environment and are never written. Spending is added up in a file, across runs, and no call starts if the
calls already under way could take it beyond the limit.
"""
import json
import os
import re
import threading
import time
import urllib.error
import urllib.request
from pathlib import Path

SECRET = re.compile(r"\b(?:sk|org|proj|user|wrkspc)[-_][\w*-]{4,}")


class OverBudget(Exception):
    pass


class Ledger:
    """What has been spent for one model, over every run: a line for each call in `<folder>/spend.jsonl`."""

    def __init__(self, folder, model, cap, price):
        self.path, self.model, self.cap, self.price = Path(folder) / "spend.jsonl", model, cap, price
        self.lock, self.pending, self.spent = threading.Lock(), 0.0, 0.0
        if self.path.exists():
            self.spent = sum(r["dollars"] for r in map(json.loads, self.path.read_text().splitlines()) if r["model"] == model)

    def reserve(self, body, limit):
        """The most a call can cost: two characters a token are fewer than any text used here has."""
        most = (len(json.dumps(body, ensure_ascii=False)) / 2 * self.price[0] + limit * self.price[1]) / 1e6
        with self.lock:
            if self.spent + self.pending + most > self.cap:
                raise OverBudget
            self.pending += most
        return most

    def settle(self, reserved, part, tokens_in, tokens_out):
        dollars = (tokens_in * self.price[0] + tokens_out * self.price[1]) / 1e6
        with self.lock:
            self.pending -= reserved
            self.spent += dollars
            if tokens_in or tokens_out:
                with self.path.open("a") as f:
                    f.write(json.dumps(dict(model=self.model, part=part, tokens_in=tokens_in, tokens_out=tokens_out, dollars=round(dollars, 8))) + "\n")


def family(model):
    return "ANTHROPIC_API_KEY" if model.startswith("claude") else "OPENAI_API_KEY"


def build(protocol, model, system, entries, tools=(), effort="medium", limit=4000, stream=False, summary=False, eager=False):
    """Address and body of one call. `tools` are (name, description, schema); `eager` asks Anthropic not to hold tool arguments."""
    items = []
    if protocol == "messages":
        for e in entries:
            if e["role"] == "model":
                items.append({"role": "assistant", "content": e["raw"]})
            elif e["role"] == "results":
                items.append({"role": "user", "content": [{"type": "tool_result", "tool_use_id": i, "content": t} for i, t in e["results"]]})
            else:
                items.append({"role": e["role"], "content": e["text"]})
        body = {"model": model, "max_tokens": limit, "system": system, "messages": items, "output_config": {"effort": effort}}
        if tools:
            body["tools"] = [{"name": n, "description": d, "input_schema": s, **({"eager_input_streaming": True} if eager else {})} for n, d, s in tools]
        if summary:
            body["thinking"] = {"type": "adaptive", "display": "summarized"}
        url = os.environ.get("ANTHROPIC_BASE_URL", "https://api.anthropic.com").rstrip("/") + "/v1/messages"
    elif protocol == "chat":
        items = [{"role": "system", "content": system}]
        for e in entries:
            if e["role"] == "model":
                items.append(e["raw"])
            elif e["role"] == "results":
                items += [{"role": "tool", "tool_call_id": i, "content": t} for i, t in e["results"]]
            else:
                items.append({"role": e["role"], "content": e["text"]})
        body = {"model": model, "max_completion_tokens": limit, "messages": items, "reasoning_effort": effort}
        if tools:
            body["reasoning_effort"] = "none"  # gpt-6-luna refuses tools together with reasoning here; with `responses` it accepts them
            body["tools"] = [{"type": "function", "function": {"name": n, "description": d, "parameters": s}} for n, d, s in tools]
        if stream:
            body["stream_options"] = {"include_usage": True}
        url = os.environ.get("OPENAI_BASE_URL", "https://api.openai.com/v1").rstrip("/") + "/chat/completions"
    else:
        for e in entries:
            if e["role"] == "model":
                items += e["raw"]
            elif e["role"] == "results":
                items += [{"type": "function_call_output", "call_id": i, "output": t} for i, t in e["results"]]
            else:
                items.append({"role": e["role"], "content": e["text"]})
        reasoning = {"effort": effort, **({"summary": "auto"} if summary else {})}
        body = {"model": model, "max_output_tokens": limit, "instructions": system, "input": items, "reasoning": reasoning, "store": False,
                "include": ["reasoning.encrypted_content"]}
        if tools:
            body["tools"] = [{"type": "function", "name": n, "description": d, "parameters": s, "strict": False} for n, d, s in tools]
        url = os.environ.get("OPENAI_BASE_URL", "https://api.openai.com/v1").rstrip("/") + "/responses"
    if stream:
        body["stream"] = True
    return url, body


def read(protocol, data):
    """An answer that is not a stream: text, tool calls as (id, name, arguments as JSON text), raw for the history, usage, how it ended."""
    if protocol == "messages":
        blocks, u = data["content"], data["usage"]
        calls = [(b["id"], b["name"], json.dumps(b["input"], ensure_ascii=False)) for b in blocks if b["type"] == "tool_use"]
        used = u["input_tokens"] + u.get("cache_creation_input_tokens", 0) + u.get("cache_read_input_tokens", 0)
        text = "".join(b["text"] for b in blocks if b["type"] == "text")
        return dict(text=text, calls=calls, raw=blocks, tokens_in=used, tokens_out=u["output_tokens"], cut=data["stop_reason"] not in ("end_turn", "tool_use"))
    if protocol == "chat":
        choice, u = data["choices"][0], data["usage"]
        m = choice["message"]
        calls = [(c["id"], c["function"]["name"], c["function"]["arguments"]) for c in m.get("tool_calls") or []]
        raw = {k: m[k] for k in ("role", "content", "tool_calls") if m.get(k) is not None}
        return dict(text=m.get("content") or "", calls=calls, raw=raw, tokens_in=u["prompt_tokens"], tokens_out=u["completion_tokens"],
                    cut=choice["finish_reason"] not in ("stop", "tool_calls"))
    out, u = data["output"], data["usage"]
    text = "".join(p.get("text", "") for o in out if o["type"] == "message" for p in o["content"])
    calls = [(o["call_id"], o["name"], o["arguments"]) for o in out if o["type"] == "function_call"]
    return dict(text=text, calls=calls, raw=out, tokens_in=u["input_tokens"], tokens_out=u["output_tokens"], cut=data["status"] != "completed")


def send(model, url, body):
    """The body of the answer, as bytes. The headers are looked at by nobody: they can name the organization."""
    key = os.environ[family(model)]
    head = {"Content-Type": "application/json"}
    head |= {"x-api-key": key, "anthropic-version": "2023-06-01"} if model.startswith("claude") else {"Authorization": "Bearer " + key}
    for wait in (2, 5, 15, 30, None):
        try:
            with urllib.request.urlopen(urllib.request.Request(url, json.dumps(body).encode(), head), timeout=180) as r:
                return r.read()
        except urllib.error.HTTPError as e:
            if e.code not in (408, 409, 429, 500, 502, 503, 529) or wait is None:
                raise RuntimeError(f"{e.code} {SECRET.sub('<hidden>', e.read().decode(errors='replace')[:400])}") from None
        except (urllib.error.URLError, TimeoutError, ConnectionError) as e:
            if wait is None:
                raise RuntimeError(f"no answer: {e}") from None
        time.sleep(wait)


def ask(ledger, part, protocol, model, system, entries, **options):
    """One answer, paid and recorded."""
    url, body = build(protocol, model, system, entries, **options)
    reserved, got = ledger.reserve(body, options.get("limit", 4000)), dict(tokens_in=0, tokens_out=0)
    try:
        got = read(protocol, json.loads(send(model, url, body)))
        return got
    finally:
        ledger.settle(reserved, part, got["tokens_in"], got["tokens_out"])
