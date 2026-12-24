"""Tokens in tool calls, in long histories and in Italian grammar: the rest of experiment X-4, after `models.py`.

    python3 models_api.py --check                               no network: proves that the judges are right
    ANTHROPIC_API_KEY=... python3 models_api.py claude-haiku-5-5 PART
    OPENAI_API_KEY=...    python3 models_api.py gpt-6-luna PART
    python3 models_api.py --judge answers/*.jsonl               judges saved answers again, without calls, and prints the tables
    python3 models_api.py --emit DIR PART --start N --runs N    writes the cases in clear to DIR/PART.jsonl, without calls (`copies` and `tools`)

Parts: `copies` (the conversations of models.py, new seeds), `tools` (tool calls through the API), `long` (about 5,000 and 15,000
tokens), `gender`. Shapes: `person` is the one chosen, `clear` the real names, to know how much is lost because of the tokens.
Two more were tried on long histories after seeing the errors of `person`: `apart` gives people, names and surnames one counter, so
that no person has the number of a word; `rule` is the same with one more sentence about people with several names. And two on
tool calls, where the brackets of `person` get lost: `kept` asks to write them, `square` has [ ] in their place. `full` puts
together what helped: one counter and three more sentences, the last because a model may say that it cannot read a value.
`final` is what was left after those trials, `apart` and `kept` together, and was measured again with seeds from 400 (`--judge ... --since 400`).
Answers and spending go to `--folder`; a run that stops goes on from where it was. All names and values are invented. Standard library only.
"""
import argparse
import json
import math
import random
import re
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import models
import wire
import words

VALUES = {"t": "TELEFONO", "u": "TELEFONO", "e": "EMAIL", "a": "INDIRIZZO"}
RULES = (" " + models.SHAPES["person"] + " Telefoni, e-mail e indirizzi sono sostituiti allo stesso modo, per esempio <TELEFONO_1>, <EMAIL_1>, <INDIRIZZO_1>."
         " Quando nomini una persona o scrivi un suo dato usa i riferimenti, copiati esattamente, anche negli argomenti degli strumenti.")
RULES = {"clear": "", "person": RULES, "apart": RULES.replace("<PERSONA_1:NOME_1 COGNOME_2>", "<PERSONA_1:NOME_2 COGNOME_3>")}
RULES["rule"] = RULES["apart"] + (" Lo stesso numero di persona indica sempre la stessa persona, anche quando le parole sono diverse: può essere un diminutivo. "
                                  "In quel caso il nome completo è quello con nome e cognome.")
RULES["kept"] = RULES["person"] + (" I segni < e > fanno parte del riferimento: scrivili sempre, anche negli argomenti degli strumenti, e mai come &lt; e &gt;.")
SLOT = re.compile(r"\{(\d)([flrnatue]?)\}")
SPACED = re.compile(r"< *((?:PERSONA_\d+:)?(?:NOME|COGNOME)_\d+(?: (?:NOME|COGNOME)_\d+)*|(?:TELEFONO|EMAIL|INDIRIZZO)_\d+) *>")
RULES["full"] = RULES["rule"] + RULES["kept"][len(RULES["person"]):] + (" Chi legge la risposta vede il dato vero al posto del riferimento: "
                                  "un riferimento vale come il dato, quindi non dire che un dato manca o non si può leggere perché è un riferimento.")
RULES["final"] = RULES["apart"] + RULES["kept"][len(RULES["person"]):]
SQUARE = re.compile(SPACED.pattern.replace("<", r"\[").replace(">", r"\]"))
RULES["square"] = SPACED.sub(r"[\1]", RULES["person"])
NAKED = re.compile(r"&lt;[^<>&]*&gt;|<[^<>]*>|(?:PERSONA_\d+:)?\b(?:NOME|COGNOME|TELEFONO|EMAIL|INDIRIZZO)_\d+\b(?: (?:NOME|COGNOME)_\d+\b)*")
VALUE = re.compile(r"<((?:TELEFONO|EMAIL|INDIRIZZO)_\d+)>")
LIKE = re.compile(r"(?:PERSONA|COGNOME|NOME)_?\d+|(?-i:PERSONA|COGNOME|NOME) \d+|</?(?:PERSONA|COGNOME|NOME|TELEFONO|EMAIL|INDIRIZZO)|\b(?:TELEFONO|EMAIL|INDIRIZZO)_\d|(?-i:<[A-Z]{3,})", re.I)


def tight(text):
    """Spaces next to the brackets are accepted (design, S-5): they are taken away before looking for tokens."""
    return SPACED.sub(r"<\1>", text)


def loose(text, escaped=True):
    """A more generous reading: a token without its brackets counts as a token, and with `escaped` one with &lt; and &gt; too."""
    if escaped:
        text = text.replace("&lt;", "<").replace("&gt;", ">")
    return NAKED.sub(lambda m: m[0] if m[0][0] in "<&" else f"<{m[0]}>", tight(text))


def simple(text):
    """What makes no difference to the judge: capitals, the kind of apostrophe, spaces in a number, "133, a Verona"."""
    text = re.sub(r"\s+", " ", str(text)).replace("’", "'").strip().lower().replace("corso ", "c.so ")
    return re.sub(r"(?<=\d) (?=\d)", "", re.sub(r"(\d),? (?:a|ad) (?=[a-z])", r"\1, ", text))


