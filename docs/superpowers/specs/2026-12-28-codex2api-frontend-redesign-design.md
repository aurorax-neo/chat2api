# Chat2API 前端 `codex2api` 风格全面重构设计文档

- **日期**：2026-12-28
- **状态**：已通过工程自检，待用户最终批准（Ready for approval）
- **参考蓝本**：[james-6-23/codex2api](https://github.com/james-6-23/codex2api)（`DESIGN.md`、`studio-theme.css`、`website-theme-*.css`、`Layout.tsx`、`Dashboard.tsx`、`Accounts.tsx`、`ThemeSettings.tsx`、`Settings.tsx`、`CommandPalette.tsx`）
- **本地工程规范**：[AGY_PROJECTS_FRONTEND_DESIGN_SUMMARY.md](file:///Users/wunk/code/前端设计规范总结/AGY_PROJECTS_FRONTEND_DESIGN_SUMMARY.md)（适用条款与明确豁免边界见 §1.4）
- **目标代码范围**：`web/frontend/` 全部源码、嵌入产物 `app/webui/dist/`，以及极小范围向后兼容的 Go 后端仪表盘遥测增强（见 §6.6）

---

## 1. 背景、意图与核心目标

### 1.1 为什么重构
当前 `chat2api` 前端沿用了早期 `sub2api` 的青绿色渐变（`teal` + `dark-*`）与「左侧栏 + 顶部 64px 通栏」双层壳层，存在以下明显短板：
1. **视觉与信息密度落后于 `codex2api`**：缺乏冷静的 OKLCH 中性表面层级与精密 1px 暗色高光；仪表盘信息密度偏低，缺少内联趋势微图（Sparkline）、可用率环、Statuspage 风格健康时间柱与实时请求流；上游账号页仅有单调表格，缺少直观的状态卡片网格视图。
2. **原生控件与跨页一致性欠缺**：全站 14+ 处仍在使用浏览器原生 `<select>`，分页器缺少每页条数切换与单行跳页，缺少全局 `⌘K` 命令面板与可定制多主题外观系统。
3. **空间利用率**：桌面端固定 64px 顶栏占用了宝贵首屏纵向高度，而在 `codex2api` 体系下，桌面端取消顶栏，把品牌、版本、快速搜索、分组导航与账户操作收拢到可折叠全高侧栏，将 100% 纵向画布交还给核心工作区。

### 1.2 核心目标（Goals）
- **保留 Vue 3 + Pinia + Vue Router + Tailwind CSS 架构**与全部已验证的后端对接逻辑（JWT 刷新锁、多用户注册/找回密码、用户门户、管理员 11 大模块、仅启用 ChatGPT 平台）。
- **100% 落地 `codex2api` Studio 视觉语言与交互体验**：
  - 默认 **Beautiful Studio**（OKLCH 冷静中性表面 + 分层微阴影 + 暗色 1px 顶部内高光），外加 7 套精选网站/编辑器主题预设与独立的「主题外观」页；
  - 桌面端无顶栏全高可折叠分组侧栏（`264px ↔ 64px`）+ `⌘K` 全局命令面板；
  - 指挥中心式管理仪表盘 + 卡片网格/表格双视图上游账号页；
  - 全站彻底清除原生 `<select>`，统一采用自定义 Portal 悬浮组件与统一分页器。
- **零妥协满足本地规范（`AGY_PROJECTS_FRONTEND_DESIGN_SUMMARY.md`）**：全站禁止任何侧边抽屉（`Sheet` / `Drawer`），所有新建/编辑/详情均用居中三段式 `BaseModal` + 右对齐操作按钮；同工具栏控件高度误差 `<= 1px`；全常见分辨率（`2560×1440` 到 `360×740`）零水平溢出与零控制台报错。

### 1.3 非目标与反目标（Non-Goals & Anti-Goals）
- **Non-Goals**：
  - 不迁移到 React / Radix / Tailwind v4（保留现有 Vue 3 + Vite 6 + Tailwind v3 + Chart.js 依赖树，零重型框架迁移风险）。
  - 不新增 `codex2api` 中不存在于 `chat2api` 后端的业务模块（如 Claude/Grok/Antigravity/Kiro 多渠道页、Image Studio、Quality Test、Payload Rewrite、在线自动更新）；严格保持「仅展示已启用的 ChatGPT」。
  - 不修改任何现有 `/api/v1/*` 契约的破坏性字段，仅按 §6.6 补充向后兼容的仪表盘 24h 健康分桶与互斥号池统计字段。
- **Anti-Goals（出现即视为验收失败）**：
  - 任何右侧/侧边滑出 `Sheet` 或 `Drawer`（仅移动端窄屏主导航菜单除外）；
  - 任何业务页面残留未美化的原生 `<select>`；
  - 新旧两套色系混用（例如 `dark-900` / `teal-*` 硬编码类残留导致切换主题后局部卡片不跟随变色）；
  - 表格行内每行铺满高饱和主色按钮与右上角唯一主 CTA 争抢视觉重心；
  - 弹窗打开时遮罩层加 `backdrop-filter: blur()` 引发滚动闪帧，或 `Esc` 关闭下拉时连带关闭父弹窗；
  - 在 `localStorage` 中持久化任何敏感表单凭据（`access_token`、`refresh_token`、`session_token`、`password`、`smtp_password`、`turnstile_secret_key`）。

### 1.4 本地工程规范适用边界（Builder 明确约定）
本重构以 `codex2api` 交互结构为主、以 [AGY_PROJECTS_FRONTEND_DESIGN_SUMMARY.md](file:///Users/wunk/code/前端设计规范总结/AGY_PROJECTS_FRONTEND_DESIGN_SUMMARY.md) 为工程质量底线，具体采用与排除范围明确锁定如下（消除模糊空间）：
- **必须严格落实**：
  - 全站禁侧边抽屉（`Sheet`/`Drawer`），全部新建/编辑/详情均用居中三段式 `BaseModal` + 右对齐按钮（`justify-end`）+ `Tab` 焦点锁 + 纯色半透明遮罩；
  - 全站 0 原生 `<select>`，统一 Portal 悬浮 `UiSelect`（键盘导航 + `capture` 阶段 `Esc` 防穿透）与 `40px`（移动 `44px`）等高单行 `.toolbar`（高度差 `<= 1px`）；
  - 模块级共享 `overlayStack`：阻断弹窗打开时自动屏蔽 `⌘K` 快捷键；
  - SPA 链接禁拖拽（`draggable="false"` + `-webkit-user-drag: none`）、鼠标点击 `blur()`、滚动容器内 `:focus-visible` 内描边、`overscroll-behavior-x: auto`、被动 `wheel` 防止滚轮误改 `input[type="number"]`；
  - 根层零位移 `Toast`、行级异步状态 `Set<number>` 隔离、`Asia/Shanghai` 固定时区、`tabular-nums`、暗色模式字重光学降档、动态分片 `vite:preloadError` 自动恢复、多分辨率真实浏览器几何与交互验收。
- **明确不额外引入（以 `codex2api` 架构与现有后端为准）**：
  - 不在桌面端增设顶栏「通知中心」（桌面端采用 `codex2api` 无顶栏架构且无后端告警推送源）；
  - 不拆独立「关于」一级页面（版本号全站唯一展示于侧栏品牌区胶囊，点击居中弹窗查看版本与网关接入信息）；
  - 不对未支持后端排序的分页接口强加误导性的“仅排当前 20 条”前端列排序；
  - 不将弹窗草稿写入 `localStorage`（防止含 Token/密码的表单凭据落盘泄露）；编辑弹窗仅在内存中跟踪 `isDirty`，未保存修改按 `Esc` 或点关闭时提示确认；
  - 不强制做详情弹窗 `?inspect=` URL 同步（保留 `?tab=` 同步与 `?action=import` 快捷入口）或服务端 `X-Server-Time-Ms` 时钟校准头。

---

## 2. 方案选型（Approaches）

| 维度 | 方案 A（已选定）：全站完整重构为 `codex2api` Studio 体系 | 方案 B（已淘汰）：渐进换肤版 |
| --- | --- | --- |
| 覆盖范围 | 全部共享组件、全局语义令牌、外观工坊页 + 全部 22 个管理/用户/认证页面 | 仅重做壳层、令牌及仪表盘/账号/设置 3 页，其余 19 页仅跟随旧类换色 |
| 视觉一致性 | 100% 统一（工具栏高度、按钮权重、分页条、卡片圆角与阴影全站一致） | 存在明显跨页视觉漂移与旧色系残留 |
| 规范达标度 | 全面满足零原生 `<select>`、全站跨页视觉横评与多分辨率验收 | 难以通过本地规范 §1.1 与 §14.3 跨页横评 |

用户已明确选择 **方案 A**（保留 Vue 3 架构，全站按 `codex2api` 风格完整重构）。

---

## 3. 设计令牌与多主题系统

### 3.1 语义 CSS 变量体系
彻底废弃 `tailwind.config.js` 中写死的 `primary: teal` 与 `dark: slate` 静态色阶依赖，在 `web/frontend/src/styles/themes.css` 中建立单一语义令牌层，并将 Tailwind 语义颜色映射到 CSS 变量（`tailwind.config.js` 中扩展 `background`、`foreground`、`card`、`popover`、`primary`、`secondary`、`muted`、`accent`、`destructive`、`border`、`input`、`ring`、`sidebar`）：

```css
/* 核心语义令牌（所有组件与页面仅引用语义令牌，不写死 gray-*/dark-*/teal-* 表面色） */
--color-background        /* 画布底色（浅色不透明，禁止透底发灰） */
--color-foreground        /* 主正文色 */
--color-card              /* 卡片表面色 */
--color-card-foreground   /* 卡片正文色 */
--color-popover           /* 浮层/下拉/弹窗表面色 */
--color-popover-foreground
--color-primary           /* 主强调色 */
--color-primary-foreground
--color-secondary         /* 次级表面色 */
--color-secondary-foreground
--color-muted             /* 弱化表面色（表头、轨道、标签底） */
--color-muted-foreground  /* 次级文字色 */
--color-accent            /* 悬停/高亮底色 */
--color-accent-foreground
--color-destructive       /* 危险/错误语义色 */
--color-destructive-foreground
--color-border            /* 1px 边框色 */
--color-input             /* 表单控件边框色 */
--color-ring              /* :focus-visible 焦点环色 */
--color-sidebar           /* 侧栏表面色 */
--color-nav-active-bg     /* 导航激活背景 */
--color-nav-active-fg     /* 导航激活前景 */
--color-success / --color-success-bg
--color-warning / --color-warning-bg
--color-info / --color-info-bg

/* 几何与分层阴影令牌（对齐 codex2api studio-theme.css & website-theme-ui.css） */
--radius-card             /* 默认 12px（随主题变化：GitHub 8px / Apple 16px / Notion 6px） */
--radius-button           /* 默认 8px */
--radius-field            /* 默认 8px */
--radius-nav              /* 默认 8px */
--bui-shadow-card         /* 3 层低透明微阴影 + 暗色 1px 顶部内高光 */
--bui-shadow-raised
--bui-shadow-overlay
--bui-ease-out: cubic-bezier(0.23, 1, 0.32, 1)
--bui-ease-sidebar: cubic-bezier(0.32, 0.72, 0, 1)
```

### 3.2 内置 8 套外观预设与三态明暗模式
复刻 `codex2api` 的 `useTheme` 机制，在 `stores/app.ts` 中维护：
- **`themeMode`: `'light' | 'dark' | 'system'`**（默认 `'system'`，实时监听 `prefers-color-scheme` 变化；暗色模式下按规范 §1.4 自动降低正文与控件字重光学膨胀 `font-weight` 映射）。
- **`colorTheme`（8 套双模预设，默认 `'studio'`）**：
  1. **`studio`（Beautiful Studio，默认推荐）**：OKLCH 冷静中性灰（`oklch(0.966 0.002 252)` / 暗 `oklch(0.195 0.004 264.5)`）+ 精密蓝主色（`oklch(0.585 0.205 254.947)`）+ `12px` 卡片圆角 + 分层阴影；
  2. **`github`（GitHub Developer）**：冷灰画布 + 经典绿主色 + `8px` 硬朗圆角；
  3. **`vercel`（Vercel Minimal）**：纯黑白高对比极简无阴影；
  4. **`apple`（Apple Silver）**：银灰画布 + 系统蓝 + `16px` 柔和大圆角 + 柔和投影；
  5. **`notion`（Notion Paper）**：暖白纸感 + 石墨炭黑主色 + `6px` 极简圆角；
  6. **`stripe`（Stripe Indigo）**：冷白蓝画布 + 靛蓝主色 + 精致渐变光晕投影；
  7. **`chatgpt`（ChatGPT Classic）**：纯白 / 深石墨 + 翠绿主色（兼顾老用户习惯）；
  8. **`tokyo-night`（Tokyo Night）**：深蓝夜色编辑器调色盘（浅色同步配套清爽蓝灰）。
- 切换主题通过修改 `document.documentElement` 上的 `theme-<id>` 与 `dark` 类名即时生效，并持久化至 `localStorage`（`chat2api_theme_mode` / `chat2api_color_theme`），兼容读取旧 `chat2api_theme` 键平滑迁移。

### 3.3 主题外观工坊页（`/theme`）
新增独立路由 `/theme`（所有已登录用户与管理员均可访问，本地偏好存储于浏览器，不依赖后端写接口），参考 `codex2api/frontend/src/pages/ThemeSettings.tsx`：
- **上半区（双栏工作台）**：
  - 左侧：当前外观摘要卡（主题名、描述、圆角/表面特征标签）+ Light / Dark / System 三张缩略图模式切换卡片 + 「恢复默认」按钮；
  - 右侧：实时迷你控制台预览窗（渲染真实 CSS 变量，包含缩略侧栏、指标块、柱状趋势条与主/次按钮，点击任意主题立即直观预览）。
- **下半区（外观预设库）**：
  - 顶部搜索框 + 分类过滤胶囊（全部 / 推荐 / 网站风格 / 经典暗色）+ 8 张带迷你 UI 缩略图与色点的主题选择卡（已选中右上角打勾徽章）。

---

## 4. 应用壳层、导航架构与 `⌘K` 命令面板

### 4.1 桌面端无顶栏全高侧栏（`AppLayout.vue` + `AppSidebar.vue`）
- **移除桌面端顶部 `AppHeader` 通栏**：布局改为两列 CSS Grid：
  - `lg+`：`grid-template-columns: var(--admin-layout-columns)`（`264px minmax(0, 1fr)` ↔ `64px minmax(0, 1fr)`），平滑 `380ms cubic-bezier(0.32, 0.72, 0, 1)` 宽度过渡，文字延迟显现/立即淡出（对齐 `codex2api` `Layout.tsx`）。
  - 主内容区 `<main>`：`min-w-0 overflow-x-clip px-5 py-5 lg:px-7 lg:py-6 xl:px-8`，内部容器全宽满画布（`mx-auto w-full max-w-[1920px]`，在 1080p 视口铺满无半屏截断）。
- **侧栏四段式结构（`sticky top-0 h-dvh`）**：
  1. **品牌区**：Logo（`size-9 rounded-lg`）+ 站点名称 + **唯一版本号胶囊**（全站仅此处展示版本号，点击展示简洁版本/网关入口弹窗，遵守规范 §2.3）。
  2. **快速搜索与折叠控制**：`⌘K` 搜索触发框（折叠态收为 `size-9` 放大镜图标按钮）+ 侧栏折叠/展开图标按钮（状态持久化到 `localStorage`）。
  3. **分组导航区（单区滚动，滚动条隐藏）**：
     - 管理员视角：
       - **概览**：管理仪表盘（`/admin/dashboard`）、全站用量（`/admin/usage`）、巡检与审计（`/admin/ops`）
       - **资产**：上游账号（`/admin/accounts`）、账号分组（`/admin/groups`）、代理管理（`/admin/proxies`）、全站 API Keys（`/admin/api-keys`）
       - **运营**：用户管理（`/admin/users`）、分组订阅（`/admin/subscriptions`）、兑换与优惠码（`/admin/redeem`）
       - **系统**：主题外观（`/theme`）、系统设置（`/admin/settings`）
       - **我的账户**（分隔线下方折叠/分组）：我的仪表盘（`/dashboard`）、我的 API Keys（`/keys`）、用量记录（`/usage`）、我的订阅（`/subscriptions`）、卡密兑换（`/redeem`）、个人设置（`/profile`）
     - 普通用户视角：
       - **工作台**：我的仪表盘（`/dashboard`）、API Keys（`/keys`）、用量记录（`/usage`）
       - **权益与设置**：我的订阅（`/subscriptions`）、卡密兑换（`/redeem`）、主题外观（`/theme`）、个人设置（`/profile`）
     - **交互细节（严格遵循本地规范 §6.1）**：所有导航 `<RouterLink>` 声明 `draggable="false"` 与 `-webkit-user-drag: none`；鼠标点击后主动 `blur()` 防回焦误亮；`:focus-visible` 采用内描边（`inset 0 0 0 1.5px var(--color-ring)`）防止滚动容器裁切；激活项左侧带 `3px` 垂直主题色指示条。
  4. **底部身份与工具栏**：
     - 展开态：左侧显示当前用户头像首字母 + 邮箱/余额微胶囊（点击进入 `/profile`）或系统在线状态绿点；右侧紧凑图标按钮组：明暗主题切换 + 退出登录（触发 `ConfirmDialog` 二次确认，遵守规范 §4.3）。
     - 折叠态：纵向居中排列头像链接、明暗切换、退出按钮。

### 4.2 移动端响应式导航（`< lg`）
- **顶部浮动紧凑栏**：圆角卡片顶栏（汉堡/更多按钮、站点 Logo + 当前页标题、`⌘K` 搜索、明暗切换），适配 `env(safe-area-inset-top)`。
- **底部主 Tab 栏**：固定在底部安全区，展示 4 个高频主入口（管理员：仪表盘 / 账号 / 密钥 / 用量；普通用户：仪表盘 / 密钥 / 用量 / 兑换）+ 第 5 项「更多」按钮。
- **「更多」导航面板**：点击「更多」弹出居中/全屏导航菜单列出其余路由、当前用户余额与退出入口（不破坏桌面端禁抽屉约束），支持 `Esc` 关闭与路由切换自动收起。

### 4.3 全局命令面板（`CommandPalette.vue`，`⌘K` / `Ctrl+K`）
- Portal 挂载至 `document.body`（`z-[1710]`），接入共享 `overlayStack`：当任意 `BaseModal` / `ConfirmDialog` 处于打开状态时，**自动屏蔽 `⌘K` 快捷键**（遵守规范 §4.1）。
- 支持中文/英文关键字模糊检索：
  - 按当前角色过滤全部可访问页面路由；
  - 快捷操作：切换浅色/深色/跟随系统、快速切换 8 套主题预设、直达「导入 ChatGPT Session JSON」（携带 `?action=import` 查询参数自动打开导入弹窗）、退出登录。
- 完整支持 `↑` / `↓` / `Enter` / `Esc` 键盘操作与 `scrollIntoView({ block: 'nearest' })`。

---

## 5. 共享 UI 组件体系（零原生 `<select>` 与严禁侧边抽屉）

在 `web/frontend/src/components/ui/` 下建设统一的 Vue 3 共享组件，所有业务页面禁止直接手写原生 `<select>` 或零散 checkbox 开关：

| 组件 | 路径 | 职责与规范要求 |
| --- | --- | --- |
| `UiSelect.vue` | `components/ui/UiSelect.vue` | 替代全站所有原生 `<select>`。`Teleport` 至 `body`（`z-[1700]`）；触发器高度 `40px`（移动端 `44px`）；自动贴齐触发器宽度并在距视口底边不足时向上翻转；选项数 `>= 9` 或显式 `searchable` 时自动显示内置搜索框（复合选择器防被全局输入样式撑宽）；完整键盘支持（`ArrowDown/Up/Home/End/Enter/Esc`），`Esc` 在 `capture` 阶段 `stopImmediatePropagation()` 绝不误关父弹窗。支持 `string | number` `modelValue` 与禁用选项。 |
| `UiSwitch.vue` | `components/ui/UiSwitch.vue` | 语义化 `role="switch"` 滑块开关，用于系统设置开关、允许调度、独占分组、正则匹配等布尔配置。 |
| `SegmentedPillGroup.vue` | `components/ui/SegmentedPillGroup.vue` | 单行不折行（`flex-nowrap`）分段轨道组件，高度严格 `40px`（移动端 `44px`）与筛选栏 `input` / `UiSelect` 高度差 `<= 1px`；用于列表状态筛选、时间范围切换、图表指标切换及卡片/表格视图切换。 |
| `PageHeader.vue` | `components/ui/PageHeader.vue` | `codex2api` 风格页头：`24–28px` 半粗体标题 + 简洁单行说明 + 右侧操作槽位（唯一主 CTA 靠最右）+ 可选刷新按钮（带旋转 loading 态）。 |
| `BaseModal.vue` | `components/common/BaseModal.vue` | 全站唯一浮层载体（**严禁任何侧边 Drawer/Sheet**）。分档宽度 `sm (480px)` / `md (640px)` / `lg (760px)` / `xl (min(92vw, 960px))`；最大高度 `88vh`（移动 `90dvh`）；纯色半透明遮罩 `bg-slate-950/55`（禁止遮罩 `backdrop-blur` 防滚动画帧闪烁）；固定头尾三段式、按钮严格右对齐（`justify-end`，次/危险在左、主操作在最右）；单区滚动（`scrollbar-gutter: stable` + `overscroll-behavior-y: contain`）；接入全局 `overlayStack` 实现多层弹窗 `body.overflow` 计数与顶层 `Esc` 响应；内置 `Tab / Shift+Tab` 焦点锁与关闭后焦点归还。 |
| `ConfirmDialog.vue` | `components/common/ConfirmDialog.vue` | 基于 `BaseModal` 的高影响操作二次确认弹窗，覆盖删除、批量禁用/删除、撤销订阅、重置 Key、作废兑换码与退出登录。 |
| `Pagination.vue` | `components/common/Pagination.vue` | 全站统一底部分页条：左侧总数统计 + `UiSelect` 每页条数切换（`10 / 20 / 50 / 100`，默认 `20`），右侧上一页 / 智能页码省略 / 下一页 + 单行 `nowrap` 跳页输入（`跳至 [ 1 ] 页`，高优先级复合选择器定宽 `52px` 防被全局 `width: 100%` 覆盖），翻页平滑回顶。 |
| `ToastContainer.vue` | `components/common/ToastContainer.vue` | 根层绝对悬浮通知（`0px` CLS），按严重度自动定时（常规 `3.5s` / 错误 `6.5s`），超长文本折行截断防撑破圆角卡片。 |
| `TablePageLayout.vue` | `components/layout/TablePageLayout.vue` | 集成 `PageHeader`、可选统计条槽位、单行等高筛选工具栏（`.toolbar`，全部控件 `40px` 等高对齐）、表格/卡片内容容器与底部 `Pagination`。 |
| 全局交互防护 | `src/main.ts` + `src/style.css` | 全局被动 `wheel` 监听自动 `blur()` 聚焦中的 `input[type="number"]`（防止滚轮误改端口/优先级/并发值）；全站 `overscroll-behavior-y: none; overscroll-behavior-x: auto;` 保护触控板左右手势返回；`th, td { text-align: start; }`；`tabular-nums` 统一应用于全部数值/时间/金额列；格式化工具显式锁定 `timeZone: 'Asia/Shanghai'`。 |

---

## 6. 核心页面详细设计

### 6.1 管理仪表盘（`views/admin/DashboardView.vue`）
完整复刻 `codex2api` 指挥中心布局，并结合 §6.6 轻量后端统计保证 100% 真实精准：
- **PageHeader**：标题「管理仪表盘」+ 右侧实时内存池状态胶囊（`实时池 pool_available/pool_total · 在途 in_flight_requests`）+ 时间范围 `SegmentedPillGroup`（`7天 / 14天 / 30天`）+ 刷新按钮。
- **自动轮询策略（Builder 决策）**：仅对轻量级 `/api/v1/admin/dashboard/realtime` 启用 `15s` 自动静默轮询（纯内存池与快速计数，无多表 JOIN）；当 `document.visibilityState !== 'visible'` 或 `overlayStack` 存在打开弹窗时自动暂停，路由切换/重新触发时通过 `AbortController` 取消在途请求（`src/api/http.ts` 扩展可选 `signal?: AbortSignal`）。趋势图、24h 健康柱与最近请求流在首屏挂载、切换周期或手动点击「刷新」时刷新，不制造 SQLite 轮询压力。
- **Row 1 — 4 张高密度 KPI 卡（`grid-cols-1 sm:grid-cols-2 xl:grid-cols-4`，等高 `items-stretch`）**：
  1. **上游账号池**：主值 `healthy_accounts / total_accounts` + 右侧 **SVG 可用率环形图**（按 `>=80%` 绿 / `>=50%` 琥珀 / `<50%` 红着色）+ 底部双列细分（限流 `rate_limited_accounts` / 异常 `error_accounts`），点击直达 `/admin/accounts`。
  2. **请求流量**：主值 `今日请求` + 右侧 **SVG 平滑贝塞尔 Sparkline**（取趋势请求序列）+ 底部双列细分（累计请求 / 在途并发），点击直达 `/admin/usage`。
  3. **Token 与费用**：主值 `今日 Token` + 右侧 **SVG 平滑 Sparkline**（取趋势 Token 序列）+ 底部双列细分（今日费用 / 累计费用），点击直达 `/admin/usage`。
  4. **平台资源**：主值 `活跃代理 / 总代理` + 右侧 **SVG 可用率环形图** + 底部双列细分（注册用户 / 有效 Keys & 订阅），点击直达 `/admin/proxies`。
- **Row 2 — 非对称 2 列指挥中心（`xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]`）**：
  - **左卡（交互趋势主卡）**：头部内置 `SegmentedPillGroup`（`Tokens / 请求数 / 费用`）+ 摘要指标（所选周期总量 / 日均 / 峰值）+ 主题自适应 `TrendChart`（实时读取 `--color-primary` / `--color-border` / `--color-muted-foreground`，切换任意主题色图表颜色立即同步）。
  - **右卡（号池健康 & 模型/分组排行）**：
    - 上半：号池健康率 `healthy_accounts / total_accounts` + 严格互斥 4 段间隙进度条（`healthy_accounts` 正常 / `rate_limited_accounts` 限流 / `error_accounts` 异常 / `inactive_accounts` 停用，四段之和恒等于 `total_accounts`）+ 计数摘要；
    - 下半：可切换 `热门模型 Top 5` / `分组消耗 Top 5` 的比例进度条排行（标明相对占比，附请求数与费用）。
- **Row 3 — Statuspage 24h 健康状态柱（`SystemHealthBar.vue`）**：
  - 数据源为后端新增 `GET /api/v1/admin/dashboard/health?hours=24`（SQL 按整点小时聚合的真实 24 个时间桶，含 `success / errors_4xx / errors_5xx`），渲染为 24 条竖向状态柱（绿→琥珀→红连续色阶，无请求为浅灰），悬停/点击柱条展示该小时成功/4xx/5xx 次数与成功率，右上角展示 24h 综合成功率徽章。
- **Row 4 — 最近请求流卡片（`RecentRequestsCard.vue`）**：
  - 数据源为 `adminApi.listUsage({ page: 1, page_size: 8 })`，展示最近 8 条网关请求（时间、模型与接口路径、用户/Key、账号 ID、状态码徽章、耗时、Tokens、费用），右上角「查看全部用量 →」跳转 `/admin/usage`。

### 6.2 上游账号管理（`views/admin/AccountsView.vue`）
对标 `codex2api` 的 `Accounts.tsx` + `account-cards.css`：
- **PageHeader**：标题「上游账号」+ 右侧主按钮组：选中时出现「批量更新 / 批量删除」+ 次按钮「导入 Session JSON」+ 唯一主按钮「添加账号」。
- **单行等高筛选工具栏（`.toolbar`，全部控件 `40px`）**：
  - 搜索框（定宽不随聚焦拉伸）+ `UiSelect` 分组筛选 + `SegmentedPillGroup` 状态筛选（`全部 / 正常 / 异常 / 停用`）+ 右侧 **视图切换器**（`卡片 / 列表` `SegmentedPillGroup`，持久化至 `localStorage`，默认 `cards`）。
  - 筛选切换时自动清理当前不可见勾选项（遵守规范 §9.2）。
- **卡片网格视图（`cards`）**：
  - 响应栅格 `grid-template-columns: repeat(auto-fill, minmax(min(100%, 21.5rem), 1fr))`，同行等高；
  - 卡片顶部：勾选框 + `#ID` 等宽序号 + 右上角 `StatusBadge` 与「调度中/暂停」可点击胶囊；
  - 身份主体：状态色淡底方形首字母头像 + 名称/邮箱（`min-w-0 truncate`）+ `chatgpt` / `plan_type` / 续期能力（`OAuth` / `Session`）徽标；
  - 元数据条：所属分组胶囊、绑定代理标签、优先级/并发槽位、到期时间与最近使用（异常时底部显示单行截断错误提示）；
  - 底部操作栏：克制的轻量幽灵按钮（`测活 / 刷新 / 清错 / 解限 / 编辑 / 删除`），**每张卡使用独立 `busyIds: Set<number>` 隔离加载态**（不互相禁用）。
- **表格视图（`table`）**：保留紧凑高密度数据表（吸顶表头 + 相同幽灵操作列 + 相同独立 `busyIds`）。
- **居中模态弹窗**：
  - 导入 Session JSON 弹窗（保留实时解析预览 + 支持 `?action=import` 自动唤起）、新建/编辑账号弹窗、批量更新弹窗，全部采用 `UiSelect`、`UiSwitch` 与双列栅格。

### 6.3 系统设置（`views/admin/SettingsView.vue`）
对标 `codex2api` `DESIGN.md §2`：
- 顶部 `PageHeader`（标题 + 脏数据状态胶囊 + 「重新加载」+「保存全部设置」主按钮）。
- 粘性单行 `PageTabBar`（`基本站点信息 / 注册与安全 / 默认配额与单价 / 邮件 SMTP / 已启用平台`，同步 URL `?tab=`）。
- Tab 内采用双列 `SettingsCard`（`lg:items-start`，中性图标芯片，非强调色泛滥）；所有布尔开关全部改用 `UiSwitch`；所有文本/数值修改跟踪脏状态；「已启用平台」仅展示已启用的 `chatgpt` 及其 CPA 规范协议说明。

### 6.4 其余管理页与用户门户全量对齐
所有列表页统一升级为 `PageHeader` + 单行等高筛选工具栏（`UiSelect` + `SegmentedPillGroup`）+ 吸顶表格 + 幽灵行内操作 + 新版 `Pagination`（支持 `page_size` 变更触发重新请求）：
- **用户管理（`UsersView.vue`）**：角色/状态改用 `UiSelect`/`SegmentedPillGroup`，调账与新建/编辑弹窗全部用 `UiSelect` + 双列布局，删除/批量禁用走 `ConfirmDialog`。
- **账号分组（`GroupsView.vue`）**：平台/计费模式/状态改用 `UiSelect`，独占开关改用 `UiSwitch`，仅展示已启用平台。
- **代理管理（`ProxiesView.vue`）**：协议/状态筛选改用 `UiSelect`/`SegmentedPillGroup`，单行独立 `testingIds: Set<number>` 测速状态隔离，编辑弹窗保留密码脱敏与 `UiSwitch` 清空密码控制，批量删除走 `ConfirmDialog`。
- **全站 API Keys（`ApiKeysView.vue`）& 分组订阅（`SubscriptionsView.vue`）**：分组/状态筛选用 `UiSelect`/`SegmentedPillGroup`，创建/分配弹窗内用户选择改用带搜索框的 `UiSelect`（支持远程检索 >200 用户），重置 Key/撤销/删除均走 `ConfirmDialog`。
- **兑换码与优惠码（`RedeemView.vue`）**：顶部 `PageTabBar` 切换「兑换码 / 注册优惠码」；兑换码统计 4 卡采用 Studio KPI 风格；筛选与生成弹窗全部使用 `UiSelect`，作废/删除走 `ConfirmDialog`。
- **全站用量（`UsageView.vue`）& 运维审计（`OpsView.vue`）**：统一 `UiSelect`、吸顶表头、等宽 `tabular-nums`、`Asia/Shanghai` 格式化与每项独立 `checkingMonitorIds: Set<number>`；删除巡检/审核规则走 `ConfirmDialog`。
- **用户门户 6 页（`user/DashboardView`、`KeysView`、`UsageView`、`SubscriptionsView`、`RedeemView`、`ProfileView`）**：
  - `user/DashboardView` 采用同款 4 张 Studio KPI 卡（含 Sparkline）+ `1.6:1` 趋势/模型排行 + 最近个人调用卡片；
  - `user/KeysView` 采用 `PageHeader` + 单行等高筛选 + `UiSelect` + `UiSwitch` + 折叠式标准 Responses / Chat cURL 快速接入示例（纯净零注释命令，支持同步栈剪贴板复制）；
  - `SubscriptionsView`、`RedeemView`、`UsageView`、`ProfileView` 全面接入新语义令牌与统一卡片排版（注意无上限指标绝不画满格虚假进度条）。

### 6.5 认证页（`AuthLayout.vue` + 4 个认证视图）
严格遵循 `codex2api` 极简 Studio 风格与本地规范 §2.1 / §7.1：
- 移除旧 `sub2api` 的大面积青色渐变光球与网格；改为干净的 Studio 中性底色 + 顶部极克制单色径向微光；
- 容器使用 `min-h-[100dvh]`，移动端采用偏上视觉定位与 `>= 16px` 输入框防 iOS 缩放，桌面端仅在登录页自动聚焦邮箱框；
- 右上角仅留明暗切换图标按钮；表单居中 `max-w-[420px]` 卡片，精简文案「登录就是登录」，不堆砌宣传标语。

### 6.6 轻量向后兼容 Go 后端遥测增强（选项 1）
为确保仪表盘 Statuspage 健康柱与 4 段号池进度条数据 100% 真实且互斥，做以下极小范围（约 60–80 行）向后兼容后端补充，并附 TDD 单元测试：
1. **失败网关请求落库记录（0 扣费）**：在 [responses.go](file:///Users/wunk/code/golang/chat2api/app/service/responses.go)、[completions.go](file:///Users/wunk/code/golang/chat2api/app/service/completions.go) 与 [images.go](file:///Users/wunk/code/golang/chat2api/app/service/images.go) 的上游/错误返回分支（未结算部分用量时），调用 `recordGatewayUsage(..., 0, 0, 0, 0, durationMS, statusCode)` 记录真实 HTTP 状态码（`4xx` / `5xx`）；由于 Token 与 ImageCount 均为 0，`cost_usd = 0`，完全不扣减余额、Key 额度或订阅配额。
2. **新增 `GET /api/v1/admin/dashboard/health`**：在 [router.go](file:///Users/wunk/code/golang/chat2api/app/router/router.go)、[v1_admin_ops.go](file:///Users/wunk/code/golang/chat2api/app/service/v1_admin_ops.go) 与 [repo_ops.go](file:///Users/wunk/code/golang/chat2api/app/store/repo_ops.go) 中增加按小时 SQL 聚合接口（参数 `hours`，默认 `24`，限制 `1..168`），按整点桶返回：
   ```json
   {
     "hours": 24,
     "total_success": 120,
     "total_4xx": 3,
     "total_5xx": 1,
     "success_rate": 96.77,
     "buckets": [
       { "bucket_unix": 1798400400, "success": 12, "errors_4xx": 0, "errors_5xx": 0 }
     ]
   }
   ```
3. **`AdminDashboardStats` 互斥号池计数**：在 [repo_ops.go](file:///Users/wunk/code/golang/chat2api/app/store/repo_ops.go) 中保留既有 `active_accounts` 字段向后兼容，同时新增互斥四分类计数（按优先级 `error > inactive/!schedulable > rate_limited > healthy`，确保四项严格相加等于 `total_accounts`）：
   - `error_accounts`：`status = 'error'`
   - `inactive_accounts`：`status != 'error' AND (status != 'active' OR schedulable = 0)`
   - `rate_limited_accounts`：`status = 'active' AND schedulable = 1 AND rate_limited_until > now`
   - `healthy_accounts`：`status = 'active' AND schedulable = 1 AND (rate_limited_until <= now OR rate_limited_until = 0)`

---

## 7. 交付给实现者（Builder）的自主决策边界

以下细节由实现阶段自主决定，无需反复确认：
- `Icon.vue` 内部具体 SVG 路径数据（要求闭合纯路径、统一 `stroke-width="1.75"`、风格与 Lucide 一致）；
- 迷你主题预览缩略图的具体色块排列比例与微动效曲线；
- `Pagination.vue` 页码省略号（`1 ... 4 5 6 ... 20`）的窗口算法；
- `AccountsView` 卡片网格内部元数据字段的紧凑排布微调（确保 360px–2560px 全宽零溢出）。

---

## 8. 验证与验收标准

1. **静态与编译门禁**：
   - `cd web/frontend && npm run typecheck && npm run build` 0 错误；
   - 静态守卫检查：`web/frontend/src/views/` 与 `web/frontend/src/components/` 中 **0 处原生 `<select>`**，**0 处旧色阶残留（`dark-900` / `dark-800` / `bg-teal-` / `from-primary-500`）**，**0 处侧边抽屉组件**；
   - `go test -race -count=1 ./...` 全部通过（确保嵌包 `app/webui/dist` 集成无回归）。
2. **真实浏览器全分辨率与全交互走查（本地规范 §14）**：
   - 重新编译部署至 `108`（或本地启动真实服务），覆盖 `1920×1080`、`1440×900`、`1280×800`、`768×1024`、`390×844` 视口及浅色/深色主题；
   - 验证所有页面 `scrollWidth <= innerWidth`（零水平溢出）、同工具栏控件渲染高度差 `<= 1px`、分页跳页单行不折行、所有弹窗居中且按钮右对齐、`⌘K` 命令面板与主题外观页实时切换生效、控制台 0 报错。
