<div align="center">

<img src="docs/screenshots/logo-badge.png" alt="Blackbox flight recorder illustration" width="128" />

# Blackbox

**A self-hosted flight recorder for Linux and Docker.**

Continuously record host metrics, Docker container lifecycle events, health probes, and systemd journal logs on one local clock—so every reboot, memory spike, or outage leaves exact evidence.

[Live Demo](https://blackbox-recorder-zeta.vercel.app/demo/) · [Website](https://blackbox-recorder-zeta.vercel.app) · [Quick Start](#quick-start) · [Isolation](#architecture--isolation) · [AI & Local GGUF](#optional-ai-chat--local-gguf-import) · [CLI & MCP](#cli-notifications--mcp)

[![Publish](https://github.com/rishavnandi/blackbox/actions/workflows/publish.yml/badge.svg)](https://github.com/rishavnandi/blackbox/actions/workflows/publish.yml)
[![Container](https://img.shields.io/badge/ghcr.io-amd64%20%7C%20arm64-7553ff?logo=docker&logoColor=white)](https://github.com/rishavnandi/blackbox/pkgs/container/blackbox)
[![Go](https://img.shields.io/badge/Go-SQLite%20local-0b0a10?logo=go&logoColor=white)](#development)

</div>

<br />

<p align="center">
  <a href="https://blackbox-recorder-zeta.vercel.app/demo/">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
      <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/overview-light.png" />
      <img alt="Blackbox console showing host CPU, memory, disk, container metrics, telemetry chart with reboot marker, and boot sequence" src="docs/screenshots/overview-dark.png" width="100%" />
    </picture>
  </a>
</p>

<p align="center">
  <sub>The dashboard runs locally on your host in AMOLED dark mode or crisp light mode. The <a href="https://blackbox-recorder-zeta.vercel.app/demo/">public demo</a> replays simulated incidents.</sub>
</p>

---

## Quick Start

Requires an Ubuntu or Debian host with Docker Engine, Compose v2+, Git, and OpenSSL, run as a user with Docker access:

```sh
git clone https://github.com/rishavnandi/blackbox.git
cd blackbox
./install.sh
```

1. Open [http://127.0.0.1:7310](http://127.0.0.1:7310) and paste the generated `BLACKBOX_TOKEN` from `.env`.
2. For a remote server, forward loopback over SSH (`ssh -N -L 7310:127.0.0.1:7310 user@server`) or expose privately via Tailscale Serve.
3. Keep `BLACKBOX_TOKEN` private. Rotate it by editing `.env` and running `docker compose up -d`.

The installer pulls multi-arch `ghcr.io/rishavnandi/blackbox:latest` (`amd64` / `arm64`), falling back to a local build if the registry is unreachable. To build from source explicitly, run `BUILD_LOCAL=1 ./install.sh` and set `BLACKBOX_IMAGE=blackbox:local` in `.env` for later Compose commands. Recordings live in a named Docker volume that survives `docker compose down`—avoid `-v` unless you want to delete recorded history.

---

## Inside the Console

<table>
  <tr>
    <td width="50%">
      <img src="docs/screenshots/timeline-dark.png" alt="Blackbox chronological timeline with color-coded incident, container change, and systemd journal entries" width="100%" />
      <p align="center"><sub><strong>Timeline &amp; Evidence</strong> — Correlated container restarts, systemd journals, and incidents with raw JSON inspection.</sub></p>
    </td>
    <td width="50%">
      <img src="docs/screenshots/assistant-dark.png" alt="Ask Blackbox assistant drawer answering a host reboot walkthrough question" width="100%" />
      <p align="center"><sub><strong>Ask Blackbox (⌘K)</strong> — Optional local Ollama GGUF or opt-in OpenCode v2 assistant grounded in recorded host evidence.</sub></p>
    </td>
  </tr>
</table>

---

## What Gets Recorded

| Signal | Details |
| --- | --- |
| **Host telemetry** | Linux CPU, memory, disk, load average, and network samples stored in local SQLite (`BLACKBOX_SAMPLE_INTERVAL=10s`). |
| **Docker lifecycle** | Container inventory, image changes, restarts, exit codes, and per-service CPU/memory usage. |
| **Systemd journal & boots** | Persistent journal entries and boot IDs when host journals are mounted. The recorder cannot observe outages while the host or Docker is offline, and a running container alone does not prove reachability. |
| **Independent probes** | Optional HTTP, TCP, DNS, and TLS checks via `BLACKBOX_PROBES` in `.env`, e.g. `BLACKBOX_PROBES=web=http://127.0.0.1:8000/health,db=tcp://127.0.0.1:5432,dns=dns://example.org,tls=tls://example.org:443`. |
| **Config drift watch** | Optional read-only mount under `services.recorder.volumes` in `compose.override.yaml` (e.g. `/opt/myapp/config:/watch:ro` without credentials). Hashes files up to 1 MiB once per minute, tracks directory size, skips symlinks, and caps scans at 10,000 entries. |
| **Automatic retention** | Set `BLACKBOX_RETENTION_DAYS=30` (valid range `1–3650`; out-of-range values fall back to `30`). Prunes old metrics, journals, changes, dedupe keys, crash evidence, and resolved incidents at startup and hourly by event time. Open incidents remain until resolved. |

---

## Architecture & Isolation

```text
Browser / CLI / MCP  ──(Bearer token)──▶  recorder (127.0.0.1:7310, SQLite, host probes, ro mounts)
                                              │
                     ┌────────────────────────┼────────────────────────┐
                     ▼                                                 ▼
          gate (network_mode: none)                       ai worker (optional, 127.0.0.1:17311)
          Owns ro Docker socket;                          No host mounts, no Docker socket;
          vetted read-only GETs only                      local Ollama / OpenAI-compat / opt-in OpenCode v2
```

- **Loopback only**: The recorder binds to `127.0.0.1:7310` behind constant-time bearer authentication and reads host metadata through read-only mounts.
- **Socket-isolated gate**: A `network_mode: none` gate container owns the read-only Docker socket and permits only vetted read-only `GET` queries. Because the Docker socket remains powerful even when mounted read-only, treat the gate image as trusted infrastructure and keep journal and container output private.

---

## Optional AI Chat & Local GGUF Import

Enable the unprivileged chat worker on trusted hosts by adding `COMPOSE_PROFILES=chat` to `.env` and running `docker compose up -d`. It has no host mounts or Docker access and listens internally on `127.0.0.1:17311`.

- **Local OpenAI-compatible endpoint**: Set `BLACKBOX_LOCAL_URL` (ending in `/v1`), `BLACKBOX_LOCAL_MODEL`, and optional `MODEL_KEY`. Local models appear first and remain the default.
- **OpenCode v2 free models (opt-in)**: Dynamically discovers hosted free models and checks for verified OpenCode v2 updates. Blackbox requires explicit opt-in before sending your question and selected host context to a hosted provider. Quotas and availability vary; never include credentials in prompts.
- **Private Ollama + Hugging Face GGUF streaming**: Set both `COMPOSE_PROFILES=chat` and `COMPOSE_FILE=compose.yaml:compose.local.yaml` in `.env`, then run:

```sh
docker compose up -d
docker compose exec ollama ollama pull qwen2.5:1.5b
```

The optional Ollama container is capped at 2 CPU cores and 4 GiB RAM and is reachable only on the internal Docker network. From **Ask Blackbox → Models → Hugging Face**, search public repositories or paste/drop a public Hugging Face `.gguf` link. The worker pins the file to the Hub commit, checks the GGUF header, verifies SHA-256 while streaming straight into Ollama (`models` volume) without staging on disk, and enforces one complete file at a time up to 8 GiB by default (override via `BLACKBOX_GGUF_MAX_BYTES`). Split GGUF sets and gated repositories require a separate import flow. Always verify model answers against recorded evidence.

---

## CLI, Notifications & MCP

Export `BLACKBOX_TOKEN` (and optionally `BLACKBOX_URL`) in a trusted shell using Python 3.10+:

```sh
python3 blackboxctl.py summary
python3 blackboxctl.py incidents --limit 10
python3 blackboxctl.py mcp
```

- **Read-only MCP server**: `python3 blackboxctl.py mcp` runs a read-only stdio MCP server. Pass credentials through your MCP client environment and connect only trusted clients, as journal queries can return host log lines.
- **Incident notifications**: Run `python3 blackboxctl.py notify` separately. Supports `WEBHOOK_URL`, `NTFY_URL`, `TELEGRAM_TOKEN` + `TELEGRAM_CHAT`, or SMTP over TLS (`SMTP_HOST`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM`, `SMTP_TO`). Polls every 30 seconds and persists delivery state in `.blackbox-notify.json`.

---

## Remote Fleet Ingestion & Development

<details>
<summary><strong>Remote fleet reporting</strong></summary>

For a trusted multi-host fleet, set `BLACKBOX_RECEIVE_KEY` on a central recorder to a dedicated random 32-byte hex value. On each agent set:

- `BLACKBOX_REPORT_KEY` to the same 32-byte hex value
- `BLACKBOX_HOST` to a unique host name
- `BLACKBOX_RECEIVER` to the HTTPS origin of the central recorder

Recreate services after editing `.env`. The reporting key grants write-only observation ingestion without dashboard read access. Agents push host summary and metrics every 30 seconds (without offline buffering) and mark down after 2 minutes of missed reports; detailed events remain on each local recorder.

</details>

<details>
<summary><strong>Development &amp; static site build</strong></summary>

```sh
go test ./...
python3 -m unittest -v worker_test.py
docker build -t blackbox:local .
```

The live dashboard is served directly from `web/`. To build the static marketing site and simulated public demo into `public/` (used by Vercel):

```sh
sh build_site.sh
```

Never copy `.env` or SQLite database files into `site/` or `public/`.

</details>
