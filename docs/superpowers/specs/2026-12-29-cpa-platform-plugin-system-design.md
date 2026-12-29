# Chat2API 平台插件系统设计文档（参考 CPA 插件模式）

**日期**：2026-12-29  
**范围**：后端 `pkg/pluginsdk`、`app/platform`、`app/pluginhost`、`app/store`、`app/service`、`app/router`、`plugins/openai-compat` 及前端「平台插件中心」与动态账号凭证表单  
**前置设计**：[2026-12-28-codex2api-frontend-redesign-design.md](./2026-12-28-codex2api-frontend-redesign-design.md)

---

## 1. 背景、目标与非目标

### 1.1 背景与意图
当前 `chat2api` 的平台注册表（`app/platform/platform.go`）仍以硬编码列表 `baseDescriptors` 维护，`chatgpt` 为唯一启用的内置适配器；前端「系统设置 → 已启用平台」仅展示只读卡片，无法在运行时扩展新平台。

用户需求是：**参考 `router-for-me/CLIProxyAPI`（CPA）的插件架构，将平台扩展彻底插件化——后续新增 OpenAI、Claude、Gemini 或任意自定义上游平台时，无需修改或重新编译 `chat2api` 核心代码，只需通过后台安装外部插件包即可即插即用。**

### 1.2 目标
1. **统一插件契约**：内置 `chatgpt` 与所有外部安装插件共享同一套平台元信息（`Manifest`）、能力标记、配置 Schema 与账号凭证表单 Schema。
2. **外部插件包即插即用**：支持通过后台上传 `.zip` 插件包、从直链 URL 下载 `.zip`、对接 CPA 兼容的 `registry.json` 插件商店一键安装/更新，以及直接接入已运行的远程插件 HTTP 服务。
3. **保留 `CGO_ENABLED=0` 与静态 Alpine 部署**：不破坏 `lan-108` 现有 `FROM alpine:latest` 单静态二进制构建与容器重启持久化（`/app/conf/plugins/`）。
4. **插件作者零重复造轮子**：`chat2api` 宿主统一接管多用户鉴权、分组路由、账号优先级/并发调度、代理绑定、429 限流冷却、401 异常标记、Token 计费、审计日志以及 `/v1/chat/completions ↔ /v1/responses` CPA 双向协议转换；外部插件只需实现标准 Responses API 执行、模型列举、测活与可选续期。
5. **前端零改代码扩展新平台**：后台提供 Studio 风格的「平台插件」管理页（已安装插件、插件商店、安装弹窗、配置弹窗、实时日志弹窗），并且「上游账号」「账号分组」「巡检任务」自动读取已启用插件的元信息与 `credential_schema` 动态渲染表单。
6. **端到端可验证示例插件**：提供轻量 Go SDK（`pkg/pluginsdk`）和一套可直接编译打包、真正可用的 `plugins/openai-compat` 外部插件（兼容任意 OpenAI API / 中转站上游），闭环验证安装、启用、建分组/加账号、测活与 `/v1/responses` + `/v1/chat/completions` 网关调用。

### 1.3 非目标（Non-Goals）
- 不直接二进制加载 CPA 的 `.so`/`.dll` C-ABI 共享库（避免破坏 `CGO_ENABLED=0` + Alpine musl 静态部署与进程崩溃隔离）。
- 不在本期内置 OpenAI / Anthropic / Gemini 的硬编码适配器到主程序；外部平台统一以独立插件形态交付（本期交付 `plugins/openai-compat` 作为首套官方参考外部插件）。
- 不改变既有 `chatgpt` 平台的对话、工具调用、生图、Session 续期和 `token_pool` 调度行为（100% 向后兼容）。

### 1.4 失败底线（Anti-Goals）
- 第三方插件崩溃、超时、返回非法 JSON 或内存泄漏，绝不能导致 `chat2api` 主服务退出或阻塞其他平台请求。
- 插件子进程绝不能继承宿主敏感环境变量（JWT 密钥、管理员密码、SQLite 凭据等）。
- `.zip` 解压绝不允许 Zip Slip 路径穿越或炸弹解压撑爆磁盘。
- 仍被分组或账号引用的插件不允许被静默卸载导致悬空引用。

---

## 2. 架构方案对比与决策

