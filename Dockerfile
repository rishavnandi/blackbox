FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.* ./
RUN go mod download
ARG TARGETARCH
RUN set -eu; case "$TARGETARCH" in \
  arm64) arch=arm64; sum=7900818a6a98881edbbadab4b7525940eff3b9750040c200481f9f56cacee405 ;; \
  amd64) arch=x64; sum=13a8fb2978302071b86f9d7e00da9c8895f9cd846978379c3bdc6a5333536c9b ;; esac; \
  curl -fsSL --retry 3 "https://github.com/anomalyco/opencode/releases/download/v1.19.3/opencode-linux-${arch}.tar.gz" -o oc.tgz; \
  echo "$sum  oc.tgz" | sha256sum -c -; tar -xzf oc.tgz opencode
COPY *.go ./
COPY cmd ./cmd
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /binout/ ./...
FROM python:3.13-slim-bookworm
LABEL org.opencontainers.image.source="https://github.com/rishavnandi/blackbox"
WORKDIR /app
RUN apt-get update && apt-get install -y --no-install-recommends systemd ca-certificates && rm -rf /var/lib/apt/lists/* && mkdir -p /data && chown 65532:65532 /data
COPY --from=build /src/opencode /usr/local/bin/
COPY --from=build /binout/ /usr/local/bin/
COPY worker.py .
COPY web ./web
USER 65532:65532
CMD ["blackbox"]
