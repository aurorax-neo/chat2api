# chat2api

秽土转生 `free-gpt3.5-2api` -> `chat2api`.

把 ChatGPT Web 侧能力转换为兼容 OpenAI 风格的 HTTP API。

## 支持能力

- `POST /v1/chat/completions`：兼容 Chat Completions，请求支持普通 JSON 与 stream。
- `POST /v1/responses`：兼容 Responses API 文本链路，请求支持普通 JSON 与 stream。
- Responses 流会先发 `response.created` 和 `response.in_progress`，再推 `output_item.added` / `delta` / `completed`，更适合 CLI / Codex 这类依赖状态事件的客户端。
- Function Calling：兼容 OpenAI `tools`/`tool_choice`、旧版 `functions`/`function_call`，支持多工具调用、工具结果回填与流式 tool calls。
- `GET /v1/accTokens`：查看配置账号池可用数量。
- 本地 `sk-` auth key：使用配置文件中的 `chatgpts` 账号池请求上游。
- 可选私有前缀直传 access token：配置 `auth.access_token_prefix` 后，可跳过账号池直接请求上游；未配置时默认关闭。

说明：当前版本不再做模型映射，`model` 会直接传给上游；请求中未传 `model` 时默认使用 `auto`。

## 上下文 / 会话续接

chat2api 支持三种续聊方式，默认对标准 OpenAI 客户端透明可用：

1. **自动会话亲和（标准 OpenAI 客户端，默认生效）**：客户端只回传完整 `messages` / `input` 历史、不传任何会话字段时，服务按首条用户消息 + 历史前缀指纹匹配已有上游会话，命中后在原 `conversation_id` 上续聊，**只发送本轮新增消息**，不再每轮新建 ChatGPT 会话；历史被编辑/分叉时自动回退为新会话。
2. **显式会话续接**：`/v1/chat/completions` 响应返回 `conversation_id` 与 `message_id`；下一轮只传 `conversation_id`（可省略 `parent_message_id`，服务会自动补齐上一轮 assistant 的 `message_id`）加新消息即可。
3. **Responses API 续聊**：`/v1/responses` 响应包含 `conversation_id` / `message_id`，请求支持 `previous_response_id`（标准字段）或 `conversation_id` + `parent_message_id`；`input` 支持 `user` / `assistant` / `system` / `developer` 消息以及 `function_call`、`function_call_output` 工具回填条目。

上游 `/backend-api/f/conversation` 的会话状态保存在服务账号侧，续聊只需要新增消息（工具结果回填也按此处理）。会话映射与 `previous_response_id` 映射默认缓存 24 小时。

### Codex CLI 适配

chat2api 的 `/v1/responses` 已按 Codex CLI（`wire_api = "responses"`）适配：

- Responses 事件流（`response.created` / `output_item.added` / `output_text.delta` / `function_call_arguments.*` / `response.completed`），`output_item.added` 的 message item 始终带 `content: []`，`function_call` item 始终带 `call_id` / `name` / `arguments`；
- `input` 支持 `function_call`、`function_call_output` 条目，并针对 Codex 的 `prompt_cache_key` 做线程级会话亲和（同一线程复用上游 `conversation_id`，不因 `<environment_context>` 等合成消息串会话）；
- 请求头/请求体对齐 2026-12 chatgpt.com Codex WebView 抓包（Chrome 158、Codex Browser 标记、oai-client-session、`turn_attribution` / `browser_context` / `is_do_not_remember` 等），新增 `/backend-api/conversation/init` 调用；
- `reasoning.effort`（medium 及以上）或思考模型名会映射为 `model=auto` + `system_hints:["reason"]`。

Codex CLI 配置示例（带模型目录 / 上下文压缩 / 思考强度）：

```toml
model_provider = "chat2api"
model = "auto"
model_reasoning_effort = "high"   # none/minimal/low/medium/high/xhigh/max 均可
model_reasoning_summary = "auto"

[model_providers.chat2api]
name = "chat2api"
wire_api = "responses"
requires_openai_auth = false
base_url = "http://127.0.0.1:3040/v1"
model_catalog_url = "http://127.0.0.1:3040/v1/models/catalog"
experimental_bearer_token = "sk-your-local-key"
```

