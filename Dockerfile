FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.* ./
RUN go mod download
ARG TARGETARCH
ARG OPENCODE_VERSION=v2.6.7
ARG OPENCODE_SHA256_ARM64=0dfa90d9c80b232d017b6d14432306e47ed491eb9e99efdf2a8c2b4e261ee184
ARG OPENCODE_SHA256_AMD64=528ca8f31e1260ac12e3a1898227637fec5254fd0286f0b56dbe740b8ba87217
RUN set -eu; case "$TARGETARCH" in \
  arm64) arch=arm64; sum="$OPENCODE_SHA256_ARM64" ;; \
  amd64) arch=x64; sum="$OPENCODE_SHA256_AMD64" ;; esac; \
  curl -fsSL --retry 3 "https://github.com/anomalyco/opencode/releases/download/${OPENCODE_VERSION}/opencode-linux-${arch}.tar.gz" -o oc.tgz; \
  echo "$sum  oc.tgz" | sha256sum -c -; tar -xzf oc.tgz opencode
COPY *.go ./
COPY cmd ./cmd
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /binout/ ./...
FROM python:3.13-slim-bookworm
LABEL org.opencontainers.image.source="https://github.com/rishavnandi/blackbox"
WORKDIR /app
RUN apt-get update && apt-get install -y --no-install-recommends systemd ca-certificates && rm -rf /var/lib/apt/lists/* && mkdir -p /data /opt/opencode && chown 65532:65532 /data /opt/opencode
COPY --from=build /src/opencode /usr/local/bin/
COPY --from=build /binout/ /usr/local/bin/
COPY worker.py .
COPY web ./web
USER 65532:65532
CMD ["blackbox"]
