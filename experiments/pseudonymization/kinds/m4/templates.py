"""Which sentence each value was put into: python3 templates.py

The texts do not say it, and values of one sentence are not independent. The builder runs again with a note on each
value, and its texts are compared with the files: a difference stops the script. Writes M4_OUT/templates-<pair>-<half>.json:
for each text, the sentence of each value (a log line is a sentence; a field is its shape and its name). Needs the
packages of ../README.md at those versions. Prints counts only.
"""
import json
import sys

from halves import HALVES, M4, PAIRS, rows

sys.path.insert(0, str(sys.path[0] + "/.."))
import build  # noqa: E402


class Noted(build.Builder):
    def fill(self, template, kind=None, code=None):
        out = super().fill(template, kind, code)
        for x in out:
            if x[0] == "value":
                self.note[id(x[2])] = (x[2], template)
        return out

    def field(self, kind, sound=lambda text: True, code=None):
        got = super().field(kind, sound, code)
        self.note[id(got[2][2])] = (got[2][2], "field " + got[0])
        return got

    def add(self, segments, form, tags=(), styles=(58, 27, 5, 10), inside=()):
        shape = next((t for t in tags if t.startswith("shape-")), "")
        mine = []
        for x in segments:
            if x[0] == "value" and not isinstance(x, str):
                what = self.note.get(id(x[2]), (None, "signature" if "signature" in x[3] else "speaker"))[1]
                mine.append(f"{shape} {what}" if what.startswith("field ") else what)
        done = super().add(segments, form, tags, styles, inside)
        if done:
            self.rows[-1]["templates"] = mine
        return done

    def __init__(self, *args):
        self.note = {}
        super().__init__(*args)


for pair in PAIRS:
    for half in HALVES:
        mine, there = Noted(pair, half).build(), rows(pair, half)
        names = [r.pop("templates", []) for r in mine]
        if mine != there:
            sys.exit(f"{pair}-{half}: the texts built are not those of the folder")
        assert all(len(n) == len(r["entities"]) for n, r in zip(names, there))
        (M4 / f"templates-{pair}-{half}.json").write_text(json.dumps(names))
        print(pair, half, len(there), "texts equal;", len({x for n in names for x in n}), "sentences and fields")
