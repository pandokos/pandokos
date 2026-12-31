"""The reading of the model and the union with the rules, for one text: the part of both designs that is ours alike.

The same as in stack.py, without numpy and on one text; what each step does is said there.
"""
import re

CODE = ("TAX_ID", "NATIONAL_ID", "PASSPORT", "DRIVER_LICENSE", "MEDICAL_ID", "LICENSE_NUMBER")
GROUPS = {
    "person": ("PERSON",), "address": ("STREET_ADDRESS", "POSTCODE"), "place": ("LOCATION",), "email": ("EMAIL",),
    "phone": ("PHONE",), "card": ("CREDIT_CARD", "CREDIT_CARD_CVV"), "bank_account": ("BANK_ACCOUNT", "CREDIT_CARD"),
    "date": ("DATE", "DATE_OF_BIRTH"), "organization": ("ORGANIZATION",), "account": ("USERNAME", "ACCOUNT_ID"),
    "secret": ("PASSWORD", "SECRET"), "network_address": ("IP_ADDRESS", "MAC_ADDRESS", "DEVICE_ID"), "url": ("URL",),
    "coordinates": ("COORDINATE",), "vehicle": ("VEHICLE_ID",), "code": CODE,
}
ADDRESS = (*GROUPS["address"], *GROUPS["place"])  # read as one more group, to join a town to its street
WORD = re.compile(r"[^\W_]+")


def runs(flags):
    out, start = [], None
    for i, on in enumerate([*flags, False]):
        if on and start is None:
            start = i
        elif not on and start is not None:
            out.append((start, i))
            start = None
    return out


def read(text, tokens, thresholds):
    """[(start, end, kind)] from the tokens of the model, one probability for each group and one for ADDRESS."""
    words = [m.span() for m in WORD.finditer(text)]
    score, w = [[0.0] * (len(GROUPS) + 1) for _ in words], 0
    for start, end, *p in tokens:
        while w and words[w - 1][1] > start:
            w -= 1
        while w < len(words) and words[w][1] <= start:
            w += 1
        for i in range(w, len(words)):
            if words[i][0] >= end:
                break
            score[i] = [max(a, b) for a, b in zip(score[i], p)]
    out, inside = [], set()
    names = list(GROUPS)
    street = names.index("address")
    for a, b in runs([s[-1] >= thresholds["address"] for s in score]):
        if any(score[i][street] >= thresholds["address"] for i in range(a, b)):
            out.append((words[a][0], words[b - 1][1], "address"))
            inside.update(range(a, b))
    for n, kind in enumerate(names):
        if kind != "address":
            marked = [s[n] >= thresholds[kind] and not (kind == "place" and i in inside) for i, s in enumerate(score)]
            out += [(words[a][0], words[b - 1][1], kind) for a, b in runs(marked)]
    return out


def union(text, rules, model):
    words = [m.span() for m in WORD.finditer(text)]
    touched = lambda s, e: frozenset(i for i, (a, b) in enumerate(words) if a < e and s < b)
    rules = {(touched(s, e), k) for s, e, k in rules}
    rules = [[set(w), k] for w, k in rules if w and not any(w < o for o, _ in rules)]
    before = [set(w) for w, _ in rules]
    held, left = set().union(*before) if before else set(), []
    for s, e, kind in model:
        span = touched(s, e)
        over = [i for i, w in enumerate(before) if w & span]
        for i in over:
            rules[i][0] |= span - held
        if not over:
            left.append((s, e, kind))
    by_kind = {}
    for w, k in rules:
        by_kind.setdefault(k, set()).update(w)
    return left + [(words[a][0], words[b - 1][1], k) for k, w in by_kind.items()
                   for a, b in runs([i in w for i in range(len(words))])]
