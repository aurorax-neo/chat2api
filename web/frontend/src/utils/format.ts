const SHANGHAI_TZ = 'Asia/Shanghai'

function toDate(input?: string | number | null): Date | null {
  if (!input) return null
  const d = typeof input === 'number' ? new Date(input > 1e12 ? input : input * 1000) : new Date(input)
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 1980) return null
  return d
}

export function formatUSD(val?: number | null, digits = 4): string {
  const n = Number(val || 0)
  if (!Number.isFinite(n) || n === 0) return '$0.00'
  if (Math.abs(n) >= 1) return `$${n.toFixed(2)}`
  return `$${n.toFixed(digits)}`
}

export function formatTokens(val?: number | null): string {
  const n = Number(val || 0)
  if (!Number.isFinite(n)) return '0'
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`
  return n.toLocaleString('en-US')
}

export function formatDateTime(input?: string | number | null): string {
  const d = toDate(input)
  if (!d) return '—'
  return d.toLocaleString('zh-CN', {
    timeZone: SHANGHAI_TZ,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

export function formatClockTime(input?: string | number | null): string {
  const d = toDate(input)
  if (!d) return '—'
  return d.toLocaleTimeString('zh-CN', {
    timeZone: SHANGHAI_TZ,
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  })
}

export function formatHourLabel(input?: string | number | null): string {
  const d = toDate(input)
  if (!d) return '—'
  return d.toLocaleTimeString('zh-CN', {
    timeZone: SHANGHAI_TZ,
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

export function formatRelativeTime(input?: string | number | null): string {
  const d = toDate(input)
  if (!d) return '从未'
  const diff = Math.floor((Date.now() - d.getTime()) / 1000)
  if (diff < 60) return '刚刚'
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`
  return `${Math.floor(diff / 86400)} 天前`
}

export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // Fallback below handles non-HTTPS LAN origins & active modal focus traps.
  }
  try {
    if (typeof document === 'undefined') return false
    const ta = document.createElement('textarea')
    ta.value = text
    ta.setAttribute('readonly', '')
    ta.style.position = 'fixed'
    ta.style.top = '-9999px'
    ta.style.left = '-9999px'
    ta.style.opacity = '0'
    const activeDialog = document.querySelector('[role="dialog"]')
    const mountTarget = activeDialog instanceof HTMLElement ? activeDialog : document.body
    mountTarget.appendChild(ta)
    ta.focus({ preventScroll: true })
    ta.select()
    const ok = document.execCommand('copy')
    mountTarget.removeChild(ta)
    return ok
  } catch {
    return false
  }
}

export function maskSecret(val?: string | null): string {
  if (!val) return ''
  if (val.length <= 12) return `${val.slice(0, 4)}****`
  return `${val.slice(0, 8)}...${val.slice(-4)}`
}

export function toFiniteNumber(val: unknown, fallback = 0): number {
  if (val === '' || val === null || val === undefined) return fallback
  const n = Number(val)
  return Number.isFinite(n) ? n : fallback
}

export function resolveGatewayV1Base(configured?: string | null, originFallback?: string): string {
  const raw = (configured || '').trim()
  const base = (raw || originFallback || (typeof window !== 'undefined' ? window.location.origin : '')).replace(/\/+$/, '')
  if (!base) return '/v1'
  return base.endsWith('/v1') ? base : `${base}/v1`
}

export function safeExternalHttpUrl(raw?: string | null): string {
  const s = (raw || '').trim()
  if (!s) return ''
  try {
    const parsed = new URL(s)
    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
      return parsed.toString()
    }
  } catch {
    // reject non-URL or dangerous schemes
  }
  return ''
}

export function safeImageOrRelativeUrl(raw?: string | null, fallback = '/logo.svg'): string {
  const s = (raw || '').trim()
  if (!s) return fallback
  if (s.startsWith('/') && !s.startsWith('//')) return s
  return safeExternalHttpUrl(s) || fallback
}
