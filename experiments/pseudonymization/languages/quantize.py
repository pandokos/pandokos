"""8 bits as in shrink.py, without the pruning of the vocabulary: python3 quantize.py model.onnx out.onnx

MatMulNBits 8 bits on the matrices, 8 bits on the embeddings read by Gather. Needs onnx, onnxruntime, onnx-ir.
"""
import sys
from pathlib import Path

import onnx
from onnxruntime.quantization import QuantType, quantize_dynamic
from onnxruntime.quantization.matmul_nbits_quantizer import MatMulNBitsQuantizer

source, out = map(Path, sys.argv[1:3])
out.parent.mkdir(parents=True, exist_ok=True)
quantizer = MatMulNBitsQuantizer(onnx.load(str(source)), bits=8, block_size=32, is_symmetric=True, accuracy_level=4)
quantizer.process()
half = out.parent / "half.onnx"
onnx.save(quantizer.model.model, str(half))
del quantizer
quantize_dynamic(half, out, op_types_to_quantize=["Gather"], weight_type=QuantType.QUInt8)
half.unlink()
print(f"{out}: {out.stat().st_size >> 20} MB")
