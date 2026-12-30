import test from 'node:test'
import assert from 'node:assert/strict'

test('resolveStoredTheme migrates legacy theme key and falls back safely', async () => {
  const { resolveStoredTheme, COLOR_THEMES } = await import('../src/lib/themeCatalog.ts')

  assert.equal(COLOR_THEMES.length, 8)
  assert.deepEqual(
    COLOR_THEMES.map((t) => t.id),
    ['studio', 'github', 'vercel', 'apple', 'notion', 'stripe', 'chatgpt', 'tokyo-night'],
  )

  assert.deepEqual(resolveStoredTheme(null, null, 'dark'), { mode: 'dark', color: 'studio' })
  assert.deepEqual(resolveStoredTheme(null, null, 'light'), { mode: 'light', color: 'studio' })
  assert.deepEqual(resolveStoredTheme('invalid', 'deleted-theme', null), { mode: 'system', color: 'studio' })
  assert.deepEqual(resolveStoredTheme('dark', 'stripe', 'light'), { mode: 'dark', color: 'stripe' })
  assert.deepEqual(resolveStoredTheme('system', 'tokyo-night', 'dark'), { mode: 'system', color: 'tokyo-night' })
})

test('overlayStack tracks top overlay and blocking modals across nested layers', async () => {
  const { pushOverlay, popOverlay, isTopOverlay, hasBlockingOverlay } = await import('../src/lib/overlayStack.ts')

  assert.equal(hasBlockingOverlay(), false)

  const modalA = Symbol('modalA')
  const menuB = Symbol('menuB')
  const cmdC = Symbol('cmdC')

  pushOverlay(modalA, 'modal')
  assert.equal(isTopOverlay(modalA), true)
  assert.equal(hasBlockingOverlay(), true)

  pushOverlay(menuB, 'menu')
  assert.equal(isTopOverlay(menuB), true)
  assert.equal(isTopOverlay(modalA), false)
  assert.equal(hasBlockingOverlay(), true)

  popOverlay(menuB)
  assert.equal(isTopOverlay(modalA), true)
  assert.equal(hasBlockingOverlay(), true)

  popOverlay(modalA)
  assert.equal(hasBlockingOverlay(), false)

  pushOverlay(cmdC, 'command')
  assert.equal(isTopOverlay(cmdC), true)
  assert.equal(hasBlockingOverlay(), false)
  popOverlay(cmdC)
})

test('formatters lock Asia/Shanghai timezone consistently', async () => {
  const { formatDateTime, formatHourLabel, formatClockTime } = await import('../src/utils/format.ts')

  // 2024-01-01T00:00:00Z === 2024-01-01 08:00:00 Asia/Shanghai
  const unixSec = 1704067200
  assert.equal(formatDateTime(unixSec), '2024/01/01 08:00')
  assert.equal(formatHourLabel(unixSec), '08:00')
  assert.equal(formatClockTime(unixSec), '08:00:00')
})

test('http 401 refresh preserves tokens on transient 5xx/429 and handles null 200 payload', async () => {
  const storage = new Map()
  globalThis.localStorage = {
    getItem: (k) => (storage.has(k) ? storage.get(k) : null),
    setItem: (k, v) => storage.set(k, String(v)),
    removeItem: (k) => storage.delete(k),
  }
  globalThis.window = {
    location: { pathname: '/admin/dashboard', search: '', href: '/admin/dashboard' },
  }

  const { http, setTokens, getAccessToken, getRefreshToken } = await import('../src/api/http.ts')

  // 1. Transient 502 on /api/v1/auth/refresh MUST NOT wipe stored refresh token
  setTokens('expired-at', 'valid-rt')
  globalThis.fetch = async (url) => {
    if (String(url).includes('/api/v1/auth/refresh')) {
      return new Response('Bad Gateway', { status: 502 })
    }
    return new Response(JSON.stringify({ code: 401, message: 'expired' }), { status: 401 })
  }
  await assert.rejects(() => http.get('/api/v1/admin/settings'))
  assert.equal(getRefreshToken(), 'valid-rt', 'transient 502 during refresh wiped valid refresh token!')
  assert.equal(getAccessToken(), 'expired-at', 'transient 502 during refresh wiped access token!')

  // 2. Explicit 401 on /api/v1/auth/refresh MUST clear tokens
  globalThis.fetch = async (url) => {
    if (String(url).includes('/api/v1/auth/refresh')) {
      return new Response(JSON.stringify({ code: 401, message: 'revoked' }), { status: 401 })
    }
    return new Response(JSON.stringify({ code: 401, message: 'expired' }), { status: 401 })
  }
  await assert.rejects(() => http.get('/api/v1/admin/settings'))
  assert.equal(getRefreshToken(), '', '401 on refresh must clear refresh token')

  // 3. Literal JSON null on 200 OK must not throw TypeError reading payload.data
  globalThis.fetch = async () => new Response('null', { status: 200 })
  const nullRes = await http.get('/api/v1/null-endpoint', undefined, true)
  assert.equal(nullRes, undefined)
})

test('resolveGatewayV1Base normalizes root and /v1 URLs without double /v1/v1', async () => {
  const { resolveGatewayV1Base } = await import('../src/utils/format.ts')

  assert.equal(resolveGatewayV1Base('https://api.example.com', 'http://localhost:8080'), 'https://api.example.com/v1')
  assert.equal(resolveGatewayV1Base('https://api.example.com/', 'http://localhost:8080'), 'https://api.example.com/v1')
  assert.equal(resolveGatewayV1Base('https://api.example.com/v1', 'http://localhost:8080'), 'https://api.example.com/v1')
  assert.equal(resolveGatewayV1Base('https://api.example.com/v1/', 'http://localhost:8080'), 'https://api.example.com/v1')
  assert.equal(resolveGatewayV1Base('', 'http://localhost:8080'), 'http://localhost:8080/v1')
})
