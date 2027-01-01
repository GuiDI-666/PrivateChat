# PrivateChat 群管理机器人开放平台 API 手册（Open API v1）

PrivateChat 机器人采用**单群严格隔离**架构：每个外部机器人仅绑定其所属群聊，通过专属 Bearer Token 鉴权，并受**细粒度权限 Scope**、**每分钟调用限流（1–120 次/分）**与**治理保护红线（严禁对群主/管理员执行禁言、踢出、撤回或改资料操作）**约束。

---

## 1. 认证方式与接入准备

1. **独立 Web 机器人开放平台控制台（纯密钥登录，推荐）**：直接用浏览器访问 `http(s)://<SERVER>/bot-console`（由 `enable_bot_console: true` 独立控制，**即使聊天网页端 `enable_web_client: false` 关闭，开放平台后台依然独立可用**）。后台页面**仅支持密钥登录，不提供注册、改密或账号密码入口**，支持以下 3 类密钥自动识别作用域：
   - **服务器管理密钥（`pcck_srv_...`）**：首次启动自动生成并保存于 `data/.bot-console-key`（或通过 `config.yaml` 的 `bot_console_key` / 环境变量 `PC_BOT_CONSOLE_KEY` 自定义），可管理全服所有群机器人；
   - **群管理员密钥（`pcck_adm_...`）**：群主/管理员在 PC 端或移动端「群面板 → 机器人」点击「生成后台密钥」获取，可管理自己有权的全部群机器人（新建/配权/重置 Token/删除）；
   - **单个外部机器人 API Token（`pcbot_...`）**：直接用单个机器人的 Bearer Token 登录，严格隔离在该机器人与所属单群内（不可自行提权、不可修改触发模式/Webhook/签名密钥/头像或新建其他机器人，且同样受机器人每分钟限流约束），支持卡片搭建推群、API 调试台免填 Token、Webhook 日志查看/重放、Bot KV 与积分查看。
2. 也可在 PC 桌面端或移动端进入「群面板 → 机器人 → 添加外部 Bot」创建或点击「生成后台密钥 / 打开 Web 后台 ↗」。
3. 妥善保存一次性生成的 **API Token** 与 **Webhook Secret**（用于 HMAC-SHA256 验签）。
4. 调用任意 HTTP Open API 时，在请求头携带：
   ```http
   Authorization: Bearer <BOT_TOKEN>
   Content-Type: application/json
   ```
5. 两种接入模式可任选其一或组合使用：
   - **长连接 WebSocket 模式（推荐内网/个人电脑脚本）**：直接连接 `ws(s)://<SERVER>/ws/bot?welcome=1&token=<BOT_TOKEN>`，无需公网域名或端口映射。
   - **Webhook 回调模式**：配置公网回调 URL；若机器人部署在同机或局域网（如 `127.0.0.1:18999`），请在服务端 `config.yaml` 显式配置**精确到端口的 `host:port` 白名单**放行（避免同机其他本地端口暴露给群机器人）：
     ```yaml
     allow_external_webhook: true
     webhook_allow_hosts:
       - "127.0.0.1:18999"
       - "localhost:18999"
     ```

---

## 2. 权限 Scope 一览

