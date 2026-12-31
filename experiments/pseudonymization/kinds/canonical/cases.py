"""Single cases that the design must know. `python3 cases.py` prints them."""
import sys
from pathlib import Path

import phonenumbers
from stdnum import iban
from stdnum.de import stnr
from stdnum.es import ccc, dni, nie

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
from forms import as_library, phone, stripped_first  # noqa: E402

F = phonenumbers.PhoneNumberFormat.E164


def show(title, region, texts):
    print(f"\n## {title} (country {region})")
    for text in texts:
        try:
            n = phonenumbers.parse(text, region)
        except phonenumbers.NumberParseException as error:
            print(f"{text!r:40} unreadable ({error.error_type})")
            continue
        print(f"{text!r:40} {phonenumbers.format_number(n, F):18} possible={phonenumbers.is_possible_number(n)!s:5} "
              f"valid={phonenumbers.is_valid_number(n)!s:5} extension={n.extension}")


show("Italian landline and mobile: the leading zero", "IT",
     ["06 6982 1234", "+39 06 6982 1234", "0039 06 69821234", "+39 6 6982 1234", "342 000 1234"])
show("Extensions", "IT", ["06 6982 1234 int. 12", "06 6982 1234 interno 34", "06 6982 1234 ext. 56", "06 6982 1234-12"])
show("Extensions", "US", ["(212) 555-0123 ext. 101", "(212) 555-0123 x102", "212-555-0123,103", "212-555-0123"])
show("Extensions", "DE", ["030 1234567 Durchwahl 12", "030 1234567-12", "030 1234567"])
show("Extensions", "FR", ["01 23 45 67 89 poste 12"])
show("Short codes", "IT", ["112", "118", "1240", "892424", "43434", "4040"])
show("Short codes", "GB", ["999", "101", "118 118"])
show("Short codes", "US", ["911", "311", "22000"])
for region in ("IT", "GB", "FR", "DE", "ES", "US"):
    show("The same national writing", region, ["06 12 34 56 78", "612 345 678"])
show("US and the leading 1", "US", ["212 555 0123", "1 212 555 0123", "+1 212 555 0123", "12125550123", "001 212 555 0123",
                                    "011 39 06 6982 1234"])
show("US and the leading 1", None, ["212 555 0123", "1 212 555 0123", "+1 212 555 0123"])
show("US number read elsewhere", "IT", ["1 212 555 0123", "001 212 555 0123"])
show("No-break spaces and typographic dashes", "IT", ["06\u00a06982\u00a01234", "06\u202f6982\u201369821234", "06\u20136982\u20131234"])

print("\n## Codes")
for code, texts in {
    "es_dni": ["54362315-K", "54362315k", "54.362.315-K", "54362315 K"],
    "es_nie": ["X-5253868-R", "x5253868r"],
    "iban": ["IT60X0542811101000000123456", "it60 x054 2811 1010 0000 0123 456", "IT60-X054-2811/1010"],
    "it_vat": ["IT00743110157", "00743110157", "it 00743110157", "IT.00743110157"],
    "it_cf": ["RSSMRA85M01H501Q", "rss.mra.85m01.h501q"],
    "gb_utr": ["1955839661", "K1955839661"],
    "de_stnr": ["181/815/08155", "9181081508155"],
}.items():
    for text in texts:
        print(f"{code:8} {text!r:44} library={as_library(code, text)!r:32} strip first={stripped_first(code, text)!r}")

print("\n## One number, two codes")
number = "181/815/08155"
for region in stnr.guess_regions(number)[:1]:
    print("Steuernummer", number, region, "federal form:", stnr.to_country_number(number, region))
body = "2100041840" + "0200051332"
print("Spanish CCC (check digits not verified)", body, "as IBAN:", ccc.to_iban(body))
