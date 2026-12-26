FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY web/*.go web/screen.html web/screen.css ./web/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /signage ./web

FROM curlimages/curl:8.18.0 AS release
ARG SIGNAGE_RELEASE_URL=""
COPY web/fetch-release.sh /tmp/fetch-release.sh
RUN sh /tmp/fetch-release.sh /tmp/boot

FROM alpine:3.23
WORKDIR /srv
RUN mkdir examples
COPY --from=release /tmp/boot/ ./boot/
COPY --from=builder /signage /usr/local/bin/signage
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -Y off -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/signage"]
