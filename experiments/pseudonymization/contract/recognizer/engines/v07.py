"""The v0.7 patterns (Go packages pattern and canon) ported to plain Python: find(text) -> [(start, end, kind)].

Positions are in characters. The Go code measures some bounds in bytes; here they are in characters. The writing
system of a letter is read from its Unicode name, since the standard library has no script property.
"""
import bisect
import re
import unicodedata

from engines.v07_checks import (PHONE_WORDS, VAT_WORDS, card_checked, card_shape, iban_checked, iban_shape, is_digit,
                        italian_iban, key_of, luhn, office_known, tax_code_checked, tax_code_shape, vat_checked,
                        vat_shape)

KINDS = ["iban", "tax_code", "card", "vat", "phone", "email"]  # also the order of preference on equal length
# shape, checksum, what is taken although the checksum is wrong
ROWS = [("iban", iban_shape, iban_checked, italian_iban), ("tax_code", tax_code_shape, tax_code_checked, tax_code_shape),
        ("card", card_shape, card_checked, None), ("vat", vat_shape, vat_checked, None)]

# Go's RE2 expressions, unchanged but for the anchors: fullmatch here, since $ of Python accepts a final line break.
A_TIME = r"(?:[01][0-9]|2[0-3])(?:[:.][0-5][0-9]){1,2}"
AMOUNT = re.compile(r"[0-9]{1,3}(?:[. ][0-9]{3})+")
CLOCK = re.compile(A_TIME + r"(?:-" + A_TIME + r")?")

LONGEST_LOCAL, LONGEST_DOMAIN, LONGEST_EMAIL = 64, 253, 318
ELISIONS = {"d", "dell", "dall", "l", "m", "n", "o", "sant", "de", "degl", "dagl"}
EURO = "\u20ac"
UNSPACED = ("CJK", "HIRAGANA", "KATAKANA", "HANGUL", "THAI", "LAO", "KHMER", "MYANMAR")
ALPHABETS = ("LATIN", "CYRILLIC", "GREEK", "ARABIC", "HEBREW")


def mark(c):
    return c > "\x7f" and unicodedata.category(c) == "Mn"


def identifier(c):
    return c.isalpha() or c.isdecimal() or mark(c)


def escape_at(text, i):
    return i + 3 <= len(text) and text[i] == "%" and all(c in "0123456789abcdefABCDEF" for c in text[i + 1:i + 3])


def alphabet(c):
    if c < "\x80":
        return 1 if c.isalpha() else 0
    name = unicodedata.name(c, "")
    if name.startswith(UNSPACED):
        return -1
    return next((n + 1 for n, a in enumerate(ALPHABETS) if name.startswith(a)), 0)


def joined(text, i):
    """Whether the two sides of position i go on one word or number."""
    if i <= 0 or i >= len(text) or i >= 3 and escape_at(text, i - 3):
        return False
    after, j = text[i], i - 1
    if mark(after):
        return identifier(text[j])
    while j > 0 and mark(text[j]):
        j -= 1
    before = text[j]
    if not identifier(before) or not identifier(after):
        return False
    if before.isdecimal() and after.isdecimal():
        return True
    if before.isdecimal():
        return alphabet(after) == 1
    if after.isdecimal():
        return alphabet(before) == 1
    a = alphabet(before)
    return a >= 0 and a == alphabet(after)


def groups(text):
    """The runs of neighbouring groups of letters and digits that could be an identifier."""
    run = []

    def flush():
        for i in range(len(run)):
            length, digits = 0, False
            for j in range(i, len(run)):
                length += run[j][2]
                digits = digits or run[j][3]
                if length > 40 and not (i == 0 and j == len(run) - 1):
                    if i != 0:
                        break
                    continue
                if digits:
                    yield run[i][0], run[j][1]
        run.clear()

    i = 0
    while i < len(text):
        if escape_at(text, i):
            i += 3
            continue
        if not identifier(text[i]):
            i += 1
            continue
        start, digit = i, False
        while i < len(text) and identifier(text[i]) and (i == start or joined(text, i)):
            digit = digit or text[i].isdecimal()
            i += 1
        if run and text[run[-1][1]:start] not in (" ", ".", "-"):
            yield from flush()
        run.append((start, i, i - start, digit))
    yield from flush()


