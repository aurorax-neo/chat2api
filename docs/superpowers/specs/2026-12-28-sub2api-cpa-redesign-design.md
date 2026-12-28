# chat2api 后台管理（对标 sub2api）与 CPA 协议转换层重构设计文档

- **日期**：2026-12-28
- **选定方案**：方案 A（Vue 3 + Tailwind 1:1 对标 `sub2api` 前端 + 单二进制 Go/SQLite 后端 + CLIProxyAPI 风格转换管线）
- **参考仓库**：
  - 管理体系与前端交互：`https://github.com/Wei-Shaw/sub2api`
  - API 协议与格式转换：`https://github.com/router-for-me/CLIProxyAPI`

---

## 1. 背景与设计意图

当前仓库工作区存在一版未提交的管理功能初稿，与用户目标存在四处根本偏差：
1. **认证与注册偏离 `sub2api`**：前端登录页额外提供了"API Key 登录"标签，且完全缺少用户注册、邮箱验证、邀请码/优惠码与公开站点设置流程。
2. **前端体验简陋**：当前为自建的简版 React 页面，挂在 `/admin`，缺少 `sub2api` 的视觉体系、明暗主题、可折叠双区侧边栏、个人中心与系统设置页面。
3. **数据模型过于简化**：账号仅支持单分组、代理只存单条 URL 字符串、缺少多对多账号-分组归属、用户并发/允许分组/余额调节以及系统设置持久化。
4. **平台收口与协议层未按 CPA 设计**：`app/app.go` 已默认启用 `openai` / `anthropic` / `gemini` 三个适配器，违背"目前只支持 ChatGPT、其他平台预留口子"的要求；现有 `app/platform/translator` 仅为局部自定义结构转换，未采用 CPA 的 `Format` 对注册表 + 有状态流式/非流式转换管线，且 `/v1/chat/completions` 未接入统一转换层。

本次重构的目标是将 `chat2api` 升级为：
- **对外管理与前端体验完全对标 `sub2api`**（邮箱登录/注册、JWT 双 Token、个人中心 + 管理后台、完整的账号/分组/代理/代理绑定/API Key/用户/订阅/兑换码/用量/审计/系统设置）；
- **运行时仅启用 ChatGPT 渠道**，同时在存储、管理端和代码架构上为后续多平台保留清晰且不破坏现有主链路的扩展口子；
- **API 格式处理完全参考 CLIProxyAPI（CPA）**，以标准 OpenAI **Responses API**（`openai-response`）为核心规范格式，统一承载 `/v1/responses` 与 `/v1/chat/completions` 请求与流式/非流式响应转换。

---

## 2. 目标、非目标与反目标

### 2.1 目标（Goals）
1. **认证与注册完全对齐 `sub2api`**：
   - 登录页仅支持**邮箱 + 密码**（彻底移除 API Key 登录入口）；
   - 使用 JWT Access Token + 可轮换/撤销的 Refresh Token；
   - 支持受后台设置控制的邮箱注册（开放注册开关、可选 SMTP 邮箱验证码、可选邀请码、可选优惠码、可选邮箱后缀白名单、可选 Cloudflare Turnstile 人机校验）与忘记/重置密码；
   - API Key（`sk-...`）仅在登录后由用户自助或管理员创建，仅用于鉴权 `/v1/*` 网关接口。
2. **后台与个人中心功能全量实现**：
   - 管理员：仪表盘、用户管理、账号分组、上游账号（含多分组归属与代理绑定）、代理管理（结构化配置、批量导入、延迟与出口 IP 测活、查看绑定账号）、API Key 全局管理、订阅分配与管理、兑换码/优惠码、渠道监控、内容审核、用量日志、审计日志、系统设置。
   - 普通用户：个人仪表盘、我的 API Key（按可用分组自助创建/编辑/删改、配额/有效期/IP 黑白名单/限速窗口）、我的用量、我的订阅、兑换码兑换、个人资料与改密。
3. **前端 1:1 对标 `sub2api`**：
   - 采用 Vue 3 + TypeScript + Vite + Tailwind CSS + Pinia + Vue Router，构建产物经 `go:embed` 嵌入单二进制并由根路径 `/` 提供 SPA 服务。
   - 复刻 `sub2api` 视觉语言：Teal/Cyan 主色（`#14b8a6`）、Dark/Light 主题切换、毛玻璃网格认证页（`AuthLayout`）、可折叠双区侧边栏（管理员上方管理区 + 下方"我的账户"个人区）、统一分页筛选表格布局（`TablePageLayout`）。
4. **平台收口与扩展口子**：
   - 默认运行时仅注册并激活 `chatgpt` 平台；
   - 预留 `openai`、`anthropic`、`gemini` 平台描述与 `Platform` + CPA `Translator` 接入契约，管理端清晰标注其处于"预留/未启用"状态。
5. **CPA 架构的 API 格式处理**：
   - 建立类似 `CLIProxyAPI/sdk/translator` 的格式对注册表（`FormatOpenAIResponse`、`FormatOpenAIChat`、`FormatChatGPTWeb` 及预留 `FormatClaude`、`FormatGemini`）；
   - `/v1/responses` 与 `/v1/chat/completions` 全部通过标准 Responses API 语义与 CPA 有状态流式/非流式转换器处理；
   - 完整保留现有 ChatGPT Web 核心能力（Sentinel/PoW/Turnstile/SO、`/backend-api/f/conversation`、WebSocket handoff、会话亲和、自动续写、XML 工具调用桥接、图像生成、思维链 `analysis` 通道）。

### 2.2 非目标（Non-Goals）
- 不引入外部 PostgreSQL 或 Redis（继续保持单二进制 + 内置纯 Go SQLite + 进程内限流/并发控制）。
- 不接入第三方支付网关回调（Stripe / 微信支付 / 支付宝 / Airwallex）；额度与订阅通过管理员调账、管理员分配订阅、兑换码、注册优惠码闭环完成。
- 不实现第三方社交 OAuth 登录（LinuxDo / GitHub / 钉钉 / 微信 / OIDC）、WebAuthn Passkey、TOTP 2FA、S3 备份恢复、邀请返利分佣、MCP 服务或本地插件宿主。
- 本阶段不启用 OpenAI API / Anthropic / Gemini 的实际在线上游请求（仅保留扩展接口与禁用状态）。

### 2.3 反目标（Anti-Goals）
- 严禁在登录界面或认证接口中保留"使用 API Key 登录控制台"的入口。
- 严禁破坏现有 ChatGPT Web 请求链路、刷新 Token、直传 JWT / `access_token_prefix` 模式以及已有的单元测试。
- 严禁继续在每次 API 请求时全表 `DELETE + INSERT` 覆写 SQLite（尤其是 `usage_logs` 和 `audit_logs`）。
- 严禁在 `service` 层散落临时手工 JSON 拼接转换，所有跨协议格式转换必须收口到 CPA 风格的 `app/translator` 注册表。

