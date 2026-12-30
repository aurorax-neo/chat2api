# chat2api

把 ChatGPT Web 及外部插件上游统一转换为标准 OpenAI **Responses API** 与兼容 **Chat Completions API** 的多租户 AI 网关与管理平台。

- **管理体系与 Codex2API Studio 控制台**：业务能力对标 [Wei-Shaw/sub2api](https://github.com/Wei-Shaw/sub2api)，前端界面对标 [codex2api](https://github.com/james-6-23/codex2api) Studio 风格（8 套预设配色主题 + 明暗/跟随系统模式、全局命令面板 `⌘K` / `Ctrl+K`、1080p 宽屏与移动端自适应底部导航）。完整覆盖多用户体系、邮箱 + 密码 JWT 认证与轮换刷新令牌、账号分组（含独占与订阅制分组）、多对多上游账号池、结构化代理管理与账号绑定、API Key 精细限额/IP 黑白名单、卡密/邀请码/注册优惠码、实时看板与用量分析、渠道巡检、请求侧审核与审计日志。
- **CPA 插件化多平台架构**：参考 [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) 以标准 OpenAI Responses API（`openai-response`）为中心规范格式构建双向转换层（`app/translator`）与动态插件宿主（`pkg/pluginsdk` + `app/pluginhost`）。内置开箱即用的 `chatgpt` 平台引擎，并支持在后台 **「平台插件中心（`/admin/plugins`）」** 通过上传 `.zip` 包、URL 直链、CPA 插件商店（`registry.json`）或远程 HTTP 服务即插即用接入外部平台（随仓提供官方参考插件 `plugins/openai-compat`），**无需修改或重新编译核心代码**。
- **嵌入式单二进制部署**：内置 Vue 3 + TypeScript + Tailwind CSS 单页控制台，构建产物通过 Go `embed` 打入单一静态二进制，开箱即用。

---

## 核心特性

### 1. AI 网关能力（`/v1/*`）

- **`POST /v1/responses`（推荐标准格式）**：完整兼容 OpenAI Responses API 文本/多模态图像（PNG/JPEG/GIF/WebP）/流式/工具调用/思考摘要链路，输出 `response.created`、`response.in_progress`、`output_item.added`、`content_part.added`、`output_text.delta`、`function_call_arguments.*`、`response.reasoning_summary_*`、`response.completed` / `response.incomplete` / `response.failed` 等标准事件。
- **`POST /v1/chat/completions`（兼容格式）**：经 CPA 风格转换器与 `openai-response` 规范层双向转换，支持普通 JSON、SSE 流式、`stream_options.include_usage`、`stop`、`metadata`、Function Calling（`tools`/`tool_choice` 及旧版 `functions`/`function_call`）与自动续写。
- **`POST /v1/images/generations` & `/v1/images/edits`**：兼容 ChatGPT 生图与图片编辑链路（跨平台隔离保护，非生图插件平台明确返回不支持）。
- **`GET /v1/models` & `GET /v1/models/catalog`**：按调用方所属分组隔离拉取并缓存上游模型列表（过滤内部/工作模式模型），并提供 Codex CLI 所需的 `model_catalog_url` 模型元数据目录。
- **流式引用、超长上下文保护与透明会话续接**：
  - 自动将 ChatGPT 正文私有区引用标记实时还原为可读 Markdown 链接，并按消息槽独立管理 `commentary` / `analysis` / 正文通道。
  - 上游返回 HTTP `413` 或流内消息过长错误时，服务端按多级预算自动压缩历史并重试/无感拼接重试流。
  - 支持基于 SQLite `conversation_affinity` 的自动会话亲和（服务重启持久化、多租户作用域隔离与账号固定）、显式 `conversation_id` / `message_id` 以及 `previous_response_id` / `prompt_cache_key` 续聊。
- **不强制模型映射**：`model` 参数默认透传给上游（受分组模型白名单约束），未传时默认 `auto`。

### 2. CPA 外部平台插件系统（`/admin/plugins`）

- **零核心改动即插即用**：通过零外部依赖 SDK [pkg/pluginsdk](pkg/pluginsdk) 与宿主管理器 [app/pluginhost](app/pluginhost) 实现子进程隔离（本地回环握手、环境变量白名单隔离、每插件生命周期互斥锁、崩溃自动重启与实时日志查看）及远程 HTTP 插件接入。
- **4 种安装途径**：后台「系统 → 平台插件」支持本地上传 `.zip` 插件包、从 URL 下载安装（支持 SHA-256 校验）、对接兼容 CPA 规范的 `registry.json` 插件商店一键安装，以及直接登记远程 HTTP 插件服务。
- **动态配置与凭证表单**：每个插件在 `plugin.json` 声明 `config_schema` 与 `credential_schema`，后台插件配置弹窗与「上游账号」新增/编辑表单自动渲染对应字段并对敏感密钥脱敏保护。
- **官方参考插件 `openai-compat`**：位于 [plugins/openai-compat](plugins/openai-compat)，同时支持上游 `chat_completions` 与原生 `responses` 双协议模式及账号级覆盖，可一键接入 OpenAI、DeepSeek、OpenRouter、vLLM、Ollama、LiteLLM 等任意 OpenAI 兼容上游。

### 3. 上游账号池、Session 导入与代理绑定

- **多分组归属（M:N）与多平台优先级并发调度**：单个账号可同时绑定同平台多个分组；按 `priority` 升序分桶、同优先级按最少活跃并发（`concurrency` 槽位）轮询调度，支持未开流前 1 次自动故障转移、限流冷却自动恢复与一键清错。
- **一键导入 `chatgpt.com/api/auth/session` JSON**：支持粘贴或上传 `/api/auth/session` 完整 JSON（单条、JSON 数组、NDJSON 按行批量及 Codex CLI `auth.json`），自动解析 `accessToken`、`sessionToken`、`refreshToken`、`account.id`、`planType`、`structure`、`email`、`exp` 与 `statsigContext.deviceId` / `locale`，支持按 `account_id` / `email` 自动去重更新。
- **同源 Cookie 隔离、浏览器一致测活与自动续期**：
  - 按 `StoreAccountID | DeviceID | ProxyURL` 独立分桶并严格限定同源域名维护 Cookie Jar（不向第三方 Blob 外泄 Cookie），测活与业务请求统一使用完整浏览器请求头与分片 `sessionToken` Cookie。
  - 测活遇 `401` 或运行时临近过期时，自动尝试 `refresh_token`（OAuth）或 `session_token`（`/api/auth/session?refresh=true`）续期并按精确账号索引写回 SQLite 与账号池，避免同源多工作区串号。
- **结构化代理池与 Fail-Closed 保护**：支持 `http` / `https` / `socks5` / `socks5h` 代理 CRUD、批量 URL 导入与延迟/出口 IP 测速。账号显式绑定代理后，**若该代理被停用或删除，系统采用 Fail-Closed 策略暂停调度该账号并在测活/续期时明确报错，绝不静默退化为宿主机真实 IP 直连**。

### 4. 多用户、认证、计费与安全加固（对标 Sub2API）

- **纯邮箱 + 密码 JWT 认证体系**：完全对齐 Sub2API，**控制台严禁使用 `sk-...` API Key 登录**；HS256 JWT（含 `token_version` 实时校验）+ 轮换 Refresh Token、公开认证接口 IP 限流、验证码原子冷却与防爆破核销。
- **灵活注册准入控制**：后台独立开关开放注册（默认关闭）、SMTP 邮箱验证码、强制邀请码、注册优惠码、邮箱后缀白名单、自助找回密码门控与 Cloudflare Turnstile 人机校验。
- **原子账务与多维限额**：分组支持 `standard`（按余额 × 分组费率倍率计费）与 `subscription`（分组订阅制日/周/月 USD 限额）、独占分组隔离、RPM 限流与模型白名单；API Key 支持美元/Token 总额度、有效期、5h/24h/7d 滑动窗口限额（含在途并发预占）与 IP/CIDR 黑白名单。
- **纵深安全防护**：共享 [pkg/netguard](pkg/netguard) 统一拦截云元数据、私网/回环、NAT64/6to4/Teredo 等 SSRF 目标与跨站重定向（同时允许管理员显式配置的本地/容器代理网关）；Turnstile / Sentinel SO VM 具备实例级步数与递归深度上限；请求体超限精确返回 `413`；支持可信反代 `TRUSTED_PROXIES` 校验。

---

## 快速开始

### 1. 准备配置文件

服务按环境变量 `ENV` 读取 `conf/app.<ENV>.yaml`（默认 `ENV=dev` → `conf/app.dev.yaml`；Docker 默认 `ENV=prod` → `conf/app.prod.yaml`）。复制模板并按需修改：

```bash
cp conf/app.demo.yaml conf/app.dev.yaml
```

核心 YAML 启动配置（账号、分组、代理、API Key、插件与系统设置统一由 SQLite 管理控制台维护）：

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

前置依赖：Go 1.27+、Node.js 24+（仅修改前端时需要）。

```bash
# 如需重新编译前端 SPA 到 app/webui/dist
cd web/frontend && npm ci && npm run build && cd ../..

# 启动服务（默认读取 conf/app.dev.yaml）
go run ./cmd

# 指定生产配置 conf/app.prod.yaml
ENV=prod go run ./cmd
```

如需本地打包官方 `openai-compat` 外部插件并在后台「平台插件 → 安装外部插件」中上传：

```bash
# 打包当前平台插件（输出到 dist/plugins/）
bash scripts/build-plugin.sh openai-compat

# 交叉编译 Linux 服务器插件包
GOOS=linux GOARCH=amd64 bash scripts/build-plugin.sh openai-compat
```

### 3. Docker / Docker Compose 部署

仓库根目录的 [Dockerfile](Dockerfile) 采用三阶段构建（Node 24 构建 Vue SPA → Go 1.27 静态编译嵌入产物 → 非 root Alpine 运行时 `UID/GID 10001`）：

```bash
# 1. 创建持久化目录并准备生产配置（对应 compose.yaml 的 ENV=prod）
mkdir -p .chat2api/conf .chat2api/logs
cp conf/app.demo.yaml .chat2api/conf/app.prod.yaml

# 2. 容器以非 root 用户 chat2api (10001:10001) 运行，请赋予挂载目录写权限
chown -R 10001:10001 .chat2api/conf .chat2api/logs

# 3. 启动服务（compose.yaml 默认映射宿主机 7846 -> 容器 3040）
docker compose up -d
```

如需本地从源码构建镜像（中国大陆环境可追加 `--build-arg GOPROXY=https://goproxy.cn,direct`）：

```bash
docker build -t chat2api:latest .
```

升级时保留 `conf/`（含 `management.db` 与已安装插件目录 `conf/plugins/`）和 `logs/` 挂载卷即可无损升级。

### 4. Vercel Serverless 无状态网关部署

仓库已内置面向 Vercel 的专用无状态适配（[vercel.json](vercel.json)、[.vercelignore](.vercelignore)、[api/index.go](api/index.go) 与 [app/router/serverless.go](app/router/serverless.go)）：

- **安全收敛与防白嫖**：
  - 自动跳过只读 SQLite 初始化，**关闭 `/api/v1/*` 管理接口（返回 `503`）且不挂载 Vue 登录后台**，避免暴露报错登录页与攻击面。
  - `/v1/*` 采用 **Fail-Closed + 常量时间比对**：未配置 `AUTH_TOKENS` 时默认拒绝全部 `/v1/*` 请求（`401`）；`ALLOW_DIRECT_JWT` 默认关闭，防止外人拿自己的 ChatGPT JWT 蹭用你的 Vercel 节点。
  - 默认下发 `X-Robots-Tag: noindex, nofollow`、`/robots.txt`（`Disallow: /`）及安全响应头；设置 `VERCEL_HIDE_INDEX=true` 可将根路径 `/` 也隐藏为 `404`。
- **开启 Fluid Compute 长流式支持**：[vercel.json](vercel.json) 已启用 `"fluid": true`，适配长推理 SSE 流式响应（Hobby/Pro 默认支持 300s，可在 Vercel 控制台 `Settings → Functions` 按套餐上限调整）。
- **在 Vercel 项目 Settings → Environment Variables 中配置**：
  - `AUTH_TOKENS`（**必填**）：客户端调用 `/v1/*` 所需的私有密钥，多个可用逗号分隔，例如 `sk-your-long-random-secret`。
  - `CHATGPT_ACCOUNTS_JSON` 或 `CHATGPT_ACCOUNTS_JSON_B64`（推荐）：直接填入 `chatgpt.com/api/auth/session` JSON（单条、数组或 NDJSON，支持 `accessToken` / `sessionToken` / `refreshToken` / `account` / `statsigContext` / `proxy` / `puid`），或先压缩成单行 Base64 避免环境变量转义问题：
    ```bash
    # 将 session.json 转为单行 Base64，粘贴到 CHATGPT_ACCOUNTS_JSON_B64
    base64 < session.json | tr -d '\n'
    ```
  - `CHATGPT_ACCESS_TOKENS`（可选）：仅传入原始 ChatGPT Access Token（逗号或换行分隔）。
  - `PROXY`（可选）：上游出站代理 URL（如 `http://user:pass@host:port`）。
  - `VERCEL_HIDE_INDEX`（可选）：设为 `true` 时根路径 `/` 直接返回 `404`（极致隐身）。

> **Vercel 模式限制**：Serverless 为无状态环境，不包含多用户控制台、持久化配额计费、本地子进程插件或后台巡检，且受 Vercel 单次请求体 4.5 MB 上限约束；如需完整管理后台与插件系统，请使用上方的 Docker / 独立二进制部署。

### 5. 获取初始管理员凭据并登录控制台（本地 / Docker）

首次启动时会自动初始化 SQLite 数据库（默认 `conf/management.db`）与默认分组 `default`（`chatgpt` 平台）：

- 默认管理员邮箱：`admin@chat2api.local`（可通过 `CHAT2API_ADMIN_EMAIL` 自定义）
- 默认管理员密码：通过 `CHAT2API_ADMIN_PASSWORD` 指定；未设置时自动生成强随机密码，写入 `conf/admin.credentials.txt`（权限 `0600`）。
- 浏览器访问 `http://<host>:<port>/` 进入登录页，登录后自动跳转 `/admin/dashboard`。

---

## 环境变量说明

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `ENV` | `dev`（Docker 为 `prod`） | 选择配置文件 `conf/app.<ENV>.yaml`（如 `prod` / `test`） |
| `CHAT2API_DATA_PATH` | `conf/management.db` | SQLite 管理数据库文件路径（同级目录自动存放 `plugins/` 与凭据文件） |
| `CHAT2API_ADMIN_EMAIL` | `admin@chat2api.local` | 首次初始化管理员邮箱 |
| `CHAT2API_ADMIN_PASSWORD` | 随机生成 | 首次初始化管理员密码（未设置时写入 `conf/admin.credentials.txt`） |
| `CHAT2API_JWT_SECRET` | 自动持久化生成 | JWT 签名密钥（至少 32 字符；未设置时自动生成并存入 SQLite `settings` 表） |
| `TRUSTED_PROXIES` | `127.0.0.1,::1` | 反向代理可信 IP/CIDR 列表（逗号分隔），用于正确识别客户端真实 IP 与限流 |
| `CHAT2API_ALLOW_PRIVATE_URLS` | `false` | 设为 `true` 时允许出站访问内网/回环目标（例如对接本机 Ollama/vLLM 或内网中转站）；默认关闭以防范 SSRF |
| `MAX_CONTINUE_COUNT` | — | 流式对话被截断时的最大自动续写次数 |
| `CHAT2API_SSE_DEBUG` | `0` | 设为 `1` 时将上游原始 SSE 落盘便于排查（路径可通过 `CHAT2API_SSE_DEBUG_FILE` 指定） |

> Vercel / Serverless 运行时还会额外读取 `AUTH_TOKENS` / `ACCESS_TOKENS`、`CHATGPT_ACCOUNTS_JSON`、`CHATGPT_ACCOUNTS_JSON_B64`、`CHATGPT_ACCESS_TOKENS`、`VERCEL_HIDE_INDEX`、`VERCEL_CONFIG_FILE`、`ACCESS_TOKEN_PREFIX(ES)`、`ALLOW_DIRECT_JWT`、`PROXY`、`CHATGPT_BASE_URL`、`CORS_ALLOWED_ORIGINS`、`LOG_LEVEL`；本地与 Docker 运行以 YAML + SQLite 为准。

---

## 控制台路由与前端开发

前端源码位于 `web/frontend/`（Vue 3 + TypeScript + Vite 6 + Tailwind CSS 3 + Pinia + Vue Router + Chart.js），构建输出到 `app/webui/dist/` 并由 [app/webui/webui.go](app/webui/webui.go) 嵌入 Go 二进制。

- **认证页面**：`/login`、`/register`、`/forgot-password`、`/reset-password`
- **通用页面**：`/theme`（8 套 Studio 主题外观工坊）、`/profile`（个人设置与改密）
- **用户端**：`/dashboard`（个人仪表盘）、`/keys`（API Keys & 接入示例）、`/usage`（用量记录）、`/subscriptions`（我的订阅）、`/redeem`（卡密兑换）
- **管理端**：`/admin/dashboard`（全局看板）、`/admin/users`（用户管理）、`/admin/groups`（账号分组）、`/admin/accounts`（上游账号 & Session JSON 导入）、`/admin/proxies`（代理管理与测速）、`/admin/api-keys`（全站 API Keys 管理与配额编辑）、`/admin/subscriptions`（分组订阅）、`/admin/redeem`（兑换码与优惠码）、`/admin/usage`（全站用量）、`/admin/ops`（巡检/内容审核/审计日志）、`/admin/plugins`（CPA 平台插件中心与商店）、`/admin/settings`（站点/注册安全/配额单价/SMTP/平台概览）

前端开发与校验命令：

```bash
cd web/frontend
npm ci
npm run dev        # 本地开发，/api 与 /v1 代理到 127.0.0.1:3040
npm run typecheck  # vue-tsc 类型检查
node --test scripts/ui-conventions.test.mjs
node --experimental-strip-types --test scripts/themeAndFormat.test.mjs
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
| **管理看板** | `GET /api/v1/admin/dashboard/(stats|realtime|trend|models|groups|health)` |
| **用户管理** | `GET/POST/PUT/DELETE /api/v1/admin/users`、`POST /users/batch-disable`、`POST /users/:id/balance`、`GET /users/:id/(api-keys|usage|subscriptions)` |
| **账号分组** | `GET/POST/PUT/DELETE /api/v1/admin/groups`、`GET /groups/all`、`PUT /groups/sort-order`、`GET /groups/:id/(stats|api-keys)` |
| **上游账号** | `GET/POST/PUT/DELETE /api/v1/admin/accounts`、`POST /accounts/import`（Session JSON 批量导入）、`POST /accounts/batch-(delete|update)`、`POST /accounts/:id/(test|refresh|clear-error|clear-rate-limit|schedulable)` |
| **代理池** | `GET/POST/PUT/DELETE /api/v1/admin/proxies`、`GET /proxies/all`、`POST /proxies/batch`、`POST /proxies/batch-delete`、`POST /proxies/:id/test`、`GET /proxies/:id/accounts` |
| **密钥与订阅** | `GET/POST/PUT/DELETE /api/v1/admin/api-keys`、`POST /api-keys/:id/reset`；`GET /subscriptions`、`POST /subscriptions/assign`、`POST /subscriptions/:id/(extend|reset-quota|revoke|restore)` |
| **兑换码/优惠码** | `GET/DELETE /api/v1/admin/redeem-codes`、`GET /redeem-codes/(stats|export)`、`POST /redeem-codes/(generate|batch-delete)`、`POST /redeem-codes/:id/expire`；`GET/POST/PUT/DELETE /api/v1/admin/promo-codes` |
| **平台插件** | `GET /api/v1/admin/plugins`、`POST /plugins/install/(upload|url|remote)`、`POST /plugins/:id/(enable|disable|reload)`、`PUT /plugins/:id/config`、`GET /plugins/:id/logs`、`DELETE /plugins/:id`、`GET /api/v1/admin/plugin-store`、`POST /plugin-store/:id/install` |
| **运维与设置** | `GET /api/v1/admin/usage(/stats)`、`CRUD /monitors`、`POST /monitors/:id/check`、`CRUD /moderation`、`GET /audit-logs`、`GET/PUT /settings`、`POST /settings/test-smtp`、`GET /settings/platforms` |

---

## AI 网关接口示例（`/v1/*`）

请求鉴权顺序：SQLite 管理的 API Key（`sk-...`，校验启用状态、过期时间、IP 黑白名单、总额度、5h/24h/7d 限额、用户并发与分组 RPM，并将调度限定到绑定分组与平台）→ `access_token_prefix` 直传模式 → 真实 ChatGPT JWT → 兼容旧版 YAML `auth.access_tokens`。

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
    "stream_options": {"include_usage": true},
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

## 多平台插件开发指南（CPA 规范层）

核心接口位于 [pkg/pluginsdk](pkg/pluginsdk)、[app/translator/registry.go](app/translator/registry.go) 与 [app/platform/platform.go](app/platform/platform.go)：

- **规范格式**：所有入站请求（如 `/v1/chat/completions` 的 `openai` 格式）经 `app/translator` 统一转换为 `openai-response`（标准 Responses API）进入内置 `chatgpt` 或外部插件适配器执行，响应与流式事件再反向转换为客户端期望的协议格式。
- **编写外部平台插件步骤**：
  1. 新建插件目录（可参考 [plugins/openai-compat](plugins/openai-compat)），提供 `plugin.json`（声明 `id`、`kind`、`version`、`entrypoint`、`min_host_version`、`capabilities`、`config_schema`、`credential_schema`）；
  2. 引入 `chat2api/pkg/pluginsdk`，实现 `pluginsdk.Plugin`（`Manifest` / `Models` / `TestAccount` / `ExecuteResponses`，可选 `RefreshablePlugin`），在 `main()` 中调用 `pluginsdk.Serve(p)`；
  3. 使用 `scripts/build-plugin.sh <plugin-name>` 打包生成 `.zip`，在后台 `/admin/plugins` 上传或发布到插件商店索引即可热加载生效。

---

## 常见错误排查

- **`401 token_revoked` / `RefreshAccessTokenError`**：说明该 ChatGPT 会话已被 OpenAI 服务端吊销，需在浏览器重新登录 `chatgpt.com` 并重新导出 `/api/auth/session` JSON 导入。**强烈建议**让导入账号绑定的代理出口地区/IP 与登录导出会话时的浏览器出口尽量一致，避免跨区异地切换触发 OpenAI 防盗会话吊销。
- **`bound proxy ... is disabled`**：账号绑定的专属代理已被停用，系统按 Fail-Closed 策略拒绝直连以防暴露宿主机真实 IP。请在「代理管理」重新启用该代理，或在「上游账号」切换绑定代理 / 改为不绑定。
- **`target IP ... is blocked by SSRF policy`**：默认出站 SSRF 策略拦截内网与回环目标地址；如需对接本机 Ollama/vLLM 或内网 API，请在环境变量中设置 `CHAT2API_ALLOW_PRIVATE_URLS=true`。
- **Docker 启动报 SQLite `permission denied` / `unable to open database`**：镜像以非 root 用户 `chat2api`（UID `10001`）运行，请对宿主机挂载目录执行 `chown -R 10001:10001 .chat2api/conf .chat2api/logs` 后重启容器。
- **`401 Incorrect API key`**：确认 `/v1/*` 请求头为 `Authorization: Bearer sk-...` 且对应 API Key 状态为启用、未过期、未命中 IP 限制；若访问 `/api/v1/*` 管理接口，必须使用邮箱登录获取的 JWT（不能传 `sk-...`）。
- **`429` 限流或配额不足**：排查 API Key 额度（总额/5h/24h/7d）、分组 RPM 限流、用户并发上限、余额/订阅窗口用量，或账号池内所有账号是否处于上游限流冷却期。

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
