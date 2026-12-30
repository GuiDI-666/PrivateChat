# PrivateChat 全栈分层架构与边界守卫

本文档记录 PrivateChat 四大子系统（Go 服务端、Tauri 桌面外壳、PC Web 前端、Flutter 原生移动端）的模块分层、单向依赖 DAG 约定及自动化架构守卫，避免后续迭代重新产生越层耦合与巨型文件。

---

## 1. Go 服务端（`internal/`）

### 分层 DAG（严格单向）

```mermaid
flowchart LR
  config["config (L0)"]
  auth["auth (L0)"]
  ratelimit["ratelimit (L0)"]
  hub["hub (L0)"]
  bot["bot (L0)"]
  store["store (L0)"]
  rtc["rtc (L1)"]
  modules["modules (L1)"]
  api["api (L2)"]

  config --> rtc
  config --> modules
  store --> modules
  config --> api
  auth --> api
  ratelimit --> api
  hub --> api
  bot --> api
  store --> api
  rtc --> api
  modules --> api
```

### 关键模块职责
- `internal/config` / `internal/auth` / `internal/ratelimit` / `internal/hub` / `internal/bot` / `internal/store`：零跨包耦合的基础设施与领域底座：
  - `auth`：密码/恢复密钥 bcrypt 哈希、Token 摘要与 AES-256-GCM 密文盒（`secretbox.go`，用于群大模型 API Key 静态加密）；
  - `ratelimit`：滑动时间窗限流器 `WindowLimiter`、登录失败锁定 `FailTracker` 与 WS 并发连接限流 `ConnLimiter`；
  - `bot`：互动卡片协议 v1 校验（`card.go`）、HMAC-V2 Webhook 派发器（`webhook.go`）及零 SDK 多协议大模型客户端（`llm.go`，支持 OpenAI 兼容 / Anthropic / Gemini，使用独立 `llmTransport` 严格隔离 `llm_allow_hosts` 与 `webhook_allow_hosts`）；
  - `store`：唯一允许直接执行 SQLite SQL 的持久层（含 `bot_llm_configs`、原子积分账本与自动过期清理）。
- `internal/rtc`：基于 Pion WebRTC v4 的纯 Go 音频 SFU，仅依赖 `config`。
- `internal/modules`：可插拔群功能模块注册中心（`GroupModule` 接口 + `Registry`），仅依赖 `config` 与 `store`。
- `internal/api`：薄 HTTP/WebSocket 传输层，按领域拆分为 `groups.go`、`group_members.go`、`bots.go`、`bot_open_api.go`、`bot_open_api_handlers.go`、`bot_console.go`、`bot_console_handlers.go`、`bot_llm.go`、`group_modules.go`、`activities.go` 等模块，单文件职责清晰。

### 自动化守卫
- [`internal/arch_test.go`](../internal/arch_test.go)：
  - `TestGoInternalLayerDAGAndNoDirectSQLInAPI`：基于 Go `go/parser` + `go/ast` 强制校验 `internal/` 严格单向白名单 DAG，并禁止 `internal/api` 中任意非测试源码调用 `.DB()` 直接拼写 SQL。

---

## 2. Tauri 桌面外壳（`src-tauri/src/`）

原 `662` 行单文件 `main.rs` 已按系统职责拆分为 6 个独立模块，`main.rs` 收敛为 `51` 行编排入口：

| 模块 | 职责 |
| --- | --- |
| `main.rs` | 应用初始化、Tauri 插件装配、窗口生命周期与命令注册 |
| `paths.rs` | 安装目录与本地数据/日志目录解析 |
| `local_server.rs` | 托管本机 `privatechat-server.exe` 子进程启停与端口检测 |
| `updater.rs` | 自托管更新包下载、纯 Rust SHA-256 校验、残留清理与 NSIS 静默/引导升级 |
| `tray.rs` | 系统托盘菜单、未读角标提示与主窗口显隐控制 |
| `single_instance.rs` | 单实例唤醒、主窗口前置聚焦与窗口状态恢复 |

---

## 3. PC Web 前端（`web/src/`）

### 分层 DAG（严格单向）