| 方案 | 机制 | 优势 | 代价 / 淘汰原因 |
|---|---|---|---|
| **方案 A（选定）** | **受管子进程插件（本地回环 HTTP+SSE）+ 可选远程 HTTP 插件 + CPA 风格 `.zip` / `registry.json` 规范** | 100% 保留 `CGO_ENABLED=0` 与 Alpine 镜像；强崩溃隔离；支持 Go / Python / Node / Rust 任意语言编写；原生透传标准 Responses SSE；同一套协议同时兼容本地安装包与远程独立服务 | 增加轻量进程管理器（启动/探活/重启/日志）；本地回环多 `<0.3ms` 延迟 |
| 方案 B | 仅远程 HTTP 外部适配服务（无本地进程） | 宿主最简单 | 无法「上传/点击安装插件包即插即用」，每次新平台都要手工编排独立容器 |
| 方案 C | C-ABI 动态共享库（`.so`/`.dll`）进程内加载 | 零 IPC 开销 | 破坏 `CGO_ENABLED=0` Alpine 部署；跨平台编译门槛高；插件 panic 直接拖垮主进程 |

**决策**：采用 **方案 A**（用户已确认）。通过 `runtime: "process" | "remote" | "builtin"` 统一三类插件运行态，并使 `registry.json` 索引格式与 `<id>_<version>_<goos>_<goarch>.zip` + `checksums.txt` 命名规范对齐 CPA `CLIProxyAPI-Plugins-Store`。

---

## 3. 插件包规范、清单（`plugin.json`）与商店索引（`registry.json`）

### 3.1 `plugin.json` 清单 Schema
每个插件包根目录必须包含 `plugin.json`：

```json
{
  "schema_version": 1,
  "id": "openai-compat",
  "kind": "openai-compat",
  "display_name": "OpenAI Compatible",
  "version": "1.0.0",
  "description": "接入任意 OpenAI API / 兼容中转站，统一提供标准 Responses 与 Chat Completions 接口",
  "author": "chat2api",
  "homepage": "https://github.com/...",
  "repository": "https://github.com/...",
  "license": "MIT",
  "runtime": "process",
  "entrypoint": "openai-compat",
  "min_host_version": "1.0.0",
  "capabilities": {
    "responses": true,
    "chat": true,
    "streaming": true,
    "tools": true,
    "images": false,
    "refresh": false,
    "models": true
  },
  "config_schema": [
    {
      "key": "default_base_url",
      "label": "默认上游 Base URL",
      "type": "url",
      "required": false,
      "default": "https://api.openai.com/v1",
      "placeholder": "https://api.openai.com/v1",
      "description": "账号未单独填写 Base URL 时使用此地址"
    },
    {
      "key": "default_wire_mode",
      "label": "默认上游协议模式",
      "type": "select",
      "required": false,
      "default": "chat_completions",
      "options": [
        { "label": "Chat Completions (/v1/chat/completions)", "value": "chat_completions" },
        { "label": "Responses API (/v1/responses)", "value": "responses" }
      ],
      "description": "账号未单独指定协议模式时使用此默认值；兼容中转站推荐 chat_completions"
    },
    {
      "key": "timeout_sec",
      "label": "上游请求超时（秒）",
      "type": "number",
      "default": 120
    }
  ],
  "credential_schema": [
    {
      "key": "access_token",
      "label": "API Key",
      "type": "password",
      "required": true,
      "secret": true,
      "placeholder": "sk-...",
      "target": "access_token"
    },
    {
      "key": "base_url",
      "label": "自定义 Base URL（可选）",
      "type": "url",
      "required": false,
      "placeholder": "https://api.openai.com/v1",
      "target": "base_url"
    },
    {
      "key": "wire_mode",
      "label": "上游协议模式（可选覆盖）",
      "type": "select",
      "required": false,
      "default": "",
      "options": [
        { "label": "跟随插件默认", "value": "" },
        { "label": "Chat Completions (/v1/chat/completions)", "value": "chat_completions" },
        { "label": "Responses API (/v1/responses)", "value": "responses" }
      ],
      "target": "extra"
    },
    {
      "key": "organization",
      "label": "Organization ID（可选）",
      "type": "text",
      "required": false,
      "target": "extra"
    }
  ]
}
```