| 分类 | Scope | 说明 |
| --- | --- | --- |
| **群治理（核心）** | `read_members` | 读取群成员与实时在线状态（隐私红线：永不返回他人 `account`） |
| | `mute` | 禁言 / 解除禁言普通成员（写入群审计日志） |
| | `kick` | 踢出普通成员（可选同时拉黑）、查看/解封群黑名单 |
| | `manage_members` | 修改普通成员群名片（`card_name`）与专属头衔（`title`） |
| | `recall_msg` | 撤回普通成员的违规消息（撤回自身消息仅需 `send_msg`） |
| | `manage_requests` | 查看与自动审批入群申请（同意 / 拒绝） |
| | `manage_group` | 修改群简介、入群欢迎语、全员禁言开关与入群模式 |
| | `manage_announcements` | 发布与删除群公告（支持置顶） |
| | `manage_files` | 上传 7 天群文件、置顶/取消置顶、删除群文件 |
| **消息与卡片** | `send_msg` | 发送文本/图片/文件/互动卡片/骰子/猜拳，以及原地更新自身卡片 |
| | `upload_temp_media` | 上传 24h 临时图片/语音媒体（返回 `file.id` 与 `/api/files/...`） |
| | `read_messages` | 拉取本群近期 24h 消息上下文（用于违规检测/上下文理解） |
| **群活动与积分** | `manage_activities` | 查看群签到概况、发起群投票、发起群抽奖 |
| | `manage_points` | 群成员积分增减、直接设置、批量发放/扣除与积分流水查询（与每日签到积分统一账本） |
| **大模型聊天** | `use_llm` | 调用本群已配置的大模型对话接口 `POST /api/bot/v1/llm/chat`（**仅群主可授予**，共享群大模型每日限额） |

---

## 3. HTTP Open API v1 全量端点

### 3.1 基础与群设置
- `GET /api/bot/v1/me` — 返回 Bot 身份、权限、订阅事件、限流与当前 WS 在线数。
- `GET /api/bot/v1/group` — 返回群信息（不含邀请码）。
- `PATCH /api/bot/v1/group`（`manage_group`）— 修改 `{ description, welcome_msg, join_mode, mute_all }`。

### 3.2 消息、媒体与互动卡片
- `POST /api/bot/v1/send_msg`（`send_msg`）
  ```json
  {
    "client_msg_id": "optional_idempotent_key",
    "kind": "text | image | file | card | dice | rps",
    "message": "文本内容（text）",
    "file_id": "f_xxx（image / file 时传入 upload_temp_media 返回的 id）",
    "reply_to_id": 1234,
    "card": { "...见第 4 节..." }
  }
  ```
- `POST /api/bot/v1/send_card`（`send_msg`）— 直接发送互动卡片（支持顶层平铺或 `{ "card": {...} }`）。
- `PATCH /api/bot/v1/cards/{message_id}`（`send_msg`）— 原地更新本机器人发出的互动卡片，服务端实时广播 `card.updated` 到 PC 端与手机端。
- `POST /api/bot/v1/recall_msg`（撤回自己需 `send_msg`，撤回普通成员需 `recall_msg`）— `{ "message_id": 123 }`。
- `GET /api/bot/v1/messages?limit=30&before_id=0`（`read_messages`）— 拉取本群近期 24h 消息。
- `POST /api/bot/v1/upload_temp_media`（`multipart/form-data`，字段 `file`；可选 `scope=chat_media|group_file` 与 `folder=/目录`）。

### 3.3 群治理与成员管理
- `GET /api/bot/v1/group_members`（`read_members`）— 成员列表（含 `online`/`status`/`role`/`card_name`/`title`/`mute_until`，不含 `account`）。
- `POST /api/bot/v1/mute`（`mute`）— `{ "user_id": 2, "mute_mins": 10, "reason": "广告提醒" }`（`mute_mins: 0` 解除禁言）。
- `POST /api/bot/v1/kick`（`kick`）— `{ "user_id": 2, "ban": false, "reason": "违规刷屏" }`。
- `GET /api/bot/v1/bans` & `DELETE /api/bot/v1/bans/{uid}`（`kick`）— 查看/解封黑名单。
- `PATCH /api/bot/v1/member`（`manage_members`）— `{ "user_id": 2, "card_name": "新名片", "title": "荣誉车手" }`。
- `GET /api/bot/v1/join_requests` & `POST /api/bot/v1/join_requests/{rid}/handle`（`manage_requests`）— 查看并审批入群申请 `{ "accept": true }`。
- `GET /api/bot/v1/announcements`、`POST /api/bot/v1/announcements`、`DELETE /api/bot/v1/announcements/{aid}`（写删需 `manage_announcements`）。
- `GET /api/bot/v1/files`、`PATCH /api/bot/v1/files/{fid}/pin`、`DELETE /api/bot/v1/files/{fid}`（置顶/删除需 `manage_files`）。
- `GET /api/bot/v1/checkin`、`POST /api/bot/v1/polls`、`POST /api/bot/v1/raffles`（`manage_activities`）。

