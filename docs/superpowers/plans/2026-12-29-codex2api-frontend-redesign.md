# Chat2API `codex2api` 风格前端重构 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在保留现有 Vue 3 + Pinia + Vue Router + Tailwind CSS 架构与全部多用户/后台管理业务的前提下，按 `james-6-23/codex2api` 风格彻底重构前端视觉体系、无顶栏可折叠壳层、`⌘K` 命令面板、主题外观工坊、指挥中心仪表盘、双视图账号管理与自定义 UI 组件体系，并补齐轻量向后兼容的 Go 后端 24h 健康与互斥号池统计。

**Architecture:** 以 OKLCH 语义 CSS 变量（`styles/themes.css`）作为全站唯一颜色与圆角/阴影来源，覆盖 8 套双模主题预设；通过模块级 `overlayStack` 统一协调居中 `BaseModal`、Portal 悬浮 `UiSelect` 与 `⌘K` `CommandPalette` 的 `Esc` 捕获、焦点锁与滚动锁；Go 后端仅做 ~70 行向后兼容遥测增强（失败请求 0 扣费记日志、`GET /api/v1/admin/dashboard/health` 24h 分桶与互斥号池计数），所有其余 `/api/v1/*` 契约不变。

**Tech Stack:** Go 1.27 + Gin + SQLite (`modernc.org/sqlite`); Vue 3.5 + Pinia 2.3 + Vue Router 4.5 + Tailwind CSS 3.4 + Chart.js 4.4 / vue-chartjs + Vite 6 + TypeScript 5.7.