#### 字段约束
- `schema_version`：固定为 `1`。
- `id` 与 `kind`：满足 CPA 插件 ID 规则 `^[a-z0-9][a-z0-9._-]{0,63}$`（统一小写）；`chatgpt` 为内置保留 `id`/`kind`，外部插件不得覆盖或抢占已安装 `kind`。
- `min_host_version`：可选 semver 字符串（如 `"1.0.0"`）。宿主将 `version.txt` 中的版本规范化（剥离前缀 `release-` 与 `v`，如 `release-v1.0.8` → `1.0.8`）后进行严格 semver 比较；若插件要求高于当前宿主版本，安装时返回 `400 Bad Request` 明确提示版本不兼容。
- `runtime`：`"builtin"`（仅宿主内部）、`"process"`（默认，拉起包内 `entrypoint` 可执行文件）、`"remote"`（不启动子进程，连接管理员指定的外部 HTTP Endpoint）。
- `entrypoint`：`runtime == "process"` 时必填，相对路径且必须在插件解压目录内（允许 `./bin/foo` 或 `foo`，Windows 自动兼容 `.exe`），宿主安装时自动校验文件存在并 `chmod 0755`。
- `credential_schema` 字段 `target`：
  - `"access_token"` / `"refresh_token"` / `"session_token"` / `"base_url"` / `"email"` / `"account_id"` / `"team_user_id"`：直接映射到 `accounts` 表对应字段；
  - `"extra"`（或省略）：写入 `accounts.extra[key]`；
  - `secret: true` 的字段在编辑账号回显时脱敏不回传明文，留空表示保持原值（同时适用于内置字段与 `extra[key]`）；
  - **按平台动态校验必填凭证（设计决策）**：`store.CreateAccount` 仅对 `chatgpt` 平台强校验 `access_token` 非空并解析 JWT 过期时间；对外部插件平台放开 `access_token` 必填限制，由管理层 `V1AdminCreateAccount` 根据目标插件的 `credential_schema` 动态校验每个 `required: true` 字段（支持无 Key 本地端点如 Ollama/vLLM、仅 Session Token 或自定义 AK/SK `extra` 字段）。
- `config_schema` 支持字段类型：`text | password | url | number | boolean | select | textarea`（`select` 通过 `options: [{label, value}]` 定义选项）；`secret: true` 字段落库于 `plugins.config_json`，对外 API 返回时以 `secret_fields_configured: string[]` 提示已配置、明文置空，更新时留空不覆盖已有密文。

### 3.2 `.zip` 打包规范与 CPA 商店索引（`registry.json`）
完全兼容 CPA `CLIProxyAPI-Plugins-Store` 规范，同时支持可选直链 `download_url` 方便私有仓库或局域网镜像站：

```json
{
  "schema_version": 1,
  "plugins": [
    {
      "id": "openai-compat",
      "name": "OpenAI Compatible",
      "version": "1.0.0",
      "description": "兼容任意 OpenAI API 上游平台",
      "author": "chat2api",
      "repository": "https://github.com/example/chat2api-plugin-openai",
      "homepage": "https://github.com/example/chat2api-plugin-openai",
      "license": "MIT",
      "tags": ["provider", "openai"],
      "assets": {
        "linux_amd64": {
          "url": "https://.../openai-compat_1.0.0_linux_amd64.zip",
          "sha256": "..."
        }
      }
    }
  ]
}
```

- **解析资产优先级**：
  1. 若商店条目提供 `assets["<goos>_<goarch>"]`，直接使用其 `url` 与 `sha256`；
  2. 否则按 CPA 规范从 `repository` 的 GitHub Releases 最新 tag（`v<version>`）拉取 `<id>_<version>_<goos>_<goarch>.zip` 与 `checksums.txt`，校验 SHA-256 匹配后再解压安装。
- 系统设置新增 `plugin_store_url`（默认留空表示仅使用本地上传 / URL 安装；配置任意 HTTP/HTTPS `registry.json` URL 后，「插件商店」页自动加载列表，支持缓存 5 分钟与手动刷新）。

---

## 4. 插件运行时通信协议（HTTP + SSE）与 `pkg/pluginsdk`

### 4.1 宿主 → 子进程启动约定
宿主在启动 `runtime == "process"` 插件前：
1. 在 `127.0.0.1:0` 探测/分配一个空闲回环地址（或由子进程监听 `127.0.0.1:0` 并在首行 stdout 输出 `CHAT2API_PLUGIN_READY={"addr":"127.0.0.1:41234"}` — **采用子进程向 stdout 输出单行 JSON 就绪握手**，彻底避免端口探测与绑定之间的 TOCTOU 竞争！）。
2. 生成随机 32 字节 hex `CHAT2API_PLUGIN_TOKEN`。
3. 以最小化白名单环境变量拉起子进程：
   - 保留：`PATH`, `HOME`, `TMPDIR`, `TZ`, `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`, `http_proxy`, `https_proxy`, `no_proxy`；
   - 注入：`CHAT2API_PLUGIN_TOKEN`, `CHAT2API_PLUGIN_DATA_DIR`, `CHAT2API_PLUGIN_CONFIG`（JSON 字符串），`CHAT2API_PLUGIN_HOST_VERSION`；
   - **明确禁止透传**宿主所有其他环境变量。
