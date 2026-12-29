# CPA-Style Platform Plugin System Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Transform `chat2api` platform enablement into a plug-and-play external plugin architecture (aligned with `CLIProxyAPI`) so new upstream platforms can be installed at runtime via `.zip` upload, URL, CPA-compatible `registry.json` store, or remote HTTP endpoint without modifying or recompiling core host code.

**Architecture:** A zero-external-dependency Go SDK (`pkg/pluginsdk`) defines the pure contract types and serves a loopback HTTP+SSE server with stdout single-line JSON readiness handshake (`CHAT2API_PLUGIN_READY`) and constant-time Bearer token auth. Host package `app/pluginhost` manages `.zip` verification/staging, sanitized-env subprocess supervision (health checks, exponential backoff, 200-line ring logs), `HTTPAdapter` bridging into `app/platform`, and CPA `registry.json` store installation, while `app/service/platform_scheduler.go` provides priority/concurrency/cooldown multi-account scheduling and Studio UI `/admin/plugins` + schema-driven `AccountsView.vue` deliver zero-code frontend extensibility.

**Tech Stack:** Go 1.27 (`CGO_ENABLED=0`), SQLite (`modernc.org/sqlite`), Gin, Vue 3 + TypeScript + Pinia + Tailwind CSS (OKLCH 8-theme Beautiful Studio).

**Spec:** `docs/superpowers/specs/2026-12-29-cpa-platform-plugin-system-design.md`

## Global Constraints

- Preserve `CGO_ENABLED=0` static Alpine Linux deployment (`FROM alpine:latest`); never require Go `plugin.Open(.so)` or CGO.
- `pkg/pluginsdk` must import ONLY Go stdlib and pure-stdlib `chat2api/app/types/responses` (zero Gin, SQLite, or host imports).
- Built-in `chatgpt` platform remains 100% backward-compatible on its `token_pool` + `chatgpt_backend` path and cannot be disabled or uninstalled; remove hardcoded `planned` placeholders (`openai`, `anthropic`, `gemini`) from `app/platform`.
- Plugin IDs and kinds match `^[a-z0-9][a-z0-9._-]{0,63}$`; `.zip` extraction rejects `..`, absolute paths, symlinks, archives `> 64 MB`, extracted bytes `> 128 MB`, or `> 500` entries.
- Subprocesses receive ONLY whitelisted env vars (`PATH`, `HOME`, `TMPDIR`, `TZ`, `*PROXY*`) plus `CHAT2API_PLUGIN_TOKEN`, `CHAT2API_PLUGIN_DATA_DIR`, `CHAT2API_PLUGIN_CONFIG`, `CHAT2API_PLUGIN_HOST_VERSION`.
- Frontend strictly obeys zero native `<select>`, zero side drawers, zero `backdrop-blur` on modal backdrops, zero legacy color classes (`dark-*`, `teal-*`, `indigo-*`, `primary-*`), and right-aligned modal footers.

## Review Focus

1. **Host secret leakage into plugin subprocesses**: Host env vars like `CHAT2API_ADMIN_PASSWORD` or `JWT_SECRET` must never appear in a spawned plugin's environment (tested in Task 3).
2. **Zip Slip & symlink escape in uploaded `.zip` packages**: Entries with `../`, leading `/`, or symlink file modes must fail staging before touching `<confDir>/plugins/` (tested in Task 3).
3. **403 vs 401 vs 429 upstream error semantics on multi-model relays**: A `403` without `invalid_credentials: true` must pass through to caller without permanently marking the account `error`, whereas `401` marks `error` and fails over once pre-stream, and `429` cools down and fails over once pre-stream (tested in Task 4).
4. **Cross-platform `/v1/images/*` leak into ChatGPT `token_pool`**: An API key bound to an external plugin group calling `/v1/images/generations` must receive `501 Not Implemented` instead of consuming ChatGPT Web pool accounts (tested in Task 4).
5. **Uninstalling a plugin still referenced by groups or accounts**: `DELETE /api/v1/admin/plugins/:id` must return `409 Conflict` with exact group/account counts until bindings are removed (tested in Task 5).