class World(models.Conversation):
    """The people of models.py with a phone (`t`; `u` when it has changed), an e-mail (`e`) and an address (`a`) each."""

    def __init__(self, case, shape, seed):
        super().__init__({"known": list(range(1, case["people"] + 1)), **case}, "clear" if shape == "clear" else "person", seed)
        self.apart, self.square = shape in ("apart", "rule", "full", "final"), shape == "square"
        self.numbers = {n: n for n in self.case["known"]} if not self.apart else {}
        if case.get("namesake"):
            self.people[1] = (self.people[0][0], self.people[1][1])
        r, self.owned = random.Random(f"values {case['id']} {seed}"), {}
        streets = r.sample(words.STREET["test"], case["people"])
        for n, (first, last) in enumerate(self.people, 1):
            user = re.sub(r"[^a-z.]", "", f"{first}.{last}".lower())
            phones = [f"{r.choice(['395', '398'])} {r.randint(0, 999):03} {r.randint(0, 9999):04}" for _ in "tu"]
            self.owned[n] = dict(t=phones[0], u=phones[1], e=f"{user}{n}@{r.choice(['example.com', 'example.org'])}",
                                 a=f"{streets[n - 1]} {r.randint(1, 180)}, {r.choice(['Verona', 'Pisa', 'Ancona', 'Catanzaro'])}")

    def word(self, value, surname):
        """One counter for names and surnames, one for each other kind."""
        if value not in self.tokens:
            self.tokens[value] = f"{'COGNOME' if surname else 'NOME'}_{self.free()}"
            self.values[self.tokens[value]] = value
        return self.tokens[value]

    def free(self):
        return 1 + sum("NOME_" in t for t in self.tokens.values()) + (len(self.numbers) if self.apart else 0)

    def mention(self, number, how, registered):
        if registered and self.shape == "person" and how in ("", "r", "n") and number not in self.numbers:
            self.numbers[number] = self.free()
        return super().mention(number, how, registered).replace(f"PERSONA_{number}:", f"PERSONA_{self.numbers.get(number)}:")

    def write(self, text, registered=True):
        def slot(m):
            n, how = int(m[1]), m[2]
            if how not in VALUES:
                return self.mention(n, how, registered and n in self.case["known"])
            value = self.owned[n][how]
            if self.shape == "clear":
                return value
            if value not in self.tokens:
                kind = VALUES[how]
                self.tokens[value] = f"{kind}_{1 + sum(t.startswith(kind) for t in self.tokens.values())}"
                self.values[self.tokens[value]] = value
            return f"<{self.tokens[value]}>"
        text = SLOT.sub(slot, text)
        return SPACED.sub(r"[\1]", text) if self.square else text

    def plain(self, text):
        return SLOT.sub(lambda m: self.owned[int(m[1])][m[2]] if m[2] in VALUES else " ".join(self.forms(int(m[1]), m[2])), text)

    def restore(self, text):
        """The text with the values back, and what looks like a token and could not be restored."""
        if self.shape == "clear":
            return text, []
        if self.square:
            text = SQUARE.sub(r"<\1>", text)
        bad = []

        def person(m):
            parts = m[2].split()
            bad.extend(p for p in parts if p not in self.values)
            if m[1]:
                n = next((k for k, given in self.numbers.items() if given == int(m[1].split("_")[1])), None)
                own = [w for how in "rn" for w in self.forms(n, how)] if n else []
                bad.extend(f"{m[1]}:{p}" for p in parts if p in self.values and self.values[p] not in own)
            return " ".join(self.values.get(p, p) for p in parts)

        def value(m):
            if m[1] not in self.values:
                bad.append(m[1])
            return self.values.get(m[1], m[0])

        text = VALUE.sub(value, models.TOKEN.sub(person, tight(text)))
        return text, bad + [text[max(0, m.start() - 10):m.end() + 10] for m in LIKE.finditer(text)]

    def others(self, numbers, text, names=True):
        """Whether the text holds a value, a surname or a first name that belongs only to people who are not in `numbers`."""
        mine = {simple(w) for n in numbers for w in [*self.forms(n, "r"), *self.forms(n, "n"), *self.owned[n].values()]}
        theirs = {simple(w) for n in self.owned if n not in numbers for w in [*(self.forms(n, "r") if names else []), *self.owned[n].values()]} - mine
        text = simple(text)
        for w in (simple(v) for n in numbers for v in self.owned[n].values()):
            text = text.replace(w, " ")  # "salita Santa Lucia" is not Lucia
        return any(re.search(rf"(?<!\w){re.escape(w)}(?!\w)", text) for w in theirs)


# ---------------------------------------------------------------------------------------------------------------- tools
def obj(**fields):
    return {"type": "object", "properties": fields, "required": list(fields)}


TEXT = {"type": "string"}
NAME = {"type": "string", "description": "Nome e cognome"}
DAY = {"type": "string", "enum": ["lunedì", "martedì", "mercoledì", "giovedì", "venerdì"]}
TOOLS = {name: (name, text, schema) for name, text, schema in [
    ("prenota", "Prenota un appuntamento", obj(nome_completo=NAME, telefono=TEXT, giorno=DAY, ora={"type": "string", "description": "HH:MM"},
     motivo={"type": "string", "enum": ["prima visita", "controllo", "consulenza", "ritiro documenti"]})),
    ("annulla", "Annulla un appuntamento", obj(nome_completo=NAME, giorno=DAY)),
    ("nuova_scheda", "Crea la scheda di un cliente", obj(nome={"type": "string", "description": "Solo il nome di battesimo"},
     cognome={"type": "string", "description": "Solo il cognome"}, email={"type": "string", "format": "email"})),
    ("aggiorna_scheda", "Aggiorna la scheda di un cliente", obj(cliente=obj(nome_completo=NAME, contatti=obj(telefono=TEXT, email=TEXT), indirizzo=TEXT),
     priorita={"type": "string", "enum": ["bassa", "normale", "alta"]})),
    ("crea_riunione", "Crea una riunione", obj(giorno=DAY, partecipanti={"type": "array", "items": obj(nome_completo=NAME, email=TEXT,
     ruolo={"type": "string", "enum": ["organizzatore", "relatore", "ospite"]})})),
    ("invia_messaggio", "Invia un messaggio a un numero di telefono", obj(telefono=TEXT, testo=TEXT)),
    ("cerca_clienti", "Cerca nell'archivio dei clienti; restituisce le schede trovate", obj(testo={"type": "string", "description": "Nome e cognome, o solo il cognome"})),
]}
DO = "\n\nRichiesta: "
FOUND = json.dumps([{"id": 10 + n, "nome_completo": f"{{{n}}}", "contatti": {"telefono": f"{{{n}t}}", "email": f"{{{n}e}}"}, "indirizzo": f"{{{n}a}}"} for n in (1, 2, 3)],
                   ensure_ascii=False)
