FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X github.com/pandokos/pandokos/internal/buildinfo.Version=$VERSION -X github.com/pandokos/pandokos/internal/buildinfo.Commit=$COMMIT" \
    -o /out/pandokos ./cmd/pandokos

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/pandokos /pandokos
# The notices of the lists of names embedded in the binary.
COPY internal/modules/pseudonymization/names/NOTICE.md /licenses/NOTICE.md
# The licence of the list of common passwords embedded in the binary.
COPY internal/kernel/password/common.LICENSE /licenses/common-passwords.LICENSE
USER 65532:65532
EXPOSE 8080 8081 8082
ENTRYPOINT ["/pandokos"]
CMD ["serve"]