def neighbours(between):
    if len(between) == 1:
        return between in " .-/()+"
    return len(between) == 2 and between[0] != between[1] and all(c in " .-/()+" for c in between)


def phone_candidates(text):
    """The runs of neighbouring groups of digits that have the digits of a phone, with the + before them."""
    runs, i = [], 0
    while i < len(text):
        if escape_at(text, i):
            i += 3
        elif is_digit(text[i]):
            j = i + 1
            while j < len(text) and is_digit(text[j]):
                j += 1
            runs.append((i, j))
            i = j
        else:
            i += 1
    for i, (start, _) in enumerate(runs):
        if joined(text, start):
            continue
        n = 0
        for j in range(i, len(runs)):
            a, end = runs[j]
            if j > i and not neighbours(text[runs[j - 1][1]:a]) or n + end - a > 15:
                break
            n += end - a
            if n < 6 or joined(text, end):
                continue
            if start > 0 and text[start - 1] == "+" and (start == 1 or not is_digit(text[start - 2])):
                yield start - 1, end
            if start >= 3 and text[start - 3:start].upper() == "%2B":
                yield start, end
            yield start, end


# ---- what has the digits of a phone and is something else

def chains(text, separators, plus):
    i = 0
    while i < len(text):
        if is_digit(text[i]):
            start = i
            while True:
                while i < len(text) and is_digit(text[i]):
                    i += 1
                after = i
                if after < len(text) and text[after] in separators:
                    after += 1
                if plus and after < len(text) and text[after] == "+":
                    after += 1
                if after == i or after >= len(text) or not is_digit(text[after]):
                    break
                i = after
            yield start, i
        i += 1


def matching(text, separators, accepts):
    return [(a, b) for a, b in chains(text, separators, False) if accepts(text[a:b])]


def around(spans, i):
    at = bisect.bisect_left(spans, i + 1, key=lambda s: s[1])
    return None if at == len(spans) or spans[at][0] > i else spans[at]


def touches(spans, start, end):
    return around(spans, start) is not None or around(spans, end - 1) is not None


def is_date(s):
    sep = next((c for c in s if c in "/.-"), None)
    parts = s.split(sep) if sep else []
    if len(parts) != 3:
        return False
    day, month, year = parts
    if len(day) == 4:
        day, year = year, day

    def within(x, low, high):
        return x.isdigit() and len(x) <= 2 and low <= int(x) <= high

    if not within(day, 1, 31) or not within(month, 1, 12):
        return False
    if len(year) == 2:
        return year.isdigit()
    return len(year) == 4 and year.isdigit() and "1900" <= year <= "2099"


def date_or_time(run):
    return is_date(run) or CLOCK.fullmatch(run) is not None


def long_in_short_groups(run):
    n = group = longest = 0
    for c in run:
        if not is_digit(c):
            group = 0
            continue
        n, group = n + 1, group + 1
        longest = max(longest, group)
    return n >= 13 and longest <= 6


def ends_with_word(text, words):
    for word in words:
        at = len(text) - len(word)
        if at >= 0 and text[at:].lower() == word and (at == 0 or not (text[at - 1].isalpha() or
                                                                     text[at - 1].isdecimal())):
            return True
    return False


def announced(text, end, words):
    """Whether text[:end] ends with a word, then at most five characters of space, punctuation or symbols."""
    for _ in range(6):
        c = text[end - 1] if end else ""
        if (c.isalpha() or c == ".") and ends_with_word(text[max(0, end - 32):end], words):
            return True
        if not c or not (c.isspace() or unicodedata.category(c)[0] in "PS"):
            return False
        end -= 1
    return False


