"""The three public sets in one format: PUBLIC=folder python3 prepare.py   (needs pyarrow)

Reads PUBLIC/raw, writes PUBLIC/texts.jsonl, one text a line:
{"id", "set", "lang", "random", "text", "entities": [{"start", "end", "row", "kinds"}], "known": [[start, end]]}

row: the line of the table the value is counted in. kinds: the kinds that are right for it. known: every span the set
annotates, counted or not: its words are never harmless. What is counted was decided on the annotations, before
any recognizer ran, with one exception: that the country after an address is kept apart (as_annotated) was decided on
seeing the first misses in Italian. The tables give both counts.
"""
import collections
import json
import random
import re

import pyarrow.parquet as pq

from common_p import DATA, LANGS, write

RAW = DATA / "raw"
SEED = 20261230
RANDOM, RICH = 500, 500  # finance: texts drawn at random; and more drawn among those with a value of fixed shape
SENTENCES = 2000

# ---- finance: labels of the set -> (row, right kinds). A label not here has no counterpart.
FINANCE = {
    "name": ("person", ["person"]), "first_name": ("person, one word", ["person"]),
    "last_name": ("person, one word", ["person"]), "street_address": ("address", ["address"]),
    "email": ("email", ["email"]), "phone_number": ("phone", ["phone"]), "iban": ("iban", ["bank_account"]),
    "bban": ("bank account, no IBAN", ["bank_account"]), "bank_routing_number": ("bank account, no IBAN", ["bank_account"]),
    "credit_card_number": ("card", ["card"]), "credit_card_security_code": ("card security code", ["card"]),
    "ssn": ("national or tax number", ["tax_code", "identity_document"]),
    "passport_number": ("identity document", ["identity_document"]),
    "driver_license_number": ("identity document", ["identity_document"]),
    "customer_id": ("account", ["account"]), "employee_id": ("account", ["account"]), "user_name": ("account", ["account"]),
    "api_key": ("secret", ["secret"]), "password": ("secret", ["secret"]), "account_pin": ("secret, PIN", ["secret"]),
    "ipv4": ("network address", ["network_address"]), "ipv6": ("network address", ["network_address"]),
    "local_latlng": ("coordinates", ["coordinates"]), "date_of_birth": ("birth date", ["birth_date"]),
    "date": ("date", ["date"]), "company": ("organization", ["organization"]),
}
SHAPED = {"iban", "credit_card_number", "phone_number", "ssn", "bban", "passport_number", "driver_license_number"}
TITLES = r"(?:(?:il|la|le|el|der|die|don|doña)\s+)?(?:dott\.?(?:ssa)?|sig\.?(?:ra|na)?|signor[ae]?|avv\.?|ing\.?|prof\.?(?:ssa)?|" \
         r"mme\.?|mlle\.?|mm?\.|monsieur|madame|mademoiselle|docteur|me\.?|mr\.?|mrs\.?|ms\.?|miss|herr|herrn|frau|dr\.?|dra\.?|med\.|" \
         r"sra?\.?|señora?|srta\.?|d\.|agente?|agentin|student)\s+"
PARTICLES = set("van der den de di del della dello dei da dal das do dos du des la le el von zu zur zum ten ter te op 't y e i und et "
                "the d' l' af av".split())
