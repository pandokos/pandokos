"""One bar for each language, the reading: python3 bar_infer.py bar|sentences PART PARTS [SECONDS] [BUILD]

Every token of each text with its summed PERSON probability, not rounded (../../languages/run.py rounds to six digits, too few here).
Writes KNOWN_OUT/<what>-<build>-<lang>-<half>-<first text>.npz, 500 texts each. Again until 0 left.

BUILD: own (default, the 8-bit model of MODEL, one thread), own-2 (the same with 2 threads), own-plain (no rewriting of the
graph by the runtime), own-batch (16 texts at a time, filled to the longest), publisher (the 8-bit file of the publisher, OTHER_ONNX)
or full (the weights in 32 bits, FULL_MODEL; needs torch and transformers). The other builds read a sample (STEP).
"""
import json
import os
import sys
import time
from pathlib import Path

import numpy

from common import HALVES, HERE, LANGS, OUT

sys.path.insert(0, str(HERE.parents[1] / "languages"))
SHARD = 500
STEP = {"own": 1, "publisher": 4, "full": 13, "own-2": 13, "own-plain": 13, "own-batch": 13}  # the builds that read a sample; no multiple of 3, the writings of a name


def reader(build):
    """texts -> for each, [(start, end, p)]"""
    config = json.loads((Path(os.environ["MODEL"]) / "config.json").read_text(encoding="utf-8"))["id2label"]
    columns = [int(i) for i, v in config.items() if v.endswith("PERSON")]
    from tokenizers import Tokenizer
    tokenizer = Tokenizer.from_file(str(Path(os.environ["MODEL"]) / "tokenizer.json"))
    tokenizer.no_truncation()
    tokenizer.no_padding()
    if build == "full":
        import torch
        from transformers import AutoModelForTokenClassification
        torch.set_num_threads(1)
        net = AutoModelForTokenClassification.from_pretrained(os.environ["FULL_MODEL"], dtype=torch.float32,
                                                              attn_implementation="eager").eval()

        def logits(ids, mask):
            with torch.no_grad():
                return net(input_ids=torch.tensor(ids), attention_mask=torch.tensor(mask)).logits.numpy()
    else:
        import onnxruntime
        options = onnxruntime.SessionOptions()
        options.intra_op_num_threads = 2 if build == "own-2" else 1
        options.inter_op_num_threads = 1
        options.log_severity_level = 3
        if build == "own-plain":
            options.graph_optimization_level = onnxruntime.GraphOptimizationLevel.ORT_DISABLE_ALL
        path = os.environ["OTHER_ONNX"] if build == "publisher" else str(Path(os.environ["MODEL"]) / "model.onnx")
        session = onnxruntime.InferenceSession(path, options, providers=["CPUExecutionProvider"])

        def logits(ids, mask):
            return session.run(None, {"input_ids": ids, "attention_mask": mask})[0]

    def read(texts):
        encoded = [tokenizer.encode(t) for t in texts]
        longest = max(len(e.ids) for e in encoded)
        if longest > 512:
            raise SystemExit("a text is longer than a window")
        pad = tokenizer.token_to_id("[PAD]") or tokenizer.token_to_id("<pad>") or 0
        ids = numpy.array([e.ids + [pad] * (longest - len(e.ids)) for e in encoded], numpy.int64)
        mask = numpy.array([[1] * len(e.ids) + [0] * (longest - len(e.ids)) for e in encoded], numpy.int64)
        out = []
        for text, e, z in zip(texts, encoded, logits(ids, mask).astype(numpy.float64)):
            p = numpy.exp(z - z.max(-1, keepdims=True))
            p = p[:, columns].sum(-1) / p.sum(-1)
            row = []
            for (a, b), special, v in zip(e.offsets, e.special_tokens_mask, p):
                while a < b and text[a].isspace():
                    a += 1
                if a < b and not special:
                    row.append((a, b, v))
            out.append(row)
        return out
    return read


def main(what, part, parts, seconds=10 ** 9, build="own"):
    began, part, parts = time.monotonic(), int(part), int(parts)
    todo = []
    for half in HALVES:
        for lang in LANGS:
            with open(OUT / f"{what}-{lang}-{half}.jsonl", encoding="utf-8") as f:
                texts = [json.loads(x)["text"] for x in f]
            texts = texts[::STEP[build]]
            todo += [(lang, half, i, texts[i:i + SHARD]) for i in range(0, len(texts), SHARD)]
    read, left = None, 0
    size = 16 if build == "own-batch" else 1
    for lang, half, i, texts in todo[part::parts]:
        path = OUT / f"{what}-{build}-{lang}-{half}-{i:05}.npz"
        if path.exists():
            continue
        if time.monotonic() - began > float(seconds):
            left += 1
            continue
        read = read or reader(build)
        got = [x for k in range(0, len(texts), size) for x in read(texts[k:k + size])]
        flat = [t for x in got for t in x]
        with open(str(path) + ".part", "wb") as f:
            numpy.savez(f, counts=[len(x) for x in got], offsets=numpy.array([t[:2] for t in flat], numpy.int32), p=[t[2] for t in flat])
        os.replace(str(path) + ".part", path)
    print(f"{build} {what} part {part}: {left} left, {time.monotonic() - began:.0f} s", flush=True)


if __name__ == "__main__":
    main(*sys.argv[1:])