def money(text, start, end):
    before = text[max(0, start - 8):start].removesuffix(" ")
    if before.endswith(EURO) or ends_with_word(before, ("eur", "euro")):
        return True
    after = text[end:end + 16]
    if len(after) >= 3 and after[0] == "," and is_digit(after[1]) and is_digit(after[2]):
        after = after[3:]
    after = after.removeprefix(" ")
    if after.startswith(EURO):
        return True
    return any(after[:len(w)].lower() == w and not (after[len(w):len(w) + 1].isalpha() or
                                                   after[len(w):len(w) + 1].isdecimal()) for w in ("eur", "euro"))


def stamped(text, start, end):
    return (start >= 2 and text[start - 1] == "_" and is_digit(text[start - 2]) or
            end + 1 < len(text) and text[end] == "_" and is_digit(text[end + 1]))


def phone_digits(written):
    digits = "".join(c for c in written if is_digit(c))
    if written.startswith("+"):
        return digits, True
    if written[:3] in ("%2B", "%2b"):
        return digits[1:], True
    if digits.startswith("00"):
        return digits[2:], True
    return digits, False


def numbered(digits, international):
    if international:
        if not digits.startswith("39"):
            return 8 <= len(digits) <= 15
        digits = digits[2:]
    n = len(digits)
    if n == 0:
        return False
    if digits[0] == "3":
        return n in (9, 10)
    if digits[0] == "0":
        return 6 <= n <= 11
    if digits[0] == "8":
        return 6 <= n <= 10
    return False


class Others:
    """The dates, amounts, long numbers and runs of phones of a text."""

    def __init__(self, text, groups_text):
        self.text, self.groups = text, groups_text
        self.dates = matching(text, "/.:-", date_or_time)
        self.amounts = matching(text, ". ", AMOUNT.fullmatch)
        self.long = matching(text, " .-", long_in_short_groups)
        self.split, self.phones = [], []
        identifiers = None
        for start, end in chains(text, " ./-", True):
            phones = self.phones_of(start, end)
            if not phones:
                continue
            if identifiers is None:
                identifiers = ibans(text)
            at = around(identifiers, end - 1)
            if at and at[0] <= start:
                continue
            self.split.append((start, end))
            self.phones += phones

    def hold(self, start, end, digits, international):
        written = self.text[start:end]
        if self.cut(start, end) or stamped(self.text, start, end):
            return True
        if international:
            return False
        if touches(self.dates, start, end):
            return True
        if around(self.amounts, start) and (len(digits) < 9 or "." in written):
            return True
        return money(self.text, start, end)

    def cut(self, start, end):
        """Whether the candidate is a piece of a long number made of short groups."""
        span = around(self.long, end - 1)
        if not span or self.text[start] == "+" or start <= span[0] and end >= span[1] or \
                0 < start < span[0] and self.text[start - 1] == "(":
            return False
        return start > span[0] or not self.text[start:end].startswith("00")

    def left_out(self, start, end):
        if around(self.split, start):
            return True
        span = around(self.phones, end - 1)
        return span is not None and end < span[1]

    def phones_of(self, start, end):
        """The phones of a run too long to be one, those that hold the most of its digits."""
        text = self.text
        found, total, i = [], 0, start
        while i < end:
            if is_digit(text[i]):
                a, plus = i, i > 0 and text[i - 1] == "+"
                while i < end and is_digit(text[i]):
                    i += 1
                total += i - a
                found.append((a, i, plus))
            i += 1
        if total < 13 or joined(text, start) or card_written(found) or \
                total <= 19 and card_checked("".join(c for c in text[start:end] if is_digit(c))):
            return []
        usable = len(found) - (1 if joined(text, end) else 0)
        most, after = [0] * (len(found) + 1), [0] * len(found)
        for i in range(usable - 1, -1, -1):
            most[i] = most[i + 1]
            at = found[i][0] - found[i][2]
            written = ""
            for j in range(i, usable):
                a, b, plus = found[j]
                if j > i and plus or len(written) + b - a > 15:
                    break
                written += text[a:b]
                held = len(written) + most[j + 1]
                if len(written) >= 6 and held >= most[i] and self.phone(at, b, written, found[i][2]):
                    most[i], after[i] = held, j + 1
        out, i = [], 0
        while i < len(found):
            if not after[i]:
                i += 1
                continue
            if i == 0 and after[i] == len(found):
                return []
            out.append((found[i][0] - found[i][2], found[after[i] - 1][1]))
            i = after[i]
        return out

    def phone(self, start, end, written, plus):
        if announced(self.groups, start, PHONE_WORDS):
            return True
        digits, international = written, plus
        if not plus and written.startswith("00"):
            digits, international = written[2:], True
        if not numbered(digits, international):
            return False
        if international:
            return True
        part = self.text[start:end]
        return not touches(self.dates, start, end) and not money(self.text, start, end) and \
            (not AMOUNT.fullmatch(part) or len(digits) >= 9 and "." not in part)


