"""The port against the Go patterns on random invented strings: how many texts differ. No corpus is read."""
import random
import sys

from common_g import go
from v07 import find

PIECES = ["342", "000", "1234", "0039", "+39", "02", "800", "4111", "1111", "12", "03", "2024", "08", "30", "00",
          "1", "7", "99", "60", "0542811101000000123456", "IT", "it", "X", "A", "RSS", "MRA", "80A01", "M999", "H501",
          "U", "6101943", "0602", "IT60", "X054", "281", "DE89", "3704", "p.iva", "tel", "cell", "vat", "CF:", "eur",
          "\u20ac", "numero", "via", "mario", "rossi", "d'", "dell\u2019", "@", "@", "example", ".com", ".it",
          "%2B", "%3D", "_", "(", ")", "'", '"', ":", "=", ",", "e", "\u00e8", "\u65e5", "\u0301", "\u0434"]
SEPS = ["", "", "", " ", " ", " ", ".", "-", "/", ":", "\t", "\n", "\r\n", "\u00a0", "\u202f", "  ", " (", ") "]
VALID = ["4111111111111111", "5500 0000 0000 0004", "IT60X0542811101000000123456", "IT60 X054 2811 1010 0000 0123 456",
         "RSSMRA80A01H501U", "RSS MRA 80A01 H501U", "12345678903", "IT 12345678903", "01234567897", "342 000 1234",
         "+44 20 7946 0958", "nome.cognome@example.com", "d'angelo@posta.it", "12/03/2024", "10:30", "1.234,56",
         "3400000000000000009", "378282246310005"]


def text(rng):
    out = []
    for _ in range(rng.randint(1, 14)):
        out.append(rng.choice(VALID) if rng.random() < .15 else rng.choice(PIECES))
        out.append(rng.choice(SEPS))
    return "".join(out)


DIGITS = ["1", "12", "123", "1234", "342", "3420001234", "0039", "+39", "02", "800", "4111", "30", "2024", "08", "00",
          "000", "99999", "12345678903", "IT60", "X", "eur", "\u20ac", ",00", "tel", "@a.it"]
MARKS = [" ", " ", " ", " ", ".", "-", "/", ":", "\n", "\t", "+", "_", "", " (", ") ", ", "]


def digits(rng):
    """Mostly groups of digits: the runs of phones, dates and amounts."""
    return "".join(rng.choice(DIGITS) + rng.choice(MARKS) for _ in range(rng.randint(1, 18)))


if __name__ == "__main__":
    total = differ = 0
    for seed in range(int(sys.argv[1]), int(sys.argv[2])):
        rng = random.Random(seed)
        make = digits if seed % 3 == 0 else text
        rows = [(str(i), make(rng)) for i in range(20000)]
        g = go(rows)
        bad = [(t, find(t), [(f["start"], f["end"], f["kind"]) for f in g[i]["all"]]) for i, t in rows]
        bad = [b for b in bad if b[1] != b[2]]
        total, differ = total + len(rows), differ + len(bad)
        for t, p, q in sorted(bad, key=lambda b: len(b[0]))[:4]:
            print(repr(t), "\n   python", p, "\n   go    ", q)
    print("invented strings", total, "differ", differ)
