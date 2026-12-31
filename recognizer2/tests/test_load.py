"""The code loads and finds its modules."""
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path[:0] = [str(ROOT / "app"), "/deps"]


class Load(unittest.TestCase):
    def test_modules(self):
        import analysis  # noqa: F401
        from modules import Modules

        modules = Modules(ROOT / "modules")
        self.assertEqual(modules.countries, ["DE", "ES", "FR", "GB", "IT", "US"])
        self.assertEqual(sorted(modules.languages), ["de", "en", "es", "fr", "it"])
