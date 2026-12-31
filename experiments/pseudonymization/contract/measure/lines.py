"""Lines of each piece: python3 lines.py. Python as in ../../kinds/m4/lines.py: not empty, not a comment, not a docstring.
Data (TOML): not empty, not a comment."""
import ast
import io
import tokenize
from pathlib import Path

HERE = Path(__file__).resolve().parent.parent
SKIP = {tokenize.COMMENT, tokenize.NL, tokenize.NEWLINE, tokenize.INDENT, tokenize.DEDENT, tokenize.ENCODING, tokenize.ENDMARKER}


def python(path):
    text = path.read_text(encoding="utf-8")
    used = {n for t in tokenize.generate_tokens(io.StringIO(text).readline) if t.type not in SKIP for n in range(t.start[0], t.end[0] + 1)}
    for node in ast.walk(ast.parse(text)):
        if isinstance(node, (ast.Module, ast.ClassDef, ast.FunctionDef)) and ast.get_docstring(node):
            used -= set(range(node.body[0].lineno, node.body[0].end_lineno + 1))
    return len(used)


def data(path):
    return sum(bool(x.strip()) and not x.startswith("#") for x in path.read_text(encoding="utf-8").splitlines())


PIECES = {
    "shared: server and limits": ["recognizer/server.py", "recognizer/limits.py"],
    "shared: model, modules, names, contests, request": ["recognizer/model.py", "recognizer/modules.py", "recognizer/names.py", "recognizer/resolve.py",
                                                         "recognizer/analysis.py", "recognizer/engines/__init__.py"],
    "engine P (presidio.py)": ["recognizer/engines/presidio.py"],
    "engine N, short (lean.py)": ["recognizer/engines/lean.py"],
    "engine N, as measured (lean.py, plain.py, v07.py, v07_checks.py)": [f"recognizer/engines/{x}.py" for x in ("lean", "plain", "v07", "v07_checks")],
    "tests": ["tests/conftest.py", "tests/faulty.py", "tests/test_contract.py"],
}
for what, files in PIECES.items():
    print(f"| {what} | {sum(python(HERE / f) for f in files)} |")
files = sorted((HERE / "modules").rglob("*.toml"))
print(f"| data of the modules, shared | {sum(map(data, files))} |")
text = (HERE / "modules/international.toml").read_text(encoding="utf-8")
stock = [b for b in text.split("[[rules]]") if "stock =" in b]
print(f"| of these, copied from classes that engine P takes from Presidio | {sum(bool(x.strip()) for b in stock for x in b.splitlines() if not x.startswith('#')) + len(stock)} + the British plate |")
