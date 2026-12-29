import { http } from './http'
import type { AuthTokenResponse, PublicSettings, User } from '@/types/api'

export const authApi = {
  getPublicSettings: () => http.get<PublicSettings>('/api/v1/settings/public', undefined, true),

  login: (payload: { email: string; password: string; turnstile_token?: string }) =>
    http.post<AuthTokenResponse>('/api/v1/auth/login', payload, true),

  register: (payload: {
    email: string
    username?: string
    password: string
    verify_code?: string
    invitation_code?: string
    promo_code?: string
    turnstile_token?: string
  }) => http.post<AuthTokenResponse>('/api/v1/auth/register', payload, true),

  refresh: (refresh_token: string) =>
    http.post<AuthTokenResponse>('/api/v1/auth/refresh', { refresh_token }, true),

  logout: (refresh_token: string) =>
    http.post<{ ok: boolean }>('/api/v1/auth/logout', { refresh_token }, true),

  me: () => http.get<User>('/api/v1/auth/me'),

  sendVerifyCode: (payload: { email: string; purpose?: 'register' | 'reset_password'; turnstile_token?: string }) =>
    http.post<{ message: string; countdown: number }>('/api/v1/auth/send-verify-code', payload, true),

  validatePromoCode: (code: string) =>
    http.post<{ valid: boolean; code: string; bonus_amount: number }>(
      '/api/v1/auth/validate-promo-code',
      { code },
      true,
    ),

  validateInvitationCode: (code: string) =>
    http.post<{ valid: boolean; code: string }>('/api/v1/auth/validate-invitation-code', { code }, true),

  forgotPassword: (payload: { email: string; turnstile_token?: string }) =>
    http.post<{ message: string }>('/api/v1/auth/forgot-password', payload, true),

  resetPassword: (payload: {
    email: string
    verify_code: string
    new_password: string
    turnstile_token?: string
  }) => http.post<{ message: string }>('/api/v1/auth/reset-password', payload, true),
}
