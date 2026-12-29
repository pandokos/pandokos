# Trial D: is the stock Presidio analyzer service enough?

Run on 2026-12-29 with `presidio-analyzer` 2.2.366, `app.py` and `logging.ini` from the tag `2.2.366` of
`data-privacy-stack/presidio`, gunicorn 25.3.0 (the version of their lock file), Python 3.13, on a shared machine with
4 cores. `app.py` is **not** in the wheel. No Docker daemon was available: the service ran under gunicorn directly.

**Answer.** Almost, not with configuration alone. The stock `app.py` can stay as it is. Beside it we need our own image
and a small Python package: about 40 lines in two files, and one line of gunicorn configuration. The reason that
matters most: **when the model fails, the stock service answers `200` with no findings**.

"Lines" below are lines that are neither empty nor comments.

| # | Item | Verdict |
|---|---|---|
| 1 | Start with no spaCy model, rules only | **Configuration alone** |
| 2 | Model from configuration | **Small wrapper**: loading is YAML, but a failing model is silent. 21 lines (`checked_model.py`) |
| 3 | Local module from configuration | Pattern and deny list: **configuration**. Our own class: **YAML and 1 line** of gunicorn configuration. Custom context enhancer: **not possible** |
| 4 | Choices per request | All **configuration** except the country: **not possible** (choose by entity type) |
| 5 | What it can find, and versions | Types per language: **built in**. Versions: **small wrapper**, 19 lines (`serve.py`, body limit included) |
| 6 | Many texts | **Built in**: `text` may be a list |
| 7 | Unknown language | "Any other language": **not possible** as such; a stand-in code configured and sent by Pandokos |
| 8 | What our contract has and theirs lacks | See the table below |
| 9 | Operational facts | MIT, non-root, no authentication; the official image is not usable as it is |

## 1. No spaCy model

`conf/rules.yaml`, given as `ANALYZER_CONF_FILE`, holds the engine, the languages and the recognizers. Sections inside
this file win over the separate files that the official image sets.

- Start to the first `200` of `/health`: 0.8 to 2.8 s; the first start after installing took 12 s.
- Memory: worker 121 to 131 MB, gunicorn master 26 MB (RSS).
- **With `torch` and `transformers` installed, the same rules-only configuration takes 450 to 460 MB**, because
  Presidio imports them. A small rules-only image must not contain them.
- One `/analyze`, 147 characters, rules only, 500 calls one at a time: p50 3.1 ms, p95 4.1 ms.
- At the first e-mail address the service **tries to reach the internet** (`tldextract` fetching the public suffix list;
  it falls back to its bundled copy). `TLDEXTRACT_PUBLIC_SUFFIX_LIST_URLS=` (empty) stops it: verified.

## 2. The model

The model used here is a 24 KB one written by `make_tiny_model.py`, with known answers. The real model was not used.

From YAML (`conf/model.yaml`): `model_name` (a folder or a name), `tokenizer_name`, `label_mapping`, `threshold`,
`score_thresholds` per type, `aggregation_strategy`, `device`, `label_prefixes`, `chunk_size`, `chunk_overlap` or a
`text_chunker` (characters or tokens), context words, the instance name, one entry per language.
Not from YAML: ONNX or quantised weights (from source: the recognizer passes the model name to a `transformers`
pipeline and needs `torch`), batching, and dropping a label.

What was found:

- **A model that raises gives `200 []`.** The exception is caught in `_predict_chunk`
  (`huggingface_ner_recognizer.py`) and only a warning is logged. Seen with a tokenizer without `model_max_length` and
  102 tokens for a model of 64: `[] [200]`, log `NER prediction failed for chunk: The size of tensor a (104) must match...`.
- **A text over the tokenizer's limit is truncated with no log at all**: a name after 100 tokens gives `[] [200]`.
  Configuration fixes it: a `text_chunker` of type `tokenizer` with `max_tokens` under the model's limit found it.
