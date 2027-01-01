# The recognizer of personal data that speaks contract version 2. The context is the repository root:
#   docker buildx build -f recognizer2/Dockerfile .
#
# The model is built here from the files that model.lock names, and the packages are installed from their hashes.
# Where a build cannot download, give it what `make recognizer2-model recognizer2-deps` left on the host:
#   --build-context model=local/recognizer2/model --build-context deps=local/recognizer2/deps
# Such a context replaces the whole stage of its name, and its files are at the root of it. The lists of names are
# given the same way: --build-context lists=<folder>, the folder holding what the archive of lists.lock holds.

FROM --platform=$BUILDPLATFORM python:3.13-slim-trixie@sha256:8ecf205d1da0963036b80808e1d91b2a92c6eb305ecf9e663b5b4934e33d0f1f AS tools

FROM tools AS source
ADD --checksum=sha256:45b2fbde495ed4232caa73ecf10363dbf324de5927b1cbad693649f8e12fe17d https://huggingface.co/Horizon-Labs/pii-redactor-base/resolve/7f191a76e1365a9a54df1b617339835ff7e382d2/config.json /src/config.json
ADD --checksum=sha256:46ca8a858edeb9b135e904a6671f93817ec5708f609fefdde19c5172dd68255b https://huggingface.co/Horizon-Labs/pii-redactor-base/resolve/7f191a76e1365a9a54df1b617339835ff7e382d2/onnx/model.onnx /src/onnx/model.onnx
ADD --checksum=sha256:ac6fc8196d1db9ef82e68f6088e8d77d711b8c6f07589cec7d9d59c4adfc9a1e https://huggingface.co/Horizon-Labs/pii-redactor-base/resolve/7f191a76e1365a9a54df1b617339835ff7e382d2/tokenizer.json /src/tokenizer.json

FROM tools AS model-build
COPY recognizer2/build/requirements.txt recognizer2/build/quantize.py recognizer2/model.lock /b/
RUN pip install --require-hashes --no-deps --only-binary :all: -r /b/requirements.txt
COPY --from=source /src /src
RUN python -I /b/quantize.py /src /model \
    && awk '$1 == "output" {print $2 "  " $3}' /b/model.lock >/b/output.sums \
    && cd /model && sha256sum -c /b/output.sums

FROM scratch AS model
COPY --from=model-build /model/ /

FROM tools AS deps-build
ARG TARGETARCH
COPY recognizer2/requirements.txt /r/
RUN case "$TARGETARCH" in amd64) machine=x86_64 ;; arm64) machine=aarch64 ;; *) exit 1 ;; esac \
    && pip install --require-hashes --no-deps --only-binary :all: --python-version 3.13 \
        --platform "manylinux_2_28_$machine" --platform "manylinux_2_27_$machine" --platform "manylinux_2_17_$machine" \
        --target /deps -r /r/requirements.txt

FROM scratch AS deps
COPY --from=deps-build /deps/ /

# The built lists of names and words, <language>/{first,last,common}.txt and SOURCES.md: the archive that lists.lock
# names, taken by its sum.
FROM tools AS lists-build
ADD --checksum=sha256:58aa527e08c67599e4fe79d00392e81101a8002345449effce24a69800eb92f4 https://github.com/pandokos/pandokos/releases/download/recognizer-lists-1/recognizer-lists-1.tar.gz /src/lists.tar.gz
RUN mkdir /lists && tar -xzf /src/lists.tar.gz -C /lists

FROM scratch AS lists
COPY --from=lists-build /lists/ /

# The notices and licences, with the SOURCES.md of the lists joined in one file. Every list is checked here against
# lists.lock: a build given the lists as a context passes this stage too.
FROM tools AS licenses
COPY recognizer2/NOTICE /licenses/
COPY recognizer2/licenses /licenses
COPY --from=lists / /lists
COPY recognizer2/lists.lock /b/
RUN grep -E '^[0-9a-f]{64}  [a-z]{2}/' /b/lists.lock >/b/lists.sums \
    && cd /lists && sha256sum -c /b/lists.sums \
    && cat /lists/*/SOURCES.md >/licenses/lists-sources.md

# The texts of the measures, made again and checked: `make recognizer2-texts`. They hold invented secrets, so they are
# written outside the repository, and this stage is never built with an export of the cache.
FROM tools AS texts-build
COPY test/recognizer2/texts-requirements.txt test/recognizer2/texts.lock /b/
RUN pip install --require-hashes --no-deps --only-binary :all: -r /b/texts-requirements.txt
COPY experiments/pseudonymization/kinds/build.py experiments/pseudonymization/kinds/values.py /src/experiments/pseudonymization/kinds/
COPY experiments/pseudonymization/kinds/texts /src/experiments/pseudonymization/kinds/texts
COPY experiments/pseudonymization/languages/*.py /src/experiments/pseudonymization/languages/
RUN python -B /src/experiments/pseudonymization/kinds/build.py /out && cd /out && sha256sum -c /b/texts.lock

FROM scratch AS texts
COPY --from=texts-build /out/ /

# The unit tests: `docker buildx build --target test`.
FROM tools AS test
COPY --from=deps / /deps
COPY recognizer2/app /app
COPY recognizer2/modules /modules
COPY recognizer2/tests /tests
# Beside the code, as in the repository.
COPY recognizer2/requirements.txt recognizer2/model.lock /
RUN python -I -m unittest discover -s /tests

FROM gcr.io/distroless/python3-debian13:nonroot@sha256:ea9e345788506e3b546f48ac256f461ab4c98bd08360878ae27fb1ec500304f0
COPY --from=deps / /app/site-packages
COPY --from=model / /model
COPY recognizer2/app /app/recognizer
COPY recognizer2/modules /app/recognizer/modules
COPY --from=lists / /app/recognizer/modules/languages/
COPY --from=licenses /licenses /licenses
COPY recognizer2/requirements.txt recognizer2/model.lock recognizer2/lists.lock /app/recognizer/
ENV ORT_DISABLE_TELEMETRY=1 PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
LABEL org.pandokos.recognizer.model.name=pii-redactor-base-q8 \
      org.pandokos.recognizer.model.digest=sha256:4c3df25f7d9bfda56bf425baaf5fc71d2fb002f68a5ba4efa7eb0cf7e195b5e7 \
      org.pandokos.recognizer.model.source=huggingface.co/Horizon-Labs/pii-redactor-base \
      org.pandokos.recognizer.model.revision=7f191a76e1365a9a54df1b617339835ff7e382d2
USER 65532:65532
EXPOSE 8090 8091
ENTRYPOINT ["python3", "-I", "/app/recognizer/server.py"]
