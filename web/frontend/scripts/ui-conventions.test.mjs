import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'

const ROOT = path.resolve(import.meta.dirname, '..')
const SRC = path.join(ROOT, 'src')

function readSrc(relPath) {
  return fs.readFileSync(path.join(SRC, relPath), 'utf8')
}

function walkFiles(dir, exts) {
  const out = []
  if (!fs.existsSync(dir)) return out
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      out.push(...walkFiles(full, exts))
    } else if (exts.some((ext) => entry.name.endsWith(ext))) {
      out.push(full)
    }
  }
  return out
}

test('BaseModal avoids backdrop-blur and integrates overlayStack + focus trap', () => {
  const content = readSrc('components/common/BaseModal.vue')
  assert.equal(content.includes('backdrop-blur'), false, 'BaseModal must not use backdrop-blur')
  assert.equal(content.includes('overlayStack'), true, 'BaseModal must use shared overlayStack')
  assert.equal(content.includes('Tab'), true, 'BaseModal must implement Tab focus trap')
})

test('UiSelect uses Teleport to body and capture-phase Escape isolation', () => {
  const filePath = path.join(SRC, 'components/ui/UiSelect.vue')
  assert.equal(fs.existsSync(filePath), true, 'UiSelect.vue must exist')
  const content = fs.readFileSync(filePath, 'utf8')
  assert.equal(content.includes('Teleport to="body"'), true, 'UiSelect must portal dropdown to body')
  assert.equal(content.includes('stopImmediatePropagation'), true, 'UiSelect must stopImmediatePropagation on Escape')
  assert.equal(content.includes('overlayStack'), true, 'UiSelect must register in overlayStack')
})

test('Shared UI primitives exist (UiSwitch, SegmentedPillGroup, PageHeader)', () => {
  for (const rel of [
    'components/ui/UiSwitch.vue',
    'components/ui/SegmentedPillGroup.vue',
    'components/ui/PageHeader.vue',
  ]) {
    assert.equal(fs.existsSync(path.join(SRC, rel)), true, `${rel} must exist`)
  }
})

test('style.css defines composite selector for pagination jump input', () => {
  const css = readSrc('style.css')
  assert.equal(
    css.includes('.pagination-bar input.pagination-jump'),
    true,
    'style.css must define .pagination-bar input.pagination-jump to prevent width:100% override',
  )
})

test('Desktop shell removes AppHeader, sets draggable="false" on sidebar links, guards Cmd+K with overlayStack, and registers /theme', () => {
  const layout = readSrc('components/layout/AppLayout.vue')
  assert.equal(layout.includes('AppHeader'), false, 'AppLayout must not render legacy AppHeader')
  assert.equal(
    fs.existsSync(path.join(SRC, 'components/layout/AppHeader.vue')),
    false,
    'Legacy AppHeader.vue should be removed',
  )

  const sidebar = readSrc('components/layout/AppSidebar.vue')
  assert.equal(sidebar.includes('draggable="false"'), true, 'AppSidebar RouterLinks must disable native drag')
  assert.equal(sidebar.includes('ConfirmDialog'), true, 'AppSidebar logout must use ConfirmDialog')

  const cmdPath = path.join(SRC, 'components/layout/CommandPalette.vue')
  assert.equal(fs.existsSync(cmdPath), true, 'CommandPalette.vue must exist')
  const cmd = fs.readFileSync(cmdPath, 'utf8')
  assert.equal(cmd.includes('hasBlockingOverlay'), true, 'CommandPalette must suppress Cmd+K while a blocking modal is open')

  const router = readSrc('router/index.ts')
  assert.equal(router.includes("path: 'theme'"), true, 'router must register /theme route')
  assert.equal(router.includes('afterEach'), true, 'router must sync document.title in afterEach')
})