- 模型列表：`GET /v1/models` 返回上游 `/backend-api/models` 的可用对话模型（过滤工作模式 / 内部模型，缓存 5 分钟，失败回退静态列表）；`GET /v1/models/catalog` 返回 Codex CLI `model_catalog_url` 所需的 ModelInfo 目录（含 `context_window` / `supported_reasoning_levels` / `default_reasoning_summary` 等），配置后不再出现 `Model metadata not found` 警告。
- 上下文压缩：Codex 的本地压缩（`context compacted`）会发送一条普通 `/v1/responses` 请求（`tools` 为空、末尾带 "You are performing a CONTEXT CHECKPOINT COMPACTION..."），压缩后的历史作为普通 user 消息回传；chat2api 直接透传处理，无需额外端点。输入中的 `compaction` / `reasoning` / `web_search_call` 等非消息 item 会被安全跳过。
- 思考强度：`reasoning.effort` 为 `medium/extended/high/xhigh/max` 或思考模型名时，上游请求映射为 `model=auto` + `system_hints:["reason"]` 开启思考；`none/minimal/low` 保持普通模式。响应侧会把上游思考内容以 `reasoning` output item + `response.reasoning_summary_part.added` / `response.reasoning_summary_text.delta` / `...done` 事件输出给 Codex，并支持响应 `usage` 中的 reasoning tokens 统计。

## 配置

服务读取 `conf/app.<ENV>.yaml`，`ENV` 默认为 `dev`，因此本地默认读取 `conf/app.dev.yaml`。

仓库提供了配置模板 `conf/app.demo.yaml`。本地运行时可以复制为 `conf/app.dev.yaml`；Docker Compose 运行时可以复制为 `.chat2api/conf/app.dev.yaml`，因为 compose 会把 `.chat2api/conf` 映射到容器内的 `/app/conf`。

当前版本的业务配置以 YAML 文件为准，环境变量只用于选择配置文件：

| 环境变量 | 默认值 | 作用 |
| --- | --- | --- |
| `ENV` | `dev` | 决定读取哪个配置文件，例如 `ENV=prod` 会读取 `conf/app.prod.yaml`。 |

常见配置文件对应关系：

| 启动方式 | 读取文件 |
| --- | --- |
| `go run ./cmd` | `conf/app.dev.yaml` |
| `ENV=test go run ./cmd` | `conf/app.test.yaml` |
| `ENV=prod go run ./cmd` | `conf/app.prod.yaml` |

```yaml
log_level: debug
log_path: logs
log_file: app.dev.log
bind: 127.0.0.1
port: 3040

auth:
  access_tokens:
    - sk-your-local-key
  # 默认关闭直传真实 access token。
  # 如需启用，请配置私有且难猜的前缀，例如：
  # access_token_prefix:
  #   - your-private-prefix-
  access_token_prefix: []

proxy: http://127.0.0.1:7890
chatgpt_base_url: https://chatgpt.com

chatgpts:
  - id_token: optional_id_token
    access_token: real_access_token
    refresh_token: optional_refresh_token
    # Team 工作区：自动注入 Header Chatgpt-Account-Id
    account_id: optional_team_or_account_id
    # 可选别名；非空时优先于 account_id
    team_user_id: ""
    # Plus/Team 账号 cookie：自动注入 _puid
    puid: optional_puid_cookie
    last_refresh: ""
    email: optional_email
    type: codex
    expired: ""
    proxy: ""
```

关键规则：

