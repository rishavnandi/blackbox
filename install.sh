#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
docker compose version >/dev/null
if [ ! -f .env ]; then
  (set -C
   printf 'BLACKBOX_TOKEN=%s\nBLACKBOX_HOST=%s\nJOURNAL_GID=%s\n' \
    "$(openssl rand -hex 32)" "$(hostname)" "$(getent group systemd-journal | cut -d: -f3)" > .env)
fi
docker compose config -q
if [ "${BUILD_LOCAL:-}" = 1 ] || ! docker compose pull; then
  echo 'Building the image from this checkout'
  docker build -t blackbox:local .
  export BLACKBOX_IMAGE=blackbox:local
fi
docker compose up -d
echo 'Dashboard   http://127.0.0.1:7310'
echo 'Login       use BLACKBOX_TOKEN from .env'
echo 'Remote      ssh -L 7310:127.0.0.1:7310 user@server'
