"""Builds the measurement texts of every kind: python3 build.py [output folder].

One file for each language-country pair and half. The output holds invented passwords, keys, card numbers and IBANs:
it is never written inside the repository. The format of a line is described in README.md.
"""

import json
import os
import re
import sys
from collections import Counter
from pathlib import Path

from values import DRAWN, MONTHS, Source, plain

HERE = Path(__file__).resolve().parent
PAIRS = ("it-IT", "en-GB", "en-US", "fr-FR", "de-DE", "es-ES")
HALVES = ("choose", "measure")
KINDS = (
    "person",
    "address",
    "place",
    "email",
    "phone",
    "card",
    "bank_account",
    "tax_code",
    "vat",
    "identity_document",
    "birth_date",
    "date",
    "organization",
    "account",
    "secret",
    "network_address",
    "url",
    "coordinates",
    "vehicle",
)
ABSENT = {("en-US", "vat")}  # the United States have no VAT and no VAT number
# Values of each kind in messages, in structured text and in mixed text; long texts come on top
MESSAGES, STRUCTURED, MIXED, LONG = 128, 58, 26, 16
CUSTOMER = (
    "person",
    "address",
    "place",
    "email",
    "phone",
    "card",
    "bank_account",
    "tax_code",
    "vat",
    "identity_document",
    "birth_date",
    "date",
    "organization",
    "vehicle",
)
SYSTEM = ("account", "secret", "network_address", "url", "coordinates", "email", "date", "vehicle")
# Sentences of the names-and-addresses corpus used as harmless text, without the ones that hold a brand, a place or a
# date: those are values here
NOT_HARMLESS = re.compile(
    r"\b(Bialetti|Vespa|Excel|Esselunga|Candy|Geox|Kindle|Teams|Panda|Spid|Nutella|Coop|Folletto|Epson|Dyson|Moncler|Bimby|Punto "
    r"consuma|PowerPoint|Zoom|Poste|Saiwa|Tesco|Henry|Ford|Alexa|Marmite|Fitbit|Sainsbury's|Vax|Ninja|North Face|Corsa|Monzo|"
    r"Jaffa|Harry Potter|Thermomix|Leclerc|Rowenta|Clio|Orange|Decathlon|Carrefour|Moulinex|Twingo|La Poste|Saint Michel|Toulouse|"
    r"Aldi|Miele|Golf|Fritzbox|Fritz|Hertha|Rewe|Vorwerk|Bosch|Wolfskin|Sparkassen|Leibniz|Mercadona|Roomba|Movistar|Ibiza|Nocilla|"
    r"Correos|Zara|Cecotec|Mercedes|mercedes|Japan|14 juillet|12 de octubre|barone rampante|galletas María|Black Friday|El Gordo)\b"
)
NOT_AMERICAN = re.compile(
    r"\b(quid|bank holiday|Boxing Day|chemist|till|hoover|windscreen|fit note|wellies|pounds|lollipop|jab|"
    r"colour|cellar|tariff|car park|cashier|bin|bins|cheers|instalments|gran's|coeliac|petrol|catch-up)\b",
    re.I,
)
KEYS = {
    "choose": {
        "person": "customer_name",
        "address": "address",
        "place": "city",
        "email": "email",
        "phone": "phone",
        "card": "card_number",
        "bank_account": "bank_account",
        "tax_code": "tax_id",
        "vat": "vat_number",
        "identity_document": "document_number",
        "birth_date": "birth_date",
        "date": "due_date",
        "organization": "company",
        "account": "username",
        "secret": "password",
        "network_address": "ip",
        "url": "website",
        "coordinates": "position",
        "vehicle": "plate",
    },
    "measure": {
        "person": "fullName",
        "address": "shippingAddress",
        "place": "town",
        "email": "contactEmail",
        "phone": "mobile",
        "card": "pan",
        "bank_account": "payoutAccount",
        "tax_code": "fiscalCode",
        "vat": "vatId",
        "identity_document": "idDocument",
        "birth_date": "dob",
        "date": "deliveredOn",
        "organization": "employer",
        "account": "login",
        "secret": "credential",
        "network_address": "sourceAddress",
        "url": "homepage",
        "coordinates": "geo",
        "vehicle": "vehicleId",
    },
}
LOGS = {
    "choose": """
{stamp} INFO  auth login ok user={account:username} ip={network_address:ipv4} request={h:uuid}
{stamp} WARN  auth 3 failed attempts for {account:username} from {network_address:ipv4}
{stamp} INFO  mail sent to {email} in {h:qty} ms
{stamp} ERROR http GET {url} returned 502 after {h:qty} ms
{stamp} DEBUG config password={secret:password} host={network_address:ipv4}
{stamp} INFO  dhcp lease {network_address:ipv4} to {network_address:mac}
{stamp} INFO  payment order={h:order} card={card} amount={h:amount}
{stamp} INFO  tracker vehicle={vehicle:plate} position={coordinates}
{stamp} DEBUG headers Authorization: Bearer {secret:api_key}
{stamp} INFO  worker build {h:version} commit {h:hash} started
""",
    "measure": """
{network_address:ipv4} - {account:username} [{clf}] "GET /orders/{h:order} HTTP/1.1" 200 {h:qty}
{syslog} gw sshd[{h:qty}]: Failed password for {account:username} from {network_address:ipv4} port {h:qty}
{syslog} gw postfix: to=<{email}>, relay={network_address:ipv4}, status=sent
{syslog} gw app: webhook {url} answered 500
{syslog} gw app: api_key={secret:api_key} client={network_address:ipv4}
{syslog} gw dhcpd: DHCPACK on {network_address:ipv4} to {network_address:mac}
{iso} refund queued account={bank_account} order={h:order}
{iso} fleet {vehicle} at {coordinates}
{iso} env DB_PASSWORD={secret:password} release={h:version}
{iso} trace {h:uuid} closed in {h:qty} ms
""",
}
# Codes that are at the same time a value of another kind: found as either, they are found
ALSO = {"nif": ["identity_document"], "dni": ["tax_code"], "nie": ["tax_code"], "ssn": ["identity_document"]}
SLOT = re.compile(r"\{(\w+)(?::(\w+))?\}")
ARTICLE = re.compile(r"^(il|lo|la|le|el|der|die|das) |^l'", re.I)