- `auth.access_tokens` 保存裸 token，不要写 `Bearer`；请求时仍使用标准的 `Authorization: Bearer <token>`。
- `auth.access_token_prefix` 配置直传真实 access token 的前缀；默认空列表会关闭直传模式。启用后，请求头里的 `Bearer <prefix><real_access_token>` 会跳过账号池，并把去掉 `<prefix>` 后的真实 access token 传给上游。前缀务必使用私有且难猜的值。
- 如果 `auth.access_tokens` 为空，服务启动时会随机生成一个 `sk-` token，写回配置文件，并在日志中打印 `current auth: ...`。
- `chatgpts` 是账号池配置，每个账号只有 `access_token` 是必要配置；其余字段可选。
- `chatgpts[].access_token` 是账号池的真实上游 access token。通过本地 `sk-` key 请求时会从这里选择账号。
- `chatgpts[].refresh_token` 用于自动续期：服务加载配置时会解析 `access_token` 的 JWT `exp` 作为真实过期时间；到期前 1 小时或上游返回 401 时会调用 `https://auth.openai.com/oauth/token` 刷新，并把新的 `access_token` / `refresh_token` / `id_token` / `last_refresh` / `expired` 写回当前配置文件（serverless 环境仅更新内存账号池）。
- `chatgpts[].account_id` / `chatgpts[].team_user_id`：Team 工作区 ID，请求上游时自动注入 `Chatgpt-Account-Id`。`team_user_id` 非空时优先。
- `chatgpts[].puid`：Plus/Team 的 `_puid` 值，请求上游时自动注入 cookie `_puid`。
- 代理优先级为账号代理优先：`chatgpts[].proxy` 不为空时使用账号代理；为空时回退到全局 `proxy`。
- `chatgpt_base_url` 为空时默认使用 `https://chatgpt.com`。

## 运行

本地运行：

```bash
go run ./cmd
```

## 管理控制台（多用户 / 账号分组 / API Key / 代理 / 账号）

参考 Sub2API 的管理模型，服务内置了一套 **SQLite** 持久化管理存储（默认 `conf/management.db`，可用 `CHAT2API_DATA_PATH` 指定），首次启动自动建表并初始化：

- 默认管理员 `admin`，密码来自环境变量 `CHAT2API_ADMIN_PASSWORD`；未设置时随机生成并打印到日志，同时写入 `conf/admin.credentials.txt`
- 默认账号分组 `default`（platform=`chatgpt`），首次启动自动把 YAML `chatgpts` 账号与 `auth.access_tokens` 本地 key 导入管理存储（含代理绑定）
- 新架构以 SQLite 管理存储为唯一业务数据源：旧版 `/admin/config` YAML 管理页面已移除，账号池/API Key 由管理控制台统一管理（YAML 仅保留服务绑定地址、全局代理、直传 token 前缀等基础启动项）

页面与接口：

| 路径 | 说明 |
| --- | --- |
| `GET /admin` | 管理控制台（用户 / 分组 / 账号 / 代理 / API Key / 平台） |
| `POST /api/auth/login` / `POST /api/auth/logout` / `GET /api/auth/me` | 用户登录（默认 `admin` + 密码）与会话校验（返回 `uc_...` token，7 天有效） |
| `GET/POST /api/keys`、`DELETE /api/keys/:id` | 已登录用户自助管理自己的 API Key |
| `/admin/api/users` | 用户 CRUD / 禁用 / 改密码（`Authorization: Bearer <管理员会话或管理 key>`） |
| `/admin/api/groups` | 账号分组 CRUD（`name` / `platform` / `description` / `status`） |
| `/admin/api/proxies`、`POST /admin/api/proxies/:id/test` | 代理 CRUD 与连通性测试（通过代理访问 `chatgpt.com/cdn-cgi/trace` 测延迟） |
| `/admin/api/accounts`、`POST /admin/api/accounts/:id/refresh` | 上游账号 CRUD、代理绑定（`proxy_id`）、分组（`group_id`）、优先级、手动 refresh_token 续期 |
| `/admin/api/keys`、`POST /admin/api/keys/:id/reset` | API Key CRUD（绑定用户 + 分组、配额 `quota_tokens`、过期时间、重置 Key） |
| `/admin/api/stats`、`/admin/api/platforms` | 概览统计 / 平台适配列表 |
| `/admin/api/audits` | 管理操作审计日志（写操作自动记录，最多保留 2000 条） |
| `/admin/api/plans` | 套餐 CRUD（价格 / Token 额度 / 有效天数） |
| `/admin/api/orders`、`POST /admin/api/orders/:id/pay` | 订单列表 / 标记已支付（激活或叠加订阅额度） |
| `/admin/api/subscriptions` | 订阅列表（按 `user_id` 过滤） |
| `/admin/api/redeem-codes` | 兑换码批量生成 / 禁用 / 删除（绑定套餐或直接 tokens+days） |
| `/admin/api/monitors`、`POST /admin/api/monitors/:id/check` | 渠道监控 CRUD + 立即检查；后台每 30 秒扫描到期项，支持 chatgpt（`/backend-api/me` 探测）与已注册平台适配器（Models 探测） |
| `/admin/api/moderation` | 内容审核规则 CRUD（普通文本/正则，`block` 拒绝 / `mask` 替换 `***` / `flag`，范围 `request`/`response`/`both`） |
| `/admin/api/usage` | 用量日志（用户 / Key / 路径 / token 数） |

