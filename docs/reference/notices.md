# Notices

The material of others that Pandokos distributes with the attribution its licence asks. The licences of the Go
modules and of the images' packages are in the SBOM of each release. Both images hold their notices under
`/licenses`: the product's image the licence of the list of common passwords, the
[recognizer's](../operations/recognizer.md) those below.

## The recognizer's image

The notice is [NOTICE](../../recognizer/NOTICE), with the licences beside it. In short:

- the model `pii-redactor-base` (huggingface.co/Horizon-Labs/pii-redactor-base), Apache License 2.0, with weights in 8
  bits, and its base model `mmBERT-base`, MIT License;
- shapes of some rules from `presidio-analyzer`, MIT License;
- the packages `python-stdnum` (LGPL 2.1 or later, used unmodified and replaceable), `phonenumbers` and `regex`
  (Apache License 2.0), `onnxruntime` (MIT), `tokenizers` (Apache License 2.0), `numpy` (BSD 3-Clause), and Python and
  the other packages of the base image;
- the lists of names and of common words of five languages, from the open data of public bodies, Wikidata and Tatoeba,
  each under its own licence and attribution.

Pandokos's own binary holds no list of names and no list of words.

## The list of common passwords

Embedded in the binary (`internal/kernel/password/common.bin`) to refuse a commonly used password; the licence is in
[common.LICENSE](../../internal/kernel/password/common.LICENSE) beside it, and
[common.source](../../internal/kernel/password/common.source) records the address and the SHA-256 of the source.

- SecLists (<https://github.com/danielmiessler/SecLists>), the file `100k-most-used-passwords-NCSC.txt` at the commit
  `fb76c72892199e11223550a5fd9b61905b007c79`: MIT License, Copyright (c) 2018 Daniel Miessler. The name of the file gives
  the National Cyber Security Centre of the United Kingdom as the origin of the list; the file holds no notice of its own.
  Read on 2026-12-26.

The list is changed from its source: passwords shorter than 8 characters are left out, the others are written in lower
case, and of each only the first 8 bytes of its SHA-256 are kept.
