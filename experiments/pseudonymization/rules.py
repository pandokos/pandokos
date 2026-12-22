"""Rules, and optionally lists of names, around a recognizer.

find(text, spans, lists) returns the final spans. The rules were written looking only at the tuning half.
Offsets are in characters. `lists` comes from knowledge.py, or None to use the rules alone.
"""
import re

TOKEN = re.compile(r"\w+")
PARTICLES = set("di de del dello della dei degli da dal dalla dalle lo la li le d dell dall el al ben bin van von san santa".split())
# Titles and labels after which a name comes.
TITLE = re.compile(
    r"\b(?:sig\.?(?:ra|na)?|signor[ae]?|signorina|dott\.?(?:ssa)?|dottor(?:e|essa)?|dr\.?(?:ssa)?|prof\.?(?:ssa)?|professor(?:e|essa)?|"
    r"avv\.?|avvocato|ing\.?|ingegner[e]?|geom\.?|geometra|arch\.?|architetto|rag\.?|cognome|nome|nominativo|"
    r"a\s+nome(?:\s+di)?|per\s+conto\s+di|intestat[aoie](?:rio)?(?:\s+a)?|mi\s+chiamo|mi\s+chiama)\s*:?\s+", re.I)
STREET = (r"(?:via|v\.|viale|v\.?le|corso|c\.?so|piazza|p\.?z?za|piazzale|p\.?le|piazzetta|largo|l\.go|vico|vicolo|v\.lo|strada|str\.|"
          r"contrada|c\.?da|localit[aà]|loc\.|frazione|fraz\.|lungomare|lungarno|lungotevere|traversa|salita|borgo|calle|rione|galleria)")
NUMBER = r"(?:n(?:r|um|umero)?\s*[.°º]?\s*°?\s*)?\d{1,4}(?:\s*/\s*\w{1,3})?(?:\s*(?:bis|ter|[b-df-hj-np-z])\b)?"
TAIL = (r"(?:\s*,?\s*(?:(?:scala|sc\.?|interno|int\.?|piano|p\.|palazzina|pal\.?|edificio|lotto)\s*(?:n\.?\s*)?(?:\d{1,3}|[a-z])\b|\d{1,2}°?\s*piano))*")
TOWN = r"(?:\s*[,\-–]?\s*\d{5}\s+[^\W\d_][\w']+(?:\s+(?-i:[A-Z][a-z][\w']*))*)?(?:\s*\(\s*[a-z]{2}\s*\))?"
NUMBERED = re.compile(rf"(?<!\w){STREET}\s*(?:[^\W\d][\w'’.]*\s*|\d{{1,2}}\s+(?=[^\W\d])){{1,6}}?(?:km\s*)?,?\s*{NUMBER}{TAIL}{TOWN}", re.I)
NAMED = re.compile(rf"(?<!\w)(?i:{STREET})\s*(?:(?i:d(?:i|ei|el|ella|elle|egli|ello)|dell'|sant'|i|la|le|lo|san|santa)\s*)*(?:[A-Z][\w'’.]*\s*)+")
AFTER = re.compile(rf"\s*,?\s*(?:km\s*)?{NUMBER}{TAIL}{TOWN}|{TAIL}{TOWN}", re.I)
STARTS_STREET = re.compile(rf"\s*{STREET}(?!\w)", re.I)
VERB_LIKE = set("ha è e o che chi non ho sono sta viene arriva per con a in il i gli un una mi si ci ma se".split())