### 3.4 群成员积分体系（Points API · 与每日签到积分统一账本）
群内每日签到积分与机器人发放/扣除的积分共用同一套原子账本（`group_member_points`）与审计流水（`group_point_logs`），实时同步到 PC 端与移动端「群互动 → 群积分排行榜 & 最近积分变动流水」。

- `GET /api/bot/v1/points?limit=50&offset=0`（需 `manage_points` / `read_members` / `manage_activities` 之一）
  返回群积分排行榜（`leaderboard`）、`total_members`、`active_members`、`total_points`。
- `GET /api/bot/v1/points/{user_id}?logs_limit=20`（需 `manage_points` / `read_members` / `manage_activities` 之一）
  查询指定成员当前积分余额、群内排名、累计签到天数/连签天数以及近期积分变动流水。
- `POST /api/bot/v1/points/{user_id}/adjust`（需 `manage_points`）— 原子增减积分（支持幂等去重与防扣负保护）：
  ```json
  {
    "delta": 20,
    "reason": "参与周末排位活动奖励",
    "allow_negative": false,
    "idempotency_key": "evt_20261230_u2",
    "notify": false
  }
  ```
  - 扣分余额不足且 `allow_negative=false` 时返回 `409 INSUFFICIENT_POINTS`。
  - 同一机器人重复提交相同 `idempotency_key` 时不会重复入账，返回 `"deduplicated": true` 与原始流水记录。
- `PUT /api/bot/v1/points/{user_id}`（需 `manage_points`）— 直接设置成员积分：
  ```json
  { "points": 100, "reason": "新赛季积分初始化", "notify": false }
  ```
- `POST /api/bot/v1/points/batch-adjust`（需 `manage_points`）— 批量发放/扣除（单次最多 50 人）：
  ```json
  {
    "user_ids": [2, 3, 4],
    "delta": 15,
    "reason": "全群活跃福利",
    "allow_negative": false,
    "idempotency_key": "welfare_20261230"
  }
  ```
  也支持逐人不同分值：`{ "items": [{ "user_id": 2, "delta": 30, "reason": "冠军" }, { "user_id": 3, "delta": 10, "reason": "参与奖" }] }`。
- `GET /api/bot/v1/points/logs?user_id=0&source=bot&limit=30&before_id=0`（需 `manage_points` / `read_members` / `manage_activities` 之一）
  按成员、来源（`checkin` / `bot` / `admin`）与游标分页查询本群积分变动流水。
- **订阅事件 `points.updated`**：成员每日签到加分、管理员手工改分或其他机器人改分时，服务端向订阅了 `points.updated` 的机器人推送 `{ "event": "points.updated", "user_id", "nickname", "delta", "balance_after", "reason", "source", "operator_name" }`。

### 3.5 Bot 持久化 KV 状态存储（免自建数据库）
单个机器人拥有独立持久化命名空间（最多 200 个 Key，单值 JSON ≤ 16KB；键名支持 `a-zA-Z0-9_.:/-` 及多级路径如 `team/lobby1`，禁止首尾斜杠及 `..`）：
- `GET /api/bot/v1/kv?prefix=warn:&limit=100`
- `GET /api/bot/v1/kv/{key...}`
- `PUT /api/bot/v1/kv/{key...}` — `{ "value": { "count": 2 } }`
- `DELETE /api/bot/v1/kv/{key...}`

---

## 4. 互动消息卡片（Interactive Card）通用组件协议

互动卡片是开放平台提供给开发者的**通用 UI 原语与表单回调协议**（而非用来重复包装聊天软件原生功能）。PC 桌面端与 Flutter 移动端均原生渲染以下全部组件。

