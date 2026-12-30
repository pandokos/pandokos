"""Shared setup: where the data is, the grouping of the model's labels, the way a value is said to be found."""
import json
import os
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
DATA = Path(os.environ.get("PUBLIC", "/tmp/pandokos-public"))
OUT = DATA / "out"
OUT.mkdir(parents=True, exist_ok=True)
LANGS = ["it", "en", "fr", "de", "es"]
for folder in ("languages", "presidio/g", "presidio/b"):
    sys.path.insert(0, str(HERE.parent / folder))
sys.path.insert(0, str(HERE))  # this folder first: the others have a report.py too
for variable in ("G_OUT", "B_OUT"):  # the shared code of the trials wants a folder for its own output
    os.environ.setdefault(variable, str(OUT / "unused"))

# Step 3 of planning/proposals/recognizer-on-presidio.md. LOCATION is kept apart: it counts as an address in the
# reading of names and addresses, and as a place in the reading of every kind.
GROUPS = {
    "person": ("PERSON",), "address": ("STREET_ADDRESS", "POSTCODE"), "place": ("LOCATION",), "email": ("EMAIL",),
    "phone": ("PHONE",), "card": ("CREDIT_CARD", "CREDIT_CARD_CVV"), "bank_account": ("BANK_ACCOUNT",),
    "tax_code": ("TAX_ID",), "identity_document": ("NATIONAL_ID", "PASSPORT", "DRIVER_LICENSE", "MEDICAL_ID",
                                                   "LICENSE_NUMBER"),
    "birth_date": ("DATE_OF_BIRTH", "AGE"), "date": ("DATE",), "organization": ("ORGANIZATION",),
    "account": ("USERNAME", "ACCOUNT_ID"), "secret": ("PASSWORD", "SECRET"),
    "network_address": ("IP_ADDRESS", "MAC_ADDRESS", "DEVICE_ID"), "url": ("URL",), "coordinates": ("COORDINATE",),
    "vehicle": ("VEHICLE_ID",),
}
NAMES = list(GROUPS)
THRESHOLD = .09


def read(path):
    with open(path, encoding="utf-8") as f:
        return [json.loads(line) for line in f]


def write(path, rows):
    with open(path, "w", encoding="utf-8") as f:
        for r in rows:
            f.write(json.dumps(r, ensure_ascii=False) + "\n")


def words(text):
    return re.finditer(r"\w+", text)
