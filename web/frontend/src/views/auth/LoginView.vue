<template>
  <AuthLayout>
    <div class="mb-5">
      <h2 class="text-lg font-semibold text-foreground">登录控制台</h2>
      <p class="mt-0.5 text-xs text-muted-foreground">输入注册邮箱与密码继续</p>
    </div>

    <form class="space-y-4" @submit.prevent="handleSubmit">
      <div>
        <label class="input-label" for="login-email">邮箱地址</label>
        <input
          id="login-email"
          ref="emailInputRef"
          v-model.trim="email"
          type="email"
          required
          autocomplete="email"
          placeholder="you@example.com"
          class="input h-11 sm:h-10"
        />
      </div>

      <div>
        <div class="mb-1.5 flex items-center justify-between">
          <label class="text-xs font-medium text-muted-foreground" for="login-password">密码</label>
          <RouterLink
            v-if="appStore.publicSettings.password_reset_enabled"
            to="/forgot-password"
            draggable="false"
            class="text-xs font-medium text-primary hover:underline"
          >
            忘记密码？
          </RouterLink>
        </div>
        <div class="relative">
          <input
            id="login-password"
            v-model="password"
            :type="showPassword ? 'text' : 'password'"
            required
            autocomplete="current-password"
            placeholder="请输入密码"
            class="input h-11 pr-10 sm:h-10"
          />
          <button
            type="button"
            class="absolute inset-y-0 right-2.5 flex items-center text-muted-foreground hover:text-foreground"
            :aria-label="showPassword ? '隐藏密码' : '显示密码'"
            @click="showPassword = !showPassword"
          >
            <Icon :name="showPassword ? 'eyeOff' : 'eye'" size="sm" />
          </button>
        </div>
      </div>

      <TurnstileWidget
        v-if="appStore.publicSettings.turnstile_enabled && appStore.publicSettings.turnstile_site_key"
        ref="turnstileRef"
        :site-key="appStore.publicSettings.turnstile_site_key"
        @verify="(t) => (turnstileToken = t)"
        @expire="() => (turnstileToken = '')"
      />

      <p
        v-if="errorMsg"
        class="rounded-control border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs font-medium text-destructive"
      >
        {{ errorMsg }}
      </p>

      <button type="submit" class="btn-primary h-11 w-full sm:h-10" :disabled="submitting">
        {{ submitting ? '登录中...' : '登录' }}
      </button>
    </form>

    <template #footer>
      <div v-if="appStore.publicSettings.registration_enabled">
        还没有账户？
        <RouterLink to="/register" draggable="false" class="font-medium text-primary hover:underline">
          立即注册
        </RouterLink>
      </div>
      <div v-else class="text-xs text-muted-foreground">
        当前为内部邀请模式，如需账号请联系管理员开通
      </div>
    </template>
  </AuthLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import TurnstileWidget from '@/components/common/TurnstileWidget.vue'
import Icon from '@/components/icons/Icon.vue'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useToastStore } from '@/stores/toast'

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()
const toast = useToastStore()

const emailInputRef = ref<HTMLInputElement | null>(null)
const email = ref('')
const password = ref('')
const showPassword = ref(false)
const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null)
const turnstileToken = ref('')
const submitting = ref(false)
const errorMsg = ref('')

onMounted(() => {
  void appStore.fetchPublicSettings()
  if (typeof window !== 'undefined' && window.matchMedia('(pointer: fine)').matches) {
    emailInputRef.value?.focus({ preventScroll: true })
  }
})

async function handleSubmit() {
  errorMsg.value = ''
  if (appStore.publicSettings.turnstile_enabled && !turnstileToken.value) {
    errorMsg.value = '请先完成人机验证'
    return
  }
  submitting.value = true
  try {
    const user = await authStore.login(email.value, password.value, turnstileToken.value || undefined)
    toast.success(`欢迎回来，${user.username || user.email}`)
    const rawRedirect = typeof route.query.redirect === 'string' ? route.query.redirect : ''
    const isSafeRedirect = rawRedirect.startsWith('/') && !rawRedirect.startsWith('//') && !rawRedirect.includes('\\')
    const redirect = isSafeRedirect
      ? rawRedirect
      : user.role === 'admin'
        ? '/admin/dashboard'
        : '/dashboard'
    void router.replace(redirect)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '登录失败，请检查邮箱和密码'
    if (appStore.publicSettings.turnstile_enabled) {
      turnstileToken.value = ''
      turnstileRef.value?.reset()
    }
  } finally {
    submitting.value = false
  }
}
</script>
