"""The checks of the v0.7 patterns (Go package pattern) in plain Python: checksums, shapes and tables."""
import re

PHONE_WORDS = ["tel", "cell", "telefono", "cellulare", "fax", "numero", "whatsapp", "chiamare al"]
VAT_WORDS = ["p.iva", "partita iva", "p. iva", "vat", "c.f."]

TAX_ORDER = "LLLLLLDDLDDLDDDL"
DIGITS_IN_CODES = "LMNPQRSTUV"
ODD_VALUES = [1, 0, 5, 7, 9, 13, 15, 17, 19, 21,
              1, 0, 5, 7, 9, 13, 15, 17, 19, 21, 2, 4, 18, 20, 11, 3, 6, 8, 12, 14, 16, 10, 22, 25, 24, 23]

IBAN_LENGTHS = {code[:2]: int(code[2:]) for code in """
AD24 AE23 AL28 AT20 AZ28 BA20 BE16 BG22 BH22 BI27 BR29 BY28 CH21 CR22 CY28 CZ24 DE22 DJ27 DK18 DO28 EE20 EG29 ES24
FI18 FK18 FO18 FR27 GB22 GE22 GI23 GL18 GR27 GT28 HN28 HR21 HU28 IE22 IL23 IQ23 IS26 IT27 JO30 KW30 KZ20 LB28 LC32
LI21 LT20 LU20 LV21 LY25 MC27 MD24 ME22 MK19 MN20 MR27 MT31 MU30 NI28 NL18 NO15 OM23 PK24 PL28 PS29 PT25 QA29 RO24
RS22 RU33 SA24 SC31 SD18 SE24 SI19 SK24 SM27 SO23 ST25 SV28 TL23 TN24 TR26 UA29 VA22 VG24 XK20 YE30
""".split()}

# first digits from, to, shortest, longest
CARD_NETWORKS = [
    ("4", "4", 13, 13), ("4", "4", 16, 16), ("4", "4", 19, 19), ("51", "55", 16, 16), ("2221", "2720", 16, 16),
    ("34", "34", 15, 15), ("37", "37", 15, 15), ("30", "30", 14, 19), ("36", "36", 14, 19), ("38", "39", 14, 19),
    ("6011", "6011", 16, 19), ("644", "649", 16, 19), ("65", "65", 16, 19), ("3528", "3589", 16, 19),
    ("62", "62", 16, 19), ("2200", "2204", 16, 19), ("5018", "5018", 13, 19), ("5020", "5020", 13, 19),
    ("5038", "5038", 13, 19), ("5893", "5893", 13, 19), ("6304", "6304", 13, 19), ("6759", "6759", 13, 19),
    ("6761", "6763", 13, 19),
]


def is_digit(c):
    return "0" <= c <= "9"


def is_letter(c):
    return "a" <= c <= "z" or "A" <= c <= "Z"


def digits_only(s, low, high):
    return low <= len(s) <= high and all(map(is_digit, s))


def tax_code_shape(written):
    if not 16 <= len(written) <= 19:
        return False
    n = 0
    for i, c in enumerate(written):
        if c == " " and n in (3, 6, 11) and written[i - 1] != " ":
            continue
        if n >= 16:
            return False
        if is_letter(c):
            if TAX_ORDER[n] == "D" and c.upper() not in DIGITS_IN_CODES:
                return False
        elif not is_digit(c) or TAX_ORDER[n] == "L":
            return False
        n += 1
    return n == 16


def tax_code_checked(key):
    if len(key) != 16 or not tax_code_shape(key):
        return False
    total = 0
    for i, c in enumerate(key[:-1]):
        if is_digit(c):
            value = place = int(c)
        else:
            value = ord(c.upper()) - 65
            place = value + 10
        if i % 2 == 0:
            value = ODD_VALUES[place]
        total += value
    return key[-1].upper() == chr(65 + total % 26)


def iban_shape(written):
    if not 15 <= len(written) <= 67:
        return False
    n = 0
    for i, c in enumerate(written):
        if c in " .-" and i > 0 and written[i - 1] not in " .-":
            continue
        if n < 2 and not is_letter(c) or 2 <= n < 4 and not is_digit(c) or not is_letter(c) and not is_digit(c):
            return False
        n += 1
    return 15 <= n <= 34


def italian_iban(key):
    return (len(key) == 27 and key[:2].upper() == "IT" and digits_only(key[2:4], 2, 2) and is_letter(key[4])
            and digits_only(key[5:15], 10, 10))


def iban_checked(key):
    if not 15 <= len(key) <= 34 or not iban_shape(key):
        return False
    if IBAN_LENGTHS.get(key[:2].upper(), len(key)) != len(key):
        return False
    rest = 0
    for i in range(len(key)):
        c = key[(i + 4) % len(key)]
        if is_digit(c):
            rest = (rest * 10 + int(c)) % 97
        elif is_letter(c):
            rest = (rest * 100 + ord(c.upper()) - 55) % 97
        else:
            return False
    return rest == 1


def luhn(s):
    total = n = 0
    for c in reversed(s):
        if is_digit(c):
            d = int(c)
            n += 1
            if n % 2 == 0:
                d *= 2
                if d > 9:
                    d -= 9
            total += d
    return total % 10 == 0


def card_shape(written):
    if not 13 <= len(written) <= 37:
        return False
    n = 0
    for i, c in enumerate(written):
        if c in " .-" and i > 0 and written[i - 1] not in " .-":
            continue
        if not is_digit(c):
            return False
        n += 1
    return 13 <= n <= 19 and luhn(written)


def card_checked(key):
    if not digits_only(key, 13, 19) or not luhn(key):
        return False
    return any(low <= len(key) <= high and first <= key[:len(first)] <= last
               for first, last, low, high in CARD_NETWORKS)


def vat_number(s):
    return s[2:] if len(s) > 2 and s[:2].upper() == "IT" else s


def vat_shape(written):
    if not 11 <= len(written) <= 25:
        return False
    rest = vat_number(written)
    if rest != written and rest[0] in " .-":
        rest = rest[1:]
    n = 0
    for i, c in enumerate(rest):
        if c in " .-" and i > 0 and rest[i - 1] not in " .-":
            continue
        if not is_digit(c):
            return False
        n += 1
    return n == 11 and luhn(rest)


def vat_checked(key):
    number = vat_number(key)
    return digits_only(number, 11, 11) and luhn(number)


def office_known(key):
    office = vat_number(key)[7:10]
    return "001" <= office <= "100" or office in ("120", "121", "888", "999")


def key_of(written):
    """The key of a written tax code, IBAN, card or VAT number."""
    return re.sub(r"[\s.\-]", "", written.upper())