### 4.1 卡片 JSON 结构（最大 16KB）
```json
{
  "title": "管理员选人赏罚积分单",
  "subtitle": "选择目标群成员并填写分值，提交后由机器人后端调 Points API 入账",
  "theme": "info",
  "header_tag": "积分赏罚",
  "badges": [
    { "text": "统一积分账本", "tone": "info" },
    { "text": "仅管理员操作", "tone": "warn" }
  ],
  "image_url": "/api/files/f_xxx",
  "markdown": "支持 **加粗** 与 `行内代码` 格式化。",
  "progress": {
    "label": "可选进度条（如报名/任务进度）",
    "value": 3,
    "max": 5,
    "tone": "brand",
    "show_percent": true
  },
  "fields": [
    { "label": "字段 A", "value": "半行展示", "short": true },
    { "label": "字段 B", "value": "半行展示", "short": true }
  ],
  "inputs": [
    {
      "name": "target_uid",
      "label": "目标群成员",
      "type": "member_select",
      "placeholder": "请选择群成员…",
      "required": true
    },
    {
      "name": "delta",
      "label": "积分变动值",
      "type": "number",
      "default_value": "20",
      "min": -500,
      "max": 500,
      "step": 5,
      "required": true
    },
    {
      "name": "reason",
      "label": "详细说明",
      "type": "textarea",
      "placeholder": "支持多行输入，最多 500 字",
      "max_length": 200,
      "required": true
    },
    {
      "name": "notify",
      "label": "同时在群内播报",
      "type": "checkbox",
      "default_value": "true"
    }
  ],
  "actions": [
    {
      "id": "reward_apply",
      "label": "确认执行",
      "style": "primary",
      "type": "callback",
      "value": "apply",
      "role_limit": "admin",
      "confirm": "确认对所选成员执行本次操作？"
    },
    {
      "id": "more_link",
      "label": "查看文档",
      "type": "link",
      "url": "https://example.com/docs"
    }
  ],
  "footer": "支持 text / password / textarea / number / select / member_select / checkbox 7 类输入组件",
  "status_text": "",
  "disabled": false
}
```

### 4.2 通用输入组件与安全约束
- **7 类输入控件（`inputs[].type`）**：
  - `text`：单行文本输入（`max_length` 默认 120，上限 500）
  - `textarea`：多行文本输入（`max_length` 默认 300，上限 500）
  - `number`：整数输入（支持 `min`、`max`、`step`，服务端强校验范围）
  - `password`：单行密码掩码输入（客户端掩码显示、成功提交后自动清空；**服务端禁止预设 `default_value`、保留用户原样空格且超长直接返回 400 不静默截断；派发日志自动 Fail-Closed 脱敏为 `"***"`，绝不落盘明文密码**）
  - `select`：下拉单选（1–20 个选项，服务端校验选项合法性）
  - `member_select`：群成员选择器（客户端自动拉取当前群成员列表，回传目标成员 `user_id` 字符串；**服务端强制校验目标成员属于当前群聊，防跨群越权**）
  - `checkbox`：勾选框（回传 `"true"` / `"false"`，支持 `required: true` 强制勾选）
- **展示组件**：`badges`（最多 6 个状态标签）、`progress`（进度条，`value / max` 及可选百分比）、`fields`（最多 12 个两列/整行字段）、`image_url`（仅允许本群通过 `upload_temp_media` 上传的站内 `/api/files/...`，防外链追踪像素）。
- **按钮类型**：
  - `callback`：提交卡片表单 `inputs` 并触发 `card.action` 事件给机器人。
  - `command`：以点击者身份向群发送 `value` 指令消息。
  - `link`：打开安全外链（仅允许 `http://` / `https://`，严禁 `javascript:` 等协议）。
  - `role_limit: "admin"`：客户端禁用且**服务端强制校验**，非群主/管理员点击直接返回 `403 FORBIDDEN`。