- **One model per language**: two languages loaded two copies (different objects, two "Successfully loaded" lines).
  With the real model, five languages would mean five copies; the memory was not measured. Either Pandokos sends one
  language code for everything, or our package shares the pipeline (a few lines, not written).
- **A label missing from `label_mapping` is returned under its own name**, passes the `entities` filter and is not
  listed by `/supportedentities`. Every label of the model must be in the table.
- `checked_model.py` turns the silent failure into `500 {"error":"the model failed"}`. It must also register itself in
  `CONFIG_MODEL_MAP`: without that line the loader drops `model_name` and every other key of a subclass
  (`model_name must be set before calling load()`). That map is not a public API.

## 3. A local module

Verified with `local/pandokos_demo` and `probes.py`.

- Custom pattern and deny-list recognizers written entirely in YAML work, with `country_code` and languages
  (`conf/rules.yaml`, the last two entries).
- **Their context words do nothing on the text** with the engine `no_op` (no tokens): `badge BDG-123456` scores 0.4
  with or without the word. Only the `context` of a request raises it (0.75). The same holds for the context words of
  Presidio's own recognizers. A `slim` engine on an empty `spacy.blank` pipeline loads but gave no boost either (no
  lemmas).
- Our class is found by its **class name**, only if the package is already imported; a dotted path is refused.
  `GUNICORN_CMD_ARGS="-c gunicorn_local.conf.py"`, a file with one `import`, is enough:
  `Ticket TCK-1234` -> `TICKET_ID 0.9`, where 0.9 comes from the class's own `enhance_using_context`.
- **Constructor keys of YAML are silently dropped** for any class without its own schema: `prefix: ZZZ` ignored, and so
  is `supported_regions` of `PhoneRecognizer` (asked `IT,GB,FR,DE,ES`, got `US,GB,DE,FR,IL,IN,CA,BR`). Registering the
  class in `CONFIG_MODEL_MAP` (one line) restores them; verified.
- A custom `ContextAwareEnhancer` cannot be named (`class_name: Extra inputs are not permitted`); only the four settings
  of the built-in one. A module's `enhance_using_context` can instead read and change the results of every recognizer
  (verified: it raised a phone from 0.4 to 1.0). It relies on the objects being shared.

## 4. Per request

| Field | Accepted | Note |
|---|---|---|
| `language` | yes, required | `500` without it |
| `entities` | yes | unknown names are ignored if at least one is known; if none is, `500` |
| country | **no** | a `country` member is ignored |
| `score_threshold` | yes | replaces every per-type threshold |
| `allow_list`, `allow_list_match` | yes | exact match of the whole span, or regex |
| `ad_hoc_recognizers` | yes | patterns and deny lists; a bad regex gives `500` with the parser's message |
| `context` | yes | the only context that works with `no_op` |
| `return_decision_process` | yes | recognizer, scores, validation, pattern |
| `correlation_id`, `regex_flags` | yes (source) | not exercised |

**Countries.** `country_code` tags a recognizer and `supported_countries` filters the tags, but only from Python
(`load_predefined_recognizers(countries=...)`). The YAML loader **refuses** `supported_countries`, both inline and in a
separate registry file, although the shipped `default_recognizers.yaml` suggests it. In the service, the countries are
chosen by listing their recognizers; per request, by asking for their entity types (`IT_FISCAL_CODE`, ...).

## 5. Listing and versions

- `GET /supportedentities?language=it`: types per language; without `language`, the union. No view per country.
- `GET /recognizers?language=`: names only. `GET /health`: a fixed sentence, answered once the worker has loaded.
- **No version of anything**: `/version`, `/info`, `/readyz` are `404`, and `Server: gunicorn` is the only header.
- `serve.py` adds `GET /info` with a version and model digest taken from the environment and the hash of the
  configuration file, and refuses bodies over 1 MiB with `413`. It imports `app.py` unchanged. It reports what the image
  declares: it does not hash the model files or the local package.

## 6. Many texts