---

## 3. 约束条件

1. **单二进制与零 CGO**：Go 1.27 + `modernc.org/sqlite` + `go:embed` 内嵌 Vue 3 构建产物，不依赖系统 C 编译器或外部数据库服务。
2. **存量数据兼容**：自动平滑迁移已有的 `conf/management.db`（增量加表/加列，迁移旧 `accounts.group_id` 到 `account_groups`，解析旧 `proxies.url` 到结构化字段，为旧无邮箱用户补齐默认邮箱）；首次空库启动时仍兼容导入旧版 `conf/app.*.yaml` 中的 ChatGPT 账号和本地密钥。
3. **双接口契约隔离**：
   - 管理与用户接口 `/api/v1/*` 严格遵循 `sub2api` 响应信封：`{ "code": 0, "message": "success", "data": ... }`，分页结构为 `{ "items": [...], "total": N, "page": P, "page_size": S, "pages": K }`；
   - AI 网关接口 `/v1/*` 严格遵循 OpenAI / Responses API 标准协议与错误结构 `{ "error": { "message": ..., "type": ..., "code": ... } }`。
4. **前端 SPA 与网关路由不冲突**：`/` 及前端路由（`/login`、`/register`、`/dashboard`、`/keys`、`/admin/*` 等）由内嵌 SPA 回退提供；`/v1/*`、`/api/v1/*`、`/health`、`/ping`、`/setup/*` 走后端精确路由，未命中时返回 JSON 404 而非 HTML。

---

## 4. 方案对比与选型结论

| 维度 | 方案 A（已选定） | 方案 B | 方案 C |
|---|---|---|---|
| 前端技术栈 | **Vue 3 + TS + Tailwind + Pinia + Vue Router**（与 `sub2api` 同栈） | Vue 3 + TS + Tailwind | 保留 React 19 + 新增 Tailwind |
| 后端存储 | **单二进制内置 SQLite + 进程内并发/限流** | PostgreSQL + Redis | 内置 SQLite |
| 协议转换层 | **CPA `Format` 对注册表 + 规范 Responses API** | 同方案 A | 同方案 A |
| 优势 | 前端视觉/组件/接口 1:1 对标 `sub2api`；零外部运维依赖 | 天然支持多实例集群 | 无需引入 Vue 生态 |
| 取舍 | 单机 SQLite 不面向多节点水平扩展；不含外部支付/第三方 OAuth | 运维与改造成本高，背离轻量定位 | 与 `sub2api` 原版组件无法一一对应，后续同步成本高 |

用户已明确选定 **方案 A**。

---

## 5. 系统架构设计

### 5.1 总体模块划分

```text
chat2api/
├── app/
│   ├── store/              # SQLite 持久化层（增量迁移 + 参数化 SQL CRUD + 分页筛选 + 轻量只读缓存）
│   ├── auth/               # JWT (HS256) 签发/解析、Refresh Token 轮换、邮箱验证码、Turnstile 校验、SMTP 发信
│   ├── middleware/         # V1Auth（网关 API Key/并发/RPM/IP/配额）、JWTAuth、AdminAuth、AuthRateLimit、Audit
│   ├── translator/         # CPA 风格格式注册表与核心转换器（openai-response <-> openai / chatgpt-web，预留 claude/gemini）
│   ├── platform/           # 平台注册表与适配器接口（默认仅启用 chatgpt；其余仅保留描述与扩展契约）
│   │   └── chatgpt/        # ChatGPT Web 平台适配器（桥接现有 chatgpt_backend + 会话亲和 + 工具调用）
│   ├── service/            # /api/v1/* 管理与用户 Handler + /v1/* 网关 Handler
│   ├── token_pool/         # 多分组 ChatGPT 账号调度池（优先级 + 并发槽 + 冷却 + 代理绑定）
│   ├── router/             # Gin 路由装配（/v1/*, /api/v1/*, /health, /setup/status, SPA 回退）
│   └── webui/              # go:embed 内嵌 Vue 3 构建产物（替代旧 app/adminui）
├── web/
│   └── frontend/           # Vue 3 + TS + Tailwind + Pinia + Vue Router（替代旧 web/admin）
└── docs/superpowers/specs/ # 设计文档
```

---

### 5.2 数据模型与 SQLite 持久化（`app/store`）

将当前"全量内存快照 + 全表 DELETE/INSERT"改造成 **直接 SQLite 参数化 CRUD + SQL 分页/检索**，并保留账号池变更回调 `SyncPool()`，避免高并发网关请求下的全表覆写瓶颈。

#### 核心表设计（增量迁移兼容旧库）

1. **`users`**
   - `id` INTEGER PK
   - `email` TEXT UNIQUE NOT NULL（主登录标识，存储小写；迁移旧无邮箱记录为 `<username>@chat2api.local`）
   - `username` TEXT NOT NULL（显示名，注册时默认取邮箱前缀）
   - `password_hash` TEXT NOT NULL（bcrypt）
   - `role` TEXT NOT NULL DEFAULT `'user'`（`admin` | `user`）
   - `status` TEXT NOT NULL DEFAULT `'active'`（`active` | `disabled`）
   - `balance` REAL NOT NULL DEFAULT `0`（USD 计费余额，同时保留 `balance_tokens` / `used_tokens` 兼容统计）
   - `used_tokens` INTEGER NOT NULL DEFAULT `0`
   - `concurrency` INTEGER NOT NULL DEFAULT `5`（用户级最大并发请求数，0 表示不限）
   - `allowed_groups` TEXT NOT NULL DEFAULT `'[]'`（JSON `[]int64`，用于授权访问独占分组）
   - `token_version` INTEGER NOT NULL DEFAULT `1`（改密/禁用时自增以立即失效旧 JWT）
   - `notes` TEXT NOT NULL DEFAULT `''`
   - `created_at` INTEGER, `updated_at` INTEGER

2. **`refresh_tokens`**
   - `id` INTEGER PK, `token_hash` TEXT UNIQUE NOT NULL（SHA-256）, `user_id` INTEGER NOT NULL, `family_id` TEXT NOT NULL, `expires_at` INTEGER NOT NULL, `revoked_at` INTEGER DEFAULT 0, `created_at` INTEGER NOT NULL

3. **`verify_codes`**
   - `id` INTEGER PK, `email` TEXT NOT NULL, `purpose` TEXT NOT NULL（`register` | `reset_password`）, `code_hash` TEXT NOT NULL, `expires_at` INTEGER NOT NULL, `used_at` INTEGER DEFAULT 0, `created_at` INTEGER NOT NULL

