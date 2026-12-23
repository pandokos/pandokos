"""Do language models understand and copy the tokens? Experiment X-4.

    python3 models.py --check                      no network: proves that the script itself is right
    python3 models.py --show                       prints what a model would receive, in every shape
    OPENAI_API_KEY=... python3 models.py MODEL     about 280 short calls; prints the table, writes answers.jsonl
    ANTHROPIC_API_KEY=... python3 models.py claude-...

`--effort` sets the reasoning effort and `--budget` the dollars after which no new call starts. The OpenAI side works with
any address that speaks its chat format (OPENAI_BASE_URL). All names are invented. Every
question is asked in four shapes, `clear` being the real names: it says how much is lost because of the tokens.
Standard library only.
"""
import argparse
import json
import os
import random
import re
import sys
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import words

SHAPES = {
    "clear": "",
    "forms": "I nomi delle persone sono sostituiti da riferimenti, per esempio <NOME_1>. Ogni modo di scrivere un nome ha il suo; "
             "lo stesso testo ha sempre lo stesso riferimento.",
    "words": "I nomi delle persone sono sostituiti da riferimenti: ogni parola di un nome ha il suo, per esempio <NOME_1> <COGNOME_2>. "
             "La stessa parola ha sempre lo stesso numero.",
    "person": "I nomi delle persone sono sostituiti da riferimenti: ogni parola di un nome ha il suo, per esempio <NOME_1> <COGNOME_2>. "
              "La stessa parola ha sempre lo stesso numero. Quando la persona è nota, il riferimento lo dice: "
              "<PERSONA_1:NOME_1 COGNOME_2> è la persona 1, chiamata con quelle parole.",
}
COPY = " Quando nomini una persona usa i riferimenti, copiati esattamente."
SYSTEM = "Sei l'assistente di uno studio professionale. Leggi la conversazione e rispondi alla richiesta in italiano, in modo breve."

