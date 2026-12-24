"""The trial of a custom expression for dates of birth, on invented sentences: python3 birthdates.py
Standard library only, fixed seed. It prints the expression and three shares with their 95% Wilson intervals."""
import math
import random
import re

# Valid in Go's regexp and in Python's: the date is the group "value". The words are those of the design; a month
# written in letters is any word of 4 to 9 letters, so that the expression stays within the limits of a policy.
EXPRESSION = (r"""(?i)\b(?:nat[oa](?: a [a-zàèéìòù' ]{2,30}?)? il|data di nascita|data_nascita|birth_date|dob)[ :="']{0,4}"""
              r"""(?P<value>\d{1,2}[/.-]\d{1,2}[/.-]\d{2,4}|\d{4}-\d\d-\d\d|\d{1,2} [a-z]{4,9} \d{4})""")

MONTHS = "gennaio febbraio marzo aprile maggio giugno luglio agosto settembre ottobre novembre dicembre".split()

# A date of birth announced by the words or keys of the expression.
ANNOUNCED = [
    "sono nato il {d} e vorrei iscrivermi", "nata il {d}, prima visita", "nato a Trieste il {d}", "mia figlia è nata a Reggio Calabria il {d}",
    "data di nascita {d}", "Data di nascita: {d}", '{{"data_nascita": "{d}"}}', '{{"birth_date":"{d}","tipo":"nuovo"}}',
    "dob={d}", "paziente nato il {d} con ricetta",
]
# A date of birth announced in another way.
OTHER_BIRTH = [
    "sono del {d} e cerco un corso", "ho compiuto trent'anni il {d}", "classe {d}, già tesserato", "compleanno: {d}",
    "compio gli anni il {d}", "sono venuta al mondo il {d}", "nascita {d}", "mio figlio è nato proprio il {d}",
    "nato il giorno {d}", "nata nel comune di Mantova in data {d}",
]
# Another date. The last two hold the words of the expression and date no birth: a trial without them would
# say nothing of what the words alone cannot tell apart.
OTHER = [
    "l'appuntamento è il {d}", "fattura del {d}", "il contratto scade il {d}", "consegna prevista {d}",
    "ci siamo visti il {d}", "rinnovo entro il {d}", "data del ricovero: {d}", '{{"created_at": "{d}"}}',
    "ho pagato il {d}", "le ferie iniziano il {d}", "l'ordine è partito il {d}", "documento rilasciato il {d}",
    "riunione spostata al {d}", "garanzia valida fino al {d}", "data di consegna {d}", "chiusi il {d}",
    "iscritto dal {d}", "visita di controllo fissata il {d}", "il club è nato il {d} in centro", "la nostra ditta è nata a Parma il {d}",
]


def date(r):
    day, month, year = r.randint(1, 28), r.randint(1, 12), r.randint(1935, 2024)
    return r.choice([f"{day:02}/{month:02}/{year}", f"{day}/{month}/{year}", f"{day:02}-{month:02}-{year}", f"{day:02}.{month:02}.{year % 100:02}",
                     f"{year}-{month:02}-{day:02}", f"{day} {MONTHS[month - 1]} {year}"])


def sentences(r, templates, count):
    """(text, start and end of the date) for count sentences."""
    out = []
    for i in range(count):
        value = date(r)
        text = templates[i % len(templates)].format(d=value)
        start = text.index(value)
        out.append((text, start, start + len(value)))
    return out


def interval(k, n):
    z = 1.959964
    centre, half = k / n + z * z / (2 * n), z * math.sqrt(k / n * (1 - k / n) / n + z * z / (4 * n * n))
    return (centre - half) / (1 + z * z / n), (centre + half) / (1 + z * z / n)


def main():
    r = random.Random(1641)
    announced, unannounced, other = sentences(r, ANNOUNCED, 500), sentences(r, OTHER_BIRTH, 500), sentences(r, OTHER, 1000)
    # \b and \d are those of ASCII, as in Go.
    pattern = re.compile(EXPRESSION.removeprefix("(?i)"), re.IGNORECASE | re.ASCII)

    def exact(row):
        return any(m.span("value") == row[1:] for m in pattern.finditer(row[0]))

    print(EXPRESSION)
    for what, k, n in (("announced dates of birth found", sum(map(exact, announced)), 500),
                       ("all dates of birth found", sum(map(exact, announced + unannounced)), 1000),
                       ("other dates taken", sum(1 for row in other if pattern.search(row[0])), 1000)):
        low, high = interval(k, n)
        print(f"{what}: {k} of {n}, {k / n:.1%} ({low:.1%} to {high:.1%})")


if __name__ == "__main__":
    main()
