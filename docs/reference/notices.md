# Notices

The material of others that Pandokos distributes with the attribution its licence asks. The licences of the Go
modules and of the images' packages are in the SBOM of each release. Both images hold their notices under
`/licenses`: the product's image those of the lists of names and the licence of the list of common passwords, the
[recognizer's](../operations/recognizer.md) those below and the lists'.

## The recognizer's image

The same text, with the licences beside it, is in [NOTICE](../../recognizer/NOTICE).

- The model `rizzo-pii-0.3B` (huggingface.co/rizzoaiacademy/rizzo-pii-0.3B), used with weights in 8 bits and its
  vocabulary cut to the entries Italian uses: MIT License, Copyright (c) 2026 Simone Rizzo - Rizzo AI Academy. The
  repository of the model declares MIT on its card and holds no licence file; the text is that of
  github.com/Rizzo-AI-Academy/rizzo-pii.
- Its base model `mmBERT-base` (huggingface.co/jhu-clsp/mmBERT-base), by the Center for Language and Speech
  Processing of Johns Hopkins University: MIT License, as its model card states.
- The authors trained the model also on AI4Privacy and DeepMount data, which have their own terms; these concern
  first of all who redistributes the data, which the image does not.
- The packages `onnxruntime` (MIT), `tokenizers` (Apache License 2.0) and `numpy` (BSD 3-Clause and the licences of
  what it includes), and Python and the other packages of the base image, with their own licences.

## The lists of names

Embedded in the binary (`internal/modules/pseudonymization/names/data`); the same text is in
[NOTICE.md](../../internal/modules/pseudonymization/names/NOTICE.md) beside them.

- Comune di Lecce, "I nomi dei residenti 2018", CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/).
  Licence page: <https://www.dati.gov.it/view-dataset/dataset?id=a73c59e5-4254-49e1-9971-eba665694e65>. Read on 2026-12-23.
- Comune di Vicenza, "Nomi residenti per eta e sesso 2024", CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/).
  Licence page: <https://dati.veneto.it/SpodCkanApi/api/2/rest/dataset/6733452b-878e-4bf5-9593-42a6bc5d0e53>. Read on 2026-12-23.
- Comune di Vittorio Veneto, "Frequenza dei Nomi", Italian Open Data License 2.0 (https://www.dati.gov.it/content/italian-open-data-license-v20).
  Licence page: <https://dati.veneto.it/SpodCkanApi/api/2/rest/dataset/1064235f-8eae-4276-9755-d69fb89d425e>. Read on 2026-12-23.
- Comune di Reggio nell'Emilia, "Nomi piu diffusi", CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/).
  Licence page: <https://www.dati.gov.it/view-dataset/dataset?id=e2a7e970-eca1-45b4-88c8-c7636f2e9d0e>. Read on 2026-12-23.
- Comune di Barcellona Pozzo di Gotto, "Cognomi residenti", CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/).
  Licence page: <https://www.dati.gov.it/view-dataset/dataset?id=80d933bd7ad5c220227ca97e3876f5493aaf12effc8dc02abb9df5a7e1a9177b>. Read on 2026-12-23.
- Comune di Matera, "Cognomi di Matera al 31.12.2021", CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/).
  Licence page: <https://www.dati.gov.it/view-dataset/dataset?id=e947bd66-78fd-41cd-a933-a9d00cc74c43>. Read on 2026-12-23.
- Comune di Lecce, "I cognomi dei residenti 2018", CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/).
  Licence page: <https://www.dati.gov.it/view-dataset/dataset?id=0b1ca0c3-fef6-4eb4-bf8f-ec037c75a33a>. Read on 2026-12-23.
- Comune di Reggio nell'Emilia, "Cognomi piu diffusi", CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/).
  Licence page: <https://www.dati.gov.it/view-dataset/dataset?id=8ebf333c-e578-4a7a-99c2-da36dc3f9851>. Read on 2026-12-23.
- Comune di Firenze, "Cognomi residenti - Anno 2013", CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/).
  Licence page: <https://dati.toscana.it/dataset/cognomi-residenti-2013>. Read on 2026-12-23.
- Wikidata, labels of Italian given names, CC0 1.0.
  Licence page: <https://www.wikidata.org/wiki/Wikidata:Licensing>. Read on 2026-12-23.
- Wikidata, labels of Italian family names, CC0 1.0.
  Licence page: <https://www.wikidata.org/wiki/Wikidata:Licensing>. Read on 2026-12-23.
- Wikidata, labels of the municipalities of Italy, CC0 1.0.
  Licence page: <https://www.wikidata.org/wiki/Wikidata:Licensing>. Read on 2026-12-23.
- Tatoeba (https://tatoeba.org), Italian sentences, CC BY 2.0 FR (https://creativecommons.org/licenses/by/2.0/fr/), some of them CC0 1.0; used only to count how often a word is written in lower case.
  Licence page: <https://tatoeba.org/en/downloads>. Read on 2026-12-23.

The files are changed from their sources: names, surnames and towns are written in lower case and merged; first
names are divided into words; apostrophes in surnames are written as spaces; surnames of more than three words are
left out; of the sentences only a count of the words written in lower case is kept. No publisher endorses this use.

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
