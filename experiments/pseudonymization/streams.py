"""Raw streams of answers that contain tokens: the material of experiment X-5.

    python3 streams.py --check                     no network: reads small streams written by hand, in the three protocols
    ANTHROPIC_API_KEY=... python3 streams.py claude-haiku-5-5
    OPENAI_API_KEY=...    python3 streams.py gpt-6-luna --protocol chat
    OPENAI_API_KEY=...    python3 streams.py gpt-6-luna --protocol responses
    python3 streams.py --look streams/*/*.sse      how tokens are cut across the pieces

For each answer two files in `streams/<model>-<protocol>/`: `NN-name.sse`, the body as it arrived, byte for byte, and `NN-name.json`,
with the request, the value of each token and what the pieces give once joined, block by block. Nothing of the headers is kept.
Signatures and encrypted reasoning belong to an account: they are replaced by as many letters `A`, the only change made; how
many is in `redacted`. All names and values are invented. Standard library only.
"""
import argparse
import json
import os
import re
from collections import Counter
from pathlib import Path

import models_api as m
import wire

OPAQUE = re.compile(rb'("(?:signature|encrypted_content)": ?")([^"]+)(")')
PRIVATE = re.compile(rb"sk-[\w-]{8,}|\borg-[\w-]{6,}|\bproj_\w{6,}|\buser-\w{10,}|wrkspc_\w+|req_\w+")
TOKEN = re.compile(r"<(?:PERSONA_\d+:)?(?:NOME|COGNOME|TELEFONO|EMAIL|INDIRIZZO)_\d+(?: (?:NOME|COGNOME)_\d+)*>")
DATA = "Studio: Oggi vengono {1}, telefono {1t}, mail {1e}, e {2}, telefono {2t}, mail {2e}. {1} abita in {1a}, {2} in {2a}. {3} aspetta una conferma al {3t}."
# name, request, tools, whether the text before the call is asked for, whether to show the reasoning, whether arguments are sent as they are written
CASES = [
    ("prose", "Scrivi un riassunto in quattro frasi per la collega del pomeriggio, nominando tutti.", [], {}),
    ("many tokens", "Scrivi una riga per persona, solo i dati separati da virgole: nome e cognome, telefono, mail, indirizzo.", [], {}),
    ("tokens touching", "Scrivi su una sola riga, senza spazi e senza altro, i tre telefoni uno attaccato all'altro, poi le due mail unite da una barra.", [], {}),
    ("markdown table", "Fai una tabella Markdown con nome, telefono, mail e indirizzo.", [], {}),
    ("json in prose", "Scrivi una frase di introduzione e poi un blocco JSON con un elenco di oggetti con i campi nome_completo, telefono e mail.", [], {}),
    ("comparisons and tags", "Spiega in due frasi che 3 < 5 e a < b, usando i segni, poi scrivi una riga HTML con <b> che contenga nome e telefono della prima persona.", [], {}),
    ("letter", "Scrivi a {1} un messaggio di circa 120 parole che riassuma l'appuntamento di {2} e dica di chiamare {3}, con i loro recapiti.", [], {}),
    ("reasoning", "Ordina le tre persone per cognome, dalla A alla Z, usando solo i riferimenti; se non si può, spiega perché, nominandole tutte. Poi dimmi quante coppie diverse si possono formare e scrivile.", [], {"summary": True}),
    ("tool", "Prenota per {2} martedì alle 15, una consulenza.", ["prenota"], {}),
    ("tool, not held", "Prenota per {2} martedì alle 15, una consulenza.", ["prenota"], {"eager": True}),
    ("nested tool, not held", "Crea la riunione di venerdì: organizza {1}, relatore {2}, con le loro mail.", ["crea_riunione"], {"eager": True}),
    ("two tools", "Con due chiamate nella stessa risposta: annulla lunedì di {1} e prenota per {2} giovedì alle 10, controllo.", ["annulla", "prenota"], {}),
    ("two tools, not held", "Con due chiamate nella stessa risposta: annulla lunedì di {1} e prenota per {2} giovedì alle 10, controllo.", ["annulla", "prenota"], {"eager": True}),
    ("text and tool", "Prima scrivi una frase che dica a chi stai per scrivere e a quale numero, poi invia a {1} un messaggio che dia il telefono e l'indirizzo di {2}.", ["invia_messaggio"], {}),
    ("text and tool, not held", "Prima scrivi una frase che dica a chi stai per scrivere e a quale numero, poi invia a {1} un messaggio che dia il telefono e l'indirizzo di {2}.", ["invia_messaggio"], {"eager": True}),
    ("reasoning and tool", "Prenota la prima persona in ordine di arrivo nella nota che abbia sia un telefono sia un indirizzo, venerdì alle 9, prima visita; prima scrivi in una frase chi hai scelto e perché.", ["prenota"], {"summary": True, "eager": True}),
]


