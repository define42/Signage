FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY web/*.go web/*.html web/*.css web/briefing.js ./web/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /signage ./web

FROM curlimages/curl:8.18.0 AS release
ARG SIGNAGE_BUILD_PI=0
ARG SIGNAGE_RELEASE_URL
ARG SIGNAGE_PI4_RELEASE_URL
COPY web/fetch-release.sh /tmp/fetch-release.sh
RUN sh /tmp/fetch-release.sh /tmp/boot

# Build an ARM64 diskless Pi OS with native tools on an AMD64 builder.
# No target execution, loop devices, privileged mounts or signing keys.
FROM debian:trixie-slim AS pi-packages
WORKDIR /src
ARG SIGNAGE_BUILD_PI=0
ENV DEBIAN_FRONTEND=noninteractive
RUN set -eu; mkdir -p /out/boot; \
    case "$SIGNAGE_BUILD_PI" in \
        0) exit 0 ;; \
        1) ;; \
        *) echo 'SIGNAGE_BUILD_PI must be 0 or 1' >&2; exit 1 ;; \
    esac; \
    apt-get -o Acquire::Retries=3 update --error-on=any; \
    apt-get -y --no-install-recommends install ca-certificates curl sqv kmod gawk \
        binutils cpio systemd squashfs-tools dosfstools mtools libglib2.0-bin
COPY image/download.sh image/packages ./image/
RUN if [ "$SIGNAGE_BUILD_PI" = 1 ]; then ./image/download.sh /debs; fi

# Copy inputs together so a VFS builder never duplicates the unpacked OS.
FROM scratch AS pi-source
WORKDIR /src
COPY settings.sh pack.sh ./
COPY image/ ./image/
COPY kiosk/ ./kiosk/
COPY ramfs/kiosk ./ramfs/

FROM pi-packages AS pi-image
ARG SIGNAGE_BUILD_PI=0
COPY image/kernel.sh ./image/
RUN if [ "$SIGNAGE_BUILD_PI" = 1 ]; then ./image/kernel.sh /target /firmware; fi
COPY --from=pi-source /src/ ./
ARG SIGNAGE_ORIGIN
ARG SIGNAGE_HTTP_PORT
ARG SIGNAGE_PAGE_1
ARG SIGNAGE_PAGE_2
ARG SIGNAGE_OUTPUT_1
ARG SIGNAGE_OUTPUT_2
ARG SIGNAGE_TIMEZONE
ARG SIGNAGE_NTP_SERVER
RUN if [ "$SIGNAGE_BUILD_PI" = 1 ]; then ./image/build.sh; fi

FROM alpine:3.23
WORKDIR /srv
ENV XDG_DATA_HOME=/data
RUN mkdir examples /data && chown 65532:65532 /data && chmod 0700 /data
COPY --from=release /tmp/boot/ ./boot/
COPY --from=pi-image /out/ ./
COPY --from=builder /signage /usr/local/bin/signage
USER 65532:65532
EXPOSE 8080 8443
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -Y off -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/signage"]