def card_written(found):
    def size(i):
        return found[i][1] - found[i][0] if i < len(found) else 0

    return any(size(i) == 4 and (size(i + 1) == 4 and size(i + 2) == 4 and 1 <= size(i + 3) <= 4 or
                                 size(i + 1) == 6 and size(i + 2) in (4, 5)) for i in range(len(found)))


def ibans(text):
    out = []
    for start, end in groups(text):
        written = text[start:end]
        if iban_shape(written) and iban_checked(key_of(written)):
            if out and start < out[-1][1]:
                out[-1][1] = max(out[-1][1], end)
            else:
                out.append([start, end])
    return out


# ---- e-mail addresses

def local_char(c):
    return c.isalpha() or c.isdecimal() or c in "._%+-" or mark(c)


def elided(text, low, end):
    start = end
    while start > low:
        c = text[start - 1]
        if not c.isalpha() and not mark(c):
            if local_char(c) and c not in "._-+%":
                return False
            break
        start -= 1
    return text[start:end].lower() in ELISIONS


def local_start(text, low, at):
    start = at
    while start > low and at - start <= LONGEST_EMAIL:
        c = text[start - 1]
        if not local_char(c):
            if c not in "'\u2019" or start == at or not local_char(text[start]) or not elided(text, low, start - 1):
                break
        start -= 1
    return start


def domain_after(text, at, room):
    domain = glued = ""
    start = label = at + 1
    dots = letters = 0
    only_letters, digit_next, hyphen = True, False, False
    to, n = start, 0
    while to - start <= room and n <= LONGEST_DOMAIN:
        c = text[to] if to < len(text) else ""
        inside = bool(c) and (identifier(c) or c in ".-")
        if not inside or c in ".-":
            if to == label or text[to - 1] == "-":
                if not inside or c == "." or to == label:
                    break
            elif dots > 0 and 2 <= letters <= 24 and (only_letters or digit_next and not hyphen):
                if only_letters:
                    domain = text[start:to]
                else:
                    glued = text[start:to]
            if not inside:
                break
            if c == ".":
                label, dots, letters = to + 1, dots + 1, 0
                only_letters, digit_next, hyphen = True, False, False
                to, n = to + 1, n + 1
                continue
            hyphen = True
        if c.isalpha() and only_letters:
            letters += 1
        else:
            digit_next = digit_next or only_letters and c.isdecimal()
            only_letters = False
        to, n = to + 1, n + 1
    return domain or glued