def events(body):
    """The JSON of every event, in order."""
    for block in re.split(rb"\r?\n\r?\n", body):
        data = b"\n".join(line[5:].lstrip(b" ") for line in block.splitlines() if line.startswith(b"data:"))
        if data and data != b"[DONE]":
            yield json.loads(data)


def blocks(protocol, body):
    """Each block of the answer with its pieces, in order of appearance: {key, type, name, pieces}, and the usage."""
    found, usage = {}, (0, 0)

    def add(key, kind, piece, name=None):
        b = found.setdefault(key, dict(key=key, type=kind, name=name, pieces=[]))
        b["name"] = b["name"] or name
        if piece:
            b["pieces"].append(piece)

    for e in events(body):
        if protocol == "messages":
            if e["type"] == "message_start":
                u = e["message"]["usage"]
                usage = (u["input_tokens"] + u.get("cache_creation_input_tokens", 0) + u.get("cache_read_input_tokens", 0), 0)
            elif e["type"] == "message_delta":
                usage = (usage[0], e["usage"]["output_tokens"])
            elif e["type"] == "content_block_start":
                b = e["content_block"]
                add(e["index"], b["type"], b.get("text") or b.get("thinking"), b.get("name"))
            elif e["type"] == "content_block_delta" and e["delta"]["type"] != "signature_delta":
                add(e["index"], None, next(v for k, v in e["delta"].items() if k != "type"))
            elif e["type"] == "error":
                raise RuntimeError(e["error"]["type"])
        elif protocol == "chat":
            if e.get("usage"):
                usage = (e["usage"]["prompt_tokens"], e["usage"]["completion_tokens"])
            for c in e.get("choices", []):
                add(f"{c['index']}", "text", c["delta"].get("content"))
                for t in c["delta"].get("tool_calls") or []:
                    add(f"{c['index']}.{t['index']}", "tool_use", t["function"].get("arguments"), t["function"].get("name"))
        else:
            kind = {"response.output_text.delta": "text", "response.function_call_arguments.delta": "tool_use", "response.reasoning_summary_text.delta": "thinking"}.get(e["type"])
            if kind:
                add(f"{e['output_index']}.{e.get('content_index', e.get('summary_index', 0))}", kind, e["delta"])
            elif e["type"] == "response.output_item.added" and e["item"]["type"] == "function_call":
                add(f"{e['output_index']}.0", "tool_use", "", e["item"]["name"])
            elif e["type"] in ("response.completed", "response.incomplete"):
                usage = (e["response"]["usage"]["input_tokens"], e["response"]["usage"]["output_tokens"])
    return [b for b in found.values() if b["pieces"] or b["name"]], usage


def redact(body):
    """Opaque values replaced by the same number of letters; refuses a body in which a key or an identifier of the account is left."""
    count = [0]

    def same(x):
        count[0] += 1
        return x[1] + b"A" * len(x[2]) + x[3]

    body = OPAQUE.sub(same, body)
    if PRIVATE.search(body):
        raise SystemExit("an identifier of the account is in the body: not written")
    return body, count[0]


