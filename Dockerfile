FROM --platform=$BUILDPLATFORM golang:1.26.10-alpine@sha256:87c65a688975c0b1d4585d204874c45ca78354670e3a5f11368c5a492303d696 AS build

WORKDIR /src
COPY server/ ./

ARG TARGETOS
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOTOOLCHAIN=local GOWORK=off
RUN mkdir -p /rootfs/data /rootfs/usr/local/bin \
    && chmod 0700 /rootfs/data \
    && chown 65532:65532 /rootfs/data \
    && go build -trimpath -buildvcs=false -o /rootfs/usr/local/bin/flashlight ./cmd/flashlight

# Include notices for Go and the modules linked into the server.
COPY LICENSE /rootfs/usr/share/licenses/flashlight/LICENSE
RUN set -eu; \
    licenses=/rootfs/usr/share/licenses; \
    mkdir -p "$licenses/go"; \
    cp "$(go env GOROOT)"/LICENSE "$(go env GOROOT)"/PATENTS "$licenses/go/"; \
    go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' \
        ./cmd/flashlight > /tmp/modules; \
    sort -u /tmp/modules | while read -r module directory; do \
        [ -n "$module" ] || continue; \
        mkdir -p "$licenses/$module"; \
        for notice in "$directory"/LICENSE* "$directory"/NOTICE* "$directory"/PATENTS*; do \
            if [ -f "$notice" ]; then cp "$notice" "$licenses/$module/"; fi; \
        done; \
    done

FROM scratch
COPY --from=build /rootfs/ /

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/flashlight"]
CMD ["-data", "/data/db"]