---

### Task 1: Zero-Dep `pkg/pluginsdk` & Dynamic `app/platform` Registry

**Files:**
- Create: `pkg/pluginsdk/types.go`
- Create: `pkg/pluginsdk/server.go`
- Test: `pkg/pluginsdk/server_test.go`
- Modify: `app/platform/platform.go`
- Modify: `app/platform/chatgpt/adapter.go`
- Test: `app/platform/platform_test.go`

**Interfaces:**
- Produces:
  - `pluginsdk.Manifest`, `pluginsdk.Capabilities`, `pluginsdk.SchemaField`, `pluginsdk.SchemaOption`, `pluginsdk.Credentials`, `pluginsdk.Model`, `pluginsdk.TestResult`, `pluginsdk.RefreshResult`, `pluginsdk.UpstreamError`
  - `pluginsdk.ModelsRequest`, `pluginsdk.TestRequest`, `pluginsdk.RefreshRequest`, `pluginsdk.ExecuteRequest`
  - `pluginsdk.Plugin`, `pluginsdk.RefreshablePlugin`, `pluginsdk.ServeOptions`, `pluginsdk.ServeContext(ctx context.Context, p Plugin, opts ServeOptions) error`
  - `platform.AccountTester`, `platform.AccountRefresher`, `platform.RegisterPlugin(desc Descriptor, a Adapter)`, `platform.UpdatePluginDescriptor(desc Descriptor)`, `platform.UnregisterPlugin(kind Kind)`, `platform.GetDescriptor(kind Kind) (Descriptor, bool)`

- [ ] **Step 1: Write failing tests in `pkg/pluginsdk/server_test.go` and `app/platform/platform_test.go`**
  - Verify `go list -deps ./pkg/pluginsdk` contains no `github.com/gin-gonic/gin` or `modernc.org/sqlite`.
  - Verify `ServeContext` binds `127.0.0.1:0`, writes `CHAT2API_PLUGIN_READY={"addr":"..."}`, enforces Bearer token auth (`401` on wrong token), serves `/v1/plugin/manifest`, `/v1/plugin/health`, `/v1/plugin/models`, `/v1/plugin/test`, `/v1/plugin/refresh`, `/v1/plugin/responses` (both JSON and `text/event-stream` SSE), serializes `UpstreamError`, and shuts down cleanly on `ctx` cancel.
  - Verify `platform.Descriptors()` contains only `chatgpt` (`BuiltIn: true, Enabled: true`) by default (zero `planned` placeholders) and dynamically reflects `RegisterPlugin` / `UpdatePluginDescriptor` / `UnregisterPlugin`.
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test -v ./pkg/pluginsdk ./app/platform`
  - Expected: FAIL (packages/symbols undefined)
- [ ] **Step 3: Implement `pkg/pluginsdk` and dynamic `app/platform`**
- [ ] **Step 4: Run tests to verify GREEN**
  - Run: `go test -race -count=1 ./pkg/pluginsdk ./app/platform ./app/platform/chatgpt`
  - Expected: PASS

---

### Task 2: SQLite `plugins` Table, Store Repo & Schema-Flexible Accounts

**Files:**
- Modify: `app/store/schema.go`
- Modify: `app/store/models.go`
- Modify: `app/store/repo_settings.go`
- Modify: `app/store/repo_accounts.go`
- Create: `app/store/repo_plugins.go`
- Test: `app/store/repo_plugins_test.go`

**Interfaces:**
- Consumes: `pluginsdk.Manifest` (stored as JSON in `manifest_json`)
- Produces:
  - `store.PluginRecord`, `store.PluginUpsertInput`, `store.SystemSettings.PluginStoreURL`
  - `(*Store).UpsertPlugin(in PluginUpsertInput) (*PluginRecord, error)`
  - `(*Store).GetPlugin(id string) *PluginRecord`
  - `(*Store).GetPluginByKind(kind string) *PluginRecord`
  - `(*Store).ListPlugins() []*PluginRecord`
  - `(*Store).SetPluginEnabled(id string, enabled bool, status, lastErr string) (*PluginRecord, error)`
  - `(*Store).SetPluginStatus(id, status, lastErr string) error`
  - `(*Store).UpdatePluginConfig(id, configJSON string) (*PluginRecord, error)`
  - `(*Store).DeletePlugin(id string) error`
  - `(*Store).CountBindingsByPlatform(kind string) (groups int64, accounts int64)`
  - `(*Store).ListSchedulableAccountsByPlatform(kind string, groupID int64) []*Account`

- [ ] **Step 1: Write failing tests in `app/store/repo_plugins_test.go`**
  - Test `plugins` CRUD, `kind` uniqueness conflict across distinct plugin IDs, `CountBindingsByPlatform`, `PluginStoreURL` persistence, `CreateAccount` allowing empty `access_token` for non-`chatgpt` platforms while still rejecting empty `access_token` for `chatgpt`, and `ListSchedulableAccountsByPlatform`.
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test -v ./app/store -run TestPlugin`
  - Expected: FAIL
