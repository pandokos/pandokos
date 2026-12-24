"""Reads the streams of trial A0 with the official Python SDKs: event by event and with the helpers that
put the whole answer together. One line of JSON a reading.

    python3 read.py FOLDER http://127.0.0.1:PORT
"""
import json
import sys
from pathlib import Path

import anthropic
import openai

FOLDER, BASE = Path(sys.argv[1]), sys.argv[2]
MEMBER = {"tokens_not_restored": ["<NOME_7>", "<PERSONA_2>"]}
KEY = "synthetic-key"
MESSAGES = [{"role": "user", "content": "x"}]


def extra(obj):
    return getattr(obj, "pandokos", None)


def chat_events(c, seen):
    out = {}
    for chunk in c.chat.completions.create(model="m", messages=MESSAGES, stream=True):
        if extra(chunk):
            seen.append(extra(chunk))
        for ch in chunk.choices:
            if ch.delta.content:
                out[(ch.index, -1)] = out.get((ch.index, -1), "") + ch.delta.content
            for t in ch.delta.tool_calls or []:
                out[(ch.index, t.index)] = out.get((ch.index, t.index), "") + (t.function.arguments or "")
    return [v for v in out.values() if v]


def chat_helper(c, seen):
    with c.chat.completions.stream(model="m", messages=MESSAGES) as stream:
        for event in stream:
            if event.type == "chunk" and extra(event.chunk):
                seen.append(extra(event.chunk))
        final = stream.get_final_completion()
    out = []
    for ch in final.choices:
        out.append(ch.message.content)
        out += [t.function.arguments for t in ch.message.tool_calls or []]
    return [v for v in out if v]


def responses_events(c, seen):
    out = {}
    for e in c.responses.create(model="m", input="x", stream=True):
        if extra(e):
            seen.append(extra(e))
        if e.type in ("response.output_text.delta", "response.function_call_arguments.delta"):
            key = (e.output_index, getattr(e, "content_index", -1))
            out[key] = out.get(key, "") + e.delta
    return [v for v in out.values() if v]


def responses_helper(c, seen):
    with c.responses.stream(model="m", input="x") as stream:
        for e in stream:
            if extra(e):
                seen.append(extra(e))
        final = stream.get_final_response()
    out = []
    for item in final.output:
        if item.type == "message":
            out += [p.text for p in item.content if p.type == "output_text"]
        elif item.type == "function_call":
            out.append(item.arguments)
    return [v for v in out if v]


def messages_events(c, seen):
    out = {}
    for e in c.messages.create(model="m", max_tokens=8, messages=MESSAGES, stream=True):
        if extra(e):
            seen.append(extra(e))
        if e.type == "content_block_delta":
            piece = getattr(e.delta, "text", None) or getattr(e.delta, "partial_json", None)
            if piece:
                out[e.index] = out.get(e.index, "") + piece
    return [v for v in out.values() if v]


def messages_helper(c, seen):
    with c.messages.stream(model="m", max_tokens=8, messages=MESSAGES) as stream:
        for e in stream:
            if extra(e):
                seen.append(extra(e))
        final = stream.get_final_message()
    return [b.text if b.type == "text" else b.input for b in final.content if b.type in ("text", "tool_use") and (b.type != "text" or b.text)]


def same(protocol, mode, got, want):
    if protocol == "messages" and mode == "helper":
        # The helper gives the arguments of a tool as an object.
        def norm(t):
            if isinstance(t, str):
                try:
                    v = json.loads(t)
                    return json.dumps(v, sort_keys=True) if isinstance(v, dict) else t
                except ValueError:
                    return t
            return json.dumps(t, sort_keys=True)
        got, want = [norm(t) for t in got], [norm(t) for t in want]
    return sorted(got) == sorted(want)


READERS = {
    "chat": (chat_events, chat_helper),
    "responses": (responses_events, responses_helper),
    "messages": (messages_events, messages_helper),
}

for case in json.loads((FOLDER / "index.json").read_text()):
    for mode, reader in zip(("events", "helper"), READERS[case["protocol"]]):
        base = f"{BASE}/{case['name']}"
        if case["protocol"] == "messages":
            client = anthropic.Anthropic(base_url=base, api_key=KEY, max_retries=0, timeout=20)
        else:
            client = openai.OpenAI(base_url=base + "/v1", api_key=KEY, max_retries=0, timeout=20)
        seen = []
        line = {"sdk": "python", "protocol": case["protocol"], "name": case["name"], "variant": case["variant"], "mode": mode}
        try:
            got = reader(client, seen)
            line["text"] = "ok" if same(case["protocol"], mode, got, case["texts"] or []) else "wrong"
        except Exception as e:  # what an SDK raises is the result of the trial
            line["text"] = f"fail: {type(e).__name__}: {e}"[:200]
        line["member"] = "read" if MEMBER in seen else ("other" if seen else "none")
        print(json.dumps(line))
