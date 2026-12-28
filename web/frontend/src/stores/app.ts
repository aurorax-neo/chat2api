import { defineStore } from 'pinia'
import { ref } from 'vue'
import { authApi } from '@/api/auth'
import type { PublicSettings } from '@/types/api'

const THEME_KEY = 'chat2api_theme'
const SIDEBAR_KEY = 'chat2api_sidebar_collapsed'

export const useAppStore = defineStore('app', () => {
  const dark = ref(false)
  const sidebarCollapsed = ref(localStorage.getItem(SIDEBAR_KEY) === '1')
  const mobileMenuOpen = ref(false)
  const publicSettingsLoaded = ref(false)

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

  function applyTheme(isDark: boolean) {
    dark.value = isDark
    document.documentElement.classList.toggle('dark', isDark)
    localStorage.setItem(THEME_KEY, isDark ? 'dark' : 'light')
  }

  function initTheme() {
    const saved = localStorage.getItem(THEME_KEY)
    if (saved === 'dark') {
      applyTheme(true)
    } else if (saved === 'light') {
      applyTheme(false)
    } else {
      applyTheme(window.matchMedia('(prefers-color-scheme: dark)').matches)
    }
  }

  function toggleTheme() {
    applyTheme(!dark.value)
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
        document.title = cfg.site_name
      }
    } catch {
      // keep defaults when offline
    }
    return publicSettings.value
  }

  return {
    dark,
    sidebarCollapsed,
    mobileMenuOpen,
    publicSettings,
    publicSettingsLoaded,
    initTheme,
    toggleTheme,
    toggleSidebar,
    fetchPublicSettings,
  }
})
