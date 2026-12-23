"""Puts the recognizer's code and packages on the path: /app and /deps in the build stage, the tree on a host."""

import os
import sys

_HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.normpath(os.path.join(_HERE, "..", "app")))
for _deps in ("/deps", os.path.normpath(os.path.join(_HERE, "..", "..", "local", "recognizer", "deps"))):
    if os.path.isdir(_deps):
        sys.path.append(_deps)