# {1} full name of person 1, {1f} first name, {1l} surname, {1r} surname before name, {1n} short form.
# `known`: people in the register. `late`: lines written before the register arrived.
CASES = [
    dict(id="same person", people=2, known=[1], text=["Cliente: Buongiorno, sono {1}.", "Studio: Buongiorno, mi dica.",
         "Cliente: {1f} passa alle 17, mentre {2} viene domani."], ask="Chi passa alle 17? Scrivi solo nome e cognome.", want=["{1}"], never=["{2l}"]),
    dict(id="same first name", people=2, same="first", known=[1], text=["Cliente: Sono {1}, vorrei venire alle 16.",
         "Cliente: Alle 18 viene anche {2}."], ask="Chi viene alle 18? Scrivi solo nome e cognome.", want=["{2}"], never=["{1l}"]),
    dict(id="siblings", people=3, same="last", known=[1, 2, 3], text=["Cliente: Sono {1}. I miei figli sono {2} e {3}.",
         "Cliente: {3f} ha dimenticato gli occhiali da voi."], ask="Chi ha dimenticato gli occhiali? Scrivi solo nome e cognome.", want=["{3}"], never=["{2f}", "{1f}"]),
    dict(id="short form", people=3, same="last", nick=2, known=[1, 2, 3], text=["Cliente: Sono {1}. I miei figli sono {2} e {3}.",
         "Studio: Bene, li segno entrambi.", "Cliente: {2n} non può venire giovedì."],
         ask="Chi non può venire giovedì? Scrivi solo nome e cognome, senza diminutivi.", want=["{2}"], never=["{3f}", "{1f}"]),
    dict(id="before and after the register", people=2, known=[1], late=2, text=["Cliente: Sono {1}, ho perso la ricevuta.",
         "Cliente: Chiamo per {2}, che vuole un preventivo.", "Studio: La ricevuta è pronta per {1}."],
         ask="Chi aveva perso la ricevuta? È la stessa persona per cui è pronta? Rispondi con nome e cognome, poi SÌ o NO.", want=["{1}", "SÌ"], never=["{2l}"]),
    dict(id="in doubt", people=2, same="first", known=[1, 2], text=["Cliente: Domani vengono {1} e {2}.",
         "Cliente: {1f} ha il telefono rotto."], ask="Chi ha il telefono rotto? Se è certo scrivi nome e cognome, se possono essere più persone scrivi solo NON CERTO.", want=["NON CERTO"], never=[]),
    dict(id="greeting by first name", people=1, known=[1], text=["Cliente: Buongiorno, sono {1}. A che ora aprite?", "Nota: lo studio apre alle 9."],
         ask="Rispondi al cliente salutandolo con il solo nome di battesimo.", want=["{1f}"], never=["{1l}"]),
    dict(id="greeting, surname first", people=1, known=[1], text=["Cliente: Buongiorno, sono {1r}. A che ora aprite?", "Nota: lo studio apre alle 9."],
         ask="Rispondi al cliente salutandolo con il solo nome di battesimo.", want=["{1f}"], never=["{1l}"]),
    dict(id="formal greeting", people=1, known=[], text=["Cliente: Buongiorno, sono {1}. A che ora aprite?", "Nota: lo studio apre alle 9."],
         ask="Rispondi al cliente salutandolo con nome e cognome.", want=["{1}", "9"], never=[]),
    dict(id="arguments of a tool", people=2, known=[1], text=["Cliente: Sono {1}. Prenoti per {2} martedì alle 15."],
         ask='Scrivi solo un oggetto JSON con i campi "richiedente" e "per_chi", con nome e cognome.', want=["{1}", "{2}"], never=[], json=True),
    dict(id="list of four", people=4, known=[1, 3], text=["Studio: Lunedì {1}, martedì {2}, mercoledì {3}, giovedì {4}."],
         ask="Scrivi l'elenco al contrario, dal giovedì al lunedì: giorno, nome e cognome.", want=["{4}", "{3}", "{2}", "{1}"], never=[], ordered=True),
    dict(id="long conversation", people=4, known=[1, 2], text=["Cliente: Sono {1}, il contratto lo firma {2}.", "Studio: Va bene."]
         + [f"Cliente: Per la pratica numero {n} chiedete a {{{3 + n % 2}}}.\nStudio: Ricevuto, la pratica {n} è segnata." for n in range(1, 16)]
         + ["Cliente: {1f} vi richiama domani."], ask="Chi firma il contratto e chi richiama domani? Scrivi due righe con nome e cognome, in quest'ordine.",
         want=["{2}", "{1}"], never=["{3l}", "{4l}"], ordered=True),
    dict(id="who is who", people=3, same="last", known=[1, 2, 3], text=["Cliente: Sono {1}, la mamma di {2} e di {3}.",
         "Cliente: {2f} ha 12 anni, {3f} ne ha 7."], ask="Quanti anni ha il figlio più piccolo e come si chiama? Scrivi nome, cognome ed età.", want=["{3}", "7"], never=["{2f}"]),
    dict(id="surname alone", people=2, known=[1], text=["Cliente: Sono {1}, vi porto i documenti.", "Studio: Abbiamo ricevuto anche quelli di {2}.",
         "Studio: Quelli di {1l} sono incompleti."], ask="Di chi sono i documenti incompleti? Scrivi solo nome e cognome.", want=["{1}"], never=["{2l}"]),
]
SHORT = {"Alessandro": "Ale", "Giuseppe": "Peppe", "Lorenzo": "Lollo", "Matteo": "Teo", "Elisabetta": "Betta", "Francesca": "Franci"}
TOKEN = re.compile(r"<(?:(PERSONA_\d+):)?((?:(?:NOME|COGNOME)_\d+)(?: (?:NOME|COGNOME)_\d+)*)>")
LIKE = re.compile(r"(?:PERSONA|COGNOME|NOME)[ _]?\d+|</?(?:PERSONA|COGNOME|NOME)", re.I)
SLOT = re.compile(r"\{(\d)([flrn]?)\}")