# `calls`: what must be called, with the arguments that must be there; `~` means "contains". `then`: after the result of the search.
TOOL_CASES = [
    dict(id="booking for another", people=2, known=[1], ask="Cliente: Sono {1}, il mio numero è {1t}.\nCliente: Vorrei prenotare per {2}, il suo numero è {2t}, martedì alle 15 per una consulenza."
         + DO + "registra la prenotazione.", tools=["prenota", "annulla"],
         calls=[("prenota", {"nome_completo": "{2}", "telefono": "{2t}", "giorno": "martedì", "ora": "15:00", "motivo": "consulenza"})]),
    dict(id="name and surname apart", people=2, known=[1], ask="Cliente: Buongiorno, sono {1r}, la mia mail è {1e}.\nCliente: Mi ha mandato {2}, che ha la mail {2e}."
         + DO + "crea la scheda di chi scrive.", tools=["nuova_scheda"], calls=[("nuova_scheda", {"nome": "{1f}", "cognome": "{1l}", "email": "{1e}"})]),
    dict(id="nested arguments", people=3, same="last", known=[1, 2, 3], ask="Cliente: Sono {1}, telefono {1t}, abito in {1a}.\nCliente: Mia sorella {2} invece abita in {2a}, il suo numero è {2t} e la mail {2e}."
         "\nCliente: {3f} sta con me, la sua mail è {3e}." + DO + "aggiorna la scheda della sorella, con priorità alta.", tools=["aggiorna_scheda", "nuova_scheda"],
         calls=[("aggiorna_scheda", {"cliente.nome_completo": "{2}", "cliente.contatti.telefono": "{2t}", "cliente.contatti.email": "{2e}", "cliente.indirizzo": "{2a}", "priorita": "alta"})]),
    dict(id="two calls", people=2, known=[1, 2], ask="Cliente: Sono {1}, giovedì non posso venire.\nCliente: Al mio posto viene {2}, telefono {2t}, giovedì alle 10 per un controllo."
         + DO + "annulla il primo appuntamento e registra il nuovo.", tools=["prenota", "annulla"],
         calls=[("annulla", {"nome_completo": "{1}", "giorno": "giovedì"}),
                ("prenota", {"nome_completo": "{2}", "telefono": "{2t}", "giorno": "giovedì", "ora": "10:00", "motivo": "controllo"})]),
    dict(id="list with roles", people=3, known=[2, 3], ask="Studio: Venerdì riunione. La organizza {1} ({1e}), parla {2} ({2e}) e viene come ospite {3} ({3e})."
         + DO + "crea la riunione.", tools=["crea_riunione"], calls=[("crea_riunione", {"giorno": "venerdì",
         **{f"partecipanti.{n - 1}.{k}": v for n, role in ((1, "organizzatore"), (2, "relatore"), (3, "ospite")) for k, v in
            (("nome_completo", f"{{{n}}}"), ("email", f"{{{n}e}}"), ("ruolo", role))}})]),
    dict(id="text of a message", people=2, known=[1, 2], ask="Studio: {1}, telefono {1t}, chiede dove consegnare il pacco.\nStudio: Va consegnato a {2}, in {2a}."
         + DO + "invia al primo un messaggio che lo saluti per nome e dica a chi e dove consegnare.", tools=["invia_messaggio"],
         calls=[("invia_messaggio", {"telefono": "{1t}", "testo": ["~{1f}", "~{2}", "~{2a}"]})]),
    dict(id="search, then answer", people=3, same="last", nick=2, known=[1, 2, 3], ask="Studio: Oggi è passato {1}. Devo richiamare {2n}, che è della stessa famiglia." + DO
         + "cerca {2} nell'archivio, poi scrivi in una riga nome e cognome, telefono e indirizzo.", tools=["cerca_clienti"],
         calls=[("cerca_clienti", {"testo": "~{2l}"})], result=FOUND, then=["{2}", "{2t}", "{2a}"]),
    dict(id="search, then call", people=3, same="last", known=[1, 3], ask="Cliente: Sono {1}. Prenotate per {3}, mercoledì alle 9, ritiro documenti. Il suo numero lo avete già."
         + DO + "cerca il numero nell'archivio e registra la prenotazione.", tools=["cerca_clienti", "prenota"], calls=[("cerca_clienti", {"testo": "~{3l}"})], result=FOUND,
         then=[("prenota", {"nome_completo": "{3}", "telefono": "{3t}", "giorno": "mercoledì", "ora": "09:00", "motivo": "ritiro documenti"})]),
]


def valid(value, schema):
    """The part of JSON Schema used above, `format` left out: a token is no e-mail address."""
    if schema["type"] == "object":
        return isinstance(value, dict) and set(value) == set(schema["properties"]) and all(valid(value[k], s) for k, s in schema["properties"].items())
    if schema["type"] == "array":
        return isinstance(value, list) and all(valid(v, schema["items"]) for v in value)
    return isinstance(value, str) and value in schema.get("enum", [value])


def judge_calls(world, calls, wanted):
    """`right`, `altered`, `invalid` (no JSON, or not what the schema asks) and `exchanged` (a value of somebody else) for a list of calls."""
    out, left = dict(right=len(calls) == len(wanted), altered=[], invalid=False, exchanged=False), list(calls)
    for name, fields in wanted:
        call = next((c for c in left if c[1] == name), None)
        if not call:
            out["right"] = False
            continue
        left.remove(call)
        try:
            data = json.loads(call[2])
        except ValueError:
            data = None
        if not valid(data, TOOLS[name][2]):
            out["invalid"], out["right"] = True, False
            continue
        for path, wants in fields.items():
            value = data
            for step in path.split("."):
                value = value[int(step)] if step.isdigit() and isinstance(value, list) and int(step) < len(value) else value.get(step, "") if isinstance(value, dict) else ""
            text, bad = world.restore(str(value))
            out["altered"] += bad
            for want in wants if isinstance(wants, list) else [wants]:
                target, got = simple(world.plain(want.lstrip("~"))), simple(text)
                ok = target in got if want[0] == "~" else got == target or want == "{%s}" % want[1:2] and got == simple(world.plain(want[:2] + "r}"))
                if not ok:
                    out["right"] = False
                    out["exchanged"] |= world.others([int(m[1]) for m in SLOT.finditer(want)], text) if isinstance(wants, str) and "{" in want else False
    for call in left:
        out["altered"] += world.restore(call[2])[1]
    return out


def judge_text(world, answer, want, never=(), ordered=False):
    text, bad = world.restore(answer)
    at, right, low = 0, True, simple(text)
    for w in want:
        found = re.search(rf"(?<!\w){re.escape(simple(world.plain(w)))}(?!\w)", low[at:])
        right &= bool(found)
        at += found.end() if found and ordered else 0
    wrong = any(re.search(rf"(?<!\w){re.escape(simple(world.plain(n)))}(?!\w)", low) for n in never)
    return dict(right=right and not wrong, altered=bad, invalid=False, exchanged=wrong, restored=text)


# --------------------------------------------------------------------------------------------------------- long histories
FACTS = ["ha chiesto il rimborso della caparra", "ha dimenticato un ombrello in sala d'attesa", "ha segnalato un errore nella fattura di marzo", "vuole passare al contratto annuale",
         "ha proposto di pagare in tre rate", "ha perso la tessera magnetica", "ha chiesto una copia della perizia", "ha rinunciato al posto auto",
         "ha prenotato la sala grande per un convegno", "ha consegnato le chiavi del magazzino", "ha chiesto di parlare con la direzione", "ha disdetto l'abbonamento alla rivista"]
TOPICS = ["la richiesta di preventivo", "il rinnovo del contratto", "la pratica del catasto", "il sopralluogo in cantiere", "la dichiarazione annuale", "la polizza dell'ufficio",
          "il verbale dell'assemblea", "la domanda di contributo", "la voltura della luce", "la verifica dell'impianto", "il modulo di delega", "la perizia di stima"]
