# 参与贡献（Contributing to PrivateChat）

欢迎任何形式的贡献——无论是 Bug 修复、新功能提案、机器人生态示例、移动端优化还是文档完善！

## 架构约定（提交前必读）

PrivateChat 四大端均受**自动化单向分层 DAG 守卫测试**保护，合入前 CI 会自动检查：

- **Go 服务端（`internal/`）**：`L0 (config/auth/ratelimit/hub/bot/store)` → `L1 (rtc/modules)` → `L2 (api)`。`internal/api` 禁止调用 `.DB()` 直接执行 SQL。
- **PC Web 前端（`web/src/`）**：`core` → `infra` → `services` → `hooks` → `components` → `entry`。UI 组件与 Hooks 禁止绕过 `services/` 直接导入 `api.ts` / `ws.ts` / `db.ts` 或调用原生 `fetch()`。
- **Flutter 移动端（`mobile/lib/`）**：`models` → `core` → `services` → `repositories` → `state` → `ui/widgets` → `ui/screens` → `entry`。`ui/` 禁止直接访问 `services/` 或 `app.api` / `app.ws`。
- 详细架构说明见 [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)。

## 本地开发环境与验证命令

```bash
# 1. 构建 Web 前端并运行前端单测与 DAG 守卫
cd web
npm ci
npx tsc --noEmit && npm test && npm run build

# 2. Go 服务端静态检查、单测与 DAG 守卫
cd ..
go vet ./... && go test -mod=readonly -count=1 ./...

# 3. Rust / Tauri 桌面外壳检查（需先在根目录构建 privatechat-server.exe）
go build -o privatechat-server.exe ./cmd/server
cd src-tauri
cargo clippy --all-targets -- -D warnings && cargo test

# 4. Flutter 移动端静态分析与单测
cd ../mobile
flutter pub get
flutter analyze && flutter test
```

## 提交规范

- 采用 [Conventional Commits](https://www.conventionalcommits.org/)（`feat:`、`fix:`、`refactor:`、`docs:`、`test:`、`chore:`）；
- 严禁提交任何私有 IP、个人域名、密钥、数据库文件（`data/`）或本地签名文件（`*.keystore`）；
- 新增接口或前端能力请补充对应的自动化测试并同步更新文档。