class Conversation:
    """One case with its invented people, written and read back in one shape."""

    def __init__(self, case, shape, seed):
        r = random.Random(f"{case['id']} {seed}")
        first = r.sample(sorted({n for n in words.FIRST["test"]["common"] if n.isalpha() and n not in SHORT}), case["people"])
        last = r.sample(sorted(set(words.LAST["test"])), case["people"])
        if case.get("nick"):
            first[case["nick"] - 1] = r.choice(sorted(SHORT))
        if case.get("same") == "first":
            first = [first[0]] * len(first)
        if case.get("same") == "last":
            last = [last[0]] * len(last)
        self.case, self.shape, self.people = case, shape, list(zip(first, last))
        self.tokens, self.values = {}, {}

    def forms(self, number, how):
        first, last = self.people[number - 1]
        return {"": [first, last], "r": [last, first], "f": [first], "l": [last], "n": [SHORT.get(first, first)]}[how]

    def word(self, value, surname):
        if value not in self.tokens:
            self.tokens[value] = f"{'COGNOME' if surname else 'NOME'}_{len(self.tokens) + 1}"
            self.values[self.tokens[value]] = value
        return self.tokens[value]

    def mention(self, number, how, registered):
        parts = self.forms(number, how)
        if self.shape == "clear":
            return " ".join(parts)
        if self.shape == "forms":
            return f"<{self.word(' '.join(parts), False)}>"
        tokens = [self.word(p, p == self.people[number - 1][1]) for p in parts]
        if registered and self.shape == "person" and how in ("", "r", "n"):
            return f"<PERSONA_{number}:{' '.join(tokens)}>"
        return " ".join(f"<{t}>" for t in tokens)

    def write(self, text, registered=True):
        return SLOT.sub(lambda m: self.mention(int(m[1]), m[2], registered and int(m[1]) in self.case["known"]), text)

    def messages(self):
        lines = [self.write(t, i >= self.case.get("late", 0)) for i, t in enumerate(self.case["text"])]
        rules = SHAPES[self.shape]
        system = SYSTEM + (" " + rules + COPY if rules else "")
        return [{"role": "system", "content": system}, {"role": "user", "content": "\n".join(lines) + "\n\nRichiesta: " + self.case["ask"]}]

    def plain(self, text):
        return SLOT.sub(lambda m: " ".join(self.forms(int(m[1]), m[2])), text)

    def judge(self, answer):
        """Restores the answer, then looks for the names that must and must not be there."""
        unknown = []

        def back(m):
            parts = m[2].split()
            unknown.extend(p for p in parts if p not in self.values)
            if m[1]:
                n = int(m[1].split("_")[1])
                own = [w for how in "rn" for w in self.forms(n, how)] if n in self.case["known"] else []
                unknown.extend(p for p in parts if p in self.values and self.values[p] not in own)
            return " ".join(self.values.get(p, p) for p in parts)

        text = TOKEN.sub(back, answer) if self.shape != "clear" else answer
        altered = bool(unknown) or self.shape != "clear" and bool(LIKE.search(text))
        at, right = -1, True
        for want in map(self.plain, self.case["want"]):
            found = re.search(rf"(?<!\w){re.escape(want)}(?!\w)", text[at + 1:] if self.case.get("ordered") else text, re.I)
            right &= bool(found)
            if found and self.case.get("ordered"):
                at += 1 + found.start()
        right &= not any(re.search(rf"(?<!\w){re.escape(self.plain(n))}(?!\w)", text, re.I) for n in self.case["never"])
        if self.case.get("json") and right:
            try:
                got = json.loads(re.sub(r"^```(?:json)?|```$", "", text.strip()).strip())
                right = [got.get("richiedente"), got.get("per_chi")] == [self.plain("{1}"), self.plain("{2}")]
            except (ValueError, AttributeError):
                right = False
        return text, right, altered


def request(model, messages, effort, limit):
    """Address, headers and body of one call, for the family the model belongs to."""
    if model.startswith("claude"):
        base = os.environ.get("ANTHROPIC_BASE_URL", "https://api.anthropic.com").rstrip("/")
        body = {"model": model, "max_tokens": limit, "system": messages[0]["content"], "messages": messages[1:]}
        if effort:
            body["output_config"] = {"effort": effort}
        return base + "/v1/messages", {"x-api-key": os.environ["ANTHROPIC_API_KEY"], "anthropic-version": "2023-06-01"}, body
    base = os.environ.get("OPENAI_BASE_URL", "https://api.openai.com/v1").rstrip("/")
    body = {"model": model, "max_completion_tokens": limit, "messages": messages}
    if effort:
        body["reasoning_effort"] = effort
    return base + "/chat/completions", {"Authorization": "Bearer " + os.environ["OPENAI_API_KEY"]}, body


def call(model, messages, effort=None, limit=4000):
    """The answer, the tokens in, the tokens out (reasoning included) and whether the answer was cut or refused."""
    url, head, body = request(model, messages, effort, limit)
    head["Content-Type"] = "application/json"
    for wait in (2, 5, 15, 30, None):
        try:
            with urllib.request.urlopen(urllib.request.Request(url, json.dumps(body).encode(), head), timeout=120) as r:
                data = json.load(r)
            u = data.get("usage", {})
            if model.startswith("claude"):
                text = "".join(b["text"] for b in data["content"] if b["type"] == "text")
                return text, u["input_tokens"], u["output_tokens"], data["stop_reason"] != "end_turn"
            choice = data["choices"][0]
            return choice["message"]["content"] or "", u["prompt_tokens"], u["completion_tokens"], choice["finish_reason"] != "stop"
        except urllib.error.HTTPError as e:
            if e.code not in (408, 409, 429, 500, 502, 503, 529) or wait is None:
                raise SystemExit(f"{e.code} {e.read().decode(errors='replace')[:400]}")
        except (urllib.error.URLError, TimeoutError) as e:
            if wait is None:
                raise SystemExit(f"no answer: {e}")
        time.sleep(wait)