请求鉴权顺序：管理存储 API Key（`sk-...`，校验状态/过期/配额并限制到绑定分组的账号）→ `access_token_prefix` 直传 → 真实 ChatGPT JWT → 旧版 YAML `auth.access_tokens`。  
API Key 每次请求累加 `used_tokens`，超过 `quota_tokens` 返回 429；用户侧若有订阅/余额也会同步扣减，用户额度耗尽返回 429（从未订阅过的用户不受用户级额度约束）。每次请求写入用量日志。

用户自助接口（需用户会话 `Bearer uc_...`）：

| 路径 | 说明 |
| --- | --- |
| `GET /api/auth/me` / `POST /api/auth/password` | 当前用户信息 / 修改密码 |
| `GET /api/billing` | 余额、已用 token、剩余额度、订阅列表 |
| `GET /api/plans` | 可购买套餐列表 |
| `GET/POST /api/orders`、`POST /api/orders/:id/pay` | 下单 / 模拟支付激活套餐（生产可替换为真实支付网关回调） |
| `POST /api/redeem` | 使用兑换码（创建/叠加订阅额度，一次性使用、可设过期时间） |
| `GET /api/usage` | 个人用量日志 |

## 多平台适配（ChatGPT / OpenAI / Anthropic / Gemini）

- `app/platform` 定义平台无关契约：`Kind`（`chatgpt` / `openai` / `anthropic` / `gemini` 均已实现并注册）、`Credentials`、`Adapter`（`Responses(ctx, req *responses.ApiReq, creds, stream, emit)` + `Models`）与 `RequestTranslator` / `ResponseTranslator` / `Translator` 接口及注册表（`RegisterAdapter` / `RegisterTranslator`）。
- `/v1/responses` 会按 API Key 所属分组的 `platform` 路由：`chatgpt` 走现有 ChatGPT 管线；其它平台走已注册的 `Adapter`（未注册返回 501 `platform adapter is not enabled: <kind>`），所有平台统一以标准 Responses API 格式输入输出。
- `app/platform/translator` 提供类似 CLIProxyAPI 的通用转换器：`ChatCompletionToResponse`（非流式 Chat Completions → 标准 Responses 对象）和 `ChatStreamConverter`（SSE chunk → `response.created` / `output_text.delta` / `function_call_arguments.delta` / `response.completed` 等标准事件），后续接 OpenAI 兼容上游可直接复用。
- 已内置三个平台适配器（均自动注册，`base_url` 可在账号上覆盖）：
  - **OpenAI**（`app/platform/openai`）：`extra.wire_api` = `responses`（默认，直连 `/responses` 透传）或 `chat_completions`（调 `/chat/completions` 后经 translator 转标准 Responses，支持流式与工具调用）
  - **Anthropic**（`app/platform/anthropic`）：`/v1/messages`（`x-api-key` + `anthropic-version`），请求支持 system/messages/tools/tool_use/tool_result，非流式与 SSE（text/tool_use）均转换为标准 Responses 事件
  - **Gemini**（`app/platform/gemini`）：`/v1beta/models/{model}:generateContent` 与 `:streamGenerateContent?alt=sse`（`x-goog-api-key`），支持 systemInstruction / functionDeclarations / functionCall/functionResponse 转换
- 在分组里选择平台并绑定该平台的账号 + API Key 即可切换路由；管理控制台「平台」页可查看各平台启用状态。

### 分组策略与生产特性

- 分组支持 `model_allowlist`（逗号分隔模型白名单，空=不限；用于请求校验与 `/v1/models` 过滤）与 `rpm`（每分钟请求上限，超出返回 429）
- 管理存储使用 SQLite（`modernc.org/sqlite` 纯 Go 驱动，WAL 模式），首次启动若存在旧版 `management.json` 会自动迁移导入；`CHAT2API_ADMIN_PASSWORD` 可指定初始管理员密码（未设置则随机写入 `conf/admin.credentials.txt`）
- 用户自助修改密码：`POST /api/auth/password`
- HTTP 服务内置 panic recovery、`ReadHeaderTimeout` / `IdleTimeout`，保持优雅停机
- 管理操作审计日志覆盖用户/分组/账号/代理/API Key 增删改

