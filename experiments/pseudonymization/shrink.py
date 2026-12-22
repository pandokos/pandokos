"""Rizzo-PII in 8 bits, with a vocabulary reduced to Italian.

python3 shrink.py model lists out        (needs numpy, onnx, onnxruntime, onnx-ir, tokenizers)

`model` holds tokenizer.json, config.json and onnx/ from rizzoaiacademy/rizzo-pii-0.3B; `lists` is the folder
made by knowledge.py. The weights of the network do not change: only the entries of the vocabulary that Italian
sentences, names and streets never use are taken away. Words left out are split in smaller pieces, down to bytes.
"""
import bz2
import hashlib
import json
import re
import sys
from pathlib import Path

import onnx
from onnx import numpy_helper
from onnxruntime.quantization import QuantType, quantize_dynamic
from onnxruntime.quantization.matmul_nbits_quantizer import MatMulNBitsQuantizer
from tokenizers import Tokenizer

model, folder, out = map(Path, sys.argv[1:4])
out.mkdir(parents=True, exist_ok=True)
tokenizer = Tokenizer.from_file(str(model / "tokenizer.json"))
spec = json.loads((model / "tokenizer.json").read_text(encoding="utf-8"))
vocab, merges = spec["model"]["vocab"], spec["model"]["merges"]
name = {i: t for t, i in vocab.items()}

lists = json.loads((folder / "lists.json").read_text(encoding="utf-8"))
sentences = [line.split("\t")[2] for line in bz2.decompress((folder / "sentences").read_bytes()).decode().splitlines()]
# One sentence in four is left out, to test on it.
sentences = [s for s in sentences if int(hashlib.md5(s.encode()).hexdigest(), 16) % 4]
names = lists["first"] + lists["last"] + lists["comuni"]
keep = set()
for texts in (sentences, [s.lower() for s in sentences[::3]], [s.upper() for s in sentences[::6]],
              names, [n.title() for n in names], [n.upper() for n in names]):
    for i in range(0, len(texts), 5000):
        for e in tokenizer.encode_batch(texts[i:i + 5000], add_special_tokens=False):
            keep.update(name[t] for t in e.ids)
keep |= {t for t in vocab if len(t) == 1 and ord(t) < 0x2600 or re.fullmatch(r"<0x..>", t)}
keep |= {t for t in vocab if re.fullmatch(r"▁?[0-9A-Za-zàèéìòùÀÈÉÌÒÙ'’.,;:!?]{1,2}", t)}
keep |= {"<pad>", "<eos>", "<bos>", "<unk>", "<mask>"} & set(vocab)

# The pieces through which the tokenizer builds each entry are needed too.
parts = {}
for a, b in merges:
    parts.setdefault(a + b, (a, b))
todo = list(keep)
while todo:
    for piece in parts.get(todo.pop(), ()):
        if piece not in keep:
            keep.add(piece)
            todo.append(piece)

old = sorted(vocab[t] for t in keep)
new = {o: i for i, o in enumerate(old)}
spec["model"]["vocab"] = {name[o]: i for o, i in new.items()}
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
