import type { ApiEnvelope, AuthTokenResponse } from '@/types/api'

const ACCESS_TOKEN_KEY = 'chat2api_access_token'
const REFRESH_TOKEN_KEY = 'chat2api_refresh_token'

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

let refreshPromise: Promise<string | null> | null = null

async function refreshAccessToken(): Promise<string | null> {
  if (refreshPromise) return refreshPromise
  const rt = getRefreshToken()
  if (!rt) return null

  refreshPromise = (async () => {
    try {
      const resp = await fetch('/api/v1/auth/refresh', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ refresh_token: rt }),
      })
      if (!resp.ok) {
        clearTokens()
        return null
      }
      const json = (await resp.json()) as ApiEnvelope<AuthTokenResponse>
      if (json.code !== 0 || !json.data?.access_token) {
        clearTokens()
        return null
      }
      setTokens(json.data.access_token, json.data.refresh_token)
      return json.data.access_token
    } catch {
      clearTokens()
      return null
    } finally {
      refreshPromise = null
    }
  })()

  return refreshPromise
}

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'DELETE'
  body?: unknown
  params?: Record<string, string | number | boolean | undefined | null>
  skipAuth?: boolean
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
  if (!opts.skipAuth) {
    const token = getAccessToken()
    if (token) {
      headers['Authorization'] = `Bearer ${token}`
    }
  }

  const resp = await fetch(url, {
    method: opts.method || 'GET',
    headers,
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
  })

  if (resp.status === 401 && !opts.skipAuth && !opts._retried) {
    const nextToken = await refreshAccessToken()
    if (nextToken) {
      return request<T>(path, { ...opts, _retried: true })
    }
    clearTokens()
    if (window.location.pathname !== '/login' && window.location.pathname !== '/register') {
      window.location.href = '/login'
    }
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

  return payload.data
}

export const http = {
  get: <T>(path: string, params?: RequestOptions['params'], skipAuth = false) =>
    request<T>(path, { method: 'GET', params, skipAuth }),
  post: <T>(path: string, body?: unknown, skipAuth = false) =>
    request<T>(path, { method: 'POST', body, skipAuth }),
  put: <T>(path: string, body?: unknown) => request<T>(path, { method: 'PUT', body }),
  delete: <T>(path: string, body?: unknown) => request<T>(path, { method: 'DELETE', body }),
}
