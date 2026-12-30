<div align="center">

<img src="web/public/logo.svg" alt="PrivateChat Logo" width="84" height="84" />

# PrivateChat

**Lightweight Self-Hosted Private Chat for Small Circles & Dev Teams — Single-Binary Go Server + Tauri 2 Windows Desktop + Native Flutter Android + Built-in Group LLM Bots + Open Bot Platform**

[简体中文](README.md) · [English](README_EN.md)

[![Release](https://img.shields.io/github/v/release/GuiDI-666/PrivateChat?style=flat-square&color=0D9488)](https://github.com/GuiDI-666/PrivateChat/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/GuiDI-666/PrivateChat/ci.yml?style=flat-square&label=4-Platform%20CI)](https://github.com/GuiDI-666/PrivateChat/actions)
[![Go](https://img.shields.io/badge/Server-Go%20%28Zero%20CGO%29-00ADD8?style=flat-square&logo=go&logoColor=white)](go.mod)
[![Tauri](https://img.shields.io/badge/Desktop-Tauri%202%20%2B%20React%2019-24C8DB?style=flat-square&logo=tauri&logoColor=white)](src-tauri/Cargo.toml)
[![Flutter](https://img.shields.io/badge/Mobile-Flutter%20Android-02569B?style=flat-square&logo=flutter&logoColor=white)](mobile/pubspec.yaml)
[![License](https://img.shields.io/github/license/GuiDI-666/PrivateChat?style=flat-square&color=2563EB)](LICENSE)

</div>

---

**PrivateChat** is a **true single-binary self-hosted messaging platform** built for small communities, friend groups, and indie teams (5–50 people).

No PostgreSQL, no Redis, no MinIO, no external LiveKit cluster required — **one zero-CGO Go binary** bundles **SQLite WAL messaging, a pure-Go Pion WebRTC v4 audio SFU, native multi-provider Group LLM Chat Bots, a Lark/Slack-style Interactive Bot Card Platform, an isolated key-only Web Bot Developer Console (`/bot-console`), and a self-hosted auto-update release center**, paired with a **Tauri 2 Windows Desktop App** and a **native Flutter Android App**.

> **Privacy-by-Design**: Server-side messages expire and are physically deleted after **24 hours** (group files after **7 days**). Your chat history stays persistently on **your own devices** (IndexedDB / SQLite) with offline full-text search and **AES-GCM passphrase-encrypted backup/restore**.

---

## Screenshots

### Light Workspace — Interactive Bot Cards & Group LLM Bot Management

![PrivateChat Light Workspace and Group LLM Settings](docs/screenshots/chat-workspace-light.png)

### Group Owner LLM Setup — 8 Quick Presets, Encrypted API Keys & Live Connectivity Test

![Add Group LLM Chat Bot Modal](docs/screenshots/group-llm-settings.png)

### Dark Mode Workspace — Interactive Cards & Group Bots

![PrivateChat Dark Mode Workspace](docs/screenshots/chat-workspace-dark.png)

### Standalone Key-Only Bot Developer Console (`/bot-console`) — Visual Interactive Card Builder

![Standalone Bot Developer Console Visual Card Builder](docs/screenshots/bot-console-cards.png)

---

## Key Highlights

- **Single-Binary Zero-CGO Go Server**: Embedded pure-Go SQLite (`modernc.org/sqlite`), embedded Web client & `/bot-console` MPA assets, and low-memory footprint.
- **Ephemeral Server, Persistent Client**: Automatic 24h cloud message cleanup and 7d group file cleanup; local device persistence with encrypted export/import.
- **Group LLM Chat Bots (Owner-Managed in Group Settings)**:
  - Zero-SDK native adapters for **OpenAI-compatible APIs** (DeepSeek, Qwen, GLM, Kimi, OpenAI, One-API, OpenRouter, Ollama, vLLM), **Anthropic Claude** (`/v1/messages`), and **Google Gemini** (`generateContent` via `x-goog-api-key` header).
  - API keys encrypted at rest with **AES-256-GCM** using a dedicated server master key (`data/.llm-master-key`, `0600`) and never returned in plaintext.
  - Trigger via `@BotName`, **quote-replying directly to a bot message**, custom slash prefixes (`/ai`, `/ds`), or all-message mode. Multi-turn group context strictly sends display nicknames/cards and **never leaks user login accounts**.
  - Bounded concurrency semaphore, per-minute rate limit, atomic daily quota with automatic refund on upstream errors, and isolated SSRF allowlist (`llm_allow_hosts`, strictly separated from `webhook_allow_hosts`).
  - **Bot Open API v1 (`POST /api/bot/v1/llm/chat`)**: External bots granted the owner-only `use_llm` scope can reuse the group's configured LLM safely.
- **Open Bot Platform & Standalone `/bot-console`**:
  - **Pure Key-Only Auth** with 3 isolated scopes: Server Management Key (`pcck_srv_...`), Group Admin Key (`pcck_adm_...`), and Single-Bot Token (`pcbot_...`).
  - **Interactive Bot Card Protocol v1**: Themes, badges, progress bars, Markdown, 6 input primitives (`text`, `textarea`, `number`, `select`, `member_select`, `checkbox`), admin-gated buttons, and live in-place updates (`card.updated`).
  - **Built-in Developer Suite**: Visual Card Builder with 1:1 live preview, interactive API Explorer (auto-generating cURL / Python / Node.js snippets), Webhook delivery logs & 1-click replay, Bot KV store inspector, and unified Group Points Ledger.
  - **Dual Transport**: Bidirectional `/ws/bot` WebSocket gateway (zero port-forwarding required) + HMAC-SHA256 V2 signed Webhooks. Zero-dependency Python & Node.js starter bots included in [`examples/bot/`](examples/bot/).
- **Built-in Pure-Go Voice Channels (Pion WebRTC v4 SFU)**: Voice lobby, open-mic or Push-to-Talk (`Space`), microphone picker, speaking indicators, and single-port UDP + TCP fallback.
- **Native Multi-Platform Clients with Custom Server Switching**: Both the **Tauri 2 Windows Desktop** and **Flutter Android** clients let users point to any self-hosted PrivateChat server directly from the login screen (or launch the bundled local server in one click on Windows).
- **4-Tier Unidirectional DAG Architecture Guards**: Automated structural tests enforce strict layer boundaries across Go, Rust/Tauri, React/TypeScript, and Flutter in CI.

---

## 30-Second Quick Start

### Option 1: Docker Compose (Recommended)

```bash
git clone https://github.com/GuiDI-666/PrivateChat.git
cd PrivateChat
docker compose up -d
```

- **Web Chat**: `http://localhost:8090` (the first registered user automatically becomes the **Server Owner**).
- **Bot Developer Console**: `http://localhost:8090/bot-console` (server key auto-generated at `data/.bot-console-key`).
- **Public Voice SFU**: Set `PC_PUBLIC_IP=<YOUR_PUBLIC_IPV4>` in `docker-compose.yml` and expose `8091/udp` + `8091/tcp`.

### Option 2: Single Binary

```bash
cp config.example.yaml config.yaml
./privatechat-server -config config.yaml
```

> By default `enable_web_client: false` restricts access to desktop/mobile clients while keeping `/bot-console` enabled. Set `PC_ENABLE_WEB_CLIENT=true` (or edit `config.yaml`) to enable browser chat.

---

## Building & Testing From Source

```bash
# 1. Web client & /bot-console (TypeScript check, 19 tests + 6-layer DAG guard, MPA build)
cd web && npm ci && npx tsc --noEmit && npm test && npm run build

# 2. Go server (vet, 9 test packages + 3-layer DAG guard + multi-protocol LLM tests, build)
cd .. && go vet ./... && go test -mod=readonly -count=1 ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o privatechat-server ./cmd/server

# 3. Windows Tauri desktop shell (requires privatechat-server.exe in repo root)
cd src-tauri && cargo clippy --all-targets -- -D warnings && cargo test

# 4. Flutter native Android app (analyze + 27 tests + 8-layer DAG guard)
cd ../mobile && flutter pub get && flutter analyze && flutter test
```

---

## Documentation & Community

- [Full-Stack Layered Architecture & DAG Guards (ZH)](docs/ARCHITECTURE.md)
- [Bot Open API v1, Interactive Cards & Group LLM Reference (ZH)](docs/bot-api.md)
- [Security Policy](SECURITY.md) · [Contributing](CONTRIBUTING.md) · [Changelog](CHANGELOG.md)

## License

Released under the [MIT License](LICENSE). If you find PrivateChat useful for your circle or bot workflows, please consider leaving a **Star ⭐**!