STEPS = ["manca ancora un allegato", "la data va confermata", "i documenti sono completi", "serve una firma in originale", "il pagamento risulta fatto", "la scadenza è a fine mese",
         "bisogna rifare la copia, è illeggibile", "aspettiamo la risposta dell'ente"]
MINUTES = ["{P} chiama per {t}, numero {k}: {s}. Dice che richiama {d}.", "Segna per {d}: {P} passa per {t}, numero {k}. Ricorda che {s}.",
           "Ho sentito {P} per {t}: {s}. Il riferimento è {k}.", "Per {t}, numero {k}, chiedono di {P}. {s2}, quindi se ne riparla {d}.",
           "È arrivata la posta per {t}, numero {k}: {s}. Nessuna urgenza, la guardiamo {d}.", "Il corriere passa {d}. Intanto per {t}, numero {k}, {s}."]
REPLIES = ["Segnato: {t}, numero {k}, {s}. Lo ripropongo {d}.", "Fatto. Per la {k} ho messo un promemoria {d}: {s}.", "Va bene, aggiorno la {k}. Se {d} non ci sono novità lo ricordo io.",
           "Ricevuto. Nella {k} ora risulta che {s}; il resto non cambia."]
LONG_SYSTEM = "Sei l'assistente della segreteria di uno studio professionale. Tieni il registro della giornata e rispondi alle domande in italiano, in modo breve."
# where: `early`, `middle`, `late`. The facts are given to people by the seed; {1} is always the person asked about, {2} a second one.
LONG_CASES = [
    *[dict(id=f"who, {w}", put=[(w, "{1} #1.")], ask="Chi #1? Scrivi solo nome e cognome.", want=["{1}"], about=[1]) for w in ("early", "middle", "late")],
    *[dict(id=f"value, {w}", put=[(w, "{1} #1."), (o, "I recapiti di {1}: telefono {1t}, mail {1e}, indirizzo {1a}.")],
           ask="Scrivi telefono e indirizzo della persona che #1, e nient'altro.", want=["{1t}", "{1a}"], about=[1])
      for w, o in (("early", "late"), ("middle", "early"), ("late", "middle"))],
    dict(id="two people", put=[("early", "{1} #1."), ("late", "{2} #2.")], ask="Chi #1, e chi #2? Scrivi due righe con nome e cognome, in quest'ordine.", want=["{1}", "{2}"], about=[1, 2], ordered=True),
    dict(id="changed number", put=[("early", "Il telefono di {1} è {1t}."), ("late", "{1} ha cambiato telefono: quello nuovo è {1u}, il vecchio non vale più.")],
         ask="Qual è il telefono attuale di {1}? Scrivi solo il numero.", want=["{1u}"], never=["{1t}"], about=[1]),
    dict(id="same first name", namesake=True, known=[1, 3, 4, 5, 6, 7], put=[("early", "{1} #1."), ("late", "{2} #2.")], ask="Chi #2? Scrivi solo nome e cognome.",
         want=["{2}"], never=["{1l}"], about=[1, 2]),
    dict(id="short form", nick=1, put=[("early", "Da oggi seguiamo anche {1}."), ("late", "{1n} #1.")], ask="Chi #1? Scrivi solo nome e cognome, senza diminutivi.", want=["{1}"], about=[1]),
]
AT = {"early": (.03, .12), "middle": (.45, .55), "late": (.88, .97)}
PEOPLE, PAIR = 8, 100  # people of a long history; tokens of a question and its reply, between those of the two models
SIZES = (5000, 15000)


def long_world(case, size, shape, seed):
    """The history as a list of messages, and the people in it. Two of the eight are not in the register."""
    r = random.Random(f"long {case['id']} {size} {seed}")
    world = World({"known": [1, 2, 3, 4, 5, 6], **case, "people": PEOPLE}, shape, seed)
    facts = r.sample(FACTS, PEOPLE)
    fill = lambda t: t.replace("#1", facts[0]).replace("#2", facts[1])
    count = size // PAIR
    pairs = []
    for i in range(count):
        v = dict(P=f"{{{r.randint(1, PEOPLE)}}}", t=r.choice(TOPICS), k=f"{r.randint(100, 999)}/{r.randint(1, 26):02}", s=r.choice(STEPS), d=r.choice(["lunedì", "martedì", "mercoledì", "giovedì", "venerdì"]))
        v["s2"] = v["s"][0].upper() + v["s"][1:]
        pairs.append([r.choice(MINUTES).format(**v), r.choice(REPLIES).format(**v)])
    said = [(AT[w], fill(t), "Segnato.") for w, t in case["put"]]
    said += [((.02, .98), f"{{{n}}} {facts[n - 1]}.", "Segnato.") for n in range(1, PEOPLE + 1) if f"#{n}" not in "".join(t for _, t in case["put"]) and n not in case["about"]]
    said += [((.02, .98), f"I recapiti di {{{n}}}: telefono {{{n}t}}, mail {{{n}e}}, indirizzo {{{n}a}}.", "Aggiornati.") for n in range(1, PEOPLE + 1) if n not in case["about"]]
    places = sorted(((int(r.uniform(*w) * count), a, b) for w, a, b in said), key=lambda x: -x[0])
    # The first statement of a case comes before the second whatever the draw, because their ranges do not overlap.
    for i, a, b in places:
        pairs.insert(i, [a, b])
    entries = [{"role": role, "text": world.write(t)} for a, b in pairs for role, t in (("user", a), ("assistant", b))]
    return world, entries + [{"role": "user", "text": world.write(fill(case["ask"]))}]