## 前端控制台（React + Vite）

控制台前端源码在 `web/admin/`（React 19 + Vite 7，零运行时外部 CDN 依赖），构建产物输出到 `app/adminui/static/` 并通过 Go `embed` 打包进二进制，服务启动后直接访问：

```
http://<host>:<port>/admin
```

页面能力（管理员视角）：仪表盘、用户管理、账号分组、上游账号（含代理绑定与刷新 token）、代理管理（连通性测试）、API Key 管理（配额/过期/重置）、套餐、订单、订阅、兑换码、渠道监控、内容审核规则、用量日志、审计日志、平台适配、账号设置（改密码）。

普通用户登录 `uc_...` 会话后进入用户中心：我的概览（余额/订阅/剩余额度）、我的 API Key（自助创建/删除）、我的用量、购买套餐、我的订单（模拟支付）、兑换码。

开发与构建：

```bash
cd web/admin
npm install
npm run dev     # 本地开发，/api 与 /admin/api 代理到 127.0.0.1:3040
npm run build   # 输出到 app/adminui/static（提交构建产物，go:embed 直接生效）
cd ../.. && go build ./...
```

静态资源路由：`GET /admin` 返回单页入口，`GET /admin/assets/:file` 返回 `app.js` / `app.css`（`app/adminui/adminui.go`）。

旧的 YAML 配置管理页面（`GET /admin/config` 与基于 `auth.access_tokens` 的管理 API）已移除，管理面全部走 `app/store` SQLite 存储与 `Authorization: Bearer <管理员会话或管理 key>`。

指定环境运行，例如读取 `conf/app.prod.yaml`：

```bash
ENV=prod go run ./cmd
```

Docker Compose：

```bash
docker compose up -d
```

### Linux 升级

已经装过旧版本时，通常这样更新：

```bash
# 源码目录
git pull --ff-only
go build -o chat2api ./cmd
# 然后重启你的服务进程或 systemd 服务
```

```bash
# Docker Compose
docker compose pull
docker compose up -d
```

```bash
# 二进制部署
# 停掉旧进程后，替换成最新发布版二进制，再启动
```

升级时保留 `conf/` 和 `logs/` 即可，配置和日志都在挂载卷里。源码目录更新后，重启进程最稳。

Vercel 运行时不会写入配置文件，也不会默认读取仓库里的 `conf/app.dev.yaml`，避免把本地代理或本地账号配置带到云端。下面这些业务环境变量只在 Vercel/serverless 初始化时读取；本地运行和 Docker Compose 仍以 YAML 配置为准。

请在 Vercel 环境变量中配置：

| 环境变量 | 作用 |
| --- | --- |
| `AUTH_TOKENS` | 本地 API key，多个值用逗号、分号或换行分隔 |
| `ACCESS_TOKEN_PREFIX` / `ACCESS_TOKEN_PREFIXES` | 可选，直传真实 access token 的私有前缀，多个值用逗号、分号或换行分隔；不配置则关闭直传模式 |
| `CHATGPT_ACCESS_TOKENS` | 上游 ChatGPT access token，多个值用逗号、分号或换行分隔 |
| `PROXY` | 可选，全局代理 |
| `CHATGPT_BASE_URL` | 可选，默认 `https://chatgpt.com` |
| `LOG_LEVEL` | 可选，默认 `debug` |
| `VERCEL_CONFIG_FILE` | 可选，显式指定要读取的 YAML 配置文件路径，例如 `conf/app.prod.yaml` |

`ACCESS_TOKEN_PREFIXES` 示例：

```text
ACCESS_TOKEN_PREFIXES=your-private-prefix-,another-private-prefix-
```

如果配置了上面的第一个前缀，请求时这样使用：

```bash
curl https://your-vercel-domain.vercel.app/v1/chat/completions \
  -H 'Authorization: Bearer your-private-prefix-<real_access_token>' \
  -H 'Content-Type: application/json' \
  -d '{"model":"auto","messages":[{"role":"user","content":"ping"}]}'
```