`app.py` accepts a list in `text` and returns a list of lists (it uses `BatchAnalyzerEngine`). The model is still run
one text at a time. 40 texts of 147 characters, rules only, median of 21 runs:

| Server | one by one | 8 connections | one request with a list |
|---|---|---|---|
| 1 `sync` worker (the image default, closes every connection) | 121 ms | 100 ms | 71 ms |
| 1 `gthread` worker, 8 threads (keeps connections) | 131 ms | 204 ms | 79 ms |
| 4 `sync` workers (512 MB in all) | 144 ms | 45 ms | 77 ms |

The image runs `gunicorn -w $WORKERS` (default 1, `sync`, no keep-alive), not the Flask server. Worker class and
threads are set with `GUNICORN_CMD_ARGS`. Each worker loads its own copy of a model.

## 7. Languages

`language: "pt"` or `"zz"`, not configured: `500 {"error":"No matching recognizers were found to serve the request."}`.
A recognizer instance serves exactly one language; YAML creates one per configured language. There is no wildcard. A
two-letter stand-in (`xx` in `conf/rules.yaml`) works, if Pandokos maps every unconfigured language to it. Sending one
code for all texts also avoids the copies of the model, and then language selects nothing.

## 8. Our contract and Presidio's API

| Pandokos uses today | Presidio's service | To close it |
|---|---|---|
| `texts` in one request | `text` as a list | client change |
| `timeout_ms`, checked between parts | none; gunicorn `--timeout` kills the worker | client timeout only, the work goes on |
| Limits announced and enforced (body, texts, characters) | none: a 2 MB text was accepted (1.2 s, rules) | `serve.py` limits the body |
| `503 overloaded`, `Retry-After`, bounded queue | none: requests wait in the socket backlog | not written |
| `/v1/info`: contract, engine, model digest, languages, kinds, parameters, limits | types and names only | `serve.py`, part of it |
| `model` in every answer | none | a header in the wrapper (a few lines, not written), or Pandokos relies on `/info` |
| Error codes with fixed messages, 400/404/405/413/415 | `{"error": "<text>"}`; bad input, bad JSON and wrong content type are `500`; text of exceptions is returned and logged | client treats all as failure; wrapper only if the difference matters |
| `/healthz` and `/readyz` on their own listener | `/health` on the API port | configuration of the probe |
| Mutual TLS | gunicorn `--certfile --keyfile --ca-certs --cert-reqs 2` in `GUNICORN_CMD_ARGS` | configuration (verified: refused without a client certificate) |
| Request ID in the log | `correlation_id` in the body, not logged by default | gunicorn access log format (not tested) |
| Spans sorted, not overlapping | unsorted; spans of different types overlap | Pandokos sorts and merges; its client today rejects such an answer |
| `kind`: person, address, other | entity types | client change |
| Positions in code points | the same | none |
| Scores down to 0.05 | `threshold` of the recognizer | configuration |
| Long texts in overlapping parts | `text_chunker` | configuration |
| Strict input (unknown members, surrogates) | lenient: both accepted | none needed, the only client is ours |
| No way out | one fetch by `tldextract` | environment variable, see 1 |

## 9. Operations

- Licence MIT (`LICENSE` of the repository).
- Official image `ghcr.io/data-privacy-stack/presidio-analyzer`, tags `2.2.366` and `latest`, amd64 and arm64; base
  `python:3.12-slim`; runs as user 1001; 543 MB compressed (amd64), 530 MB (arm64), read from the registry manifests.
- **It does not fit as it is**: by its Dockerfile it installs the spaCy model `en_core_web_lg` (`NLP_CONF_FILE`
  default) and only the `server` extra, so no `torch` or `transformers` for the model. Our image either builds their
  Dockerfile with `NLP_CONF_FILE=presidio_analyzer/conf/no_op.yaml` and adds our layer, or installs the wheel and takes
  `app.py`, which is then a file we carry at each upgrade.
- No authentication. TLS only through gunicorn's options.

## Not verified

