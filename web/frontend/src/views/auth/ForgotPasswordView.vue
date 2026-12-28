<template>
  <AuthLayout>
    <div class="mb-6">
      <h2 class="text-xl font-bold text-gray-900 dark:text-white">找回密码</h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">输入注册邮箱，我们将向您发送 6 位重置验证码</p>
    </div>

    <form class="space-y-4" @submit.prevent="handleSubmit">
      <div>
        <label class="input-label" for="fp-email">邮箱地址</label>
        <input id="fp-email" v-model.trim="email" type="email" required placeholder="you@example.com" class="input" />
      </div>

      <TurnstileWidget
        v-if="appStore.publicSettings.turnstile_enabled && appStore.publicSettings.turnstile_site_key"
        ref="turnstileRef"
        :site-key="appStore.publicSettings.turnstile_site_key"
        @verify="(t) => (turnstileToken = t)"
        @expire="() => (turnstileToken = '')"
      />

      <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-3.5 py-2.5 text-xs font-medium text-rose-600 dark:bg-rose-500/15 dark:text-rose-300">
        {{ errorMsg }}
      </p>

      <button type="submit" class="btn-primary w-full py-2.5" :disabled="submitting">
        {{ submitting ? '发送中...' : '发送重置验证码' }}
      </button>
    </form>

    <template #footer>
      记起密码了？
      <RouterLink to="/login" class="font-semibold text-primary-600 hover:text-primary-500 dark:text-primary-400">
        返回登录
      </RouterLink>
    </template>
  </AuthLayout>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import TurnstileWidget from '@/components/common/TurnstileWidget.vue'
import { authApi } from '@/api/auth'
import { useAppStore } from '@/stores/app'
import { useToastStore } from '@/stores/toast'

const router = useRouter()
const appStore = useAppStore()
const toast = useToastStore()

const email = ref('')
const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null)
const turnstileToken = ref('')
const submitting = ref(false)
const errorMsg = ref('')

async function handleSubmit() {
  errorMsg.value = ''
  submitting.value = true
  try {
    await authApi.forgotPassword({ email: email.value, turnstile_token: turnstileToken.value || undefined })
    toast.success('如该邮箱已注册，重置验证码已发送至邮箱')
    void router.push({ path: '/reset-password', query: { email: email.value } })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '发送失败'
    if (appStore.publicSettings.turnstile_enabled) {
      turnstileToken.value = ''
      turnstileRef.value?.reset()
    }
  } finally {
    submitting.value = false
  }
}
</script>