# Words of roles and forms that the set labels "name". Read off the annotations (its most frequent values).
ROLES = set("""
datore lavoro investitore apprendista operatore impiegato impiegata utente affiliato affiliante intestatario proprietario titolare
polizza partner commerciale debitore creditore cliente clienti ceo sottoscrittore gentile dipendente dipendenti socio minoranza
maggioranza conduttore locatore licenziante licenziatario mutuatario mutuante nome cognome azionista azionisti parte parti
originaria sottoscritto auditor controparte rappresentante azienda società lavoratore esperto assicurato contraente beneficiario
venditore acquirente compratore fornitore prestatore prestatario garante mittente destinatario banca numero indirizzo data firma
salarié salariée prêteur emprunteur acheteur vendeur partie parties contrepartie actionnaire actionnaires prestataire services
consultant assureur assuré assurée client clients fournisseur utilisateur employeur employé employée arbitre bénéficiaire titulaire
souscripteur nom prénom apprenti apprentie étudiant étudiante signataire représentant déterminer agent agents sponsor participant
teilnehmer teilnehmerin mitarbeiter mitarbeiterin partner darlehensgeber darlehensnehmer kreditgeber kreditnehmer aktionär
aktionäre aktieninhaber patient patientin marketingpartner cedent arbeitgeber arbeitnehmer arbeitnehmerin experte benutzer
clearing-mitglied zweitementnehmer franchisenehmer franchisegeber entleihenden lizenznehmer lizenzgeber zweitverpflichteten
partei parteien kunde kunden kundin käufer verkäufer versicherungsnehmer name vorname nachname verkäufername kontoinhaber
prestatario prestataria prestamista empleado empleada empleador asegurado asegurada aseguradora experto participante acreedor
deudor profesional aprendiz accionista accionistas estudiante incumplidora saliente entrante afectada estimado estimada
contraparte organizador trabajador trabajadora autónomo autónoma miembro activo titular tomador seguro prestat cliente comprador
vendedor afiliado nombre apellido apellidos colaborador colaboradora usuario usuaria socia socio notario beneficiaria
distributor shareholder shareholders first second third taxpayer party parties non-notifying person individual borrower lender
buyer seller supplier customer employee employer insured insurer policyholder investor agent1 officer manager director trustee
beneficiary grantor counterparty applicant patient user holder owner tenant landlord licensee licensor franchisee franchisor
inspector expert expert(s) avenue rue via street road calle straße gmbh inc inc. ltd ltd. llc s.p.a. s.a. bank company corp corp.
signature address phone date account number services team department committee board council
""".split())
COUNTRY = re.compile(r"[\s,.\-(]*\b(?:Itali[ae]?|Italy|IT|France|FR|Francia|Deutschland|Germany|Allemagne|Germania|Alemania|DE|"
                     r"España|Espagne|Spagna|Spanien|Spain|ES|M[ée]xico|MX|UK|U\.K\.|United Kingdom|Royaume-Uni|Regno Unito|GB|"
                     r"USA|U\.S\.A\.|US|United States(?: of America)?|EE\.? ?UU\.?|États-Unis|Canada|Suisse|Schweiz|Svizzera|Österreich|"
                     r"Belgique|Argentina|Colombia|Chile|Perú)\W*$", re.I)
AFTER = re.compile(r",?\s+(?:MD|M\.D\.|DDS|DVM|PhD|Ph\.D\.|Jr\.?|Sr\.?)$")
PLACEHOLDER = re.compile(r"[\[\]<>{}_*|\\]|\.\.\.|xxx|\bXX", re.I)


def untitled(text, a, b):
    """A name without the titles around it: our own texts do not count them, these sets sometimes do."""
    while m := re.match(TITLES, text[a:b], flags=re.I):
        a += m.end()
    m = AFTER.search(text[a:b])
    return a, a + m.start() if m else b


def words_of(value):
    return [w for w in re.split(r"[\s,]+", value) if w]


def counted(label, value):
    """Whether a finance annotation is a value of its label, and not a placeholder, a role or a cut piece."""
    if PLACEHOLDER.search(value) and label not in ("password", "api_key", "user_name"):
        return False
    digits = sum(c.isdigit() for c in value)
    if label in ("name", "first_name", "last_name"):
        a, b = untitled(value, 0, len(value))
        parts = words_of(value[a:b])
        if re.search(r",.*\s(?:e|y|et|und|and|&)\s", value):  # a firm named after its partners
            return False
        if digits or "@" in value or "(" in value or "/" in value or ":" in value:
            return False
        if any(p.lower().strip(".,;'\"") in ROLES or re.sub(r"^[a-zà-ÿ]+['’]", "", p.lower()) in ROLES for p in parts):
            return False
        if not all(p[0].isupper() or p.lower() in PARTICLES for p in parts):
            return False
        return len([p for p in parts if len(p.strip(".")) > 1]) >= (2 if label == "name" else 1)
    if label == "street_address":  # a house number or a postcode, and a word: the rest are towns and forms
        return digits > 0 and bool(re.search(r"[^\W\d_]{3}", value))
    if label == "email":
        return bool(re.fullmatch(r"[^\s@]+@[^\s@]+\.\w+", value))
    if label == "phone_number":
        return digits >= 7 and not re.search(r"[^\W\d_]{3}", re.sub(r"ext|tel", "", value, flags=re.I))
    if label == "iban":
        return bool(re.match(r"[A-Za-z]{2}\s?\d", value)) and digits >= 10
    if label == "credit_card_number":
        return 13 <= digits <= 19 and not re.search(r"[^\W\d_]", value)
    if label in ("ssn", "bban", "bank_routing_number", "passport_number", "driver_license_number", "customer_id",
                 "employee_id"):
        return digits >= 5
    if label in ("credit_card_security_code", "account_pin"):
        return value.isdigit() and len(value) >= 3
    if label in ("date", "date_of_birth"):
        return digits >= 4
    return len(value) >= 3


