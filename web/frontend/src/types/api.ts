export interface ApiEnvelope<T> {
  code: number
  message: string
  data: T
}

export interface PageResult<T> {
  items: T[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface PublicSettings {
  site_name: string
  site_subtitle: string
  site_logo: string
  api_base_url: string
  contact_info: string
  doc_url: string
  registration_enabled: boolean
  email_verify_enabled: boolean
  invitation_code_enabled: boolean
  promo_code_enabled: boolean
  password_reset_enabled: boolean
  registration_email_suffix_whitelist: string[]
  turnstile_enabled: boolean
  turnstile_site_key: string
  version: string
}

export interface SystemSettings extends PublicSettings {
  default_balance: number
  default_concurrency: number
  default_input_price_per_1m: number
  default_output_price_per_1m: number
  image_price_usd: number
  smtp_host: string
  smtp_port: number
  smtp_username: string
  smtp_password?: string
  smtp_from_email: string
  smtp_from_name: string
  smtp_use_tls: boolean
  turnstile_secret_key?: string
  turnstile_secret_configured?: boolean
  smtp_password_configured?: boolean
}

export interface User {
  id: number
  email: string
  username: string
  role: 'admin' | 'user'
  status: 'active' | 'disabled'
  balance: number
  used_tokens: number
  concurrency: number
  allowed_groups: number[]
  notes: string
  created_at: string
  updated_at: string
}

export interface AuthTokenResponse {
  access_token: string
  refresh_token: string
  expires_in: number
  token_type: string
  user: User
}

export interface Group {
  id: number
  name: string
  description: string
  platform: string
  rate_multiplier: number
  is_exclusive: boolean
  subscription_type: 'standard' | 'subscription'
  daily_limit_usd: number | null
  weekly_limit_usd: number | null
  monthly_limit_usd: number | null
  model_allowlist: string[]
  rpm_limit: number
  status: 'active' | 'inactive'
  sort_order: number
  account_count?: number
  active_account_count?: number
  key_count?: number
  created_at?: string
  updated_at?: string
}

export interface ProxyItem {
  id: number
  name: string
  protocol: 'http' | 'https' | 'socks5' | 'socks5h'
  host: string
  port: number
  username?: string
  password?: string
  url: string
  status: 'active' | 'inactive'
  last_check_at?: string | null
  last_ok: boolean
  latency_ms: number
  exit_ip?: string
  exit_country?: string
  last_error?: string
  account_count?: number
  created_at: string
  updated_at: string
}

export interface Account {
  id: number
  name: string
  notes: string
  platform: string
  type: string
  group_id?: number
  group_ids: number[]
  group_names?: string[]
  account_id?: string
  team_user_id?: string
  puid?: string
  email?: string
  base_url?: string
  extra?: Record<string, string>
  proxy_id: number
  proxy_name?: string
  proxy_url?: string
  concurrency: number
  priority: number
  rate_multiplier: number
  schedulable: boolean
  status: 'active' | 'inactive' | 'error'
  error_message?: string
  expires_at?: number
  rate_limited_until?: number
  last_used_at?: string | null
  has_access_token?: boolean
  has_refresh_token?: boolean
  has_session_token?: boolean
  token_preview?: string
  created_at: string
  updated_at: string
}

export interface APIKey {
  id: number
  user_id: number
  username?: string
  user_email?: string
  group_id: number
  group_name?: string
  name: string
  key: string
  status: 'active' | 'inactive'
  ip_whitelist: string[]
  ip_blacklist: string[]
  quota: number
  quota_used: number
  quota_tokens: number
  used_tokens: number
  rate_limit_5h: number
  rate_limit_1d: number
  rate_limit_7d: number
  expires_at?: string | null
  last_used_at?: string | null
  created_at: string
  updated_at: string
}

export interface Subscription {
  id: number
  user_id: number
  username?: string
  user_email?: string
  group_id: number
  group_name?: string
  status: 'active' | 'expired' | 'revoked'
  daily_usage_usd: number
  weekly_usage_usd: number
  monthly_usage_usd: number
  expires_at: string
  notes: string
  created_at: string
  updated_at: string
}

export interface SubscriptionSummaryItem {
  subscription: Subscription
  daily_limit_usd: number | null
  weekly_limit_usd: number | null
  monthly_limit_usd: number | null
}

export interface RedeemCode {
  id: number
  code: string
  type: 'balance' | 'concurrency' | 'subscription' | 'invitation'
  value: number
  group_id?: number
  group_name?: string
  validity_days: number
  status: 'unused' | 'used' | 'expired'
  used_by?: number
  used_by_email?: string
  used_at?: string | null
  expires_at?: string | null
  notes: string
  created_at: string
}

export interface RedeemCodeStats {
  total: number
  unused: number
  used: number
  expired: number
  total_value: number
}

export interface PromoCode {
  id: number
  code: string
  bonus_amount: number
  max_uses: number
  used_count: number
  status: 'active' | 'disabled'
  expires_at?: string | null
  notes: string
  created_at: string
  updated_at: string
}

export interface UsageLog {
  id: number
  user_id: number
  user_email?: string
  api_key_id: number
  api_key_name?: string
  account_id: number
  group_id: number
  group_name?: string
  platform: string
  model: string
  request_path: string
  stream: boolean
  input_tokens: number
  output_tokens: number
  reasoning_tokens: number
  total_tokens: number
  cost_usd: number
  duration_ms: number
  status_code: number
  created_at: string
}

export interface TrendPoint {
  date: string
  requests: number
  tokens: number
  cost_usd: number
}

export interface ModelStat {
  model: string
  requests: number
  tokens: number
  cost_usd: number
}

export interface GroupStat {
  group_id: number
  group_name: string
  requests: number
  tokens: number
  cost_usd: number
}

export interface UserDashboardStats {
  balance: number
  concurrency: number
  used_tokens: number
  api_key_count: number
  active_subscriptions: number
  total_requests: number
  total_tokens: number
  total_cost_usd: number
  today_requests: number
  today_tokens: number
  today_cost_usd: number
}

export interface AdminDashboardStats {
  total_users: number
  active_users: number
  total_groups: number
  total_accounts: number
  active_accounts: number
  error_accounts: number
  rate_limited_accounts: number
  total_proxies: number
  active_proxies: number
  total_api_keys: number
  active_subscriptions: number
  total_requests: number
  total_tokens: number
  total_cost_usd: number
  today_requests: number
  today_tokens: number
  today_cost_usd: number
}

export interface AdminRealtimeStats {
  in_flight_requests: number
  pool_total: number
  pool_available: number
  active_accounts: number
  error_accounts: number
  rate_limited_accounts: number
  active_proxies: number
  today_requests: number
  today_tokens: number
  today_cost_usd: number
  timestamp: number
}

export interface PlatformDescriptor {
  kind: string
  display_name: string
  enabled: boolean
  built_in: boolean
  status: 'active' | 'planned'
  description: string
}

export interface MonitorItem {
  id: number
  name: string
  platform: string
  group_id: number
  account_id?: number
  interval_sec: number
  status: 'active' | 'inactive'
  last_checked_at?: number
  last_ok: boolean
  last_latency_ms?: number
  last_error?: string
  created_at: string
  updated_at: string
}

export interface ModerationRule {
  id: number
  name: string
  pattern: string
  is_regex: boolean
  action: 'block' | 'mask' | 'flag'
  scope: 'request'
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface AuditLog {
  id: number
  time: string
  actor: string
  action: string
  target: string
  detail: string
}
