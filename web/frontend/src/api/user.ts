import { http } from './http'
import type {
  APIKey,
  Group,
  ModelStat,
  PageResult,
  RedeemCode,
  Subscription,
  SubscriptionSummaryItem,
  TrendPoint,
  UsageLog,
  User,
  UserDashboardStats,
} from '@/types/api'

export const userApi = {
  getProfile: () => http.get<User>('/api/v1/user/profile'),
  updateProfile: (payload: { username: string }) => http.put<User>('/api/v1/user/profile', payload),
  changePassword: (payload: { old_password: string; new_password: string }) =>
    http.put<{ ok: boolean }>('/api/v1/user/password', payload),

  listKeys: (params?: { page?: number; page_size?: number; search?: string; status?: string; group_id?: number }) =>
    http.get<PageResult<APIKey>>('/api/v1/keys', params),
  getKey: (id: number) => http.get<APIKey>(`/api/v1/keys/${id}`),
  createKey: (payload: Record<string, unknown>) => http.post<APIKey>('/api/v1/keys', payload),
  updateKey: (id: number, payload: Record<string, unknown>) => http.put<APIKey>(`/api/v1/keys/${id}`, payload),
  deleteKey: (id: number) => http.delete<{ ok: boolean }>(`/api/v1/keys/${id}`),

  listAvailableGroups: () => http.get<Group[]>('/api/v1/groups/available'),

  listUsage: (params?: { page?: number; page_size?: number; model?: string; api_key_id?: number }, signal?: AbortSignal) =>
    http.get<PageResult<UsageLog>>('/api/v1/usage', params, false, signal),
  getDashboardStats: (signal?: AbortSignal) =>
    http.get<UserDashboardStats>('/api/v1/usage/dashboard/stats', undefined, false, signal),
  getDashboardTrend: (days = 7, signal?: AbortSignal) =>
    http.get<TrendPoint[]>('/api/v1/usage/dashboard/trend', { days }, false, signal),
  getDashboardModels: (days = 7, signal?: AbortSignal) =>
    http.get<ModelStat[]>('/api/v1/usage/dashboard/models', { days }, false, signal),

  listSubscriptions: () => http.get<Subscription[]>('/api/v1/subscriptions'),
  getSubscriptionSummary: () => http.get<SubscriptionSummaryItem[]>('/api/v1/subscriptions/summary'),

  redeem: (code: string) =>
    http.post<{ message: string; balance_added?: number; new_balance?: number; code?: RedeemCode }>(
      '/api/v1/redeem',
      { code },
    ),
  listRedeemHistory: () => http.get<RedeemCode[]>('/api/v1/redeem/history'),
}