- [ ] **Step 3: Implement `plugins` schema, `repo_plugins.go`, `plugin_store_url`, and non-ChatGPT `CreateAccount` flexibility**
- [ ] **Step 4: Run tests to verify GREEN**
  - Run: `go test -race -count=1 ./app/store`
  - Expected: PASS

---

### Task 3: `app/pluginhost` (Safe Zip Installer, Subprocess Supervisor, `HTTPAdapter`, Store Client)

**Files:**
- Create: `app/pluginhost/semver.go`
- Create: `app/pluginhost/installer.go`
- Create: `app/pluginhost/supervisor.go`
- Create: `app/pluginhost/http_adapter.go`
- Create: `app/pluginhost/store_client.go`
- Create: `app/pluginhost/manager.go`
- Test: `app/pluginhost/pluginhost_test.go`

**Interfaces:**
- Consumes: `pkg/pluginsdk`, `app/platform`, `app/store`
- Produces:
  - `pluginhost.Manager`, `pluginhost.PluginView`, `pluginhost.StorePluginView`
  - `pluginhost.Init(ctx context.Context, st *store.Store, hostVersion string) (*Manager, func(context.Context), error)`
  - `pluginhost.Get() *Manager`
  - `(*Manager).ListViews() []PluginView`
  - `(*Manager).InstallFromZip(ctx context.Context, zipBytes []byte, source, expectedSHA256 string, enable bool) (*PluginView, error)`
  - `(*Manager).InstallFromURL(ctx context.Context, rawURL, expectedSHA256 string, enable bool) (*PluginView, error)`
  - `(*Manager).InstallRemote(ctx context.Context, endpointURL, authToken string, enable bool) (*PluginView, error)`
  - `(*Manager).Enable(ctx context.Context, id string) (*PluginView, error)`
  - `(*Manager).Disable(ctx context.Context, id string) (*PluginView, error)`
  - `(*Manager).Reload(ctx context.Context, id string) (*PluginView, error)`
  - `(*Manager).UpdateConfig(ctx context.Context, id string, raw map[string]any) (*PluginView, error)`
  - `(*Manager).Logs(id string) ([]string, error)`
  - `(*Manager).Uninstall(ctx context.Context, id string) error`
  - `(*Manager).ListStore(ctx context.Context, forceRefresh bool) ([]StorePluginView, string, error)`
  - `(*Manager).InstallFromStore(ctx context.Context, pluginID string) (*PluginView, error)`

