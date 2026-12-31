"""Puts the lists of names where the recognizer reads them, as links: python3 lists.py FOLDER_OF_THE_LISTS OUT

The Italian ones are those of the product; the others are what ../../kinds/lists writes.
"""
import sys
from pathlib import Path

PRODUCT = Path(__file__).resolve().parents[4] / "internal/modules/pseudonymization/names/data"


def main(lists, out):
    for lang in ("it", "en", "fr", "de", "es"):
        (out / lang).mkdir(parents=True, exist_ok=True)
        for name in ("first", "last", "common"):
            source = PRODUCT / f"{name}.txt" if lang == "it" else lists / lang / f"{'common-any' if name == 'common' else name}.txt"
            link = out / lang / f"{name}.txt"
            link.unlink(missing_ok=True)
            link.symlink_to(source.resolve())


main(Path(sys.argv[1]), Path(sys.argv[2]))
