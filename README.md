<div align="center">

<img src="web/public/logo.svg" alt="PrivateChat Logo" width="84" height="84" />

# PrivateChat

**面向小圈子与团队的轻量级全端私有聊天室 · 自托管单二进制 Go 服务端 + Windows 桌面端 + 原生 Android + 群大模型助手 + 机器人开放平台**

[简体中文](README.md) · [English](README_EN.md)

[![Release](https://img.shields.io/github/v/release/GuiDI-666/PrivateChat?style=flat-square&color=0D9488)](https://github.com/GuiDI-666/PrivateChat/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/GuiDI-666/PrivateChat/ci.yml?style=flat-square&label=4-Platform%20CI)](https://github.com/GuiDI-666/PrivateChat/actions)
[![Go](https://img.shields.io/badge/Server-Go%20%28Zero%20CGO%29-00ADD8?style=flat-square&logo=go&logoColor=white)](go.mod)
[![Tauri](https://img.shields.io/badge/Desktop-Tauri%202%20%2B%20React%2019-24C8DB?style=flat-square&logo=tauri&logoColor=white)](src-tauri/Cargo.toml)
[![Flutter](https://img.shields.io/badge/Mobile-Flutter%20Android-02569B?style=flat-square&logo=flutter&logoColor=white)](mobile/pubspec.yaml)
[![License](https://img.shields.io/github/license/GuiDI-666/PrivateChat?style=flat-square&color=2563EB)](LICENSE)

</div>

---

**PrivateChat** 是一款为 **5–50 人小圈子、朋友开黑群、独立开发团队** 打造的**真·单二进制自托管全端聊天软件**。

不需要部署 PostgreSQL、Redis、MinIO、LiveKit 等沉重全家桶——**一个零 CGO 的 Go 可执行文件**即可完整驱动 **SQLite WAL 实时聊天 + Pion WebRTC v4 低延迟语音频道 + 群大模型 AI 助手 + 类飞书级互动卡片机器人开放平台 + 独立 Web 开发者后台（`/bot-console`）+ 自托管应用更新中心**，配套 **Tauri 2 Windows PC 桌面端** 与 **Flutter 原生 Android 移动端**。

> **核心隐私哲学**：云端只做中转与短期缓存（消息默认 **24 小时**、群文件默认 **7 天**自动物理删除），历史聊天记录持久保存在你的**本机数据库（IndexedDB / SQLite）**中，随时离线搜索、**AES-GCM 口令加密导出/导入备份**。

---

## 界面实拍预览

### 浅色工作台 · 互动消息卡片 + 群设置大模型机器人面板

![PrivateChat 浅色主工作台与群大模型设置](docs/screenshots/chat-workspace-light.png)

### 群主在「群设置」中一键接入多协议大模型（8 大平台快捷预设 + 连通性测试）

![群主在群设置中添加群大模型聊天机器人](docs/screenshots/group-llm-settings.png)

### 低噪深色模式 · 实时互动卡片与群机器人治理

![PrivateChat 深色模式主工作台](docs/screenshots/chat-workspace-dark.png)

### 独立纯密钥 Web 机器人开放平台后台（`/bot-console`）· 可视化互动卡片搭建器

![独立纯密钥机器人管理后台与互动卡片搭建器](docs/screenshots/bot-console-cards.png)

---

## 为什么选择 PrivateChat？

| 维度 | 传统重型自托管方案（Matrix / Rocket.Chat 等） | **PrivateChat** |
| --- | --- | --- |
| **部署复杂度** | 需编排数据库、缓存、媒体服务器、TURN/SFU | **单 Go 二进制（零 CGO）** 或 1 条 `docker compose up -d` |
| **内存占用** | 通常 1 GB – 4 GB+ | 几十 MB 轻松支撑小圈子 + 实时语音 |
| **隐私与数据留存** | 云端永久囤积所有聊天与大文件 | 云端消息 **24h**、群文件 **7 天**自动物理删除，本机持久留存 + **AES-GCM 加密备份** |
| **原生多端体验** | 网页套壳或生态割裂 | **Tauri 2 Windows 桌面端** + **Flutter 原生 Android** + 可选 Web 端，支持登录页一键切换任意自建服务器 |
| **群大模型 AI 聊天** | 需另装第三方桥接机器人与复杂配置 | 群主在**群设置内直接配置**（DeepSeek / 千问 / 智谱 / Kimi / OpenAI / Claude / Gemini / Ollama），Key **AES-256-GCM 加密存库** |
| **机器人开放平台** | 多为纯文本 Webhook | **独立纯密钥后台 `/bot-console`** + **可视化互动卡片搭建器** + **在线 API 调试台** + **双向 `/ws/bot`** + **Bot KV & 群积分统一账本** |
| **实时语音通话** | 常需外置 LiveKit / Jitsi 集群 | 内置 **Pion WebRTC v4 纯 Go 音频 SFU**（支持自由麦 / 按住 Space 说话 PTT + 单端口 TCP 回退） |
| **工程架构质量** | 模块耦合常见 | 四端均配备**自动化单向分层 DAG 架构守卫**与全栈单测 CI |

---

## 30 秒快速上手（Quick Start）

### 方式一：Docker Compose 一键部署（推荐）

```bash
git clone https://github.com/GuiDI-666/PrivateChat.git
cd PrivateChat
docker compose up -d
```

启动完成后：
- **Web 聊天端**：访问 `http://localhost:8090`（首位注册的用户自动成为**服主**，可在左上角皇冠「服主管理中心」随时调整邀请码制、TTL、用户管理等）。
- **独立机器人开放平台后台**：访问 `http://localhost:8090/bot-console`（首次启动自动在 `data/.bot-console-key` 生成全服管理密钥，纯密钥登录）。
- **公网语音频道**：在 `docker-compose.yml` 中配置 `PC_PUBLIC_IP=你的公网IP` 并放行 `8091/udp` 与 `8091/tcp` 即可跨网开黑语音。

### 方式二：单二进制裸跑（零外部运行库依赖）

从 [Releases](https://github.com/GuiDI-666/PrivateChat/releases) 下载对应平台二进制文件（或自行 `go build`）：

```bash
# 复制并按需编辑配置模板
cp config.example.yaml config.yaml

# 启动服务端（默认监听 127.0.0.1:8090；公网部署可设为 0.0.0.0:8090 并前置 Nginx/Caddy HTTPS）
./privatechat-server -config config.yaml
```

> 服务端默认 `enable_web_client: false`（适合纯客户端私密圈子）；如需直接用浏览器访问聊天端，请在 `config.yaml` 中设为 `enable_web_client: true` 或传入环境变量 `PC_ENABLE_WEB_CLIENT=true`。独立机器人控制台 `/bot-console` 由 `enable_bot_console: true` 单独控制，互不干扰。

### 方式三：连接桌面端与 Android 移动端

- **Windows PC 桌面端**：安装 `PrivateChat_<ver>_x64-setup.exe`（NSIS 向导，默认安装至 `%LOCALAPPDATA%\PrivateChat` 无需管理员权限）。打开后点击登录页右上角 **服务器图标** 填入你的服务器地址（如 `https://chat.example.com`），也可点击 **「一键启动本机服务端」** 本地体验。
- **Android 移动端**：安装构建好的 APK，在登录页右上角点击 **服务器图标** 填入自建服务端地址即可与电脑端同步在线。

---

## 核心功能全景

### 1. 群大模型聊天机器人（群主在群设置自助配置）
- **零外部 SDK 原生多协议支持**：
  - **OpenAI 兼容接口**（`/chat/completions`）：一键预设 DeepSeek、通义千问（Qwen）、智谱 GLM、Kimi、OpenAI、Ollama 本地，兼容 One-API / OpenRouter / SiliconFlow / vLLM 等任意中转与自托管网关；
  - **Anthropic Claude**（`/v1/messages`）；
  - **Google Gemini**（`generateContent`，密钥通过 `x-goog-api-key` 请求头传递，不暴露在 URL Query 中）。
- **自然群聊交互**：支持 `@机器人`、**直接引用回复机器人消息延续多轮对话**、自定义斜杠前缀（如 `/ds`、`/ai`）以及全量响应模式，自动注册到聊天输入框 `/` 与 `@` 联想菜单。
- **金融级密钥、隐私与成本保护**：
  - API Key 使用服务端独立主密钥（`data/.llm-master-key`，`0600`）经 **AES-256-GCM** 加密存储，接口永不明文回显（仅展示脱敏掩码）；
  - 仅**群主**可增删改、测试与查看接口配置；普通成员与非群主管理员无权操作或通过普通机器人接口提权授予 `use_llm`；
  - 拼装群聊上下文时**仅发送昵称/群名片，严禁向任何大模型发送成员登录账号 `account`**；
  - 内建**并发信号量**、**每分钟限流**、**原子每日调用限额（上游失败自动回滚配额）**与**独立 SSRF 白名单 `llm_allow_hosts`**（与 `webhook_allow_hosts` 完全隔离）。
- **Bot Open API v1 联动**：外部脚本获得群主授予的 `use_llm` 权限后，可直接调用 `POST /api/bot/v1/llm/chat` 复用本群大模型与近期群聊上下文，无需在脚本里重复维护第三方 API Key。

### 2. 类飞书级机器人开放平台 & 独立 `/bot-console` 控制台
- **纯密钥三级作用域隔离**：`/bot-console` 不含任何账号密码或公开注册入口，支持 3 类密钥自动识别权限边界：
  - `pcck_srv_...` 服务器管理密钥（管理全服群机器人）；
  - `pcck_adm_...` 群主/管理员密钥（管理自己有权的群）；
  - `pcbot_...` 单机器人 Token（严格隔离在所属单群与单机器人内，禁止自提权或篡改 Webhook/触发模式）。
- **通用互动消息卡片协议 v1**：支持主题色、状态徽章 `badges`、实时进度条 `progress`、Markdown 文本、站内配图、6 类表单控件（`text` / `textarea` / `number` / `select` / `member_select` 群成员选择器 / `checkbox`）、管理员门禁按钮与**原地无刷新更新（`card.updated`）**。
- **开箱开发者工具链**：可视化卡片搭建器（所见即所得 1:1 预览 + 一键推群）、内置 Open API v1 在线调试台（自动生成 cURL / Python 3 / Node.js 代码）、Webhook 派发日志与一键重放、Bot KV 状态存储面板、统一群积分台账。
- **双模事件通道**：支持**双向 WebSocket 网关 `/ws/bot`**（无需公网 IP 或内网穿透）与 **HMAC-SHA256 V2 防重放 Webhook**；详见 [`docs/bot-api.md`](docs/bot-api.md) 与零依赖示例代码 [`examples/bot/`](examples/bot/)。

### 3. 实时聊天、语音频道与群互动生态
- **多端消息同步与本地持久化**：私聊/群聊实时收发、幂等防重、断线重连、已读回执、正在输入、`@成员 / @全体成员` 联想高亮、代码块高亮与一键复制、引用回复、撤回、仅删本机、本机+云端联合搜索、图片自动压缩 WebP、自定义收藏表情包、语音消息条。
- **内置 Pion WebRTC v4 纯 Go 音频 SFU**：独立语音频道大厅、自由麦 / **按住 Space 说话（PTT）**、麦克风设备切换、接收音量调节、说话绿圈高亮、单端口 UDP + TCP 回退，附带 [`coturn.example.conf`](coturn.example.conf)。
- **群互动与群文件**：
  - **每日群签到**（首次进群自动发签到卡片、连签阶梯积分）、**持久化群投票**（单选/多选/匿名/定时截止）、**加密随机群抽奖**、**统一群积分排行榜与流水审计**；
  - **7 天自删群文件**：目录分类、配额管理、SHA-256 校验、图片/文本/PDF 在线预览（SVG/HTML 强制下载防 XSS）、管理员置顶免过期。
- **账号安全与服主管理中心**：
  - 首位注册用户自动成为**服主**（支持转让、邀请码制/公开/关闭切换、在线用户管理、强制改密/封禁/踢下线、全局 TTL 配置与手动清理）；
  - **账户恢复密钥**自助找回密码、**单端互斥登录（可选）**、**多账号 1 秒免密切换**（本机库按 `server_instance_id + user_id` 严格隔离）；
  - 内置**自托管软件版本发布与自动更新中心**（服务端持久化存包，PC 桌面端纯 Rust SHA-256 + 魔数校验原地升级，Android 端校验后引导安装）。

---

## 全栈架构与四端分层 DAG 守卫

```mermaid
flowchart TB
  subgraph Clients["全端客户端（自定义任意自建服务端）"]
    PC["Windows PC 桌面端\nTauri 2 (Rust) + React 19 + Dexie"]
    Web["Web 聊天端 & /bot-console\nReact 19 + Vite MPA"]
    Mobile["Android 原生移动端\nFlutter + SQLite + flutter_webrtc"]
  end

  subgraph Server["PrivateChat Go 单二进制服务端（零 CGO）"]
    API["L2 传输层: internal/api\nREST / WebSocket / Bot Open API v1 / /ws/bot"]
    RTC["L1 实时语音: internal/rtc\nPion WebRTC v4 纯 Go 音频 SFU"]
    MOD["L1 插件模块: internal/modules\n可插拔群功能模块注册中心"]
    CORE["L0 领域底座: config · auth (AES-256-GCM) · ratelimit · hub · bot (Card/Webhook/LLM) · store (SQLite WAL)"]
    API --> RTC
    API --> MOD
    API --> CORE
    RTC --> CORE
    MOD --> CORE
  end

  subgraph External["外部生态"]
    LLM["大模型接口\nOpenAI 兼容 / Claude / Gemini / Ollama"]
    EXTBOT["外部机器人脚本\nPython / Node.js (WS 或 HMAC Webhook)"]
  end

  PC <-->|"HTTPS / WSS / WebRTC"| API
  Web <-->|"HTTPS / WSS / WebRTC"| API
  Mobile <-->|"HTTPS / WSS / WebRTC"| API
  CORE -->|"隔离 SSRF Transport"| LLM
  API <-->|"/ws/bot & Webhook"| EXTBOT
```

本项目在四个独立技术栈中均建立了**零外部依赖的自动化单向分层 DAG 守卫测试**，每次 PR / Push 均由 GitHub Actions 自动校验（详见 [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)）：

| 子系统 | 技术栈 | 分层守卫与测试 |
| --- | --- | --- |
| **Go 服务端** (`internal/`) | Go + `modernc.org/sqlite` + `pion/webrtc/v4` | `internal/arch_test.go`（3 层 DAG + 禁止 `api` 层直连 `.DB()`） |
| **Windows 桌面外壳** (`src-tauri/`) | Rust + Tauri 2 + NSIS | `cargo clippy --all-targets -- -D warnings && cargo test` |
| **PC Web & 控制台** (`web/`) | React 19 + TypeScript + Vite 7 + Dexie | `web/tests/arch.test.ts`（6 层 DAG + 禁止 UI 直连 `fetch`/infra） |
| **Android 原生端** (`mobile/`) | Flutter + Dart + SQLite + WebRTC | `mobile/test/arch_test.dart`（8 层 DAG + 禁止 UI 绕过 Repo） |

---

## 从源码构建与运行测试

### 1. 构建 Web 前端与 Go 服务端

```bash
# 1) 构建 Web 聊天端 + /bot-console 静态资源（自动输出到 cmd/server/dist）
cd web
npm ci
npx tsc --noEmit && npm test && npm run build

# 2) 运行 Go 全量单测（含架构 DAG 守卫与多协议大模型集成测试）并编译单二进制
cd ..
go vet ./...
go test -mod=readonly -count=1 ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o privatechat-server ./cmd/server
```

### 2. 构建 Windows PC 桌面安装包（Tauri 2 NSIS）

```powershell
# 先构建内嵌配套服务端与 Web 静态资源
cd web
# 如需在编译期预设你的私有服务器地址，可设置 $env:VITE_SERVER_URL="https://chat.example.com"
npm ci
npm run build

cd ..
go build -trimpath -ldflags="-s -w" -o privatechat-server.exe ./cmd/server

# 构建 Windows NSIS 安装包（产物位于 src-tauri/target/release/bundle/nsis/）
cd web
npx tauri build --bundles nsis
```

### 3. 构建 Android 原生 APK（Flutter）

```bash
cd mobile
flutter pub get
flutter analyze
flutter test

# 构建 Release APK（支持编译期预设服务器地址；留空则默认 127.0.0.1:8090 且可在登录页随时切换）
flutter build apk --release --split-per-abi \
  --dart-define=APP_VERSION=1.8.0 \
  --dart-define=PRIVATECHAT_SERVER_URL=https://chat.example.com
```

---

## 仓库目录速览

```text
PrivateChat/
├── cmd/server/           # Go 服务端主入口与嵌入式前端构建产物目录
├── internal/
│   ├── api/              # HTTP REST、WS 聊天、Bot Open API v1、/bot-console、群大模型接口
│   ├── auth/             # bcrypt 密码、Token 摘要与 AES-256-GCM SecretBox
│   ├── bot/              # 互动卡片协议校验、Webhook HMAC-V2、多协议大模型客户端
│   ├── config/           # YAML + 环境变量配置加载
│   ├── hub/              # 实时 WebSocket 会话与在线状态管理
│   ├── modules/          # 可插拔群功能模块注册中心
│   ├── ratelimit/        # 滑动窗口限流、失败锁定与并发连接限制
│   ├── rtc/              # Pion WebRTC v4 纯 Go 音频 SFU
│   └── store/            # 唯一 SQLite WAL 持久层与自动过期物理清理
├── web/                  # React 19 + TypeScript PC 桌面 / Web / /bot-console MPA 前端
├── src-tauri/            # Tauri 2 Rust Windows 桌面外壳（托盘、单实例、本机服务托管、SHA-256 更新器）
├── mobile/               # Flutter 原生 Android 客户端
├── examples/bot/         # 零依赖 Python 3 (Webhook) 与 Node.js 22+ (WS) 机器人开箱示例
├── docs/                 # 架构文档、Bot Open API 手册与高清实拍截图
├── Dockerfile            # 多阶段最小化生产容器构建
└── docker-compose.yml    # 30 秒一键自托管编排
```

---

## 延伸阅读

- [全栈分层架构与 DAG 守卫说明](docs/ARCHITECTURE.md)
- [群管理机器人开放平台 Open API v1 & 大模型接口手册](docs/bot-api.md)
- [安全设计基线与漏洞反馈规范](SECURITY.md)
- [版本更新日志](CHANGELOG.md)
- [参与贡献指南](CONTRIBUTING.md)

---

## 开源协议

本项目基于 [MIT License](LICENSE) 开源。如果这个项目帮你省去了繁琐的自托管运维，或者给你的机器人开发带来了灵感，欢迎点一个 **Star ⭐** 支持！