4. 等待子进程在 10 秒内打印 `CHAT2API_PLUGIN_READY={"addr":"127.0.0.1:<port>"}` 并通过 `GET /v1/plugin/health` 检查。

### 4.2 统一 HTTP + SSE 端点契约
所有请求携带 `Authorization: Bearer <token>`（`runtime == "remote"` 使用管理员在接入时配置的共享密钥，允许为空若仅内网可信）；所有 JSON 响应均为 UTF-8。

| 方法与路径 | 请求体 | 响应 | 说明 |
|---|---|---|---|
| `GET /v1/plugin/manifest` | 无 | `Manifest` JSON | 校验插件元数据与版本 |
| `GET /v1/plugin/health` | 无 | `{"status":"ok","version":"..."}` | 宿主启动就绪与每 30 秒探活 |
| `POST /v1/plugin/models` | `{"credentials": Credentials, "config": map}` | `{"models": [Model]}` | 返回平台模型列表（供 `/v1/models` 与巡检） |
| `POST /v1/plugin/test` | `{"credentials": Credentials, "config": map}` | `{"ok": bool, "latency_ms": int64, "error": string}` | 账号测活（供 `V1AdminTestAccount` 与巡检） |
| `POST /v1/plugin/refresh` | `{"credentials": Credentials, "config": map}` | `{"access_token": string, "refresh_token": string, "session_token": string, "expires_at": int64, "extra": map}` | 可选续期（`capabilities.refresh == true` 时启用） |
| `POST /v1/plugin/responses` | `{"credentials": Credentials, "config": map, "request": <raw OpenAI Responses JSON>, "stream": bool, "tool_stream_mode": string}` | 非流式：`application/json`（标准 `responses.Response`）；流式：`text/event-stream`（每条 `data: <responses.Event JSON>\n\n`，结束 `data: [DONE]\n\n`） | 核心执行端点；出错时返回对应 HTTP 状态码（如 `401`/`429`/`502`）与 `{"error":{"message":"...","code":"...","retry_after_sec":60,"invalid_credentials":false,"retryable":false}}` |

### 4.3 `pkg/pluginsdk`（真正零外部依赖 Go SDK）
新增 `pkg/pluginsdk` 包，**仅依赖 Go 标准库与纯标准库的 `chat2api/app/types/responses`**（严禁引入 `gin`、SQLite 或宿主包，确保外部插件独立编译二进制小巧、无第三方依赖传递）：
- 契约类型统一定义在 `pkg/pluginsdk`：`Manifest`、`SchemaField`、`SchemaOption`、`Capabilities`、`Credentials`、`Model`、`TestResult`、`RefreshResult`、`UpstreamError`；宿主 `app/platform` 通过 Go type alias（`type Credentials = pluginsdk.Credentials` 等）直接复用，零重复定义且与现有代码 100% 兼容。
- 定义 `Plugin` 接口：
  ```go
  type Plugin interface {
      Manifest() Manifest
      Models(ctx context.Context, req ModelsRequest) ([]Model, error)
      TestAccount(ctx context.Context, req TestRequest) (TestResult, error)
      ExecuteResponses(ctx context.Context, req ExecuteRequest, emit func(responses.Event) error) (*responses.Response, error)
  }
  type RefreshablePlugin interface {
      RefreshAccount(ctx context.Context, req RefreshRequest) (*RefreshResult, error)
  }
  ```
- 提供 `pluginsdk.Serve(p Plugin)`：自动监听 `127.0.0.1:0`（或 `--addr` 供 remote 模式独立运行）、执行常量时间 Bearer Token 校验、打印 `CHAT2API_PLUGIN_READY` 就绪行、提供 SSE 流式写出与优雅退出（响应 `SIGTERM`/`SIGINT`）。
- 提供 `pluginsdk.UpstreamError{StatusCode, Message, Code, RetryAfterSec, InvalidCredentials, Retryable}`：便于插件精准把 `429` 冷却时间、凭据失效（`invalid_credentials`）与可切换重试（`retryable`）语义透传给宿主。

---

## 5. 宿主架构与核心链路集成

