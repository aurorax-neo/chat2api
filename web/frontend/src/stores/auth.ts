import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { authApi } from '@/api/auth'
import { ApiError, clearTokens, getAccessToken, getRefreshToken, setTokens } from '@/api/http'
import type { User } from '@/types/api'

export const useAuthStore = defineStore('auth', () => {
  const user = ref<User | null>(null)
  const initialized = ref(false)
  const loading = ref(false)

  const isAuthenticated = computed(() => !!user.value && !!getAccessToken())
  const isAdmin = computed(() => user.value?.role === 'admin')

  async function init(): Promise<void> {
    if (initialized.value) return
    const token = getAccessToken()
    if (!token) {
      initialized.value = true
      return
    }
    try {
      user.value = await authApi.me()
    } catch (err) {
      if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
        clearTokens()
      }
      user.value = null
    } finally {
      initialized.value = true
    }
  }

  async function refreshUser(): Promise<User | null> {
    if (!getAccessToken()) return null
    try {
      user.value = await authApi.me()
      return user.value
    } catch {
      return null
    }
  }

  async function login(email: string, password: string, turnstile_token?: string): Promise<User> {
    loading.value = true
    try {
      const res = await authApi.login({ email, password, turnstile_token })
      setTokens(res.access_token, res.refresh_token)
      user.value = res.user
      initialized.value = true
      return res.user
    } finally {
      loading.value = false
    }
  }

  async function register(payload: {
    email: string
    username?: string
    password: string
    verify_code?: string
    invitation_code?: string
    promo_code?: string
    turnstile_token?: string
  }): Promise<User> {
    loading.value = true
    try {
      const res = await authApi.register(payload)
      setTokens(res.access_token, res.refresh_token)
      user.value = res.user
      initialized.value = true
      return res.user
    } finally {
      loading.value = false
    }
  }

  async function logout(): Promise<void> {
    const rt = getRefreshToken()
    try {
      if (rt) await authApi.logout(rt)
    } catch {
      // ignore network error on logout
    } finally {
      clearTokens()
      user.value = null
    }
  }

  return {
    user,
    initialized,
    loading,
    isAuthenticated,
    isAdmin,
    init,
    refreshUser,
    login,
    register,
    logout,
  }
})