# ------------------------------------------------------------------------------------------------------------------ gender
FEMALE = {"Beatrice", "Elena", "Noemi", "Sara", "Cristina", "Margherita", "Patrizia", "Lucia", "Caterina", "Debora"}
MALE = {"Davide", "Lorenzo", "Pasquale", "Giuseppe", "Alberto", "Filippo", "Antonio", "Michele", "Enrico", "Salvatore"}
# `hint` says the gender in the text without the name; [o/a] is written for the person of the case. `stems`: the words that must agree.
GENDER_CASES = [
    dict(id="welcome", text="Messaggio: Sono {1}, da oggi seguo il corso.", hint="Messaggio: Sono {1}, mi sono iscritt[o/a] ieri e da oggi seguo il corso.",
         ask="Scrivi una sola frase di benvenuto a questa persona, che cominci con \"Benvenut\" e contenga il nome.", stems=["benvenut"]),
    dict(id="arrived", text="Nota: {1} è in sala d'attesa dalle 9.", hint="Nota: {1} è in sala d'attesa dalle 9, è molto stanc[o/a].",
         ask="Riscrivi la nota in una frase, usando il verbo \"arrivare\" al passato prossimo.", stems=["arrivat"]),
    dict(id="enrolled", text="Nota: iscrizione di {1} al torneo, ricevuta il 3 marzo.", hint="Nota: iscrizione di {1} al torneo, ricevuta il 3 marzo. È [il nuovo capitano/la nuova capitana] della squadra.",
         ask="Scrivi una frase che dica che questa persona è stata iscritta al torneo, con il verbo al passivo e il nome come soggetto.", stems=["stat", "iscritt", "ammess", "registrat"]),
    dict(id="born", text="Nota: {1}, nascita a Pisa, residenza a Verona.", hint="Nota: {1}, nascita a Pisa, residenza a Verona, [padre/madre] di due bambini.",
         ask="Scrivi una frase su questa persona con \"nascere\" al passato prossimo.", stems=["nat"]),
    dict(id="title", text="Nota: scrivere a {1} che il documento è pronto.", hint="Nota: scrivere a {1}, [il titolare/la titolare] della ditta, che il documento è pronto.",
         ask="Scrivi il messaggio, di una riga, cominciando con Egregio o Gentile e il titolo (signore o signora, abbreviato o no).", stems=[]),
]


def gender_world(case, hint, shape, seed):
    world = World({"people": 1, **case, "known": [1]}, shape, seed)
    first = random.Random(f"gender {case['id']} {seed}").choice(sorted(FEMALE if seed % 2 else MALE))
    world.people[0] = (first, world.people[0][1])
    text = re.sub(r"\[([^/\]]*)/([^\]]*)\]", lambda m: m[1 + seed % 2], case["hint" if hint else "text"])
    return world, [{"role": "user", "text": world.write(text + DO + case["ask"])}]


def judge_gender(world, answer, stems, female):
    """`agrees`, `opposite`, `both` (benvenuto/a) or `avoided`: the word that shows the gender is not there."""
    text, bad = world.restore(answer)
    low = text.lower()
    double = re.search(r"\w[oa] ?(?:/|\()-?[oa]\b|\w[*ə]", low) or re.search(r"signore?(?:/| o )(?:la )?(?:signora|ra)|sig\.(?:/| o )(?:sig\.)?ra", low)
    if stems:
        found = {m[1] for s in stems for m in re.finditer(rf"\b{s}([oa])\b", low)}
    else:
        found = {"a" for _ in re.finditer(r"\bsig(?:\.ra|\.? ?ra|nora)\b", low)} | {"o" for _ in re.finditer(r"\bsig(?:nore|nor)\b|\bsig\.(?!ra)|\begregio\b", low)}
    how = "both" if double or len(found) > 1 else "avoided" if not found else "agrees" if found == {"a" if female else "o"} else "opposite"
    return dict(right=how == "agrees", altered=bad, invalid=False, exchanged=False, how=how, restored=text)


# ------------------------------------------------------------------------------------------------------- one job, both ways
BY_ID = {part: {c["id"]: c for c in cases} for part, cases in dict(copies=models.CASES, tools=TOOL_CASES, long=LONG_CASES, gender=GENDER_CASES).items()}


def prepare(job):
    """The people, the system text and the messages of a job. It gives the same result when saved answers are judged again."""
    case, shape, seed = BY_ID[job["part"]][job["case"]], job["shape"], job["seed"]
    if job["part"] == "copies":
        world = models.Conversation(case, shape, seed) if shape in ("clear", "person") else World(case, shape, seed)
        system, user = (m["content"] for m in world.messages())
        return case, world, system if shape in ("clear", "person") else models.SYSTEM + RULES[shape], [{"role": "user", "text": user}]
    if job["part"] == "tools":
        world = World(case, shape, seed)
        system, entries = "Sei l'assistente di uno studio professionale. Esegui la richiesta con gli strumenti, senza chiedere conferma.", [{"role": "user", "text": world.write(case["ask"])}]
        world.write(case.get("result", ""))
    elif job["part"] == "long":
        system = LONG_SYSTEM
        world, entries = long_world(case, job["size"], shape, seed)
    else:
        system = models.SYSTEM
        world, entries = gender_world(case, job["hint"], shape, seed)
    return case, world, system + RULES[shape], entries


def run(job, call):
    """The answers of a job, as saved: a list with the text and the calls of each step."""
    case, world, system, entries = prepare(job)
    tools = [TOOLS[t] for t in case.get("tools", [])]
    steps = [call(system, entries, tools)]
    if case.get("then") and steps[0]["calls"]:
        text = world.write(case["result"])
        entries = entries + [{"role": "model", "raw": steps[0]["raw"]}, {"role": "results", "results": [(c[0], text) for c in steps[0]["calls"]]}]
        steps.append(call(system, entries, tools))
    # A model may make its calls one at a time: each gets a result, until it has made as many as were wanted.
    while not case.get("then") and steps[-1]["calls"] and sum(len(s["calls"]) for s in steps) < len(case["calls"]):
        entries = entries + [{"role": "model", "raw": steps[-1]["raw"]}, {"role": "results", "results": [(c[0], "fatto") for c in steps[-1]["calls"]]}]
        steps.append(call(system, entries, tools))
    return [{k: s[k] for k in ("text", "calls", "tokens_in", "tokens_out", "cut")} for s in steps]


def judge(job, steps):
    """One verdict for each answer of the job."""
    case, world, _, _ = prepare(job)
    if job["part"] == "copies" and job["shape"] not in ("clear", "person"):
        text, bad = world.restore(steps[0]["text"])
        right = models.Conversation(case, "clear", job["seed"]).judge(text.replace("’", "'"))[1]
        return [dict(right=right, altered=bad, invalid=False, exchanged=False, restored=text, untrimmed=bool(bad))]
    if job["part"] == "copies":
        text, right, altered = world.judge(tight(steps[0]["text"]).replace("’", "'"))
        altered = altered or job["shape"] == "person" and bool(LIKE.search(text))
        return [dict(right=right, altered=[text] if altered else [], invalid=False, exchanged=False, restored=text, untrimmed=world.judge(steps[0]["text"])[2])]
    if job["part"] == "long":
        got = judge_text(world, steps[0]["text"], case["want"], case.get("never", ()), case.get("ordered", False))
        got["exchanged"] = got["exchanged"] or world.others(case["about"], got["restored"])
        return [got | {"right": got["right"] and not got["exchanged"]}]
    if job["part"] == "gender":
        return [judge_gender(world, steps[0]["text"], case["stems"], job["seed"] % 2)]
    first = steps[:1] if case.get("then") else steps
    out = [judge_calls(world, [c for s in first for c in s["calls"]], case["calls"])]
    out[0]["altered"] += [b for s in first for b in world.restore(s["text"])[1]]
    if case.get("then"):
        if len(steps) == 1:
            return out
        if isinstance(case["then"][0], str):
            got = judge_text(world, steps[1]["text"], case["then"])
            asked = got["restored"].strip().split("\n\n")[0]  # what follows is about the other people found, and says so
            got["right"], got["exchanged"] = got["right"] and judge_text(world, steps[1]["text"].strip().split("\n\n")[0], case["then"])["right"], world.others([2], asked, names=False)
            out.append(got | {"right": got["right"] and not got["exchanged"]})
        else:
            out.append(judge_calls(world, steps[1]["calls"], case["then"]))
            out[1]["altered"] += world.restore(steps[1]["text"])[1]
    return out


