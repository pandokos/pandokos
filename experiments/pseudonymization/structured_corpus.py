"""Builds the corpus of the structured kinds (e-mail, phone, tax code, IBAN, card, VAT number): the README,
"Structured kinds". Standard library only, fixed seeds.

    python3 structured_corpus.py            writes the five files of corpus/ and the three copies of the product
    python3 structured_corpus.py --check    writes nothing: fails unless those files hold exactly these bytes
"""
import gzip
import hashlib
import json
import random
import re
import sys
from collections import Counter
from pathlib import Path

sys.dont_write_bytecode = True
import generate as g
import structured_holdout as h
import words as w

HERE = Path(__file__).resolve().parent
TESTDATA = HERE.parents[1] / "internal/modules/pseudonymization/detect/testdata"
KINDS = ["email", "phone", "tax_code", "iban", "card", "vat"]
CHECKED = ["tax_code", "iban", "card", "vat"]
PROTECTED = ["tax_code", "iban"]  # with one character wrong they are values still
NEAR_MISSES = ["wrong_tax_code", "wrong_iban"]  # the categories of negative texts that hold such a one
ROWS = [("alone", 10), ("sentence", 30), ("variation", 20), ("case", 10), ("punctuation", 10), ("json", 10), ("label", 10)]

# The first set: sentences, labels and keys of the two tuning parts.
SENTENCES = {
    "email": [
        "la mia mail è {v} scrivetemi lì", "mandate la conferma a {v} per favore", "l'indirizzo corretto è {v} non quello di prima",
        "ho ricevuto tutto su {v} grazie", "potete usare {v} per le comunicazioni", "vi ho scritto da {v} stamattina",
        "rispondete a {v} appena possibile", "aggiornate la scheda con {v} quando riuscite", "la password arriva a {v} in pochi minuti",
        "mettete in copia {v} nella risposta", "il biglietto è stato inviato a {v} ieri", "non ricevo più nulla su {v} da giorni",
    ],
    "phone": [
        "chiamatemi al {v} dopo le sei", "il mio numero è {v} salvatelo", "scrivete su whatsapp a {v} quando potete",
        "potete sentire mia moglie al {v} se non rispondo", "ho cambiato numero, ora è {v} e basta", "per la consegna avvisate {v} dieci minuti prima",
        "il telefono di casa non va, usate {v} intanto", "lascio {v} per ogni evenienza", "richiamate {v} in giornata per favore",
        "mi ha risposto il {v} ma era occupato", "segnatevi {v} come contatto principale", "domani sono reperibile al {v} tutto il giorno",
    ],
    "tax_code": [
        "il mio codice fiscale è {v} come da tessera", "ecco il codice {v} per la prenotazione", "registrate {v} nella scheda paziente",
        "serve {v} per la ricevuta sanitaria", "ho indicato {v} nella domanda online", "controllate se {v} è corretto",
        "la fattura deve riportare {v} in alto", "vi mando {v} per l'iscrizione", "il caf mi ha chiesto {v} di nuovo",
        "il contratto è intestato a {v} dal mese scorso", "usate {v} per la detrazione", "la tessera riporta {v} sul retro",
    ],
    "iban": [
        "fate il bonifico su {v} con causale affitto", "il mio IBAN è {v} intestato a me", "accreditate il rimborso su {v} grazie",
        "ho pagato su {v} tre giorni fa", "le spese vanno versate su {v} entro venerdì", "la quota si paga su {v} oppure in segreteria",
        "vi giro {v} del conto nuovo", "il vecchio conto era {v} ma è chiuso", "domiciliate le bollette su {v} da subito",
        "controllate {v} prima di inviare", "lo storno arriva su {v} in pochi giorni", "indicate {v} nel modulo di rimborso",
    ],
    "card": [
        "ho pagato con la carta {v} ieri sera", "la carta {v} è stata clonata", "bloccate {v} per favore",
        "l'addebito risulta sulla {v} due volte", "per il deposito usate {v} come l'altra volta", "non riesco a registrare {v} sull'app",
        "il rimborso torna su {v} entro pochi giorni", "vi detto il numero {v} e la scadenza dopo", "ho smarrito {v} in negozio",
        "la prenotazione è garantita da {v} fino a domani", "il sito rifiuta {v} senza motivo", "salvate {v} per il prossimo ordine",
    ],
    "vat": [
        "la nostra partita IVA è {v} per la fattura", "emettete il documento con {v} indicata", "il numero da inserire è {v} nel campo fiscale",
        "vi confermo {v} come da visura", "il fornitore ha comunicato {v} per telefono", "la ricevuta deve avere {v} in intestazione",
        "ho controllato {v} sul sito dell'agenzia", "aggiungete {v} all'anagrafica", "il preventivo riporta {v} a piè pagina",
        "per la fattura elettronica serve {v} e il codice destinatario", "la posizione {v} risulta attiva", "scrivo qui {v} così non si perde",
    ],
}
LABELS = {
    "email": ["mailto", "email", "mail"], "phone": ["tel", "cell", "telefono"], "tax_code": ["CF", "C.F.", "codfisc"],
    "iban": ["IBAN", "Iban", "iban"], "card": ["carta", "card", "PAN"], "vat": ["PIVA", "P.IVA", "VAT"],
}
KEYS = {
    "email": ["email", "mail", "reply_to"], "phone": ["phone", "telefono", "mobile"], "tax_code": ["cf", "codiceFiscale", "tax_code"],
    "iban": ["iban", "conto", "account_iban"], "card": ["card", "carta", "card_number"], "vat": ["piva", "partitaIva", "vat"],
}
NOTES = ["cliente \"abituale\"", "prima riga\nseconda riga", "perché sì", "da fare:\tsubito", "cartella C:\\dati"]
NOTE_KEY = "nota"
NEGATIVES = {
    "order_number": ["il mio ordine è il {v} e non è arrivato", "fattura {v} da controllare", "la spedizione {v} è ferma", "ticket {v} ancora aperto", "codice cliente {v} sulla bolletta", "ricevuta {v} allegata"],
    "date": ["l'appuntamento è il {v} alle porte", "sono passato il {v} senza trovare nessuno", "la scadenza è {v} per tutti", "il pacco del {v} manca"],
    "time": ["passo alle {v} se va bene", "il corso dura {v} in tutto", "orario {v} dal lunedì", "la chiamata è durata {v} circa"],
    "amount": ["devo pagare {v} entro il mese", "il preventivo è di {v} tutto incluso", "ho versato {v} di acconto", "il fatturato è {v} quest'anno"],
    "postcode": ["la sede è a {v} {town} in centro", "vivo a {town}, {v}, da poco", "codice postale {v} per {town}", "consegna in zona {v} {town}"],
    "wrong_tax_code": ["ho digitato {v} ma manca qualcosa", "il codice {v} risulta errato", "controllate {v} perché non va", "forse è {v} ma non sono sicuro"],
    "wrong_vat": ["il codice {v} non viene accettato", "ho letto {v} ma è sbagliato", "la voce {v} è da rifare", "compare {v} nel campo sbagliato"],
    "wrong_card": ["il codice {v} non funziona alla cassa", "ho inserito {v} ma dice errore", "la serie {v} è incompleta", "sul foglio c'è {v} cancellato"],
    "wrong_iban": ["il codice {v} viene rifiutato", "la banca dice che {v} non esiste", "ho ricopiato {v} con un errore", "nel messaggio c'è {v} sbagliato"],
    "other_shapes": ["mi trovate come {v} sul canale", "ho la versione {v} installata", "il registro segna {v} come inizio", "l'identificativo è {v} nel sistema"],
}
TOWNS = ["Trento", "Bari", "Modena", "Udine", "Salerno", "Varese", "Foggia", "Lucca"]
PUNCTUATION = [("", "."), ("", ","), ("(", ")"), ("[", "]"), ('"', '"'), ("'", "'"), ("«", "»"), ("<", ">"), ("", ";"), ("", "?"), ("", "!")]

