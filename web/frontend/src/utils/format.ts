export function formatUSD(val?: number | null, digits = 4): string {
  const n = Number(val || 0)
  if (!Number.isFinite(n)) return '$0.00'
  if (n === 0) return '$0.00'
  if (Math.abs(n) >= 1) return `$${n.toFixed(2)}`
  return `$${n.toFixed(digits)}`
}

export function formatTokens(val?: number | null): string {
  const n = Number(val || 0)
  if (!Number.isFinite(n)) return '0'
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`
  return n.toLocaleString()
}

export function formatDateTime(input?: string | number | null): string {
  if (!input) return '—'
  const d = typeof input === 'number' ? new Date(input > 1e12 ? input : input * 1000) : new Date(input)
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 1980) return '—'
  return d.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

export function formatRelativeTime(input?: string | number | null): string {
  if (!input) return '从未'
  const d = typeof input === 'number' ? new Date(input > 1e12 ? input : input * 1000) : new Date(input)
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 1980) return '从未'
  const diff = Math.floor((Date.now() - d.getTime()) / 1000)
  if (diff < 60) return '刚刚'
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`
  return `${Math.floor(diff / 86400)} 天前`
}

export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
      return true
    }
    const ta = document.createElement('textarea')
    ta.value = text
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    document.execCommand('copy')
    document.body.removeChild(ta)
    return true
  } catch {
    return false
  }
}

export function maskSecret(val?: string | null): string {
  if (!val) return ''
  if (val.length <= 12) return `${val.slice(0, 4)}****`
  return `${val.slice(0, 8)}...${val.slice(-4)}`
}