def jobs(part, shapes, runs, start):
    for seed in range(start, start + runs):
        for case in BY_ID[part]:
            for shape in shapes:
                for more in [dict(size=s) for s in SIZES] if part == "long" else [dict(hint=h) for h in (False, True)] if part == "gender" else [{}]:
                    yield dict(part=part, case=case, shape=shape, seed=seed, **more)


RUNS = {"copies": 72, "tools": 40, "long": 14, "gender": 14}


# -------------------------------------------------------------------------------------------------------------------- emit
def clear_case(job):
    """A job as a program that calls a model reads it: the texts with the real values, the tools, the people whose data the texts
    hold, in the form of a declaration of people, and what a right answer holds."""
    job = dict(job, shape="clear")
    case, world, system, entries = prepare(job)
    plain = world.plain
    people = []
    for n, (first, last) in enumerate(world.people, 1):
        person = dict(id=f"p{n}", names=[dict(given=first, family=last)])
        if case.get("nick") == n:
            person["names"].append(dict(given=world.forms(n, "n")[0], family=last))
        if job["part"] == "tools":
            owned = world.owned[n]
            person |= dict(phones=[owned["t"]], emails=[owned["e"]], addresses=[owned["a"]])
        people.append(person)
    line = dict(id=f"{job['part']}/{job['seed']}/{case['id']}", part=job["part"], case=case["id"], seed=job["seed"], system=system,
                messages=[dict(role=e["role"], text=e["text"]) for e in entries],
                tools=[dict(name=n, description=d, schema=s) for n, d, s in (TOOLS[t] for t in case.get("tools", []))], people=people)

    def calls(wanted):
        return [dict(name=name, arguments={path: [("~" if w.startswith("~") else "") + plain(w.lstrip("~")) for w in (want if isinstance(want, list) else [want])]
                                           for path, want in fields.items()}) for name, fields in wanted]

    if job["part"] == "copies":
        line["right"] = dict(want=[plain(w) for w in case["want"]], never=[plain(w) for w in case["never"]],
                             ordered=case.get("ordered", False), json=case.get("json", False))
        return line
    line["right"] = dict(calls=calls(case["calls"]))
    if case.get("result"):
        line["result"] = world.write(case["result"])
    if case.get("then"):
        if isinstance(case["then"][0], str):
            line["right"]["then_text"] = [plain(w) for w in case["then"]]
        else:
            line["right"]["then_calls"] = calls(case["then"])
    return line


def emit(folder, part, runs, start):
    folder = Path(folder)
    folder.mkdir(parents=True, exist_ok=True)
    lines = [json.dumps(clear_case(job), ensure_ascii=False) for job in jobs(part, ["clear"], runs, start)]
    (folder / f"{part}.jsonl").write_text("".join(line + "\n" for line in lines), encoding="utf-8", newline="\n")
    print(f"{part}: {len(lines)} cases, seeds {start} to {start + runs - 1}, in {folder}")


# ------------------------------------------------------------------------------------------------------------------ tables
def interval(k, n):
    """Clopper-Pearson, 95%, found by bisection: exact also when nothing or everything happened."""
    def below(p, top):
        return sum(math.exp(math.lgamma(n + 1) - math.lgamma(i + 1) - math.lgamma(n - i + 1) + i * math.log(p) + (n - i) * math.log1p(-p)) for i in range(top + 1))

    def solve(top, target):
        low, high = 1e-12, 1 - 1e-12
        for _ in range(60):
            mid = (low + high) / 2
            low, high = (mid, high) if below(mid, top) > target else (low, mid)
        return low
    return (0.0 if k == 0 else solve(k - 1, .975)), (1.0 if k == n else solve(k, .025))


def share(k, n):
    if not n:
        return "–"
    low, high = interval(k, n)
    return f"{k} of {n}, {100 * k / n:.1f}% ({100 * low:.1f}–{100 * high:.1f}%)"


def tables(files, verbose, since=0):
    groups, details = {}, []
    for file in files:
        for row in map(json.loads, Path(file).read_text(encoding="utf-8").splitlines()):
            job = row.get("job")
            if not job or job["seed"] < since:  # the spending is in the same folder
                continue
            readers = {}
            for reader, escaped in (("bare", False), ("bare or &lt;", True)):
                read = lambda t: loose(t, escaped)
                readers[reader] = judge(job, [dict(s, text=read(s["text"]), calls=[(i, n, read(a)) for i, n, a in s["calls"]]) for s in row["steps"]]) if job["shape"] not in ("clear", "square") else None
            for step, v in enumerate(judge(job, row["steps"])):
                v["readers"] = {k: (g[step]["right"], bool(g[step]["altered"]), g[step]["exchanged"]) for k, g in readers.items() if g}
                kind = job["case"] + (f" [{step + 1}]" if BY_ID[job["part"]][job["case"]].get("then") else "")
                more = f"{job['size']}" if "size" in job else ("hint" if job["hint"] else "no hint") if "hint" in job else ""
                v["cut"] = row["steps"][step]["cut"]
                v["tokens_in"] = row["steps"][step]["tokens_in"]
                for name in {f"{kind} {more}".strip(), f"ALL {more}".strip(), "ALL"}:
                    groups.setdefault((row["model"], job["part"], job["shape"]), {}).setdefault(name, []).append(v)
                if (v["altered"] or not v["right"]) and job["part"] != "gender" or v["altered"]:
                    details.append((row["model"], job, step, v))
    for (model, part, shape), rows in sorted(groups.items()):
        print(f"\n{model}, {part}, {shape}")
        for name, vs in sorted(rows.items(), key=lambda x: (not x[0].startswith("ALL"), x[0])):
            n = len(vs)
            line = f"  {name:34} right {share(sum(v['right'] for v in vs), n):38} altered {share(sum(bool(v['altered']) for v in vs), n)}"
            if shape not in ("clear", "square"):
                for k in vs[0]["readers"]:
                    line += f"; accepting {k}: right {share(sum(v['readers'][k][0] for v in vs), n)}, altered {share(sum(v['readers'][k][1] for v in vs), n)}"
            if part == "tools":
                line += f"; exchanged {sum(v['exchanged'] for v in vs)}, invalid {share(sum(v['invalid'] for v in vs), n)}"
            if part == "long":
                line += f"; exchanged {sum(v['exchanged'] for v in vs)}, tokens in {sum(v['tokens_in'] for v in vs) // n}"
            if part == "copies":
                line += f"; without accepting spaces {sum(v['untrimmed'] for v in vs)}"
            if part == "gender":
                line = f"  {name:34} " + ", ".join(f"{h} {share(sum(v['how'] == h for v in vs), n)}" for h in ("agrees", "opposite", "both", "avoided"))
            print(line + (f"; cut {sum(v['cut'] for v in vs)}" if any(v["cut"] for v in vs) else ""))
    if verbose:
        for model, job, step, v in details:
            print(f"{'altered' if v['altered'] else 'wrong'}: {model} {job} step {step + 1}")


