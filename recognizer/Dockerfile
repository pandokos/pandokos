# The recognizer of personal data (docs/operations/recognizer.md). The context is the repository root:
#   docker buildx build -f recognizer/Dockerfile .
#
# The model is built here from the files that model.lock names, and the wheels are installed from their hashes.
# Where a build cannot download, give it what `make recognizer-model recognizer-deps` left on the host:
#   --build-context model=local/recognizer/model --build-context deps=local/recognizer/deps
# Such a context replaces the whole stage of its name, and its files are at the root of it.

FROM --platform=$BUILDPLATFORM python:3.13-slim-trixie@sha256:8ecf205d1da0963036b80808e1d91b2a92c6eb305ecf9e663b5b4934e33d0f1f AS tools

FROM tools AS source
ADD --checksum=sha256:6b9d5bdd4a194d40fb40c53fdc302e225514cd7940d97f657c4082454ee7e91b https://huggingface.co/rizzoaiacademy/rizzo-pii-0.3B/resolve/c21b36ac2784f837737a408be9f5273ea48847e4/config.json /src/config.json
ADD --checksum=sha256:9d0fcfa86ec0751ecb737bb51d882be723c9998d4872137570bb4b5c5a02effe https://huggingface.co/rizzoaiacademy/rizzo-pii-0.3B/resolve/c21b36ac2784f837737a408be9f5273ea48847e4/onnx/model.onnx /src/onnx/model.onnx
ADD --checksum=sha256:dc7dbe401863292ebf1e7e396fd438424891b83fc6f2b877247b2550a7418b24 https://huggingface.co/rizzoaiacademy/rizzo-pii-0.3B/resolve/c21b36ac2784f837737a408be9f5273ea48847e4/onnx/model.onnx_data /src/onnx/model.onnx_data
ADD --checksum=sha256:a0ab5772a8c5450f45a66c95985d6df2205bf09449ba7ff7bb46de034eaa118a https://huggingface.co/rizzoaiacademy/rizzo-pii-0.3B/resolve/c21b36ac2784f837737a408be9f5273ea48847e4/tokenizer.json /src/tokenizer.json

FROM tools AS model-build
COPY recognizer/build/requirements.txt recognizer/build/shrink.py recognizer/vocabulary.txt recognizer/model.lock /b/
RUN pip install --require-hashes --no-deps --only-binary :all: -r /b/requirements.txt
COPY --from=source /src /src
RUN python -I /b/shrink.py /src /b/vocabulary.txt /model \
    && awk '$1 == "output" {print $2 "  " $3}' /b/model.lock >/b/output.sums \
    && cd /model && sha256sum -c /b/output.sums

FROM scratch AS model
COPY --from=model-build /model/ /

FROM tools AS deps-build
ARG TARGETARCH
COPY recognizer/requirements.txt /r/
RUN case "$TARGETARCH" in amd64) machine=x86_64 ;; arm64) machine=aarch64 ;; *) exit 1 ;; esac \
    && pip install --require-hashes --no-deps --only-binary :all: --python-version 3.13 \
        --platform "manylinux_2_28_$machine" --platform "manylinux_2_27_$machine" --platform "manylinux_2_17_$machine" \
        --target /deps -r /r/requirements.txt

FROM scratch AS deps
COPY --from=deps-build /deps/ /

# The unit tests of the server: `docker buildx build --target test`.
FROM tools AS test
COPY --from=deps / /deps
COPY recognizer/app /app
COPY recognizer/tests /tests
RUN python -I -m unittest discover -s /tests

FROM gcr.io/distroless/python3-debian13:nonroot@sha256:ea9e345788506e3b546f48ac256f461ab4c98bd08360878ae27fb1ec500304f0
COPY --from=deps / /app/site-packages
COPY --from=model / /model
COPY recognizer/app /app/recognizer
COPY recognizer/model.lock /app/recognizer/model.lock
COPY recognizer/NOTICE recognizer/licenses /licenses/
# The vocabulary of the model was cut with the lists of names and their sources.
COPY internal/modules/pseudonymization/names/NOTICE.md /licenses/vocabulary-sources.md
ENV ORT_DISABLE_TELEMETRY=1 PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
LABEL org.pandokos.recognizer.model.name=rizzo-pii-0.3b-it-q8 \
      org.pandokos.recognizer.model.digest=sha256:062538f79c487a0dc2a4ece98c9d16b00db19cdc005b7fe1453f9ed980ca8761 \
      org.pandokos.recognizer.model.source=huggingface.co/rizzoaiacademy/rizzo-pii-0.3B \
      org.pandokos.recognizer.model.revision=c21b36ac2784f837737a408be9f5273ea48847e4
USER 65532:65532
EXPOSE 8090 8091
ENTRYPOINT ["python3", "-I", "/app/recognizer/server.py"]