### 4.3 `card.action` 回调与原地更新
用户点击 `callback` 按钮时，服务端推送以下事件到 WS 与 Webhook：
```json
{
  "event": "card.action",
  "group_id": 1,
  "bot_id": 5,
  "message_id": 888,
  "card_id": "card_xxx",
  "action_id": "punish",
  "action_label": "确认执行处罚",
  "action_value": "uid:42",
  "inputs": { "mute_mins": "10", "remark": "已核实" },
  "user": { "id": 1, "nickname": "群主", "card_name": "", "role": "owner", "title": "" },
  "actor_name": "群主",
  "ts": 1735531200
}
```
- **Webhook 同步直返（最省事）**：Webhook 在 4.5s 内返回 HTTP 200 JSON：
  ```json
  {
    "toast": "已禁言 10 分钟并结单",
    "card": { "title": "违规处置确认单（已结单）", "theme": "success", "disabled": true, "status_text": "管理员 群主 已执行禁言 10 分钟" },
    "reply": "可选：额外发送一条群文本消息",
    "private_modal": {
      "title": "仅自己可见的私密回执",
      "content": "账号：pc10001\n初始密码：Ab123456\n请妥善保管并尽快修改密码。",
      "copy_text": "Ab123456",
      "tone": "success"
    }
  }
  ```
  - `card` 会自动原地刷新该卡片并向全群推送 `card.updated`；
  - `private_modal` **仅通过本次 Webhook 同步 HTTP 响应直返给点击者本人弹出显示**（纯 WebSocket 机器人暂不支持），支持 `brand / info / success / warn / danger / neutral` 语义色调；绝不写入数据库，也不向其他群成员广播（老版本客户端自动优雅回退为 `toast`）；出于隐私保护，管理控制台派发日志禁止重放 `card.action` 回调。
- **WS / 异步更新**：也可随时调用 `PATCH /api/bot/v1/cards/{message_id}` 或通过 WS 发送 `update_card` 帧完成原地刷新。

---

## 5. Webhook 签名校验（防篡改 & 防重放）

每次 Webhook POST 携带以下请求头：
- `X-PrivateChat-Event`：事件名（如 `group.message`、`card.action`、`join_request.created`、`bot.ping`）
- `X-PrivateChat-Delivery`：唯一投递 ID（可用于幂等去重）
- `X-PrivateChat-Timestamp`：Unix 秒级时间戳
- `X-PrivateChat-Signature`：`sha256=HMAC_SHA256(secret, raw_body)`（兼容旧版）
- `X-PrivateChat-Signature-V2`：`sha256=HMAC_SHA256(secret, timestamp + "." + raw_body)`（推荐，配合 300s 时间窗防重放）

Webhook 遇网络故障或 5xx/429 自动短退避重试最多 2 次，管理员可在群面板「机器人 → 派发日志」实时查看状态码、耗时与报错。

---

## 6. 双向 WebSocket 网关（`/ws/bot`）

连接地址：`ws://<SERVER>/ws/bot?welcome=1&token=<BOT_TOKEN>`

- 携带 `welcome=1` 连接成功后立即收到 `bot.welcome`（含 `bot_id`、`group_id`、`permissions`、`events`）。
- 支持向服务端发送 JSON 动作帧（传入 `echo` 字段即可收到对应 `bot.ack` / `bot.error` 回执）：
  - `{"action":"ping","echo":"1"}` → `bot.pong`
  - `{"action":"hello","echo":"2"}` → `bot.welcome`
  - `{"action":"send_msg","echo":"3","kind":"text","message":"你好","reply_to_id":100}`
  - `{"action":"send_card","echo":"4","card":{...}}`
  - `{"action":"update_card","echo":"5","message_id":888,"card":{...}}`
  - `{"action":"recall_msg","echo":"6","message_id":889}`

---

## 7. 群大模型聊天接口（群主自配 + Open API v1）