4. **`proxies`**
   - `id` INTEGER PK, `name` TEXT NOT NULL, `protocol` TEXT NOT NULL DEFAULT `'http'`（`http` | `https` | `socks5` | `socks5h`）, `host` TEXT NOT NULL, `port` INTEGER NOT NULL, `username` TEXT DEFAULT `''`, `password` TEXT DEFAULT `''`, `status` TEXT NOT NULL DEFAULT `'active'`（`active` | `inactive`）
   - 探测状态：`last_check_at` INTEGER, `last_ok` INTEGER, `latency_ms` INTEGER, `exit_ip` TEXT, `exit_country` TEXT, `last_error` TEXT
   - `created_at` INTEGER, `updated_at` INTEGER
   - 兼容迁移：若旧库存在 `url` 列且 `host` 为空，启动时解析 `url` 回填 `protocol/host/port/username/password`。

5. **`groups`**
   - `id` INTEGER PK, `name` TEXT UNIQUE NOT NULL, `description` TEXT DEFAULT `''`
   - `platform` TEXT NOT NULL DEFAULT `'chatgpt'`
   - `rate_multiplier` REAL NOT NULL DEFAULT `1.0`
   - `is_exclusive` INTEGER NOT NULL DEFAULT `0`（独占分组：仅 `users.allowed_groups` 或拥有该分组有效订阅的用户可见可用）
   - `subscription_type` TEXT NOT NULL DEFAULT `'standard'`（`standard` 余额制 | `subscription` 订阅制）
   - `daily_limit_usd` REAL, `weekly_limit_usd` REAL, `monthly_limit_usd` REAL（NULL 表示不限）
   - `model_allowlist` TEXT NOT NULL DEFAULT `'[]'`（JSON `[]string`，空或 `*` 表示不限）
   - `rpm_limit` INTEGER NOT NULL DEFAULT `0`（0 表示不限）
   - `status` TEXT NOT NULL DEFAULT `'active'`（`active` | `inactive`）
   - `sort_order` INTEGER NOT NULL DEFAULT `0`
   - `created_at` INTEGER, `updated_at` INTEGER

6. **`accounts`**
   - `id` INTEGER PK, `name` TEXT NOT NULL, `notes` TEXT DEFAULT `''`
   - `platform` TEXT NOT NULL DEFAULT `'chatgpt'`
   - `type` TEXT NOT NULL DEFAULT `'oauth'`（`oauth` | `apikey`）
   - `credentials` TEXT NOT NULL DEFAULT `'{}'`（JSON：存 `access_token`、`refresh_token`、`id_token`、`account_id`、`team_user_id`、`puid`、`email`、`base_url`；API 返回时一律脱敏）
   - `extra` TEXT NOT NULL DEFAULT `'{}'`（JSON 扩展字段）
   - `proxy_id` INTEGER DEFAULT `0`（0 表示走全局代理/直连；>0 绑定 `proxies.id`）
   - `concurrency` INTEGER NOT NULL DEFAULT `3`（单账号最大并发数）
   - `priority` INTEGER NOT NULL DEFAULT `50`（数值越小优先级越高）
   - `rate_multiplier` REAL NOT NULL DEFAULT `1.0`
   - `schedulable` INTEGER NOT NULL DEFAULT `1`
   - `status` TEXT NOT NULL DEFAULT `'active'`（`active` | `inactive` | `error`）
   - `error_message` TEXT DEFAULT `''`
   - `expires_at` INTEGER DEFAULT `0`
   - `rate_limited_until` INTEGER DEFAULT `0`
   - `last_used_at` INTEGER DEFAULT `0`
   - `created_at` INTEGER, `updated_at` INTEGER

7. **`account_groups`**（账号-分组多对多关联表，对齐 `sub2api`）
   - `account_id` INTEGER NOT NULL, `group_id` INTEGER NOT NULL, `priority` INTEGER NOT NULL DEFAULT `50`, `created_at` INTEGER NOT NULL
   - PRIMARY KEY (`account_id`, `group_id`)
   - 兼容迁移：旧 `accounts.group_id > 0` 自动写入 `account_groups`。

8. **`api_keys`**
   - `id` INTEGER PK, `user_id` INTEGER NOT NULL, `group_id` INTEGER NOT NULL（强制绑定有效分组 `> 0`，杜绝未绑定分组绕过独占分组隔离与限流策略）
   - `name` TEXT NOT NULL, `key` TEXT UNIQUE NOT NULL（`sk-...`，支持可选自定义 key，校验前缀与长度）
   - `status` TEXT NOT NULL DEFAULT `'active'`（`active` | `inactive`）
   - `ip_whitelist` TEXT NOT NULL DEFAULT `'[]'`, `ip_blacklist` TEXT NOT NULL DEFAULT `'[]'`（支持单 IP 与 CIDR）
   - `quota` REAL NOT NULL DEFAULT `0`（USD 总额度，0 不限）, `quota_used` REAL NOT NULL DEFAULT `0`
   - `quota_tokens` INTEGER NOT NULL DEFAULT `0`（Token 总额度，0 不限）, `used_tokens` INTEGER NOT NULL DEFAULT `0`
   - `rate_limit_5h` REAL NOT NULL DEFAULT `0`, `rate_limit_1d` REAL NOT NULL DEFAULT `0`, `rate_limit_7d` REAL NOT NULL DEFAULT `0`（窗口限额 USD，0 不限）
   - `expires_at` INTEGER DEFAULT `0`（0 永不过期）, `last_used_at` INTEGER DEFAULT `0`
   - `created_at` INTEGER, `updated_at` INTEGER
   - **归属与权限规则（设计决策）**：API Key 级限额（`quota`/`quota_tokens`/`rate_limit_*`）视为用户自管的子预算（受限于用户自身余额或分组订阅上限）；用户创建/编辑 Key 时，所选 `group_id` 必须位于其 `GET /api/v1/groups/available` 返回的可用分组内。
   - **分组删除保护（设计决策）**：`DELETE /api/v1/admin/groups/:id` 若该分组是最后一个活跃分组，或仍存在已绑定的 API Key / 有效订阅，则拒绝删除并返回 `409 Conflict`（提示剩余绑定数量），防止密钥或独占分组静默漂移；无引用时同步清理 `account_groups` 关联记录。