test('strict: zero native <select>, zero legacy color tokens, zero side drawers across all views & components', () => {
  const files = [
    ...walkFiles(path.join(SRC, 'views'), ['.vue']),
    ...walkFiles(path.join(SRC, 'components'), ['.vue']),
  ]
  assert.ok(files.length >= 25, `expected >= 25 vue files scanned, got ${files.length}`)
  const violations = []
  const legacyRe = /\b(?:dark-(?:950|900|800|700|600|500|400|300|200|100|50)|bg-teal-|(?:bg|text|border)-indigo-|from-primary-500|to-primary-600|text-primary-600|bg-primary-50|border-primary-200)\b/
  for (const file of files) {
    const rel = path.relative(SRC, file)
    const text = fs.readFileSync(file, 'utf8')
    if (/<select[\s>]/i.test(text)) {
      violations.push(`${rel}: contains native <select>`)
    }
    const match = text.match(legacyRe)
    if (match) {
      violations.push(`${rel}: contains legacy color class "${match[0]}"`)
    }
    if (/\b(?:Drawer|SideSheet)\b/.test(text)) {
      violations.push(`${rel}: contains forbidden Drawer/SideSheet`)
    }
  }
  assert.deepEqual(violations, [], `Strict UI convention violations:\n${violations.join('\n')}`)
})

test('final review invariants: UiSelect key propagation, Cmd+K overlay guard, realtime total sync, loader error handling, header control parity', () => {
  const uiSelect = readSrc('components/ui/UiSelect.vue')
  assert.equal(
    uiSelect.includes('e.stopPropagation()'),
    true,
    'UiSelect non-search capture key handler must stopPropagation to prevent double-step / reopen on trigger',
  )

  const cmd = readSrc('components/layout/CommandPalette.vue')
  assert.equal(
    cmd.includes('hasAnyOverlay()'),
    true,
    'CommandPalette must suppress Cmd+K when any overlay (modal or open UiSelect menu) is active',
  )

  const adminDash = readSrc('views/admin/DashboardView.vue')
  assert.equal(
    adminDash.includes('realtime.value?.total_accounts'),
    true,
    'Admin DashboardView must read polled realtime.total_accounts to stay synced with pooled buckets',
  )
  assert.equal(
    adminDash.includes('periodAbort'),
    true,
    'Admin DashboardView loadPeriodData must use an AbortController guard against out-of-order responses',
  )

  const header = readSrc('components/ui/PageHeader.vue')
  assert.equal(
    header.includes('h-9'),
    true,
    'PageHeader refresh button uses h-9',
  )
  const pill = readSrc('components/ui/SegmentedPillGroup.vue')
  assert.equal(
    pill.includes("'header'"),
    true,
    'SegmentedPillGroup must support header size (h-9) to match PageHeader h-9 actions with <=1px delta',
  )

  for (const rel of [
    'views/admin/DashboardView.vue',
    'views/user/DashboardView.vue',
    'views/admin/ApiKeysView.vue',
    'views/admin/SubscriptionsView.vue',
    'views/admin/UsageView.vue',
    'views/user/UsageView.vue',
    'views/user/SubscriptionsView.vue',
    'views/user/RedeemView.vue',
  ]) {
    const content = readSrc(rel)
    assert.equal(content.includes('toast.error('), true, `${rel} must catch and toast API loader errors`)
  }
})

test('round 2 review invariants: UiSwitch semantic thumb, SettingsView secret wipe, AccountsView error status preservation, modal submit form binding', () => {
  const uiSwitch = readSrc('components/ui/UiSwitch.vue')
  assert.equal(uiSwitch.includes('bg-white'), false, 'UiSwitch thumb must not hardcode bg-white (invisible in dark vercel/notion themes)')
  assert.equal(uiSwitch.includes('bg-primary-foreground'), true, 'UiSwitch checked thumb must use bg-primary-foreground')

  const settings = readSrc('views/admin/SettingsView.vue')
  assert.equal(settings.includes("form.smtp_password = ''"), true, 'SettingsView must explicitly clear plaintext smtp_password after load/save')
  assert.equal(settings.includes("form.turnstile_secret_key = ''"), true, 'SettingsView must explicitly clear plaintext turnstile_secret_key after load/save')

  const accounts = readSrc('views/admin/AccountsView.vue')
  assert.equal(
    accounts.includes("a.status === 'error' ? 'active' : a.status"),
    false,
    'AccountsView openEdit must NOT overwrite error status with active',
  )

  for (const rel of [
    'views/admin/AccountsView.vue',
    'views/admin/GroupsView.vue',
    'views/admin/UsersView.vue',
    'views/admin/ProxiesView.vue',
    'views/admin/ApiKeysView.vue',
    'views/admin/SubscriptionsView.vue',
    'views/admin/RedeemView.vue',
    'views/admin/OpsView.vue',
    'views/user/KeysView.vue',
  ]) {
    const content = readSrc(rel)
    assert.equal(/type="submit"\s+form=/.test(content), true, `${rel} modal footer primary button must use type="submit" form="..." to run native form validation`)
  }
})