```mermaid
flowchart LR
  core["core (L0)\ntypes / utils"]
  infra["infra (L1)\napi / ws / db / desktop / accounts / sound"]
  services["services (L2)\nauth / chat / group / activity / admin / storage / realtime"]
  hooks["hooks (L3)\nuseChatScroll 等"]
  components["components (L4)\nChatWorkspace / GroupDrawers / AppOverlays 等"]
  entry["entry (L5)\nApp.tsx / main.tsx"]

  core --> infra --> services --> hooks --> components --> entry
```

### 关键约定
- **基础设施隔离**：`components/`、`hooks/`、`App.tsx` 严禁直接导入 `api.ts`、`ws.ts`、`db.ts`、`accounts.ts`、`desktop.ts` 或调用原生 `fetch()`，必须统一经 `web/src/services/`（`authService` / `chatService` / `groupService` / `activityService` / `adminService` / `storageService` / `realtimeService`）访问。
- **热点组件拆分**：
  - `GroupDrawers.tsx`（`1868 → 161` 行）拆分为 `components/group-drawer/` 下 6 个独立标签页组件。
  - `ChatWorkspace.tsx`（`2484 → 2060` 行）抽离 `hooks/useChatScroll.ts`、`components/chat/MessageContent.tsx`、`components/chat/ImageLightboxModal.tsx`。
  - `App.tsx`（`2226 → 2003` 行）抽离 `components/app/AppOverlays.tsx`（快速跳转、免密切换账号、快捷键浮层）。

### 自动化守卫
- [`web/tests/arch.test.ts`](../web/tests/arch.test.ts)：强制校验单向 DAG、禁止 UI/Hook/Entry 绕过 `services/`、禁止 UI/Hook 直接 `fetch()`、禁止任意循环依赖。

---

## 4. Flutter 原生移动端（`mobile/lib/`）

### 分层 DAG（严格单向）

```mermaid
flowchart LR
  models["models (L0)"]
  core["core (L1)\nconstants / theme / utils / native_bridge"]
  services["services (L2)\napi_client / ws_client / local_db / account_vault / voice_engine / app_updater"]
  repositories["repositories (L3)\nauth / chat / group / admin"]
  state["state (L4)\nAppState"]
  widgets["ui/widgets (L5)\nAvatar / ChatActivityCards / ChatRichText / GroupModulesCard 等"]
  screens["ui/screens (L6)\nChatScreen / GroupDetailScreen / ChatsTab 等"]
  entry["entry (L7)\nmain.dart"]

  models --> core --> services --> repositories --> state --> widgets --> screens --> entry
```

### 关键约定
- **仓储层统一收口**：`mobile/lib/repositories/` 封装全部 HTTP 接口与本机 SQLite 历史访问，`ui/` 层零 `services/` 导入、零 `app.api.*`、零 `app.ws.*`、零 `LocalMessageDB.*`、零 `AccountVault.*` 越层调用。
- **高频状态局部订阅**：`AppState.typingNotifier`（`ValueNotifier<Map<String, String>>`）仅在 `ChatScreen` 标题副栏局部监听，避免输入状态心跳触发整棵组件树重建。
- **巨型页面拆分**：
  - `chat_screen.dart`（`2141 → 1694` 行）抽离 `ui/widgets/chat_activity_cards.dart`（保留 `FocusNode(skipTraversal: true)` 防历史签到卡抢焦回归）与 `ui/widgets/chat_rich_text.dart`。
  - `group_detail_screen.dart`（`1299 → 1104` 行）抽离 `ui/widgets/group_modules_card.dart`，并收口多接口并发加载至 `GroupRepository.loadGroupDetailBundle`。

### 自动化守卫
- [`mobile/test/arch_test.dart`](../mobile/test/arch_test.dart)：静态校验 8 层单向 DAG、禁止 `ui/widgets` 反向依赖 `ui/screens`、禁止 `ui/` 导入 `services/` 或直接调用底层客户端、禁止任意循环依赖。

---

## 5. 四端全量校验命令

```powershell
# 1. Go 服务端（含 internal/arch_test.go）
go vet ./...
go test -count=1 ./...

# 2. Tauri 桌面外壳
Set-Location src-tauri
cargo clippy --all-targets -- -D warnings
cargo test

# 3. PC Web 前端（含 web/tests/arch.test.ts）
Set-Location web
npm test
npm run build

# 4. Flutter 移动端（含 mobile/test/arch_test.dart 与滚动回归测试）
Set-Location mobile
flutter analyze --no-pub
flutter test --no-pub
```
