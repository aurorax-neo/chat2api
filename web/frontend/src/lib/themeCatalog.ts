export type ThemeMode = 'light' | 'dark' | 'system'

export type ColorThemeId =
  | 'studio'
  | 'github'
  | 'vercel'
  | 'apple'
  | 'notion'
  | 'stripe'
  | 'chatgpt'
  | 'tokyo-night'

export type ThemeCategory = 'studio' | 'developer' | 'minimal' | 'brand'

export interface ThemeSwatches {
  bg: string
  sidebar: string
  card: string
  primary: string
  border: string
  text: string
}

export interface ColorThemePreset {
  id: ColorThemeId
  name: string
  tagline: string
  category: ThemeCategory
  categoryLabel: string
  light: ThemeSwatches
  dark: ThemeSwatches
}

export const COLOR_THEMES: ColorThemePreset[] = [
  {
    id: 'studio',
    name: 'Beautiful Studio',
    tagline: 'OKLCH 冷静中性灰与柔和钴蓝，精密克制的控制台默认美学',
    category: 'studio',
    categoryLabel: '工作台',
    light: { bg: '#f3f4f7', sidebar: '#fbfbfd', card: '#ffffff', primary: '#2f6feb', border: '#dfe2e8', text: '#1f2329' },
    dark: { bg: '#16171b', sidebar: '#121316', card: '#1f2026', primary: '#5c9bff', border: '#2f313a', text: '#f2f3f5' },
  },
  {
    id: 'github',
    name: 'GitHub Developer',
    tagline: '经典代码仓库高对比轮廓与开发者翠绿强调色',
    category: 'developer',
    categoryLabel: '开发者',
    light: { bg: '#f6f8fa', sidebar: '#f6f8fa', card: '#ffffff', primary: '#1f883d', border: '#d0d7de', text: '#1f2328' },
    dark: { bg: '#0d1117', sidebar: '#0b0f15', card: '#161b22', primary: '#3fb950', border: '#30363d', text: '#e6edf3' },
  },
  {
    id: 'vercel',
    name: 'Vercel Minimal',
    tagline: '极致黑白单色高反差，零冗余视觉噪音',
    category: 'minimal',
    categoryLabel: '极简',
    light: { bg: '#fafafa', sidebar: '#ffffff', card: '#ffffff', primary: '#171717', border: '#dedede', text: '#171717' },
    dark: { bg: '#000000', sidebar: '#050505', card: '#0a0a0a', primary: '#ededed', border: '#2e2e2e', text: '#ededed' },
  },
  {
    id: 'apple',
    name: 'Apple Silver',
    tagline: '通透冷银画布、大圆角卡片与柔和系统蓝',
    category: 'minimal',
    categoryLabel: '极简',
    light: { bg: '#f5f5f7', sidebar: '#f7f7f9', card: '#ffffff', primary: '#0071e3', border: '#d8d8dd', text: '#1d1d1f' },
    dark: { bg: '#0b0b0d', sidebar: '#111113', card: '#1c1c1e', primary: '#2997ff', border: '#3a3a3c', text: '#f5f5f7' },
  },
  {
    id: 'notion',
    name: 'Notion Paper',
    tagline: '温润纸感底色与墨灰排版，长时间阅读不疲劳',
    category: 'minimal',
    categoryLabel: '极简',
    light: { bg: '#f9f8f6', sidebar: '#f7f7f5', card: '#ffffff', primary: '#37352f', border: '#e3e2de', text: '#37352f' },
    dark: { bg: '#191919', sidebar: '#1f1f1f', card: '#212121', primary: '#e3e2de', border: '#3d3d3d', text: '#e3e2de' },
  },
  {
    id: 'stripe',
    name: 'Stripe Indigo',
    tagline: '金融级清爽蓝灰表面搭配电光靛蓝主键',
    category: 'brand',
    categoryLabel: '品牌',
    light: { bg: '#f6f9fc', sidebar: '#f8fafd', card: '#ffffff', primary: '#635bff', border: '#d7e0eb', text: '#0a2540' },
    dark: { bg: '#0a1020', sidebar: '#0e1628', card: '#141e32', primary: '#a59bff', border: '#36445e', text: '#e4eafa' },
  },
  {
    id: 'chatgpt',
    name: 'ChatGPT Emerald',
    tagline: '原生 ChatGPT 祖母绿强调色与深石板暗色表面',
    category: 'brand',
    categoryLabel: '品牌',
    light: { bg: '#f8faf9', sidebar: '#f3f7f5', card: '#ffffff', primary: '#10a37f', border: '#dce4e0', text: '#171d1b' },
    dark: { bg: '#171717', sidebar: '#121212', card: '#212121', primary: '#19c37d', border: '#383838', text: '#ececec' },
  },
  {
    id: 'tokyo-night',
    name: 'Tokyo Night',
    tagline: '深邃午夜靛蓝与柔亮冰蓝，源自经典编辑器夜间主题',
    category: 'developer',
    categoryLabel: '开发者',
    light: { bg: '#eff1f7', sidebar: '#e9ecf5', card: '#ffffff', primary: '#3d7cf0', border: '#cfd5e8', text: '#242942' },
    dark: { bg: '#1a1b26', sidebar: '#16161e', card: '#24283b', primary: '#7aa2f7', border: '#3b4261', text: '#c0caf5' },
  },
]

const VALID_MODES = new Set<ThemeMode>(['light', 'dark', 'system'])
const VALID_COLORS = new Set<ColorThemeId>(COLOR_THEMES.map((t) => t.id))

export function isValidColorTheme(val: string | null | undefined): val is ColorThemeId {
  return Boolean(val && VALID_COLORS.has(val as ColorThemeId))
}

export function resolveStoredTheme(
  rawMode: string | null,
  rawColor: string | null,
  legacyTheme: string | null,
): { mode: ThemeMode; color: ColorThemeId } {
  let mode: ThemeMode = 'system'
  if (rawMode && VALID_MODES.has(rawMode as ThemeMode)) {
    mode = rawMode as ThemeMode
  } else if (legacyTheme === 'dark' || legacyTheme === 'light') {
    mode = legacyTheme
  }

  const color: ColorThemeId = isValidColorTheme(rawColor) ? rawColor : 'studio'
  return { mode, color }
}