test('round 2 UX & race invariants: UiSelect Tab/scroll, CommandPalette IME/scroll, route overlay cleanup, preloadError cooldown, status_code zero safety, admin usage user filter & promo pagination', () => {
  const uiSelect = readSrc('components/ui/UiSelect.vue')
  assert.equal(uiSelect.includes("e.key === 'Tab'"), true, 'UiSelect must close floating menu on Tab')
  assert.equal(uiSelect.includes('scrollIntoView'), true, 'UiSelect keyboard nav must scroll active option into view')

  const cmd = readSrc('components/layout/CommandPalette.vue')
  assert.equal(cmd.includes('isComposing'), true, 'CommandPalette must guard Enter during IME composition')
  assert.equal(cmd.includes('scrollIntoView'), true, 'CommandPalette must scroll active item into view')

  const layout = readSrc('components/layout/AppLayout.vue')
  assert.equal(layout.includes('overflow-x-clip'), true, 'AppLayout main must prevent horizontal tooltip overflow')
  assert.equal(layout.includes('route.fullPath'), true, 'AppLayout must close persistent overlays on route change')

  const mainTs = readSrc('main.ts')
  assert.equal(mainTs.includes('sessionStorage'), true, 'main.ts vite:preloadError must throttle reloads via sessionStorage')

  for (const rel of [
    'components/dashboard/RecentRequestsCard.vue',
    'views/admin/UsageView.vue',
    'views/user/UsageView.vue',
  ]) {
    const content = readSrc(rel)
    assert.equal(content.includes('status_code || 200'), false, `${rel} must not coerce status_code 0 to 200`)
  }

  const adminUsage = readSrc('views/admin/UsageView.vue')
  assert.equal(adminUsage.includes('filters.user_id'), true, 'admin/UsageView must provide user_id filtering')

  const adminRedeem = readSrc('views/admin/RedeemView.vue')
  assert.equal(adminRedeem.includes('promoPage'), true, 'admin/RedeemView promo tab must support pagination')
})

test('CPA plugin system UI invariants: /admin/plugins route & nav, PluginsView modals, SettingsView overview link, AccountsView dynamic credential_schema', () => {
  const pluginsViewPath = path.join(SRC, 'views/admin/PluginsView.vue')
  assert.equal(fs.existsSync(pluginsViewPath), true, 'views/admin/PluginsView.vue must exist')
  const pluginsView = fs.readFileSync(pluginsViewPath, 'utf8')
  assert.equal(pluginsView.includes('SegmentedPillGroup'), true, 'PluginsView install modal must use SegmentedPillGroup')
  assert.equal(pluginsView.includes('BaseModal'), true, 'PluginsView must use centered BaseModal')
  assert.equal(/type="submit"\s+form=/.test(pluginsView), true, 'PluginsView modal footer must bind type="submit" form="..."')

  const nav = readSrc('lib/navItems.ts')
  assert.equal(nav.includes("to: '/admin/plugins'"), true, 'navItems.ts must include /admin/plugins entry')

  const router = readSrc('router/index.ts')
  assert.equal(router.includes("path: 'admin/plugins'"), true, 'router/index.ts must register admin/plugins route')

  const settings = readSrc('views/admin/SettingsView.vue')
  assert.equal(settings.includes('/admin/plugins'), true, 'SettingsView platforms tab must link to /admin/plugins')
  assert.equal(settings.includes('已启用平台'), false, 'SettingsView must replace legacy 已启用平台 tab with plugin overview')

  const accounts = readSrc('views/admin/AccountsView.vue')
  assert.equal(accounts.includes('credential_schema'), true, 'AccountsView must render dynamic credential_schema fields for external plugins')
  assert.equal(
    accounts.includes('matched.length > 0 ? matched : allGroups.value'),
    false,
    'AccountsView groupsForSelectedPlatform must NOT fall back to cross-platform allGroups',
  )
  assert.equal(
    pluginsView.includes("p.enabled && p.status === 'active'"),
    true,
    'PluginsView must distinguish enabled flag from active status so errored plugins remain disable-able',
  )
})

