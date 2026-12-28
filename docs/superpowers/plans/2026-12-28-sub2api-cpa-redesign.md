# chat2api sub2api-Aligned Management & CPA Protocol Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rebuild `chat2api`'s management backend, Vue 3 + Tailwind frontend, and API protocol translation layer to align management/auth/UI 1:1 with `Wei-Shaw/sub2api` and API format translation with `router-for-me/CLIProxyAPI` (canonical OpenAI Responses API), while keeping single-binary Go + embedded SQLite and enabling only `chatgpt` at runtime with clean extension hooks for future platforms.

**Architecture:** The backend replaces the draft full-table-rewrite SQLite store with parameterized SQL CRUD + idempotent schema migrations (`app/store`), adds HS256 JWT + rotating refresh tokens + email verification/SMTP/Turnstile (`app/auth`), upgrades the account pool to multi-group + concurrency-aware scheduling with structured proxy binding (`app/token_pool`), introduces a CPA-style `Format`-pair translator registry centered on `FormatOpenAIResponse` (`app/translator`) with `chatgpt` as the sole enabled `app/platform` adapter, exposes `sub2api`-aligned `/api/v1/*` routes, and embeds a newly designed Vue 3 + Tailwind SPA (`web/frontend` → `app/webui`) at `/`.

**Tech Stack:** Go 1.27, Gin, `modernc.org/sqlite` (zero-CGO), `golang.org/x/crypto/bcrypt`, `tls_client_httpi`, Vue 3.5, TypeScript, Vite, Tailwind CSS 3.4, Pinia, Vue Router 4, Chart.js (`vue-chartjs`).

**Spec:** `docs/superpowers/specs/2026-12-28-sub2api-cpa-redesign-design.md`

## Global Constraints

- Single binary with zero CGO (`modernc.org/sqlite` + `go:embed` static SPA); no external PostgreSQL or Redis dependency.
- Default startup values: `registration_enabled = false`, `default_balance = 0`, `default_concurrency = 5`, `default_input_price_per_1m = 0`, `default_output_price_per_1m = 0`, `image_price_usd = 0`; bootstrap admin defaults to `CHAT2API_ADMIN_EMAIL` (fallback `admin@chat2api.local`) and `CHAT2API_ADMIN_PASSWORD` (fallback 16-char random written to `conf/admin.credentials.txt` with `0600`); `/setup/status` returns `{"code":0,"data":{"needs_setup":false,"step":"completed"}}`.
- Zero "API Key login" anywhere in UI or `/api/v1/auth/*`; console uses Email + Password + JWT Bearer only, while `sk-...` API keys authenticate `/v1/*` gateway traffic only.
- Managed API keys require `group_id > 0`; `subscription` groups strictly require an active subscription (403/429, no USD balance fallback); `role == "admin"` is exempt from `standard` group zero-balance gating; deleting a group with bound keys or active subscriptions returns `409 Conflict`.
- Only `chatgpt` platform is enabled at runtime; `openai`, `anthropic`, `gemini` remain `Enabled: false` reserved descriptors and are rejected on group/account creation.
- `/api/v1/*` uses `sub2api` envelope `{code, message, data}` and paginated `{items, total, page, page_size, pages}`; `/v1/*` preserves OpenAI error format `{error: {message, type, code}}` and backward compatibility for ChatGPT Web, `access_token_prefix`, direct JWT, and `api/index.go` read-only fallback.
- `moderation_rules` enforces request-side moderation only (`scope = "request"`).

## Review Focus

- **Legacy DB upgrade safety:** Upgrading an existing `conf/management.db` containing zero-email users, single `accounts.group_id`, and raw `proxies.url` must migrate cleanly without crashing on duplicate empty emails, malformed proxy URLs, or missing `account_groups` rows (pinned in Task 1).
- **Immediate JWT invalidation on password change or disable:** A valid-signature access token issued prior to password change or admin user disable must immediately fail `JWTAuth` via `token_version` / status verification rather than remaining valid until `exp` (pinned in Task 3 & Task 7).
- **Concurrent single-use code redemption race:** Concurrent redemption/registration requests submitting the same redeem code or invitation code must succeed at most once inside a serialized SQLite transaction (pinned in Task 2).
- **Fragmented & incomplete Responses SSE translation:** Translating `FormatOpenAIResponse -> FormatOpenAIChat` across reasoning deltas, interleaved multi-tool fragmented arguments, and `response.incomplete` (`max_output_tokens`) must preserve tool indices, emit all arguments, and map `finish_reason: "length"` cleanly (pinned in Task 5).
- **SPA fallback vs API/Gateway 404 & path traversal:** Browser routes (`/login`, `/register`, `/admin/accounts`) serve `index.html`, unknown `/api/v1/*` or `/v1/*` paths return JSON `404`, and static asset path traversal returns `404` (pinned in Task 8 & Task 10).

---

## File Map

- **Store (`app/store`)**:
  - `schema.go` — SQLite DDL + idempotent additive migrations (legacy `users`/`proxies`/`accounts`/`api_keys`/`groups` upgrades) + indexes
  - `models.go` — Struct definitions (`User`, `RefreshToken`, `VerifyCode`, `Proxy`, `Group`, `Account`, `APIKey`, `Subscription`, `RedeemCode`, `PromoCode`, `UsageLog`, `Monitor`, `ModerationRule`, `AuditLog`, `SystemSettings`, `PageResult`)
  - `store.go` — `Store` lifecycle (`Init`, `InitAt`, `Close`, `DB`, `SetPoolSyncHook`, bootstrap admin + default group + default settings)
  - `repo_users.go`, `repo_groups.go`, `repo_proxies.go`, `repo_accounts.go`, `repo_keys.go`, `repo_settings.go` — Parameterized SQLite CRUD + pagination/filtering
  - `repo_billing.go` — Subscriptions, redeem codes, promo codes, rolling window cost & usage settlement
  - `repo_ops.go` — Usage logs + dashboard stats/trends, monitors, request-side moderation rules, audit logs
  - `proxy_check.go` — Structured proxy probe returning `ok`, `latency_ms`, `exit_ip`, `exit_country`, `errMsg`
  - `sync.go` — Multi-group + proxy-bound `SyncPool()` and legacy YAML import
- **Auth (`app/auth`)**:
  - `jwt.go` — HS256 JWT sign/verify + refresh token generation/hashing
  - `verify.go` — 6-digit email verification & password-reset code manager + cooldown
  - `smtp.go` — Built-in `net/smtp` + TLS email sender + test helper
  - `turnstile.go` — Cloudflare Turnstile Siteverify HTTP verifier
  - `ratelimit.go` — Thread-safe per-IP sliding-window rate limiter
- **Pool & ChatGPT Backend (`app/token_pool`, `app/chatgpt_backend`)**:
  - `app/token_pool/pool.go` — Multi-group `GroupIDs []int64`, `Priority`, `Concurrency`, `InFlight`, `AcquireForGroup` with release callback
  - `app/chatgpt_backend/client.go`, `token_refresh.go` — Slot acquisition/release, 429 cooldown DB persistence, unrecoverable 401 `error` status writeback
- **CPA Translator & Platform (`app/translator`, `app/platform`)**:
  - `app/translator/formats.go`, `registry.go` — CPA-style `Format` constants & `Registry`
  - `app/translator/openai/responses/request.go`, `response.go`, `init.go` — Bidirectional `FormatOpenAIChat <-> FormatOpenAIResponse` request & stateful stream/non-stream translators
  - `app/types/responses/event.go`, `response.go` — Add `SequenceNumber`, `IncompleteEvent`, `FailedEvent`, request echo support
  - `app/platform/platform.go` — `Adapter`, `ExecutionOptions`, `ToolStreamMode`, `chatgpt` enabled + `openai`/`anthropic`/`gemini` reserved disabled descriptors
  - `app/platform/chatgpt/adapter.go` — ChatGPT Web adapter hook registered via `platform.RegisterAdapter` (removes draft `app/platform/{openai,anthropic,gemini,translator}`)
