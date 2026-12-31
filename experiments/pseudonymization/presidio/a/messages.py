"""The 300 messages of ../../languages/cost.py, to a file: python messages.py OUT.json (needs what cost.py imports)."""
import json
import sys
from pathlib import Path

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent.parent.parent / "languages"))
import cost  # noqa: E402

Path(sys.argv[1]).write_text(json.dumps(cost.messages()), encoding="utf-8")
