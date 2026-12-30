import { fetchTextWithAuth, http } from './http'
import type {
  APIKey,
  Account,
  AdminDashboardStats,
  AdminRealtimeStats,
  AuditLog,
  DashboardHealthSummary,
  Group,
  GroupStat,
  ModelStat,
  ModerationRule,
  MonitorItem,
  PageResult,
  PlatformDescriptor,
  PluginItem,
  PluginLogsResponse,
  PluginStoreResponse,
  PromoCode,
  ProxyItem,
  RedeemCode,
  RedeemCodeStats,
  Subscription,
  SystemSettings,
  TrendPoint,
  UsageLog,
  User,
} from '@/types/api'

export const adminApi = {
  // Dashboard
  getDashboardStats: (signal?: AbortSignal) =>
    http.get<AdminDashboardStats>('/api/v1/admin/dashboard/stats', undefined, false, signal),
  getDashboardRealtime: (signal?: AbortSignal) =>
    http.get<AdminRealtimeStats>('/api/v1/admin/dashboard/realtime', undefined, false, signal),
  getDashboardTrend: (days = 7, signal?: AbortSignal) =>
    http.get<TrendPoint[]>('/api/v1/admin/dashboard/trend', { days }, false, signal),
  getDashboardModels: (days = 7, signal?: AbortSignal) =>
    http.get<ModelStat[]>('/api/v1/admin/dashboard/models', { days }, false, signal),
  getDashboardGroups: (days = 7, signal?: AbortSignal) =>
    http.get<GroupStat[]>('/api/v1/admin/dashboard/groups', { days }, false, signal),
  getDashboardHealth: (hours = 24, signal?: AbortSignal) =>
    http.get<DashboardHealthSummary>('/api/v1/admin/dashboard/health', { hours }, false, signal),

  // Users
  listUsers: (params?: { page?: number; page_size?: number; search?: string; status?: string; role?: string }) =>
    http.get<PageResult<User>>('/api/v1/admin/users', params),
  createUser: (payload: Record<string, unknown>) => http.post<User>('/api/v1/admin/users', payload),
  updateUser: (id: number, payload: Record<string, unknown>) => http.put<User>(`/api/v1/admin/users/${id}`, payload),
  deleteUser: (id: number) => http.delete<{ deleted: boolean }>(`/api/v1/admin/users/${id}`),
  adjustUserBalance: (id: number, payload: { amount: number; mode: 'add' | 'subtract' | 'set'; notes?: string }) =>
    http.post<User>(`/api/v1/admin/users/${id}/balance`, payload),
  getUserApiKeys: (id: number, params?: { page?: number; page_size?: number }) =>
    http.get<PageResult<APIKey>>(`/api/v1/admin/users/${id}/api-keys`, params),
  getUserUsage: (id: number, params?: { page?: number; page_size?: number }) =>
    http.get<PageResult<UsageLog>>(`/api/v1/admin/users/${id}/usage`, params),
  getUserSubscriptions: (id: number) => http.get<Subscription[]>(`/api/v1/admin/users/${id}/subscriptions`),
  batchDisableUsers: (ids: number[]) => http.post<{ affected: number }>('/api/v1/admin/users/batch-disable', { ids }),

  // Groups
  listGroups: (params?: { page?: number; page_size?: number; search?: string; status?: string; platform?: string }) =>
    http.get<PageResult<Group>>('/api/v1/admin/groups', params),
  listAllGroups: () => http.get<Group[]>('/api/v1/admin/groups/all'),
  createGroup: (payload: Record<string, unknown>) => http.post<Group>('/api/v1/admin/groups', payload),
  updateGroup: (id: number, payload: Record<string, unknown>) => http.put<Group>(`/api/v1/admin/groups/${id}`, payload),
  deleteGroup: (id: number) => http.delete<{ deleted: boolean }>(`/api/v1/admin/groups/${id}`),

  // Accounts
  listAccounts: (params?: {
    page?: number
    page_size?: number
    search?: string
    status?: string
    platform?: string
    group_id?: number
  }) => http.get<PageResult<Account>>('/api/v1/admin/accounts', params),
  createAccount: (payload: Record<string, unknown>) => http.post<Account>('/api/v1/admin/accounts', payload),
  importAccounts: (payload: {
    raw_json: string
    group_ids?: number[]
    proxy_id?: number
    priority?: number
    concurrency?: number
    notes?: string
    update_existing?: boolean
  }) =>
    http.post<{ created: number; updated: number; errors: string[]; accounts: Account[] }>(
      '/api/v1/admin/accounts/import',
      payload,
    ),
  updateAccount: (id: number, payload: Record<string, unknown>) =>
    http.put<Account>(`/api/v1/admin/accounts/${id}`, payload),
  deleteAccount: (id: number) => http.delete<{ deleted: boolean }>(`/api/v1/admin/accounts/${id}`),
  testAccount: (id: number) =>
    http.post<{ ok: boolean; refreshed?: boolean; latency_ms: number; error: string; account: Account }>(`/api/v1/admin/accounts/${id}/test`),
  refreshAccount: (id: number) => http.post<Account>(`/api/v1/admin/accounts/${id}/refresh`),
  clearAccountError: (id: number) => http.post<Account>(`/api/v1/admin/accounts/${id}/clear-error`),
  clearAccountRateLimit: (id: number) => http.post<Account>(`/api/v1/admin/accounts/${id}/clear-rate-limit`),
  setAccountSchedulable: (id: number, schedulable: boolean) =>
    http.post<Account>(`/api/v1/admin/accounts/${id}/schedulable`, { schedulable }),
  batchDeleteAccounts: (ids: number[]) => http.post<{ deleted: number }>('/api/v1/admin/accounts/batch-delete', { ids }),
  batchUpdateAccounts: (payload: Record<string, unknown>) =>
    http.post<{ updated: number }>('/api/v1/admin/accounts/batch-update', payload),

  // Proxies
  listProxies: (params?: { page?: number; page_size?: number; search?: string; status?: string; protocol?: string }) =>
    http.get<PageResult<ProxyItem>>('/api/v1/admin/proxies', params),
  listAllProxies: () => http.get<ProxyItem[]>('/api/v1/admin/proxies/all'),
  createProxy: (payload: Record<string, unknown>) => http.post<ProxyItem>('/api/v1/admin/proxies', payload),
  batchCreateProxies: (payload: { urls?: string[]; text?: string }) =>
    http.post<{ created: ProxyItem[]; errors: string[]; count: number }>('/api/v1/admin/proxies/batch', payload),
  updateProxy: (id: number, payload: Record<string, unknown>) =>
    http.put<ProxyItem>(`/api/v1/admin/proxies/${id}`, payload),
  deleteProxy: (id: number) => http.delete<{ deleted: boolean }>(`/api/v1/admin/proxies/${id}`),
  batchDeleteProxies: (ids: number[]) => http.post<{ deleted: number }>('/api/v1/admin/proxies/batch-delete', { ids }),
  testProxy: (id: number) =>
    http.post<{ result: { ok: boolean; latency_ms: number; exit_ip?: string; exit_country?: string; error?: string }; proxy: ProxyItem }>(
      `/api/v1/admin/proxies/${id}/test`,
    ),
  getProxyAccounts: (id: number) => http.get<Account[]>(`/api/v1/admin/proxies/${id}/accounts`),

  // API Keys
  listApiKeys: (params?: {
    page?: number
    page_size?: number
    search?: string
    status?: string
    group_id?: number
    user_id?: number
  }) => http.get<PageResult<APIKey>>('/api/v1/admin/api-keys', params),
  createApiKey: (payload: Record<string, unknown>) => http.post<APIKey>('/api/v1/admin/api-keys', payload),
  updateApiKey: (id: number, payload: Record<string, unknown>) =>
    http.put<APIKey>(`/api/v1/admin/api-keys/${id}`, payload),
  deleteApiKey: (id: number) => http.delete<{ deleted: boolean }>(`/api/v1/admin/api-keys/${id}`),
  resetApiKey: (id: number) => http.post<APIKey>(`/api/v1/admin/api-keys/${id}/reset`),

  // Subscriptions
  listSubscriptions: (params?: {
    page?: number
    page_size?: number
    search?: string
    status?: string
    group_id?: number
    user_id?: number
  }) => http.get<PageResult<Subscription>>('/api/v1/admin/subscriptions', params),
  assignSubscription: (payload: { user_id: number; group_id: number; validity_days: number; notes?: string }) =>
    http.post<Subscription>('/api/v1/admin/subscriptions/assign', payload),
  extendSubscription: (id: number, days: number) =>
    http.post<Subscription>(`/api/v1/admin/subscriptions/${id}/extend`, { days }),
  resetSubscriptionQuota: (id: number) => http.post<Subscription>(`/api/v1/admin/subscriptions/${id}/reset-quota`),
  revokeSubscription: (id: number) => http.post<Subscription>(`/api/v1/admin/subscriptions/${id}/revoke`),
  restoreSubscription: (id: number) => http.post<Subscription>(`/api/v1/admin/subscriptions/${id}/restore`),

  // Redeem & Promo Codes
  listRedeemCodes: (params?: { page?: number; page_size?: number; search?: string; status?: string; type?: string }) =>
    http.get<PageResult<RedeemCode>>('/api/v1/admin/redeem-codes', params),
  getRedeemCodeStats: () => http.get<RedeemCodeStats>('/api/v1/admin/redeem-codes/stats'),
  generateRedeemCodes: (payload: Record<string, unknown>) =>
    http.post<RedeemCode[]>('/api/v1/admin/redeem-codes/generate', payload),
  expireRedeemCode: (id: number) => http.post<RedeemCode>(`/api/v1/admin/redeem-codes/${id}/expire`),
  deleteRedeemCode: (id: number) => http.delete<{ deleted: boolean }>(`/api/v1/admin/redeem-codes/${id}`),
  batchDeleteRedeemCodes: (ids: number[]) =>
    http.post<{ deleted: number }>('/api/v1/admin/redeem-codes/batch-delete', { ids }),
  exportRedeemCodes: (params?: { search?: string; status?: string; type?: string }) =>
    fetchTextWithAuth('/api/v1/admin/redeem-codes/export', params),

  listPromoCodes: (params?: { page?: number; page_size?: number; search?: string; status?: string }) =>
    http.get<PageResult<PromoCode>>('/api/v1/admin/promo-codes', params),
  createPromoCode: (payload: Record<string, unknown>) => http.post<PromoCode>('/api/v1/admin/promo-codes', payload),
  updatePromoCode: (id: number, payload: Record<string, unknown>) =>
    http.put<PromoCode>(`/api/v1/admin/promo-codes/${id}`, payload),
  deletePromoCode: (id: number) => http.delete<{ deleted: boolean }>(`/api/v1/admin/promo-codes/${id}`),

  // Usage & Ops
  listUsage: (
    params?: {
      page?: number
      page_size?: number
      user_id?: number
      api_key_id?: number
      group_id?: number
      model?: string
      start_time?: number
      end_time?: number
    },
    signal?: AbortSignal,
  ) => http.get<PageResult<UsageLog>>('/api/v1/admin/usage', params, false, signal),

  listMonitors: () => http.get<MonitorItem[]>('/api/v1/admin/monitors'),
  createMonitor: (payload: Record<string, unknown>) => http.post<MonitorItem>('/api/v1/admin/monitors', payload),
  updateMonitor: (id: number, payload: Record<string, unknown>) =>
    http.put<MonitorItem>(`/api/v1/admin/monitors/${id}`, payload),
  deleteMonitor: (id: number) => http.delete<{ deleted: boolean }>(`/api/v1/admin/monitors/${id}`),
  checkMonitor: (id: number) => http.post<MonitorItem>(`/api/v1/admin/monitors/${id}/check`),

  listModeration: () => http.get<ModerationRule[]>('/api/v1/admin/moderation'),
  createModeration: (payload: Record<string, unknown>) =>
    http.post<ModerationRule>('/api/v1/admin/moderation', payload),
  updateModeration: (id: number, payload: Record<string, unknown>) =>
    http.put<ModerationRule>(`/api/v1/admin/moderation/${id}`, payload),
  deleteModeration: (id: number) => http.delete<{ deleted: boolean }>(`/api/v1/admin/moderation/${id}`),

  listAuditLogs: (params?: { page?: number; page_size?: number; search?: string }) =>
    http.get<PageResult<AuditLog>>('/api/v1/admin/audit-logs', params),

  // Settings & Platforms
  getSettings: () => http.get<SystemSettings>('/api/v1/admin/settings'),
  updateSettings: (payload: Record<string, unknown>) => http.put<SystemSettings>('/api/v1/admin/settings', payload),
  testSMTP: (payload: Record<string, unknown>) =>
    http.post<{ sent: boolean; to: string }>('/api/v1/admin/settings/test-smtp', payload),
  getPlatforms: () => http.get<PlatformDescriptor[]>('/api/v1/admin/settings/platforms'),

  // Platform Plugins & CPA Plugin Store
  listPlugins: () => http.get<PluginItem[]>('/api/v1/admin/plugins'),
  installPluginUpload: (formData: FormData) =>
    http.upload<PluginItem>('/api/v1/admin/plugins/install/upload', formData),
  installPluginUrl: (payload: { url: string; sha256?: string; enable?: boolean }) =>
    http.post<PluginItem>('/api/v1/admin/plugins/install/url', payload),
  installPluginRemote: (payload: { endpoint_url: string; auth_token?: string; enable?: boolean }) =>
    http.post<PluginItem>('/api/v1/admin/plugins/install/remote', payload),
  enablePlugin: (id: string) =>
    http.post<PluginItem>(`/api/v1/admin/plugins/${encodeURIComponent(id)}/enable`),
  disablePlugin: (id: string) =>
    http.post<PluginItem>(`/api/v1/admin/plugins/${encodeURIComponent(id)}/disable`),
  reloadPlugin: (id: string) =>
    http.post<PluginItem>(`/api/v1/admin/plugins/${encodeURIComponent(id)}/reload`),
  updatePluginConfig: (id: string, config: Record<string, unknown>) =>
    http.put<PluginItem>(`/api/v1/admin/plugins/${encodeURIComponent(id)}/config`, { config }),
  getPluginLogs: (id: string) =>
    http.get<PluginLogsResponse>(`/api/v1/admin/plugins/${encodeURIComponent(id)}/logs`),
  uninstallPlugin: (id: string) =>
    http.delete<{ deleted: boolean; id: string }>(`/api/v1/admin/plugins/${encodeURIComponent(id)}`),
  listPluginStore: (refresh = false) =>
    http.get<PluginStoreResponse>('/api/v1/admin/plugin-store', refresh ? { refresh: 1 } : undefined),
  installStorePlugin: (id: string) =>
    http.post<PluginItem>(`/api/v1/admin/plugin-store/${encodeURIComponent(id)}/install`),
}
