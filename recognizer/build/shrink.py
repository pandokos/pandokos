"""Rizzo-PII in 8 bits, with a vocabulary reduced to Italian.

python3 shrink.py MODEL_DIR VOCABULARY OUT_DIR

MODEL_DIR holds tokenizer.json, config.json and onnx/ of the model that ../model.lock names; VOCABULARY lists the
entries of its vocabulary that are kept, one JSON string per line, in the order of their identifiers. The weights
of the network do not change: only the entries that Italian sentences, names and streets never use are taken away.
Words left out are split in smaller pieces, down to bytes. config.json, model.onnx and tokenizer.json are written
to OUT_DIR, and their SHA-256 printed.
"""
import hashlib
import json
import sys
from pathlib import Path

import onnx
from onnx import numpy_helper
from onnxruntime.quantization import QuantType, quantize_dynamic
from onnxruntime.quantization.matmul_nbits_quantizer import MatMulNBitsQuantizer

model, vocabulary, out = map(Path, sys.argv[1:4])
out.mkdir(parents=True, exist_ok=True)
spec = json.loads((model / "tokenizer.json").read_text(encoding="utf-8"))
vocab, merges = spec["model"]["vocab"], spec["model"]["merges"]

with vocabulary.open(encoding="utf-8", newline="\n") as lines:
    entries = [json.loads(line) for line in lines]
old = [vocab[t] for t in entries]
if old != sorted(set(old)):
    sys.exit(f"{vocabulary}: not the entries of this model in the order of their identifiers, each once")
keep = set(entries)
new = {o: i for i, o in enumerate(old)}

spec["model"]["vocab"] = {t: i for i, t in enumerate(entries)}
spec["model"]["merges"] = [[a, b] for a, b in merges if a in keep and b in keep and a + b in keep]
spec["added_tokens"] = [dict(t, id=new[t["id"]]) for t in spec["added_tokens"] if t["content"] in keep]
for special in spec["post_processor"]["special_tokens"].values():
    special["ids"] = [new[i] for i in special["ids"]]
spec["truncation"] = None
(out / "tokenizer.json").write_text(json.dumps(spec, ensure_ascii=False), encoding="utf-8")
config = json.loads((model / "config.json").read_text(encoding="utf-8"))
(out / "config.json").write_text(json.dumps(dict(config, vocab_size=len(old))), encoding="utf-8")

graph = onnx.load(str(model / "onnx" / "model.onnx"))
for weights in graph.graph.initializer:
    if weights.name.endswith("tok_embeddings.weight"):
        weights.CopyFrom(numpy_helper.from_array(numpy_helper.to_array(weights)[old], weights.name))
quantizer = MatMulNBitsQuantizer(graph, bits=8, block_size=32, is_symmetric=True, accuracy_level=4)
quantizer.process()
half = out / "half.onnx"
onnx.save(quantizer.model.model, str(half))
quantize_dynamic(half, out / "model.onnx", op_types_to_quantize=["Gather"], weight_type=QuantType.QUInt8)
half.unlink()

print(f"vocabulary {len(vocab)} -> {len(old)}, model {(out / 'model.onnx').stat().st_size >> 20} MB")
for name in ("config.json", "model.onnx", "tokenizer.json"):
    print(f"{hashlib.sha256((out / name).read_bytes()).hexdigest()}  {name}")