def read_texts(lang, half):
    """texts/<lang>.txt: `## half`, `@section [pair]`, then one text a line (`name = a|b` in words and fields)."""
    out, here, section = {}, None, None
    for line in (HERE / "texts" / f"{lang}.txt").read_text(encoding="utf-8").splitlines():
        if line.startswith("## "):
            here = line[3:]
        elif line.startswith("@"):
            section = line[1:]
        elif line and here == half:
            if section.split()[0] in ("words", "fields"):
                key, _, values = line.partition(" = ")
                out.setdefault(section, {})[key] = values.split("|")
            else:
                out.setdefault(section, []).append(line)
    return out


class Builder:
    def __init__(self, pair, half):
        self.pair, self.half = pair, half
        self.lang, self.country = pair.split("-")
        self.texts = read_texts(self.lang, half)
        self.words = self.texts.get("words " + pair) or self.texts["words"]
        self.fields = self.texts["fields"]
        self.s = Source(pair, half, self.texts)
        self.r = self.s.r
        self.kinds = [k for k in KINDS if (pair, k) not in ABSENT]
        self.rows, self.seen, self.counts = [], set(), Counter()

    # A text is a list of segments: a string, ("value", label, Value, tags) or ("harmless", category, text)

    def fill(self, template, kind=None, code=None):
        """Segments of a template. {W} announces the code and {V} is a value of it, for the kind asked."""
        tags = []
        if template.startswith("~"):
            template, tags = template[1:], ["bare"]
        if kind and not code and re.search(r"\{[WV]\}", template):
            code = self.s.code_of(kind) if kind in self.s.codes else None
        out, at = [], 0
        for m in SLOT.finditer(template):
            out.append(template[at : m.start()])
            at = m.end()
            what, sub = m.groups()
            if what == "W":
                out.append(self.r.choice(self.words[code]))
            elif what == "h":
                out.append(("harmless", sub, self.s.harmless(sub)))
            elif what == "o":
                label, value = self.s.optional(sub)
                out.append(("value", label, value, []))
            elif what in ("stamp", "iso", "syslog", "clf"):
                out += self.stamp(what)
            else:
                label = {"V": kind, "G": "person", "S": "person", "P": "person", "A": "address"}.get(what, what)
                value = self.s.value(what if what in "GSPA" else label, code if what == "V" else sub)
                out.append(("value", label, value, tags))
        out.append(template[at:])
        return [x for x in out if x]

    def stamp(self, form):
        """Date and time of a log line. The date is a value of code `timestamp`; the time is harmless."""
        d = self.s.day(2024, 2027)
        time = f"{self.r.randint(0, 23):02}:{self.r.randint(0, 59):02}:{self.r.randint(0, 59):02}"
        month = MONTHS["en"].split()[d.month - 1][:3]
        text = {
            "stamp": f"{d}",
            "iso": f"{d}T{time}Z",
            "syslog": f"{month} {d.day:2}",
            "clf": f"{d.day:02}/{month}/{d.year}",
        }[form]
        value = ("value", "date", self.s.one(text, "timestamp", ["written:" + form]), [])
        return (
            [value]
            if form == "iso"
            else [value, ":" if form == "clf" else " ", ("harmless", "time", time)]
            + ([" +0100"] if form == "clf" else [])
        )

    @staticmethod
    def restyle(text, style, label=None):
        if label in ("secret", "url", "account", "network_address"):  # nobody retypes these in another case
            return text
        if style == "lower":
            return text.lower()
        if style == "upper":
            return text.upper()
        if style == "no-accents":
            for a, b in (("ä", "ae"), ("ö", "oe"), ("ü", "ue"), ("Ä", "Ae"), ("Ö", "Oe"), ("Ü", "Ue"), ("ß", "ss")):
                text = text.replace(a, b)
            keep = {"°": "\0", "\u00a0": "\1", "€": "\2", "£": "\3"}
            for a, b in keep.items():
                text = text.replace(a, b)
            text = plain(text)
            for a, b in keep.items():
                text = text.replace(b, a)
        return text

    def add(self, segments, form, tags=(), styles=(58, 27, 5, 10), inside=()):
        """Writes the text in one style and records where every value went. False if the text is there already."""
        style = self.r.choices(("as-written", "lower", "upper", "no-accents"), styles)[0]
        whole = "".join(
            x if isinstance(x, str) else x[2] if x[0] == "harmless" else "".join(p for p, _ in x[2].pieces)
            for x in segments
        )
        if style == "no-accents" and self.restyle(whole, style) == whole:
            style = "as-written"
        text, entities, harmless = "", [], []
        for x in segments:
            start = len(text)
            if isinstance(x, str):
                text += self.restyle(x, style)
            elif x[0] == "harmless":
                text += self.restyle(x[2], style)
                harmless.append({"start": start, "end": len(text), "category": x[1]})
            else:
                _, label, value, more = x
                parts = []
                for piece, part in value.pieces:
                    at = len(text)
                    text += self.restyle(piece, style, label)
                    if part:
                        parts.append({"start": at, "end": len(text), "part": part})
                e = {
                    "start": start,
                    "end": len(text),
                    "label": label,
                    "code": value.code,
                    "value": text[start:],
                    "tags": value.tags + list(more) + list(inside),
                }
                if value.code in ALSO:
                    e["also"] = ALSO[value.code]
                if parts:
                    e["parts"] = parts
                if value.optional:
                    e["optional"] = True
                entities.append(e)
        if text in self.seen:
            return False
        self.seen.add(text)
        for e in entities:
            if e["start"] == 0:
                e["tags"].append("at-start")
            if e["end"] == len(text):
                e["tags"].append("at-end")
            if e["code"] != "timestamp" and not e.get("optional"):
                self.counts[form, e["label"]] += 1
        row = {
            "lang": self.lang,
            "country": self.country,
            "form": form,
            "style": style,
            "text": text,
            "entities": entities,
            "harmless": harmless,
        }
        self.rows.append(row | ({"tags": list(tags)} if tags else {}))
        return True

    # --- messages -----------------------------------------------------------------------------------------------------

    def sentence(self, kind, i=None):
        """One message about a kind: its own templates, or the ones that announce a code by its name."""
        material = {"person": "person", "address": "address"}.get(kind)
        own = self.s.material[material] if material else self.texts.get(kind, [])
        announced = (
            self.texts["code"]
            if kind in ("tax_code", "vat", "identity_document", "bank_account", "card", "phone", "vehicle")
            else []
        )
        both = own + (announced if not own else announced[::2])
        return self.fill(both[i % len(both)] if i is not None else self.r.choice(both), kind)

    @staticmethod
    def stop(segments):
        """What goes between two sentences: no second full stop after a question."""
        return " " if isinstance(segments[-1], str) and segments[-1].rstrip()[-1:] in tuple(".?!") else ". "

    def aside(self):
        return self.fill(self.r.choice(self.texts["harm"]))

    def messages(self):
        for kind in self.kinds:
            for i in range(6):  # several values of the same kind, one after the other
                named = i < 3 and kind in self.s.codes  # half of the lists of codes say what the codes are
                self.add(
                    self.fill(("{W}: " if named else "~") + self.texts["list"][i % 3], kind),
                    "conversation",
                    ["side-by-side"],
                    inside=["side-by-side"],
                )
            i = 0
            while self.counts["conversation", kind] < MESSAGES:
                text = self.sentence(kind, i)
                if self.r.random() < 0.14:
                    text = self.r.choice((text + [self.stop(text)] + self.aside(), self.aside() + [", "] + text))
                self.add(text, "conversation")
                i += 1

    # --- structured text ----------------------------------------------------------------------------------------------

    def field(self, kind, sound=lambda text: True, code=None):
        """(label, value segment) of a field."""
        while True:
            value = self.s.value(kind, code, table=True)
            text = "".join(p for p, _ in value.pieces)
            if sound(text):
                break
        names = (
            self.fields.get(value.code) or self.fields.get(kind) or [ARTICLE.sub("", w) for w in self.words[value.code]]
        )
        name = self.r.choice(names)
        return name[0].upper() + name[1:], kind, ("value", kind, value, [])

    def harmless_field(self):
        what = self.r.choice(("order", "invoice", "amount", "version", "qty", "ticket", "product", "time", "status"))
        text = self.s.harmless(what)
        return self.r.choice(self.fields[what]), what, ("harmless", what, text)

    def record(self, form, n, sound=lambda text: True):
        """Fields of one record: the kinds that are behind, and some harmless ones."""
        group = self.r.choice((CUSTOMER, CUSTOMER, SYSTEM))
        kinds = [k for k in group if k in self.kinds]
        kinds.sort(key=lambda k: self.counts[form, k] + self.r.random() * 12)
        out = []
        for kind in kinds[:n]:
            f = self.field(kind, sound)
            if kind == "bank_account" and f[2][2].code == "account_number" and self.r.random() < 0.5:
                what, name = ("sort_code", "Sort code") if self.country == "GB" else ("routing", "Routing number")
                out.append((name, what, ("value", "bank_account", self.s.optional(what)[1], [])))
            out.append(f)
        for _ in range(self.r.randint(1, 3)):
            f = self.harmless_field()
            if f[1] not in [x[1] for x in out]:
                out.insert(self.r.randint(0, len(out)), f)
        return out

    @staticmethod
    def joined(items, sep):
        out = []
        for i, item in enumerate(items):
            out += ([sep] if i else []) + item
        return out

    def lines(self, fields):
        sep = self.r.choice({"choose": (": ", ": ", ":", "\t"), "measure": (" = ", ": ", " - ", ":  ")}[self.half])
        bullet = self.r.choice({"choose": ("", "", "- "), "measure": ("", "* ", "  ")}[self.half])
        return self.joined([[bullet + name + sep, value] for name, _, value in fields], "\n")

    def json(self, fields):
        local = self.r.random() < 0.5
        key = lambda name, what: (
            re.sub(r"[^a-z0-9]+", "_", plain(name).lower()).strip("_") if local else KEYS[self.half].get(what, what)
        )
        number = lambda x: x[0] == "harmless" and re.fullmatch(r"[1-9]\d*", x[2])
        items = [
            [f'"{key(name, what)}": ' + ("" if number(value) else '"'), value] + ([] if number(value) else ['"'])
            for name, what, value in fields
        ]
        if self.half == "choose":
            return ["{"] + self.joined(items, ", ") + ["}"]
        return ['{\n  "data": {\n    '] + self.joined(items, ",\n    ") + ["\n  }\n}"]

    def table(self, form):
        kinds = sorted(
            (k for k in self.r.choice((CUSTOMER, CUSTOMER, SYSTEM)) if k in self.kinds),
            key=lambda k: self.counts[form, k] + self.r.random() * 12,
        )[: self.r.randint(2, 4)]
        sound = lambda text: not re.search(r"[;|\t\n]", text)
        rows, extra = [], self.harmless_field()
        # A column holds one code only, except names, places and the like, which have one label for all
        first = [self.field(k, sound) for k in kinds]
        codes = [
            f[2][2].code if f[1] in self.s.codes or f[1] in ("account", "secret", "network_address") else None
            for f in first
        ]
        for i in range(self.r.randint(2, 5)):
            rows.append(
                (first if not i else [self.field(k, sound, c) for k, c in zip(kinds, codes)])
                + [(extra[0], extra[1], ("harmless", extra[1], self.s.harmless(extra[1])))]
            )
        head = [f[0] for f in rows[0]]
        body = [[[f[2]] for f in row] for row in rows]
        if self.half == "choose":
            sep = self.r.choice((";", ";", "\t"))
            return self.joined([[sep.join(head)]] + [self.joined(row, sep) for row in body], "\n")
        return self.joined(
            [["| " + " | ".join(head) + " |"], ["|" + "---|" * len(head)]]
            + [["| "] + self.joined(row, " | ") + [" |"] for row in body],
            "\n",
        )

    def log(self):
        lines = LOGS[self.half].strip().split("\n")
        return self.joined([self.fill(self.r.choice(lines)) for _ in range(self.r.randint(2, 5))], "\n")

    def fragment(self, form):
        shape = self.r.choices(("lines", "json", "table", "log"), (36, 26, 26, 12))[0]
        if shape == "table":
            return self.table(form), shape
        if shape == "log":
            return self.log(), shape
        sound = (lambda text: not set(text) & set('"\\')) if shape == "json" else (lambda text: True)
        return getattr(self, shape)(self.record(form, self.r.randint(3, 6), sound)), shape

    def structured(self):
        while any(self.counts["structured", k] < STRUCTURED for k in self.kinds):
            text, shape = self.fragment("structured")
            self.add(text, "structured", ["shape-" + shape], styles=(86, 4, 8, 2))

    # --- mixed and long texts -----------------------------------------------------------------------------------------

    def signature(self):
        value = lambda kind, v=None: ("value", kind, v or self.s.value(kind), ["signature"])
        rows = [
            [value("person", self.s.person())],
            [value("organization")],
            [value("address", self.s.address(lines=True))],
            ["Tel. ", value("phone")],
            [value("email")],
            [value("url")],
        ]
        return self.joined([row for i, row in enumerate(rows) if not i or self.r.random() < 0.7], "\n")

    def mixed(self):
        while any(self.counts["mixed", k] < MIXED for k in self.kinds):
            text = self.fill(self.r.choice(self.texts["open"])) + ["\n"]
            shape = "signature"
            if self.r.random() < 0.7:
                body, shape = self.fragment("mixed")
                text += body + ["\n"]
            else:
                behind = min(self.kinds, key=lambda k: self.counts["mixed", k] + self.r.random() * 5)
                text += self.sentence(behind) + ["\n"]
            text += [self.r.choice(self.texts["close"])]
            if shape == "signature" or self.r.random() < 0.25:
                text += ["\n"] + self.signature()
            self.add(text, "mixed", ["shape-" + shape], styles=(72, 16, 4, 8))

    def harmless_sentences(self):
        m = self.s.material
        return [
            s
            for s in m["plain"] + m["trap"]
            if not NOT_HARMLESS.search(s) and not (self.country == "US" and NOT_AMERICAN.search(s))
        ]

    def long(self):
        """Over 2,000 characters: chat transcripts and long messages, with a value every three sentences or so."""
        calm = self.harmless_sentences()
        for i in range(LONG):
            chat, text, size, out = i % 4 == 0, [], 0, []
            people = [self.s.person("G") for _ in range(3)]
            goal = self.r.randint(2300, 4400)
            while size < goal:
                behind = min(self.kinds, key=lambda k: self.counts["conversation", k] + self.r.random() * 40)
                say = (
                    self.sentence(behind)
                    if self.r.random() < 0.36
                    else [self.r.choice(calm)] if self.r.random() < 0.75 else self.aside()
                )
                if chat:
                    time = ("harmless", "time", f"{9 + len(out) // 12:02}:{len(out) * 5 % 60:02}")
                    say = ["[", time, "] ", ("value", "person", self.r.choice(people), ["speaker"]), ": "] + say
                out.append(say)
                size += sum(len(x) if isinstance(x, str) else len(x[2]) if x[0] == "harmless" else 14 for x in say) + 1
            for j, say in enumerate(out):
                text += ([] if not j else ["\n"] if chat or j % 6 == 0 else [self.stop(out[j - 1])]) + say
            self.add(
                text, "conversation", ["long", "chat" if chat else "prose"], styles=(70, 22, 0, 8), inside=["in-long"]
            )

    def negative(self):
        for s in self.harmless_sentences():
            self.add([s], "conversation", ["negative"], styles=(55, 38, 3, 4))
        for template in self.texts["harm"] * 5:
            self.add(self.fill(template), "conversation", ["negative", "numbers"])
        for _ in range(30):
            fields = {f[1]: f for f in (self.harmless_field() for _ in range(self.r.randint(3, 7)))}
            self.add(
                self.r.choice((self.lines, self.json))(list(fields.values())),
                "structured",
                ["negative", "numbers"],
                styles=(86, 4, 8, 2),
            )

    def build(self):
        self.messages()
        self.structured()
        self.mixed()
        self.long()
        self.negative()
        self.r.shuffle(self.rows)
        return [{"id": f"{self.pair}-{self.half}-{i:04}", **row} for i, row in enumerate(self.rows)]


def main(target):
    if HERE.parents[2] in [target, *target.parents]:
        sys.exit("the texts hold invented secrets: give a folder outside the repository")
    target.mkdir(parents=True, exist_ok=True)
    for pair in PAIRS:
        for half in HALVES:
            rows = Builder(pair, half).build()
            with open(target / f"{pair}-{half}.jsonl", "w", encoding="utf-8", newline="\n") as f:
                f.writelines(json.dumps(row, ensure_ascii=False) + "\n" for row in rows)
            print(f"{pair}-{half}: {len(rows)} texts, {sum(len(r['entities']) for r in rows)} values")
    names = sorted({key[:2] for key in DRAWN})
    drawn = [{"pair": p, "code": c, "kept": DRAWN[p, c, True], "dropped": DRAWN[p, c, False]} for p, c in names]
    (target / "drawn.json").write_text(json.dumps(drawn, indent=1) + "\n")


if __name__ == "__main__":
    main(Path(sys.argv[1] if len(sys.argv) > 1 else os.environ.get("KINDS_OUT", "/tmp/pandokos-kinds")).resolve())