- **Middleware, Services & Router (`app/middleware`, `app/service`, `app/router`, `app/webui`)**:
  - `app/middleware/auth.go` — `JWTAuth`, `AdminAuth`, `V1Auth` (strict group/subscription/balance/CIDR/rate-limit/concurrency + serverless fallback), `AuthRateLimit`, `AdminAudit`
  - `app/service/api_response.go` — `sub2api` envelope & pagination helpers
  - `app/service/v1_auth.go`, `v1_user.go`, `v1_admin_resources.go`, `v1_admin_ops.go` — Complete `/api/v1/*` handlers (removes legacy `management.go`, `management_billing.go`)
  - `app/service/gateway_responses.go`, `responses.go`, `completions.go`, `images.go`, `responses_codex.go`, `usage_tracking.go` — Unified CPA Responses gateway + ChatGPT adapter wiring + image/token settlement
  - `app/router/router.go` — Exact `/api/v1/*`, `/v1/*`, `/health`, `/setup/status`, and root SPA fallback
  - `app/webui/webui.go` — `//go:embed all:dist` static + History fallback server (replaces `app/adminui`)
  - `app/app.go`, `api/index.go` — Register only `chatgpt` platform; wire `auth` + `store` + `router`
- **Frontend (`web/frontend`, replaces `web/admin`)** & `Dockerfile`:
  - Vue 3.5 + TypeScript + Tailwind 3.4 + Pinia + Vue Router 4 + Chart.js, building into `app/webui/dist`

---

### Task 1: SQLite Store v2 — Schema, Legacy Migrations & Core Resource Repositories

**Files:**
- Create: `app/store/models.go`
- Create: `app/store/schema.go`
- Create: `app/store/repo_users.go`
- Create: `app/store/repo_groups.go`
- Create: `app/store/repo_proxies.go`
- Create: `app/store/repo_accounts.go`
- Create: `app/store/repo_keys.go`
- Create: `app/store/repo_settings.go`
- Modify: `app/store/store.go`
- Modify: `app/store/proxy_check.go`
- Delete: `app/store/sqlite.go` (replaced by `schema.go` + parameterized repositories)
- Test: `app/store/store_v2_test.go`

**Interfaces:**
- Consumes: `modernc.org/sqlite`, `golang.org/x/crypto/bcrypt`, `chat2api/app/common`
- Produces:
  - `store.Init(ctx) (*Store, error)`, `store.InitAt(path string) (*Store, error)`, `store.Get() *Store`, `(*Store).Close() error`, `(*Store).SetPoolSyncHook(fn func())`
  - Sentinel errors: `ErrNotFound`, `ErrConflict`, `ErrInvalidInput`
  - `PageParams{Page, PageSize int; Search, Status, Role, Platform, SortBy, SortOrder string; GroupID, UserID int64}` & `PageResult[T]{Items []T; Total int64; Page, PageSize, Pages int}`
  - Users: `ListUsersPage(PageParams)`, `GetUser(id)`, `FindUserByEmail(email)`, `CreateUser(UserInput)`, `UpdateUser(id, UserUpdate)`, `AdjustUserBalance(id, delta float64, mode string)`, `IncrementTokenVersion(id)`, `BatchDisableUsers(ids []int64)`, `DeleteUser(id)`, `AuthenticateEmail(email, password)`
  - Refresh/Verify: `SaveRefreshToken(hash string, userID int64, familyID string, exp time.Time)`, `ConsumeRefreshToken(hash string) (*RefreshToken, error)`, `RevokeRefreshToken(hash string)`, `RevokeUserRefreshTokens(userID int64)`, `SaveVerifyCode(email, purpose, codeHash string, exp time.Time)`, `LastVerifyCodeTime(email, purpose string) time.Time`, `ConsumeVerifyCode(email, purpose, codeHash string) bool`
  - Groups: `ListGroupsPage(PageParams)`, `ListAllGroups()`, `ListAvailableGroupsForUser(userID int64)`, `GetGroup(id)`, `CreateGroup(GroupInput)`, `UpdateGroup(id, GroupUpdate)`, `UpdateGroupSortOrders(orders map[int64]int)`, `DeleteGroup(id)` (returns `ErrConflict` if last active group or bound keys/active subscriptions exist)
  - Proxies: `ListProxiesPage(PageParams)`, `ListAllProxies()`, `GetProxy(id)`, `ProxyURL(id)`, `CreateProxy(ProxyInput)`, `BatchCreateProxies(urls []string)`, `UpdateProxy(id, ProxyUpdate)`, `DeleteProxy(id)`, `BatchDeleteProxies(ids []int64)`, `ListProxyAccounts(proxyID int64)`, `RecordProxyTest(id int64, res ProxyCheckResult)`, `CheckProxy(rawURL string) ProxyCheckResult`, `(*Proxy).BuildURL() string`, `ParseProxyURL(raw string) (ProxyInput, error)`
  - Accounts: `ListAccountsPage(PageParams)`, `ListActiveChatGPTAccounts()`, `GetAccount(id)`, `CreateAccount(AccountInput)`, `UpdateAccount(id, AccountUpdate)` (syncs `account_groups` many-to-many), `DeleteAccount(id)`, `BatchDeleteAccounts(ids []int64)`, `BatchUpdateAccounts(ids []int64, upd AccountBatchUpdate)`, `UpdateAccountTokens(id, access, refresh, idToken string, expiresAt int64)`, `SetAccountRateLimit(id, until int64)`, `SetAccountError(id int64, msg string)`, `ClearAccountError(id int64)`, `ClearAccountRateLimit(id int64)`, `SetAccountSchedulable(id int64, sched bool)`
  - API Keys: `ListAPIKeysPage(PageParams)`, `GetAPIKey(id)`, `FindAPIKey(key string)`, `CreateAPIKey(APIKeyInput)` (validates `group_id > 0`), `UpdateAPIKey(id, APIKeyUpdate)`, `ResetAPIKeyValue(id)`, `DeleteAPIKey(id)`
  - Settings: `GetSystemSettings() SystemSettings`, `UpdateSystemSettings(map[string]string) (SystemSettings, error)`, `GetJWTSecret() []byte`

- [ ] **Step 1: Write failing tests for Task 1 in `app/store/store_v2_test.go`**

