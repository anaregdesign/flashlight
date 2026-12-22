FROM --platform=$BUILDPLATFORM golang:1.26.11-alpine@sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab AS build

# Go can fetch a freshly tagged module from Git before the public proxy sees it.
RUN apk add --no-cache git

WORKDIR /src
COPY go.work ./
COPY pb/ ./pb/
COPY sdks/go/ ./sdks/go/
COPY server/ ./server/
WORKDIR /src/server

ARG TARGETOS
ARG TARGETARCH
# Source builds can use the development workspace before SDK publication.
# The release job always compiles against the public, checksummed modules.
ARG GOWORK=/src/go.work
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOTOOLCHAIN=local GOWORK=$GOWORK
RUN mkdir -p /rootfs/usr/local/bin \
    && go build -trimpath -buildvcs=false -o /rootfs/usr/local/bin/ ./cmd/...

# Include notices for Go and the modules linked into the shipped binaries.
COPY LICENSE /rootfs/usr/share/licenses/flashlight/LICENSE
RUN set -eu; \
    licenses=/rootfs/usr/share/licenses; \
    mkdir -p "$licenses/go"; \
    cp "$(go env GOROOT)"/LICENSE "$(go env GOROOT)"/PATENTS "$licenses/go/"; \
    go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' \
        ./cmd/... > /tmp/modules; \
    sort -u /tmp/modules | while read -r module directory; do \
        [ -n "$module" ] || continue; \
        mkdir -p "$licenses/$module"; \
        for notice in "$directory"/LICENSE* "$directory"/NOTICE* "$directory"/PATENTS*; do \
            if [ -f "$notice" ]; then cp "$notice" "$licenses/$module/"; fi; \
        done; \
    done

FROM scratch
COPY --from=build /rootfs/ /
LABEL io.github.anaregdesign.flashlight.backend="hitch-sdk"

ENV FLASHLIGHT_LISTEN_ADDR=127.0.0.1:8080 \
    FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT=5s \
    FLASHLIGHT_HTTP_READ_TIMEOUT=15s \
    FLASHLIGHT_HTTP_WRITE_TIMEOUT=30s \
    FLASHLIGHT_HTTP_IDLE_TIMEOUT=1m0s \
    FLASHLIGHT_HTTP_REQUEST_TIMEOUT=20s \
    FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT=10s \
    FLASHLIGHT_HTTP_MAX_IN_FLIGHT=32 \
    FLASHLIGHT_HTTP_MAX_HEADER_BYTES=1048576 \
    FLASHLIGHT_HITCH_OPERATION_TIMEOUT=10s

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/flashlight"]