默认 `compose.yaml` 将容器 `3040` 端口映射到宿主机 `7846`，并映射本地配置与日志目录：

```yaml
volumes:
  - .chat2api/conf:/app/conf
  - .chat2api/logs:/app/logs
```

容器内工作目录是 `/app`，因此默认会读取 `/app/conf/app.dev.yaml`，也就是宿主机的 `.chat2api/conf/app.dev.yaml`。如需让容器读取其他环境配置，可以在 `compose.yaml` 中增加 `ENV`：

```yaml
environment:
  - ENV=prod
```

此时容器会读取宿主机映射进去的 `.chat2api/conf/app.prod.yaml`。

## 接口示例

下面示例以本地开发配置 `127.0.0.1:3040` 为例。

### 查看账号池

```bash
curl http://127.0.0.1:3040/v1/accTokens \
  -H 'Authorization: Bearer sk-your-local-key'
```

返回中的 `count` 是账号池账号数量，`canUseCount` 是当前可用账号数量。

### Chat Completions

使用配置账号池：

```bash
curl http://127.0.0.1:3040/v1/chat/completions \
  -H 'Authorization: Bearer sk-your-local-key' \
  -H 'Content-Type: application/json' \
  -d '{"model":"auto","messages":[{"role":"user","content":"ping"}]}'
```

配置私有前缀后，可以直传真实 access token 并跳过账号池：

```yaml
auth:
  access_token_prefix:
    - your-private-prefix-
```

```bash
curl http://127.0.0.1:3040/v1/chat/completions \
  -H 'Authorization: Bearer your-private-prefix-<real_access_token>' \
  -H 'Content-Type: application/json' \
  -d '{"model":"auto","messages":[{"role":"user","content":"ping"}]}'
```

流式返回：

```bash
curl http://127.0.0.1:3040/v1/chat/completions \
  -H 'Authorization: Bearer sk-your-local-key' \
  -H 'Content-Type: application/json' \
  -d '{"model":"auto","stream":true,"messages":[{"role":"user","content":"ping"}]}'
```

Function Calling：

下面示例用 `tool_choice` 强制调用 `get_weather`，适合快速验证 Function Calling 是否生效。

```bash
curl http://127.0.0.1:3040/v1/chat/completions \
  -H 'Authorization: Bearer sk-your-local-key' \
  -H 'Content-Type: application/json' \
  -d '{
    "model":"auto",
    "messages":[{"role":"user","content":"查一下杭州天气"}],
    "tools":[{
      "type":"function",
      "function":{
        "name":"get_weather",
        "description":"查询指定城市天气",
        "parameters":{
          "type":"object",
          "properties":{"city":{"type":"string"}},
          "required":["city"]
        }
      }
    }],
    "tool_choice":{"type":"function","function":{"name":"get_weather"}}
  }'
```

如果想让模型自行判断是否需要调用工具，把 `tool_choice` 改为：

```json
"auto"
```

成功时返回里会出现：

```json
{
  "choices": [
    {
      "message": {
        "role": "assistant",
        "content": null,
        "tool_calls": [
          {
            "id": "call_xxx",
            "type": "function",
            "function": {
              "name": "get_weather",
              "arguments": "{\"city\":\"杭州\"}"
            }
          }
        ]
      },
      "finish_reason": "tool_calls"
    }
  ]
}
```

客户端执行工具后，把工具结果带回下一轮即可让模型继续生成最终回答。第二轮可以继续带 `tools`，也可以只带消息历史；服务会把 `assistant.tool_calls` 和 `role=tool` 转成 ChatGPT Web 侧可理解的普通上下文文本再发给上游。

注意：与 Toolify 保持一致，`role=tool` 必须带 `tool_call_id`，并且消息历史里必须包含对应的上一轮 `assistant.tool_calls`；否则会返回 400，避免工具结果失去工具名和参数上下文。

