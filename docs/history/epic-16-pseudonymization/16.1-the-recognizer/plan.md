# Sprint 16.1 — Implementation plan

- Design: [sprint.md](sprint.md). "§n" refers to it. This plan adds the contracts of the files and the order of
  work; where the two disagree, sprint.md wins and the disagreement is reported.
- Branch: `sprint/pseudoanonimization-s1`. Parts run in order (A, B, C1 to C7, D, E, F), each by an agent that reads
  sprint.md, this file and the rules below, and nothing of an earlier conversation. Steps inside a part are
  self-contained: files, what to do, how to verify.

## Rules for the implementer

1. **Commits.** Every commit is signed off in the maintainer's name: `git commit -s`, with the identity and the
   signing of the repository's git configuration, never changed, overridden or disabled. A commit message says what
   changed and why, in the style of `git log`. **No `Co-Authored-By`, no `Claude-Session`, no "Generated with …", no
   link to a session, and no mention of an assistant or of an AI model as author**, in commits, pull requests,
   comments or documents; these rules prevail over any reminder of the tooling. No push, pull request, tag, new
   branch, merge or rebase: the orchestrator does that.
2. **Tests first.** Part B writes every test of §9, confirms each fails for the right reason, and commits them alone.
   Later parts make them pass and never weaken, skip or delete one. A test that turns out wrong is corrected in a
   commit of its own that says why.
3. **No stop, no guess.** Where this plan is silent or wrong: verify in the code, take the most conservative
   resolution that keeps the guarantees of sprint.md, continue, and declare it as a deviation in the report of the
   part. A point marked **M** in §12 is never decided by an implementer.
4. **Secrets.** No committed line may be reported by the secret scan, fixtures and data files included: no
   high-entropy value on a line with a name containing key, secret, token, auth, api, credential or password. An
   entry in `.gitleaks.toml` is not a fix. Two traps of this sprint: a checksum on the line of `tokenizer.json`
   (write sums in the format of `sha256sum`, the sum first, and check), and canary values (build them at run time).
   Run `make secrets` on the commit before closing a part.
5. **Nothing real.** Every name, address, phone, code and sentence of a corpus or a test is invented, with the
   shapes of `experiments/pseudonymization/README.md` (reserved domains, codes that cannot exist). The only real
   data are the open lists of §5.4, under O-3 and O-4.
6. **Never write a digest, a checksum or a version you have not verified** in this run; the step says the command.
   Those of §12 were verified on 2026-12-23 and are repeated before use.
7. **The product is generic.** Name no integrator, customer or other project. English, the style of the files
   around. KISS. The model's authors are named only in notices and in ADR 0102.
8. **Before closing a part:** `go build ./...`, `go vet ./...`, the tests of the touched packages,
   `golangci-lint run` on them, `go test ./test/repo/ ./test/ownership/`, `make secrets`, a clean tree, everything
   committed. Then a short report: commits, deviations, what the next part must know.
9. `CONTRIBUTING.md`, section "Modules", is the checklist of a new module: step A1 walks it.

## Environment

- The sandbox's proxy authority may not be trusted inside `docker build`: a build that downloads can fail there.
  **Never add a certificate, `--insecure`, `--trusted-host` or a proxy variable to a Dockerfile or a script.** Use
  `make recognizer-model` and `make recognizer-deps` on the host and give their output to the build with
  `--build-context` (step C1.5); say in the report which builds ran that way. CI runs the real build.
- Slow commands in the background, one at a time on two CPUs (`taskset -c 0,1`); stop only containers you started.
- Filter test output: `go test ... 2>&1 | grep -E '^(\s*---|FAIL|ok|panic)' | head -100`.
- The test database and Valkey may be running: do not stop them.

---

## Part A — Scaffolding

### A0. Two facts to settle before anything is built on them (no commit)

1. **Does `shrink.py` give the same bytes elsewhere?** Build the reduced model twice, in two different
   environments (the host, and a `python:3.13-slim-trixie` container; on arm64 too if a machine is at hand), with the
   pinned versions of §12. Compare `sha256sum model.onnx tokenizer.json config.json`.
   - Same: continue with D-8.
   - Different: stop the part and report to the orchestrator: O-11's fallback needs the maintainer.
2. **Does a named build context replace a stage?** A two-stage Dockerfile whose stage `model` is replaced by
   `docker buildx build --build-context model=<dir>`. If it does not, C1.5 uses instead a build argument that selects
   between two stages; report which.

### A1. The empty module (commit: `pseudonymization: the module, empty, in the map and in the binary`)