9. **`subscriptions`**（对齐 `sub2api` 的分组订阅制）
   - `id` INTEGER PK, `user_id` INTEGER NOT NULL, `group_id` INTEGER NOT NULL
   - `status` TEXT NOT NULL DEFAULT `'active'`（`active` | `expired` | `revoked`）
   - `daily_usage_usd` REAL DEFAULT `0`, `weekly_usage_usd` REAL DEFAULT `0`, `monthly_usage_usd` REAL DEFAULT `0`
   - `daily_window_start` INTEGER DEFAULT `0`, `weekly_window_start` INTEGER DEFAULT `0`, `monthly_window_start` INTEGER DEFAULT `0`
   - `expires_at` INTEGER NOT NULL, `assigned_by` INTEGER DEFAULT `0`, `notes` TEXT DEFAULT `''`
   - `created_at` INTEGER, `updated_at` INTEGER

10. **`redeem_codes`**
    - `id` INTEGER PK, `code` TEXT UNIQUE NOT NULL
    - `type` TEXT NOT NULL DEFAULT `'balance'`（`balance` | `concurrency` | `subscription` | `invitation`）
    - `value` REAL NOT NULL DEFAULT `0`（余额 USD 或并发数）
    - `group_id` INTEGER DEFAULT `0`（`type='subscription'` 时绑定的分组）
    - `validity_days` INTEGER DEFAULT `30`
    - `status` TEXT NOT NULL DEFAULT `'unused'`（`unused` | `used` | `expired`）
    - `used_by` INTEGER DEFAULT `0`, `used_at` INTEGER DEFAULT `0`, `expires_at` INTEGER DEFAULT `0`
    - `notes` TEXT DEFAULT `''`, `created_at` INTEGER

11. **`promo_codes`**
    - `id` INTEGER PK, `code` TEXT UNIQUE NOT NULL, `bonus_amount` REAL NOT NULL DEFAULT `0`
    - `max_uses` INTEGER NOT NULL DEFAULT `0`（0 不限）, `used_count` INTEGER NOT NULL DEFAULT `0`
    - `status` TEXT NOT NULL DEFAULT `'active'`（`active` | `disabled`）
    - `expires_at` INTEGER DEFAULT `0`, `notes` TEXT DEFAULT `''`, `created_at` INTEGER, `updated_at` INTEGER

12. **`usage_logs`**
    - `id` INTEGER PK, `user_id` INTEGER, `api_key_id` INTEGER, `account_id` INTEGER, `group_id` INTEGER
    - `platform` TEXT, `model` TEXT, `request_path` TEXT, `stream` INTEGER DEFAULT `0`
    - `input_tokens` INTEGER, `output_tokens` INTEGER, `reasoning_tokens` INTEGER, `total_tokens` INTEGER
    - `cost_usd` REAL DEFAULT `0`, `duration_ms` INTEGER DEFAULT `0`, `status_code` INTEGER DEFAULT `200`, `created_at` INTEGER
    - 索引：`(created_at DESC)`, `(user_id, created_at DESC)`, `(api_key_id, created_at DESC)`。

13. **`monitors`、`moderation_rules`、`audit_logs`、`settings`**
    - `settings(key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER)`：保存站点配置、注册策略、默认配额、SMTP 配置、Turnstile 配置、模型单价与生图单价配置、`jwt_secret`。
    - `monitors`、`audit_logs` 沿用并增加索引与分页查询。
    - `moderation_rules`（设计决策）：收敛为**请求侧审核**（`scope` 固定为 `request`，支持 `block` / `mask` / `flag`），避免在流式 SSE 响应链路引入跨 chunk 缓冲与高延迟，前端仅提供请求侧规则配置。

---

### 5.3 认证、注册与安全体系（对齐 `sub2api`）

#### 初始化与管理员引导（默认决策）
- 首次启动若无 `role='admin'` 用户：
  - 读取环境变量 `CHAT2API_ADMIN_EMAIL`（默认 `admin@chat2api.local`）和 `CHAT2API_ADMIN_PASSWORD`（为空则自动生成 16 位随机强密码）；
  - 创建初始管理员并将凭据以 `0600` 权限写入 `conf/admin.credentials.txt` 同时输出到启动日志；
  - 创建默认分组 `default`（`platform="chatgpt"`、`status="active"`、`rate_multiplier=1.0`）；
  - `/setup/status` 固定返回 `{"code":0,"data":{"needs_setup":false,"step":"completed"}}`，支持开箱无交互 Docker 部署。

#### JWT 双 Token 机制
- **Access Token**：`HS256` JWT，有效期 24 小时，Claims 包含 `sub(user_id)`、`email`、`role`、`ver(token_version)`、`exp`、`iat`。
- **Refresh Token**：32 字节随机串，服务端仅在 `refresh_tokens` 存 SHA-256 哈希，有效期 7 天；调用 `POST /api/v1/auth/refresh` 执行单次轮换（撤销旧 token、签发新 token 对）；调用 `POST /api/v1/auth/logout` 撤销对应 refresh token；改密或管理员禁用用户时递增 `users.token_version` 并撤销该用户全部 refresh token。
- **鉴权中间件边界**：
  - `JWTAuth`：仅解析 `Authorization: Bearer <jwt>`，用于 `/api/v1/auth/me`、`/api/v1/user/*`、`/api/v1/keys/*`、`/api/v1/groups/available`、`/api/v1/usage/*`、`/api/v1/subscriptions/*`、`/api/v1/redeem/*`。
  - `AdminAuth`：基于 `JWTAuth` 额外校验 `role == "admin"`，用于 `/api/v1/admin/*`。
  - `V1Auth`：仅用于 `/v1/*` 网关接口，依次检查：① 管理库 `api_keys`（校验状态、过期时间、IP 黑白名单、Key 额度与 5h/1d/7d 限速、所属分组启用/独占/订阅与 RPM 限流、用户启用/余额/并发槽）；② `access_token_prefix` 直传模式；③ ChatGPT 真实 JWT 直传。

#### 邮箱注册与安全校验流程
1. 前端进入 `/login` 或 `/register` 时先请求 `GET /api/v1/settings/public` 获取动态表单配置。
2. 公开接口均施加进程内按 IP 滑动窗口限流（`/register` 5次/分、`/login` 20次/分、`/send-verify-code` 5次/分、`/forgot-password` 5次/分、`/reset-password` 10次/分、`/validate-*` 10次/分）。
3. `POST /api/v1/auth/register` 执行顺序：
   - 校验 `registration_enabled == true`；
   - 校验邮箱格式与可选 `registration_email_suffix_whitelist`、密码长度 >= 6；
   - 若 `turnstile_enabled == true`，调用 Cloudflare Turnstile Siteverify 校验 `turnstile_token`；
   - 若 `email_verify_enabled == true`，校验 `verify_codes` 中未过期且未使用的 6 位验证码（由 `/send-verify-code` 经内置 SMTP 发送，60 秒发送冷却）；
   - 若 `invitation_code_enabled == true`，校验并原子消费 `redeem_codes(type='invitation')`；
   - 若 `promo_code_enabled == true` 且传入 `promo_code`，校验并原子递增 `promo_codes.used_count`，将 `bonus_amount` 计入初始余额；
   - 在事务内创建用户（`balance = default_balance + promo_bonus`、`concurrency = default_concurrency`）并返回 JWT Token 对与用户信息。