# Networks as (prefix, lengths). The prefixes are those of published test card numbers (the README says where).
CARDS = [("424242", (13, 16, 19)), ("400005", (16,)), ("555555", (16,)), ("222300", (16,)), ("510510", (16,)), ("378282", (15,)),
         ("371449", (15,)), ("362272", (14,)), ("601111", (16, 17, 18, 19)), ("356600", (16, 17, 18, 19)), ("620000", (16, 17, 18, 19))]
OFFICES = [*range(1, 101), 120, 121, 888, 999]
NAMES, SURNAMES = w.FIRST["tuning"]["common"], w.LAST["tuning"]

R = random.Random(0)  # set for each part by seed()


def seed(number):
    global R
    R = g.R = random.Random(number)


def luhn(digits):
    total = sum(sum(divmod(int(d) * (1 + i % 2), 10)) for i, d in enumerate(reversed(digits)))
    return total % 10 == 0


def vat_check(body):
    """The eleventh digit of an Italian VAT number for the first ten."""
    total = sum(int(d) if i % 2 == 0 else sum(divmod(2 * int(d), 10)) for i, d in enumerate(body))
    return str(-total % 10)


def tax_check(code):
    """True when the sixteenth character of a tax code is right, by the table of generate.tax_code."""
    odd = dict(zip("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ", [1, 0, 5, 7, 9, 13, 15, 17, 19, 21, 1, 0, 5, 7, 9, 13, 15, 17, 19, 21, 2, 4, 18, 20, 11, 3, 6, 8, 12, 14, 16, 10, 22, 25, 24, 23]))
    total = sum(odd[c] if i % 2 == 0 else (int(c) if c.isdigit() else ord(c) - 65) for i, c in enumerate(code[:15]))
    return code[15] == chr(65 + total % 26)


