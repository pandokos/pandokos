"""Draws the people of the scopes and lists the names of Faker: python3 pools.py  (needs what ../build.py needs)

Writes KNOWN_OUT/pools.json. For each pair and half: `corpus`, people drawn by the generator of the texts (../values.py,
other seed), so with its share of names that are ordinary words (about 12% of first names and of surnames); `faker`,
people as Faker draws them, with nothing added. Both only hold names of that half.
"""
import json
import os
import sys
from importlib import import_module
from pathlib import Path

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))
from values import Source  # noqa: E402

PAIRS = ("it-IT", "en-GB", "en-US", "fr-FR", "de-DE", "es-ES")
PEOPLE = 6000


def listed(faker, kinds):
    """Every name of the lists of the provider of a locale."""
    out = set()
    for provider in faker.get_providers():
        for name in dir(provider):
            if name in kinds:
                got = getattr(provider, name)
                out.update(got.keys() if hasattr(got, "keys") else got)
    return sorted(x for x in out if isinstance(x, str) and "{" not in x)


def main():
    out = {"people": {}, "first": {}, "last": {}, "words": {}}
    for pair in PAIRS:
        for half in ("choose", "measure"):
            s = Source(pair, half, None)
            s.f.seed_instance(f"known-{pair}-{half}")
            s.r = s.f.random
            for i, other in enumerate(s.others):
                other.seed_instance(f"known-other-{i}-{pair}-{half}")
            made = []
            while len(made) < PEOPLE:
                parts = {p: t for t, p in s.person("P").pieces if p}
                made.append([parts["given"], parts["family"]])
            out["people"][f"{pair}-{half}-corpus"] = made
            out["people"][f"{pair}-{half}-faker"] = [
                [s.half_word(s.f.first_name), s.half_word(s.f.last_name)] for _ in range(PEOPLE)
            ]
        out["first"][pair] = listed(s.f, ("first_names", "first_names_male", "first_names_female", "first_names_nonbinary"))
        out["last"][pair] = listed(s.f, ("last_names", "last_names_male", "last_names_female"))
        material = import_module(f"material_{pair[:2]}").M
        for half in ("choose", "measure"):
            # names that are also ordinary words, as whoever wrote the texts listed them
            m = material[half]
            out["words"][f"{pair[:2]}-{half}"] = sorted({*m["word"].split("|"), *m["s_word"].split("|")})
        print(pair, len(out["first"][pair]), len(out["last"][pair]))
    path = Path(os.environ.get("KNOWN_OUT", "/tmp/pandokos-kinds/known-out")) / "pools.json"
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(out, ensure_ascii=False), encoding="utf-8")


if __name__ == "__main__":
    main()