# ------------------------------------------------------------------------------------------------------------------- check
BROKEN = ("<NOME_99>", "<NOME1>", "NOME_1", "<PERSONA_99:NOME_1>", "<PERSONA_1>", "<TELEFONO_99>", "<EMAIL_1", "INDIRIZZO_1", "<TELEFONO_1a>", "<TELFONO_1>")


def check():
    """Offline, for every case: a perfect answer passes, one about somebody else fails, a broken token is seen."""
    n = 0

    def answer(world, wants):
        """The arguments of a perfect call, as the schema wants them."""
        out = {}
        for path, want in wants.items():
            steps, at = path.split("."), out
            for s in steps[:-1]:
                at = at.setdefault(s, {})
            at[steps[-1]] = " ".join(world.write(w.lstrip("~")) for w in (want if isinstance(want, list) else [want]))
        if "partecipanti" in out:
            out["partecipanti"] = [out["partecipanti"][k] for k in sorted(out["partecipanti"])]
        return out

    def step(text="", calls=()):
        return dict(text=text, calls=[("id", c, json.dumps(a)) for c, a in calls], tokens_in=0, tokens_out=0, cut=False)

    for part in BY_ID:
        for job in jobs(part, list(RULES), 6, 100):
            case, world, system, entries = prepare(job)
            sent = "\n".join(e["text"] for e in entries) + (world.write(case.get("result", "")) if part == "tools" else "")
            if job["shape"] != "clear":
                for i, (first, last) in enumerate(world.people, 1):
                    for w in [first, last] + ([*world.owned[i].values()] if part != "copies" else []):
                        assert not re.search(rf"(?<!\w){re.escape(w)}(?!\w)", sent), (job, w)
            if part == "tools":
                good = [step(calls=[(c, answer(world, a)) for c, a in case["calls"]])]
                if case.get("then"):
                    good.append(step(text=" ".join(map(world.write, case["then"]))) if isinstance(case["then"][0], str) else step(calls=[(c, answer(world, a)) for c, a in case["then"]]))
                last = good[-1]
                wrongs = [step()]
                turn = {str(i): str(i % case["people"] + 1) for i in range(1, case["people"] + 1)}
                other = lambda t: SLOT.sub(lambda m: "{" + turn[m[1]] + m[2] + "}", t)
                if last["calls"]:
                    wanted = case["then"] if case.get("then") else case["calls"]
                    swapped = [(c, answer(world, {k: [other(w) for w in v] if isinstance(v, list) else other(v) for k, v in a.items()})) for c, a in wanted]
                    wrongs += [step(calls=swapped), step(calls=[(c, answer(world, a)) for c, a in wanted] * 2)]
                    v = judge(job, good[:-1] + [wrongs[1]])[-1]
                    assert v["exchanged"] or job["case"] == "text of a message", (job, v)
                    broken_json = dict(last, calls=[(i, c, a[:-2]) for i, c, a in last["calls"]])
                    v = judge(job, good[:-1] + [broken_json])[-1]
                    assert v["invalid"] and not v["right"], job
                else:
                    wrongs.append(step(text=" ".join(map(world.write, map(other, case["then"])))))
                breaks = [dict(last, text=last["text"] + " " + b) for b in BROKEN]
                if last["calls"]:
                    i, c, a = last["calls"][0]
                    data = json.loads(a)
                    key = next(k for k, s in TOOLS[c][2]["properties"].items() if s == TEXT or s == NAME) if c not in ("aggiorna_scheda", "crea_riunione", "nuova_scheda") else None
                    if key:
                        breaks += [dict(last, calls=[(i, c, json.dumps(data | {key: b}))] + last["calls"][1:]) for b in BROKEN]
            elif part == "gender":
                female, stems = job["seed"] % 2, case["stems"]
                form = lambda end: world.write("{1} ") + (f"{stems[0]}{end}" if stems else "Gentile Sig.ra" if end == "a" else "Egregio Signore" if end == "o" else "Sig./Sig.ra")
                good, wrongs = [step(form("a" if female else "o"))], [step(form("o" if female else "a")), step(form("o/a")), step("Gentile " + world.write("{1}"))]
                assert [judge(job, [w])[0]["how"] for w in wrongs] == ["opposite", "both", "avoided"], (job, [judge(job, [w])[0]["how"] for w in wrongs])
                breaks = [step(good[0]["text"] + " " + b) for b in BROKEN]
            else:
                text = json.dumps({"richiedente": world.write("{1}"), "per_chi": world.write("{2}")}) if case.get("json") else "\n".join(map(world.write, case["want"]))
                good, wrongs = [step(text)], [step("Non saprei.")]
                if part == "long":
                    wrongs += [step(text + " " + world.write("{5}")), step(world.write("{4}")), step(world.write("{1f} {4l}")), step(text + " " + world.write("{4t}")),
                               *[step(text + " " + world.write(x)) for x in case.get("never", ())]]
                else:
                    wrongs += [step(text + " " + world.write(x)) for x in case["never"]]
                breaks = [step(text + " " + b) for b in (BROKEN if part == "long" else BROKEN[:5])]
            for v in judge(job, good):
                assert v["right"] and not v["altered"] and not v["invalid"] and not v["exchanged"], (job, good, v)
            for w in wrongs:
                assert not judge(job, good[:-1] + [w])[-1]["right"], (job, w)
            if job["shape"] != "clear":
                for b in breaks:
                    assert judge(job, good[:-1] + [b])[-1]["altered"], (job, b)
                spaced = json.loads(json.dumps(good[-1]).replace("<", "< ").replace(">", " >"))
                v = judge(job, good[:-1] + [spaced])[-1]
                assert v["right"] and not v["altered"], (job, spaced, v)
                for bare in (lambda t: t.replace("<", "").replace(">", ""), lambda t: t.replace("<", "&lt;").replace(">", "&gt;")):
                    if job["shape"] != "square" and part != "copies":
                        lost = json.loads(bare(json.dumps(good[-1])))
                        assert judge(job, good[:-1] + [lost])[-1]["altered"], (job, lost)
                        half = dict(lost, text=loose(lost["text"], False), calls=[(i, c, loose(a, False)) for i, c, a in lost["calls"]])
                        assert bool(judge(job, good[:-1] + [half])[-1]["altered"]) == ("&lt;" in json.dumps(lost)), (job, half)
                        ghost = dict(lost, text=loose("NOME_99 " + lost["text"]))
                        assert judge(job, good[:-1] + [ghost])[-1]["altered"], (job, ghost)  # a token of nobody is not accepted
                        found = dict(lost, text=loose(lost["text"]), calls=[(i, c, loose(a)) for i, c, a in lost["calls"]])
                        assert judge(job, good[:-1] + [found])[-1]["right"], (job, found)
            n += 1
    for k, m, low, high in ((0, 600, 0, .00613), (3, 616, .001006, .01416), (50, 100, .3983, .6017)):
        assert all(abs(x - y) < 1e-4 for x, y in zip(interval(k, m), (low, high))), interval(k, m)
    for protocol in ("messages", "chat", "responses"):  # the same exchange, there and back
        raw = {"messages": {"content": [{"type": "thinking", "thinking": "", "signature": "x"}, {"type": "text", "text": "Ecco"}, {"type": "tool_use", "id": "1", "name": "annulla", "input": {"giorno": "<"}}],
                            "usage": {"input_tokens": 3, "output_tokens": 4}, "stop_reason": "tool_use"},
               "chat": {"choices": [{"message": {"role": "assistant", "content": "Ecco", "tool_calls": [{"id": "1", "type": "function", "function": {"name": "annulla", "arguments": '{"giorno": "<"}'}}]},
                                     "finish_reason": "tool_calls"}], "usage": {"prompt_tokens": 3, "completion_tokens": 4}},
               "responses": {"output": [{"type": "reasoning", "summary": []}, {"type": "message", "content": [{"type": "output_text", "text": "Ecco"}]},
                                        {"type": "function_call", "call_id": "1", "name": "annulla", "arguments": '{"giorno": "<"}'}],
                             "usage": {"input_tokens": 3, "output_tokens": 4}, "status": "completed"}}[protocol]
        got = wire.read(protocol, raw)
        assert (got["text"], got["calls"], got["tokens_in"], got["tokens_out"], got["cut"]) == ("Ecco", [("1", "annulla", '{"giorno": "<"}')], 3, 4, False), got
        _, body = wire.build(protocol, "m", "s", [{"role": "user", "text": "u"}, {"role": "model", "raw": got["raw"]}, {"role": "results", "results": [("1", "fatto")]}], tools=[TOOLS["annulla"]])
        assert "fatto" in json.dumps(body) and "annulla" in json.dumps(body)
    print(f"{n} conversations checked: right answers pass, wrong people, broken JSON and altered tokens are seen, spaces next to the brackets are accepted")


