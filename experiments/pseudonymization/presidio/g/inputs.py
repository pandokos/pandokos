"""The inputs of trial B, read from the lists its scripts hold, and the redrawn tax codes of its causes.py."""
import ast

from common_g import LANGS, load, predefined

B = __import__("common_g").HERE.parent / "b"


def of_b(script, *names):
    """Top-level definitions of one of trial B's scripts, without running the rest of it."""
    tree = ast.parse((B / script).read_text(encoding="utf-8"))
    keep = [n for n in tree.body if
            isinstance(n, (ast.FunctionDef, ast.Assign)) and
            (getattr(n, "name", None) in names or any(getattr(t, "id", None) in names for t in getattr(n, "targets", [])))]
    space = {"predefined": predefined, "re": __import__("re")}
    exec(compile(ast.Module(keep, []), script, "exec"), space)
    return [space[x] for x in names]


def sets():
    """{name: [(id, text, gold, category)]}"""
    (C,), (T,), (L,) = (of_b("kinds.py", x) for x in "CTL")
    tree = ast.parse((B / "kinds.py").read_text(encoding="utf-8"))
    node = next(n for n in tree.body if isinstance(n, ast.Assign) and n.targets[0].id == "SETS")
    named = eval(compile(ast.Expression(node.value), "kinds.py", "eval"), {"C": C, "T": T, "L": L})

    def rows(paths):
        return [(f"{p}#{r['id']}", r["text"], r.get("entities", []), r.get("category")) for p in paths for r in load(p)]

    out = {name: rows(paths) for name, paths in named.items()}
    for x in LANGS:
        out[f"languages-{x}"] = rows([f"experiments/pseudonymization/languages/corpus/{x}-measure.jsonl"])

    _, redraw = of_b("causes.py", "right_check", "redraw")
    check = predefined.ItFiscalCodeRecognizer()
    redraw.__globals__["check"] = check
    for name, sources in {"structured-measure": ["structured-measure"], "structured-mistyped": ["structured-mistyped"],
                          "conversations": ["holdout", "test"]}.items():
        new = []
        for f in sources:
            for r in load(C + f + ".jsonl"):
                values = [e for e in r["entities"] if e["label"] == "tax_code"]
                if not values:
                    continue
                text = r["text"]
                for e in values:
                    text = text[:e["start"]] + redraw(text[e["start"]:e["end"]]) + text[e["end"]:]
                new.append((f"{f}#{r['id']}", text, r["entities"], r.get("category")))
        out[f"redrawn-{name}"] = new
    return out