### 5.1 扩展 `app/platform`
保留原有 `Adapter` 接口向后兼容，复用 `pkg/pluginsdk` 纯标准库契约类型（type alias）并扩展可选接口与描述符字段：
- 通过 type alias 复用 `PluginManifest = pluginsdk.Manifest`、`SchemaField = pluginsdk.SchemaField`、`SchemaOption = pluginsdk.SchemaOption`、`Capabilities = pluginsdk.Capabilities`、`Credentials = pluginsdk.Credentials`、`Model = pluginsdk.Model`、`TestResult = pluginsdk.TestResult`、`RefreshResult = pluginsdk.RefreshResult`；
- 新增 `AccountTester`（`TestAccount(ctx, creds) (TestResult, error)`）与 `AccountRefresher`（`RefreshAccount(ctx, creds) (*RefreshResult, error)`）可选接口（ChatGPT 内置与外部插件均可实现）；
- `Descriptor` 扩展为同时兼容原有前端字段与新插件元信息：
  `Kind`, `ID`, `DisplayName`, `Version`, `Author`, `Runtime`, `Enabled`, `BuiltIn`, `Status` (`active | disabled | error`), `Description`, `Capabilities`, `CredentialSchema`, `ConfigSchema`。
- **移除硬编码 `openai / anthropic / gemini` 占位项**：`platform.Descriptors()` 仅返回实际注册的内置插件（`chatgpt`）+ 已安装外部插件。`platform.RegisterPlugin(entry)` / `platform.UnregisterPlugin(kind)` 动态维护注册表。

### 5.2 SQLite 持久化与目录布局（`app/store`）
在 `app/store/schema.go` 新增 `plugins` 表：
```sql
CREATE TABLE IF NOT EXISTS plugins (
  id TEXT PRIMARY KEY,
  kind TEXT UNIQUE NOT NULL,
  display_name TEXT NOT NULL DEFAULT '',
  version TEXT NOT NULL DEFAULT '',
  runtime TEXT NOT NULL DEFAULT 'process',
  source TEXT NOT NULL DEFAULT 'upload',
  endpoint_url TEXT NOT NULL DEFAULT '',
  auth_token TEXT NOT NULL DEFAULT '',
  binary_path TEXT NOT NULL DEFAULT '',
  install_dir TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  manifest_json TEXT NOT NULL DEFAULT '{}',
  config_json TEXT NOT NULL DEFAULT '{}',
  enabled INTEGER NOT NULL DEFAULT 1,
  status TEXT NOT NULL DEFAULT 'installed',
  last_error TEXT NOT NULL DEFAULT '',
  installed_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);
```
- 插件安装目录位于 `<filepath.Dir(store.Path())>/plugins/<id>/`（在 `108` 容器内即 `/app/conf/plugins/<id>/`，随宿主机卷持久化）。
- `system_settings` 新增 `plugin_store_url` 配置项（空字符串默认）。

### 5.3 插件宿主引擎（`app/pluginhost`）
新增独立包 `app/pluginhost`（通过 `app/app.go` 在 `initManagementStore` 之后初始化，并注册到 `cleanups` 栈确保进程优雅退出）：
1. **Installer（安装与校验）**：
   - 支持 3 种安装来源：上传 `.zip`（multipart，单文件上限 `64 MB`）、URL 下载 `.zip`（支持可选 `sha256` 校验）、CPA 商店 `registry.json` 按 `id` 自动解析当前 `runtime.GOOS`/`runtime.GOARCH` 资产与 `checksums.txt` 校验；
   - 解压安全守卫：拒绝含 `..` / 绝对路径 / 符号链接的 Zip Entry；解压总字节上限 `128 MB`、文件数上限 `500`；
   - 先解压到临时目录 `.<id>.staging-<rand>`，解析并校验 `plugin.json`，确认不与 `chatgpt` 或其他不同 `id` 的 `kind` 冲突，再原子替换至 `<pluginsDir>/<id>/`（支持同 `id` 平滑升级：先停旧进程 → 替换文件 → 若原为启用状态则拉起新进程）。
2. **Supervisor（子进程管理）**：
   - 每个运行中的 `process` 插件持有独立 `processInstance`：PID、监听地址、一次性 Bearer Token、启动时间、最近 200 行 stdout/stderr 环形日志缓冲、健康状态与错误原因；
   - 每 30 秒探活 `/v1/plugin/health`；异常退出时按指数退避（1s → 2s → 4s → 8s → 16s）自动重启，60 秒内连续崩溃 5 次则停止重启并将状态置为 `error`，记录最后 stderr 便于后台排错；
   - 停用或宿主机退出时发送 `SIGTERM`，最多等待 5 秒后强制 `SIGKILL`。
