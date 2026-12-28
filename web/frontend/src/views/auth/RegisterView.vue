<template>
  <AuthLayout>
    <!-- Closed registration notice -->
    <div v-if="appStore.publicSettingsLoaded && !appStore.publicSettings.registration_enabled" class="py-4 text-center">
      <div class="mx-auto mb-4 flex h-12 w-12 items-center justify-center rounded-2xl bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-300">
        <Icon name="lock" size="lg" />
      </div>
      <h2 class="text-lg font-bold text-gray-900 dark:text-white">暂未开放公开注册</h2>
      <p class="mt-2 text-sm text-gray-500 dark:text-dark-400">
        管理员已关闭自助注册功能。请联系管理员创建账号，或返回登录页使用已有账号登录。
      </p>
      <RouterLink to="/login" class="btn-primary mt-6 w-full py-2.5">返回登录</RouterLink>
    </div>

    <template v-else>
      <div class="mb-5">
        <h2 class="text-xl font-bold text-gray-900 dark:text-white">创建账号</h2>
        <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">注册后即可在控制台创建专属 API Key</p>
      </div>

      <form class="space-y-4" @submit.prevent="handleSubmit">
        <div>
          <label class="input-label" for="reg-email">邮箱地址</label>
          <input
            id="reg-email"
            v-model.trim="form.email"
            type="email"
            required
            placeholder="you@example.com"
            class="input"
          />
          <p
            v-if="appStore.publicSettings.registration_email_suffix_whitelist?.length"
            class="mt-1 text-[11px] text-gray-500 dark:text-dark-400"
          >
            仅支持邮箱后缀：{{ appStore.publicSettings.registration_email_suffix_whitelist.join('、') }}
          </p>
        </div>

        <div v-if="appStore.publicSettings.email_verify_enabled">
          <label class="input-label" for="reg-code">邮箱验证码</label>
          <div class="flex gap-2">
            <input
              id="reg-code"
              v-model.trim="form.verify_code"
              type="text"
              required
              maxlength="6"
              placeholder="6 位数字验证码"
              class="input font-mono"
            />
            <button
              type="button"
              class="btn-secondary shrink-0 whitespace-nowrap"
              :disabled="sendingCode || countdown > 0 || !form.email"
              @click="handleSendCode"
            >
              {{ countdown > 0 ? `${countdown}s` : sendingCode ? '发送中...' : '发送验证码' }}
            </button>
          </div>
        </div>

        <div>
          <label class="input-label" for="reg-username">昵称（可选）</label>
          <input id="reg-username" v-model.trim="form.username" type="text" placeholder="默认使用邮箱前缀" class="input" />
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label class="input-label" for="reg-pass">密码</label>
            <input
              id="reg-pass"
              v-model="form.password"
              type="password"
              required
              minlength="6"
              placeholder="至少 6 位"
              class="input"
            />
          </div>
          <div>
            <label class="input-label" for="reg-confirm">确认密码</label>
            <input
              id="reg-confirm"
              v-model="form.confirmPassword"
              type="password"
              required
              minlength="6"
              placeholder="再次输入密码"
              class="input"
            />
          </div>
        </div>

        <div v-if="appStore.publicSettings.invitation_code_enabled">
          <label class="input-label" for="reg-invite">邀请码（必填）</label>
          <input
            id="reg-invite"
            v-model.trim="form.invitation_code"
            type="text"
            required
            placeholder="例如 INV-XXXXXX"
            class="input font-mono uppercase"
          />
          <p v-if="inviteStatus" class="mt-1 text-xs" :class="inviteValid ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-500'">
            {{ inviteStatus }}
          </p>
        </div>

        <div v-if="appStore.publicSettings.promo_code_enabled">
          <label class="input-label" for="reg-promo">优惠码（可选）</label>
          <input
            id="reg-promo"
            v-model.trim="form.promo_code"
            type="text"
            placeholder="输入优惠码领取注册赠送余额"
            class="input font-mono uppercase"
          />
          <p v-if="promoStatus" class="mt-1 text-xs" :class="promoBonus !== null ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-500'">
            {{ promoStatus }}
          </p>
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
          {{ submitting ? '注册中...' : '完成注册' }}
        </button>
      </form>
    </template>

    <template #footer>
      已有账号？
      <RouterLink to="/login" class="font-semibold text-primary-600 hover:text-primary-500 dark:text-primary-400">
        返回登录
      </RouterLink>
    </template>
  </AuthLayout>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import TurnstileWidget from '@/components/common/TurnstileWidget.vue'
