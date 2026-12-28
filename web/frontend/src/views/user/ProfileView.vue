<template>
  <div class="grid grid-cols-1 items-stretch gap-6 lg:grid-cols-2">
    <!-- Profile -->
    <div class="card flex flex-col justify-between p-6">
      <h2 class="text-base font-semibold text-gray-900 dark:text-white">基本信息</h2>
      <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">查看您的账户状态并更新昵称</p>

      <form class="mt-5 space-y-4" @submit.prevent="saveProfile">
        <div>
          <label class="input-label">邮箱地址</label>
          <input :value="authStore.user?.email" type="email" disabled class="input" />
        </div>
        <div>
          <label class="input-label">昵称</label>
          <input v-model.trim="username" type="text" required class="input" />
        </div>
        <div class="grid grid-cols-2 gap-3 rounded-xl bg-gray-50 p-3.5 text-xs dark:bg-dark-800/60">
          <div>
            <div class="text-gray-400">账户角色</div>
            <div class="mt-1 font-semibold text-gray-800 dark:text-gray-200">
              {{ authStore.isAdmin ? '管理员 (admin)' : '普通用户 (user)' }}
            </div>
          </div>
          <div>
            <div class="text-gray-400">当前余额 / 并发</div>
            <div class="mt-1 font-mono font-semibold text-primary-600 dark:text-primary-400">
              {{ formatUSD(authStore.user?.balance) }} · {{ authStore.user?.concurrency ?? 0 }} 并发
            </div>
          </div>
        </div>
        <div class="flex justify-end pt-1">
          <button type="submit" class="btn-primary btn-sm" :disabled="savingProfile">
            {{ savingProfile ? '保存中...' : '保存资料' }}
          </button>
        </div>
      </form>
    </div>

    <!-- Change password -->
    <div class="card flex flex-col justify-between p-6">
      <h2 class="text-base font-semibold text-gray-900 dark:text-white">修改密码</h2>
      <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">修改成功后将立即吊销所有旧会话，需要重新登录</p>

      <form class="mt-5 space-y-4" @submit.prevent="changePass">
        <div>
          <label class="input-label">当前密码</label>
          <input v-model="passForm.old_password" type="password" required class="input" />
        </div>
        <div>
          <label class="input-label">新密码（至少 6 位）</label>
          <input v-model="passForm.new_password" type="password" required minlength="6" class="input" />
        </div>
        <div>
          <label class="input-label">确认新密码</label>
          <input v-model="passForm.confirm" type="password" required minlength="6" class="input" />
        </div>
        <div class="flex justify-end pt-1">
          <button type="submit" class="btn-primary btn-sm" :disabled="savingPass">
            {{ savingPass ? '提交中...' : '更新密码' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { userApi } from '@/api/user'
import { useAuthStore } from '@/stores/auth'
import { useToastStore } from '@/stores/toast'
import { formatUSD } from '@/utils/format'

const router = useRouter()
const authStore = useAuthStore()
const toast = useToastStore()

const username = ref('')
const savingProfile = ref(false)
const savingPass = ref(false)
const passForm = reactive({ old_password: '', new_password: '', confirm: '' })

onMounted(() => {
  username.value = authStore.user?.username || ''
})

async function saveProfile() {
  savingProfile.value = true
  try {
    const u = await userApi.updateProfile({ username: username.value })
    authStore.user = u
    toast.success('个人资料已更新')
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '更新失败')
  } finally {
    savingProfile.value = false
  }
}

async function changePass() {
  if (passForm.new_password !== passForm.confirm) {
    toast.warning('两次输入的新密码不一致')
    return
  }
  savingPass.value = true
  try {
    await userApi.changePassword({
      old_password: passForm.old_password,
      new_password: passForm.new_password,
    })
    toast.success('密码修改成功，请重新登录')
    await authStore.logout()
    void router.replace('/login')
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '修改失败')
  } finally {
    savingPass.value = false
  }
}
</script>