def iban_check(code):
    return int("".join(str(int(c, 36)) for c in code[4:] + code[:4])) % 97 == 1


def email():
    first, last = g.ascii_letters(R.choice(NAMES)).lower(), g.ascii_letters(R.choice(SURNAMES)).lower()
    user = first + R.choice([".", "_", ""]) + last + R.choice(["", "", str(R.randint(1, 99))])
    return f"{user}@{R.choice(['example.com', 'example.org', 'example.net'])}"


def email_variation():
    user, domain = email().split("@")
    first = g.ascii_letters(R.choice(NAMES)).lower()
    user = R.choice([f"{first}.{user}", f"{user}+{R.choice(['ordini', 'fatture', 'casa'])}", f"{user}.{R.randint(1960, 2005)}", f"{user}-{first}"])
    return f"{user}@{R.choice(['', 'posta.', 'mail.', 'uffici.sede.'])}{domain}"


def phone():
    """The ten digits of a mobile number with a prefix of generate.phone."""
    digits = re.sub(r"\D", "", g.phone())
    return digits.removeprefix("0039") if len(digits) == 14 else digits[-10:]


def tax_code():
    return g.tax_code(R.choice(NAMES), R.choice(SURNAMES))


def iban():
    return g.iban().replace(" ", "")


def card():
    length = R.randint(13, 19)
    prefix = R.choice([p for p, lengths in CARDS if length in lengths])
    body = prefix + "".join(R.choice("0123456789") for _ in range(length - len(prefix) - 1))
    return next(body + d for d in "0123456789" if luhn(body + d))


def vat():
    body = R.choice("234567") + f"{R.randint(0, 999999):06}" + f"{R.choice(OFFICES):03}"
    return body + vat_check(body)


MAKE = {"email": email, "phone": phone, "tax_code": tax_code, "iban": iban, "card": card, "vat": vat}


def groups(kind, value):
    """The groups in which a value of the kind is usually written."""
    if kind == "phone":
        return [value[:3], value[3:6], value[6:]]
    if kind == "tax_code":
        return [value[:3], value[3:6], value[6:11], value[11:]]
    if kind == "card" and len(value) in (14, 15):
        return [value[:4], value[4:10], value[10:]]
    return [value[i:i + 4] for i in range(0, len(value), 4)]


PHONE_FORMS = ["+39{p}{n}", "+39 {p} {a} {b}", "{p} {a} {b}", "{p}/{n}", "{p}-{n}", "0039{p}{n}", "{p}.{a}.{b}", "+39 ({p}) {a} {b}"]


# A space that does not break, a narrow one, a tab, and a line break inside a value written in groups. The first
# draw had them in the measure part alone; the patterns missed them there, so the tuning part now holds them too.
MORE_PHONE_FORMS = ["{p}\u00a0{a}\u00a0{b}", "{p}\u202f{a}\u202f{b}", "{p}\t{a}\t{b}", "{p} {a}\n{b}"]
MORE_SEPARATORS = ["\u00a0", "\u202f", "\t", "\n"]


