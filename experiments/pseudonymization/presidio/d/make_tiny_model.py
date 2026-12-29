"""Writes a few-KB token-classification model with known answers, so that nothing is downloaded.
usage: make_tiny_model.py FOLDER. "anna rossi" is B-/I-PERSON, "via" B-STREET_ADDRESS, "lunedi" B-DATE, "zeta" B-UNMAPPED."""
import sys, torch
from transformers import BertConfig, BertForTokenClassification, BertTokenizerFast

out = sys.argv[1]
labels = ["O", "B-PERSON", "I-PERSON", "B-STREET_ADDRESS", "B-DATE", "B-UNMAPPED"]
words = {"anna": 1, "rossi": 2, "via": 3, "lunedi": 4, "zeta": 5}
vocab = ["[PAD]", "[UNK]", "[CLS]", "[SEP]", "[MASK]", *words, "ciao", "sono", "dott", ".", ",", "a", "b"]
config = BertConfig(vocab_size=len(vocab), hidden_size=8, num_hidden_layers=0, num_attention_heads=1,
                    intermediate_size=8, max_position_embeddings=64,
                    id2label=dict(enumerate(labels)), label2id={l: i for i, l in enumerate(labels)})
model = BertForTokenClassification(config).eval()
with torch.no_grad():
    for p in model.parameters():
        p.zero_()
    emb = model.bert.embeddings
    emb.LayerNorm.weight.fill_(1)
    for i, w in enumerate(vocab):
        emb.word_embeddings.weight[i, words.get(w, 0)] = 1
    for c in range(len(labels)):
        model.classifier.weight[c, c] = 5
model.save_pretrained(out)
open(f"{out}/vocab.txt", "w").write("\n".join(vocab) + "\n")
BertTokenizerFast(f"{out}/vocab.txt", model_max_length=64).save_pretrained(out)