def find(text, spans, lists=None, threshold=.5, weak=.15):
    marks = [(m.start(), m.end()) for m in TOKEN.finditer(text)]
    words = [text[a:b] for a, b in marks]
    low = [w.lower() for w in words]
    n = len(words)
    shouted = text.isupper()

    def apart(i, j):
        return bool(re.search(r"[.,;:!?\n]", text[marks[i][1]:marks[j][0]]))

    name, place, hint = [False] * n, [False] * n, [0.0] * n

    for start, end, value in spans:
        street = bool(STARTS_STREET.match(text[start:end]))
        for i, (a, b) in enumerate(marks):
            if a < end and b > start:
                hint[i] = max(hint[i], value)
                if value >= threshold:
                    (place if street else name)[i] = True

    def cover(start, end):
        for i, (a, b) in enumerate(marks):
            if a < end and b > start:
                place[i] = True

    for m in NUMBERED.finditer(text):
        cover(*m.span())
    for m in NAMED.finditer(text):
        cover(*m.span())
        more = AFTER.match(text, m.end())
        if more:
            cover(m.start(), more.end())
    # An address already found takes its number, staircase and town.
    for i in range(n):
        if place[i] and (i + 1 == n or not place[i + 1]):
            more = AFTER.match(text, marks[i][1])
            if more and more.end() > marks[i][1]:
                cover(marks[i][0], more.end())

    def wordlike(i):
        return i < n and words[i][0].isalpha() and len(words[i]) > 1

    # After a title or a label: one word, more if they have a capital or belong to a surname with a particle.
    for m in TITLE.finditer(text):
        i = next((k for k, (a, _) in enumerate(marks) if a >= m.end()), n)
        taken = 0
        while wordlike(i) and taken < 3 and low[i] not in VERB_LIKE and not TITLE.match(text, marks[i][0]):
            if low[i] in PARTICLES:
                if not wordlike(i + 1):
                    break
            elif words[i][0].isupper() or (taken == 0 and not (lists and low[i] in lists.common and not lists.known(low[i]))):
                taken += 1
            else:
                break
            name[i] = True
            i += 1
            if i < n and apart(i - 1, i):
                break

    if lists:
        for i in range(n):
            if place[i] or name[i] or len(low[i]) < 2:
                continue
            capital = words[i][0].isupper() and not words[i].isupper()
            inside = i and not re.search(r"[.!?:\n]", text[marks[i - 1][1]:marks[i][0]])
            if hint[i] >= weak and lists.known(low[i]):
                name[i] = True
            elif lists.sure_first(low[i]):
                name[i] = True
            elif lists.sure_last(low[i]) and (capital and i or n == 1):
                name[i] = True
            elif capital and inside and lists.known(low[i]) and low[i] not in lists.towns and low[i] not in PARTICLES:
                name[i] = True
        # Name and surname side by side, either order, even when both are common words.
        for i in range(n):
            for j in (i + 1, i + 2, i + 3):
                if j < n and not any(place[i:j + 1]) and not apart(i, j):
                    for a, b in ((range(i, i + 1), range(i + 1, j + 1)), (range(i, j), range(j, j + 1))):
                        for f, s in ((a, b), (b, a)):
                            if len(f) == 1 and lists.pair(low[f[0]], [low[k] for k in s],
                                                         not shouted and words[f[0]][0].isupper() and words[s[-1]][0].isupper()):
                                for k in (*f, *s):
                                    name[k] = True

    # Surnames with an apostrophe. Two capitals are enough ("Dell'Olio", unlike "Dell'olio"); in lower case the
    # whole surname must be in the lists and its second part must not be an ordinary word.
    for m in re.finditer(r"(?<!\w)(d|dell|dall|degl|dagl)['’](\w{3,})", text, re.I):
        listed = lists and f"{m[1]} {m[2]}".lower() in lists.last and m[2].lower() not in lists.common
        if listed or m[1][0].isupper() and m[2].istitle():
            for i, (a, b) in enumerate(marks):
                if a < m.end() and b > m.start() and not place[i]:
                    name[i] = True

    # Particles: joined to the name when written with a capital, or between two parts of it.
    changed = True
    while changed:
        changed = False
        for i in range(n):
            if name[i] or low[i] not in PARTICLES or i + 1 >= n:
                continue
            near = not apart(i, i + 1)
            glued = text[marks[i][1]] in "'’"
            if near and name[i + 1] and (words[i][0].isupper() and not shouted or glued or (i and name[i - 1])):
                name[i] = changed = True

    # A name has no digits. Without this, the dates and times of structured data are taken for personal data.
    keep = [place[i] or name[i] and not any(c.isdigit() for c in words[i]) for i in range(n)]
    return [[a, b, 1.0] for (a, b), k in zip(marks, keep) if k]


class Lists:
    """Names and surnames, with the words that are also ordinary Italian."""

    def __init__(self, data):
        self.first, self.last = set(data["first"]), set()
        self.common, self.towns = data["vocab"], set(data["comuni"])
        for s in data["last"]:
            self.last.add(re.sub(r"['’]\s*", " ", s))
        self.first = {w for w in self.first if len(w) > 1 and w not in PARTICLES}

    def known(self, w):
        return w in self.first or w in self.last

    def sure_first(self, w):
        return len(w) > 2 and w in self.first and w not in self.common and w not in self.towns

    def sure_last(self, w):
        return len(w) > 3 and w in self.last and w not in self.common and w not in self.towns

    def pair(self, first, last, capitals):
        if first not in self.first or " ".join(last) not in self.last or last[-1] in PARTICLES:
            return False
        seen = max(self.common.get(w, 0) for w in (last[-1], first))
        return capitals and seen < 2000 or seen < 300 and (first not in self.common or last[-1] not in self.common)