def variation(kind, value, i, more):
    """The kind's own variation; with more, the four separators above take their turn among the usual ones."""
    if kind == "phone":
        n = value[3:]
        forms = PHONE_FORMS + MORE_PHONE_FORMS if more else PHONE_FORMS
        return forms[i % len(forms)].format(p=value[:3], n=n, a=n[:3], b=n[3:])
    if kind == "vat":
        return "IT" + value
    parts = groups(kind, value)
    separators = [" "] if kind == "tax_code" else [" ", "-"]
    if more:
        separators = separators + MORE_SEPARATORS
    separator = separators[i % len(separators)]
    if separator != "\n":
        return separator.join(parts)
    cut = 1 + i // len(separators) % (len(parts) - 1)
    return " ".join(parts[:cut]) + "\n" + " ".join(parts[cut:])


def around(sentence, value):
    before, after = sentence.split("{v}")
    return before + value + after, len(before)


def as_json(kind, value, keys, notes, note_key):
    """A document with the value and a member that needs escapes. A number only where it keeps every digit."""
    number = kind in ("card", "phone", "vat") and value.isdigit() and value[0] != "0" and R.random() < .5
    written = value if number else json.dumps(value)
    note = f"{json.dumps(note_key)}: {json.dumps(R.choice(notes), ensure_ascii=R.random() < .5)}"
    head = "{" + (note + ", " if R.random() < .5 else "") + f"{json.dumps(R.choice(keys))}: "
    tail = "}" if note in head else ", " + note + "}"
    text = head + written + tail
    json.loads(text)
    return text, len(head) + (0 if number else 1)


def write(kind, row, i, value, held, more):
    """One value in one row of the table: the text, where the value starts, and the value as it is written."""
    sentences = (h.SENTENCES if held else SENTENCES)[kind]
    sentence = sentences[i % len(sentences)]
    if row == "variation":
        value = email_variation() if kind == "email" else variation(kind, value, i, more)
    if row == "alone":
        return value, 0, value
    if row in ("sentence", "variation"):
        return (*around(sentence, value), value)
    if row == "case":
        # The digit kinds have no other case of their own: the words around them are in capitals.
        if kind == "email":
            value = value.upper()
        elif kind in ("tax_code", "iban"):
            value = value.lower()
        else:
            sentence = "{v}".join(part.upper() for part in sentence.split("{v}"))
        return (*around(sentence, value), value)
    if row == "punctuation":
        left, right = PUNCTUATION[i % len(PUNCTUATION)]
        before, after = sentence.split("{v}")
        if right in ".,;?!":
            after = R.choice([after, ""])
        return before + left + value + right + after, len(before + left), value
    if row == "json":
        return (*as_json(kind, value, (h.KEYS if held else KEYS)[kind], h.NOTES if held else NOTES, h.NOTE_KEY if held else NOTE_KEY), value)
    label = (h.LABELS if held else LABELS)[kind][i % 3] + ":"
    lead = sentence.split("{v}")[0] if i % 2 else ""
    return lead + label + value, len(lead + label), value


def entity(kind, start, value):
    return {"start": start, "end": start + len(value), "label": kind}


def line(text, writing, kind, start, value):
    assert text[start:start + len(value)] == value
    return {"text": text, "writing": writing, "entities": [entity(kind, start, value)]}


