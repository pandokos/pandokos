"""The packages that an engine needs once it runs: python3 packages.py ENGINE, with the python of the engine, installed from requirements-*.txt

Installed: everything pip brought. Loaded: the packages with a module in memory after a text: what an image built with
`--no-deps`, as that of v0.7 is, has to hold.
"""
import importlib.metadata as metadata
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "recognizer"))
import engines  # noqa: E402
import model  # noqa: E402,F401
from modules import Modules  # noqa: E402


def size(d):
    return sum(d.locate_file(f).stat().st_size for f in d.files or () if d.locate_file(f).is_file() and "__pycache__" not in str(f)) / 1e6


m = Modules(HERE.parent / "modules")
engines.build(sys.argv[1], m).find("Sono Mario, mario@example.com, 342 000 1234", m.rules("IT", {"email", "phone", "date"}), "IT", [])
every = [d for d in metadata.distributions() if d.metadata["Name"] != "pip"]
files = {str(Path(x.__file__).resolve()) for x in list(sys.modules.values()) if getattr(x, "__file__", None)}
loaded = [d for d in every if any(str(Path(d.locate_file(f)).resolve()) in files for f in d.files or () if str(f).endswith((".py", ".so")))]
for what, some in (("installed", every), ("loaded", loaded)):
    print(f"{sys.argv[1]}, {what}: {len(some)} packages, {sum(map(size, some)):.0f} MB:",
          ", ".join(f"{d.metadata['Name']} {size(d):.1f}" for d in sorted(some, key=size, reverse=True)))