def iban_valid(value):
    v = re.sub(r"[^0-9A-Za-z]", "", value).upper()
    return int("".join(str(int(c, 36)) for c in v[4:] + v[:4])) % 97 == 1


def luhn(value):
    d = [int(c) for c in value if c.isdigit()][::-1]
    return sum(d[::2] + [sum(divmod(2 * x, 10)) for x in d[1::2]]) % 10 == 0


def finance():
    files = {"it": "Italian_train", "fr": "France_train", "de": "German_train", "es": "Spanish_train", "en": "English_test"}
    dropped = collections.Counter()
    for lang in LANGS:
        rows = pq.read_table(RAW / "gretel" / f"{files[lang]}.parquet", columns=["generated_text", "pii_spans"]).to_pylist()
        rows = list({r["generated_text"]: r for r in rows}.values())
        rng = random.Random(f"{SEED}{lang}")
        rng.shuffle(rows)
        rest = [r for r in rows[RANDOM:] if any(
            s["label"] in SHAPED and counted(s["label"], r["generated_text"][s["start"]:s["end"]].strip("[]() \n"))
            for s in json.loads(r["pii_spans"]))]
        for n, r in enumerate(rows[:RANDOM] + rest[:RICH]):
            text, entities, known = r["generated_text"], [], []
            spans = sorted(json.loads(r["pii_spans"]), key=lambda s: s["start"] - s["end"])  # the longest first
            for s in spans:
                a, b, label = s["start"], s["end"], s["label"]
                known.append([a, b])
                edge = "[] \n\t,;\"'" + ("" if label == "phone_number" else "()")
                while a < b and text[a] in edge + ".":
                    a += 1
                while a < b and text[b - 1] in edge:
                    b -= 1
                if a == b or label not in FINANCE or any(a < y and x < b for x, y, _ in entities):
                    continue  # nested in a longer annotation, or no counterpart
                # a value cut in the middle of a word by the annotation
                if a and text[a - 1].isalnum() and text[a].isalnum() or b < len(text) and text[b - 1].isalnum() and text[b].isalnum():
                    dropped[lang, label] += 1
                    continue
                if not counted(label, text[a:b]):
                    dropped[lang, label] += 1
                    continue
                if label in ("name", "first_name", "last_name"):
                    a, b = untitled(text, a, b)
                entities.append((a, b, label))
            out = []
            for a, b, label in sorted(entities):
                row, kinds = FINANCE[label]
                value = text[a:b]
                if label == "iban":
                    row = "iban, right check digits" if iban_valid(value) else "iban, wrong check digits"
                if label == "credit_card_number":
                    row = "card, right check digit" if luhn(value) else "card, wrong check digit"
                if label == "ssn" and re.fullmatch(r"[A-Z]{6}\d\d[A-Z]\d\d[A-Z]\d{3}[A-Z]", value):
                    row, kinds = "tax code, Italian shape", ["tax_code"]
                e = {"start": a, "end": b, "row": row, "kinds": kinds}
                if label == "street_address" and (m := COUNTRY.search(value)) and m.start():
                    e["end"], e["as_annotated"] = a + m.start(), b  # our own texts have no country after an address
                out.append(e)
            yield {"id": f"finance-{lang}-{n}", "set": "finance", "lang": lang, "random": n < RANDOM, "text": text,
                   "entities": out, "known": known}
    total = collections.Counter()
    for (_, label), n in dropped.items():
        total[label] += n
    print("finance, annotations not counted:", dict(total.most_common()))


