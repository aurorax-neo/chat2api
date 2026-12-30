<template>
  <AuthLayout>
    <div class="mb-5">
      <h2 class="text-lg font-semibold text-foreground">找回密码</h2>
      <p class="mt-0.5 text-xs text-muted-foreground">输入注册邮箱，我们将向您发送 6 位重置验证码</p>
    </div>

    <div v-if="appStore.publicSettingsLoaded && !appStore.publicSettings.password_reset_enabled" class="space-y-4 py-2 text-center">
      <p class="rounded-control border border-border bg-muted/45 px-4 py-3 text-xs leading-relaxed text-muted-foreground">
        当前站点未开启自助密码找回功能，请联系站点管理员协助重置密码。
      </p>
      <p v-if="appStore.publicSettings.contact_info" class="text-xs text-foreground">
        联系方式：{{ appStore.publicSettings.contact_info }}
      </p>
      <RouterLink to="/login" draggable="false" class="btn-secondary inline-flex h-10 w-full items-center justify-center">
        返回登录
      </RouterLink>
    </div>

    <form v-else class="space-y-4" @submit.prevent="handleSubmit">
      <div>
        <label class="input-label" for="fp-email">邮箱地址</label>
        <input id="fp-email" v-model.trim="email" type="email" required placeholder="you@example.com" class="input h-11 sm:h-10" />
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
        {{ submitting ? '发送中...' : '发送重置验证码' }}
      </button>
    </form>

    <template #footer>
      记起密码了？
      <RouterLink to="/login" draggable="false" class="font-medium text-primary hover:underline">
        返回登录
      </RouterLink>
    </template>
  </AuthLayout>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { authApi } from '@/api/auth'
import TurnstileWidget from '@/components/common/TurnstileWidget.vue'
import AuthLayout from '@/components/layout/AuthLayout.vue'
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
  if (appStore.publicSettings.turnstile_enabled && !turnstileToken.value) {
    errorMsg.value = '请先完成人机验证'
    return
  }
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
