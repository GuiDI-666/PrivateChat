# 更新日志（Changelog）

本项目遵循语义化版本号规范，服务端、Windows PC 桌面端与 Android 移动端同步演进。

## [v3.17.3] — 2027-01-01（互动卡片密码与私密回执安全加固及跨端一致性修复）

> **组件版本**：Server `v3.17.3` · Desktop / Web `v3.16.5` · Mobile `v1.8.3+32`

### 安全加固与修复
- **阻断 `/bot-console` 重放旁路泄露 `private_modal`**：禁止通过控制台重放 `card.action` 投递事件（返回 `403 REPLAY_FORBIDDEN`），并在 `response_preview` 中额外剥离 `private_modal` 字段，防止管理员重放用户卡片操作回显敏感回执或覆盖脱敏口令；控制台派发日志 UI 同步标记禁用。
- **密码输入强校验与防明文默认值**：`SanitizeCard` 强制清空 `password` 类型字段的 `default_value` 防止明文写入群消息；`ValidateCardInputs` 与移动端保留用户原样密码空格且超长直接返回 `400 INVALID_INPUT`（不再静默截断）。
- **Webhook 脱敏升级为 Fail-Closed**：`redactWebhookLogPayload` 同时兼容 `map[string]string` 与 `map[string]any`，异常结构或序列化失败时绝不回退原始明文请求体。
- **跨端弹窗体验与状态隔离补齐**：抽出独立 `BotCardPrivateModal` 组件；Web 与 Android 双端完整接入 `private_modal.tone`（`brand/info/success/warn/danger/neutral`）语义色与图标、空内容/空复制保护；修复 Web 端切群未清理弹窗与异步串弹竞态，统一双端“仅成功提交后清空密码”；卡片原地更新同步清理失效密码显隐态。
- **开源 Release 兼容修复**：`.github/workflows/release.yml` 公开构建显式注入 `VITE_ALLOW_CUSTOM_SERVER=true`，避免开源通用安装包被锁定在本地地址。

## [v3.17.2] — 2027-01-01（互动卡片密码掩码输入与仅自己可见私密回执）

> **组件版本**：Server `v3.17.2` · Desktop / Web `v3.16.4` · Mobile `v1.8.2+31`

- 互动卡片新增第 7 类输入控件 `password`（掩码输入 + 显隐切换 + 提交自动清空 + Webhook 投递日志脱敏为 `"***"`）；
- 新增 `card.action` 同步响应字段 `private_modal`（仅点击者本人弹窗可见、不落盘不广播，老客户端优雅回退 `toast`）。

## [v3.17.1] — 2026-12-30（正式版服务器地址锁定与 PC 桌面外链修复）

> **组件版本**：Server `v3.17.1` · Desktop / Web `v3.16.3` · Mobile `v1.8.1+30`

- PC 桌面端（`v3.16.2`）接入 Windows 原生 `ShellExecuteW` 浏览器唤起能力并置顶群大模型入口；
- PC / Android 正式版默认隐藏登录页服务器切换并锁定编译期默认地址，保留本地开发与显式环境变量切换能力。

## [v3.17.0] — 2026-12-30（首个完整公开开源里程碑）

> **组件版本**：Server `v3.17.0` · Desktop / Web `v3.16.0` · Mobile `v1.8.0`

### 新增功能
- **群大模型聊天机器人（群主自主配置）**：
  - 群主可在 PC 端与移动端 **「群设置 → 群大模型聊天机器人」** 自行添加、测试、启停与管理群 AI 助手；
  - 零外部 SDK 依赖原生支持 **OpenAI 兼容接口**（DeepSeek / 通义千问 / 智谱 GLM / Kimi / OpenAI / One-API / Ollama / vLLM）、**Anthropic Claude**（`/v1/messages`）与 **Google Gemini**（`generateContent`）；
  - API Key 使用服务端独立主密钥（`data/.llm-master-key`）经 **AES-256-GCM** 加密存储，接口永不明文回显；
  - 支持 `@机器人`、直接引用回复机器人延续多轮对话、自定义斜杠前缀（如 `/ai`、`/ds`）与全量模式；上下文仅传群名片/昵称，永不泄露成员登录账号；
  - 内建每日调用限额（上游失败自动回滚配额）、每分钟限流与并发信号量保护，支持独立 SSRF 白名单 `llm_allow_hosts`；
  - 新增 Bot Open API v1 `POST /api/bot/v1/llm/chat`（受群主可授予的 `use_llm` Scope 管控）。
