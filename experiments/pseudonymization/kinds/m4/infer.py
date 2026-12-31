"""One pass of the model over the `measure` halves, every label kept: python3 infer.py PART PARTS [SECONDS]

It is ../m3/infer.py on the other half: 250 texts a file, files already there skipped, one thread. No text is printed.
"""
import runpy
import sys

from halves import HERE, use

use("measure")
main = runpy.run_path(str(HERE.parent / "m3" / "infer.py"))["main"]

if __name__ == "__main__":
    main(*map(int, sys.argv[1:]))
