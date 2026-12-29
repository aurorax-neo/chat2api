<template>
  <AuthLayout>
    <div v-if="appStore.publicSettingsLoaded && !appStore.publicSettings.registration_enabled" class="py-3 text-center">
      <div class="mx-auto mb-3.5 flex h-11 w-11 items-center justify-center rounded-card border border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400">
        <Icon name="lock" size="md" />
      </div>
      <h2 class="text-base font-semibold text-foreground">暂未开放公开注册</h2>
      <p class="mt-1.5 text-xs leading-relaxed text-muted-foreground">
        管理员已关闭自助注册功能，请联系管理员开通账号后登录。
      </p>
      <RouterLink to="/login" draggable="false" class="btn-primary mt-5 h-11 w-full sm:h-10">
        返回登录
      </RouterLink>
    </div>

    <template v-else>
      <div class="mb-5">
        <h2 class="text-lg font-semibold text-foreground">创建账号</h2>
        <p class="mt-0.5 text-xs text-muted-foreground">注册后即可在控制台创建专属 API Key</p>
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
            class="input h-11 sm:h-10"
          />
          <p
            v-if="appStore.publicSettings.registration_email_suffix_whitelist?.length"
            class="mt-1 text-[11px] text-muted-foreground"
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
              class="input h-11 font-mono sm:h-10"
            />
            <button
              type="button"
              class="btn-secondary h-11 shrink-0 whitespace-nowrap sm:h-10"
              :disabled="sendingCode || countdown > 0 || !form.email"
              @click="handleSendCode"
            >
              {{ countdown > 0 ? `${countdown}s` : sendingCode ? '发送中...' : '发送验证码' }}
            </button>
          </div>
        </div>

        <div>
          <label class="input-label" for="reg-username">昵称（可选）</label>
          <input id="reg-username" v-model.trim="form.username" type="text" placeholder="默认使用邮箱前缀" class="input h-11 sm:h-10" />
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
              class="input h-11 sm:h-10"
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
              class="input h-11 sm:h-10"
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
            class="input h-11 font-mono uppercase sm:h-10"
          />
          <p v-if="inviteStatus" class="mt-1 text-xs" :class="inviteValid ? 'text-emerald-600 dark:text-emerald-400' : 'text-destructive'">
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
            class="input h-11 font-mono uppercase sm:h-10"
          />
          <p v-if="promoStatus" class="mt-1 text-xs" :class="promoBonus !== null ? 'text-emerald-600 dark:text-emerald-400' : 'text-destructive'">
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

        <p
          v-if="errorMsg"
          class="rounded-control border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs font-medium text-destructive"
        >
          {{ errorMsg }}
        </p>

        <button type="submit" class="btn-primary h-11 w-full sm:h-10" :disabled="submitting">
          {{ submitting ? '注册中...' : '完成注册' }}
        </button>
      </form>
    </template>

    <template #footer>
      已有账号？
      <RouterLink to="/login" draggable="false" class="font-medium text-primary hover:underline">
        返回登录
      </RouterLink>
    </template>
  </AuthLayout>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { authApi } from '@/api/auth'
import TurnstileWidget from '@/components/common/TurnstileWidget.vue'
import Icon from '@/components/icons/Icon.vue'
import AuthLayout from '@/components/layout/AuthLayout.vue'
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

let inviteSeq = 0
let promoSeq = 0

watch(
  () => form.invitation_code,
  (val) => {
    inviteValid.value = false
    inviteStatus.value = ''
    if (inviteDebounce) clearTimeout(inviteDebounce)
    const seq = ++inviteSeq
    const code = val.trim()
    if (!code || !appStore.publicSettings.invitation_code_enabled) return
    inviteDebounce = setTimeout(async () => {
      try {
        await authApi.validateInvitationCode(code)
        if (seq !== inviteSeq) return
        inviteValid.value = true
        inviteStatus.value = '邀请码有效'
      } catch (err) {
        if (seq !== inviteSeq) return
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
    const seq = ++promoSeq
    const code = val.trim()
    if (!code || !appStore.publicSettings.promo_code_enabled) return
    promoDebounce = setTimeout(async () => {
      try {
        const res = await authApi.validatePromoCode(code)
        if (seq !== promoSeq) return
        promoBonus.value = res.bonus_amount
        promoStatus.value = `优惠码有效：注册额外赠送 $${res.bonus_amount.toFixed(2)}`
      } catch (err) {
        if (seq !== promoSeq) return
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