def record(o, protocol):
    folder = Path(o.folder) / f"{o.model}-{protocol}"
    folder.mkdir(parents=True, exist_ok=True)
    ledger = wire.Ledger(o.spend, o.model, o.cap, o.price)
    n = 0
    for name, request, tools, options in CASES:
        if options.get("eager") and protocol != "messages":
            continue  # only there are arguments held by default
        n += 1
        world = m.World({"id": "stream", "people": 3, "known": [1, 3]}, "person", 300)
        system = m.models.SYSTEM + m.RULES["person"]
        entries = [{"role": "user", "text": world.write(DATA + m.DO + request)}]
        url, body = wire.build(protocol, o.model, system, entries, tools=[m.TOOLS[t] for t in tools], stream=True, **options)
        reserved, usage = ledger.reserve(body, 4000), (0, 0)
        try:
            raw, redacted = redact(wire.send(o.model, url, body))
            found, usage = blocks(protocol, raw)
        finally:
            ledger.settle(reserved, "streams", *usage)
        path = folder / f"{n:02}-{re.sub('[^a-z]+', '-', name)}"
        path.with_suffix(".sse").write_bytes(raw)
        joined = [dict(key=b["key"], type=b["type"], name=b["name"], joined="".join(b["pieces"]), pieces=len(b["pieces"])) for b in found]
        path.with_suffix(".json").write_text(json.dumps(dict(model=o.model, protocol=protocol, case=name, request=body, redacted=redacted, values=world.values, blocks=joined),
                                                        ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
        print(f"{path.name:32} {len(raw):7} bytes, " + ", ".join(f"{b['type']}{' ' + b['name'] if b['name'] else ''}: {b['pieces']} pieces" for b in joined))
    print(f"spent so far on this model ${ledger.spent:.4f}")


def look(files):
    """How many pieces each token is spread over, where the cuts fall, and how pieces that open a token look."""
    spread, inside, opening, size, escaped, longest = {}, {}, {}, {}, Counter(), Counter()
    for file in map(Path, files):
        model = file.parent.name
        for b in blocks("messages" if model.endswith("messages") else "chat" if model.endswith("chat") else "responses", file.read_bytes())[0]:
            text, ends, at = "".join(b["pieces"]), [], 0
            for p in b["pieces"]:
                at += len(p)
                ends.append(at)
            group = (model, b["type"])
            size.setdefault(group, []).extend(map(len, b["pieces"]))
            escaped[group] += len(re.findall(r"\\u003c", text, re.I))
            for t in TOKEN.finditer(text):
                cuts = [e for e in ends if t.start() < e < t.end()]
                spread.setdefault(group, Counter())[len(cuts) + 1] += 1
                longest[group] = max(longest[group], t.end() - t.start())
                for c in cuts:
                    before = text[t.start():c]
                    where = "after `<`" if before == "<" else "inside a label" if before[-1].isalpha() and text[c].isalpha() else "next to `_`, `:` or a space" if before[-1] in "_: " or text[c] in "_: " else \
                            "before `>`" if text[c] == ">" else "inside a number" if before[-1].isdigit() else "elsewhere"
                    inside.setdefault(group, Counter())[where] += 1
                start = max([0] + [e for e in ends if e <= t.start()])
                end = min(e for e in ends if e > t.start())
                piece = text[start:end]
                kind = "`<` alone" if piece == "<" else "ends with `<`" if piece.endswith("<") else "whole token or more" if end >= t.end() else "`<` with some of the token"
                opening.setdefault(group, Counter())[kind] += 1
    for g in sorted(spread):
        total = sum(spread[g].values())
        print(f"\n{g[0]}, {g[1]}: {total} tokens, the longest of {longest[g]} characters; pieces of {min(size[g])} to {max(size[g])} characters, half of them up to {sorted(size[g])[len(size[g]) // 2]}; "
              f"`<` written as \\u003c {escaped[g]} times")
        for title, counter in (("pieces a token", spread[g]), ("the piece that opens it", opening[g]), ("where it is cut", inside.get(g, Counter()))):
            print(f"  {title:24}" + ", ".join(f"{k}: {v}" for k, v in (sorted(counter.items()) if title.startswith("pieces") else counter.most_common())))


def check():
    """The same answer, written by hand in the three protocols, with two blocks that alternate."""
    def sse(items, end=b""):
        return b"".join((f"event: {i['type']}\n" if "type" in i else "").encode() + b"data: " + json.dumps(i).encode() + b"\n\n" for i in items) + end
    text, args = ["Ecco <", "NOME", "_1", "> è", " qui"], ['{"a": "<NO', 'ME_1>"}']
    bodies = {
        "messages": sse([{"type": "message_start", "message": {"usage": {"input_tokens": 3}}}, {"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}},
                         {"type": "content_block_start", "index": 1, "content_block": {"type": "tool_use", "id": "t", "name": "annulla", "input": {}}},
                         *[x for i, t in enumerate(text) for x in [{"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": t}}]
                           + [{"type": "content_block_delta", "index": 1, "delta": {"type": "input_json_delta", "partial_json": a}} for a in args[i:i + 1]]],
                         {"type": "content_block_delta", "index": 0, "delta": {"type": "signature_delta", "signature": "abc"}}, {"type": "message_delta", "usage": {"output_tokens": 4}}]),
        "chat": sse([{"choices": [{"index": 0, "delta": {"content": t}}]} for t in text] + [{"choices": [{"index": 0, "delta": {"tool_calls": [{"index": 0, "function": {"name": "annulla", "arguments": ""}}]}}]}]
                    + [{"choices": [{"index": 0, "delta": {"tool_calls": [{"index": 0, "function": {"arguments": a}}]}}]} for a in args]
                    + [{"choices": [], "usage": {"prompt_tokens": 3, "completion_tokens": 4}}], b"data: [DONE]\n\n"),
        "responses": sse([{"type": "response.output_text.delta", "output_index": 0, "content_index": 0, "delta": t} for t in text]
                         + [{"type": "response.output_item.added", "output_index": 1, "item": {"type": "function_call", "name": "annulla", "encrypted_content": "abc"}}]
                         + [{"type": "response.function_call_arguments.delta", "output_index": 1, "delta": a} for a in args]
                         + [{"type": "response.completed", "response": {"usage": {"input_tokens": 3, "output_tokens": 4}}}])}
    for protocol, body in bodies.items():
        found, usage = blocks(protocol, body)
        assert [(b["type"], b["name"], b["pieces"]) for b in found] == [("text", None, text), ("tool_use", "annulla", args)] and usage == (3, 4), (protocol, found, usage)
        clean, n = redact(body)
        assert len(clean) == len(body) and n == (protocol != "chat") and b"abc" not in clean and blocks(protocol, clean)[0] == found
    try:
        redact(b'{"user": "org-abcdef123"}')
    except SystemExit:
        pass
    else:
        raise AssertionError("an identifier was let through")
    print("three protocols read; opaque values are replaced at the same length, identifiers refused")


def main():
    a = argparse.ArgumentParser()
    a.add_argument("model", nargs="?")
    a.add_argument("--protocol", choices=["messages", "chat", "responses"])
    a.add_argument("--check", action="store_true")
    a.add_argument("--look", nargs="+", metavar="FILE")
    a.add_argument("--folder", default="streams")
    a.add_argument("--spend", default="answers", help="folder of the spending file, the same as models_api.py")
    a.add_argument("--cap", type=float, default=2.0, help="dollars for this model over all the runs in the folder")
    a.add_argument("--price", type=float, nargs=2, default=(0.10, 0.50), help="dollars per million tokens, in and out")
    o = a.parse_args()
    if o.check:
        return check()
    if o.look:
        return look(o.look)
    if not o.model or not os.environ.get(wire.family(o.model)):
        a.error("a model and its key are needed")
    record(o, o.protocol or ("messages" if o.model.startswith("claude") else "chat"))


if __name__ == "__main__":
    main()