**Spec:** [docs/superpowers/specs/2026-12-28-codex2api-frontend-redesign-design.md](file:///Users/wunk/code/golang/chat2api/docs/superpowers/specs/2026-12-28-codex2api-frontend-redesign-design.md)

## Global Constraints

- **零侧边抽屉**：全站严禁任何右侧/侧边滑出 `Drawer` / `Sheet`（仅移动端窄屏主导航「更多」菜单除外）；全部新建、编辑与只读详情均用视口居中三段式 `BaseModal`，底部操作按钮一律右对齐（`justify-end`，次/危险在左，主操作在最右），遮罩禁止 `backdrop-filter: blur()`。
- **零原生 `<select>`**：`web/frontend/src/views/` 与 `web/frontend/src/components/` 中不得出现任何 `<select>`，统一使用 Portal 悬浮 `UiSelect.vue`。
- **单一语义令牌**：零旧色阶残留（禁止 `dark-900`/`dark-800`/`dark-700`/`bg-teal-`/`from-primary-500`）；暗色模式光学降低字重约 40 单位；浅色根画布不透明。
- **工具栏等高与防溢出**：同一 `.toolbar` 内搜索框、`UiSelect`、`SegmentedPillGroup` 与按钮严格等高（桌面 `40px`、移动 `44px`，实测误差 `<= 1px`）；全站保留 `overscroll-behavior-y: none; overscroll-behavior-x: auto;`；全部 SPA `<RouterLink>` 设 `draggable="false"`、`-webkit-user-drag: none`、鼠标点击 `blur()` 与滚动容器内 `:focus-visible` 内描边。
- **数据真实与安全边界**：仅展示已启用的 ChatGPT 平台；无上限数值禁画满格虚假进度条；严禁将含 Token/密码的表单草稿写入 `localStorage`；时间格式化统一锁定 `timeZone: 'Asia/Shanghai'` 与 `tabular-nums`。
- **验收底线**：`go test -race -count=1 ./...` 100% 通过，`npm run typecheck && npm run build` 0 错误，静态守卫测试 0 违规，并在真实浏览器覆盖 `1920×1080`、`1440×900`、`1280×800`、`768×1024`、`390×844` 零水平溢出与 0 控制台报错。

## Review Focus

1. **失败请求记日志不得扣费或消耗额度**：Task 1 记录 `4xx`/`5xx` 网关失败请求到 `usage_logs` 时，必须保证用户 `balance`、`api_keys.quota_used` 与订阅窗口用量严格不变，且不把 `cost_usd` 算成负数或非零（由 Task 1 Go 单测锁定）。
2. **旧版/损坏的 `localStorage` 主题键值平滑迁移与兜底**：升级用户本地可能留存旧键 `chat2api_theme="dark"` 或非法 `chat2api_color_theme="unknown"`，初始化必须无缝迁移为合法主题（兜底 `'studio'`）而不抛异常或无样式渲染（由 Task 2 单测锁定）。
3. **多层浮层 `Esc` 捕获隔离与模态打开时屏蔽 `⌘K`**：在 `BaseModal` 内展开 `UiSelect` 后按 `Esc`，只能关闭 `UiSelect` 而不能连带关掉 `BaseModal`；任意 `BaseModal`/`ConfirmDialog` 打开时按 `⌘K` 不得叠开 `CommandPalette`（由 Task 3 与 Task 4 单测及浏览器走查锁定）。
4. **分页跳页输入框与全局输入样式优先级冲突**：全局表单样式绝不能把 `.pagination-bar input.pagination-jump` 撑宽到 `100%` 导致「跳至 / [1] / 页」折成多行（由 Task 3 CSS 复合选择器守卫及 Task 8 实测几何盒断言锁定）。
5. **切换筛选条件隐藏已勾选项导致批量误删**：在 `AccountsView` / `UsersView` / `ProxiesView` 切换状态或分组筛选时，必须自动清除不可见的 `selectedIds`，防止批量删除误伤不可见条目（由 Task 6 逻辑及 Task 8 交互走查锁定）。

---

## File Structure Map

### Go Backend (Task 1)
- Modify: `app/store/repo_ops.go` — 新增互斥号池字段（`HealthyAccounts`、`InactiveAccounts`）与 `DashboardHealth(hours int)` 小时分桶查询。
- Modify: `app/service/v1_admin_ops.go` — 新增 `V1AdminDashboardHealth`。
- Modify: `app/router/router.go` — 注册 `GET /api/v1/admin/dashboard/health`。
- Modify: `app/service/responses.go`, `app/service/completions.go`, `app/service/images.go` — 网关错误分支落库 `4xx`/`5xx`（0 token / 0 扣费）。
- Test: `app/store/review_fixes_test.go`, `app/service/review_fixes_test.go`。

### Frontend Foundation & Theme Studio (Tasks 2–4)
- Create: `web/frontend/src/styles/themes.css` — OKLCH `studio` 默认主题 + 7 套预设主题与几何/阴影令牌。
- Create: `web/frontend/src/lib/overlayStack.ts` — 模块级浮层栈（统一管理 `body.overflow`、顶层 `Esc`、`⌘K` 屏蔽与焦点归还）。
- Create: `web/frontend/src/lib/themeCatalog.ts` — 8 套主题元信息、缩略图配色与存储迁移纯函数（可在 Node 下直接单测）。
- Create: `web/frontend/src/components/ui/UiSelect.vue`, `UiSwitch.vue`, `SegmentedPillGroup.vue`, `PageHeader.vue` — 零原生 `<select>` 共享基础控件。
- Create: `web/frontend/src/components/layout/MobileNavBar.vue`, `CommandPalette.vue` — 移动端浮动顶栏/底栏与 `⌘K` 命令面板。
- Create: `web/frontend/src/views/common/ThemeSettingsView.vue` — `/theme` 主题外观工坊页。
- Create: `web/frontend/scripts/themeAndFormat.test.mjs`, `web/frontend/scripts/ui-conventions.test.mjs` — 自动化前端单测与静态合规守卫。
- Modify: `web/frontend/tailwind.config.js`, `src/style.css`, `index.html`, `src/main.ts`, `src/stores/app.ts`, `src/utils/format.ts`, `src/api/http.ts`, `src/api/admin.ts`, `src/types/api.ts`, `src/router/index.ts`, `src/components/layout/AppLayout.vue`, `AppSidebar.vue`, `TablePageLayout.vue`, `src/components/common/BaseModal.vue`, `ConfirmDialog.vue`, `Pagination.vue`, `StatusBadge.vue`, `ToastContainer.vue`, `TrendChart.vue`, `src/components/icons/Icon.vue`。
- Remove: `web/frontend/src/components/layout/AppHeader.vue`（桌面无顶栏架构替代）。

### Frontend Views (Tasks 5–7)
- Create: `web/frontend/src/components/dashboard/KpiCard.vue`, `SystemHealthBar.vue`, `RecentRequestsCard.vue`。
- Modify: `views/admin/DashboardView.vue`, `AccountsView.vue`, `UsersView.vue`, `GroupsView.vue`, `ProxiesView.vue`, `ApiKeysView.vue`, `SubscriptionsView.vue`, `RedeemView.vue`, `UsageView.vue`, `OpsView.vue`, `SettingsView.vue`。
- Modify: `views/user/DashboardView.vue`, `KeysView.vue`, `UsageView.vue`, `SubscriptionsView.vue`, `RedeemView.vue`, `ProfileView.vue`。
- Modify: `components/layout/AuthLayout.vue`, `views/auth/LoginView.vue`, `RegisterView.vue`, `ForgotPasswordView.vue`, `ResetPasswordView.vue`。

---

### Task 1: Backend Dashboard Telemetry & Mutually Exclusive Pool Counts (Go TDD)

**Files:**
- Modify: `app/store/repo_ops.go:75-100,195-225`
- Modify: `app/service/v1_admin_ops.go:40-80`
- Modify: `app/router/router.go:130-150`
- Modify: `app/service/responses.go:80-115`
- Modify: `app/service/completions.go:95-120`
- Modify: `app/service/images.go:70-175`
- Test: `app/store/review_fixes_test.go`, `app/service/review_fixes_test.go`

**Interfaces:**
- Consumes: `store.SettleRequestUsage`, `service.recordGatewayUsage`, `service.upstreamErrorStatus`
- Produces:
  - `store.AdminDashboardStats` 新增字段 `HealthyAccounts int64 json:"healthy_accounts"`、`InactiveAccounts int64 json:"inactive_accounts"`（保留 `ActiveAccounts` 向后兼容），满足 `HealthyAccounts + RateLimitedAccounts + ErrorAccounts + InactiveAccounts == TotalAccounts`
  - `store.DashboardHealthBucket { BucketUnix int64, Success int64, Errors4xx int64, Errors5xx int64 }`
  - `store.DashboardHealthSummary { Hours int, TotalSuccess int64, Total4xx int64, Total5xx int64, SuccessRate float64, Buckets []DashboardHealthBucket }`
  - `(s *Store) DashboardHealth(hours int) DashboardHealthSummary`
  - HTTP endpoint: `GET /api/v1/admin/dashboard/health?hours=24`（AdminAuth 保护）

- [ ] **Step 1: Write failing store & service tests**

在 `app/store/review_fixes_test.go` 追加：
- `TestDashboardStatsMutuallyExclusiveAccountBuckets`：创建 4 个账号（正常可调度、正常但 `rate_limited_until = now+3600`、异常 `status="error"` 且带过期限流、停用 `schedulable=false`），断言 `TotalAccounts == 4`、`HealthyAccounts == 1`、`RateLimitedAccounts == 1`、`ErrorAccounts == 1`、`InactiveAccounts == 1` 且四项之和等于 `TotalAccounts`。
- `TestDashboardHealthAggregatesHourlyBuckets`：写入 `status_code=200`（2 条）、`429`（1 条）、`502`（1 条），调用 `st.DashboardHealth(24)`，断言 `len(res.Buckets) == 24`、`TotalSuccess == 2`、`Total4xx == 1`、`Total5xx == 1`、`SuccessRate == 50`。

在 `app/service/review_fixes_test.go` 追加：
- `TestFailedGatewayRequestLogsStatusWithoutChargingBalance`（锁定 Review Focus #1）：注册返回错误的 mock adapter（无部分用量），设置单价与用户余额 `5.0`，请求 `/v1/responses` 与 `/v1/chat/completions` 后断言：
  1. `usage_logs` 写入 `status_code >= 400` 且 `cost_usd == 0`；
  2. 用户 `balance` 保持 `5.0`，API Key `quota_used == 0`；
  3. 调用 `GET /api/v1/admin/dashboard/health?hours=24` 返回 `200` 且 `total_5xx >= 2`。

- [ ] **Step 2: Run tests to verify they fail (RED)**

Run: `go test -count=1 -run "TestDashboardStatsMutuallyExclusiveAccountBuckets|TestDashboardHealthAggregatesHourlyBuckets|TestFailedGatewayRequestLogsStatusWithoutChargingBalance" ./app/store ./app/service`
Expected: FAIL（字段/方法未定义或失败请求未落库）。

- [ ] **Step 3: Implement backend telemetry changes**

1. 在 `app/store/repo_ops.go`：
   - 扩展 `AdminDashboardStats` 新增 `HealthyAccounts` 与 `InactiveAccounts`；
   - 在 `DashboardStats` 中使用 `CASE` 优先级（`status='error'` → `status!='active' OR schedulable=0` → `rate_limited_until > now` → `healthy`）确保四分类严格互斥，同时保留 `ActiveAccounts`（`status='active' AND schedulable=1`）兼容既有调用方；
   - 实现 `(s *Store) DashboardHealth(hours int) DashboardHealthSummary`：`hours` 钳位在 `[1, 168]`（默认 `24`），按当前整点对齐生成 `hours` 个连续小时桶，单条 SQL 按 `(created_at / 3600) * 3600` 分组统计 `status_code < 400`、`400..499`、`>= 500`。
2. 在 `app/service/v1_admin_ops.go` 新增 `V1AdminDashboardHealth(c *gin.Context)`，在 `app/router/router.go` 管理员组下注册 `adm.GET("/dashboard/health", service.V1AdminDashboardHealth)`。
3. 在 `app/service/responses.go`、`app/service/completions.go`、`app/service/images.go` 的错误返回分支（尚未结算部分用量时），调用 `recordGatewayUsage(c, model, path, stream, 0, 0, 0, 0, time.Since(start).Milliseconds(), statusCode)` 记录真实状态码且 0 扣费。

- [ ] **Step 4: Run Go race tests to verify GREEN**

Run: `go test -race -count=1 ./app/store ./app/service ./app/router`
Expected: PASS（0 失败，0 竞态）。

---

### Task 2: Semantic Theme Tokens, Multi-Theme Store, `overlayStack`, `http.ts` `AbortSignal` & Formatters

**Files:**
- Create: `web/frontend/src/styles/themes.css`
- Create: `web/frontend/src/lib/themeCatalog.ts`
- Create: `web/frontend/src/lib/overlayStack.ts`
- Create: `web/frontend/scripts/themeAndFormat.test.mjs`
- Modify: `web/frontend/tailwind.config.js`
- Modify: `web/frontend/src/style.css`
- Modify: `web/frontend/index.html`
- Modify: `web/frontend/src/main.ts`
- Modify: `web/frontend/src/stores/app.ts`
- Modify: `web/frontend/src/utils/format.ts`
- Modify: `web/frontend/src/api/http.ts`
- Modify: `web/frontend/src/api/admin.ts`
- Modify: `web/frontend/src/types/api.ts`

**Interfaces:**
- Produces:
  - `lib/themeCatalog.ts`: `export type ThemeMode = 'light' | 'dark' | 'system'`, `export type ColorThemeId = 'studio' | 'github' | 'vercel' | 'apple' | 'notion' | 'stripe' | 'chatgpt' | 'tokyo-night'`, `export interface ColorThemePreset`, `export const COLOR_THEMES: ColorThemePreset[]`, `export function resolveStoredTheme(rawMode: string | null, rawColor: string | null, legacyTheme: string | null): { mode: ThemeMode; color: ColorThemeId }`
  - `lib/overlayStack.ts`: `export function pushOverlay(id: symbol, kind: 'modal' | 'command' | 'menu'): void`, `export function popOverlay(id: symbol): void`, `export function isTopOverlay(id: symbol): boolean`, `export function hasBlockingOverlay(): boolean`（用于 `CommandPalette` 抑制 `⌘K` 及仪表盘轮询暂停）
  - `stores/app.ts`: 新增 `themeMode`, `colorTheme`, `setThemeMode(mode)`, `setColorTheme(id)`, `resetTheme()`，保留 `dark`, `toggleTheme()` 兼容
  - `api/http.ts`: `RequestOptions` 新增 `signal?: AbortSignal`
  - `api/admin.ts`: 新增 `getDashboardHealth: (hours = 24, signal?: AbortSignal) => http.get<DashboardHealthSummary>('/api/v1/admin/dashboard/health', { hours }, false, signal)` 与 `getDashboardRealtime(signal?: AbortSignal)`
  - `utils/format.ts`: `formatDateTime` / `formatClockTime` / `formatHourLabel` 显式锁定 `timeZone: 'Asia/Shanghai'`；`copyToClipboard` 同步调用栈内优先挂载 `[role="dialog"]` 避免焦点陷阱吞复制

- [ ] **Step 1: Write failing Node tests for theme migration, overlayStack, and Asia/Shanghai formatting**

创建 `web/frontend/scripts/themeAndFormat.test.mjs`（使用 `node:test` + `node:assert/strict`）：
- 测试 `resolveStoredTheme(null, null, 'dark')` 迁移为 `{ mode: 'dark', color: 'studio' }`（锁定 Review Focus #2）；
- 测试 `resolveStoredTheme('invalid', 'deleted-theme', null)` 兜底为 `{ mode: 'system', color: 'studio' }`；
- 测试 `overlayStack` 压入 modal A、再压入 menu B 后：`isTopOverlay(B) === true`、`isTopOverlay(A) === false`、`hasBlockingOverlay() === true`；弹出 B 后 `isTopOverlay(A) === true`、`hasBlockingOverlay() === true`；再弹出 A 后 `hasBlockingOverlay() === false`（锁定 Review Focus #3 核心栈行为）。

- [ ] **Step 2: Run test to verify it fails (RED)**

Run: `cd web/frontend && node --experimental-strip-types --test scripts/themeAndFormat.test.mjs`
Expected: FAIL（模块不存在）。

- [ ] **Step 3: Implement tokens, theme catalog, overlay stack, store, API types & formatters**

1. 编写 `src/styles/themes.css`：定义 `:root` 默认 Studio（OKLCH 浅色/暗色）及 `.theme-studio` / `.theme-github` / `.theme-vercel` / `.theme-apple` / `.theme-notion` / `.theme-stripe` / `.theme-chatgpt` / `.theme-tokyo-night` 的全部语义颜色、圆角与 `--bui-shadow-card/raised/overlay`；暗色模式加入光学降字重（正文与控件）。
2. 更新 `tailwind.config.js` 将语义色（`background`, `foreground`, `card`, `popover`, `primary`, `secondary`, `muted`, `accent`, `destructive`, `border`, `input`, `ring`, `sidebar`）映射到 CSS 变量；更新 `index.html` body 类改为 `bg-background text-foreground antialiased`。
3. 重写 `src/style.css`：引入 `./styles/themes.css`；配置 `overscroll-behavior-y: none; overscroll-behavior-x: auto;`、`a[href] { -webkit-user-drag: none; }`、`th, td { text-align: start; }`、`p { text-wrap: pretty; }`、统一 `40px`（移动 `44px`）`.toolbar` 控件样式、基于语义令牌的 `.btn` / `.btn-primary` / `.btn-secondary` / `.btn-ghost` / `.btn-danger` / `.card` / `.input` / `.table-head` / `.table-row` / `.page-tab-bar`，以及 `.pagination-bar input.pagination-jump` 复合选择器定宽规则（`width: 3.25rem`）。
4. 更新 `src/main.ts`：保留滚轮防误改 `number` 监听，并新增 `window.addEventListener('vite:preloadError', () => window.location.reload())`。
5. 实现 `src/lib/themeCatalog.ts`、`src/lib/overlayStack.ts`，更新 `src/stores/app.ts`、`src/utils/format.ts`、`src/api/http.ts`、`src/api/admin.ts`、`src/types/api.ts`。

- [ ] **Step 4: Verify unit tests and typecheck pass (GREEN)**

Run: `cd web/frontend && node --experimental-strip-types --test scripts/themeAndFormat.test.mjs && npm run typecheck`
Expected: PASS（全部单测通过，0 TS 错误）。

---

### Task 3: Shared UI Primitives (`UiSelect`, `UiSwitch`, `SegmentedPillGroup`, `PageHeader`, `BaseModal`, `Pagination`, `Toast`, `Icon`, `TablePageLayout`) & Static Convention Guard

**Files:**
- Create: `web/frontend/src/components/ui/UiSelect.vue`
- Create: `web/frontend/src/components/ui/UiSwitch.vue`
- Create: `web/frontend/src/components/ui/SegmentedPillGroup.vue`
- Create: `web/frontend/src/components/ui/PageHeader.vue`
- Create: `web/frontend/scripts/ui-conventions.test.mjs`
- Modify: `web/frontend/src/components/common/BaseModal.vue`
- Modify: `web/frontend/src/components/common/ConfirmDialog.vue`
- Modify: `web/frontend/src/components/common/Pagination.vue`
- Modify: `web/frontend/src/components/common/StatusBadge.vue`
- Modify: `web/frontend/src/components/common/ToastContainer.vue`
- Modify: `web/frontend/src/components/icons/Icon.vue`
- Modify: `web/frontend/src/components/layout/TablePageLayout.vue`

**Interfaces:**
- Consumes: `lib/overlayStack.ts`, `styles/themes.css` 语义令牌
- Produces:
  - `UiSelect.vue`: props `{ modelValue: string | number; options: Array<{ label: string; value: string | number; description?: string; disabled?: boolean }>; placeholder?: string; disabled?: boolean; searchable?: boolean; searchPlaceholder?: string; size?: 'sm' | 'md'; widthClass?: string }`, emits `update:modelValue`, `search`（支持远程检索）
  - `UiSwitch.vue`: props `{ modelValue: boolean; disabled?: boolean; label?: string }`, emits `update:modelValue`
  - `SegmentedPillGroup.vue`: props `{ modelValue: string | number; options: Array<{ label: string; value: string | number; icon?: string; count?: number; disabled?: boolean }>; size?: 'sm' | 'md'; ariaLabel?: string }`, emits `update:modelValue`
  - `PageHeader.vue`: props `{ title: string; description?: string; refreshing?: boolean; showRefresh?: boolean }`, slots `title-adornment`, `actions`, emits `refresh`
  - `BaseModal.vue`: props 新增 `dirty?: boolean`（关闭/Esc 时若 `dirty` 为真先弹出内联确认条防误丢，不写 `localStorage`），接入 `overlayStack` + `Tab` 焦点锁 + 焦点归还 + 纯色半透明遮罩（无 `backdrop-blur`）
  - `Pagination.vue`: props `{ page: number; pages: number; total: number; pageSize?: number; pageSizeOptions?: number[] }`, emits `change: [page: number]`, `update:pageSize: [size: number]`

- [ ] **Step 1: Write UI convention guard script (RED initially until full migration)**

创建 `web/frontend/scripts/ui-conventions.test.mjs`：
- 扫描 `src/components/ui/` 与 `src/components/common/` 检查：`BaseModal.vue` 不含 `backdrop-blur`、`UiSelect.vue` 使用 `Teleport to="body"` 并在 `capture` 阶段拦截 `Escape`（`stopImmediatePropagation`）、`style.css` 存在 `.pagination-bar input.pagination-jump` 复合选择器（锁定 Review Focus #3/#4）；
- 提供 `--strict-views` 参数模式（在 Task 7 完成后强制执行）：扫描全站 `src/views/` 与 `src/components/`，断言 **0 个原生 `<select`**、**0 个 `dark-900`/`dark-800`/`bg-teal-`/`from-primary-500`**、**0 个 `Drawer`/`Sheet` 侧边抽屉**。

- [ ] **Step 2: Run base guard check to verify RED before implementing shared primitives**

Run: `cd web/frontend && node --test scripts/ui-conventions.test.mjs`
Expected: FAIL（`UiSelect.vue` 缺失、`BaseModal.vue` 含 `backdrop-blur`）。

- [ ] **Step 3: Build all shared UI primitives & upgrade common components**

1. 扩展 `Icon.vue`：补全 Studio 风格闭合 SVG 路径（`palette`, `layoutGrid`, `list`, `sliders`, `sparkles`, `command`, `monitor`, `arrowRight`, `chevronDown`, `rotateCcw`, `filter`, `clock`, `checkCircle`, `alertTriangle`, `info`, `externalLink`, `layers`, `moreHorizontal`），统一 `vertical-align: -0.125em`。
2. 实现 `UiSelect.vue`（Teleport 面板 `z-[1700]`、自动上下翻转、触发器宽对齐、`options.length >= 9` 或 `searchable` 时展示搜索框、`ArrowDown/Up/Home/End/Enter` + `capture` `Esc` 拦截 + `overlayStack` 注册）。
3. 实现 `UiSwitch.vue`、`SegmentedPillGroup.vue`（`h-10` 单行不折行）、`PageHeader.vue`。
4. 重写 `BaseModal.vue`（接入 `overlayStack`、移除遮罩 `backdrop-blur`、`Tab/Shift+Tab` 焦点锁、关闭归还焦点、`dirty` 内存确认拦截）、`ConfirmDialog.vue`、`Pagination.vue`（`UiSelect` 条数切换 + 智能页码 + 单行 `nowrap` 跳页输入）、`StatusBadge.vue`、`ToastContainer.vue`（错误 `6.5s`、截断折行防撑破）、`TablePageLayout.vue`（集成 `PageHeader` 与 `.toolbar`）。

- [ ] **Step 4: Run guard check & typecheck (GREEN)**

Run: `cd web/frontend && node --test scripts/ui-conventions.test.mjs && npm run typecheck`
Expected: PASS（基础组件守卫全部通过，0 TS 错误）。

---

### Task 4: `codex2api` No-Topbar Collapsible Shell, Mobile Nav, `⌘K` Command Palette & Appearance Studio (`/theme`)

**Files:**
- Create: `web/frontend/src/components/layout/MobileNavBar.vue`
- Create: `web/frontend/src/components/layout/CommandPalette.vue`
- Create: `web/frontend/src/views/common/ThemeSettingsView.vue`
- Modify: `web/frontend/src/components/layout/AppLayout.vue`
- Modify: `web/frontend/src/components/layout/AppSidebar.vue`
- Modify: `web/frontend/src/router/index.ts`
- Remove: `web/frontend/src/components/layout/AppHeader.vue`

**Interfaces:**
- Consumes: `stores/app.ts`（`themeMode`, `colorTheme`, `COLOR_THEMES`, `sidebarCollapsed`）, `lib/overlayStack.ts`, `BaseModal.vue`, `ConfirmDialog.vue`, `PageHeader.vue`, `SegmentedPillGroup.vue`
- Produces:
  - 路由 `/theme`（所有已登录用户可见，支持管理员与普通用户）
  - 侧栏版本弹窗（展示站点版本、已启用平台 `chatgpt` 与对外网关 Base URL，全站唯一版本号入口）
  - `CommandPalette.vue`（全局 `⌘K`/`Ctrl+K`，受 `hasBlockingOverlay()` 保护）

- [ ] **Step 1: Add layout & command-palette assertions to `scripts/ui-conventions.test.mjs`**

补充静态守卫断言：
- `AppSidebar.vue` 中所有导航链接带 `draggable="false"` 且不含 `AppHeader` 引用；
- `CommandPalette.vue` 在响应 `⌘K` 前检查 `hasBlockingOverlay()`（锁定 Review Focus #3）；
- `router/index.ts` 注册了 `/theme` 路由并在 `afterEach` 同步 `document.title`。

- [ ] **Step 2: Run guard test to verify RED**

Run: `cd web/frontend && node --test scripts/ui-conventions.test.mjs`
Expected: FAIL。

- [ ] **Step 3: Implement shell, sidebar, mobile nav, command palette & `/theme` Appearance Studio**

1. 重写 `AppLayout.vue`：移除 `AppHeader`，改用 `lg:grid-cols-[var(--admin-layout-columns)]`（`264px ↔ 64px`，`380ms cubic-bezier(0.32,0.72,0,1)`），挂载 `AppSidebar`、`MobileNavBar`、`CommandPalette` 与版本信息 `BaseModal`。
2. 重写 `AppSidebar.vue`：四段式全高 `h-dvh` 侧栏——品牌 Logo + 站点名 + 唯一版本胶囊、`⌘K` 快速搜索按钮 + 折叠按钮、分组导航（管理员：概览 / 资产 / 运营 / 系统 + 我的账户；普通用户：工作台 / 权益与设置，带 `3px` 左侧激活条、`draggable="false"`、点击 `blur()`、内描边焦点环）、底部在线状态/头像余额入口 + 明暗切换 + `ConfirmDialog` 确认退出；删除旧 `AppHeader.vue`。
3. 实现 `MobileNavBar.vue`：`< lg` 浮动圆角顶栏 + 底部 4 主入口 + 「更多」居中导航菜单弹窗。
4. 实现 `CommandPalette.vue`：按角色动态过滤路由 + 8 套主题与明暗切换快捷命令 + 「导入 Session JSON」（导航至 `/admin/accounts?action=import`），键盘 `↑/↓/Enter/Esc` 完整操作，打开阻断弹窗时自动屏蔽 `⌘K`。
5. 实现 `views/common/ThemeSettingsView.vue`：复刻 `codex2api` `ThemeSettings.tsx`——顶部双栏工作台（当前主题特征 + Light/Dark/System 缩略模式卡 + 实时 CSS 变量驱动的迷你控制台预览窗）+ 底部可搜索/按分类筛选的 8 套主题预设卡片网格 + 「恢复默认」。
6. 更新 `router/index.ts` 注册 `/theme` 并在 `router.afterEach` 更新 `document.title`。

- [ ] **Step 4: Verify guard test & typecheck (GREEN)**

Run: `cd web/frontend && node --test scripts/ui-conventions.test.mjs && npm run typecheck`
Expected: PASS。

---

### Task 5: Command Center Dashboards (`admin/DashboardView` & `user/DashboardView`) + Telemetry Widgets

**Files:**
- Create: `web/frontend/src/components/dashboard/KpiCard.vue`
- Create: `web/frontend/src/components/dashboard/SystemHealthBar.vue`
- Create: `web/frontend/src/components/dashboard/RecentRequestsCard.vue`
- Modify: `web/frontend/src/components/common/TrendChart.vue`
- Modify: `web/frontend/src/views/admin/DashboardView.vue`
- Modify: `web/frontend/src/views/user/DashboardView.vue`

**Interfaces:**
- Consumes: `adminApi.getDashboardStats`, `getDashboardRealtime(signal)`, `getDashboardTrend(days)`, `getDashboardModels(days)`, `getDashboardGroups(days)`, `getDashboardHealth(24)`, `listUsage({ page: 1, page_size: 8 })`; `userApi.getDashboardStats/Trend/Models/listUsage`; `hasBlockingOverlay()`
- Produces:
  - `KpiCard.vue`（支持内联 SVG `SmoothSparkline` 曲线或 `AvailabilityRing` 环形图 + 双列底栏细分指标）
  - `SystemHealthBar.vue`（24 小时 Statuspage 竖条健康柱 + 悬停/点击详情气泡 + 24h 成功率徽章）
  - `RecentRequestsCard.vue`（最近 8 条网关请求表 + 状态码语义胶囊 + 「查看全部」链接）

- [ ] **Step 1: Upgrade `TrendChart.vue` to read active CSS theme variables reactively**

重写 `TrendChart.vue`：监听 `appStore.dark` 与 `appStore.colorTheme`，通过 `getComputedStyle(document.documentElement)` 读取 `--color-primary`、`--color-border`、`--color-muted-foreground` 与 `--color-popover` 动态着色面积曲线与自定义 Tooltip，保证切换 8 套主题任意颜色时图表即时匹配。

- [ ] **Step 2: Build `KpiCard.vue`, `SystemHealthBar.vue`, and `RecentRequestsCard.vue`**

1. `KpiCard.vue`：完整复刻 `codex2api` `DashboardKpiGrid` 视觉——顶部淡径向色晕、图标芯片、`28–31px` `tabular-nums` 主数值、右侧 SVG 平滑贝塞尔 Sparkline 或可用率环形图、底部 2 列带竖分割线明细。
2. `SystemHealthBar.vue`：基于 `DashboardHealthSummary` 渲染 24 条状态柱（`success / (success + errors_4xx + errors_5xx)` 连续绿→琥珀→红插值；无请求显示弱化灰），悬浮显示 `Asia/Shanghai` 整点区间、成功/4xx/5xx 数量与成功率。
3. `RecentRequestsCard.vue`：渲染 8 行紧凑表（时间、模型/路径、用户/Key、账号 ID、状态码胶囊、耗时、Tokens、费用），空态虚线框与加载骨架占位。

- [ ] **Step 3: Redesign `views/admin/DashboardView.vue` and `views/user/DashboardView.vue`**

1. `admin/DashboardView.vue`：`PageHeader` + 实时池胶囊 + `7天 / 14天 / 30天` `SegmentedPillGroup` + 刷新按钮；Row 1 四张 `KpiCard`（账号池使用 `healthy_accounts / total_accounts`）；Row 2 `1.6fr : 1fr` 非对称双栏（左周期趋势主卡含总量/日均/峰值摘要，右严格互斥 4 段号池进度条 + 可切换热门模型/分组 Top 5）；Row 3 `SystemHealthBar`；Row 4 `RecentRequestsCard`；启用 15s `/realtime` 静默轮询（切后台或 `hasBlockingOverlay()` 时自动暂停，卸载或重入时 `AbortController.abort()`）。
2. `user/DashboardView.vue`：同样采用 `PageHeader` + `7天 / 14天 / 30天` 周期切换 + 4 张 `KpiCard`（账户余额、今日请求/Sparkline、累计 Token/Sparkline、API Keys & 费用）+ `1.6:1` 趋势图与模型分布 + 最近 8 条个人调用流。

- [ ] **Step 4: Run typecheck & build verification**

Run: `cd web/frontend && npm run typecheck && npm run build`
Expected: PASS（0 错误）。

---

### Task 6: Upstream Accounts Card-Grid / Table Dual View & Minimal Studio Auth Views

**Files:**
- Modify: `web/frontend/src/views/admin/AccountsView.vue`
- Modify: `web/frontend/src/components/layout/AuthLayout.vue`
- Modify: `web/frontend/src/views/auth/LoginView.vue`
- Modify: `web/frontend/src/views/auth/RegisterView.vue`
- Modify: `web/frontend/src/views/auth/ForgotPasswordView.vue`
- Modify: `web/frontend/src/views/auth/ResetPasswordView.vue`

**Interfaces:**
- Consumes: `PageHeader`, `UiSelect`, `UiSwitch`, `SegmentedPillGroup`, `BaseModal`, `ConfirmDialog`, `Pagination`, `StatusBadge`
- Produces:
  - `AccountsView.vue` 支持 `?action=import` 自动打开 Session JSON 导入弹窗、`chat2api_accounts_view_mode` (`'cards' | 'table'`) 持久化切换

- [ ] **Step 1: Redesign `views/admin/AccountsView.vue`**

1. `PageHeader` + 右侧操作槽（选中态批量更新/批量删除、`导入 Session JSON`、`添加账号` 唯一主 CTA）。
2. 单行 `40px` `.toolbar`：定宽搜索框 + `UiSelect` 分组筛选 + `SegmentedPillGroup` 状态筛选（`全部 / 正常 / 异常 / 停用`）+ 右侧 `卡片 / 列表` `SegmentedPillGroup`（默认 `cards`）。
3. **锁定 Review Focus #5**：`watch([() => filters.search, () => filters.group_id, () => filters.status])` 或执行 `load()` 时立即清空或剔除不在当前可见结果中的 `selectedIds`，防止隐藏勾选被误批量删除。
4. **卡片网格视图**（对齐 `codex2api` `account-cards.css`）：`grid-template-columns: repeat(auto-fill, minmax(min(100%, 21.5rem), 1fr))`、按状态着边框强调色（限流琥珀、异常红、停用弱化底）、勾选 + `#ID`、状态色淡底首字母头像、邮箱/Token 预览、`plan_type` & 续期标签、分组/代理胶囊、优先级/并发与到期时间、底部轻量幽灵操作按钮；每条账号使用独立 `busyIds = ref(new Set<number>())` 隔离加载态。
5. **表格视图**：吸顶表头 + 相同幽灵操作按钮 + 升级版 `Pagination`（支持切 `pageSize`）。
6. **全部居中模态弹窗**（导入 Session JSON / 新建编辑 / 批量更新 / 批量删除 `ConfirmDialog`）：全部改用 `UiSelect` 与 `UiSwitch`，零原生 `<select>`，编辑弹窗带内存 `isDirty` 关闭拦截；挂载时检测 `route.query.action === 'import'` 自动弹出导入窗并清理 query。

- [ ] **Step 2: Redesign `AuthLayout.vue` and all 4 Auth Views**

1. `AuthLayout.vue`：移除青色网格与三色脉冲光球，改为干净 Studio 中性画布 + 顶部极浅单色径向光晕、`min-h-[100dvh]`、移动端偏上黄金位定位（`pt-[clamp(3rem,9svh,5.5rem)]`）、右上角轻量明暗切换按钮、居中 `max-w-[420px]` 卡片，精简无宣传冗文。
2. `LoginView.vue`、`RegisterView.vue`、`ForgotPasswordView.vue`、`ResetPasswordView.vue`：全部切换语义令牌，移动端输入框 `>= 16px`、`h-11`（`44px`），`LoginView` 仅在桌面宽屏（`window.matchMedia('(pointer: fine)').matches`）挂载时自动聚焦邮箱框。

- [ ] **Step 3: Run typecheck & guard check**

Run: `cd web/frontend && npm run typecheck`
Expected: PASS（0 错误）。

---

### Task 7: Remaining Admin & User Portal Views Full Migration (14 Views) & Strict Zero-Residue Gate

**Files:**
- Modify: `web/frontend/src/views/admin/UsersView.vue`
- Modify: `web/frontend/src/views/admin/GroupsView.vue`
- Modify: `web/frontend/src/views/admin/ProxiesView.vue`
- Modify: `web/frontend/src/views/admin/ApiKeysView.vue`
- Modify: `web/frontend/src/views/admin/SubscriptionsView.vue`
- Modify: `web/frontend/src/views/admin/RedeemView.vue`
- Modify: `web/frontend/src/views/admin/UsageView.vue`
- Modify: `web/frontend/src/views/admin/OpsView.vue`
- Modify: `web/frontend/src/views/admin/SettingsView.vue`
- Modify: `web/frontend/src/views/user/KeysView.vue`
- Modify: `web/frontend/src/views/user/UsageView.vue`
- Modify: `web/frontend/src/views/user/SubscriptionsView.vue`
- Modify: `web/frontend/src/views/user/RedeemView.vue`
- Modify: `web/frontend/src/views/user/ProfileView.vue`

**Interfaces:**
- Consumes: 全部 Task 3 共享组件（`PageHeader`、`TablePageLayout`、`UiSelect`、`UiSwitch`、`SegmentedPillGroup`、`BaseModal`、`ConfirmDialog`、`Pagination`、`StatusBadge`）

- [ ] **Step 1: Migrate Admin Resource Views (`UsersView`, `GroupsView`, `ProxiesView`, `ApiKeysView`, `SubscriptionsView`)**

- 全部改用 `TablePageLayout` + `40px` 单行 `.toolbar` + `UiSelect` / `SegmentedPillGroup` + 升级版 `Pagination`（响应 `update:pageSize`）；
- `ProxiesView`：使用 `testingIds: Set<number>` 按行隔离测速态、编辑弹窗密码清空改用 `UiSwitch`、批量删除改走 `ConfirmDialog`；
- `UsersView`：批量禁用改走 `ConfirmDialog`，角色/状态筛选与弹窗全改 `UiSelect`，切换筛选自动清理 `selectedIds`；
- `GroupsView`：平台/计费模式/状态改 `UiSelect`，独占分组改 `UiSwitch`；
- `ApiKeysView` & `SubscriptionsView`：创建/分配弹窗用带搜索框的 `UiSelect`（支持远程检索 >200 用户），重置 Key / 撤销订阅改走 `ConfirmDialog`。

- [ ] **Step 2: Migrate Admin Ops, Redeem, Usage & Settings Views (`RedeemView`, `UsageView`, `OpsView`, `SettingsView`)**

- `RedeemView`：统计卡升级 Studio 风格、筛选与批量生成弹窗全部改用 `UiSelect`、作废/删除走 `ConfirmDialog`；
- `UsageView`：筛选栏改用 `UiSelect` + `Pagination` `pageSize` 支持 + `tabular-nums`；
- `OpsView`：巡检与审核开关改用 `UiSwitch`，检测改用 `checkingIds: Set<number>` 隔离，删除走 `ConfirmDialog`；
- `SettingsView`：粘性单行 `PageTabBar`（`?tab=` 同步）、顶部脏数据计数胶囊（跟踪未保存项数）、双列 `SettingsCard`（`lg:items-start`、中性图标芯片）、全部布尔项改为 `UiSwitch`、「已启用平台」仅展示 `chatgpt`。

- [ ] **Step 3: Migrate User Portal Views (`user/KeysView`, `user/UsageView`, `user/SubscriptionsView`, `user/RedeemView`, `user/ProfileView`)**

- 统一使用 `PageHeader` / `TablePageLayout` / `UiSelect` / `UiSwitch` / `SegmentedPillGroup` / `Pagination` 与新语义令牌；
- `user/KeysView`：编辑弹窗「设为永不过期」改用 `UiSwitch`、接入示例保持纯净零注释 `curl` 命令；
- `user/SubscriptionsView`：仅在 `limit != null && limit > 0` 时渲染进度条，无上限项（`不限`）仅展示已用数值不画虚假进度条（遵守规范 §2.2）。

- [ ] **Step 4: Run strict static convention guard, typecheck & production build**

Run: `cd web/frontend && node --test scripts/ui-conventions.test.mjs -- --strict-views && node --experimental-strip-types --test scripts/themeAndFormat.test.mjs && npm run typecheck && npm run build`
Expected: PASS（全站 0 原生 `<select>`、0 旧 `dark-900`/`bg-teal-` 残留、0 侧边抽屉、0 类型错误，成功产物写入 `app/webui/dist`）。

---

### Task 8: Full Verification, Live Deployment to `108` & Multi-Viewport Real Browser Audit

**Files:**
- Verify: `go test -race -count=1 ./...`
- Deploy: `lan-108:/opt/docker/chat2api/chat2api` (`http://10.96.1.108:3040`)

- [ ] **Step 1: Run full Go race test suite**

Run: `go test -race -count=1 ./...`
Expected: 全部 15+ 测试包 `ok`，0 失败，0 竞态。

- [ ] **Step 2: Cross-compile Linux amd64 binary & redeploy to `108`**

1. `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "${TMPDIR}chat2api-linux-amd64" ./cmd`
2. 通过 `agent-gate` `ssh_upload` 上传至 `lan-108:/opt/docker/chat2api/chat2api`（`mode: 493`），删除本地临时二进制；
3. 通过 `agent-gate` `ssh_exec` 在 `/opt/docker/chat2api` 执行 `docker compose up -d --build`，核验 `curl -fsS http://127.0.0.1:3040/health` 返回 `{"status":"ok"}`。

- [ ] **Step 3: Real-browser multi-viewport layout & full interaction audit**

派发 `browser` 子代理访问 `http://10.96.1.108:3040`，完成本地规范 §14 强制验收：
1. 登录进入管理员控制台，依次走查：管理仪表盘、上游账号（卡片 + 列表双视图 + 导入弹窗）、账号分组、代理管理、全站 API Keys、用户管理、分组订阅、兑换与优惠码、全站用量、巡检与审计、主题外观（切换暗色与预设主题）、系统设置（全部 Tab）及用户门户；
2. 覆盖视口：`1920×1080`、`1440×900`、`1280×800`、`768×1024`、`390×844`；
3. 用浏览器实测断言：
   - 每页 `document.documentElement.scrollWidth <= window.innerWidth`（0 水平溢出）；
   - 同工具栏内搜索框、`UiSelect`、`SegmentedPillGroup` 高度差 `<= 1px`；
   - 分页跳页区（`跳至 [1] 页`）单行不折行且输入框宽度正常；
   - 弹窗居中显示、按钮靠右对齐，弹窗内打开 `UiSelect` 按 `Esc` 仅关下拉不关弹窗；
   - `⌘K` 打开/关闭正常且弹窗打开时被屏蔽；
   - 控制台 0 `console.error` / `pageerror` / 预期外 `4xx/5xx`。
4. 如发现任何布局、对齐或交互问题，立即修复、重编重部署并复测对应断点直至 100% 达标。
