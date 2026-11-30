FROM --platform=$BUILDPLATFORM golang:1.26.10-alpine@sha256:87c65a688975c0b1d4585d204874c45ca78354670e3a5f11368c5a492303d696 AS build

# Go can fetch a freshly tagged module from Git before the public proxy sees it.
RUN apk add --no-cache git

WORKDIR /src
COPY go.work ./
COPY pb/ ./pb/
COPY sdk/go.mod sdk/go.sum ./sdk/
COPY server/ ./server/
WORKDIR /src/server

ARG TARGETOS
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOTOOLCHAIN=local GOWORK=/src/go.work
RUN mkdir -p /rootfs/data /rootfs/admin /rootfs/usr/local/bin \
    && chmod 0700 /rootfs/data /rootfs/admin \
    && chown 65532:65532 /rootfs/data /rootfs/admin \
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

ENV FLASHLIGHT_DATA_DIR=/data/db \
    FLASHLIGHT_LISTEN_ADDR=127.0.0.1:8080 \
    FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT=5s \
    FLASHLIGHT_HTTP_READ_TIMEOUT=15s \
    FLASHLIGHT_HTTP_WRITE_TIMEOUT=30s \
    FLASHLIGHT_HTTP_IDLE_TIMEOUT=60s \
    FLASHLIGHT_HTTP_REQUEST_TIMEOUT=20s \
    FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT=10s \
    FLASHLIGHT_HTTP_MAX_IN_FLIGHT=32 \
    FLASHLIGHT_HTTP_MAX_HEADER_BYTES=1048576 \
    FLASHLIGHT_TARP_BTREE_MEMORY_BUDGET_BYTES=134217728 \
    FLASHLIGHT_TARP_VALUE_CACHE_BUDGET_BYTES=134217728 \
    FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES=268435456 \
    FLASHLIGHT_TARP_READ_FILE_HANDLES=256

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/flashlight"]