def emails(text):
    taken = at = 0
    while True:
        at = text.find("@", at)
        if at < 0:
            return
        start = local_start(text, taken, at)
        if at - start <= LONGEST_EMAIL:
            local = text[start:at].lstrip(".-")
            if local and len(local) <= LONGEST_LOCAL:
                domain = domain_after(text, at, LONGEST_EMAIL - len(local) - 1)
                if domain:
                    taken = at + 1 + len(domain)
                    yield at - len(local), taken
        at += 1


# ---- the whole

def flatten(text):
    """(groups, lines, at): every tab, line break and space of any width as one character; at maps back."""
    lines, at, i = [], [], 0
    while i < len(text):
        c, size = text[i], 1
        if c == "\r" and text[i + 1:i + 2] == "\n":
            c, size = "\n", 2
        elif c == "\r" or c == "\n":
            c = "\n"
        elif c == "\t" or c > "\x7f" and unicodedata.category(c) == "Zs":
            c = " "
        lines.append(c)
        at.append(i)
        i += size
    at.append(len(text))
    lines = "".join(lines)
    return lines.replace("\n", " "), lines, at


def candidates(text):
    found = [(a, b, "email") for a, b in emails(text)]
    flat, lines, at = flatten(text)

    def add(a, b, kind):
        found.append((at[a], at[b], kind))

    others = Others(lines, flat)
    for a, b in others.phones:
        add(a, b, "phone")
    for begin, end in phone_candidates(flat):
        if others.left_out(begin, end):
            continue
        start = begin
        if start > 0 and flat[start - 1] == "(" and ")" in flat[start:end] and "(" not in flat[start:end]:
            start -= 1
        digits, international = phone_digits(flat[begin:end])
        if announced(flat, start, PHONE_WORDS) or \
                numbered(digits, international) and not others.hold(begin, end, digits, international):
            add(start, end, "phone")
    dates = others.dates
    for start, end in groups(flat):
        if end - start < 11:
            continue
        written = flat[start:end]
        for kind, shape, checked, near in ROWS:
            if not shape(written) or kind in ("vat", "card") and touches(dates, start, end):
                continue
            key = key_of(written)
            if checked(key) and (kind != "vat" or office_known(key) or announced(flat, start, VAT_WORDS)) or \
                    near and near(key):
                add(start, end, kind)
    return found


def find(text, kinds=KINDS):
    """The matches, sorted and not overlapping: the longest of those that overlap, joined with what it leaves out."""
    every = [c for c in candidates(text) if c[2] in kinds]
    every.sort(key=lambda m: (-len(text[m[0]:m[1]].encode("utf-8", "surrogatepass")), KINDS.index(m[2]), m[0]))
    owner = [-1] * len(text)
    out, lost = [], []

    def give(n):
        a, b, _ = out[n]
        owner[a:b] = [n] * (b - a)

    def uncovered(a, b):
        return any(owner[i] < 0 and (text[i].isalpha() or text[i].isdecimal()) for i in range(a, b))

    for a, b, kind in every:
        if owner[a] >= 0 or owner[b - 1] >= 0:
            lost.append((a, b, kind))
            continue
        out.append([a, b, kind])
        give(len(out) - 1)
    for a, b, kind in lost:
        if not uncovered(a, b):
            continue
        over, low, high = [], a, b
        for i in range(a, b):
            n = owner[i]
            if n < 0 or over and over[-1] == n:
                continue
            over.append(n)
            low, high = min(low, out[n][0]), max(high, out[n][1])
        first = min(over)
        kind = out[first][2]
        if len(text[low:high].encode("utf-8", "surrogatepass")) <= LONGEST_EMAIL:
            for n in over:
                out[n][1] = out[n][0]
            out[first] = [low, high, kind]
            give(first)
            continue
        i = a
        while i < b:
            if owner[i] < 0:
                j = i + 1
                while j < b and owner[j] < 0:
                    j += 1
                if uncovered(i, j):
                    out.append([i, j, kind])
                    give(len(out) - 1)
                i = j
            i += 1
    return sorted((tuple(m) for m in out if m[0] != m[1]), key=lambda m: m[0])
