import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'
import { authApi } from '@/api/auth'
import { COLOR_THEMES, resolveStoredTheme, type ColorThemeId, type ThemeMode } from '@/lib/themeCatalog'
import type { PublicSettings } from '@/types/api'
import { safeExternalHttpUrl, safeImageOrRelativeUrl } from '@/utils/format'

const THEME_MODE_KEY = 'chat2api_theme_mode'
const COLOR_THEME_KEY = 'chat2api_color_theme'
const LEGACY_THEME_KEY = 'chat2api_theme'
const SIDEBAR_KEY = 'chat2api_sidebar_collapsed'

const ALL_THEME_CLASSES = COLOR_THEMES.map((t) => `theme-${t.id}`)

export const useAppStore = defineStore('app', () => {
  const themeMode = ref<ThemeMode>('system')
  const colorTheme = ref<ColorThemeId>('studio')
  const dark = ref(false)
  const sidebarCollapsed = ref(localStorage.getItem(SIDEBAR_KEY) === '1')
  const mobileMenuOpen = ref(false)
  const commandPaletteOpen = ref(false)
  const versionModalOpen = ref(false)
  const publicSettingsLoaded = ref(false)
  const logoLoadFailed = ref(false)

  let mediaListenerAttached = false

  const publicSettings = ref<PublicSettings>({
    site_name: 'Chat2API',
    site_subtitle: 'AI Subscription to Standard Responses API Gateway',
    site_logo: '',
    api_base_url: '',
    contact_info: '',
    doc_url: '',
    registration_enabled: false,
    email_verify_enabled: false,
    invitation_code_enabled: false,
    promo_code_enabled: false,
    password_reset_enabled: false,
    registration_email_suffix_whitelist: [],
    turnstile_enabled: false,
    turnstile_site_key: '',
    version: 'v2.0',
  })

  watch(
    () => publicSettings.value.site_logo,
    () => {
      logoLoadFailed.value = false
    },
  )

  const safeLogoUrl = computed(() => {
    if (logoLoadFailed.value) return '/logo.svg'
    return safeImageOrRelativeUrl(publicSettings.value.site_logo, '/logo.svg')
  })

  const safeDocUrl = computed(() => safeExternalHttpUrl(publicSettings.value.doc_url))

  function onLogoError() {
    logoLoadFailed.value = true
  }

  function computeIsDark(mode: ThemeMode): boolean {
    if (mode === 'dark') return true
    if (mode === 'light') return false
    return typeof window !== 'undefined' && window.matchMedia('(prefers-color-scheme: dark)').matches
  }

  function applyDocumentTheme() {
    const isDark = computeIsDark(themeMode.value)
    dark.value = isDark
    if (typeof document !== 'undefined') {
      const root = document.documentElement
      root.classList.toggle('dark', isDark)
      root.classList.remove(...ALL_THEME_CLASSES)
      root.classList.add(`theme-${colorTheme.value}`)
      root.style.colorScheme = isDark ? 'dark' : 'light'
    }
  }

  function initTheme() {
    const resolved = resolveStoredTheme(
      localStorage.getItem(THEME_MODE_KEY),
      localStorage.getItem(COLOR_THEME_KEY),
      localStorage.getItem(LEGACY_THEME_KEY),
    )
    themeMode.value = resolved.mode
    colorTheme.value = resolved.color
    localStorage.setItem(THEME_MODE_KEY, resolved.mode)
    localStorage.setItem(COLOR_THEME_KEY, resolved.color)
    applyDocumentTheme()

    if (!mediaListenerAttached && typeof window !== 'undefined' && window.matchMedia) {
      mediaListenerAttached = true
      const mql = window.matchMedia('(prefers-color-scheme: dark)')
      mql.addEventListener('change', () => {
        if (themeMode.value === 'system') {
          applyDocumentTheme()
        }
      })
    }
  }

  function setThemeMode(mode: ThemeMode) {
    themeMode.value = mode
    localStorage.setItem(THEME_MODE_KEY, mode)
    applyDocumentTheme()
  }

  function setColorTheme(id: ColorThemeId) {
    colorTheme.value = id
    localStorage.setItem(COLOR_THEME_KEY, id)
    applyDocumentTheme()
  }

  function resetTheme() {
    setThemeMode('system')
    setColorTheme('studio')
  }

  function toggleTheme() {
    setThemeMode(dark.value ? 'light' : 'dark')
  }

  function toggleSidebar() {
    sidebarCollapsed.value = !sidebarCollapsed.value
    localStorage.setItem(SIDEBAR_KEY, sidebarCollapsed.value ? '1' : '0')
  }

  async function fetchPublicSettings(force = false) {
    if (publicSettingsLoaded.value && !force) return publicSettings.value
    try {
      const cfg = await authApi.getPublicSettings()
      publicSettings.value = cfg
      publicSettingsLoaded.value = true
      if (cfg.site_name) {
        const currentTitle = document.title
        if (!currentTitle || currentTitle === 'Chat2API') {
          document.title = cfg.site_name
        }
      }
    } catch {
      // keep defaults when offline
    }
    return publicSettings.value
  }

  return {
    themeMode,
    colorTheme,
    dark,
    sidebarCollapsed,
    mobileMenuOpen,
    commandPaletteOpen,
    versionModalOpen,
    publicSettings,
    publicSettingsLoaded,
    safeLogoUrl,
    safeDocUrl,
    onLogoError,
    initTheme,
    setThemeMode,
    setColorTheme,
    resetTheme,
    toggleTheme,
    toggleSidebar,
    fetchPublicSettings,
  }
})