3. **HTTPAdapter（桥接为 `platform.Adapter` + `AccountTester` + `AccountRefresher`）**：
   - 将 `ExecuteResponses` 转发到 `POST http://<addr>/v1/plugin/responses`（或 `remote` Endpoint）；
   - 流式模式逐行读取标准 SSE `data: ...` 并反序列化为 `responses.Event` 调用 `emit(ev)`，同时捕获 `response.completed` 中的完整 `*responses.Response`（含 `Usage`）返回给网关结算层；
   - 非流式模式解析 `responses.Response` 返回；
   - 对非 2xx 响应解析 `UpstreamError{StatusCode, Message, Code, RetryAfterSec, InvalidCredentials, Retryable}` 并包装返回，供网关精确区分 `429` 冷却、`401`/凭据失效标记与 `5xx` 故障转移。

### 5.4 多平台通用账号调度器（`app/service/platform_scheduler.go`）
保持 `chatgpt` 继续走成熟的 `token_pool` + `chatgpt_backend` 链路零回归；针对所有 **非 ChatGPT 的插件平台**，新增通用账号调度器：
- 按 `(platform == kind, status == 'active', schedulable == true, rate_limited_until <= now, group matches key.GroupID)` 从 `store` 选出候选账号；
- 按 `priority ASC` 排序，在同优先级内按最少当前在途并发数 + 轮询负载均衡选择账号，并受每个账号的 `concurrency` 槽位限制（内存 `sync.Mutex` 计数并在 `defer` 释放）；
- 构造 `*platform.Credentials`（含解析后的 `ProxyURL`、全局代理回退、`BaseURL`、`AccessToken`/`RefreshToken`/`SessionToken` 与完整 `Extra`），写入 `opts.Credentials` 并调用 `setGatewayAccountID(c, acc.ID)`；
- **上游错误处理与故障转移策略（设计决策）**：
  - `429`：按 `RetryAfterSec`（默认 60s）调用 `st.SetAccountRateLimit(acc.ID, until)` 冷却该账号，并在尚未写出任何流式字节前自动切换下一个候选账号重试（最多重试 1 次）；
  - `401` 或插件显式标记 `UpstreamError.InvalidCredentials == true`：调用 `st.SetAccountError(acc.ID, err.Error())` 标记凭据失效，并在尚未写出流式字节前自动切换下一个候选账号重试（最多 1 次）；
  - `403`（未标记 `InvalidCredentials == true`）：视为单模型权限、WAF/地区限制或内容策略拒绝，**不永久禁用账号**，直接将 `403` 透传返回给调用方，避免误杀健康号池；
  - `502`/`503`/`504` 或插件标记 `Retryable == true`（且尚未写出流式字节）：不禁用账号，自动切换下一个候选账号重试（最多 1 次）；
- 请求完成后复用现有 `settleGatewayResponseUsage` 与 `recordGatewayUsage` 完成扣费、配额累计、24h 健康分桶与用量日志落库。

### 5.5 既有网关与管理端点适配
1. **`GET /v1/models` 与 `/v1/models/catalog`**（`app/service/models.go`）：
   - 当请求绑定的分组平台为 `chatgpt` 时走现有逻辑；
   - 当为外部插件平台时，取该平台/分组下任一可用账号凭证调用 `adapter.Models(ctx, creds)`（带 2 分钟内存缓存，无账号时也传空凭证允许插件返回静态目录），再叠加 `allowedModelsForRequest(c)` 分组白名单过滤后输出标准 OpenAI `/v1/models` 与 Codex catalog 格式。
2. **`POST /v1/images/generations` 与 `POST /v1/images/edits`**（`app/service/images.go`，设计决策）：
   - 本期图像接口保持与 `responses.go` 一致，仅 `chatgpt` 平台开放；`guardImageRequest` 显式校验 `kind == platform.ChatGPT`，若 API Key 绑定的是外部插件平台分组，直接返回 `501 Not Implemented`（提示该平台暂不支持图像接口），彻底避免误落入 ChatGPT `token_pool` 并错误计费。`capabilities.images` 在清单中保留，供后续扩展 `/v1/plugin/images` 使用。
3. **`POST /api/v1/admin/accounts/:id/test` 与 `/refresh`**（`app/service/v1_admin_resources.go`）：
   - `chatgpt` 保持原逻辑；
   - 外部插件账号调用 `AccountTester.TestAccount` / `AccountRefresher.RefreshAccount`，自动更新账号状态（清错或标错）、刷新落库新令牌与 `expires_at` 并记入审计日志。
4. **`runMonitorCheck`**（`app/service/ops.go`）：
   - 外部插件优先调用 `AccountTester.TestAccount`，未实现时回退 `adapter.Models`。
5. **`validateEnabledPlatform` 与账号创建/更新校验**（`app/service/v1_admin_resources.go`、`app/store/repo_accounts.go`）：
   - `validateEnabledPlatform` 动态检查 `platform.IsEnabled(kind)`，错误信息列出当前全部已启用平台名称，不再写死 `only chatgpt is enabled`；
   - `V1AdminCreateAccount` 对外部插件按其 `credential_schema` 动态校验必填凭证字段；`V1AdminUpdateAccount` 对 `secret: true` 且提交为空的 `extra` 字段自动保留数据库原值。

