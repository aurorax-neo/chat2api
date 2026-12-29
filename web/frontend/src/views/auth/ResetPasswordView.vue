<template>
  <AuthLayout>
    <div class="mb-5">
      <h2 class="text-lg font-semibold text-foreground">重置密码</h2>
      <p class="mt-0.5 text-xs text-muted-foreground">输入收到的 6 位邮箱验证码并设置新密码</p>
    </div>

    <div v-if="appStore.publicSettingsLoaded && !appStore.publicSettings.password_reset_enabled" class="space-y-4 py-2 text-center">
      <p class="rounded-control border border-border bg-muted/45 px-4 py-3 text-xs leading-relaxed text-muted-foreground">
        当前站点未开启自助密码重置功能，请联系站点管理员协助处理。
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
        <label class="input-label" for="rp-email">邮箱地址</label>
        <input id="rp-email" v-model.trim="form.email" type="email" required class="input h-11 sm:h-10" />
      </div>
      <div>
        <label class="input-label" for="rp-code">验证码</label>
        <input id="rp-code" v-model.trim="form.verify_code" type="text" required maxlength="6" placeholder="6 位数字验证码" class="input h-11 font-mono sm:h-10" />
      </div>
      <div>
        <label class="input-label" for="rp-pass">新密码</label>
        <input id="rp-pass" v-model="form.new_password" type="password" required minlength="6" placeholder="至少 6 位" class="input h-11 sm:h-10" />
      </div>
      <div>
        <label class="input-label" for="rp-confirm">确认新密码</label>
        <input id="rp-confirm" v-model="form.confirmPassword" type="password" required minlength="6" placeholder="再次输入新密码" class="input h-11 sm:h-10" />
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
        {{ submitting ? '提交中...' : '重置密码' }}
      </button>
    </form>

    <template #footer>
      <RouterLink to="/login" draggable="false" class="font-medium text-primary hover:underline">
        返回登录
      </RouterLink>
    </template>
  </AuthLayout>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { authApi } from '@/api/auth'
import TurnstileWidget from '@/components/common/TurnstileWidget.vue'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import { useAppStore } from '@/stores/app'
import { useToastStore } from '@/stores/toast'

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const toast = useToastStore()

const form = reactive({
  email: typeof route.query.email === 'string' ? route.query.email : '',
  verify_code: '',
  new_password: '',
  confirmPassword: '',
})
const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null)
const turnstileToken = ref('')
const submitting = ref(false)
const errorMsg = ref('')

async function handleSubmit() {
  errorMsg.value = ''
  if (form.new_password !== form.confirmPassword) {
    errorMsg.value = '两次输入的密码不一致'
    return
  }
  if (appStore.publicSettings.turnstile_enabled && !turnstileToken.value) {
    errorMsg.value = '请先完成人机验证'
    return
  }
  submitting.value = true
  try {
    await authApi.resetPassword({
      email: form.email,
      verify_code: form.verify_code,
      new_password: form.new_password,
      turnstile_token: turnstileToken.value || undefined,
    })
    toast.success('密码已重置，请使用新密码登录')
    void router.replace('/login')
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '重置失败'
    if (appStore.publicSettings.turnstile_enabled) {
      turnstileToken.value = ''
      turnstileRef.value?.reset()
    }
  } finally {
    submitting.value = false
  }
}
</script>
