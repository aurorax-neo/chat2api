export interface NavItem {
  to: string
  label: string
  icon: string
  keywords?: string[]
}

export interface NavGroup {
  title: string
  items: NavItem[]
}

export const ADMIN_NAV_GROUPS: NavGroup[] = [
  {
    title: '概览',
    items: [
      { to: '/admin/dashboard', label: '管理仪表盘', icon: 'dashboard', keywords: ['dashboard', 'home', 'overview', '统计'] },
    ],
  },
  {
    title: '资产',
    items: [
      { to: '/admin/accounts', label: '上游账号', icon: 'server', keywords: ['accounts', 'chatgpt', 'token', 'session', '导入'] },
      { to: '/admin/groups', label: '账号分组', icon: 'groups', keywords: ['groups', '倍率', '路由'] },
      { to: '/admin/proxies', label: '代理管理', icon: 'globe', keywords: ['proxies', 'socks5', 'http', '测速'] },
      { to: '/admin/api-keys', label: '全站 API Keys', icon: 'key', keywords: ['keys', 'apikey', '密钥'] },
    ],
  },
  {
    title: '运营',
    items: [
      { to: '/admin/users', label: '用户管理', icon: 'users', keywords: ['users', '余额', '账户'] },
      { to: '/admin/subscriptions', label: '分组订阅', icon: 'creditCard', keywords: ['subscriptions', '套餐', '额度'] },
      { to: '/admin/redeem', label: '兑换与优惠码', icon: 'gift', keywords: ['redeem', 'promo', '卡密', '邀请码'] },
      { to: '/admin/usage', label: '全站用量', icon: 'chart', keywords: ['usage', 'logs', '账单', '日志'] },
    ],
  },
  {
    title: '系统',
    items: [
      { to: '/admin/plugins', label: '平台插件', icon: 'layers', keywords: ['plugin', 'platform', 'cpa', 'openai', 'claude', 'gemini', '插件', '平台', '商店'] },
      { to: '/admin/ops', label: '巡检与审计', icon: 'shield', keywords: ['ops', 'monitor', 'moderation', 'audit', '监控'] },
      { to: '/theme', label: '主题外观', icon: 'palette', keywords: ['theme', 'appearance', 'dark', '颜色', '外观'] },
      { to: '/admin/settings', label: '系统设置', icon: 'settings', keywords: ['settings', 'smtp', 'turnstile', '配置'] },
    ],
  },
]

export const ADMIN_PERSONAL_GROUP: NavGroup = {
  title: '我的账户',
  items: [
    { to: '/dashboard', label: '我的仪表盘', icon: 'activity', keywords: ['my', 'portal', '个人'] },
    { to: '/keys', label: '个人 API Keys', icon: 'key', keywords: ['my keys', '个人密钥'] },
    { to: '/usage', label: '个人用量', icon: 'chart', keywords: ['my usage', '个人日志'] },
    { to: '/subscriptions', label: '我的订阅', icon: 'creditCard', keywords: ['my subscriptions'] },
    { to: '/redeem', label: '卡密兑换', icon: 'gift', keywords: ['redeem'] },
    { to: '/profile', label: '个人设置', icon: 'user', keywords: ['profile', '密码'] },
  ],
}

export const USER_NAV_GROUPS: NavGroup[] = [
  {
    title: '工作台',
    items: [
      { to: '/dashboard', label: '我的仪表盘', icon: 'dashboard', keywords: ['dashboard', 'overview', '概览'] },
      { to: '/keys', label: 'API Keys', icon: 'key', keywords: ['keys', '密钥'] },
      { to: '/usage', label: '用量记录', icon: 'activity', keywords: ['usage', 'logs', '账单'] },
    ],
  },
  {
    title: '权益与设置',
    items: [
      { to: '/subscriptions', label: '我的订阅', icon: 'creditCard', keywords: ['subscriptions', '套餐'] },
      { to: '/redeem', label: '卡密兑换', icon: 'gift', keywords: ['redeem', '充值'] },
      { to: '/theme', label: '主题外观', icon: 'palette', keywords: ['theme', 'appearance', '外观'] },
      { to: '/profile', label: '个人设置', icon: 'user', keywords: ['profile', '密码'] },
    ],
  },
]

export function getNavGroups(isAdmin: boolean): NavGroup[] {
  return isAdmin ? [...ADMIN_NAV_GROUPS, ADMIN_PERSONAL_GROUP] : USER_NAV_GROUPS
}