---

## 6. 管理员插件 API 契约（`/api/v1/admin/plugins*`）

全部受 `middleware.AdminAuth` + `middleware.AdminAudit` 保护：

| 方法与路径 | 说明 |
|---|---|
| `GET /api/v1/admin/plugins` | 返回所有插件列表（内置 `chatgpt` + 全部已安装外部插件，含运行状态、PID、uptime、能力、脱敏配置、绑定分组数与账号数） |
| `POST /api/v1/admin/plugins/install/upload` | `multipart/form-data` 上传 `.zip` 插件包安装或升级 |
| `POST /api/v1/admin/plugins/install/url` | JSON `{"url","sha256?","enable?"}` 从直链安装 `.zip` 插件包 |
| `POST /api/v1/admin/plugins/install/remote` | JSON `{"endpoint_url","auth_token?","enable?"}` 探测远端 `/v1/plugin/manifest` 并注册远程插件 |
| `POST /api/v1/admin/plugins/:id/enable` | 启用插件（`process` 模式拉起子进程并注册 `platform.Adapter`） |
| `POST /api/v1/admin/plugins/:id/disable` | 停用插件（停止子进程并从 `platform` 摘除，拒绝内置 `chatgpt`） |
| `POST /api/v1/admin/plugins/:id/reload` | 重启插件子进程 / 重新拉取远端 Manifest |
| `PUT /api/v1/admin/plugins/:id/config` | 保存插件配置（按 `config_schema` 校验，留空密文字段保留原值，并自动触发插件重启生效） |
| `GET /api/v1/admin/plugins/:id/logs` | 返回受管子进程最近 200 行 stdout/stderr 日志 |
| `DELETE /api/v1/admin/plugins/:id` | 卸载插件（禁止卸载内置 `chatgpt`；若仍有分组或账号绑定该 `kind`，返回 `409 Conflict` 并提示具体绑定数量） |
| `GET /api/v1/admin/plugin-store` | 读取配置的 `plugin_store_url`（支持 `?refresh=1`），返回可用商店插件、本地是否已安装及是否存在可升级版本 |
| `POST /api/v1/admin/plugin-store/:id/install` | 按商店索引下载当前 OS/Arch `.zip` 并校验 `checksums.txt` / `sha256` 安装或升级 |

同时保留 `GET /api/v1/admin/settings/platforms` 向后兼容，返回当前全部已启用平台及其 `credential_schema` 供各下拉框使用。

---

## 7. 前端 Studio UI 设计

严格遵循既有 `codex2api` Beautiful Studio 视觉规范与本地前端规范（零原生 `<select>`、零侧边抽屉、全部居中 `BaseModal` + 右对齐操作钮、零旧色阶残留）：

1. **新增侧栏入口与页面 `/admin/plugins`（「平台插件」）**：
   - 在侧栏「系统」分组下新增「平台插件」（图标 `layers`），`CommandPalette` 同步收录；
   - 「系统设置 → 已启用平台」Tab 改为「平台插件概览」，展示当前已启用插件卡片并提供一键跳转「前往平台插件中心管理」按钮（避免两处重复维护）。
   - `/admin/plugins` 采用双 Tab `page-tab-bar`：
     - **已安装插件**：卡片网格展示内置 `ChatGPT (Web)`（标注 `内置` 不可卸载）与所有外部插件；每卡显示名称、`kind`、版本、运行态徽章（`本地进程 · PID` / `远程服务`）、实时状态胶囊（`运行中` / `已停用` / `异常`）、能力标签（Responses / 流式 / Tools / 续期）、绑定分组/账号数、右上角 `UiSwitch` 启停开关，以及底部幽灵按钮（`配置`、`日志`、`重启`、`卸载`）。
     - **插件商店**：顶部显示当前商店源 URL（提供编辑保存 `plugin_store_url` 弹窗 + 刷新按钮）与搜索框；展示商店插件卡片，标出「已安装 / 有更新 / 未安装」，支持一键安装或升级。
   - **安装外部插件弹窗**（居中 `BaseModal`）：内置 3 段 `SegmentedPillGroup`：
     - `上传 .zip`（拖拽/文件选择 + 实时展示文件名与大小 + 立即启用 `UiSwitch`）
     - `从 URL 安装`（`.zip` 下载地址 + 可选 SHA-256 校验值 + 立即启用 `UiSwitch`）
     - `接入远程服务`（远程插件 Base URL + 可选 Bearer Token + 立即启用 `UiSwitch`）
   - **插件配置弹窗**（居中 `BaseModal`）：按 `config_schema` 动态渲染 `input` / `password`（已配置提示）/ `UiSwitch` / `UiSelect` / `textarea`。
   - **插件运行日志弹窗**（居中 `BaseModal`，`width="xl"`）：等宽终端视图展示最近 200 行日志，支持刷新与一键复制。