Pin these tests with exact assertions:
- `TestInitAt_BootstrapDefaults`: creates fresh temp SQLite DB -> verifies 1 `admin` user with email `admin@chat2api.local`, `conf/admin.credentials.txt` exists with `0600` perms, 1 `default` group (`platform="chatgpt"`, `status="active"`), and `GetSystemSettings()` has `RegistrationEnabled == false`, `DefaultBalance == 0`, `DefaultConcurrency == 5`, `DefaultInputPricePer1M == 0`, `DefaultOutputPricePer1M == 0`, `ImagePriceUSD == 0`, and non-empty 32-byte `GetJWTSecret()`.
- `TestLegacyDBMigration`: seeds a raw SQLite DB using the old `sqlite.go` schema (2 users with empty emails `alice` and `bob`, 1 proxy with `url="socks5://u:p@127.0.0.1:1080"` and 1 proxy with malformed `url="not a url"`, 1 account with `group_id=2` and no `account_groups` table) -> calls `InitAt` -> asserts users received unique fallback emails `alice@chat2api.local` and `bob@chat2api.local`, valid proxy migrated to `protocol="socks5", host="127.0.0.1", port=1080, username="u", password="p"`, malformed proxy did not crash migration, and `account_groups` contains `(account_id, 2)`.
- `TestAccountManyToManyGroupsAndProxyBinding`: creates 2 groups + 1 proxy + 1 account bound to both `group_ids=[g1, g2]` and `proxy_id=p1` -> asserts `GetAccount` returns both `GroupIDs`, `ListAccountsPage` filtered by `GroupID=g2` returns the account, `ListProxyAccounts(p1)` returns the account, and `DeleteProxy(p1)` sets `account.ProxyID = 0`.
- `TestGroupDeletionConflictGuard`: creates second group `vip` (`is_exclusive=true`), binds an API key to `vip` -> asserts `DeleteGroup(vip)` returns `errors.Is(err, ErrConflict)` -> deletes key -> asserts `DeleteGroup(vip)` succeeds and cleans `account_groups` -> asserts deleting the last remaining `default` group returns `ErrConflict`.
- `TestAPIKeyRequiresValidGroup`: asserts `CreateAPIKey` with `GroupID: 0` fails with `ErrInvalidInput`; with valid `GroupID` creates `sk-` key and supports `CustomKey`, `IPWhitelist`, `IPBlacklist`, `Quota`, `RateLimit5h/1d/7d`.
- `TestCheckProxyParsesTrace`: parses Cloudflare trace payload (`ip=1.2.3.4\nloc=US\n`) helper into `exit_ip="1.2.3.4"` and `exit_country="US"`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./app/store -run 'TestInitAt_BootstrapDefaults|TestLegacyDBMigration|TestAccountManyToManyGroupsAndProxyBinding|TestGroupDeletionConflictGuard|TestAPIKeyRequiresValidGroup|TestCheckProxyParsesTrace' -v`
Expected: FAIL (compile error: missing types/methods)

- [ ] **Step 3: Implement `models.go`, `schema.go`, `store.go`, `proxy_check.go`, and core repositories (`repo_users.go`, `repo_groups.go`, `repo_proxies.go`, `repo_accounts.go`, `repo_keys.go`, `repo_settings.go`), and remove `sqlite.go`**

- Use `PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;` with `db.SetMaxOpenConns(1)` for serialized SQLite writes without lock contention.
- In `schema.go`, run `CREATE TABLE IF NOT EXISTS` for all 14 tables and idempotent `PRAGMA table_info(<table>)` column checks + `ALTER TABLE ... ADD COLUMN` migrations, followed by data backfill for legacy `users.email`, `proxies.url`, `accounts.group_id -> account_groups`, `accounts.access_token -> credentials JSON`.
- Keep context helpers `WithAPIKey(ctx, *APIKey)` and `APIKeyFromContext(ctx)` exported in `app/store` so existing callers remain compatible.
- Update `app/store/store_test.go` (old draft tests) if superseded or adapt it to the new API so `go test ./app/store` compiles cleanly.

- [ ] **Step 4: Run `app/store` tests to verify Task 1 passes**

Run: `go test ./app/store -v`
Expected: PASS

- [ ] **Step 5: Commit Task 1**

```bash
git add app/store
git commit -m "feat(store): migrate to parameterized sqlite v2 schema with multi-group accounts and structured proxies"
```

---

### Task 2: Store Billing, Subscriptions, Redeem/Promo Codes, Usage Analytics, Monitors, Moderation & Audits

**Files:**
- Create: `app/store/repo_billing.go`
- Create: `app/store/repo_ops.go`
- Delete: `app/store/billing.go`, `app/store/ops.go` (replaced by parameterized `repo_billing.go` and `repo_ops.go`)
- Test: `app/store/billing_ops_test.go`

**Interfaces:**
- Consumes: Task 1 `Store.db`, `User`, `Group`, `APIKey`, `SystemSettings`, `PageParams`, `PageResult`
- Produces:
  - Subscriptions: `ListSubscriptionsPage(PageParams)`, `ListUserSubscriptions(userID int64)`, `GetActiveUserGroupSubscription(userID, groupID int64)`, `AssignSubscription(SubscriptionAssignInput)`, `ExtendSubscription(id int64, days int)`, `ResetSubscriptionQuota(id int64)`, `RevokeSubscription(id int64)`, `RestoreSubscription(id int64)`, `CheckSubscriptionWindowQuota(sub *Subscription, group *Group) (bool, string)`
  - Redeem Codes: `ListRedeemCodesPage(PageParams)`, `RedeemCodeStats()`, `GenerateRedeemCodes(RedeemGenerateInput) ([]*RedeemCode, error)`, `ExpireRedeemCode(id int64)`, `DeleteRedeemCode(id int64)`, `BatchDeleteRedeemCodes(ids []int64)`, `RedeemCodeForUser(userID int64, code string) (*RedeemResult, error)`, `ValidateInvitationCode(code string) (*RedeemCode, error)`, `ConsumeInvitationCodeTx(tx *sql.Tx, code string, userID int64) error`, `ListUserRedeemHistory(userID int64)`
  - Promo Codes: `ListPromoCodesPage(PageParams)`, `CreatePromoCode(PromoCodeInput)`, `UpdatePromoCode(id int64, PromoCodeUpdate)`, `DeletePromoCode(id int64)`, `ValidatePromoCode(code string) (*PromoCode, error)`, `ConsumePromoCodeTx(tx *sql.Tx, code string) (float64, error)`
  - Usage & Settlement: `SettleRequestUsage(UsageSettlementInput) (*UsageLog, error)`, `APIKeyWindowSpend(apiKeyID int64) (spend5h, spend1d, spend7d float64)`, `ListUsageLogsPage(UsageFilter)`, `UsageSummary(userID int64, days int)`, `DashboardStats(userID int64)`, `DashboardTrend(userID int64, days int)`, `DashboardModels(userID int64, days int)`, `DashboardGroups(days int)`
  - Ops: `ListMonitors()`, `GetMonitor(id)`, `CreateMonitor(MonitorInput)`, `UpdateMonitor(id, MonitorInput)`, `DeleteMonitor(id)`, `RecordMonitorResult(id, ok, latency, errMsg)`, `ListModerationRules()`, `CreateModerationRule(ModerationRuleInput)` (forces `scope="request"`), `UpdateModerationRule(id, ModerationRuleInput)`, `DeleteModerationRule(id)`, `ModerateRequest(text string) ModerationDecision`, `AppendAudit(actor, action, target, detail string)`, `ListAuditsPage(PageParams)`

- [ ] **Step 1: Write failing tests in `app/store/billing_ops_test.go`**

Pin these tests with exact assertions:
- `TestSubscriptionWindowResetAndStrictQuota`: assigns subscription to a `subscription` group with `daily_limit_usd = 1.0`, settles `$0.60` + `$0.50` -> asserts `CheckSubscriptionWindowQuota` returns `allowed=false` once daily spend >= `1.0`, `ResetSubscriptionQuota` resets usage to `0`, and `RevokeSubscription`/`RestoreSubscription` toggles status cleanly.
- `TestConcurrentRedeemCodeSingleUseRace`: generates 1 balance redeem code (`$10.0`), launches 8 goroutines calling `RedeemCodeForUser` concurrently -> asserts exactly 1 succeeds, 7 fail, user balance is `$10.0`, and code status is `"used"`.
- `TestPromoCodeValidationAndMaxUses`: creates promo code with `bonus_amount=2.5`, `max_uses=1` -> asserts first consume inside tx succeeds with `2.5` and second fails.
- `TestSettleRequestUsage_StandardVsSubscription`: tests (a) zero-price mode records tokens & `cost_usd=0` without modifying balance; (b) non-zero pricing on `standard` group deducts `users.balance` using `group.rate_multiplier` while `admin` balance stays non-blocking; (c) `subscription` group increments subscription rolling window without deducting `users.balance`; (d) `APIKeyWindowSpend` reflects recent 5h/1d/7d cost accurately.
- `TestModerationRequestOnly`: creates `block` and `mask` rules (even if caller passes `scope="response"`, stored as `scope="request"`) -> asserts `ModerateRequest` blocks matching keyword and masks regex match with `***`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./app/store -run 'TestSubscriptionWindowResetAndStrictQuota|TestConcurrentRedeemCodeSingleUseRace|TestPromoCodeValidationAndMaxUses|TestSettleRequestUsage_StandardVsSubscription|TestModerationRequestOnly' -v`
Expected: FAIL

- [ ] **Step 3: Implement `app/store/repo_billing.go` and `app/store/repo_ops.go`, remove old `billing.go` and `ops.go`**

- Execute redeem/invitation/promo consumption using atomic conditional `UPDATE ... WHERE status='unused'` / `WHERE max_uses=0 OR used_count < max_uses` and verify `RowsAffected() == 1` inside a SQLite transaction to eliminate double-spend races.
- Compute `DashboardTrend` over the last N days using SQL `GROUP BY date(created_at, 'unixepoch', 'localtime')` returning dense zero-filled daily points.