- The real model: loading time, memory, speed, quality; a load longer than gunicorn's 30 s default timeout.
- The official image itself, a build from its Dockerfile, a read-only file system, Python 3.12, `torch`/`transformers`
  at the versions of their lock file (used here: 2.16.0 and 5.27.1).
- A `model_name` downloaded from Hugging Face; offline use was with a local folder.
- ONNX weights in the recognizer (source only).
- Quality of any rule; behaviour under load or with several threads sharing one model.

## Reproduce

```sh
# from this folder
python3 -m venv /tmp/vr && /tmp/vr/bin/pip install presidio-analyzer==2.2.366 flask gunicorn==25.3.0
python3 -m venv /tmp/vd && /tmp/vd/bin/pip install presidio-analyzer==2.2.366 flask gunicorn==25.3.0 torch transformers
mkdir -p /tmp/app /tmp/log
for f in app.py logging.ini; do
  curl -sSf -o /tmp/app/$f https://raw.githubusercontent.com/data-privacy-stack/presidio/2.2.366/presidio-analyzer/$f
done
export D=$PWD APP_DIR=/tmp/app VENV=/tmp/vr LOG=/tmp/log NO_PROXY=127.0.0.1
. ./start.sh

start rules conf/rules.yaml 3911; rss rules
curl -s 127.0.0.1:3911/analyze -H 'Content-Type: application/json' \
  -d '{"text":"badge BDG-123456, tel 342 000 1234","language":"it"}'
python3 bench.py 3911; stop rules
GUNICORN_CMD_ARGS="-k gthread --threads 8" start b conf/rules.yaml 3911; python3 bench.py 3911; stop b
WORKERS=4 start b conf/rules.yaml 3911; python3 bench.py 3911; stop b

# the local module
GUNICORN_CMD_ARGS="-c $D/local/gunicorn_local.conf.py" start local conf/local_module.yaml 3913
curl -s 127.0.0.1:3913/analyze -H 'Content-Type: application/json' -d '{"text":"Ticket TCK-1234","language":"it"}'
stop local

# the model, then what the loader does and does not do
/tmp/vd/bin/python make_tiny_model.py /tmp/tiny
/tmp/vd/bin/python -B probes.py /tmp/tiny
VENV=/tmp/vd start model conf/model.yaml 3914     # conf/model.yaml expects the folder /tmp/tiny
python3 -c 'import json;print(json.dumps({"text":"a "*100+"anna rossi","language":"it"}))' >/tmp/long.json
curl -s 127.0.0.1:3914/analyze -H 'Content-Type: application/json' -d @/tmp/long.json   # [] : truncated, no log
stop model

# the silent failure: the same model, a tokenizer that does not know its limit
cp -r /tmp/tiny /tmp/tiny_nomax
python3 -c 'import json;p="/tmp/tiny_nomax/tokenizer_config.json";c=json.load(open(p));del c["model_max_length"];json.dump(c,open(p,"w"))'
sed s#/tmp/tiny#/tmp/tiny_nomax# conf/model.yaml >/tmp/nomax.yaml
VENV=/tmp/vd start nomax /tmp/nomax.yaml 3915
curl -s 127.0.0.1:3915/analyze -H 'Content-Type: application/json' -d @/tmp/long.json   # [] and a warning
stop nomax

# the wrapper: same model, CheckedHfRecognizer, /info and the body limit
sed 's/name: HuggingFaceNerRecognizer$/name: CheckedHfRecognizer/' /tmp/nomax.yaml >/tmp/checked.yaml
(cd /tmp/app && ANALYZER_CONF_FILE=/tmp/checked.yaml PYTHONPATH=$D/local:/tmp/app HF_HUB_OFFLINE=1 \
  MODEL_DIGEST=sha256:demo /tmp/vd/bin/gunicorn -b 127.0.0.1:3919 "pandokos_demo.serve:create_app()")
curl -s 127.0.0.1:3919/info
curl -s 127.0.0.1:3919/analyze -H 'Content-Type: application/json' -d @/tmp/long.json   # 500, the model failed
```
