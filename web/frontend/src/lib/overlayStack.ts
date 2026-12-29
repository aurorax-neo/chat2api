export type OverlayKind = 'modal' | 'command' | 'menu'

interface OverlayEntry {
  id: symbol
  kind: OverlayKind
}

const stack: OverlayEntry[] = []

function syncBodyScrollLock(): void {
  if (typeof document === 'undefined' || !document.body) return
  const shouldLock = stack.some((entry) => entry.kind === 'modal' || entry.kind === 'command')
  document.body.style.overflow = shouldLock ? 'hidden' : ''
}

export function pushOverlay(id: symbol, kind: OverlayKind): void {
  const existingIdx = stack.findIndex((entry) => entry.id === id)
  if (existingIdx !== -1) {
    stack.splice(existingIdx, 1)
  }
  stack.push({ id, kind })
  syncBodyScrollLock()
}

export function popOverlay(id: symbol): void {
  const idx = stack.findIndex((entry) => entry.id === id)
  if (idx !== -1) {
    stack.splice(idx, 1)
  }
  syncBodyScrollLock()
}

export function isTopOverlay(id: symbol): boolean {
  return stack.length > 0 && stack[stack.length - 1].id === id
}

export function hasBlockingOverlay(): boolean {
  return stack.some((entry) => entry.kind === 'modal')
}

export function hasAnyOverlay(): boolean {
  return stack.length > 0
}
