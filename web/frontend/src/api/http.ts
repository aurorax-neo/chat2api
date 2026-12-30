import type { ApiEnvelope, AuthTokenResponse } from '@/types/api'

const ACCESS_TOKEN_KEY = 'chat2api_access_token'
const REFRESH_TOKEN_KEY = 'chat2api_refresh_token'
const REFRESH_LOCK_NAME = 'chat2api_auth_refresh'
const PUBLIC_AUTH_PATHS = new Set(['/login', '/register', '/forgot-password', '/reset-password'])

export function getAccessToken(): string {
  return localStorage.getItem(ACCESS_TOKEN_KEY) || ''
}

export function getRefreshToken(): string {
  return localStorage.getItem(REFRESH_TOKEN_KEY) || ''
}

export function setTokens(accessToken: string, refreshToken: string): void {
  localStorage.setItem(ACCESS_TOKEN_KEY, accessToken)
  if (refreshToken) {
    localStorage.setItem(REFRESH_TOKEN_KEY, refreshToken)
  }
}

export function clearTokens(): void {
  localStorage.removeItem(ACCESS_TOKEN_KEY)
  localStorage.removeItem(REFRESH_TOKEN_KEY)
}

export class ApiError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

type RefreshResult =
  | { kind: 'ok'; token: string }
  | { kind: 'rejected' }
  | { kind: 'network_error' }

let refreshPromise: Promise<RefreshResult> | null = null

async function runLockedRefresh<R>(fn: () => Promise<R>): Promise<R> {
  if (typeof navigator !== 'undefined' && navigator.locks?.request) {
    return navigator.locks.request(REFRESH_LOCK_NAME, fn)
  }
  return fn()
}

async function refreshAccessToken(staleToken: string): Promise<RefreshResult> {
  if (refreshPromise) return refreshPromise

  refreshPromise = runLockedRefresh<RefreshResult>(async () => {
    // Another browser tab may have already rotated the token while we waited for the lock.
    const latestAccess = getAccessToken()
    if (latestAccess && latestAccess !== staleToken) {
      return { kind: 'ok', token: latestAccess }
    }
    const rt = getRefreshToken()
    if (!rt) {
      return { kind: 'rejected' }
    }
    try {
      const resp = await fetch('/api/v1/auth/refresh', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ refresh_token: rt }),
      })
      if (!resp.ok) {
        if (resp.status === 400 || resp.status === 401 || resp.status === 403) {
          clearTokens()
          return { kind: 'rejected' }
        }
        return { kind: 'network_error' }
      }
      const json = (await resp.json()) as ApiEnvelope<AuthTokenResponse>
      if (json.code !== 0 || !json.data?.access_token) {
        clearTokens()
        return { kind: 'rejected' }
      }
      setTokens(json.data.access_token, json.data.refresh_token)
      return { kind: 'ok', token: json.data.access_token }
    } catch {
      return { kind: 'network_error' }
    }
  }).finally(() => {
    refreshPromise = null
  })

  return refreshPromise
}

function redirectToLoginIfNeeded(): void {
  const path = window.location.pathname
  if (PUBLIC_AUTH_PATHS.has(path)) return
  const target = `${path}${window.location.search}`
  window.location.href = target && target !== '/' ? `/login?redirect=${encodeURIComponent(target)}` : '/login'
}

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'DELETE'
  body?: unknown
  params?: Record<string, string | number | boolean | undefined | null>
  skipAuth?: boolean
  signal?: AbortSignal
  _retried?: boolean
}

function buildURL(path: string, params?: RequestOptions['params']): string {
  if (!params) return path
  const search = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') {
      search.set(k, String(v))
    }
  }
  const qs = search.toString()
  return qs ? `${path}?${qs}` : path
}