def table(kind, count, held, make, more=False):
    """count lines of the kind, in the shares of the table of the writings."""
    out = []
    for row, share in ROWS:
        assert count * share % 100 == 0
        for i in range(count * share // 100):
            text, start, value = write(kind, row, i, make(), held, more)
            out.append(line(text, row, kind, start, value))
    return out


# The writings that only the measure part has, for each kind. None is in a row of the table nor in the tuning part.
# KEPT were in the first draw and the patterns did not miss them; NEW are of the second draw.
KEPT = {
    "email": ["display-name", "equals", "table-bar", "bullet"],
    "phone": ["equals", "table-bar"],
    "tax_code": ["equals", "bullet", "table-bar"],
    "iban": ["equals", "table-bar"],
    "card": ["table-bar"],
    "vat": ["table-bar", "equals", "bullet", "slash", "announced"],
}
NEW = {
    "email": ["chat-emphasis", "csv-field", "html-link", "signature-line"],
    "phone": ["chat-emphasis", "csv-field", "emoji", "hyphens", "field-name"],
    "tax_code": ["chat-emphasis", "csv-field", "html-cell", "field-name"],
    "iban": ["chat-emphasis", "csv-field", "html-cell", "field-name"],
    "card": ["chat-emphasis", "csv-field", "html-cell", "field-name"],
    "vat": ["chat-emphasis", "csv-field", "html-cell"],
}
UNSEEN = {kind: KEPT[kind] + NEW[kind] for kind in KINDS}
ANNOUNCED = ["cod. IVA", "P.I.", "Part. IVA n.", "R.I. e P.I."]
FIELD_NAMES = {
    "phone": ["Mob.", "Cel.", "Mobile"], "tax_code": ["Cod. Fisc.", "Cod.Fisc.", "C.F. n."],
    "iban": ["IBAN n.", "Cod. IBAN", "IBAN"], "card": ["Carta n.", "Carta di credito n.", "N. carta"],
}
EMOJI = ["\U0001F4DE", "\U0001F4F1", "\u260E\uFE0F"]


def measure_only(count, kinds=KINDS, make=MAKE):
    """count lines of each kind in the writings of UNSEEN, in numbers that differ by one at most."""
    out = []
    for kind in kinds:
        share, rest = divmod(count, len(UNSEEN[kind]))
        for n, writing in enumerate(UNSEEN[kind]):
            for i in range(share + (n < rest)):
                value = make[kind]()
                sentence = h.SENTENCES[kind][i % len(h.SENTENCES[kind])]
                before, after = sentence.split("{v}")
                label = h.LABELS[kind][i % 3]
                key = R.choice(h.KEYS[kind])
                if writing == "equals":
                    before, after = R.choice([f"{before}{key}=", f"{key}=", f"{key} = "]), R.choice(["", "&esito=ok", " " + after.strip()])
                elif writing == "table-bar":
                    pad = R.choice(["", " "])
                    before, after = f"| {label} |{pad}", f"{pad}| {R.choice(['ok', 'nuovo', 'verificato'])} |"
                elif writing == "bullet":
                    before, after = f"{label.capitalize()} e note\n• ", f"\n• {after.strip()}"
                elif writing == "slash":
                    before, after = f"{before}{label}/", f"/{R.choice(['ufficio', 'sede', 'attiva'])} {after.strip()}"
                elif writing == "announced":
                    before = f"{before}{ANNOUNCED[i % len(ANNOUNCED)]} "
                elif writing == "display-name":
                    name, surname = R.choice(NAMES), R.choice(SURNAMES)
                    shown = R.choice([f"{name} {surname}", f'"{surname}, {name}"'])
                    before, after = f"{R.choice(['Da: ', 'A: ', 'Cc: ', ''])}{shown} <", ">" + R.choice(["", " " + after.strip()])
                elif writing == "chat-emphasis":
                    mark = R.choice(["*", "**"])
                    before, after = before + mark, mark + after
                elif writing == "csv-field":
                    before = f"{R.choice(['cliente', 'fornitore', 'socio'])};{R.choice(['attivo', 'nuovo', 'sospeso'])};"
                    after = f";{R.choice(['ok', 'da verificare', 'archiviato'])}"
                elif writing == "html-cell":
                    before, after = f"<tr><td>{label}</td><td>", f"</td><td>{R.choice(['ok', 'nuovo', 'verificato'])}</td></tr>"
                elif writing == "html-link":
                    before, after = f'{before}<a href="mailto:', f'">{R.choice(["scrivici", "invia una mail", "contattaci"])}</a>'
                elif writing == "signature-line":
                    name = f"{R.choice(NAMES)} {R.choice(SURNAMES)}"
                    before = f"Cordiali saluti\n{name}\n{R.choice(['E-mail', 'Email', 'Mail'])}: "
                    after = R.choice(["", "\nUfficio ordini", "\nSede operativa"])
                elif writing == "emoji":
                    before = f"{before}{EMOJI[i % len(EMOJI)]} "
                elif writing == "hyphens":
                    value = R.choice(["", "+39-"]) + "-".join(groups(kind, value))
                elif writing == "field-name":
                    words = FIELD_NAMES[kind][i % len(FIELD_NAMES[kind])]
                    before, after = f"{R.choice(['', 'Dati cliente. ', 'Riepilogo\n'])}{words} ", R.choice(["", " (confermato)", "\nGrazie"])
                out.append(line(before + value + after, "unseen-" + writing, kind, len(before), value))
    return out


def has(writing, row):
    """Whether a line shows what sets the writing apart."""
    text, e = row["text"], row["entities"][0]
    kind, start = e["label"], e["start"]
    value, before, after = text[start:e["end"]], text[:start].rstrip(" "), text[e["end"]:].lstrip(" ")
    if writing == "equals":
        return before.endswith("=")
    if writing == "table-bar":
        return before.endswith("|") and after.startswith("|")
    if writing == "bullet":
        return before.endswith("•")
    if writing == "slash":
        return before.endswith("/") and after.startswith("/")
    if writing == "announced":
        return before.endswith(tuple(ANNOUNCED))
    if writing == "display-name":
        return bool(re.search(r"""(^|: )([A-Z][\w']*( [A-Z][\w']*)+|"[^"]+, [^"]+") <$""", text[:start]))
    if writing == "chat-emphasis":
        return before.endswith("*") and after.startswith("*")
    if writing == "csv-field":
        return before.endswith(";") and after.startswith(";")
    if writing == "html-cell":
        return before.endswith("<td>") and after.startswith("</td>")
    if writing == "html-link":
        return before.endswith('href="mailto:') and after.startswith('">')
    if writing == "signature-line":
        return bool(re.search(r"\n(E-mail|Email|Mail): $", text[:start])) and after[:1] in ("", "\n")
    if writing == "emoji":
        return before.endswith(tuple(EMOJI))
    if writing == "hyphens":
        return kind == "phone" and bool(re.fullmatch(r"(\+39-)?\d{3}-\d{3}-\d{4}", value))
    return before.endswith(tuple(FIELD_NAMES.get(kind, ["\0"])))  # field-name


def check_apart(tuning, unseen):
    seen = {(r["entities"][0]["label"], r["writing"]) for r in tuning}
    for r in unseen:
        kind, writing = r["entities"][0]["label"], r["writing"].removeprefix("unseen-")
        assert (kind, r["writing"]) not in seen and writing not in dict(ROWS)
        assert has(writing, r), (kind, writing, r["id"])
    for writing in {x for names in UNSEEN.values() for x in names}:
        found = [r["id"] for r in tuning if has(writing, r)]
        assert not found, f"the writing {writing} is in the tuning part: {found[:3]}"
    for first, second in ((SENTENCES, h.SENTENCES), (LABELS, h.LABELS), (KEYS, h.KEYS), (NEGATIVES, h.NEGATIVES)):
        a, b = ({x for items in d.values() for x in items} for d in (first, second))
        assert not a & b, f"in both sets: {a & b}"
    assert not set(NOTES) & set(h.NOTES) and not set(TOWNS) & set(h.TOWNS) and NOTE_KEY != h.NOTE_KEY


def digits(n):
    return "".join(R.choice("0123456789") for _ in range(n))


def no_value(text):
    """True when no run of groups of digits of the text passes the check of a card or of a VAT number."""
    for run in re.findall(r"\d+(?:[ -]\d+)*", text):
        parts = re.split(r"[ -]", run)
        for i in range(len(parts)):
            for j in range(i + 1, len(parts) + 1):
                d = "".join(parts[i:j])
                if 13 <= len(d) <= 19 and luhn(d):
                    return False
                if len(d) == 11 and vat_check(d[:10]) == d[10] and int(d[7:10]) in OFFICES:
                    return False
    return True


def negative(category, i):
    """One thing that resembles a value and is none."""
    day, month, year = R.randint(1, 28), R.randint(1, 12), R.randint(2019, 2027)
    hour, minute = R.randint(0, 23), R.choice(range(0, 60, 5))
    if category == "order_number":
        return digits(R.randint(6, 15))
    if category == "date":
        name = ["gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"][month - 1]
        return R.choice([f"{day:02}/{month:02}/{year}", f"{day}/{month}/{year}", f"{day:02}-{month:02}-{year % 100}", f"{day:02}.{month:02}.{year}",
                         f"{day} {name} {year}", f"{year}-{month:02}-{day:02}", f"{day:02}/{month:02}"])
    if category == "time":
        end = min(hour + R.randint(1, 6), 23)
        return R.choice([f"{hour:02}:{minute:02}", f"{hour}.{minute:02}", f"{hour:02}.{minute:02}-{end:02}.{minute:02}", f"{hour}:{minute:02} - {end}:00",
                         f"{R.randint(1, 9)}h {minute}m", f"{R.randint(0, 3):02}:{minute:02}:{R.randint(0, 59):02}", f"{R.randint(2, 90)} minuti"])
    if category == "amount":
        big = R.randint(1000, 9_999_999)
        grouped = f"{big:,}".replace(",", ".")
        return R.choice([f"{grouped},{R.randint(0, 99):02} €", f"€ {grouped}", f"{grouped} euro", f"{R.randint(1, 999)},{R.randint(0, 99):02}€",
                         f"EUR {big:,}".replace(",", " "), f"{grouped},00"])
    if category == "postcode":
        return digits(5)
    if category == "wrong_tax_code":
        code = tax_code()
        return code[:15] + R.choice([c for c in "ABCDEFGHIJKLMNOPQRSTUVWXYZ" if c != code[15]])
    if category == "wrong_vat":
        body = digits(10)
        return body + R.choice([d for d in "0123456789" if d != vat_check(body)])
    if category == "wrong_card":
        length = R.randint(13, 19)
        prefix = R.choice([p for p, lengths in CARDS if length in lengths])
        body = prefix + digits(length - len(prefix) - 1)
        value = body + R.choice([d for d in "0123456789" if not luhn(body + d)])
        return R.choice([value, value, " ".join(groups("card", value)), "-".join(groups("card", value))])
    if category == "wrong_iban":
        code = iban()
        code = code[:2] + R.choice([f"{n:02}" for n in range(100) if not iban_check(code[:2] + f"{n:02}" + code[4:])]) + code[4:]
        return code if i % 2 else " ".join(groups("iban", code))
    first = g.ascii_letters(R.choice(NAMES)).lower()
    hexa = lambda n: "".join(R.choice("0123456789abcdef") for _ in range(n))
    return R.choice([f"@{first}{R.randint(1, 99)}", f"@{first}_{R.choice(['info', 'shop', 'club'])}", f"{R.randint(0, 9)}.{R.randint(0, 30)}.{R.randint(0, 200)}",
                     f"v{R.randint(1, 9)}.{R.randint(0, 30)}.{R.randint(0, 9)}-rc{R.randint(1, 5)}", f"{year}-{month:02}-{day:02}T{hour:02}:{minute:02}:00Z",
                     f"{year}{month:02}{day:02}_{hour:02}{minute:02}00", f"{hexa(8)}-{hexa(4)}-{hexa(4)}-{hexa(4)}-{hexa(12)}", f"REQ-{year}-{digits(5)}"])


ANNOUNCES_PHONE = re.compile(r"(?i)\b(tel|cell|telefono|cellulare|fax|numero|whatsapp|chiamare al)[.:]?[\W_]{0,3}\+?\d")


def negatives(count, sentences, towns):
    out = []
    for category, pool in sentences.items():
        for i in range(count):
            while True:
                text = pool[i % len(pool)].replace("{v}", negative(category, i)).replace("{town}", towns[i % len(towns)])
                # No word that announces a phone stands before a number of a negative text.
                if no_value(text):
                    break
            assert not ANNOUNCES_PHONE.search(text), text
            out.append({"text": text, "writing": "sentence", "category": category, "entities": []})
    return out


def mistype(kind):
    """A value with one character wrong, so that its check fails. The invented prefix or bank stays."""
    value = MAKE[kind]()
    spots = {"tax_code": [*range(0, 11), 15], "iban": [2, 3, *range(10, 27)], "card": range(6, len(value)), "vat": range(1, 11)}[kind]
    checks = {"tax_code": tax_check, "iban": iban_check, "card": luhn, "vat": lambda v: vat_check(v[:10]) == v[10]}
    while True:
        i = R.choice(list(spots))
        if kind == "iban" and i == 4:
            continue
        alphabet = "0123456789" if value[i].isdigit() else "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
        wrong = value[:i] + R.choice(alphabet.replace(value[i], "")) + value[i + 1:]
        if not checks[kind](wrong):
            return wrong


def finish(name, rows):
    """Shuffles and numbers the lines of a part."""
    R.shuffle(rows)
    return [{"id": f"{name}-{n:05}", **row} for n, row in enumerate(rows, 1)]


def build():
    parts = {}
    seed(1631)
    parts["structured-tuning"] = finish("structured-tuning", [r for k in KINDS for r in table(k, 1000, False, MAKE[k], more=True)])
    seed(1637)
    parts["structured-negative-tuning"] = finish("structured-negative-tuning", negatives(150, NEGATIVES, TOWNS))
    # The second draw of the two measure parts: the first, seeds 1632 and 1633, was seen (README).
    seed(1635)
    rows = [r for k in KINDS for r in table(k, 1700, True, MAKE[k], more=True)] + measure_only(300)
    parts["structured-measure"] = finish("structured-measure", rows)
    # A tax code or an Italian IBAN with one character wrong is a value: the negative part has no such text, and the
    # mistyped part has as many of them, in the same writings, as the measure part has well-written ones.
    seed(1640)
    none = {c: pool for c, pool in h.NEGATIVES.items() if c not in NEAR_MISSES}
    parts["structured-negative"] = finish("structured-negative", negatives(300, none, h.TOWNS))
    seed(1641)
    wrong = {k: lambda k=k: mistype(k) for k in CHECKED}
    rows = [r for k in CHECKED for r in table(k, 1700 if k in PROTECTED else 300, True, wrong[k], more=True)]
    parts["structured-mistyped"] = finish("structured-mistyped", rows + measure_only(300, PROTECTED, wrong))
    check_apart(parts["structured-tuning"], [r for name in ("structured-measure", "structured-mistyped")
                                             for r in parts[name] if r["writing"].startswith("unseen-")])
    return parts


# The count behind the ceiling of the phone: the numbering rules of the design, and nothing else.
def phone_candidates(text):
    """The runs of digits of canon.phones: one separator, or two different ones, between digits; 6 to 15 digits."""
    for m in re.finditer(r"\+?\d(?:(?:[ .\-/()]|(?!(.)\1)[ .\-/()]{2})?\d)*", text):
        word = lambda c: c.isalnum() or c == "_"
        if 6 <= sum(c.isdigit() for c in m[0]) <= 15 and not (m.start() and word(text[m.start() - 1])) and not (m.end() < len(text) and word(text[m.end()])):
            yield m[0]


def numbered(candidate):
    d = re.sub(r"\D", "", candidate)
    home = d[2:] if candidate[0] == "+" and d.startswith("39") else d[4:] if d.startswith("0039") else d
    if home == d and (candidate[0] == "+" or d.startswith("00")) and 8 <= len(d.removeprefix("00")) <= 15:
        return True
    return (len(home) in (9, 10) and home[0] == "3") or (home[:1] == "0" and 6 <= len(home) <= 11) or (home[:1] == "8" and 6 <= len(home) <= 10)


def count_numbers(rows):
    """Texts that hold a number the rules accept: written as a bare run of digits, or with separators only."""
    bare, separated = Counter(), Counter()
    for r in rows:
        found = [c for c in phone_candidates(r["text"]) if numbered(c)]
        if any(c.lstrip("+").isdigit() for c in found):
            bare[r["category"]] += 1
        elif found:
            separated[r["category"]] += 1
    return bare, separated


def files(parts):
    out = {}
    for name, rows in parts.items():
        data = "".join(json.dumps(r, ensure_ascii=False) + "\n" for r in rows).encode()
        out[HERE / "corpus" / f"{name}.jsonl"] = data
        if not name.endswith("tuning"):
            out[TESTDATA / f"{name}.jsonl.gz"] = gzip.compress(data, 9, mtime=0)
    return out


def main():
    check = sys.argv[1:] == ["--check"]
    assert check or not sys.argv[1:], "usage: structured_corpus.py [--check]"
    parts = build()
    differ = []
    for path, data in files(parts).items():
        if check:
            if not path.is_file() or path.read_bytes() != data:
                differ.append(path.name)
        else:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(data)
        print(f"{hashlib.sha256(data).hexdigest()}  {path.name}")
    for name, rows in parts.items():
        kinds = Counter(r.get("category") or r["entities"][0]["label"] for r in rows)
        print(name, len(rows), dict(sorted(kinds.items())))
    bare, separated = count_numbers(parts["structured-negative"])
    print("negative measure part, texts with a number that the numbering rules accept:")
    print(f"  as a bare run of digits: {sum(bare.values())} {dict(sorted(bare.items()))}")
    print(f"  only with separators:    {sum(separated.values())} {dict(sorted(separated.items()))}")
    if differ:
        sys.exit(f"not what the generator writes: {', '.join(differ)}")


if __name__ == "__main__":
    main()