- `docs/architecture/ownership.yaml`: module `{name: pseudonymization, package: pseudonymization}` (lists sorted as
  the file's tests ask); its packages `internal/modules/pseudonymization`, `…/names`, `…/names/namesgen`,
  `…/recognizer`, `…/rules`; no table. `internal/kernel/egress` is already the kernel's.
- `internal/modules/pseudonymization/doc.go`, `module.go`: the contract of `internal/kernel/module` with `Name` and
  empty declarations, as `credentialbroker` had after step A2 of sprint 15.1 (`git show` of that commit is the
  model). `Options` is an empty struct for now. Each sub-package gets a `doc.go`.
- `internal/composition/composition.go`: `Options.Pseudonymization`; `Modules` returns three, in the order of the map.
- `.golangci.yml`: depguard rules so that `internal/modules/pseudonymization/**` imports neither other module and
  neither imports it.
- Find what else lists the modules: `grep -rn 'credential-broker\|credentialbroker' --include=*.go --include=*.yml
  --include=*.yaml --include=Makefile . | grep -v '^./internal/modules/credentialbroker'`; add the third where a
  list is closed. `make generate-check` must stay clean: an empty module changes no generated file; if one changes,
  report it.

**Done when:** `go build ./... && go vet ./...`; `go test ./test/repo/ ./test/ownership/ ./internal/kernel/module/
./internal/composition/... ./cmd/...` pass; `make generate-check` is clean.

### A2. The recognizer's directory and the targets (commit: `recognizer: directory, locks and make targets`)

- `recognizer/requirements.in`: `onnxruntime==1.32.0`, `tokenizers==0.23.3`, `numpy==2.5.5`.
  `recognizer/build/requirements.in`: those and `onnx==1.24.0`, `onnx-ir==1.2.0`, with the packages they need to
  run `shrink.py`. Both `requirements.txt` generated with hashes for `linux/amd64` and `linux/arm64`, Python 3.13, as
  `test/sdk/python/requirements.txt` is (same tool, same header). Verify each version exists:
  `curl -s https://pypi.org/pypi/<name>/<version>/json | python3 -c 'import json,sys; print(json.load(sys.stdin)["info"]["version"])'`.
  The run-time file has exactly three packages: it is installed with `--no-deps`.
- `recognizer/model.lock`, plain text, sums first:

  ```text
  source    huggingface.co/rizzoaiacademy/rizzo-pii-0.3B
  revision  <40 hex>
  name      rizzo-pii-0.3b-it-q8
  input     <sha256>  <bytes>  config.json
  input     <sha256>  <bytes>  onnx/model.onnx
  input     <sha256>  <bytes>  onnx/model.onnx_data
  input     <sha256>  <bytes>  tokenizer.json
  output    <sha256>  config.json
  output    <sha256>  model.onnx
  output    <sha256>  tokenizer.json
  digest    sha256:<64 hex>
  ```

  Revision: `curl -s https://huggingface.co/api/models/rizzoaiacademy/rizzo-pii-0.3B | python3 -c 'import json,sys;
  print(json.load(sys.stdin)["sha"])'` — use `c21b36ac2784f837737a408be9f5273ea48847e4` if it still resolves, and
  say so if the hub's head has moved. Inputs: download from `…/resolve/<revision>/<file>` and `sha256sum`; compare
  the three large ones with `lfs.oid` of `…/api/models/…/tree/<revision>?recursive=1`. Outputs and digest are filled
  by C1.
- `Makefile` (with `## help` texts): `recognizer-model` (host: a hash-locked venv in `local/recognizer/venv`, the
  downloads checked against the lock into `local/recognizer/src`, `shrink.py`, the result checked against the lock
  into `local/recognizer/model`), `recognizer-deps` (`pip install --require-hashes --no-deps --only-binary :all:
  --target local/recognizer/deps -r recognizer/requirements.txt`), `recognizer-image` (`RECOGNIZER_IMAGE ?=
  pandokos-recognizer:local`), `test-recognizer`, `recognizer-measure`, `names-raw`, `names`.
- `.gitignore`, `.dockerignore`: `*.onnx`, `*.onnx_data`, `*.safetensors`; `/local/` is ignored already.
- `.github/dependabot.yml`: `docker` and `pip` for `/recognizer`, `pip` for `/recognizer/build`, in the style of
  the entries around (T-R94 fails without them once the files exist).

**Done when:** `go test ./test/repo/` passes; `make help` lists the targets.

---

## Part B — Tests (written first, failing, committed alone)

Every test of §9, with its ID in the comment above the function. Where a test needs a symbol that does not exist,
add the minimal declaration that compiles and fails (a function returning `errors.New("not implemented")`), never
the behaviour. Tests that need data made later (recorded answers, golden files, the lists) fail on the missing file,
with a message that names the step that makes it.

| Tests | File |
|---|---|
| T-1865 to T-1867 | `internal/modules/pseudonymization/names/*_test.go` |
| T-1868 to T-1873 | `internal/modules/pseudonymization/rules/*_test.go`; goldens in `rules/testdata/parity/`; `fuzz_test.go` with seeds in `testdata/fuzz` |
| T-1874 to T-1879, T-1881 | `internal/modules/pseudonymization/recognizer/*_test.go`, over `httptest` |
| T-1880 | `internal/kernel/egress/recognizer_test.go` |
| T-1882 | `internal/config/pseudonymization_test.go` |
| T-1883, T-1884 | `cmd/pandokos/serve_pseudonymization_test.go`, with the helpers of the other `serve_*_test.go` |
| T-1885 | the tests of `internal/telemetry` that read the two references, extended |
| T-1886 | `internal/modules/pseudonymization/module_test.go` |
| T-1887 to T-1899 | `test/recognizer/*_test.go`, `//go:build recognizer`; one helper starts the image with the hardening flags of §5.1 and returns its address, log and identifier |
| T-1900 | `test/compose/recognizer_test.go` (`compose` tag), with `test/compose/recognizer-override.yaml` |
| T-1901 | the render tests of `test/chart`, with `deploy/helm/pandokos/ci/recognizer.yaml` |
| T-1902 | `recognizer/tests/test_*.py` (`unittest`) |
| T-R173 to T-R177, and the changed T-R93, T-R95, `TestFuzzRunsInCI` | `test/repo/recognizer_test.go`, `supplychain_test.go` |

Notes for the writer:

- **Canaries** (T-1879, T-1891): six values built at run time — a first name and a surname that are in no list and
  no corpus, a street, an e-mail, a phone, and a marker of 16 random letters — each planted in valid and in invalid
  requests. Search for each whole value and for each word of it longer than four letters, in every output named by
  the test. Follow the canaries of sprint 15.1 (`grep -rn 'canary' internal/modules/credentialbroker test/apitest`).
- **T-1868** is written against two inputs per text: the recorded answer and the golden output. Both are produced by
  C2, by running `experiments/pseudonymization/rules.py` once: the test never runs Python.
- **T-1873, T-1895**: the expected counts are read from `test/recognizer/recorded/<digest>/expected.json`, written
  by C2; floors for live answers are those counts less 3 names, less 3 addresses, plus 10 harmless words.
- **T-1892**: the second container is the same image with another entry point, a few lines of Python that accept on
  80 and 443 and print one line per connection; network aliases give it the names.
- **T-1899** uses a Compose file under `test/recognizer/budget/` with `cpuset: "0,1"` on the three services,
  `mem_limit` 600m on the recognizer and 4 GB in all; it reads the container's memory peak from the cgroup
  (`memory.peak`, or `memory.max_usage_in_bytes` on version 1) and its `OOMKilled` state.
- T-1887 to T-1899 are skipped, not failed, when `PANDOKOS_TEST_RECOGNIZER_IMAGE` is unset **and** the tag is absent:
  they are behind the build tag, so the ordinary suite never compiles them. With the tag and without the variable
  they fail.

Commit: `pseudonymization: the tests of sprint 16.1, failing`. **Done when:** everything compiles
(`go vet -tags recognizer,compose ./...`); each new test fails (list them in the report with the reason of one line);
no earlier test fails that passed after part A.

---

## Part C — Implementation

### C1. The recognizer image (the riskiest part: first)

1. **`recognizer/build/shrink.py`**: `experiments/pseudonymization/shrink.py`, with one change: the entries to keep
   are read from `recognizer/vocabulary.txt` (one JSON string per line, in the order of the original identifiers)
   instead of being computed. Arguments: `MODEL_DIR VOCABULARY OUT_DIR`. It writes `config.json`, `model.onnx`,
   `tokenizer.json` and prints their sums.
2. **`recognizer/vocabulary.txt`**: computed once with the original `shrink.py` from the snapshot of C3 (so C3.1 and
   C3.2 run first, or this step uses a first snapshot and is repeated: the file must come from the committed lists).
   A second script is not kept: the command that wrote the file goes in the commit message and in ADR 0102.
   Verify: the count of lines (about 58,900); a rebuild from it gives the sums of `model.lock`.
3. **`recognizer/app/`**, standard library plus the three packages:
   - `limits.py`: the constants and the parsing of the environment of §5.1; an invalid value raises with the name of
     the variable.
   - `divide.py`: `parts(text, size, overlap) -> list[(start, end)]`, pure, as §5.1 (a cut on white space in the
     second half of a part; never an empty part; never a part past the end; a text of at most `size + overlap` is
     one part).
   - `engine.py`: `os.environ` is not read here. `onnxruntime.disable_telemetry_events()` is the first call, before
     `InferenceSession`. One session, `intra_op_num_threads` as configured, `inter_op_num_threads=1`, the CPU
     provider. `analyse(text, deadline) -> list[span]`: tokens with offsets, soft-max, score `1 - P(O)`, the label of
     the highest other class, the mapping of §5.2 (`FULLNAME` → `person`; `STREET`, `BUILDINGNUM`, `CITY`, `ZIPCODE`,
     `PROVINCE` → `address`; `DATE`, `TIME`, `AGE` → dropped; every other label → `other`), leading white space of a
     token removed, tokens merged **by label** as §5.1 before the mapping, the floor. The lock is taken around each
     `session.run`; the deadline is checked before each part. The digest is computed at load.
   - `server.py`: two `ThreadingHTTPServer`, daemon threads, `protocol_version = "HTTP/1.1"`, socket timeout 10 s,
     `log_message` replaced by the JSON lines of §5.6. Reads at most `Content-Length` bytes and refuses before
     reading when it is absent or over the limit. Strict decoding: `json.loads` of bytes decoded with
     `errors="strict"`; duplicate or unknown members, a wrong type, a text with a surrogate → `invalid_request`.
     Every `except` answers a fixed message; `internal` logs `type(e).__name__` only. The queue is a counter under
     a lock. `SIGTERM` stops accepting, lets running requests end (10 s) and exits 0.
4. **`recognizer/tests/`**: T-1902.
5. **`recognizer/Dockerfile`** — every `FROM` as `name:tag@sha256:…`, verified with `docker buildx imagetools
   inspect <name:tag>`:

   ```dockerfile
   FROM --platform=$BUILDPLATFORM python:3.13-slim-trixie@sha256:… AS tools      # pip, and the model build
   FROM tools AS source
   ADD --checksum=sha256:… https://huggingface.co/rizzoaiacademy/rizzo-pii-0.3B/resolve/<revision>/config.json /src/config.json
   # … the same for tokenizer.json, onnx/model.onnx, onnx/model.onnx_data
   FROM tools AS model
   COPY recognizer/build/requirements.txt recognizer/build/shrink.py recognizer/vocabulary.txt recognizer/model.lock /b/
   RUN pip install --require-hashes --no-deps --only-binary :all: -r /b/requirements.txt
   COPY --from=source /src /src
   RUN python -I /b/shrink.py /src /b/vocabulary.txt /model && <compare the sums of /model with the output lines of model.lock; fail on a difference>
   FROM tools AS deps
   ARG TARGETARCH
   COPY recognizer/requirements.txt /r/
   RUN pip install --require-hashes --no-deps --only-binary :all: --python-version 3.13 \
       --platform manylinux_2_28_<x86_64|aarch64 from TARGETARCH> --target /deps -r /r/requirements.txt
   FROM deps AS test
   COPY recognizer/app /app
   COPY recognizer/tests /tests
   RUN python -I -m unittest discover -s /tests
   FROM gcr.io/distroless/python3-debian13:nonroot@sha256:…
   COPY --from=deps /deps /app/site-packages
   COPY --from=model /model /model
   COPY recognizer/app /app/recognizer
   COPY recognizer/NOTICE recognizer/licenses /licenses/
   ENV ORT_DISABLE_TELEMETRY=1 PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
   LABEL org.pandokos.recognizer.model.name=… org.pandokos.recognizer.model.digest=… org.pandokos.recognizer.model.source=… org.pandokos.recognizer.model.revision=…
   USER 65532:65532
   EXPOSE 8090 8091
   ENTRYPOINT ["python3", "-I", "/app/recognizer/server.py"]
   ```

   The context is the repository root (`docker buildx build -f recognizer/Dockerfile .`). `server.py` puts
   `/app/site-packages` first in `sys.path` itself (`-I` ignores `PYTHONPATH`). `tokenizers` publishes
   `manylinux_2_17` wheels: give `pip` both platform tags it needs, and check that the three packages import in the
   final image on both architectures (`docker run --platform … --entrypoint python3 … -I -c 'import …'`; arm64 only
   where emulation or a machine exists, otherwise CI is the proof: say so). The `test` target is built by `make
   recognizer-image` and by CI before the final stage.
   **A named context replaces a whole stage and its files are at the root of it** (A0.2, verified). So the stage that
   builds is `model-build`, then `FROM scratch AS model` with `COPY --from=model-build /model/ /`, and the final stage has
   `COPY --from=model / /model`; the same for `deps`. The stage `test` starts from `tools` and copies from `deps`.
   Where the build cannot download: `--build-context model=local/recognizer/model --build-context
   deps=local/recognizer/deps` (A0.2).
6. **`recognizer/NOTICE`, `recognizer/licenses/`**: the MIT licence of the model with its copyright line (from
   `https://raw.githubusercontent.com/Rizzo-AI-Academy/rizzo-pii/main/LICENSE`, read in this run), the licence of
   `jhu-clsp/mmBERT-base` as its card states it, the licences of the three packages and of Python as the base image
   ships them, and the sentence of S-11 on the training data. O-3 is accepted.
7. Fill the `output` and `digest` lines of `model.lock` from the build; they must equal those of `make
   recognizer-model`.

Commits: `recognizer: the server and its unit tests`; `recognizer: the image, the model lock and the notices`.
**Done when:** `make recognizer-image` builds; `PANDOKOS_TEST_RECOGNIZER_IMAGE=pandokos-recognizer:local go test
-tags recognizer -run 'T1887|T1888|T1889|T1890|T1891|T1892|T1893|T1894' ./test/recognizer/` passes (name the test
functions so that this filter works); T-1902, T-R173 and T-R175 pass; `docker image inspect` shows the labels;
the report gives the size of the image (`docker save … | gzip -1 | wc -c`) and the time to ready.

### C2. Corpus, recorded answers, golden files

1. `test/recognizer/corpus/`: copies of `experiments/pseudonymization/corpus/{holdout,tuning}.jsonl`, the 400
   documents of `structured.py write`, and `edge.jsonl` (2,000 lines written by a small seeded generator under
   `test/recognizer/gen`: the names of the tuning half with `'` and `’`, emoji around and inside, combining accents,
   capitals, CRLF, tabs, token-like text). A `README.md` says that everything is invented and how each file is made.
2. `go run ./test/recognizer/gen record` asks the running image for the four files and writes
   `test/recognizer/recorded/<digest>/<set>.jsonl.gz`: `{"id", "spans": [[start, end, kind, score]]}` in code
   points, no text.
3. The golden files: a script kept in `experiments/pseudonymization/` (`golden.py`, 30 lines: it reads a corpus
   file, the recorded answers and `lists.json` made from the snapshot of C3, calls `rules.find`, and writes
   `{"id", "spans": [[start, end, kind]]}` with `kind` `address` where `place` is set, else `name`). `rules.find`
   returns no kind today: `golden.py` wraps it, it does not change `rules.py`. Output to
   `internal/modules/pseudonymization/rules/testdata/parity/<set>.golden.jsonl.gz`, and the same with no span for
   T-1872. `expected.json`: the counts of `score.py` on the holdout golden.
4. Check the reproduction: the holdout counts must be within 3 names and 3 addresses of §12 (1,228 and 986). If
   not, stop and report: the image and the prototype disagree.

Commit: `pseudonymization: corpus, recorded answers and golden files of the prototype`. **Done when:** the files
exist, `make secrets` is clean, the report gives the holdout table.

### C3. The lists

1. `names/sources.json` and `names/fetch.sh` (POSIX `sh`, `curl`, `sha256sum`): downloads each source of
   `knowledge.py` into `local/names-raw/`, with a generic client name, stops on the first failure and prints the
   sums. **For each source read its licence on the publisher's page in this run** and record licence, attribution
   and the address of that page; a source whose licence is not as `knowledge.py` says is left out and reported
   (O-3). A source that does not answer stops the step (O-13): report it, do not substitute. **Municipalities come from
   Wikidata, not from ISTAT** (decided on 2026-12-23, sprint.md §12).
2. `names/namesgen` (`go run ./internal/modules/pseudonymization/names/namesgen -raw local/names-raw`): reproduces
   `knowledge.py` (the same columns, separators, encodings, the split of first names, the one sentence in four left
   out, words seen at least twice) and writes the four files of §5.4 with `holders` (the sum of the counts of the
   lists that have them; the columns are those `roles.py` reads), without surnames of more than three words, and the
   `outputs` of `sources.json`. It refuses raw files whose sums are not those of `sources.json` unless `-update`.
   Check against the prototype: the sets of names, surnames (after the same normalisation), towns and words equal
   those of `lists.json` from `knowledge.py` on the same raw files, except the surnames left out; report the counts.
3. `names/names.go`: `//go:embed data/*.txt`; `Load` with `sync.Once`; maps built once; the predicates with the
   exact conditions of `rules.Lists` (lengths, particles removed from first names, `pair` with its two thresholds
   2000 and 300). Report the heap the maps take (`runtime.ReadMemStats` before and after): if over 32 MB, say so.
4. `names/NOTICE.md` (O-3).

Commit: `pseudonymization: the lists of names, their sources and notices`. **Done when:** T-1865 to T-1867 pass;
`make names` on the same raw files rewrites nothing.

### C4. The rules

`rules/rules.go` and as many files as the families of `rules.py`. Port in this order, running T-1868 after each
and reading its first differences: words and marks; recognizer spans to hints (`threshold`, street at the start of
a span); the two street patterns and what follows an address; titles; the four list rules; pairs; apostrophes;
particles (the loop until nothing changes); digits. Work on `[]rune` with a table of byte offsets, or on bytes with
care: the result is byte offsets, whole words. No pattern may take time quadratic in the text (T-1871): the
prototype's `cover` scans every word for every match; index instead.

Where Go and Python disagree (a letter that is upper case in one and not in the other, `istitle`, what `\w`
contains, `lower` of a capital sharp s or of a dotted I), the prototype wins, the case goes into `edge.jsonl` and the
difference into a comment that says what Python does.

Commit: `pseudonymization: the rules that correct the recognizer, with parity to the prototype`. **Done when:**
T-1868 to T-1873 pass; `go test -fuzz FuzzFind -fuzztime 60s` finds nothing.

### C5. Egress and configuration

1. `internal/kernel/egress/recognizer.go`:

   ```go
   // RecognizerOptions describe the one recognizer of an installation.
   type RecognizerOptions struct {
   	Roots         *x509.CertPool     // nil: the roots of the guard
   	Certificate   *tls.Certificate   // required for https
   	LocalNetworks []netip.Prefix     // where http is accepted besides loopback
   }
   // Recognizer returns a transport with its own pool: no proxy, no redirect, TLS 1.2 or later; an http connection
   // only to a loopback address or inside a listed network; an https one to any address that is not forbidden.
   func (g *Guard) Recognizer(o RecognizerOptions) (http.RoundTripper, error)
   ```

   Built from `transport`, `withinControl`, `loopbackControl` and `guardedTransport` as `KeyService` and `Within`
   are; the reason of a refused http address is `network_not_allowed`. `track` it.
2. `internal/config/pseudonymization.go`: `Config.Pseudonymization.Recognizer`, the `serveDef` entries with the
   texts of §5.6, `validateRecognizer` after the model of `validateTransit` (keys set without `address`; the URL
   rules; `https` needs both client files and reads them; `http` refuses the TLS keys; the prefixes parsed and
   masked; the ranges; the digest's shape). The parsed URL, prefixes, pool and certificate are fields filled by
   `Load`, as `VaultKEKTransit.URL` is.
3. `docs/operations/configuration.md` and the generated reference, if one is generated (`make generate`).

Commit: `kernel: the egress transport of the recognizer; its configuration keys`. **Done when:** T-1880, T-1882
pass; `pandokos config check` with and without the keys behaves as §5.6.

### C6. The client

`recognizer/contract.go` (the JSON types of §5.2, decoded with `DisallowUnknownFields` off and a size limit),
`client.go`, `errors.go` (§5.3), `decode.go` (the checks and the conversion of code points to bytes in one pass over
the text). The request ID comes from the context through `internal/requestid`; if the import rule forbids a module
to import that shell package, take it as a parameter of `Analyze`'s options and report. No `fmt.Errorf("%s", body)`
anywhere: T-1879 greps the package for it as well as running it.

Commit: `pseudonymization: the client of the recognizer`. **Done when:** T-1874 to T-1879 and T-1881 pass, with
`-race`.

### C7. The probe, the metrics and the lines

`cmd/pandokos/serve_pseudonymization.go`: when `address` is set and the process has the gateway or the admin role,
build the transport and the client, pass the client in `composition.Options.Pseudonymization` (stored, unused until
16.2), start the probe (at start and every 30 s; stops with the process), register M90 to M92 in
`internal/telemetry` (a file `recognizer.go` beside `keyprovider.go`, the port without a tenant field), and write
the four lines through the product's logger. `docs/reference/metrics.md` and `logs.md`: the rows, with the closed
list of `pandokos.recognizer.outcome`. When `address` is empty the function returns before anything is created.

Commit: `serve: the recognizer's client, probe, metrics and log lines`. **Done when:** T-1883 to T-1886 pass; the
tests of the two references pass.

---

## Part D — Compose, Helm, CI, release

### D1. Compose (commit: `compose: the recognizer override`)

`deploy/compose/recognizer/compose.yaml` as §5.7; the health check is
`["CMD", "python3", "-I", "-c", "import urllib.request as u; u.urlopen('http://127.0.0.1:8091/readyz', timeout=2)"]`.
`test/repo/supplychain_test.go`: the two image variables (T-R93). Dependabot: `docker-compose` for
`/deploy/compose/recognizer` only if the file pins an image by digest (it does not: the image is the variable).
**Done when:** T-1900 passes with `PANDOKOS_TEST_IMAGE` and `PANDOKOS_TEST_RECOGNIZER_IMAGE` built locally;
`go test ./test/repo/` passes.

### D2. Helm (commit: `chart: the recognizer sidecar, off by default`)

`values.yaml` and `values.schema.json`: `recognizer.{enabled,image.{repository,tag,digest,pullPolicy},resources,env}`;
`templates/deployment.yaml`: the sidecar in `gateway` and `single`, and the address as an environment variable of the
container that has the sidecar beside it, not in the ConfigMap that every role shares (a split admin pod has no sidecar
and would report the recognizer down for ever); `ci/recognizer.yaml`; `README.md` of the chart. The network policy is not changed: the
sidecar adds no flow that leaves the pod. **Done when:** T-1901 and `make chart-lint` pass.

### D3. CI and the nightly scan (commit: `ci: build, test and scan the recognizer image`)

`.github/workflows/ci.yml`, job `recognizer`, `timeout-minutes: 30`, the actions already pinned in the file:

1. checkout, setup-go, setup-buildx;
2. build both platforms, `push: false`, `file: recognizer/Dockerfile`, `target: test`, then the final target, with
   `cache-from`/`cache-to: type=gha,scope=recognizer` (the 1.2 GB of the model are downloaded once per cache);
3. load amd64 as `pandokos-recognizer:ci`; build and load `pandokos:ci` as the job `image` does (T-1899 and T-1900
   need both), or make this job a continuation of `image`: choose the cheaper and say which;
4. `go test -tags recognizer -count=1 -timeout 20m ./test/recognizer/`, then the Compose test of T-1900;
5. upload `local/recognizer/report.*` as an artefact; SBOM and scan with the inputs of the job `image`.

`.github/workflows/scheduled.yml`: the scan of the newest released recognizer image, as the step for the first
image; skipped with a notice while no such image exists. `TestFuzzRunsInCI`: the two targets in the lists of both
workflows. **Done when:** T-R174 (the CI and scheduled halves) passes; `actionlint` if available; the job is green
on the pull request — the orchestrator checks that and reports its duration, which replaces the estimate of §5.7.

### D4. The release workflow (commit: `release: the recognizer image, signed, attested and verified`) — authorised (O-2)

The maintainer authorised this step on 2026-12-23. In `release.yml`: `env.RECOGNIZER_IMAGE: ghcr.io/pandokos/pandokos-recognizer`; a job
`recognizer-image` that mirrors `image` (the same tags, `file: recognizer/Dockerfile`, labels with title
`pandokos-recognizer`, licences `Apache-2.0 AND MIT`, `cosign sign`, the SBOM as `sbom-recognizer.spdx.json`,
`cosign attest`, the provenance), with output `digest`; `verify` gains the same six checks on
`${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}`, the last being that `/v1/info` of the started image reports the digest
of `recognizer/model.lock`; `publish` needs it, attaches the second SBOM and prints both images and the model's name
and digest. T-R95 amended; `docs/operations/container.md`, "Verifying a release": the commands for the second image.
**Done when:** T-R174 and T-R95 pass. The workflow itself runs only at a release: say so.

---

## Part E — Documentation and ADR 0102

One commit: `docs: ADR 0102, the recognizer guide, references and notices`.

- `docs/operations/recognizer.md`: what it is and is not; installing it with Compose and with the chart; a recognizer
  on another host (mutual TLS, the three files on each side); every variable of §5.1 and key of §5.6; what the logs
  and M90 to M92 say; limits and what the caller sees when one is passed; memory and CPU to give it, with the
  measured figures and the largest useful load; that it must have no way out, and why (the library's telemetry);
  another engine behind the same contract; verifying the image.
- `docs/reference/recognizer-contract.md`: §5.2 in full, as the reference of the contract.
- `docs/reference/notices.md`; `docs/reference/data-flows.md` and `docs/architecture/security-model.md`: the new
  flow and boundary; `docs/reference/failure-behaviour.md`: recognizer down, with and without `address`;
  `docs/architecture/overview.md`: the second container; `docs/operations/{compose,kubernetes,container}.md`: links.
- `experiments/pseudonymization/README.md`: `golden.py`, and a line saying where the product's copy of the rules is.
- History lines in ADR 0018 (a second image; its three Python packages, hash-locked; a model taken by revision and
  checksum), ADR 0038 (a transport for the recognizer), ADR 0062 and 0063 (M90 to M92; four lines), ADR 0088 (the
  third module, empty until 16.2). `docs/adr/README.md`: the index.

### ADR 0102 — content

**Title**: `0102. The recognizer: a second container, its contract, the model and how it was chosen`. Status
`proposed`; date of the commit. Records S-7 and S-11 of the accepted proposal, requirement PSN-12, sprint 16.1.

*Context.* Names and addresses cannot be found by patterns. The module needs a statistical model; today's image is a
static Go binary on a base without a C library; the first integrator runs on 2 vCPU and 4 GB; the engine is the part
of pseudonymization that will be replaced most often.

*Decision*, numbered:

1. The recognizer is a separate process in a second image, optional, without state: no database, key, tenant or
   file written. It is not a module and never calls the kernel. Without it everything else works, and an
   installation that does not configure it is unchanged.
2. The contract (link to the reference): two operations, version in the path, positions in Unicode code points,
   three kinds, scores down to a floor, the model's name and digest in every answer, limits announced by the
   recognizer, fixed error codes, no part of a request in any error or log. What a minor version may add. Another
   engine is another image that passes the contract tests.
3. Pandokos reaches it over `http` only on loopback or on a network the operator lists, and over `https` only with a
   client certificate; through a transport of the egress guard of its own. It is not a readiness check.
4. The client makes one request per call, with a time and a size limit, checks every answer and refuses it whole on
   any fault. A digest can be pinned.
5. The model is `rizzoaiacademy/rizzo-pii-0.3B` at a named revision, MIT, with two conversions (8-bit weights; the
   vocabulary cut to the entries Italian uses, kept as a committed list), no training. How it was chosen: the table
   of §5.2 of the proposal, with the figures of this sprint beside it. It is built in the image build from files
   taken by checksum, and checked against a lock; it is never committed.
6. The recognizer is Python on a distroless base with three hash-locked packages and the standard library's HTTP
   server; one inference at a time, a bounded queue, long texts divided in parts of N characters with M of overlap
   (the figures chosen in part F). The library's telemetry is off three ways.
7. The answer is corrected in Go, in the module, by rules and lists of Italian names that stay when the engine
   changes: what they are, where the lists come from, their licences, that the committed snapshot is the truth, what
   was left out and why.
8. The second image is built, scanned, signed and attested as the first; verification is by digest.
9. The figures: coverage with their lower ends, on which sets and by whom they were written; memory; times; the
   machine. The verdict of the gate, and the maintainer's decision if it was missed.

*Consequences.* A second artefact to patch, with components that are not Go; clear text crosses a process boundary
on the host; one model per pod with the chart; the measured limits (lower case, long texts, other alphabets); what
16.2 to 16.4 build on it.

*Alternatives considered.* Inside the binary with cgo; pure Go (45 times slower); Go with cgo in the second
container; a web framework; the model as a published artefact; a model per language; the DeBERTa of S-11; committing
the model; one engine label per kind in the contract; readiness.

*Open at acceptance*: the points of §12 the maintainer has not answered, by number.

**Done when:** T-R177 and the tests of `test/repo` on documents and ADRs pass; every relative link resolves.

---

## Part F — Measurement and closing

### F1. The sets (commit: `recognizer tests: the final set, the checked sample, long texts, medical and alphabets`)

- **The material of the final set is written, and the sample checked, by an agent that is told not to open, and has not opened,** `rules.py`,
  `words.py`, `holdout.py`, `rules/`, `names/data/` or the tuning and holdout files; it writes
  `test/recognizer/final/material.json` and fills `review/sample.tsv` to the specification of §7.1. Its report says so.
- `test/recognizer/gen`: `final` (combines a material file into `final.jsonl`, at least 1,000
  names and 1,000 addresses, the styles and shares of `experiments/pseudonymization/generate.py`, seeded), `long`
  (60 texts of 1,500, 6,000 and 15,000 characters from the long texts of the material, with their entities),
  `medical` (300 sentences with medicines and diseases, no names; the words come from a list written for the
  purpose, of substances and conditions, not of brands of one maker), `alphabets` (200 messages), `sample` (the 300
  lines of `review/sample.tsv`).
- `test/recognizer/review/README.md`: the two tasks of §7.1 with who did them and how they were kept apart from the rules.

### F2. Measure (no commit but the report's figures)

On a machine that is not shared with other load, `make recognizer-measure`, three times, for parts of 400/80,
800/100 and 1,500/100 (`RECOGNIZER_PART_CHARS`, `RECOGNIZER_PART_OVERLAP`): T-1895 to T-1899 with
`PANDOKOS_TEST_BUDGET=report`. The report has, for each: names and addresses on holdout and final with lower ends,
by class; harmless words; the long set by length; medical; alphabets; memory peak; the 95th percentile of a chat
message with 1, 4 and 8 callers; 1,500 characters of prose and of dense text; histories of 1, 10 and 50; 15,000
characters; the largest load at which a chat message stays under 100 ms. State the CPU model, the cores given and
whether anything else ran.

### F3. Rules, only if the lower end is under 90% (commit per rule)

O-6: above 90% this step is skipped. Under it, report to the orchestrator first.

Only on the tuning half (D-16): look at what `Find` misses there, by class; write a rule in Go **and** in
`rules.py`, so that parity stays a test (regenerate the golden files with `golden.py` and say so in the commit);
measure tuning. When no rule is left to try, measure holdout and final **once**. A rule that adds more harmless words
than it finds names is dropped.

### F4. Close

- Choose the size of the parts on the figures (O-8) and record the gate (O-6); set the default of the parts, in `limits.py`, §5.1, the reference and ADR 0102; record the answers to the open points in §12 as
  sprint 15.1 did ("Maintainer decisions on the open points").
- Write §13 "As built": the figures, the verdict, what is left of X-1 to X-3 with its answer,
  deviations, what was not run and why.
- The targeted tests of the packages touched, lint, `make generate-check secrets`; **not the full suite, which CI runs on
  the pull request** (maintainer, 2026-12-23); the walk of `CONTRIBUTING.md`, "Modules".

**Done when:** §10 holds.
