# Blackbox

A flight recorder for Linux and Docker. Explore the host timeline, inspect a container restart and compare changes with incident evidence. The dashboard runs on your server. Its public demo uses simulated data.

## Install

Use an Ubuntu host with Docker Engine, Compose v2 or later, Git and OpenSSL. Run these commands as a user who can access Docker.

```sh
git clone https://github.com/rishavnandi/blackbox.git
cd blackbox
./install.sh
```

Open [the dashboard](http://127.0.0.1:7310) and paste the generated `BLACKBOX_TOKEN` from `.env`. For a remote host, first run `ssh -N -L 7310:127.0.0.1:7310 user@server` on your computer. Keep the token private. Rotate it by changing the value and running `docker compose up -d`.

The installer pulls `ghcr.io/rishavnandi/blackbox:latest`, falling back to a local build if the registry is unavailable. For a source build, run `BUILD_LOCAL=1 ./install.sh`. Use `BLACKBOX_IMAGE=blackbox:local` in .env for subsequent local Compose commands. The named data volume persists across `docker compose down`. Avoid the -v flag unless you want to delete the recordings.

## What gets recorded

- Linux CPU, memory, disk, load and network samples, plus Docker inventory and lifecycle events.
- Journal and boot evidence when persistent systemd journals are available. The recorder cannot observe outages while the host or Docker is offline. A running container alone does not prove the app is reachable.
- Optional independent probes. Set `BLACKBOX_PROBES=web=http://127.0.0.1:8000/health,db=tcp://127.0.0.1:5432,dns=dns://example.org,tls=tls://example.org:443` in .env and recreate the recorder.
- Optional change tracking. Add a read-only mount in compose.override.yaml under services.recorder.volumes such as `/opt/myapp/config:/watch:ro`. Use a dedicated configuration directory without credentials. Blackbox compares hashes of configuration files up to 1 MiB once per minute and tracks total directory size. It skips symlinks and limits the scan to 10,000 entries.
- Set `BLACKBOX_SAMPLE_INTERVAL=10s` and `BLACKBOX_RETENTION_DAYS=30` to adjust sampling and history. Blackbox prunes old metrics, journal entries, changes, event dedupe keys, container crash evidence and resolved incidents at startup and hourly. The age limit uses each record's event time; old records found again in source logs are ignored. Open incidents remain until they are resolved, then age out after the configured retention period. Values outside 1–3650 days use the 30-day default.

## Isolation and chat

The recorder binds to loopback, uses host networking for probes and reads selected host metadata through read-only mounts. A network-isolated gate owns the Docker socket and allows only specific GET requests. The socket remains powerful even with a read-only mount. Treat the gate and its image as trusted infrastructure. Review your mounts and keep access private. Journal messages and container names can contain sensitive information.

Chat is optional. Set `COMPOSE_PROFILES=chat` in .env and run `docker compose up -d`. The unprivileged AI worker has no host mounts or Docker connection. It exposes an internal bridge on host loopback port 17311. Enable only on trusted machines. OpenCode discovers hosted free models dynamically. Choose a hosted model and opt in before Blackbox sends the question and selected context to its provider. Quotas and availability vary. Do not include credentials. Alternatively configure an OpenAI-compatible endpoint reachable from the worker with `BLACKBOX_LOCAL_URL` ending in /v1, `BLACKBOX_LOCAL_MODEL` and optional `MODEL_KEY`. Local models appear first and remain the default.

## Terminal, notifications and MCP

Export BLACKBOX_TOKEN and optionally BLACKBOX_URL in a trusted shell. Use Python 3.10+.

```sh
python3 blackboxctl.py summary
python3 blackboxctl.py incidents --limit 10
python3 blackboxctl.py mcp
```

The last command runs a read-only stdio MCP server. Supply the environment through your client. Only connect trusted clients, since requesting journal records can expose log content.

Run `python3 blackboxctl.py notify` separately for incident notifications. Set WEBHOOK_URL, NTFY_URL, TELEGRAM_TOKEN and TELEGRAM_CHAT, or SMTP_HOST, SMTP_USER, SMTP_PASSWORD, SMTP_FROM and SMTP_TO for SMTP over TLS. Only configure recipients authorized to see the host name, incident title and status. The notifier polls every 30 seconds and stores delivery state in .blackbox-notify.json.

## Development

Run `go test ./...` and `docker build -t blackbox:local .`. The dashboard is served from web/. For the public site, copy web/ into site/demo/ and serve site/ from the root of a static server. Never copy .env or a database to site/.

### Private local chat

For local inference and GGUF import, set both `COMPOSE_PROFILES=chat` and `COMPOSE_FILE=compose.yaml:compose.local.yaml` in .env. Run `docker compose up -d` followed by `docker compose exec ollama ollama pull qwen2.5:1.5b`. The optional Ollama container is limited to two CPU cores and 4 GiB of memory. It adds a large image and a model download. Questions sent to Ollama stay on your Docker network. Selecting an OpenCode model and consenting to share context sends that request to the hosted provider. Verify model responses against the recorded evidence.

With the local compose file enabled, open **Ask Blackbox → Models → Hugging Face** to search public Hugging Face GGUF repositories. You can also drop or paste a public model repository or GGUF file link. Review the license and file before choosing **Download to host**. Direct links are size-checked by the worker when submitted. Blackbox accepts public HTTPS Hugging Face resolve URLs, pins the file to the model commit returned by the Hub API, checks the GGUF header and verifies the SHA-256 as it streams the file into Ollama without staging it in the worker container. Imports are limited to one complete GGUF file at a time and 8 GiB by default. Split GGUF sets and gated repositories need a separate import flow. Change the upper bound with `BLACKBOX_GGUF_MAX_BYTES` if your host has enough storage. Imported models are stored in the `models` volume and appear in the local model list when creation completes. The Ollama API is reachable only from the Docker network.

### Publishing the demo

Run `sh build_site.sh` and serve public/ from the root. Vercel uses this same build. The static site has no live recorder credentials or database connection.

### Remote hosts

For a trusted fleet, set BLACKBOX_RECEIVE_KEY on a central recorder to a dedicated random 32-byte hex value. On each agent set BLACKBOX_REPORT_KEY to that value, BLACKBOX_HOST to a unique name and BLACKBOX_RECEIVER to the HTTPS origin of the central recorder. Recreate the services after editing .env. The reporting key allows writing remote observations, without access to the dashboard. Each agent sends its latest host summary and metrics every 30 seconds. Hosts show as down after two minutes of missing reports. The original recorder retains detailed events. This version does not buffer unsent remote reports.
