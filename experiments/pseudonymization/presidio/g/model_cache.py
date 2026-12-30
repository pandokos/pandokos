"""Our reading of the model on every text of the trial, once. Needs MULTI (see languages/run.py).

python model_cache.py          person and address, the recognizer of presidio/c/pandokos_model.py (model.jsonl)
python model_cache.py fixed    the same reading (probabilities of a group added, 0.09, whole words) of the labels the
                               model has for the fixed-shape kinds, which that recognizer leaves out (model-fixed.jsonl)
"""
import json
import sys
import time

from common_g import HERE, OUT
from inputs import sets

sys.path.insert(0, str(HERE.parent / "c"))
import pandokos_model  # noqa: E402
import run  # noqa: E402

FIXED = ("EMAIL", "PHONE", "CREDIT_CARD", "BANK_ACCOUNT", "TAX_ID", "NATIONAL_ID", "ACCOUNT_ID")


def fixed_reader():
    groups, window, overlap = run.MODELS["horizon-base"]
    run.MODELS["horizon-base"] = ((FIXED,), window, overlap)
    model = run.Model("horizon-base")

    def read(text):
        found = []
        for a, b, value in model.tokens(text):
            if value < .09:
                continue
            while a and text[a].isalnum() and text[a - 1].isalnum():
                a -= 1
            while b < len(text) and text[b - 1].isalnum() and text[b].isalnum():
                b += 1
            if found and not text[found[-1][1]:a].strip():
                found[-1][1] = max(b, found[-1][1])
            else:
                found.append([a, b, "FIXED"])
        return found

    return read


if __name__ == "__main__":
    if sys.argv[1:] == ["fixed"]:
        read, name = fixed_reader(), "model-fixed.jsonl"
    else:
        recognizer = pandokos_model.SummedModelRecognizer("it")
        name = "model.jsonl"

        def read(text):
            return [[r.start, r.end, r.entity_type] for r in recognizer.analyze(text, ["PERSON", "ADDRESS"])]
    texts = sorted({t for rows in sets().values() for _, t, _, _ in rows})
    start = time.time()
    with open(OUT / name, "w") as f:
        for n, text in enumerate(texts):
            f.write(json.dumps({"text": text, "spans": read(text)}) + "\n")
            if n % 4000 == 0:
                print(n, "of", len(texts), f"{time.time() - start:.0f} s", flush=True)
    print("done", len(texts), f"{time.time() - start:.0f} s")