2. **动态账号表单（`AccountsView.vue`）**：
   - 新建/编辑账号弹窗顶部平台选择 `UiSelect` 动态列出所有已启用平台；
   - 选中 `chatgpt` 时保持现有全部 ChatGPT 专属字段与 Session JSON 自动解析不变；
   - 选中任意外部插件平台时，自动按该插件的 `credential_schema` 渲染字段（含必填标记、占位提示、脱敏密码框、下拉或开关），保存时自动按 `target` 归入 `access_token` / `base_url` / `extra` 等字段，彻底实现**安装新插件后无需改一行前端代码即可添加、编辑、测活该平台账号**。

---

## 8. 官方参考外部插件（`plugins/openai-compat`）与打包工具

在仓库根目录下新建独立目录 `plugins/openai-compat/`（与主程序解耦，仅引用 `pkg/pluginsdk`）：
- `plugins/openai-compat/main.go`：实现完整 `pluginsdk.Plugin`：
  - `Manifest()`：声明 `kind: "openai-compat"`, `min_host_version: "1.0.0"`, `config_schema`（`default_base_url`, `default_wire_mode`: `chat_completions | responses`, `timeout_sec`）, `credential_schema`（`access_token`, `base_url`, `wire_mode` 账号级覆盖, `organization`, `extra_headers_json`）；
  - `Models()`：调用上游 `GET <base_url>/models`（支持代理 `creds.ProxyURL`）并映射为 `[]pluginsdk.Model`；
  - `TestAccount()`：探测上游 `/models` 并返回真实耗时与状态；
  - `ExecuteResponses()`：按账号 `extra["wire_mode"]`（若为空则回退插件全局 `default_wire_mode`，默认 `chat_completions`）自动分流，支持同一个 `openai-compat` 插件下混用 `/v1/responses` 与仅支持 `/v1/chat/completions` 的中转站：
    - `responses` 模式：直接代理到上游 `POST <base_url>/responses`（流式透传标准 SSE 事件并解析最终 `completed` 对象，非流式直接解析 `responses.Response`）；
    - `chat_completions` 模式：自动将标准 Responses 请求转换为上游 `POST <base_url>/chat/completions` 并将上游流式/非流式响应实时转为标准 `responses.Event` / `responses.Response`（含文本、reasoning、tool_calls 与真实 token usage）！
- `scripts/build-plugin.sh`：一键交叉编译指定插件（支持 `GOOS`/`GOARCH`）并打包为标准 `<id>_<version>_<goos>_<goarch>.zip` + `checksums.txt`。

---

## 9. 验收与测试策略

1. **后端单元测试与竞态测试（`go test -race -count=1 ./...`）**：
   - `pkg/pluginsdk`：Bearer Token 校验、流式 SSE 与非流式响应、错误处理与优雅关闭；
   - `app/pluginhost`：Zip Slip 拦截、文件数/体积超限拦截、SHA-256 校验（成功与失败）、真子进程拉起/就绪握手/健康检查/日志读取/崩溃退避/停止卸载、远程插件模式、商店 `registry.json` 解析；
   - `app/service` 端到端集成测试：安装并启用一个真实外部插件（使用 `httptest` 模拟上游 OpenAI 服务器），通过管理 API 创建绑定该插件平台的分组与账号 → 测试账号 `POST /api/v1/admin/accounts/:id/test` → 调用 `/v1/models` → 分别调用 `/v1/responses`（流式+非流式）与 `/v1/chat/completions`（验证 CPA 翻译层无缝衔接外部插件）→ 断言扣费、用量日志与 24h 健康统计全部准确 → 断言有绑定分组/账号时卸载被 409 拒绝，清理后可顺利卸载。
2. **前端验证**：
   - 静态守卫测试（零原生 `<select>`、零旧色阶、零侧边抽屉）、`vue-tsc --noEmit` 0 错误、`vite build` 0 错误。
3. **实机部署与验证**：
   - 交叉编译主程序 + `openai-compat_1.0.0_linux_amd64.zip`，部署到 `lan-108` 验证 `/health` 与后台插件上传安装全流程。
