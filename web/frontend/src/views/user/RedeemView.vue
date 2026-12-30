<template>
  <div class="space-y-5">
    <PageHeader
      title="卡密兑换"
      description="支持余额充值码、并发提升码与分组订阅码，兑换后实时生效"
    />

    <div class="grid grid-cols-1 items-start gap-5 xl:grid-cols-3">
      <div class="card space-y-4 p-6">
        <div class="border-b border-border pb-3">
          <h2 class="text-sm font-semibold text-foreground">输入兑换码</h2>
          <p class="mt-0.5 text-xs text-muted-foreground">单次有效，兑换成功后立即更新账户余额或权益</p>
        </div>
        <form class="space-y-4" @submit.prevent="handleRedeem">
          <div>
            <label class="input-label">兑换码</label>
            <input
              v-model.trim="code"
              type="text"
              required
              placeholder="例如：RC-XXXXXXXX"
              class="input font-mono uppercase"
            />
          </div>
          <div class="flex justify-end">
            <button type="submit" class="btn-primary btn-sm" :disabled="submitting">
              <Icon name="gift" size="xs" /> {{ submitting ? '兑换中...' : '立即兑换' }}
            </button>
          </div>
        </form>
      </div>

      <div class="card overflow-hidden xl:col-span-2">
        <div class="border-b border-border px-5 py-3.5 text-sm font-semibold text-foreground">
          历史兑换记录
        </div>
        <div class="overflow-x-auto">
          <table class="min-w-full text-sm">
            <thead class="table-head">
              <tr>
                <th class="px-5 py-3">兑换码</th>
                <th class="px-4 py-3">类型</th>
                <th class="px-4 py-3">面值 / 权益</th>
                <th class="px-4 py-3">兑换时间</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="history.length === 0">
                <td colspan="4" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无兑换记录</td>
              </tr>
              <tr v-for="rc in history" :key="rc.id" class="table-row">
                <td class="px-5 py-3 font-mono text-xs font-semibold text-foreground">{{ rc.code }}</td>
                <td class="px-4 py-3 text-xs text-muted-foreground">{{ typeLabel(rc.type) }}</td>
                <td class="num px-4 py-3 font-mono text-xs font-medium text-primary">
                  <span v-if="rc.type === 'balance'">{{ formatUSD(rc.value) }}</span>
                  <span v-else-if="rc.type === 'concurrency'">+{{ rc.value }} 并发</span>
                  <span v-else-if="rc.type === 'subscription'">{{ rc.group_name || `#${rc.group_id}` }} · {{ rc.validity_days }}天</span>
                  <span v-else>{{ rc.value }}</span>
                </td>
                <td class="num whitespace-nowrap px-4 py-3 text-xs text-muted-foreground">{{ formatDateTime(rc.used_at) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { userApi } from '@/api/user'
import Icon from '@/components/icons/Icon.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
import { useAuthStore } from '@/stores/auth'
import { useToastStore } from '@/stores/toast'
import type { RedeemCode } from '@/types/api'
import { formatDateTime, formatUSD } from '@/utils/format'

const authStore = useAuthStore()
const toast = useToastStore()

const code = ref('')
const submitting = ref(false)
const history = ref<RedeemCode[]>([])

function typeLabel(t: string): string {
  const map: Record<string, string> = {
    balance: '余额充值',
    concurrency: '并发提升',
    subscription: '分组订阅',
    invitation: '邀请码',
  }
  return map[t] || t
}

async function loadHistory() {
  try {
    history.value = await userApi.listRedeemHistory()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载兑换历史失败')
  }
}

async function handleRedeem() {
  if (!code.value) return
  submitting.value = true
  try {
    const res = await userApi.redeem(code.value)
    toast.success(res.message || '兑换成功')
    code.value = ''
    await Promise.all([loadHistory(), authStore.refreshUser()])
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '兑换失败')
  } finally {
    submitting.value = false
  }
}

onMounted(() => void loadHistory())
</script>