- [ ] **Step 4: Run all `app/store` tests**

Run: `go test ./app/store -v`
Expected: PASS

- [ ] **Step 5: Commit Task 2**

```bash
git add app/store
git commit -m "feat(store): implement sqlite billing, subscriptions, redeem/promo codes, usage analytics, and ops repos"
```

---

### Task 3: Auth Engine — JWT HS256, Refresh Rotation, Verify Codes, SMTP & Turnstile

**Files:**
- Create: `app/auth/jwt.go`
- Create: `app/auth/verify.go`
- Create: `app/auth/smtp.go`
- Create: `app/auth/turnstile.go`
- Create: `app/auth/ratelimit.go`
- Test: `app/auth/auth_test.go`

**Interfaces:**
- Consumes: `chat2api/app/store` (`Store`, `User`, `SystemSettings`), Go stdlib (`crypto/hmac`, `crypto/sha256`, `net/smtp`, `crypto/tls`, `net/http`)
- Produces:
  - `type Claims struct { Sub int64; Email, Role string; Ver int; Exp, Iat int64 }`
  - `type TokenPair struct { AccessToken, RefreshToken, TokenType string; ExpiresIn int }`
  - `SignAccessToken(secret []byte, u *store.User, ttl time.Duration) (string, error)`
  - `ParseAccessToken(secret []byte, token string) (*Claims, error)`
  - `IssueTokenPair(st *store.Store, u *store.User) (*TokenPair, error)`
  - `RotateRefreshToken(st *store.Store, rawRefresh string) (*TokenPair, *store.User, error)`
  - `RevokeRefreshToken(st *store.Store, rawRefresh string)`
  - `GenerateAndSendVerifyCode(st *store.Store, email, purpose string) (countdown int, err error)`
  - `VerifyAndConsumeCode(st *store.Store, email, purpose, code string) bool`
  - `SendSMTPMail(cfg store.SystemSettings, to, subject, body string) error`
  - `VerifyTurnstile(ctx context.Context, secretKey, token, remoteIP string) error`
  - `NewIPRateLimiter() *IPRateLimiter` with `Allow(bucket, ip string, limit int, window time.Duration) bool`

- [ ] **Step 1: Write failing tests in `app/auth/auth_test.go`**

Pin these tests with exact assertions:
- `TestJWTSignParseAndTamperReject`: signs token for user -> parses back matching `Sub`, `Email`, `Role`, `Ver`; tampered payload or expired token returns error.
- `TestRefreshTokenRotationAndReplayReject`: issues pair -> rotates once successfully -> replaying the already-consumed first refresh token fails AND revokes the token family; rotating after `IncrementTokenVersion` / user disable fails.
- `TestVerifyCodeCooldownAndSingleUse`: saves verify code directly / via mock sender -> checks cooldown rejects rapid resend -> consumes once returning `true` -> second consume returns `false`.
- `TestVerifyTurnstileMockServer`: uses `httptest.NewServer` overriding verify endpoint -> `success: true` returns `nil`, `success: false` returns error, empty token returns error.
- `TestIPRateLimiterWindow`: allows `5` requests per minute, rejects 6th, allows different IP independently.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./app/auth -v`
Expected: FAIL

- [ ] **Step 3: Implement `jwt.go`, `verify.go`, `smtp.go`, `turnstile.go`, and `ratelimit.go`**

- Implement compact zero-dependency HS256 JWT (base64url header/payload + constant-time `hmac.Equal` signature verify).
- Store only `sha256` hex of refresh tokens and 6-digit verify codes in SQLite.
- Expose a package-level `turnstileVerifyURL` var (default `"https://challenges.cloudflare.com/turnstile/v0/siteverify"`) for deterministic unit tests.

- [ ] **Step 4: Run `app/auth` tests**

Run: `go test ./app/auth -v`
Expected: PASS

- [ ] **Step 5: Commit Task 3**

```bash
git add app/auth
git commit -m "feat(auth): add HS256 JWT, rotating refresh tokens, verify codes, SMTP, Turnstile, and IP rate limiter"
```

---

### Task 4: Multi-Group Account Scheduler & Proxy Binding

**Files:**
- Modify: `app/token_pool/pool.go`
- Modify: `app/store/sync.go`
- Modify: `app/chatgpt_backend/client.go`
- Modify: `app/chatgpt_backend/token_refresh.go`
- Modify: `app/service/completions.go` (persist 429 cooldown to store as well as pool)
- Test: `app/token_pool/pool_v2_test.go`

**Interfaces:**
- Consumes: Task 1 `store.ListActiveChatGPTAccounts()`, `store.ProxyURL(id)`, `store.SetAccountRateLimit`, `store.SetAccountError`, `store.UpdateAccountTokens`
- Produces:
  - `token_pool.AccessToken` extended with `GroupIDs []int64`, `Priority int`, `Concurrency int`
  - `(*AccessTokenPool).AcquireForGroup(groupID int64) (tok *AccessToken, release func())`
  - `(*AccessTokenPool).GetRefreshableAccessTokenForGroup(groupID int64) *AccessToken` (matches `GroupIDs` slice)
  - `(*AccessTokenPool).NextAvailableAtForGroup(groupID int64) int64` (matches `GroupIDs` slice)
  - `(*AccessTokenPool).InFlightCount(accountID int64) int`
  - `(*chatgpt_backend.Client).Release()` (idempotent slot release called via defer by callers)

- [ ] **Step 1: Write failing tests in `app/token_pool/pool_v2_test.go`**

Pin these tests with exact assertions:
- `TestPoolMultiGroupSelection`: account A in `GroupIDs=[1, 2]`, account B in `GroupIDs=[2]` -> `AcquireForGroup(1)` returns only A; `AcquireForGroup(2)` round-robins across A and B.
- `TestPoolPriorityAndConcurrencySlots`: account A (`Priority=10, Concurrency=1`), account B (`Priority=20, Concurrency=2`) -> 1st acquire picks A; while A is held, 2nd acquire spills to B; once A is released, next acquire picks A again; when both saturated, returns `nil`.
- `TestSyncPoolBindsActiveProxyAndSkipsInactive`: active account with active proxy gets proxy `BuildURL()`; active account with disabled proxy falls back to `""` (global proxy); `schedulable=false` or `status="error"` account is excluded from pool.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./app/token_pool -v`
Expected: FAIL

- [ ] **Step 3: Implement multi-group priority/concurrency scheduler in `app/token_pool/pool.go`, update `app/store/sync.go`, `app/chatgpt_backend/client.go`, `token_refresh.go`, and 429 persistence**

- Preserve legacy `GroupID` field compatibility helper (`belongsToGroup(groupID int64) bool` checks `GroupIDs` and falls back to `GroupID` if `GroupIDs` empty) so existing `pool_meta_test.go` passes untouched.
- In `chatgpt_backend.NewWithContext`: acquire via `AcquireForGroup`, attach release func to `Client.releaseFn` (called automatically on setup error or via `defer backend.Release()` in callers), and on unrecoverable 401 refresh failure call `store.Get().SetAccountError(acc.StoreAccountID, err.Error())`.
- In `service/completions.go` `handleResponseError`: on HTTP 429, look up pool token metadata and also persist `store.Get().SetAccountRateLimit(meta.StoreAccountID, canUseAt)`.

- [ ] **Step 4: Run tests across `token_pool`, `chatgpt_backend`, `store`**

Run: `go test ./app/token_pool ./app/chatgpt_backend ./app/store -v`
Expected: PASS

- [ ] **Step 5: Commit Task 4**

```bash
git add app/token_pool app/store/sync.go app/chatgpt_backend app/service/completions.go
git commit -m "feat(pool): support multi-group priority/concurrency scheduling and structured proxy binding"
```

---

### Task 5: CPA-Style Translator Registry & Bidirectional `openai <-> openai-response` Translators