#### 首次启动默认策略（用户选定：内部/团队免计费优先，可一键切换商业模式）
- `registration_enabled` 默认 **`false`**（防止新部署意外裸奔；管理员可在「系统设置」一键开启开放注册，并按需开启邮箱验证 / 邀请码 / 优惠码 / Turnstile）；
- `default_balance` 默认 **`0`**，`default_concurrency` 默认 **`5`**；
- 模型默认单价（`default_input_price_per_1m`、`default_output_price_per_1m`、`image_price_usd`）默认 **`0`**（开箱即用仅记录 Token 与用量明细，不按 USD 余额拦截；初始管理员与从旧版 `conf/app.*.yaml` 导入的存量密钥天然平滑兼容，零断流）；
- 管理员在「系统设置」配置非零模型单价后，立即对 `standard` 分组的普通用户生效余额校验与扣费；`role == "admin"` 用户仅记录用量与成本估算，不因余额为 0 被网关拦截。

#### 计费与额度扣除规则（对齐 `sub2api`）
- 模型单价可在系统设置中配置（单位 USD / 1M input & output tokens，默认 `0`），生图接口（`/v1/images/generations`、`/v1/images/edits` 及 `/v1/responses` 的 `image_generation` 工具）同样接入 `usage_logs` 与并发计数，并支持可选 `image_price_usd`（默认 `0`）。
- 网关请求计费严格按分组 `subscription_type` 分流（完全对齐 `sub2api`，不静默跨模式回退）：
  - **`subscription` 订阅制分组**：`V1Auth` 强制校验用户在该分组拥有未过期的 `active` 订阅且未超日/周/月窗口限额（无订阅返回 `403`，超窗口限额返回 `429`，**不回退扣减用户余额**）；`GET /api/v1/groups/available` 仅向已订阅该分组的用户展示该分组；请求完成后累扣该订阅的日/周/月用量。
  - **`standard` 余额制分组**：当配置单价 > 0 且用户非 `admin` 时，预检要求 `users.balance > 0`；请求完成后按 `cost_usd = (input_tokens * input_price + output_tokens * output_price) / 1e6 * group.rate_multiplier` 扣减 `users.balance`（单价为 0 时仅记录 Token 与请求日志不扣余额）。
  - 两种模式均同步累加 `api_keys.quota_used`、`api_keys.used_tokens`、`users.used_tokens`，并写入 `usage_logs`。

#### 无盘 Serverless（`api/index.go`）降级兼容（设计决策）
- 保留 `api/index.go` 可编译运行，移除其中对非 ChatGPT 平台的空白导入（改为仅注册 `chatgpt`）；
- 当 SQLite 因只读文件系统初始化失败（`store.Get() == nil`）时，管理接口 `/api/v1/*` 返回 `503 Service Unavailable`，`/v1/*` 网关鉴权自动降级回退到旧 `conf.GetApp().Auth.AccessTokens` / `DirectAccessToken` / 真实 JWT 直传模式，避免破坏存量 Vercel 网关部署。

---

### 5.4 HTTP API 路由契约（对齐 `sub2api`）

> **契约对齐边界（设计决策）**：`/api/v1/*` 为本仓库前后端自洽使用的管理 API，响应信封（`code/message/data`）、分页结构（`items/total/page/page_size/pages`）、认证载荷（`access_token/refresh_token/expires_in/token_type/user`）及核心资源字段名 1:1 对标 `sub2api`，但不强行携带非目标字段（Stripe/微信/支付宝/第三方 OAuth/Antigravity/Grok/S3/MCP），`chat2api` 特有扩展端点（`monitors`、`moderation`、`settings/platforms`、`api-keys/:id/reset`）作为清晰增量字段/路由挂载。

| 分类 | 路径前缀 | 关键端点 |
|---|---|---|
| 公共与健康 | `/health`, `/ping`, `/setup/status`, `/api/v1/settings/public` | 健康检查、初始化状态、公开站点/注册配置 |
| 认证 | `/api/v1/auth` | `POST /register`, `POST /login`, `POST /refresh`, `POST /logout`, `POST /send-verify-code`, `POST /validate-promo-code`, `POST /validate-invitation-code`, `POST /forgot-password`, `POST /reset-password`, `GET /me` |
| 用户资料 | `/api/v1/user` | `GET /profile`, `PUT /profile`, `PUT /password` |
| 用户密钥 | `/api/v1/keys` | `GET ""`（分页/搜索/状态/分组筛选）, `GET /:id`, `POST ""`, `PUT /:id`, `DELETE /:id` |
| 用户分组 | `/api/v1/groups` | `GET /available`（非独占活跃分组 + 用户 `allowed_groups` + 有效订阅分组） |
| 用户用量 | `/api/v1/usage` | `GET ""`, `GET /stats`, `GET /dashboard/stats`, `GET /dashboard/trend`, `GET /dashboard/models` |
| 用户订阅与兑换 | `/api/v1/subscriptions`, `/api/v1/redeem` | `GET /subscriptions`, `GET /subscriptions/active`, `GET /subscriptions/summary`, `POST /redeem`, `GET /redeem/history` |
| 管理仪表盘 | `/api/v1/admin/dashboard` | `GET /stats`, `GET /realtime`, `GET /trend`, `GET /models`, `GET /groups` |
| 管理用户 | `/api/v1/admin/users` | `GET ""`, `GET /:id`, `POST ""`, `PUT /:id`, `DELETE /:id`, `POST /:id/balance`, `GET /:id/api-keys`, `GET /:id/usage`, `GET /:id/subscriptions`, `POST /batch-disable` |
| 管理分组 | `/api/v1/admin/groups` | `GET ""`, `GET /all`, `GET /:id`, `POST ""`, `PUT /:id`, `DELETE /:id`, `GET /:id/stats`, `GET /:id/api-keys`, `PUT /sort-order` |
| 管理账号 | `/api/v1/admin/accounts` | `GET ""`, `GET /:id`, `POST ""`, `PUT /:id`, `DELETE /:id`, `POST /:id/test`, `POST /:id/refresh`, `POST /:id/clear-error`, `POST /:id/clear-rate-limit`, `POST /:id/schedulable`, `POST /batch-delete`, `POST /batch-update` |
| 管理代理 | `/api/v1/admin/proxies` | `GET ""`, `GET /all`, `GET /:id`, `POST ""`, `POST /batch`, `PUT /:id`, `DELETE /:id`, `POST /batch-delete`, `POST /:id/test`, `GET /:id/accounts` |
| 管理 API Key | `/api/v1/admin/api-keys` | `GET ""`, `POST ""`, `PUT /:id`, `DELETE /:id`, `POST /:id/reset` |
| 管理订阅 | `/api/v1/admin/subscriptions` | `GET ""`, `POST /assign`, `POST /:id/extend`, `POST /:id/reset-quota`, `POST /:id/revoke`, `POST /:id/restore` |
| 管理兑换码/优惠码 | `/api/v1/admin/redeem-codes`, `/api/v1/admin/promo-codes` | 批量生成、列表筛选、统计、导出、作废、删除；优惠码 CRUD |
| 管理运维与审计 | `/api/v1/admin/usage`, `/monitors`, `/moderation`, `/audit-logs` | 全局用量、渠道健康巡检、内容审核规则、管理员写操作审计日志 |
| 系统设置与平台 | `/api/v1/admin/settings` | `GET ""`, `PUT ""`, `POST /test-smtp`, `GET /platforms` |
| AI 网关 | `/v1` | `POST /responses`, `POST /chat/completions`, `GET /models`, `GET /models/catalog`, `POST /images/generations`, `POST /images/edits`, `GET /usage`, `GET /dashboard/billing/*`, `GET /accTokens` |