export async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const url = buildURL(path, opts.params)
  const headers: Record<string, string> = {
    Accept: 'application/json',
  }
  if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json'
  }
  let usedToken = ''
  if (!opts.skipAuth) {
    usedToken = getAccessToken()
    if (usedToken) {
      headers['Authorization'] = `Bearer ${usedToken}`
    }
  }

  const resp = await fetch(url, {
    method: opts.method || 'GET',
    headers,
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
    signal: opts.signal,
  })

  if (resp.status === 401 && !opts.skipAuth && !opts._retried) {
    const current = getAccessToken()
    if (current && current !== usedToken) {
      return request<T>(path, { ...opts, _retried: true })
    }
    const res = await refreshAccessToken(usedToken)
    if (res.kind === 'ok') {
      return request<T>(path, { ...opts, _retried: true })
    }
    if (res.kind === 'network_error') {
      throw new ApiError('网络连接异常，请稍后重试', 0)
    }
    clearTokens()
    redirectToLoginIfNeeded()
    throw new ApiError('登录状态已过期，请重新登录', 401)
  }

  let payload: ApiEnvelope<T> | null = null
  try {
    payload = (await resp.json()) as ApiEnvelope<T>
  } catch {
    if (!resp.ok) {
      throw new ApiError(`请求失败 (${resp.status})`, resp.status)
    }
    return undefined as T
  }

  if (!resp.ok || (payload && payload.code !== 0)) {
    throw new ApiError(payload?.message || `请求失败 (${resp.status})`, resp.status)
  }

  return payload?.data as T
}

export async function fetchTextWithAuth(
  path: string,
  params?: RequestOptions['params'],
  retried = false,
): Promise<string> {
  const url = buildURL(path, params)
  const usedToken = getAccessToken()
  const headers: Record<string, string> = {}
  if (usedToken) {
    headers['Authorization'] = `Bearer ${usedToken}`
  }
  const resp = await fetch(url, { method: 'GET', headers })
  if (resp.status === 401 && !retried) {
    const current = getAccessToken()
    if (current && current !== usedToken) {
      return fetchTextWithAuth(path, params, true)
    }
    const res = await refreshAccessToken(usedToken)
    if (res.kind === 'ok') {
      return fetchTextWithAuth(path, params, true)
    }
    if (res.kind === 'network_error') {
      throw new ApiError('网络连接异常，请稍后重试', 0)
    }
    clearTokens()
    redirectToLoginIfNeeded()
    throw new ApiError('登录状态已过期，请重新登录', 401)
  }
  if (!resp.ok) {
    throw new ApiError(`导出失败 (${resp.status})`, resp.status)
  }
  return resp.text()
}

export async function uploadFormData<T>(
  path: string,
  formData: FormData,
  retried = false,
): Promise<T> {
  const headers: Record<string, string> = {
    Accept: 'application/json',
  }
  const usedToken = getAccessToken()
  if (usedToken) {
    headers['Authorization'] = `Bearer ${usedToken}`
  }

  const resp = await fetch(path, {
    method: 'POST',
    headers,
    body: formData,
  })

  if (resp.status === 401 && !retried) {
    const current = getAccessToken()
    if (current && current !== usedToken) {
      return uploadFormData<T>(path, formData, true)
    }
    const res = await refreshAccessToken(usedToken)
    if (res.kind === 'ok') {
      return uploadFormData<T>(path, formData, true)
    }
    if (res.kind === 'network_error') {
      throw new ApiError('网络连接异常，请稍后重试', 0)
    }
    clearTokens()
    redirectToLoginIfNeeded()
    throw new ApiError('登录状态已过期，请重新登录', 401)
  }

  let payload: ApiEnvelope<T> | null = null
  try {
    payload = (await resp.json()) as ApiEnvelope<T>
  } catch {
    if (!resp.ok) {
      throw new ApiError(`上传失败 (${resp.status})`, resp.status)
    }
    return undefined as T
  }

  if (!resp.ok || (payload && payload.code !== 0)) {
    throw new ApiError(payload?.message || `上传失败 (${resp.status})`, resp.status)
  }

  return payload?.data as T
}

export const http = {
  get: <T>(path: string, params?: RequestOptions['params'], skipAuth = false, signal?: AbortSignal) =>
    request<T>(path, { method: 'GET', params, skipAuth, signal }),
  post: <T>(path: string, body?: unknown, skipAuth = false, signal?: AbortSignal) =>
    request<T>(path, { method: 'POST', body, skipAuth, signal }),
  put: <T>(path: string, body?: unknown, signal?: AbortSignal) =>
    request<T>(path, { method: 'PUT', body, signal }),
  delete: <T>(path: string, body?: unknown, signal?: AbortSignal) =>
    request<T>(path, { method: 'DELETE', body, signal }),
  upload: <T>(path: string, formData: FormData) => uploadFormData<T>(path, formData),
}