**Files:**
- Create: `app/translator/formats.go`
- Create: `app/translator/registry.go`
- Create: `app/translator/openai/responses/init.go`
- Create: `app/translator/openai/responses/request.go`
- Create: `app/translator/openai/responses/response.go`
- Create: `app/translator/init.go`
- Modify: `app/types/responses/event.go`
- Modify: `app/types/responses/response.go`
- Test: `app/translator/registry_test.go`
- Test: `app/translator/openai/responses/translator_test.go`

**Interfaces:**
- Consumes: `chat2api/app/types/responses`, `chat2api/app/types/completions`
- Produces:
  - `translator.Format` constants: `FormatOpenAIResponse = "openai-response"`, `FormatOpenAIChat = "openai"`, `FormatChatGPTWeb = "chatgpt-web"`, reserved `FormatClaude = "claude"`, `FormatGemini = "gemini"`, `FormatCodex = "codex"`
  - `type RequestTransform func(model string, rawJSON []byte, stream bool) ([]byte, error)`
  - `type ResponseStreamTransform func(ctx context.Context, model string, origReq, translatedReq, rawChunk []byte, state *any) [][]byte`
  - `type ResponseNonStreamTransform func(ctx context.Context, model string, origReq, translatedReq, rawResp []byte, state *any) []byte`
  - `type ResponseTransform struct { Stream ResponseStreamTransform; NonStream ResponseNonStreamTransform }`
  - `translator.Default()`, `Register(from, to Format, req RequestTransform, resp ResponseTransform)`, `TranslateRequest(from, to Format, model string, rawJSON []byte, stream bool) ([]byte, error)`, `TranslateStream(...) [][]byte`, `TranslateNonStream(...) []byte`, `HasRequestTransformer(from, to Format) bool`, `HasResponseTransformer(from, to Format) bool`
  - `responses.Event` extended with `SequenceNumber int` (`json:"sequence_number,omitempty"`), `IncompleteEvent(...)`, `FailedEvent(...)`, and `responses.SSE(ev)`
  - Registered transforms:
    - Request: `FormatOpenAIChat -> FormatOpenAIResponse` (`ConvertChatCompletionsRequestToResponses`)
    - Response: `FormatOpenAIResponse -> FormatOpenAIChat` (`ConvertResponsesStreamToChatCompletions`, `ConvertResponsesNonStreamToChatCompletions`)

- [ ] **Step 1: Write failing tests in `app/translator/registry_test.go` and `app/translator/openai/responses/translator_test.go`**

