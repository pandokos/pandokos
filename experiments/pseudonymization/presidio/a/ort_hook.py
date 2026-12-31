"""Makes HuggingFaceNerRecognizer run an ONNX model: import it before the analyzer is built.

The model folder of the configuration holds model.onnx beside config.json and the tokenizer files. The
recognizer builds its pipeline from a folder name, which loads torch weights: here the folder is loaded with
ONNX Runtime and the loaded model is given to the pipeline.
"""
import os

import onnxruntime
from optimum.onnxruntime import ORTModelForTokenClassification
from presidio_analyzer.predefined_recognizers.ner import huggingface_ner_recognizer

options = onnxruntime.SessionOptions()
options.intra_op_num_threads = int(os.environ.get("ORT_THREADS", "2"))  # ONNX Runtime ignores OMP_NUM_THREADS
torch_pipeline = huggingface_ner_recognizer.hf_pipeline


def onnx_pipeline(task, model, **kwargs):
    model = ORTModelForTokenClassification.from_pretrained(model, session_options=options)
    return torch_pipeline(task, model=model, **kwargs)


huggingface_ner_recognizer.hf_pipeline = onnx_pipeline