群主可在 PC 端或手机端的 **「群设置 → 群大模型聊天机器人」** 中自行添加、测试、启停与管理群大模型机器人（普通成员与非群主管理员无权增删改、测试或查看密钥/接口地址）。

### 7.1 支持协议与安全隔离
- **支持 3 大主流协议**：
  - `openai_compat`（OpenAI 兼容 `/chat/completions`，覆盖 DeepSeek、通义千问、智谱 GLM、Kimi、OpenAI、SiliconFlow、OpenRouter、One-API、Ollama、vLLM 等）
  - `anthropic`（Anthropic Claude `/v1/messages`）
  - `gemini`（Google Gemini `generateContent`，密钥走 `x-goog-api-key` 请求头）
- **密钥与隐私保护**：API Key 使用服务端独立主密钥（`data/.llm-master-key`，`0600`）经 AES-256-GCM 加密落盘，接口永不明文回显；拼装群聊多轮上下文时仅发送群名片/昵称，**永不发送任何成员的登录账号 `account`**。
- **SSRF 白名单独立隔离**：默认阻断回环与内网 IP；如需接入本机 Ollama/vLLM，请服主在 `config.yaml` 中单独配置 `llm_allow_hosts: ["127.0.0.1:11434"]`（与 `webhook_allow_hosts` 严格隔离）。

### 7.2 群主管理接口（用户会话鉴权）
- `GET /api/groups/{id}/llm-bots` — 获取本群大模型机器人列表（非群主自动脱敏隐藏 `base_url`、`api_key_masked`、`system_prompt`、`last_error`）。
- `POST /api/groups/{id}/llm-bots`（**仅群主**）— 新建群大模型机器人或绑定至已有外部机器人（`bot_id`）。
- `PATCH /api/groups/{id}/llm-bots/{bid}`（**仅群主**）— 修改模型参数/人设/触发模式/限额；`api_key` 留空保持不变，`clear_api_key: true` 清空密钥。
- `DELETE /api/groups/{id}/llm-bots/{bid}`（**仅群主**）— 删除大模型机器人（附带 `?unbind_only=1` 仅解绑大模型配置、保留原机器人）。
- `POST /api/groups/{id}/llm-bots/test`（**仅群主**）— 测试大模型接口连通性并返回耗时与回复预览。

### 7.3 Bot Open API v1：`POST /api/bot/v1/llm/chat`（需 `use_llm` 权限）
外部机器人获得群主授予的 `use_llm` 权限后，可直接复用本群配置的大模型（优先使用自身绑定的模型配置，否则回落到本群首个已启用的大模型机器人），无需在外部脚本重复存放第三方 API Key：
```json
{
  "prompt": "请用三句话总结最近群聊的核心结论",
  "messages": [
    { "role": "user", "content": "可选：自定义多轮历史" }
  ],
  "system_prompt": "可选：覆盖默认系统提示词",
  "include_group_context": true,
  "context_limit": 10,
  "temperature": 0.7,
  "max_tokens": 1024
}
```
响应示例：
```json
{
  "reply": "1. ...",
  "model": "deepseek-chat",
  "prompt_tokens": 128,
  "completion_tokens": 64,
  "latency_ms": 842,
  "quota": { "used_today": 5, "daily_limit": 200 }
}
```
上游接口失败时服务端会自动回滚本次预占的每日配额。

---

## 8. 开箱即用示例代码

见仓库 `examples/bot/` 目录（均零第三方依赖）：
- `examples/bot/moderation_bot.py`：Python 3 Webhook 开放平台示例（HMAC-V2 验签、`/team` 组队进度条卡片 + Bot KV、`/reward` 选人赏罚积分单 `member_select` + Points API、违禁词自动撤回与入群审批卡片）。
- `examples/bot/moderation_bot.mjs`：Node.js 22+ WebSocket 长连接示例（免公网穿透，`/task` 协作任务进度条卡片与 WS 原地更新）。