import { authApi } from '@/api/auth'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useToastStore } from '@/stores/toast'

const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()
const toast = useToastStore()

const form = reactive({
  email: '',
  username: '',
  password: '',
  confirmPassword: '',
  verify_code: '',
  invitation_code: '',
  promo_code: '',
})

const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null)
const turnstileToken = ref('')
const submitting = ref(false)
const sendingCode = ref(false)
const countdown = ref(0)
const errorMsg = ref('')

const inviteValid = ref(false)
const inviteStatus = ref('')
const promoBonus = ref<number | null>(null)
const promoStatus = ref('')

let timer: ReturnType<typeof setInterval> | null = null
let inviteDebounce: ReturnType<typeof setTimeout> | null = null
let promoDebounce: ReturnType<typeof setTimeout> | null = null

onMounted(() => {
  void appStore.fetchPublicSettings(true)
})

onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
  if (inviteDebounce) clearTimeout(inviteDebounce)
  if (promoDebounce) clearTimeout(promoDebounce)
})

watch(
  () => form.invitation_code,
  (val) => {
    inviteValid.value = false
    inviteStatus.value = ''
    if (inviteDebounce) clearTimeout(inviteDebounce)
    const code = val.trim()
    if (!code || !appStore.publicSettings.invitation_code_enabled) return
    inviteDebounce = setTimeout(async () => {
      try {
        await authApi.validateInvitationCode(code)
        inviteValid.value = true
        inviteStatus.value = '邀请码有效'
      } catch (err) {
        inviteValid.value = false
        inviteStatus.value = err instanceof Error ? err.message : '邀请码无效'
      }
    }, 400)
  },
)

watch(
  () => form.promo_code,
  (val) => {
    promoBonus.value = null
    promoStatus.value = ''
    if (promoDebounce) clearTimeout(promoDebounce)
    const code = val.trim()
    if (!code || !appStore.publicSettings.promo_code_enabled) return
    promoDebounce = setTimeout(async () => {
      try {
        const res = await authApi.validatePromoCode(code)
        promoBonus.value = res.bonus_amount
        promoStatus.value = `优惠码有效：注册额外赠送 $${res.bonus_amount.toFixed(2)}`
      } catch (err) {
        promoBonus.value = null
        promoStatus.value = err instanceof Error ? err.message : '优惠码无效'
      }
    }, 400)
  },
)

async function handleSendCode() {
  if (!form.email) return
  sendingCode.value = true
  errorMsg.value = ''
  try {
    const res = await authApi.sendVerifyCode({
      email: form.email,
      purpose: 'register',
      turnstile_token: turnstileToken.value || undefined,
    })
    toast.success('验证码已发送，请查收邮箱')
    countdown.value = res.countdown || 60
    if (timer) clearInterval(timer)
    timer = setInterval(() => {
      countdown.value -= 1
      if (countdown.value <= 0 && timer) {
        clearInterval(timer)
        timer = null
      }
    }, 1000)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '验证码发送失败'
  } finally {
    sendingCode.value = false
    // Turnstile token 为一次性凭证，发送验证码消耗后必须重置，避免提交注册时复用失效 token。
    if (appStore.publicSettings.turnstile_enabled) {
      turnstileToken.value = ''
      turnstileRef.value?.reset()
    }
  }
}

async function handleSubmit() {
  errorMsg.value = ''
  if (form.password !== form.confirmPassword) {
    errorMsg.value = '两次输入的密码不一致'
    return
  }
  if (appStore.publicSettings.turnstile_enabled && !turnstileToken.value) {
    errorMsg.value = '请先完成人机验证'
    return
  }
  submitting.value = true
  try {
    await authStore.register({
      email: form.email,
      username: form.username || undefined,
      password: form.password,
      verify_code: form.verify_code || undefined,
      invitation_code: form.invitation_code || undefined,
      promo_code: form.promo_code || undefined,
      turnstile_token: turnstileToken.value || undefined,
    })
    toast.success('注册成功，已自动登录')
    void router.replace('/dashboard')
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '注册失败'
    if (appStore.publicSettings.turnstile_enabled) {
      turnstileToken.value = ''
      turnstileRef.value?.reset()
    }
  } finally {
    submitting.value = false
  }
}
</script>
