"""Time per text and peak memory, rules only, in process: python cost.py P1|N-py|P0 runs one pass in this process.

With no argument, three passes of each way in separate processes, interleaved, and the median.
"""
import json
import resource
import statistics
import subprocess
import sys
import time

WAYS = ["P0", "P1", "N-py"]
INPUTS = ["structured-measure", "structured-negative", "conversations", "other-italian"]


def one(way):
    if way == "N-py":
        from v07 import find
    else:
        from common_g import analyze, engine, six
        from p1 import build
        a = engine(build() if way == "P1" else six(), ["it"])

        def find(text):
            return analyze(a, text)
    import pathlib
    root = pathlib.Path(__file__).resolve().parents[4]
    sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1] / "b"))
    import ast
    tree = ast.parse((root / "experiments/pseudonymization/presidio/b/kinds.py").read_text(encoding="utf-8"))
    space = {}
    for node in tree.body:
        if isinstance(node, ast.Assign) and getattr(node.targets[0], "id", None) in ("C", "T", "L", "SETS"):
            exec(compile(ast.Module([node], []), "kinds.py", "exec"), space)
    texts = [json.loads(line)["text"] for name in INPUTS for p in space["SETS"][name]
             for line in open(root / p, encoding="utf-8")]
    find("warm up 02 1234 5678 a@b.it")
    times = []
    for t in texts:
        start = time.perf_counter()
        find(t)
        times.append(time.perf_counter() - start)
    times.sort()
    print(json.dumps({"texts": len(texts), "characters": sum(map(len, texts)) / len(texts),
                      "mean_ms": 1000 * statistics.mean(times), "p50_ms": 1000 * times[len(times) // 2],
                      "p95_ms": 1000 * times[int(.95 * len(times))], "max_ms": 1000 * times[-1],
                      "peak_mb": resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / 1024}))


if __name__ == "__main__":
    if sys.argv[1:]:
        one(sys.argv[1])
    else:
        runs = {w: [] for w in WAYS}
        for _ in range(3):
            for w in WAYS:
                p = subprocess.run([sys.executable, __file__, w], capture_output=True, text=True, check=True)
                runs[w].append(json.loads(p.stdout.splitlines()[-1]))
                print(w, runs[w][-1], flush=True)
        for w, r in runs.items():
            print("median", w, {k: round(statistics.median(x[k] for x in r), 3) for k in r[0]})