def join(tokens):
    """The sentence as it is written, from the words of the set; and the place of each word."""
    text, places, quote = "", [], False
    glue = True
    for t in tokens:
        closes = t in {",", ".", ";", ":", "!", "?", ")", "]", "»", "”", "%", "…"} or t.startswith(("'s", "’s")) or t == '"' and quote
        if not glue and not closes:
            text += " "
        places.append((len(text), len(text) + len(t)))
        text += t
        glue = t in {"(", "[", "«", "“", "„"} or t.endswith(("'", "’")) and len(t) > 1 or t == '"' and not quote
        if t == '"':
            quote = not quote
    return text, places


def encyclopedia():
    for lang in LANGS:
        with open(RAW / "multinerd" / f"test_{lang}.jsonl", encoding="utf-8") as f:
            rows = list({" ".join(r["tokens"]): r for r in map(json.loads, f)}.values())
        random.Random(f"{SEED}{lang}").shuffle(rows)
        for n, r in enumerate(rows[:SENTENCES]):
            text, places = join(r["tokens"])
            spans = []
            for (a, b), tag in zip(places, r["ner_tags"]):
                if tag % 2:
                    spans.append([a, b, tag])
                elif tag and spans and spans[-1][2] == tag - 1:
                    spans[-1][1] = b
            out = []
            for a, b, tag in spans:
                if tag == 1:
                    out.append({"start": a, "end": b, "kinds": ["person"],
                                "row": "person" if len(text[a:b].split()) > 1 else "person, one word"})
                elif tag == 5:
                    out.append({"start": a, "end": b, "row": "place", "kinds": ["place", "address"]})
            yield {"id": f"encyclopedia-{lang}-{n}", "set": "encyclopedia", "lang": lang, "random": True, "text": text,
                   "entities": out, "known": [s[:2] for s in spans]}


TEMPLATES = {"PERSON": ("person", ["person"]), "GPE": ("place", ["place", "address"]), "PHONE_NUMBER": ("phone", ["phone"]),
             "EMAIL_ADDRESS": ("email", ["email"]), "ZIP_CODE": ("postcode alone", ["address"]),
             "DOMAIN_NAME": ("url", ["url"]), "DATE_TIME": ("date", ["date"]), "AGE": ("age", ["birth_date"]),
             "ORGANIZATION": ("organization", ["organization"]), "US_SSN": ("national or tax number", ["tax_code", "identity_document"]),
             "IP_ADDRESS": ("network address", ["network_address"]), "US_DRIVER_LICENSE": ("identity document", ["identity_document"])}


def templates():
    rows = json.loads((RAW / "presidio-research" / "synth_dataset_v2.json").read_text(encoding="utf-8"))
    for n, r in enumerate(rows):
        out, known = [], []
        for s in sorted(r["spans"], key=lambda s: s["start_position"]):
            a, b, label, value = s["start_position"], s["end_position"], s["entity_type"], s["entity_value"]
            known.append([a, b])
            if label == "PERSON":
                a, b = untitled(r["full_text"], a, b)
                value = r["full_text"][a:b]
            if label == "STREET_ADDRESS":
                part = not re.search(r"\d", value) or not re.search(r"[^\W\d_]{3}", value) or re.match(r"(Suite|Apt\.?)\s*\w+$", value)
                row, kinds = "address, a part alone" if part else "address", ["address"]
            elif label == "IBAN_CODE":
                row, kinds = "iban, right check digits" if iban_valid(value) else "iban, wrong check digits", ["bank_account"]
            elif label == "CREDIT_CARD":
                row, kinds = "card, right check digit" if luhn(value) else "card, wrong check digit", ["card"]
            elif label in TEMPLATES:
                row, kinds = TEMPLATES[label]
                if label == "PERSON" and len(value.split()) == 1:
                    row = "person, one word"
            else:
                continue
            out.append({"start": a, "end": b, "row": row, "kinds": kinds})
        yield {"id": f"templates-en-{n}", "set": "templates", "lang": "en", "random": True, "text": r["full_text"],
               "entities": out, "known": known}


if __name__ == "__main__":
    rows = [*finance(), *encyclopedia(), *templates()]
    write(DATA / "texts.jsonl", rows)
    count = collections.defaultdict(collections.Counter)
    for r in rows:
        count[r["set"], r["lang"]]["texts"] += 1
        count[r["set"], r["lang"]]["characters"] += len(r["text"])
        for e in r["entities"]:
            count[r["set"], r["lang"]][e["row"]] += 1
    for key, c in count.items():
        print(*key, dict(c))
