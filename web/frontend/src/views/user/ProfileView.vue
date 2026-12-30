<template>
  <div class="space-y-5">
    <PageHeader title="个人设置" description="管理账户基本信息、登录密码与界面外观偏好">
      <template #actions>
        <RouterLink to="/theme" draggable="false" class="btn-secondary h-9 px-3 text-xs">
          <Icon name="palette" size="xs" /> 主题外观工坊
        </RouterLink>
      </template>
    </PageHeader>

    <div class="grid grid-cols-1 items-start gap-5 lg:grid-cols-2">
      <!-- Profile -->
      <section class="card space-y-5 p-6">
        <div class="border-b border-border pb-3">
          <h2 class="text-sm font-semibold text-foreground">基本信息</h2>
          <p class="mt-0.5 text-xs text-muted-foreground">查看账户角色与余额状态，并更新显示昵称</p>
        </div>

        <form class="space-y-4" @submit.prevent="saveProfile">
          <div>
            <label class="input-label">邮箱地址</label>
            <input :value="authStore.user?.email" type="email" disabled class="input" />
          </div>
          <div>
            <label class="input-label">昵称</label>
            <input v-model.trim="username" type="text" required class="input" />
          </div>
          <div class="grid grid-cols-2 gap-3 rounded-control border border-border bg-muted/35 p-3.5 text-xs">
            <div>
              <div class="text-muted-foreground">账户角色</div>
              <div class="mt-1 font-semibold text-foreground">
                {{ authStore.isAdmin ? '管理员 (admin)' : '普通用户 (user)' }}
              </div>
            </div>
            <div>
              <div class="text-muted-foreground">当前余额 / 并发</div>
              <div class="num mt-1 font-mono font-semibold text-primary">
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
      </section>

      <!-- Change password -->
      <section class="card space-y-5 p-6">
        <div class="border-b border-border pb-3">
          <h2 class="text-sm font-semibold text-foreground">修改密码</h2>
          <p class="mt-0.5 text-xs text-muted-foreground">修改成功后将立即吊销所有旧会话，需要重新登录</p>
        </div>

        <form class="space-y-4" @submit.prevent="changePass">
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
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { userApi } from '@/api/user'
import Icon from '@/components/icons/Icon.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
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