test('security audit invariants: PluginsView safeExternalUrl, ResetPasswordView Turnstile, AccountsView platform-filtered import & batch groups', () => {
  const pluginsView = readSrc('views/admin/PluginsView.vue')
  assert.equal(
    pluginsView.includes('safeExternalUrl'),
    true,
    'PluginsView must sanitize store repository/homepage URLs via safeExternalUrl (http/https only)',
  )
  assert.equal(
    pluginsView.includes(':href="item.repository || item.homepage"'),
    false,
    'PluginsView must not bind unsanitized store links directly to :href',
  )

  const resetView = readSrc('views/auth/ResetPasswordView.vue')
  assert.equal(
    resetView.includes('TurnstileWidget'),
    true,
    'ResetPasswordView must render TurnstileWidget when turnstile_enabled is active',
  )
  assert.equal(
    resetView.includes('turnstile_token'),
    true,
    'ResetPasswordView must submit turnstile_token to authApi.resetPassword',
  )

  const accountsView = readSrc('views/admin/AccountsView.vue')
  assert.equal(
    accountsView.includes('chatgptGroups'),
    true,
    'AccountsView import modal must filter groups to ChatGPT platform only',
  )
  assert.equal(
    accountsView.includes('batchSelectableGroups'),
    true,
    'AccountsView batch update modal must filter groups by selected accounts common platform',
  )
})

