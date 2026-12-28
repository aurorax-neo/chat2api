<template>
  <div class="space-y-5">
    <div class="flex items-center justify-between">
      <div>
        <h1 class="text-xl font-bold text-gray-900 dark:text-white">我的订阅</h1>
        <p class="mt-0.5 text-sm text-gray-500 dark:text-dark-400">查看已生效的分组订阅与日 / 周 / 月窗口额度进度</p>
      </div>
      <RouterLink to="/redeem" class="btn-primary btn-sm">
        <Icon name="gift" size="xs" /> 使用订阅兑换码
      </RouterLink>
    </div>

    <div v-if="loading" class="card p-10 text-center text-sm text-gray-400">加载中...</div>
    <div v-else-if="items.length === 0" class="card p-10 text-center">
      <p class="text-sm text-gray-500 dark:text-dark-400">暂无分组订阅记录</p>
      <p class="mt-1 text-xs text-gray-400 dark:text-dark-500">您可以通过管理员分配或使用订阅兑换码激活专属分组订阅</p>
    </div>
    <div v-else class="grid grid-cols-1 gap-4 md:grid-cols-2">
      <div v-for="entry in items" :key="entry.subscription.id" class="card space-y-4 p-5">
        <div class="flex items-start justify-between">
          <div>
            <div class="text-base font-semibold text-gray-900 dark:text-white">
              {{ entry.subscription.group_name || `分组 #${entry.subscription.group_id}` }}
            </div>
            <div class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
              有效期至：{{ formatDateTime(entry.subscription.expires_at) }}
            </div>
          </div>
          <StatusBadge :status="entry.subscription.status" />
        </div>

        <div class="space-y-3 text-xs">
          <div v-for="win in windowsFor(entry)" :key="win.label" class="space-y-1">
            <div class="flex justify-between text-gray-600 dark:text-dark-300">
              <span>{{ win.label }}</span>
              <span class="font-mono">
                {{ formatUSD(win.used) }} / {{ win.limit ? formatUSD(win.limit) : '不限' }}
              </span>
            </div>
            <div class="h-2 w-full overflow-hidden rounded-full bg-gray-100 dark:bg-dark-800">
              <div
                class="h-full rounded-full transition-all"
                :class="win.pct >= 90 ? 'bg-rose-500' : 'bg-primary-500'"
                :style="{ width: `${win.pct}%` }"
              />
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import { userApi } from '@/api/user'
import type { SubscriptionSummaryItem } from '@/types/api'
import { formatDateTime, formatUSD } from '@/utils/format'

const loading = ref(false)
const items = ref<SubscriptionSummaryItem[]>([])

function windowsFor(item: SubscriptionSummaryItem) {
  const s = item.subscription
  return [
    {
      label: '今日用量',
      used: s.daily_usage_usd,
      limit: item.daily_limit_usd,
      pct: item.daily_limit_usd ? Math.min(100, (s.daily_usage_usd / item.daily_limit_usd) * 100) : 0,
    },
    {
      label: '本周用量',
      used: s.weekly_usage_usd,
      limit: item.weekly_limit_usd,
      pct: item.weekly_limit_usd ? Math.min(100, (s.weekly_usage_usd / item.weekly_limit_usd) * 100) : 0,
    },
    {
      label: '本月用量',
      used: s.monthly_usage_usd,
      limit: item.monthly_limit_usd,
      pct: item.monthly_limit_usd ? Math.min(100, (s.monthly_usage_usd / item.monthly_limit_usd) * 100) : 0,
    },
  ]
}

onMounted(async () => {
  loading.value = true
  try {
    items.value = await userApi.getSubscriptionSummary()
  } finally {
    loading.value = false
  }
})
</script>
