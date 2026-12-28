# chat2api

把 ChatGPT Web 侧能力转换为标准 OpenAI **Responses API** 与兼容 **Chat Completions API** 的多租户 AI 网关与管理平台。

- **管理体系与前端控制台**：对标 [Wei-Shaw/sub2api](https://github.com/Wei-Shaw/sub2api) 实现完整的多用户体系、邮箱 + 密码 JWT 认证与轮换刷新令牌、账号分组（含独占与订阅制分组）、多对多上游账号池、结构化代理管理与账号绑定、API Key 精细限额/IP 黑白名单、卡密/邀请码/注册优惠码、实时看板与用量分析、渠道巡检、请求侧审核与审计日志。
- **API 协议与多平台架构**：参考 [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) 以标准 OpenAI Responses API（`openai-response`）为中心规范格式构建双向转换层（`app/translator`）与平台适配层（`app/platform`）；当前内置启用 `chatgpt` 平台，同时为 `openai` / `anthropic` / `gemini` 预留清晰扩展口子。
- **嵌入式前端**：内置 Vue 3 + TypeScript + Tailwind CSS 单页控制台，编译后通过 Go `embed` 打入单一二进制，开箱即用。

---

## 核心特性

### 1. AI 网关能力（`/v1/*`）

- **`POST /v1/responses`（推荐标准格式）**：兼容 OpenAI Responses API 文本/流式/工具调用/思考摘要链路，完整输出 `response.created`、`response.in_progress`、`output_item.added`、`output_text.delta`、`function_call_arguments.*`、`response.reasoning_summary_*`、`response.completed` 等标准事件。
- **`POST /v1/chat/completions`（兼容格式）**：经 CPA 风格转换器与 `openai-response` 规范层双向转换，支持普通 JSON、SSE 流式、Function Calling（`tools`/`tool_choice` 及旧版 `functions`/`function_call`）与自动续写。
- **`POST /v1/images/generations` & `/v1/images/edits`**：兼容生图与图片编辑链路。
- **`GET /v1/models` & `GET /v1/models/catalog`**：动态拉取并缓存上游 `/backend-api/models` 可用对话模型（过滤内部/工作模式模型，缓存 5 分钟，失败回退静态列表），并提供 Codex CLI 所需的 `model_catalog_url` 模型元数据目录（优先使用上游 `max_tokens` 作为 `context_window`）。
- **流式引用与超长上下文保护**：
  - 自动将 ChatGPT 正文私有区引用标记实时还原为可读 Markdown 链接。
  - 上游返回 `413` 消息过长错误时，服务端按多级预算自动压缩历史消息并重试（必要时重建新会话携带压缩历史），避免中断客户端或 Codex 当前轮对话。
- **透明会话续接（支持重启持久化）**：
  1. **自动会话亲和（SQLite 持久化）**：标准 OpenAI 客户端回传完整 `messages` / `input` 时，按首条用户消息 + 历史前缀指纹自动复用上游 `conversation_id` 并持久化到 SQLite `conversation_affinity` 表，服务重启后依然无缝续聊，每轮只发送增量消息；历史分叉自动回退新会话。
  2. **显式会话续接**：响应携带 `conversation_id` 与 `message_id`，下轮可直接续接。
  3. **Responses 续聊**：支持标准 `previous_response_id`、`prompt_cache_key` 线程级亲和以及 `function_call` / `function_call_output` 工具回填。
- **不强制模型映射**：`model` 参数默认透传给上游（受分组模型白名单约束），未传时默认 `auto`。

### 2. 上游账号池、Session 导入与代理绑定

- **多分组归属（M:N）与优先级并发调度**：单个 ChatGPT 账号可同时绑定多个账号分组；按 `priority` 升序分桶、同优先级按最少活跃并发（`concurrency` 槽位）轮询调度，支持限流冷却自动恢复与故障一键清理。
- **一键导入 `chatgpt.com/api/auth/session` JSON**：支持直接粘贴或上传浏览器访问 `https://chatgpt.com/api/auth/session` 返回的完整 JSON（支持单条、JSON 数组、NDJSON 按行批量以及 Codex CLI `auth.json`），自动解析 `accessToken`、`sessionToken`、`refreshToken`、`account.id`、`planType`、`structure`、`email`、`exp` 以及 `statsigContext.deviceId` / `locale` / `country` / `ip`，并支持按 `account_id` / `email` 自动去重更新。
- **账号级 Cookie 保持、浏览器一致测活与自动续期**：
  - 按 `device_id` 维护跨请求共享 Cookie Jar（持久化上游 `__cf_bm` 等 Cookie），测活与业务请求统一使用完整 Chrome 请求头、原会话 `oai-did` 与分片 `sessionToken` Cookie，探测只读端点 `/backend-api/models` 并解析 OpenAI 结构化错误码（如 `token_revoked` / `token_expired`）。
  - 测活遇 `401` 或运行时临近过期时，自动使用 `refresh_token`（OAuth）或 `session_token`（`/api/auth/session?refresh=true`，兼容 NextAuth `.0/.1` 分片 Cookie，并显式检测 `RefreshAccessTokenError`）尝试续期并写回 SQLite。
- **结构化代理池与账号绑定**：支持 `http` / `https` / `socks5` / `socks5h` 代理 CRUD、批量 URL 导入、出口 IP/国家/延迟测速，账号可绑定专属代理（优先级：`账号绑定代理 > 全局 YAML proxy > 直连`），支持批量绑定/解绑。

### 3. 多用户、认证与计费管理（对标 Sub2API）

- **纯邮箱 + 密码 JWT 认证体系**：登录/注册/找回密码完全对齐 Sub2API，**控制台严禁使用 `sk-...` API Key 登录**；Access Token（HS256 JWT，带 `token_version` 实时校验）+ 轮换 Refresh Token，支持改密/禁用即时踢下线与公开认证接口 IP 限流。
- **灵活注册准入控制**：后台可独立开关开放注册（默认关闭）、SMTP 邮箱验证码、强制注册邀请码（`invitation` 类型兑换码）、注册赠送优惠码、邮箱后缀白名单与 Cloudflare Turnstile 人机校验。
- **用户、分组与 API Key 精细管控**：
  - 分组支持 `standard`（按余额 × 费率倍率计费）与 `subscription`（分组订阅制，支持日/周/月 USD 限额）、独占分组隔离（`is_exclusive`）、RPM 限流与模型白名单（`model_allowlist`）。
  - API Key 强制绑定可用分组，支持美元总额度、Token 总额度、有效期、5h / 24h / 7d 滑动窗口限额与 IP/CIDR 黑白名单。
  - 默认单价为 `0` 时处于内部/团队免计费统计模式（记录全部 Token 与延迟，不拦截零余额）；配置非零单价后立即启用余额扣费与零余额拦截（管理员豁免）。
- **卡密、订阅与运维审计**：支持批量生成余额/订阅/并发/邀请兑换码并导出 CSV、注册优惠码、分组订阅分配/延期/重置/撤销恢复、全站与个人仪表盘趋势图表、渠道定时巡检、请求侧内容审核（`block` / `mask` / `flag`，不阻塞 SSE 流式输出）及管理员写操作审计日志。

---

## 快速开始

### 1. 准备配置文件

服务按环境变量 `ENV` 读取 `conf/app.<ENV>.yaml`（默认 `ENV=dev` → `conf/app.dev.yaml`）。复制模板并按需修改：

```bash
cp conf/app.demo.yaml conf/app.dev.yaml
```

核心 YAML 启动配置（账号、分组、代理、API Key 等业务数据统一由 SQLite 管理控制台维护，YAML 仅保留服务基础启动项及首次启动的旧配置迁移源）：

```yaml
log_level: info
log_path: logs
log_file: app.log
bind: 0.0.0.0
port: 3040

auth:
  # 首次启动且 SQLite 无 API Key 时会自动导入为管理员名下密钥
  access_tokens: []
  # 可选：直传真实上游 access_token 的私有前缀，默认 [] 关闭
  access_token_prefix: []

# 可选全局默认代理（账号单独绑定的代理优先级更高）
proxy: http://127.0.0.1:7890
chatgpt_base_url: https://chatgpt.com
```

### 2. 本地源码运行

前置依赖：Go 1.27+、Node.js 22+/24+（仅修改前端时需要）。

```bash
# 如需重新编译前端 SPA 到 app/webui/dist
cd web/frontend && npm ci && npm run build && cd ../..

# 启动服务（默认读取 conf/app.dev.yaml）
go run ./cmd

# 指定生产配置 conf/app.prod.yaml
ENV=prod go run ./cmd
```

### 3. Docker / Docker Compose 部署

仓库根目录的 [Dockerfile](Dockerfile) 采用三阶段构建（Node 构建 Vue SPA → Go 静态编译嵌入产物 → 精简 Alpine 运行时）：

```bash
# 本地构建镜像
docker build -t chat2api:latest .

# 或使用 Docker Compose（默认映射宿主机 7846 -> 容器 3040）
mkdir -p .chat2api/conf .chat2api/logs
cp conf/app.demo.yaml .chat2api/conf/app.dev.yaml
docker compose up -d
```

如需在容器中读取 `app.prod.yaml`，在 `compose.yaml` 中设置 `ENV=prod` 并将配置文件放到 `.chat2api/conf/app.prod.yaml`。升级时只需保留 `conf/`（含 `management.db`）和 `logs/` 挂载卷即可无损升级。

### 4. 获取初始管理员凭据并登录控制台

首次启动时会自动初始化 SQLite 数据库（默认 `conf/management.db`）与默认分组 `default`（`chatgpt` 平台）：

- 默认管理员邮箱：`admin@chat2api.local`（可通过 `CHAT2API_ADMIN_EMAIL` 自定义）
- 默认管理员密码：通过 `CHAT2API_ADMIN_PASSWORD` 指定；未设置时自动生成强随机密码，打印到启动日志并写入 `conf/admin.credentials.txt`（权限 `0600`）。
- 浏览器访问 `http://<host>:<port>/` 即可进入登录页，登录后自动跳转 `/admin/dashboard`。

---

## 环境变量说明

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `ENV` | `dev` | 选择配置文件 `conf/app.<ENV>.yaml`（如 `prod` / `test`） |
| `CHAT2API_DATA_PATH` | `conf/management.db` | SQLite 管理数据库文件路径（首次启动若存在旧版 `management.json` 会自动迁移） |
| `CHAT2API_ADMIN_EMAIL` | `admin@chat2api.local` | 首次初始化管理员邮箱 |
| `CHAT2API_ADMIN_PASSWORD` | 随机生成 | 首次初始化管理员密码（未设置时写入 `conf/admin.credentials.txt`） |
| `CHAT2API_JWT_SECRET` | 自动持久化生成 | JWT 签名密钥（至少 32 字符；未设置时自动生成并存入 SQLite `settings` 表） |
| `MAX_CONTINUE_COUNT` | — | 流式对话被截断时的最大自动续写次数 |
| `CHAT2API_SSE_DEBUG` | `0` | 设为 `1` 时将上游原始 SSE 落盘便于排查（路径可通过 `CHAT2API_SSE_DEBUG_FILE` 指定） |

> Vercel / Serverless 运行时还会额外读取 `VERCEL_CONFIG_FILE`、`AUTH_TOKENS` / `ACCESS_TOKENS`、`ACCESS_TOKEN_PREFIX(ES)`、`CHATGPT_ACCESS_TOKENS`、`PROXY`、`CHATGPT_BASE_URL`、`LOG_LEVEL`；本地与 Docker 运行以 YAML + SQLite 为准。

---

## 控制台路由与前端开发

前端源码位于 `web/frontend/`（Vue 3 + TypeScript + Vite 6 + Tailwind CSS 3 + Pinia + Vue Router + Chart.js），构建输出到 `app/webui/dist/` 并由 [app/webui/webui.go](app/webui/webui.go) 嵌入 Go 二进制。

- **认证页面**：`/login`、`/register`、`/forgot-password`、`/reset-password`
- **用户端**：`/dashboard`（个人仪表盘）、`/keys`（API Keys & 接入示例）、`/usage`（用量记录）、`/subscriptions`（我的订阅）、`/redeem`（卡密兑换）、`/profile`（个人设置与改密）
- **管理端**：`/admin/dashboard`（全局看板）、`/admin/users`（用户管理）、`/admin/groups`（账号分组）、`/admin/accounts`（上游账号 & Session JSON 导入）、`/admin/proxies`（代理管理与测速）、`/admin/api-keys`（全站 API Keys）、`/admin/subscriptions`（分组订阅）、`/admin/redeem`（兑换码与优惠码）、`/admin/usage`（全站用量）、`/admin/ops`（巡检/内容审核/审计日志）、`/admin/settings`（站点/注册安全/配额单价/SMTP/平台）

前端开发命令：

```bash
cd web/frontend
npm ci
npm run dev        # 本地开发，/api 与 /v1 代理到 127.0.0.1:3040
npm run typecheck  # vue-tsc 类型检查
npm run build      # 编译输出到 app/webui/dist
```

---

## 管理 API 概览（`/api/v1/*`）

所有管理 API 统一返回 `{ "code": 0, "data": ..., "message": "success" }`，认证头使用 `Authorization: Bearer <JWT>`（拒绝 `sk-...` 网关密钥）。

| 分组 | 主要端点 |
| --- | --- |
| **公共与健康** | `GET /health`、`GET /ping`、`GET /setup/status`、`GET /api/v1/settings/public` |
| **认证与注册** | `POST /api/v1/auth/login`、`/register`、`/refresh`、`/logout`、`/send-verify-code`、`/validate-promo-code`、`/validate-invitation-code`、`/forgot-password`、`/reset-password`、`GET /api/v1/auth/me` |
| **用户自助** | `GET/PUT /api/v1/user/profile`、`PUT /api/v1/user/password`、`GET/POST/PUT/DELETE /api/v1/keys`、`GET /api/v1/groups/available`、`GET /api/v1/usage(/stats|/dashboard/*)`、`GET /api/v1/subscriptions(/active|/summary)`、`POST /api/v1/redeem`、`GET /api/v1/redeem/history` |
| **管理看板** | `GET /api/v1/admin/dashboard/(stats|realtime|trend|models|groups)` |
| **用户管理** | `GET/POST/PUT/DELETE /api/v1/admin/users`、`POST /users/batch-disable`、`POST /users/:id/balance`、`GET /users/:id/(api-keys|usage|subscriptions)` |
| **账号分组** | `GET/POST/PUT/DELETE /api/v1/admin/groups`、`GET /groups/all`、`PUT /groups/sort-order`、`GET /groups/:id/(stats|api-keys)` |
| **上游账号** | `GET/POST/PUT/DELETE /api/v1/admin/accounts`、`POST /accounts/import`（Session JSON 批量导入）、`POST /accounts/batch-(delete|update)`、`POST /accounts/:id/(test|refresh|clear-error|clear-rate-limit|schedulable)` |
| **代理池** | `GET/POST/PUT/DELETE /api/v1/admin/proxies`、`GET /proxies/all`、`POST /proxies/batch`、`POST /proxies/batch-delete`、`POST /proxies/:id/test`、`GET /proxies/:id/accounts` |
| **密钥与订阅** | `GET/POST/PUT/DELETE /api/v1/admin/api-keys`、`POST /api-keys/:id/reset`；`GET /subscriptions`、`POST /subscriptions/assign`、`POST /subscriptions/:id/(extend|reset-quota|revoke|restore)` |
| **兑换码/优惠码** | `GET/DELETE /api/v1/admin/redeem-codes`、`GET /redeem-codes/(stats|export)`、`POST /redeem-codes/(generate|batch-delete)`、`POST /redeem-codes/:id/expire`；`GET/POST/PUT/DELETE /api/v1/admin/promo-codes` |
| **运维与设置** | `GET /api/v1/admin/usage(/stats)`、`CRUD /monitors`、`POST /monitors/:id/check`、`CRUD /moderation`、`GET /audit-logs`、`GET/PUT /settings`、`POST /settings/test-smtp`、`GET /settings/platforms` |

---

## AI 网关接口示例（`/v1/*`）

请求鉴权顺序：SQLite 管理的 API Key（`sk-...`，校验启用状态、过期时间、IP 黑白名单、总额度、5h/24h/7d 限额、用户并发与分组 RPM，并将调度限定到绑定分组）→ `access_token_prefix` 直传模式 → 真实 ChatGPT JWT → 兼容旧版 YAML `auth.access_tokens`。

### 1. Responses API（推荐标准格式）

```bash
curl http://127.0.0.1:3040/v1/responses \
  -H 'Authorization: Bearer sk-your-api-key' \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "auto",
    "instructions": "用中文简洁回答",
    "input": "你好，介绍一下你自己",
    "stream": true
  }'
```

### 2. Chat Completions API（含流式与 Function Calling）

```bash
curl -N http://127.0.0.1:3040/v1/chat/completions \
  -H 'Authorization: Bearer sk-your-api-key' \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "auto",
    "stream": true,
    "messages": [{"role": "user", "content": "查一下杭州天气"}],
    "tools": [{
      "type": "function",
      "function": {
        "name": "get_weather",
        "description": "查询指定城市天气",
        "parameters": {
          "type": "object",
          "properties": {"city": {"type": "string"}},
          "required": ["city"]
        }
      }
    }],
    "tool_choice": "auto"
  }'
```

> `role=tool` 回填结果时须携带 `tool_call_id` 且历史中包含对应的 `assistant.tool_calls`；旧版 `functions` / `function_call` 参数会自动转换为 `tools` / `tool_choice`。

### 3. Codex CLI 接入示例

`chat2api` 的 `/v1/responses` 已针对 Codex CLI（`wire_api = "responses"`）完成适配（含标准事件流、思考强度映射、`prompt_cache_key` 线程级亲和与上下文压缩透传）：

```toml
model_provider = "chat2api"
model = "auto"
model_reasoning_effort = "high"   # none / minimal / low / medium / high / xhigh / max
model_reasoning_summary = "auto"

[model_providers.chat2api]
name = "chat2api"
wire_api = "responses"
requires_openai_auth = false
base_url = "http://127.0.0.1:3040/v1"
model_catalog_url = "http://127.0.0.1:3040/v1/models/catalog"
experimental_bearer_token = "sk-your-api-key"
```

---

## 多平台扩展架构（CPA 规范层）

核心接口位于 [app/translator/registry.go](app/translator/registry.go) 与 [app/platform/platform.go](app/platform/platform.go)：

- **规范格式**：所有入站请求（如 `/v1/chat/completions` 的 `openai` 格式）经 `app/translator` 统一转换为 `openai-response`（标准 Responses API）进入平台适配器执行，响应与流式事件再反向转换为客户端期望的协议格式。
- **当前启用状态**：运行时仅启用内置的 `chatgpt` 适配器（[app/platform/chatgpt/adapter.go](app/platform/chatgpt/adapter.go)），未启用平台不会暴露在前端下拉选项中，调用未启用平台分组会明确返回未启用错误。
- **扩展新平台步骤**：
  1. 在 `app/translator/<platform>/responses` 注册 `FormatOpenAIResponse <-> Format<Platform>` 转换器；
  2. 实现 `platform.Adapter`（`ExecuteResponses` + `Models`）；
  3. 调用 `platform.RegisterAdapter(...)` 注册后即可在分组与账号管理中自动生效。

---

## 常见错误排查

- **`401 token_revoked` / `RefreshAccessTokenError`**：说明该 ChatGPT 会话已被 OpenAI 服务端吊销，需在浏览器重新登录 `chatgpt.com` 并重新导出 `/api/auth/session` JSON 导入。**强烈建议**让导入账号绑定的代理出口地区/IP 与登录导出会话时的浏览器出口尽量一致，避免跨区异地切换触发 OpenAI 防盗会话吊销。
- **`401 Incorrect API key`**：确认 `/v1/*` 请求头为 `Authorization: Bearer sk-...` 且对应 API Key 状态为启用、未过期、未命中 IP 限制；若访问 `/api/v1/*` 管理接口，必须使用邮箱登录获取的 JWT（不能传 `sk-...`）。
- **`429` 限流或配额不足**：排查 API Key 额度（总额/5h/24h/7d）、分组 RPM 限流、用户并发上限、余额/订阅窗口用量，或账号池内所有账号是否处于上游限流冷却期。
- **`turnstile token is required` / 上游风控**：检查账号绑定的代理 IP 质量（优先洁净/住宅代理）与连通性，可在「代理管理」点击「测速」确认出口 IP 与延迟。
- **Team / Plus 账号问题**：通过「导入 Session JSON」会自动识别 `workspace`/`team` 的 `Chatgpt-Account-Id` 以及 `statsigContext.deviceId`；手动添加时按需填写 `Team User ID`（仅工作区/Team 账号）与 `_puid` Cookie。

---

## 参考项目

- [Wei-Shaw/sub2api](https://github.com/Wei-Shaw/sub2api)
- [router-for-me/CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)
- [aurora-develop/aurora](https://github.com/aurora-develop/aurora)

## Powered By

- codex
- [aurorax-neo](https://github.com/aurorax-neo)

## Friend Links

- [linux.do](https://linux.do/)
- [xiaozhou26](https://github.com/xiaozhou26)

## Sponsor

<a href="https://edgeone.ai/?from=github"><img width="200" src="https://edgeone.ai/media/34fe3a45-492d-4ea4-ae5d-ea1087ca7b4b.png"></a>

CDN acceleration and security protection for this project are sponsored by Tencent EdgeOne.

## Star History

[![Star History Chart](https://api.star-history.com/svg?repos=aurorax-neo/chat2api&type=Date)](https://star-history.com/#aurorax-neo/chat2api&Date)