```bash
curl http://127.0.0.1:3040/v1/chat/completions \
  -H 'Authorization: Bearer sk-your-local-key' \
  -H 'Content-Type: application/json' \
  -d '{
    "model":"auto",
    "messages":[
      {"role":"user","content":"杭州现在天气怎么样？"},
      {
        "role":"assistant",
        "content":null,
        "tool_calls":[{
          "id":"call_demo_weather",
          "type":"function",
          "function":{
            "name":"get_weather",
            "arguments":"{\"city\":\"杭州\"}"
          }
        }]
      },
      {
        "role":"tool",
        "tool_call_id":"call_demo_weather",
        "content":"杭州晴，26℃，东风 2 级。"
      }
    ],
    "tools":[{
      "type":"function",
      "function":{
        "name":"get_weather",
        "description":"查询指定城市天气",
        "parameters":{
          "type":"object",
          "properties":{"city":{"type":"string"}},
          "required":["city"]
        }
      }
    }]
  }'
```

流式 Function Calling 同样支持：

```bash
curl -N http://127.0.0.1:3040/v1/chat/completions \
  -H 'Authorization: Bearer sk-your-local-key' \
  -H 'Content-Type: application/json' \
  -d '{
    "model":"auto",
    "stream":true,
    "messages":[{"role":"user","content":"杭州现在天气怎么样？"}],
    "tools":[{
      "type":"function",
      "function":{
        "name":"get_weather",
        "description":"查询指定城市天气",
        "parameters":{
          "type":"object",
          "properties":{"city":{"type":"string"}},
          "required":["city"]
        }
      }
    }],
    "tool_choice":{"type":"function","function":{"name":"get_weather"}}
  }'
```

兼容旧版 Chat Completions Function Calling 参数：`functions` 会自动转换为 `tools`，`function_call` 会自动转换为 `tool_choice`。

### Responses

普通文本请求：

```bash
curl http://127.0.0.1:3040/v1/responses \
  -H 'Authorization: Bearer sk-your-local-key' \
  -H 'Content-Type: application/json' \
  -d '{"model":"auto","input":"ping"}'
```

带 instructions：

```bash
curl http://127.0.0.1:3040/v1/responses \
  -H 'Authorization: Bearer sk-your-local-key' \
  -H 'Content-Type: application/json' \
  -d '{"model":"auto","instructions":"用中文回答","input":"ping"}'
```

流式返回：

```bash
curl http://127.0.0.1:3040/v1/responses \
  -H 'Authorization: Bearer sk-your-local-key' \
  -H 'Content-Type: application/json' \
  -d '{"model":"auto","stream":true,"input":"ping"}'
```

`/v1/responses` 文本链路同样支持 `function` tools；`image_generation` 工具会走图片生成兼容链路。

Responses Function Calling：

```bash
curl http://127.0.0.1:3040/v1/responses \
  -H 'Authorization: Bearer sk-your-local-key' \
  -H 'Content-Type: application/json' \
  -d '{
    "model":"auto",
    "input":"杭州现在天气怎么样？",
    "tools":[{
      "type":"function",
      "name":"get_weather",
      "description":"查询指定城市天气",
      "parameters":{
        "type":"object",
        "properties":{"city":{"type":"string"}},
        "required":["city"]
      }
    }],
    "tool_choice":{"type":"function","name":"get_weather"}
  }'
```

返回的 `output` 中会包含 `type=function_call` 的条目，字段包括 `call_id`、`name` 和 `arguments`。

## 错误排查

- `401 Incorrect API key`：本地 key 模式检查请求头是否为 `Authorization: Bearer sk-your-local-key`，以及配置里的 `auth.access_tokens` 是否保存裸 token；`access_token_prefix` 模式检查请求头是否为 `Authorization: Bearer <configured-prefix><real_access_token>`，并确认私有前缀已配置且拼接正确。
- `turnstile token is required` 或 `turnstile token failed`：上游要求 Turnstile 校验，需确认账号 token、代理和上游访问环境是否可用。
- 账号池不可用：检查 `chatgpts[].access_token` 是否为空、是否过期，以及账号是否处于冷却时间。
- 代理不生效：先检查账号自己的 `chatgpts[].proxy`，它会优先于全局 `proxy`。
- Team 账号未进入工作区：检查 `chatgpts[].account_id` 或 `team_user_id` 是否正确。
- Plus/Team cookie 相关异常：检查 `chatgpts[].puid` 是否配置；服务会自动注入 `_puid`。

## 参考项目

- https://github.com/aurora-develop/aurora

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
