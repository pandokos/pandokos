"""Lines of Python of each piece: not empty, not a comment, not a docstring: python3 lines.py"""
import ast
import io
import tokenize

from halves import HERE

EXP = HERE.parents[1]
SKIP = {tokenize.COMMENT, tokenize.NL, tokenize.NEWLINE, tokenize.INDENT, tokenize.DEDENT, tokenize.ENCODING, tokenize.ENDMARKER}


def lines(path, only=None):
    text = path.read_text(encoding="utf-8")
    tree = ast.parse(text)
    used = {n for t in tokenize.generate_tokens(io.StringIO(text).readline) if t.type not in SKIP
            for n in range(t.start[0], t.end[0] + 1)}
    for node in ast.walk(tree):
        if isinstance(node, (ast.Module, ast.ClassDef, ast.FunctionDef)) and ast.get_docstring(node):
            used -= set(range(node.body[0].lineno, node.body[0].end_lineno + 1))
    if only:
        used &= {n for x in tree.body if getattr(x, "name", None) in only for n in range(x.lineno, x.end_lineno + 1)}
    return len(used)


both = {"national codes: table and checks (m2/codes.py)": lines(EXP / "kinds/m2/codes.py"),
        "running the network (languages/run.py, class Model)": lines(EXP / "languages/run.py", {"Model"}),
        "reading of the model, joining, union (stack_words.py)": lines(HERE / "stack_words.py")}
P = {"shapes in Presidio's classes (g/p1.py, with an unused variant)": lines(EXP / "presidio/g/p1.py"),
     "the table in Presidio (m2/on_presidio.py)": lines(EXP / "kinds/m2/on_presidio.py"),
     "assembly (rules.py: stock, shapes, phones, table; stacks.py: presidio_stack)":
         lines(HERE / "rules.py", {"stock", "shapes", "phones", "table"}) + lines(HERE / "stacks.py", {"presidio_stack"})}
N = {"v0.7 patterns ported (g/v07.py)": lines(EXP / "presidio/g/v07.py"),
     "v0.7 checks ported (g/v07_checks.py)": lines(EXP / "presidio/g/v07_checks.py"),
     "the table alone (m2/plain.py)": lines(EXP / "kinds/m2/plain.py"),
     "assembly (rules.py: plain, library; stacks.py: plain_stack)":
         lines(HERE / "rules.py", {"plain", "library"}) + lines(HERE / "stacks.py", {"plain_stack"})}
for name, part in (("both", both), ("P only", P), ("N only", N)):
    for what, n in part.items():
        print(f"| {name} | {what} | {n} |")
print(f"| P | total | {sum(both.values()) + sum(P.values())} |\n| N | total | {sum(both.values()) + sum(N.values())} |")
print("| P, if the Italian module is added | names (c/modules) |", lines(EXP / "presidio/c/modules/pandokos_modules/__init__.py"), "|")