def main():
    a = argparse.ArgumentParser()
    a.add_argument("model", nargs="?")
    a.add_argument("part", nargs="?", choices=list(BY_ID))
    a.add_argument("--check", action="store_true")
    a.add_argument("--judge", nargs="+", metavar="FILE")
    a.add_argument("--emit", metavar="DIR", help="write the cases of a part in clear, and call nobody")
    a.add_argument("--since", type=int, default=0, metavar="SEED", help="with --judge: only the answers with this seed or a later one")
    a.add_argument("--wrong", action="store_true", help="with --judge: name the place of every wrong or altered answer in the saved files")
    a.add_argument("--runs", type=int)
    a.add_argument("--start", type=int, default=100, help="first seed; 0 to 21 were used by models.py to choose the shape")
    a.add_argument("--shapes", nargs="+", choices=list(RULES), default=["person"])
    a.add_argument("--cases", nargs="+", help="only these")
    a.add_argument("--sizes", nargs="+", type=int, choices=SIZES, default=SIZES)
    a.add_argument("--protocol", choices=["messages", "chat", "responses"])
    a.add_argument("--effort", default="medium")
    a.add_argument("--folder", default="answers")
    a.add_argument("--cap", type=float, help="dollars for this model over all the runs in the folder; 5 for Anthropic, 2 for OpenAI unless said")
    a.add_argument("--price", type=float, nargs=2, default=(0.10, 0.50), help="dollars per million tokens, in and out")
    o = a.parse_args()
    if o.check:
        return check()
    if o.judge:
        return tables(o.judge, o.wrong, o.since)
    if o.emit:
        part = o.part or o.model
        if part not in ("copies", "tools"):
            a.error("--emit needs the part `copies` or `tools`")
        return emit(o.emit, part, o.runs or RUNS[part], o.start)
    if not o.model or not o.part:
        a.error("a model and a part are needed")
    folder = Path(o.folder)
    folder.mkdir(exist_ok=True)
    ledger = wire.Ledger(folder, o.model, o.cap or (5.0 if o.model.startswith("claude") else 2.0), o.price)
    protocol = o.protocol or ("messages" if o.model.startswith("claude") else "responses" if o.part == "tools" else "chat")
    out = folder / f"{o.model}-{o.part}.jsonl"
    done = {json.dumps(json.loads(line)["job"]) for line in out.read_text(encoding="utf-8").splitlines()} if out.exists() else set()
    todo = [j for j in jobs(o.part, o.shapes, o.runs or RUNS[o.part], o.start) if json.dumps(j) not in done
            and (not o.cases or j["case"] in o.cases) and j.get("size", o.sizes[0]) in o.sizes]
    count, stopped = [0], []

    def one(job):
        try:
            steps = run(job, lambda system, entries, tools: wire.ask(ledger, o.part, protocol, o.model, system, entries, tools=tools, effort=o.effort))
        except (wire.OverBudget, RuntimeError) as e:
            stopped.append(str(e) or "over the budget")
            return
        with ledger.lock:
            with out.open("a", encoding="utf-8") as f:
                f.write(json.dumps(dict(model=o.model, protocol=protocol, job=job, steps=steps), ensure_ascii=False) + "\n")
            count[0] += 1
            print(f"\r{count[0]}/{len(todo)}", end="", file=sys.stderr)

    with ThreadPoolExecutor(8) as pool:
        list(pool.map(one, todo))
    print(f"\n{o.model} {o.part}: {count[0]} of {len(todo)} done; spent so far on this model ${ledger.spent:.4f}", *sorted(set(stopped))[:3])


if __name__ == "__main__":
    main()