Pin these tests with exact assertions:
- `TestRegistryRegisterAndLookup`: verifies thread-safe `Register`, `HasRequestTransformer`, `HasResponseTransformer`, passthrough when `from == to`, and clean error when unregistered pair requested.
- `TestChatCompletionsRequestToResponses`: converts Chat Completions JSON containing `system` + multimodal `user` (`text` + `image_url`) + `assistant` with `tool_calls` + `tool` result + `tools` + legacy `functions` + `tool_choice` + `response_format` (`json_schema`) + `max_completion_tokens` + `reasoning_effort` + `conversation_id` -> verifies exact Responses JSON (`instructions`, `input` items with `input_image`/`function_call`/`function_call_output`, `tools`, `text.format`, `max_output_tokens`, `reasoning.effort`, `conversation_id`).
- `TestResponsesStreamToChatCompletions_ReasoningMultiToolAndIncomplete`: feeds a full Responses SSE sequence containing `response.created`, `response.reasoning_summary_text.delta` (2 chunks), `response.output_text.delta` (2 chunks), two interleaved `response.output_item.added(function_call)` + fragmented `response.function_call_arguments.delta` chunks, and `response.completed` (plus a second subtest ending in `response.incomplete` with `reason: "max_output_tokens"`) -> verifies emitted OpenAI Chat Completion SSE chunks carry `delta.reasoning_content`, `delta.content`, indexed `delta.tool_calls` (`index: 0` and `index: 1`) with intact concatenated arguments, final `finish_reason` (`"tool_calls"` / `"length"`), `usage`, and `data: [DONE]\n\n`.
- `TestResponsesNonStreamToChatCompletions`: converts Responses JSON with reasoning + text + tool calls + usage into valid `chat.completion` JSON with `reasoning_content`, `tool_calls`, `finish_reason`, `usage`, `conversation_id`, `message_id`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./app/translator/... -v`
Expected: FAIL

- [ ] **Step 3: Implement `app/translator` registry, `app/types/responses` sequence/incomplete/failed extensions, and `app/translator/openai/responses/*`**

- Mirror CPA's `sdk/translator/registry.go` design (independent `NewRegistry()` + global `Default()`, stateful `state *any` initialized on first chunk).
- Ensure `app/translator/init.go` blank-imports `_ "chat2api/app/translator/openai/responses"` (and documents where future `claude` / `gemini` translator imports plug in).

- [ ] **Step 4: Run translator & types tests**

Run: `go test ./app/translator/... ./app/types/... -v`
Expected: PASS

- [ ] **Step 5: Commit Task 5**

```bash
git add app/translator app/types/responses
git commit -m "feat(translator): add CPA-style format registry and openai <-> openai-response translators"
```

---

### Task 6: Platform Registry 收口 (ChatGPT-Only) & Unified Responses Gateway Pipeline

**Files:**
- Modify: `app/platform/platform.go`
- Delete: `app/platform/openai/`, `app/platform/anthropic/`, `app/platform/gemini/`, `app/platform/translator/`
- Create: `app/platform/chatgpt/adapter.go`
- Create: `app/service/gateway_responses.go`
- Modify: `app/service/responses.go`
- Modify: `app/service/responses_stream.go`
- Modify: `app/service/responses_codex.go`
- Modify: `app/service/completions.go`
- Modify: `app/service/images.go`
- Modify: `app/service/platform_gateway.go`
- Modify: `app/service/usage_tracking.go`
- Modify: `app/app.go`
- Modify: `api/index.go`
- Test: `app/service/gateway_cpa_test.go`

**Interfaces:**
- Consumes: Task 2 `SettleRequestUsage`, Task 4 `chatgpt_backend.Client.Release()`, Task 5 `app/translator` (`FormatOpenAIChat`, `FormatOpenAIResponse`, `TranslateRequest`, `TranslateStream`, `TranslateNonStream`)
- Produces:
  - `platform.ToolStreamMode` (`ToolStreamBufferAndRetry`, `ToolStreamIncremental`) & `platform.ExecutionOptions{ToolStreamMode ToolStreamMode; GinContext *gin.Context}`
  - `platform.Adapter.ExecuteResponses(ctx context.Context, rawResponsesReq []byte, opts ExecutionOptions, emit func(responses.Event) error) (*responses.Response, error)`
  - `platform.IsEnabled(kind Kind) bool` — returns `true` ONLY for `platform.ChatGPT`; `Descriptors()` marks `chatgpt` `Enabled: true, BuiltIn: true` and `openai`/`anthropic`/`gemini` `Enabled: false, BuiltIn: false`
  - `service.Responses(c *gin.Context)` & `service.Completions(c *gin.Context)` both route through unified canonical Responses execution + CPA translator + request-side moderation + model allowlist + `SettleRequestUsage`
  - `service.ImagesGenerations`, `service.ImagesEdits`, and Codex `image_generation` settle image usage via `recordImageUsage(c, model, count, path)`

- [ ] **Step 1: Write failing tests in `app/service/gateway_cpa_test.go`**

Pin these tests with exact assertions:
- `TestPlatformRegistryOnlyChatGPTEnabled`: imports `app/platform/chatgpt` -> asserts `platform.IsEnabled(platform.ChatGPT) == true` and `platform.IsEnabled(platform.OpenAI) == false`, `platform.IsEnabled(platform.Anthropic) == false`, `platform.IsEnabled(platform.Gemini) == false`.
- `TestGatewayCompletionsRoutesThroughCPATranslator`: registers a mock `chatgpt` adapter returning deterministic Responses SSE events (reasoning + text + tool_call + usage) -> sends `POST /v1/chat/completions` (both `stream=true` and `stream=false`) -> asserts mock adapter received canonical Responses JSON with `ToolStreamIncremental`, client received valid OpenAI Chat Completions SSE / JSON, and `usage_logs` recorded exact `input_tokens`, `output_tokens`, `reasoning_tokens`.
- `TestGatewayResponsesEmitsMonotonicSequenceNumbers`: sends `POST /v1/responses` (`stream=true`) against mock adapter -> asserts mock received `ToolStreamBufferAndRetry` and emitted SSE events have strictly increasing `sequence_number` from `0` through `response.completed`.
- `TestGatewayModerationBlocksAndMasks`: adds request-side `block` and `mask` rules -> verifies both `/v1/responses` and `/v1/chat/completions` return `400` on blocked prompt and forward masked prompt on `mask` rule.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./app/service -run 'TestPlatformRegistryOnlyChatGPTEnabled|TestGatewayCompletionsRoutesThroughCPATranslator|TestGatewayResponsesEmitsMonotonicSequenceNumbers|TestGatewayModerationBlocksAndMasks' -v`
Expected: FAIL

- [ ] **Step 3: Remove draft non-ChatGPT platform adapters, refactor `app/platform`, implement `app/platform/chatgpt`, and wire unified `/v1/responses`, `/v1/chat/completions`, and image usage settlement**

- Delete `app/platform/openai`, `app/platform/anthropic`, `app/platform/gemini`, `app/platform/translator`.
- In `app/app.go` and `api/index.go`, replace the 3 non-ChatGPT blank imports with `_ "chat2api/app/translator"` and `_ "chat2api/app/platform/chatgpt"`.
- In `app/service/gateway_responses.go`, implement the ChatGPT `ExecuteResponses` engine wrapping existing `runResponsesTextChat`, `streamResponsesTextEvents`, `streamResponsesFunctionCallingEvents` (for `ToolStreamBufferAndRetry`), and streaming incremental + `MAX_CONTINUE_COUNT` auto-continue (for `ToolStreamIncremental`), stamping monotonic `sequence_number` on every emitted `responses.Event` and calling `defer backend.Release()`.
- Update `usage_tracking.go` to call `st.SettleRequestUsage` with exact `model`, `path`, `stream`, `input_tokens`, `output_tokens`, `reasoning_tokens`, `account_id`, `group_id`, `duration_ms`, `status_code`.

- [ ] **Step 4: Run all backend tests so far (including pre-existing ChatGPT tests)**

Run: `go test ./app/platform/... ./app/translator/... ./app/service/... ./app/chatgpt_backend/... ./app/conf/... ./app/token_pool/... ./app/types/... ./app/so/... -v`
Expected: PASS

- [ ] **Step 5: Commit Task 6**

```bash
git add app/platform app/service app/app.go api/index.go
git commit -m "feat(gateway): unify /v1/responses and /v1/chat/completions via CPA translator and chatgpt-only platform"
```

---

### Task 7: `sub2api`-Aligned Middleware, Response Envelope & Public/Auth/User `/api/v1/*` API

**Files:**
- Create: `app/service/api_response.go`
- Create: `app/service/v1_auth.go`
- Create: `app/service/v1_user.go`
- Modify: `app/middleware/auth.go`
- Test: `app/service/v1_auth_user_test.go`

**Interfaces:**
- Consumes: Task 1-3 `store` + `auth`, `app/conf`, `app/platform`
- Produces:
  - `service.RespSuccess`, `RespCreated`, `RespPaginated`, `RespError` (`{code, message, data}`)
  - Middleware: `middleware.JWTAuth`, `middleware.AdminAuth`, `middleware.V1Auth` (checks IP CIDR whitelist/blacklist, key status/expiry/quota/5h-1d-7d spend, mandatory `group_id > 0`, strict `subscription` vs `standard` balance with admin exemption, group RPM, user concurrency slot with `defer` release; plus `store == nil` serverless fallback), `middleware.AuthRateLimit(bucket, limit, window)`, `middleware.AdminAudit`
  - Handlers:
    - Public/Common: `Health`, `SetupStatus`, `GetPublicSettings`
    - Auth: `V1AuthRegister`, `V1AuthLogin`, `V1AuthRefresh`, `V1AuthLogout`, `V1AuthSendVerifyCode`, `V1AuthValidatePromoCode`, `V1AuthValidateInvitationCode`, `V1AuthForgotPassword`, `V1AuthResetPassword`, `V1AuthMe`
    - User: `V1UserGetProfile`, `V1UserUpdateProfile`, `V1UserChangePassword`, `V1UserListKeys`, `V1UserGetKey`, `V1UserCreateKey`, `V1UserUpdateKey`, `V1UserDeleteKey`, `V1UserAvailableGroups`, `V1UserUsageList`, `V1UserUsageStats`, `V1UserDashboardStats`, `V1UserDashboardTrend`, `V1UserDashboardModels`, `V1UserSubscriptions`, `V1UserActiveSubscriptions`, `V1UserSubscriptionSummary`, `V1UserRedeem`, `V1UserRedeemHistory`

- [ ] **Step 1: Write failing tests in `app/service/v1_auth_user_test.go`**

Pin these tests with exact assertions:
- `TestAuthRegistrationMatrix`:
  - Default (`registration_enabled=false`): `POST /api/v1/auth/register` returns `403`.
  - Enable registration + email suffix whitelist (`["example.com"]`) + invitation code + promo code: rejects wrong domain (`400`), rejects missing invitation (`400`), succeeds with valid invitation + promo code (`200`, `code=0`, returns `access_token`, `refresh_token`, `user.balance == promo_bonus`, `user.concurrency == 5`).
- `TestAuthLoginRefreshLogoutAndStaleJWTRevocation`: logs in with email+password -> calls `GET /api/v1/auth/me` (`200`) -> calls `PUT /api/v1/user/password` -> asserts previous `access_token` is immediately rejected with `401` (`token_version` mismatch!) -> logs in with new password -> rotates refresh token -> logs out -> replay of revoked refresh token returns `401`.
- `TestAPIKeyCannotAccessConsoleAuth`: passes a valid managed `sk-...` API key in `Authorization: Bearer sk-...` to `GET /api/v1/auth/me`, `GET /api/v1/keys`, and `GET /api/v1/admin/users` -> asserts ALL return `401`.
- `TestV1AuthStrictGating`: tests (a) IP blacklist blocks with `403`, IP whitelist CIDR allows matching IP and rejects other IP; (b) `subscription` group rejects unsubscribed user with `403` even if user has `$100` balance; (c) `standard` group with non-zero model price rejects normal user with `$0` balance (`402`/`429`) but allows `role="admin"` with `$0` balance; (d) user concurrency limit rejects excess concurrent request with `429`; (e) `store == nil` falls back to `conf.GetApp().Auth.AccessTokens`.
- `TestUserAvailableGroupsExcludesUnassignedExclusiveAndUnsubscribed`: creates `default` (standard), `vip` (exclusive), `pro-sub` (subscription) -> normal user sees only `default`; after adding `vip` to `allowed_groups` and assigning `pro-sub` subscription, user sees all 3; attempting `POST /api/v1/keys` with unauthorized group returns `403`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./app/service -run 'TestAuthRegistrationMatrix|TestAuthLoginRefreshLogoutAndStaleJWTRevocation|TestAPIKeyCannotAccessConsoleAuth|TestV1AuthStrictGating|TestUserAvailableGroupsExcludesUnassignedExclusiveAndUnsubscribed' -v`
Expected: FAIL

- [ ] **Step 3: Implement `api_response.go`, `v1_auth.go`, `v1_user.go`, and updated `app/middleware/auth.go`**

- Use `net.ParseCIDR` / `net.ParseIP` for IP whitelist/blacklist matching on `c.ClientIP()`.
- Track per-user active concurrent requests in an in-memory map in `middleware` with `defer release()` inside `V1Auth` (`c.Next()` runs before `release()`).
- Ensure `User` DTO never exposes `password_hash`, and `Account` DTO always redacts secrets (`access_token`/`refresh_token`/`id_token`).

- [ ] **Step 4: Run tests**

Run: `go test ./app/middleware ./app/service -run 'TestAuth|TestAPIKeyCannot|TestV1Auth|TestUserAvailable' -v`
Expected: PASS

- [ ] **Step 5: Commit Task 7**

```bash
git add app/middleware/auth.go app/service/api_response.go app/service/v1_auth.go app/service/v1_user.go app/service/v1_auth_user_test.go
git commit -m "feat(api): add sub2api-aligned auth, registration, user self-service, and strict V1Auth middleware"
```

---

### Task 8: `sub2api`-Aligned Admin `/api/v1/admin/*` API & Complete Router Assembly

**Files:**
- Create: `app/service/v1_admin_resources.go`
- Create: `app/service/v1_admin_ops.go`
- Delete: `app/service/management.go`, `app/service/management_billing.go`
- Modify: `app/router/router.go`
- Modify: `app/service/ops.go` (adapt monitor loop & moderation helper to v2 store signatures)
- Test: `app/service/v1_admin_test.go`

**Interfaces:**
- Consumes: Task 1-3 `store` + `auth`, Task 6 `platform.IsEnabled`/`Descriptors`, Task 7 `api_response.go` + `middleware`
- Produces:
  - All `/api/v1/admin/*` handlers listed in Spec §5.4:
    - Dashboard (`/dashboard/{stats,realtime,trend,models,groups}`)
    - Users (`/users`, `/:id`, `/:id/balance`, `/:id/{api-keys,usage,subscriptions}`, `/batch-disable`)
    - Groups (`/groups`, `/all`, `/:id`, `/:id/{stats,api-keys}`, `/sort-order`)
    - Accounts (`/accounts`, `/:id`, `/:id/{test,refresh,clear-error,clear-rate-limit,schedulable}`, `/batch-delete`, `/batch-update`)
    - Proxies (`/proxies`, `/all`, `/batch`, `/batch-delete`, `/:id`, `/:id/test`, `/:id/accounts`)
    - API Keys (`/api-keys`, `/:id`, `/:id/reset`)
    - Subscriptions (`/subscriptions`, `/assign`, `/:id/{extend,reset-quota,revoke,restore}`)
    - Redeem & Promo Codes (`/redeem-codes`, `/stats`, `/generate`, `/batch-delete`, `/:id/expire`; `/promo-codes`)
    - Usage, Monitors, Moderation, Audit Logs, Settings (`/settings`, `/settings/test-smtp`, `/settings/platforms`)
  - Updated `router.NewEngine()` mounting `/health`, `/ping`, `/setup/status`, `/api/v1/*`, `/v1/*`, and clean JSON `404` for unknown `/api/v1/*` and `/v1/*` routes (SPA fallback hooked in Task 10).

- [ ] **Step 1: Write failing tests in `app/service/v1_admin_test.go`**

Pin these tests with exact assertions:
- `TestAdminPlatformGuardRejectsDisabledPlatforms`: admin `POST /api/v1/admin/groups` with `platform="anthropic"` and `POST /api/v1/admin/accounts` with `platform="gemini"` both return `400` mentioning reserved/not enabled; `platform="chatgpt"` succeeds (`200`).
- `TestAdminGroupProxyAccountFullLifecycle`: creates proxy via `POST /api/v1/admin/proxies/batch` -> creates 2 ChatGPT groups -> creates ChatGPT account bound to both `group_ids` + `proxy_id` -> verifies `GET /api/v1/admin/proxies/:id/accounts` lists the account -> verifies `GET /api/v1/admin/accounts` redacts `access_token` -> tests `clear-error`, `clear-rate-limit`, `schedulable` toggle -> binds API key to group 2 -> asserts `DELETE /api/v1/admin/groups/:id` returns `409` -> deletes key -> asserts group delete succeeds (`200`).
- `TestAdminUsersSubscriptionsRedeemSettingsAndAudits`: creates user, adjusts balance, assigns subscription + extends + revokes, generates 3 redeem codes + exports/lists, updates system settings (`registration_enabled=true`, `site_name="MyGateway"`) -> verifies `GET /api/v1/settings/public` reflects updates -> verifies `GET /api/v1/admin/audit-logs` recorded write operations.
- `TestUnknownAPIAndV1RoutesReturnJSON404`: `GET /api/v1/does-not-exist` and `POST /v1/does-not-exist` return HTTP `404` with `application/json` content-type (not HTML).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./app/service ./app/router -run 'TestAdmin|TestUnknownAPI' -v`
Expected: FAIL

- [ ] **Step 3: Implement `v1_admin_resources.go`, `v1_admin_ops.go`, update `ops.go` and `router.go`, delete legacy `management.go` & `management_billing.go`**

- Ensure `POST /api/v1/admin/accounts/:id/test` runs `chatgpt_backend.ProbeAccount` through the account's bound proxy (or global proxy) and updates `status`/`error_message` accordingly.
- Ensure `AdminAudit` logs all successful admin mutating requests (`POST`/`PUT`/`DELETE`).

- [ ] **Step 4: Run full Go test suite**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 5: Commit Task 8**

```bash
git add app/service app/router
git commit -m "feat(admin): implement full sub2api-aligned /api/v1/admin API and router assembly"
```

---

### Task 9: Vue 3 + Tailwind `sub2api`-Aligned Frontend Foundation, Auth & User Portal

**Files:**
- Delete: `web/admin/` (old draft React app)
- Create: `web/frontend/package.json`, `vite.config.ts`, `tsconfig.json`, `tailwind.config.js`, `postcss.config.js`, `index.html`, `public/logo.svg`
- Create: `web/frontend/src/style.css`, `src/main.ts`, `src/App.vue`
- Create: `web/frontend/src/types/api.ts`
- Create: `web/frontend/src/api/http.ts`, `src/api/auth.ts`, `src/api/user.ts`, `src/api/admin.ts`
- Create: `web/frontend/src/stores/auth.ts`, `src/stores/app.ts`, `src/stores/toast.ts`
- Create: `web/frontend/src/router/index.ts`
- Create: `web/frontend/src/components/icons/Icon.vue`
- Create: `web/frontend/src/components/layout/AuthLayout.vue`, `AppLayout.vue`, `AppSidebar.vue`, `AppHeader.vue`, `TablePageLayout.vue`
- Create: `web/frontend/src/components/common/BaseModal.vue`, `StatusBadge.vue`, `ConfirmDialog.vue`, `ToastContainer.vue`, `Pagination.vue`
- Create: `web/frontend/src/views/auth/LoginView.vue`, `RegisterView.vue`, `ForgotPasswordView.vue`, `ResetPasswordView.vue`
- Create: `web/frontend/src/views/user/DashboardView.vue`, `KeysView.vue`, `UsageView.vue`, `SubscriptionsView.vue`, `RedeemView.vue`, `ProfileView.vue`

**Interfaces:**
- Consumes: Task 7-8 `/api/v1/*` HTTP contract (`{code, message, data}`, `{items, total, page, page_size, pages}`)
- Produces:
  - Complete Vue 3 + TypeScript + Tailwind SPA foundation with exact `sub2api` visual tokens (`primary: #14b8a6/#0d9488`, `dark: #020617..#1e293b`, `card-glass`, gradient buttons, collapsible dual-section `AppSidebar`, `AuthLayout` mesh orbs + 64px grid)
  - Working Auth flows (`/login` email+password ONLY, `/register` dynamic public-settings form, `/forgot-password`, `/reset-password`) and User Portal (`/dashboard`, `/keys`, `/usage`, `/subscriptions`, `/redeem`, `/profile`)
  - Placeholder lazy routes for `/admin/*` filled in Task 10

- [ ] **Step 1: Scaffold `web/frontend` and install dependencies (removing old `web/admin`)**

- Remove `web/admin/`.
- Configure `vite.config.ts` to output production build to `../../app/webui/dist` with `emptyOutDir: true` and dev proxy forwarding `/api`, `/v1`, `/health`, `/setup` to `http://127.0.0.1:3040`.
- Copy `sub2api`'s exact Tailwind color/shadow/gradient/animation config into `tailwind.config.js` and component classes (`.btn`, `.btn-primary`, `.btn-secondary`, `.btn-danger`, `.input`, `.card`, `.card-glass`, `.sidebar*`) into `src/style.css`.
- Run: `cd web/frontend && npm install`

- [ ] **Step 2: Implement API client (`src/api/*`), Pinia stores (`src/stores/*`), and `sub2api` layout + common UI kit**

- `src/api/http.ts`: attaches `Authorization: Bearer <access_token>`, unwraps `code === 0 ? data : throw Error(message)`, automatically calls `/api/v1/auth/refresh` once on `401` with single-flight promise deduplication, and redirects to `/login` if refresh fails.
- `AppSidebar.vue`: collapsible (`w-64` / `w-[72px]`), mobile drawer, dark/light theme toggle persisted to `localStorage`, admin section above Personal ("我的账户") section for admins, user-only menu for standard users.

- [ ] **Step 3: Implement Auth views & User Portal views + Router guards (`src/router/index.ts`)**

- `LoginView.vue`: strictly Email + Password form (zero API Key login UI), optional Turnstile widget, conditional links to `/forgot-password` and `/register` driven by `appStore.publicSettings`.
- `RegisterView.vue`: dynamically renders Email Verify Code input + 60s countdown button, Invitation Code input with debounced live validation, Promo Code input with live bonus badge, and closed-registration notice card when `registration_enabled === false`.
- `DashboardView.vue`: KPI stat cards + `vue-chartjs` 7-day line chart + model breakdown.
- `KeysView.vue`: full CRUD modal (group dropdown from `/api/v1/groups/available`, custom key, quota USD/tokens, expiry days, IP whitelist/blacklist, 5h/1d/7d limits), copy button, and collapsible quick-start snippet showing `/v1/responses` and `/v1/chat/completions`.

- [ ] **Step 4: Type-check and verify Vite build**

Run: `cd web/frontend && npm run typecheck && npm run build`
Expected: PASS with zero TypeScript or Vite errors

- [ ] **Step 5: Commit Task 9**

```bash
git add web/frontend
git commit -m "feat(frontend): scaffold Vue 3 + Tailwind sub2api-aligned UI, auth flows, and user portal"
```

---

### Task 10: Admin Portal Views, Go Embedded `app/webui`, Dockerfile & End-to-End Verification

**Files:**
- Create: `web/frontend/src/views/admin/DashboardView.vue`
- Create: `web/frontend/src/views/admin/UsersView.vue`
- Create: `web/frontend/src/views/admin/GroupsView.vue`
- Create: `web/frontend/src/views/admin/AccountsView.vue`
- Create: `web/frontend/src/views/admin/ProxiesView.vue`
- Create: `web/frontend/src/views/admin/ApiKeysView.vue`
- Create: `web/frontend/src/views/admin/SubscriptionsView.vue`
- Create: `web/frontend/src/views/admin/RedeemView.vue`
- Create: `web/frontend/src/views/admin/UsageView.vue`
- Create: `web/frontend/src/views/admin/OpsView.vue`
- Create: `web/frontend/src/views/admin/SettingsView.vue`
- Create: `app/webui/webui.go`
- Delete: `app/adminui/`
- Modify: `app/router/router.go` (wire `webui.RegisterSPA(engine)`)
- Modify: `Dockerfile` (multi-stage Node frontend build -> Go build -> Alpine)
- Test: `app/webui/webui_test.go`

**Interfaces:**
- Consumes: Task 8 `/api/v1/admin/*`, Task 9 `web/frontend` layout/components/stores
- Produces:
  - Complete Admin Portal views matching `sub2api`
  - `webui.RegisterSPA(engine *gin.Engine)`: serves embedded `dist/` static assets with immutable cache headers for hashed `/assets/*`, serves `index.html` with `no-cache` for `/` and client-side History routes, rejects path traversal (`404`), and keeps JSON `404` for `/api/v1/*` and `/v1/*`

- [ ] **Step 1: Implement all 11 Admin Portal views in `web/frontend/src/views/admin/` and wire them in `src/router/index.ts`**

Ensure every spec requirement is exposed in the UI:
- `GroupsView.vue`: platform selector displays `chatgpt` selectable and `openai` / `anthropic` / `gemini` visibly disabled ("预留扩展口子 / 即将支持"); supports `rate_multiplier`, `is_exclusive`, `subscription_type`, daily/weekly/monthly limits, `model_allowlist`, `rpm_limit`, `sort_order`.
- `AccountsView.vue`: multi-group checkbox/pill selector (`group_ids`), proxy binding dropdown (`proxy_id`), ChatGPT OAuth credentials inputs (redacted on view, optional blank on edit), `priority`, `concurrency`, `schedulable` toggle, row actions (`测试`, `刷新 Token`, `清错误`, `清限流`, `编辑`, `删除`), plus batch delete/update.
- `ProxiesView.vue`: structured create/edit form (`protocol`, `host`, `port`, `username`, `password`, `name`, `status`), batch URL import textarea modal, test button showing latency + exit IP/country, bound accounts viewer modal, batch delete.
- `UsersView.vue`: create/edit modal (email, username, password, role, status, concurrency, `allowed_groups` multi-select, notes), adjust balance modal, user API keys & usage drawer, batch disable.
- `SettingsView.vue`: tabbed panel for 基本设置, 注册与安全 (registration/email-verify/invitation/promo/password-reset/email-suffix/Turnstile), 默认配额与单价 (default balance/concurrency, input/output/image USD prices), 邮件 SMTP (+ 发送测试邮件按钮), 平台扩展状态 (read-only platform registry cards).
- `RedeemView.vue`: tabs for 兑换码 (batch generate `balance`/`subscription`/`concurrency`/`invitation`, copy/export CSV, expire/delete) and 优惠码 (CRUD).
- `OpsView.vue`: tabs for 渠道监控 (CRUD + manual check), 内容审核 (request-side rules CRUD), 审计日志 (paginated audit table).

- [ ] **Step 2: Build Vue 3 production bundle into `app/webui/dist` and implement `app/webui/webui.go` + `webui_test.go`**

Pin `app/webui/webui_test.go` assertions:
- `GET /` and `GET /admin/accounts` and `GET /register` return `200` with `text/html` containing `<div id="app">`.
- `GET /api/v1/nonexistent` and `POST /v1/nonexistent` return `404` with `application/json`.
- `GET /assets/../../etc/passwd` returns `404`.
- Update `app/router/router.go` to mount `webui.RegisterSPA(engine)` and delete `app/adminui/`.
- Update `Dockerfile` to add a `node:24-alpine` stage building `web/frontend` into `app/webui/dist` before the Go builder stage.

- [ ] **Step 3: Run full build & automated test suite**

Run:
```bash
cd web/frontend && npm run typecheck && npm run build && cd ../.. && go vet ./... && go test ./... && go build -o /tmp/chat2api-verify ./cmd
```
Expected: All frontend checks, `go vet`, `go test ./...`, and Go binary build PASS with zero errors.

- [ ] **Step 4: Run live smoke verification against the built binary**

Start `/tmp/chat2api-verify` with a temporary `CHAT2API_DATA_PATH` and `CHAT2API_ADMIN_PASSWORD` on a free port, verify via `curl`:
1. `GET /health` -> `200 {"status":"ok"}`
2. `GET /` & `GET /register` -> `200 text/html`
3. `GET /api/v1/settings/public` -> `200`, `registration_enabled: false`
4. `POST /api/v1/auth/login` with admin email+password -> returns JWT `access_token` + `refresh_token`
5. `PUT /api/v1/admin/settings` enabling registration -> `POST /api/v1/auth/register` creates user -> `POST /api/v1/keys` creates `sk-...` key -> `GET /api/v1/auth/me` with `sk-...` returns `401`
6. Admin creates proxy + ChatGPT group + ChatGPT account bound to proxy -> `GET /api/v1/admin/proxies/:id/accounts` returns the bound account -> `POST /api/v1/admin/groups` with `platform="claude"` returns `400`
7. Stop test process and clean temp files (`/tmp/chat2api-verify` and temp DB).

- [ ] **Step 5: Commit Task 10**

```bash
git add web/frontend app/webui app/router/router.go Dockerfile
git commit -m "feat(webui): complete sub2api-aligned admin views, embedded SPA, and multi-stage Dockerfile"
```
