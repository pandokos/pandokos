"""Trial 6: starts the stock analyzer service with our two recognizers, calls /analyze, stops it.

    APP_DIR=<folder with app.py and logging.ini of 2.2.366> python3 try_service.py
    WITH_STOCK=1 ... the same with Presidio's PhoneRecognizer listed too
Run with a Python that has presidio-analyzer, flask, gunicorn and python-stdnum.
"""
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path

HERE = Path(__file__).resolve().parent
PORT = int(os.environ.get("PORT", "3947"))
CONF = HERE / "conf.yaml"
if "WITH_STOCK" in os.environ:  # the stock phone recognizer beside ours, listed first
    stock = "    - {name: PhoneRecognizer, type: predefined}\n    - {name: CanonicalPhoneRecognizer"
    CONF = Path(tempfile.mkdtemp()) / "conf.yaml"
    CONF.write_text((HERE / "conf.yaml").read_text().replace("    - {name: CanonicalPhoneRecognizer", stock))
env = dict(os.environ, ANALYZER_CONF_FILE=str(CONF), HF_HUB_OFFLINE="1",
           TLDEXTRACT_PUBLIC_SUFFIX_LIST_URLS="", OMP_NUM_THREADS="1",
           PYTHONPATH=os.pathsep.join(map(str, [HERE, HERE.parent, HERE.parents[1] / "m2", os.environ["APP_DIR"]]
                                          + ([os.environ["EXTRA"]] if "EXTRA" in os.environ else []))))
env["PYTHONDONTWRITEBYTECODE"] = "1"
server = subprocess.Popen(
    [str(Path(sys.executable).parent / "gunicorn"), "-w", "1", "-b", f"127.0.0.1:{PORT}", "-c",
     str(HERE / "gunicorn_local.conf.py"), "app:create_app()"], cwd=os.environ["APP_DIR"], env=env)
open_ = urllib.request.build_opener(urllib.request.ProxyHandler({})).open


def post(body):
    request = urllib.request.Request(f"http://127.0.0.1:{PORT}/analyze", json.dumps(body).encode(),
                                     {"Content-Type": "application/json"})
    with open_(request, timeout=20) as answer:
        return answer.read().decode()


try:
    for _ in range(300):
        try:
            open_(f"http://127.0.0.1:{PORT}/health", timeout=1)
            break
        except OSError:
            if server.poll() is not None:
                sys.exit("the service did not start")
            time.sleep(0.1)
    text = "cf rss.mra.85m01.h501q, tel 06 12 34 56 78, cell 0039 342 000 1234"
    for label, body in (
        ("plain", {"text": text, "language": "it"}),
        ("decision process", {"text": text, "language": "it", "return_decision_process": True}),
        ("list of texts", {"text": [text], "language": "it"}),
    ):
        print("##", label)
        print(post(body))
finally:
    server.terminate()
    server.wait(10)
    print("stopped, exit", server.returncode)