> **遗留路由清理**：移除旧版 `/admin` 与 `/admin/api/*`、`/api/auth/*` 等过渡路由，全部统一到上述 `sub2api` 风格路由，避免双套路由并存造成维护混乱。

---

### 5.5 账号调度与代理绑定设计（`app/token_pool`）

1. **多分组同步**：`SyncPool()` 从 SQLite 加载所有 `platform='chatgpt'`、`status='active'`、`schedulable=1` 的账号，关联查询其 `account_groups` 得到 `GroupIDs []int64`，关联查询 `proxies`（仅当 `proxy.status == 'active'`）生成代理 URL；未绑定或代理停用时回退全局 `conf.GetApp().Proxy`。
2. **账号选择算法**：
   - 托管 API Key 必须绑定有效 `key.GroupID > 0`（缺失或对应分组停用时在 `V1Auth` 直接返回 `403`，绝不跳过分组筛选）；调度器仅筛选 `GroupIDs` 包含 `key.GroupID` 的账号；
   - 仅旧版直传模式或无库降级模式允许走默认活跃分组全池轮询；
   - 过滤掉 `ExpiresAt <= now`（但保留可 `refresh_token` 续期的候选）、`CanUseAt > now`（限流冷却中）以及 `InFlight >= Concurrency`（并发槽已满）的账号；
   - 按 `Priority` 升序分桶，同优先级内按最少活跃并发 + 轮询选取，借出时 `InFlight++`，请求结束后通过 release 回调 `InFlight--`。
3. **故障与限流回写**：
   - 上游返回 `429` 时解析 `Retry-After`/响应体冷却时间，同时更新内存池 `CanUseAt` 和数据库 `accounts.rate_limited_until`；
   - 上游返回 `401` 且自动 `refresh_token` 续期失败时，将账号标记为 `status='error'` 并记录 `error_message`；管理员可在后台点击"刷新 Token / 测活 / 清除错误 / 清除限流"恢复。

---

### 5.6 CPA 风格 API 格式转换层与多平台扩展口子（`app/translator` + `app/platform`）

完全参考 `CLIProxyAPI` 的 `sdk/translator` 与 `internal/translator` 分层设计：

#### 5.6.1 格式注册表（`app/translator`）

```go
type Format string

const (
    FormatOpenAIResponse Format = "openai-response" // 核心规范格式：标准 OpenAI Responses API
    FormatOpenAIChat     Format = "openai"          // OpenAI Chat Completions API
    FormatChatGPTWeb     Format = "chatgpt-web"     // ChatGPT Web 上游协议
    // 预留后续平台格式标识（当前不激活对应平台）
    FormatClaude         Format = "claude"
    FormatGemini         Format = "gemini"
    FormatCodex          Format = "codex"
)

type RequestTransform func(model string, rawJSON []byte, stream bool) ([]byte, error)
type ResponseStreamTransform func(ctx context.Context, model string, origReq, translatedReq, rawChunk []byte, state *any) [][]byte
type ResponseNonStreamTransform func(ctx context.Context, model string, origReq, translatedReq, rawResp []byte, state *any) []byte

type ResponseTransform struct {
    Stream    ResponseStreamTransform
    NonStream ResponseNonStreamTransform
}
```

- 提供线程安全的 `Registry`（含全局 `Default()` 与 `Register` / `TranslateRequest` / `TranslateStream` / `TranslateNonStream` / `HasRequestTransformer` / `HasResponseTransformer`）。
- 遵循 CPA 设计原则：**原始 JSON 字节流进出 + `state *any` 承载有状态流式状态机**，避免反复全量反序列化丢失扩展字段，且天然适配未来任意平台的非标准字段。

#### 5.6.2 以标准 Responses API 为中心的转换路径

```text
客户端请求:
  ├── POST /v1/responses         (FormatOpenAIResponse) ──┐
  └── POST /v1/chat/completions  (FormatOpenAIChat)       │
           │ TranslateRequest(openai -> openai-response)  ▼
           └───────────────────────────────────▶ 统一规范 Responses 管线
                                                          │
                       按 API Key 分组解析平台（当前仅启用 chatgpt）
                                                          ▼
                                            platform.Adapter.ExecuteResponses
                                          (输出标准 Responses 事件/响应对象)
                                                          │
           ┌──────────────────────────────────────────────┤
           ▼ (/v1/responses 直接写出标准 Responses SSE/JSON)
           ▼ (/v1/chat/completions 经 TranslateStream/NonStream(openai-response -> openai) 输出标准 Chat Completions)
```

