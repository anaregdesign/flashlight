FROM --platform=$BUILDPLATFORM golang:1.26.10-alpine@sha256:87c65a688975c0b1d4585d204874c45ca78354670e3a5f11368c5a492303d696 AS build

WORKDIR /src
COPY server/ ./

ARG TARGETOS
ARG TARGETARCH
RUN mkdir -p /rootfs/data /rootfs/usr/local/bin \
    && chmod 0700 /rootfs/data \
    && chown 65532:65532 /rootfs/data \
    && CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" GOTOOLCHAIN=local GOWORK=off \
       go build -trimpath -buildvcs=false -o /rootfs/usr/local/bin/flashlight ./cmd/flashlight

FROM scratch
COPY --from=build /rootfs/ /

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/flashlight"]
CMD ["-data", "/data/db"]