- [ ] **Step 1: Write failing tests in `app/pluginhost/pluginhost_test.go`**
  - Test Zip Slip (`../evil`), symlink rejection, SHA-256 mismatch rejection, `chatgpt` reserved ID rejection, `min_host_version` semver enforcement (`release-v1.0.8` vs `1.0.0` OK, vs `9.0.0` rejected).
  - Compile a real test Go plugin binary using `pkg/pluginsdk` in `t.TempDir()`, package as `.zip`, install & start via `Manager.InstallFromZip`, verify env sanitization (host `SECRET_LEAK_TEST=topsecret` is NOT present in child env), verify `ExecuteResponses` (stream + non-stream), `Models`, `TestAccount`, `Logs`, `UpdateConfig` secret preservation, `Disable`, `Enable`, `Uninstall`, remote plugin mode, and `registry.json` store install with SHA-256 check.
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test -v ./app/pluginhost`
  - Expected: FAIL
- [ ] **Step 3: Implement `app/pluginhost`**
- [ ] **Step 4: Run tests to verify GREEN**
  - Run: `go test -race -count=1 ./app/pluginhost`
  - Expected: PASS

---

### Task 4: Multi-Platform Scheduler, Gateway Hooks & Admin Plugin APIs

**Files:**
- Create: `app/service/platform_scheduler.go`
- Create: `app/service/v1_admin_plugins.go`
- Modify: `app/service/responses.go`
- Modify: `app/service/completions.go`
- Modify: `app/service/images.go`
- Modify: `app/service/models.go`
- Modify: `app/service/ops.go`
- Modify: `app/service/v1_admin_resources.go`
- Modify: `app/service/v1_admin_ops.go`
- Modify: `app/router/router.go`
- Modify: `app/app.go`
- Test: `app/service/plugin_gateway_test.go`

**Interfaces:**
- Consumes: `app/pluginhost`, `app/platform`, `app/store`
- Produces:
  - Generic account scheduler `executeWithPlatformScheduler` for `kind != platform.ChatGPT`
  - Admin HTTP endpoints `/api/v1/admin/plugins*` and `/api/v1/admin/plugin-store*`

- [ ] **Step 1: Write failing tests in `app/service/plugin_gateway_test.go`**
  - Test priority & concurrency slot scheduling across 2 plugin accounts, `429` cooldown + 1x pre-stream failover, `401` `SetAccountError` + 1x pre-stream failover, `403` pass-through WITHOUT disabling account, `/v1/images/generations` returning `501` for external plugin group, dynamic `/v1/models` + allowlist filtering, dynamic `credential_schema` required-field check & secret `extra` masking on `Accounts` API, and `/api/v1/admin/plugins*` endpoints.
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test -v ./app/service -run TestPlugin`
  - Expected: FAIL
- [ ] **Step 3: Implement scheduler, gateway/models/images/ops/account hooks, admin plugin routes, and `app/app.go` lifecycle init**
- [ ] **Step 4: Run tests to verify GREEN**
  - Run: `go test -race -count=1 ./app/service ./app/router`
  - Expected: PASS

---

### Task 5: Reference External Plugin (`plugins/openai-compat`) & Packaging Tool

**Files:**
- Create: `plugins/openai-compat/plugin.json`
- Create: `plugins/openai-compat/main.go`
- Create: `plugins/openai-compat/translate.go`
- Create: `scripts/build-plugin.sh`
- Test: `plugins/openai-compat/main_test.go`
- Test: `app/service/plugin_e2e_openai_compat_test.go`

**Interfaces:**
- Consumes: `pkg/pluginsdk`, `app/types/responses`
- Produces: Standalone `openai-compat` binary & `<id>_<version>_<goos>_<goarch>.zip` + `checksums.txt` artifact