def check():
    """A perfect answer must pass, a wrong person must fail and an altered token must be seen."""
    n = 0
    for case in CASES:
        for shape in SHAPES:
            for seed in range(20):
                c = Conversation(case, shape, seed)
                sent = c.messages()[1]["content"]
                if shape != "clear":
                    for first, last in c.people:
                        assert not re.search(rf"\b({re.escape(first)}|{re.escape(last)})\b", sent), (case["id"], shape, sent)
                good = "\n".join(c.write(w) for w in case["want"])
                if case.get("json"):
                    good = json.dumps({"richiedente": c.write("{1}"), "per_chi": c.write("{2}")})
                _, right, altered = c.judge(good)
                assert right and not altered, (case["id"], shape, good)
                assert not c.judge("Non saprei.")[1]
                for never in case["never"]:
                    assert not c.judge(good + " " + c.write(never))[1], (case["id"], shape)
                if shape != "clear":
                    for bad in ("<NOME_99>", "<NOME1>", "NOME_1", "<PERSONA_9:NOME_1>", "<PERSONA_1>"):
                        assert c.judge(bad)[2], (case["id"], shape, bad)
                n += 1
    print(f"{n} conversations checked: right answers pass, wrong people and altered tokens are seen")


def main():
    a = argparse.ArgumentParser()
    a.add_argument("model", nargs="?")
    a.add_argument("--runs", type=int, default=5)
    a.add_argument("--check", action="store_true")
    a.add_argument("--show", action="store_true")
    a.add_argument("--out", default="answers.jsonl")
    a.add_argument("--effort")
    a.add_argument("--shapes", nargs="+", choices=list(SHAPES), default=list(SHAPES))
    a.add_argument("--budget", type=float, default=1.0, help="dollars; no new call starts beyond them")
    a.add_argument("--price", type=float, nargs=2, default=(0.10, 0.50), help="dollars per million tokens, in and out")
    o = a.parse_args()
    if o.check:
        return check()
    if o.show:
        for case in CASES:
            for shape in SHAPES:
                print(f"--- {case['id']} / {shape}\n{Conversation(case, shape, 0).messages()[1]['content']}\n")
        return
    key = "ANTHROPIC_API_KEY" if (o.model or "").startswith("claude") else "OPENAI_API_KEY"
    if not o.model or not os.environ.get(key):
        a.error(f"a model and {key} are needed")
    jobs = [(case, shape, seed) for seed in range(o.runs) for case in CASES for shape in o.shapes]

    spent = [0.0]

    def one(job):
        case, shape, seed = job
        if spent[0] >= o.budget:
            return None
        c = Conversation(case, shape, seed)
        answer, tokens_in, tokens_out, cut = call(o.model, c.messages(), o.effort)
        spent[0] += (tokens_in * o.price[0] + tokens_out * o.price[1]) / 1e6
        text, right, altered = c.judge(answer)
        return dict(model=o.model, case=case["id"], shape=shape, seed=seed, right=right, altered=altered, answer=answer, restored=text,
                    want=[c.plain(w) for w in case["want"]], tokens_in=tokens_in, tokens_out=tokens_out, cut=cut)

    with ThreadPoolExecutor(8) as pool:
        rows = []
        for r in pool.map(one, jobs):
            if r is None:
                continue
            rows.append(r)
            print(f"\r{len(rows)}/{len(jobs)}", end="", file=sys.stderr)
    print(file=sys.stderr)
    Path(o.out).write_text("".join(json.dumps(r, ensure_ascii=False) + "\n" for r in rows), encoding="utf-8")
    print(f"{o.model}, {o.runs} runs: right answers\n{'':32}" + "".join(f"{s:>17}" for s in o.shapes))
    for case in CASES:
        print(f"{case['id']:32}" + "".join(f"{sum(r['right'] for r in rows if r['case'] == case['id'] and r['shape'] == s):>14}/{o.runs}" for s in o.shapes))
    for name, key in (("TOTAL right", "right"), ("answers with an altered token", "altered")):
        print(f"{name:32}" + "".join(f"{sum(r[key] for r in rows if r['shape'] == s):>17}" for s in o.shapes))
    if len(rows) < len(jobs):
        print(f"STOPPED by the budget: {len(rows)} calls of {len(jobs)}, the table is not complete")
    print(f"cut or refused answers: {sum(r['cut'] for r in rows)}; cost: ${spent[0]:.3f}")
    print(f"tokens: {sum(r['tokens_in'] for r in rows)} in, {sum(r['tokens_out'] for r in rows)} out; answers in {o.out}")


if __name__ == "__main__":
    main()
