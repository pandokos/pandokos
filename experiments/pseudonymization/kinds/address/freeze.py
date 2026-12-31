"""Writes the time and the digests of what was chosen, before the first count on `measure`: python3 freeze.py (once)."""
import datetime
import hashlib
import json
import sys

from variants import HERE, OUT

FILES = ("decisions.json", "shapes.yaml", "variants.py")


def digests():
    return {f: hashlib.sha256((HERE / f).read_bytes()).hexdigest() for f in FILES}


def same():
    path = OUT / "frozen.json"
    return path.exists() and json.loads(path.read_text())["files"] == digests()


if __name__ == "__main__":
    path = OUT / "frozen.json"
    if path.exists():
        sys.exit("already frozen")
    now = datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="seconds")
    path.write_text(json.dumps({"at": now, "files": digests()}, indent=1) + "\n")
    print(path.read_text())