- [ ] **Step 1: Write failing unit & E2E tests (`plugins/openai-compat/main_test.go` & `app/service/plugin_e2e_openai_compat_test.go`)**
  - Mock an OpenAI `/v1/chat/completions` + `/v1/responses` + `/v1/models` upstream; build and zip `plugins/openai-compat`; upload via `POST /api/v1/admin/plugins/install/upload`; create `openai-compat` group, account (testing both `chat_completions` and per-account `responses` `wire_mode` override), and user API key; verify `POST /api/v1/admin/accounts/:id/test`, `GET /v1/models`, `POST /v1/responses` (stream & non-stream + tool calls), `POST /v1/chat/completions` (stream & non-stream via CPA translator), billing settlement, `409 Conflict` when uninstalling while bound, and `200` clean uninstall after deleting account & group.
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test -v ./plugins/openai-compat ./app/service -run TestOpenAICompatPluginE2E`
  - Expected: FAIL
- [ ] **Step 3: Implement `plugins/openai-compat` and `scripts/build-plugin.sh` (`chmod +x`)**
- [ ] **Step 4: Run tests to verify GREEN**
  - Run: `go test -race -count=1 ./plugins/openai-compat ./app/service -run TestOpenAICompatPluginE2E`
  - Expected: PASS

---

### Task 6: Studio Frontend Plugin Center (`/admin/plugins`) & Dynamic Credential Forms

**Files:**
- Modify: `web/frontend/src/types/api.ts`
- Modify: `web/frontend/src/api/admin.ts`
- Modify: `web/frontend/src/lib/navItems.ts`
- Modify: `web/frontend/src/router/index.ts`
- Create: `web/frontend/src/views/admin/PluginsView.vue`
- Modify: `web/frontend/src/views/admin/SettingsView.vue`
- Modify: `web/frontend/src/views/admin/AccountsView.vue`
- Modify: `web/frontend/src/views/admin/OpsView.vue`
- Modify: `web/frontend/src/components/layout/AppLayout.vue`
- Modify: `web/frontend/scripts/ui-conventions.test.mjs`

**Interfaces:**
- Consumes: `/api/v1/admin/plugins*`, `/api/v1/admin/plugin-store*`, `/api/v1/admin/settings/platforms`
- Produces: `/admin/plugins` Studio UI, schema-driven `AccountsView.vue` credential form, updated `SettingsView.vue` platform overview

- [ ] **Step 1: Add failing convention tests in `web/frontend/scripts/ui-conventions.test.mjs`**
  - Assert `views/admin/PluginsView.vue` exists, `/admin/plugins` is registered in `router/index.ts` and `lib/navItems.ts`, `AccountsView.vue` renders dynamic `credential_schema` fields for non-`chatgpt` platforms, `SettingsView.vue` links to `/admin/plugins`, and all strict zero-`<select>` / zero-drawer / zero-legacy-color invariants hold across the new view.
- [ ] **Step 2: Run frontend tests to verify RED**
  - Run: `cd web/frontend && node --test scripts/ui-conventions.test.mjs`
  - Expected: FAIL
- [ ] **Step 3: Implement `PluginsView.vue` (including `multipart/form-data` `.zip` upload in `http.ts`/`admin.ts`), dynamic `AccountsView.vue` credential schema rendering, `SettingsView.vue` overview link, and dynamic platform labels**
- [ ] **Step 4: Run frontend tests, typecheck, and Vite build to verify GREEN**
  - Run: `cd web/frontend && node --experimental-strip-types --test scripts/themeAndFormat.test.mjs && node --test scripts/ui-conventions.test.mjs && npm run typecheck && npm run build`
  - Expected: PASS

---

### Task 7: Full-Stack Verification, Whole-Branch Review & `lan-108` Live Deployment

**Files:**
- All modified/created files across Tasks 1–6

- [ ] **Step 1: Run full backend race suite and frontend suite**
  - Run: `go test -race -count=1 ./... && (cd web/frontend && npm run typecheck && node --test scripts/ui-conventions.test.mjs && node --experimental-strip-types --test scripts/themeAndFormat.test.mjs && npm run build)`
  - Expected: PASS (0 failures, 0 races, 0 TS errors)
- [ ] **Step 2: Dispatch fresh `pro` whole-branch code reviewer subagent**
  - Fix any Critical/Important findings in one TDD RED→GREEN pass; record rulings and deferred minors in SDD ledger.
- [ ] **Step 3: Build & deploy `chat2api` + `openai-compat_1.0.0_linux_amd64.zip` to `lan-108`**
  - Cross-compile stripped `linux/amd64` `chat2api` binary and build `dist/plugins/openai-compat_1.0.0_linux_amd64.zip` via `scripts/build-plugin.sh`; upload binary + install/verify `openai-compat` plugin availability on `lan-108` (`http://10.96.1.108:3040`), confirming `/health` and `/api/v1/admin/plugins`.
