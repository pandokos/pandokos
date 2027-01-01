"""Makes the model of the image from the files of its source: python3 -I quantize.py <source folder> <output folder>

The weights go to 8 bits: MatMulNBits on the matrices, dynamic quantization on the embeddings read by Gather. The
vocabulary is not cut, the model is multilingual, so the configuration and the tokenizer are copied as they are.
Needs onnx, onnxruntime, onnx-ir (requirements.txt beside this file).
"""
import shutil
import sys
from pathlib import Path

import onnx
from onnxruntime.quantization import QuantType, quantize_dynamic
from onnxruntime.quantization.matmul_nbits_quantizer import MatMulNBitsQuantizer

source, out = map(Path, sys.argv[1:3])
out.mkdir(parents=True, exist_ok=True)
quantizer = MatMulNBitsQuantizer(onnx.load(str(source / "onnx" / "model.onnx")), bits=8, block_size=32, is_symmetric=True,
                                 accuracy_level=4)
quantizer.process()
half = out / "half.onnx"
onnx.save(quantizer.model.model, str(half))
del quantizer
quantize_dynamic(half, out / "model.onnx", op_types_to_quantize=["Gather"], weight_type=QuantType.QUInt8)
half.unlink()
for name in ("config.json", "tokenizer.json"):
    shutil.copyfile(source / name, out / name)
print(f"{out / 'model.onnx'}: {(out / 'model.onnx').stat().st_size >> 20} MB")