- **标准 Responses API 语义对齐 CPA**：
  - 流式 SSE 严格按 OpenAI Responses 规范输出 `event: <type>\ndata: <json>\n\n`（并携带单调递增 `sequence_number`）：
    1. `response.created` → `response.in_progress`
    2. 思考内容（如有）：`response.output_item.added(reasoning)` → `response.reasoning_summary_part.added` → `response.reasoning_summary_text.delta` → `response.reasoning_summary_text.done` → `response.reasoning_summary_part.done` → `response.output_item.done`
    3. 文本内容：`response.output_item.added(message)` → `response.content_part.added(output_text)` → `response.output_text.delta` → `response.output_text.done` → `response.content_part.done` → `response.output_item.done`
    4. 工具调用：`response.output_item.added(function_call)` → `response.function_call_arguments.delta` → `response.function_call_arguments.done` → `response.output_item.done`
    5. 终止事件：`response.completed`（或 `response.incomplete` / `response.failed`），完整回填请求 echo 字段、`usage`（`input_tokens`、`output_tokens`、`output_tokens_details.reasoning_tokens`、`total_tokens`）及扩展会话字段（`conversation_id`、`message_id`）。
  - **双向 Chat Completions ↔ Responses 转换器**（参考 CPA `internal/translator/openai/openai/responses`）：
    - 请求 `openai -> openai-response`：完整映射 `messages`（含 system/developer/user/assistant/tool 及多模态 `image_url`）、`tools` 与旧版 `functions`/`function_call`、`tool_choice`、`response_format` → `text.format`、`max_tokens`/`max_completion_tokens` → `max_output_tokens`、`reasoning_effort` → `reasoning.effort`、`temperature`、`top_p`、`stream`、`conversation_id`/`parent_message_id`；
    - 响应 `openai-response -> openai`（流式 & 非流式）：有状态转换 `output_text.delta` → `delta.content`、`reasoning_summary_text.delta` → `delta.reasoning_content`、`function_call` → `delta.tool_calls`（按 index 对齐 `id`/`name`/`arguments`）、`response.completed` → `finish_reason`（`stop`/`tool_calls`/`length`）+ `usage` + `data: [DONE]\n\n`。

#### 5.6.3 平台注册表与"仅启用 ChatGPT"收口（`app/platform`）

- **当前仅启用 `chatgpt`**：
  - 实现 `app/platform/chatgpt` 适配器并在启动时注册为唯一启用平台，封装现有 ChatGPT Web 上游管线（Sentinel/PoW/Turnstile/SO、`/backend-api/f/conversation`、WebSocket handoff、会话亲和、自动续写、XML 工具调用、Codex 生图），以标准 Responses API 事件流/对象向上交付。
  - **流式工具调用策略（设计决策，兼容存量行为）**：`platform.Adapter.ExecuteResponses` 通过 `ExecutionOptions`（类似 CPA 的 `RequestEnvelope` 上下文）接收 `ToolStreamMode`：
    - `/v1/responses` 默认使用 `ToolStreamBufferAndRetry`（保留现有 `looksLikeToolRefusal` 最多 3 轮同会话重试，保证 Codex CLI 稳定性）；
    - `/v1/chat/completions` 默认使用 `ToolStreamIncremental`（保留增量流式文本透传与 `MAX_CONTINUE_COUNT` 自动续写，避免首字延迟回退）；
    - 两种模式均输出严格标准的 Responses API 事件流，再由 CPA 转换器按需转出。
  - **移除未提交草稿中的 `app/platform/openai`、`app/platform/anthropic`、`app/platform/gemini` 自动激活与不完整适配器**；仅在 `app/platform/platform.go` 保留它们作为 `Enabled: false` 的预留平台描述。
  - 管理端创建分组或账号时，服务端校验目标平台已启用（否则返回明确错误 `platform "<kind>" is reserved and not yet enabled`）；前端平台下拉列表展示所有平台，未启用平台置灰标注"预留接口（即将支持）"。
- **后续接入新平台的标准三步口子**（不改动路由、鉴权、计费与 `/v1/responses`、`/v1/chat/completions` 主流程）：
  1. 在 `app/translator/<platform>/responses/` 注册 `FormatOpenAIResponse <-> Format<Platform>` 的请求与流式/非流式响应转换器；
  2. 在 `app/platform/<platform>/` 实现 `platform.Adapter` 接口（执行上游 HTTP/SSE 请求并调用上述转换器输出标准 Responses API）；
  3. 在启动装配处通过空白导入或配置调用 `platform.RegisterAdapter(...)` 即可启用，管理端平台列表、分组、账号、代理绑定与网关路由自动生效。

---

### 5.7 前端架构设计（1:1 对标 `sub2api`，`web/frontend`）

#### 技术栈与构建嵌入
- **技术栈**：Vue 3.5 + TypeScript + Vite 6 + Tailwind CSS 3.4 + Pinia + Vue Router 4 + Chart.js (`vue-chartjs`)。
- **构建与嵌入**：`web/frontend` 构建输出到 `app/webui/dist`，由 `app/webui` 通过 `//go:embed all:dist` 嵌入二进制；Gin 在未匹配 `/api/v1/*`、`/v1/*`、`/health`、`/ping`、`/setup/*` 时自动提供静态文件或回退 `index.html`（支持 HTML5 History 路由）。
- **清理旧前端**：删除未提交草稿 `web/admin` 与 `app/adminui`，同步更新 `Dockerfile` 前端构建阶段指向 `web/frontend`。

#### 视觉设计系统（1:1 复刻 `sub2api`）
- **色彩**：主色 Teal/Cyan（`primary-500: #14b8a6`、`primary-600: #0d9488`），深色模式 `dark-950: #020617` / `dark-900: #0f172a` / `dark-800: #1e293b`，通过 `html.dark` 切换并持久化到 `localStorage`。
- **核心布局组件**：
  - `AuthLayout.vue`：全屏渐变底 + 三个 Teal 模糊光球 + 64px 细网格背景 + 居中 Logo/站点名/副标题 + `max-w-md` 毛玻璃卡片（`card-glass rounded-2xl p-8 shadow-glass`）+ 底部切换链接与版权。
  - `AppLayout.vue` + `AppSidebar.vue` + `AppHeader.vue`：桌面端可折叠侧边栏（`w-64` / `w-[72px]`）、移动端抽屉、Heroicons 线性 SVG 图标、底部明暗主题切换与折叠按钮；管理员侧边栏上方展示管理菜单、下方展示"我的账户"个人区，普通用户仅展示个人区。
  - `TablePageLayout.vue` + `BaseModal.vue` + `StatusBadge.vue` + `ToastContainer.vue` + `ConfirmDialog.vue`：统一的搜索栏、筛选下拉、分页器、弹窗表单与操作提示。

#### 路由与页面清单

- **认证与公开页（`AuthLayout`）**：
  - `/login`：邮箱 + 密码登录、忘记密码入口（按设置显示）、立即注册链接（按设置显示）、Turnstile 占位（无任何 API Key 登录入口）。
  - `/register`：邮箱 + 密码 + 确认密码 + 动态条件字段（邮箱验证码与 60s 倒计时发送、邀请码实时校验、优惠码实时奖励预览、Turnstile 校验）；关闭注册时展示关闭提示卡。
  - `/forgot-password` & `/reset-password`：发送重置验证码并重设密码。
