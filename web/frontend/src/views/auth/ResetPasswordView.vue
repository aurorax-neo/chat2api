<template>
  <AuthLayout>
    <div class="mb-6">
      <h2 class="text-xl font-bold text-gray-900 dark:text-white">重置密码</h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">输入收到的 6 位邮箱验证码并设置新密码</p>
    </div>

    <form class="space-y-4" @submit.prevent="handleSubmit">
      <div>
        <label class="input-label" for="rp-email">邮箱地址</label>
        <input id="rp-email" v-model.trim="form.email" type="email" required class="input" />
      </div>
      <div>
        <label class="input-label" for="rp-code">验证码</label>
        <input id="rp-code" v-model.trim="form.verify_code" type="text" required maxlength="6" placeholder="6 位数字验证码" class="input font-mono" />
      </div>
      <div>
        <label class="input-label" for="rp-pass">新密码</label>
        <input id="rp-pass" v-model="form.new_password" type="password" required minlength="6" placeholder="至少 6 位" class="input" />
      </div>
      <div>
        <label class="input-label" for="rp-confirm">确认新密码</label>
        <input id="rp-confirm" v-model="form.confirmPassword" type="password" required minlength="6" placeholder="再次输入新密码" class="input" />
      </div>

      <p v-if="errorMsg" class="rounded-xl bg-rose-50 px-3.5 py-2.5 text-xs font-medium text-rose-600 dark:bg-rose-500/15 dark:text-rose-300">
        {{ errorMsg }}
      </p>

      <button type="submit" class="btn-primary w-full py-2.5" :disabled="submitting">
        {{ submitting ? '提交中...' : '重置密码' }}
      </button>
    </form>

    <template #footer>
      <RouterLink to="/login" class="font-semibold text-primary-600 hover:text-primary-500 dark:text-primary-400">
        返回登录
      </RouterLink>
    </template>
  </AuthLayout>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import { authApi } from '@/api/auth'
import { useToastStore } from '@/stores/toast'

const route = useRoute()
const router = useRouter()
const toast = useToastStore()

const form = reactive({
  email: typeof route.query.email === 'string' ? route.query.email : '',
  verify_code: '',
  new_password: '',
  confirmPassword: '',
})
const submitting = ref(false)
const errorMsg = ref('')

async function handleSubmit() {
  errorMsg.value = ''
  if (form.new_password !== form.confirmPassword) {
    errorMsg.value = '两次输入的密码不一致'
    return
  }
  submitting.value = true
  try {
    await authApi.resetPassword({
      email: form.email,
      verify_code: form.verify_code,
      new_password: form.new_password,
    })
    toast.success('密码已重置，请使用新密码登录')
    void router.replace('/login')
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '重置失败'
  } finally {
    submitting.value = false
  }
}
</script>