test('round 3 full-stack audit invariants: btn-sm/xs cascade order, gateway URL normalization, auth init 5xx resilience, loadSeq guards, WCAG contrast & accessibility', () => {
  // H1: .btn-sm and .btn-xs must be declared AFTER .btn-danger-soft in style.css
  const css = readSrc('style.css')
  const dangerSoftIdx = css.indexOf('.btn-danger-soft')
  const btnSmIdx = css.indexOf('.btn-sm')
  const btnXsIdx = css.indexOf('.btn-xs')
  assert.ok(dangerSoftIdx > 0 && btnSmIdx > dangerSoftIdx && btnXsIdx > dangerSoftIdx, '.btn-sm and .btn-xs must be declared after .btn-danger-soft')

  // H2: AppLayout & user/KeysView share resolveGatewayV1Base
  assert.equal(readSrc('components/layout/AppLayout.vue').includes('resolveGatewayV1Base'), true, 'AppLayout must use resolveGatewayV1Base')
  assert.equal(readSrc('views/user/KeysView.vue').includes('resolveGatewayV1Base'), true, 'user/KeysView must use resolveGatewayV1Base')

  // H3: authStore.init() only clears tokens on 401/403 ApiError
  const authTs = readSrc('stores/auth.ts')
  assert.equal(authTs.includes('ApiError'), true, 'authStore.init() must inspect ApiError status before clearing tokens')

  // H4 & C6: AccountsView table uses canRefreshAccount(a); OpsView toggleRule sends full rule fields including is_regex
  const accounts = readSrc('views/admin/AccountsView.vue')
  assert.equal(accounts.includes('v-if="a.has_refresh_token || a.has_session_token"'), false, 'AccountsView table must use canRefreshAccount(a)')
  const ops = readSrc('views/admin/OpsView.vue')
  assert.equal(ops.includes('is_regex: r.is_regex'), true, 'OpsView toggleRule must send is_regex to preserve regex flag')

  // M9: Abort guard in DashboardView + loadSeq across list views
  assert.equal(readSrc('views/admin/DashboardView.vue').includes('if (!signal.aborted) loading.value = false'), true, 'DashboardView loadAll finally must check !signal.aborted')
  for (const rel of [
    'views/admin/AccountsView.vue',
    'views/admin/UsersView.vue',
    'views/admin/GroupsView.vue',
    'views/admin/ProxiesView.vue',
    'views/admin/RedeemView.vue',
    'views/admin/OpsView.vue',
    'views/user/KeysView.vue',
    'views/user/UsageView.vue',
  ]) {
    assert.equal(readSrc(rel).includes('loadSeq'), true, `${rel} must guard async list loads with loadSeq`)
  }

  // M11: TrendChart preserves CSS variable alpha; themes.css Tokyo Night & ChatGPT meet WCAG AA >= 4.5:1
  assert.equal(readSrc('components/common/TrendChart.vue').includes('(a / 255) * alpha'), true, 'TrendChart must multiply CSS color alpha')
  const themesCss = readSrc('styles/themes.css')
  assert.equal(themesCss.includes('#7982a9'), false, 'dark theme-tokyo-night muted-foreground #7982a9 fails WCAG AA contrast')
  assert.equal(themesCss.includes('--color-primary: #10a37f;\n  --color-primary-foreground: #ffffff;'), false, 'light theme-chatgpt #10a37f with white foreground fails WCAG AA contrast')

  // M12 & L6 & L7: UiSelect Tab focus return, CommandPalette Tab trap, admin ApiKeysView edit modal, PluginsView valid py-0.5, password_reset_enabled gate
  assert.equal(readSrc('components/ui/UiSelect.vue').includes('closeDropdown(showSearch.value)'), true, 'UiSelect Tab must restore trigger focus when search input had focus')
  assert.equal(readSrc('components/layout/CommandPalette.vue').includes('keydown.tab.prevent'), true, 'CommandPalette dialog must trap Tab key')
  assert.equal(readSrc('views/admin/ApiKeysView.vue').includes('updateApiKey'), true, 'admin/ApiKeysView must provide edit modal calling adminApi.updateApiKey')
  assert.equal(readSrc('views/admin/PluginsView.vue').includes('py-0.2'), false, 'PluginsView must not use invalid Tailwind class py-0.2')
  assert.equal(readSrc('views/auth/ForgotPasswordView.vue').includes('password_reset_enabled'), true, 'ForgotPasswordView must check password_reset_enabled')
  assert.equal(readSrc('views/auth/ResetPasswordView.vue').includes('password_reset_enabled'), true, 'ResetPasswordView must check password_reset_enabled')
})

test('mobile viewport invariants: PageHeader stacks vertically on narrow screens, toolbars do not squeeze flex-1 siblings, MobileNavBar bottom bar is opaque', () => {
  const pageHeader = readSrc('components/ui/PageHeader.vue')
  assert.equal(pageHeader.includes('flex-col'), true, 'PageHeader must stack title and actions vertically on mobile (<640px)')
  assert.equal(pageHeader.includes('sm:flex-row'), true, 'PageHeader must transition to horizontal row on sm+ viewports')

  for (const rel of ['views/admin/AccountsView.vue', 'views/admin/PluginsView.vue']) {
    const content = readSrc(rel)
    assert.equal(
      content.includes('class="toolbar flex-1"'),
      false,
      `${rel} must not nest unconstrained class="toolbar flex-1" next to sibling controls (causes mobile half-width squeeze)`,
    )
  }

  const mobileNav = readSrc('components/layout/MobileNavBar.vue')
  assert.equal(mobileNav.includes('bg-card/95'), false, 'MobileNavBar bottom bar should use opaque bg-card so cards do not bleed through')
})