- **用户端（`AppLayout`，登录可访问）**：
  - `/dashboard`：余额、并发上限、活跃订阅、总请求/Token 指标卡、近 7 天用量趋势折线图、模型消耗分布。
  - `/keys`：自助管理 API Key（新建、自定义 Key 选项、选择可用分组、限额/有效期/IP 黑白名单/限速、一键复制、状态启停、删除、展示 `/v1/responses` 与 `/v1/chat/completions` 快速接入示例）。
  - `/usage`：分页用量明细（按模型/API Key/时间筛选）。
  - `/subscriptions`：我的有效与历史分组订阅及日/周/月额度进度条。
  - `/redeem`：卡密兑换表单 + 历史兑换记录。
  - `/profile`：个人基本信息修改与修改密码。
- **管理员端（`AppLayout`，`role='admin'`）**：
  - `/admin/dashboard`：全局 KPI（用户数、活跃账号/限流/异常账号、分组数、在线代理、今日与累计请求/Token/费用）、趋势图、模型与分组用量排行。
  - `/admin/users`：用户列表（搜索/角色/状态筛选/分页）、新建与编辑（邮箱、用户名、密码、角色、状态、并发、允许的独占分组、备注）、余额充值/扣减弹窗、查看用户名下 API Key 与用量抽屉、批量禁用、删除。
  - `/admin/groups`：分组列表、新建/编辑/删除、平台选择（`chatgpt` 可选，其他平台标为预留不可选）、费率倍率、独占分组开关、计费模式（标准/订阅 + 日周月限额）、模型白名单、RPM 限制、排序值。
  - `/admin/accounts`：账号列表（按平台/分组/状态筛选）、新建/编辑 ChatGPT 账号（Access Token、Refresh Token、ID Token、Account ID、Team User ID、PUID、Email）、**多选账号分组绑定**、**代理绑定下拉**、优先级、并发数、可调度开关；行操作支持刷新 Token、在线测活、清除错误、解除限流、启停、删除及批量操作。
  - `/admin/proxies`：代理列表（显示协议、主机端口、绑定账号数、最近检测状态、延迟 ms、出口 IP/地区）、新建/编辑结构化表单、批量文本导入（每行一条代理 URL）、一键测速、查看已绑定账号弹窗、批量删除。
  - `/admin/api-keys`：全站 API Key 列表（按用户/分组/状态搜索筛选）、新建/编辑/重置 Key/删除。
  - `/admin/subscriptions`：全站订阅列表、给用户分配分组订阅、延期、重置周期用量、撤销/恢复。
  - `/admin/redeem` & `/admin/promo-codes`：批量生成兑换码（余额/订阅/并发/邀请码）、统计概览、导出文本/CSV、作废删除；注册优惠码管理。
  - `/admin/usage`：全站用量明细与统计筛选。
  - `/admin/monitors` & `/admin/moderation` & `/admin/audit-logs`：渠道巡检配置与手动触发、内容审核关键词/正则规则、管理员审计日志。
  - `/admin/settings`：分标签系统设置（基本站点信息、注册与安全开关、新用户默认配额与模型单价、SMTP 邮件配置与发送测试、平台扩展状态只读面板）。

---

## 6. 决策汇总（含用户拍板与我方默认裁决）

### 用户已确认决策
- **总体方案**：方案 A（Vue 3 + Tailwind 1:1 对标 `sub2api` 前端 + 单二进制内置 SQLite + CPA 风格转换层）。
- **开箱注册与计费策略**：默认关闭公开注册（`registration_enabled = false`）、默认模型单价为 `0`（仅记 Token 与用量日志，不拦余额），管理员可在「系统设置」一键开启开放注册、邀请码/邮箱验证及 USD 单价计费。

### 我方补充裁决（请审阅时一并核对）
1. **首启管理员策略**：沿用无交互自动引导（`CHAT2API_ADMIN_EMAIL` / `CHAT2API_ADMIN_PASSWORD` 优先，缺省生成 `admin@chat2api.local` + 随机密码写入 `conf/admin.credentials.txt`），不强迫浏览器跑多步安装向导。
2. **订阅分组严格隔离**：`subscription_type = "subscription"` 分组严格校验有效订阅与日/周/月限额，不静默回退扣减余额；`role == "admin"` 豁免 `standard` 分组零余额拦截。
3. **存储改造**：从旧草稿的"全表 DELETE/INSERT 快照"升级为参数化 SQL CRUD + SQLite 索引分页，彻底解决请求日志写入性能问题。
4. **遗留管理路由**：直接替换为 `/api/v1/*` + 根路径 `/` SPA，不再保留 `/admin/api/*` 兼容层（`/v1/*` 网关接口完全保持向后兼容）。
5. **非 ChatGPT 平台代码处理**：移除未提交草稿里提前启用的 `openai`/`anthropic`/`gemini` 适配器实现，改为干净的预留平台描述与 CPA 扩展规范，确保当前只支持 ChatGPT 且扩展口子清晰。
6. **API 契约与组件对齐边界**：`/api/v1/*` 与 `web/frontend` 保持本仓库前后端自洽，核心响应信封、分页、认证和资源 DTO 字段名与 `sub2api` 1:1 对齐，不背负非目标的支付/第三方 OAuth/Grok/S3 冗余字段。
7. **流式工具调用兼容**：`app/platform/chatgpt` 通过 `ExecutionOptions.ToolStreamMode` 同时保留 `/v1/responses` 的 Codex 工具拒答重试（`buffer_and_retry`）与 `/v1/chat/completions` 的实时流式输出与自动续写（`incremental`）。
8. **分组隔离与删除安全**：托管 API Key 强制绑定有效分组（`group_id > 0`）；删除仍被 API Key 或活跃订阅引用的分组时返回 `409 Conflict` 阻止误删。
9. **内容审核范围**：`moderation_rules` 收敛为请求侧审核（`request`），不在流式 SSE 响应中做跨 chunk 缓冲拦截。
10. **Serverless 兼容**：保留 `api/index.go` 在只读文件系统无 SQLite 时自动降级回退到环境变量网关模式。

---

## 7. 留给实施阶段（Builder）决定的事项

- `app/store`、`app/service`、`app/translator`、`web/frontend/src` 内部的具体文件拆分粒度与辅助函数命名。
- 中文界面为主，是否同时提供 `en-US` 切换按钮（预留 `vue-i18n` 或轻量词典结构）。
- 单元测试与集成测试的具体用例编排（但至少须覆盖：注册/登录/JWT 刷新与撤销、多分组账号调度与代理绑定、CPA `openai <-> openai-response` 流式与非流式互转、旧 SQLite 库平滑迁移、前端 TypeScript 校验与 Vite 生产构建）。
