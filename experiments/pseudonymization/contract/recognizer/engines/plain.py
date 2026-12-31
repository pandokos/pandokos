"""Engine N as measured: the patterns of v0.7, `phonenumbers` outside Italy, and the shapes of the countries."""
from engines import lean, v07

# The kinds of v0.7 and the rules of the modules that answer for the same.
OF = {"iban": "iban", "card": "card", "email": "email", "phone": "phone", "tax_code": "it_cf", "vat": "it_vat"}
ANYWHERE = ("iban", "card", "email")


class Engine(lean.Engine):
    name = "plain"

    def __init__(self, modules):
        # The addresses of the web, of the network and the dates are left to the model, as they were when it was measured.
        super().__init__(modules, lambda r: r.stock or r.name in ANYWHERE)

    def find(self, text, rules, country, spans):
        asked = {r.name: r for r in rules}
        kinds = {k for k, name in OF.items() if name in asked and (country == "IT" or k in ANYWHERE)}
        found = [(a, b, asked[OF[k]]) for a, b, k in v07.find(text, kinds)] if kinds else []
        rest = [r for r in rules if not (r.kind == "phone" and country == "IT")]
        return found + super().find(text, rest, country, spans)[0], spans