- **开源自托管开箱体验升级**：
  - PC 桌面端与 Android 移动端登录页新增「自定义服务器地址」配置弹窗与本机服务端一键拉起；
  - 彻底脱敏所有配置与默认地址，新增 `Dockerfile`、`docker-compose.yml`、GitHub Actions 四端 CI 与多平台 Release 自动构建工作流；
  - 补齐 `LICENSE`（MIT）、`SECURITY.md`、`CONTRIBUTING.md`、中英双语详版 README 与高清界面实拍截图。

## [v3.16.0 – v3.16.1] — 独立纯密钥 Web 机器人开放平台后台 & 第三方安全审计加固
- 新增独立 Web 机器人开放平台控制台 `/bot-console`（不受聊天网页端开关影响，纯密钥登录，支持服务器管理密钥 `pcck_srv_...`、群管理密钥 `pcck_adm_...` 与单机器人 Token `pcbot_...` 三级作用域严格隔离）；
- 内置可视化互动卡片搭建器、在线 Open API v1 调试台（自动生成 cURL / Python / Node.js 代码片段）、Webhook 派发日志与一键重放、Bot KV 可视化编辑器与群积分操作台；
- 完成 11 项安全与并发审计加固：卡片 `member_select` 跨群防越权、机器人密钥作用域防提权、Webhook 精确 `host:port` 白名单与重定向 SSRF 校验、Bot Token 页面会话缓存安全清理等。

## [v3.14.0 – v3.15.1] — 群管理机器人开放平台 Open API v1、互动卡片与统一积分账本
- 推出通用互动消息卡片协议 v1（主题色、状态徽章 `badges`、进度条 `progress`、6 类输入控件 `text`/`textarea`/`number`/`select`/`member_select`/`checkbox`、管理员门禁按钮与原地刷新 `card.updated`）；
- 统一每日签到积分与机器人赏罚积分账本（原子事务、幂等去重、批量发放与完整流水审计）；
- 升级双向 `/ws/bot` WebSocket 网关与 HMAC-SHA256 V2 防重放签名；新增 Python / Node.js 零依赖开箱示例机器人。

## [v3.10.0 – v3.13.x] — 原生 Flutter Android 客户端与全栈四端 DAG 架构重构
- 推出原生 Flutter Android 客户端，与 Windows PC 桌面端完整对齐实时聊天、Pion WebRTC 语音频道、群文件、签到/投票/抽奖、机器人管理与免密多账号切换；
- 建立 Go（3 层）、Tauri Rust（模块化）、PC Web（6 层）、Flutter（8 层）四端单向分层 DAG 自动化守卫测试。

## [v1.0.0 – v3.9.x] — 核心私聊/群聊、24h/7d 自动清理、Pion SFU 语音与自托管更新中心
- Go 单二进制服务端（零 CGO 纯 Go SQLite WAL）+ Tauri 2 Windows PC 桌面端（系统托盘、单实例唤醒、IndexedDB 本地持久化与 AES-GCM 加密备份）；
- 内置 Pion WebRTC v4 纯 Go 音频 SFU（支持自由麦 / 按住 Space 说话 PTT 与 TCP 回退）；
- 服主管理中心、邀请码制、账户恢复密钥、多端互斥登录与自托管软件版本发布/SHA-256 校验自动更新。
