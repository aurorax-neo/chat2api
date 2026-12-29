<template>
  <div class="space-y-5">
    <PageHeader
      title="我的订阅"
      description="查看已生效的分组订阅与日 / 周 / 月窗口额度使用情况"
      :refreshing="loading"
      :show-refresh="true"
      @refresh="load"
    >
      <template #actions>
        <RouterLink to="/redeem" draggable="false" class="btn-primary h-9 px-3.5 text-xs">
          <Icon name="gift" size="xs" /> 使用订阅兑换码
        </RouterLink>
      </template>
    </PageHeader>

    <div v-if="loading && items.length === 0" class="card p-10 text-center text-xs text-muted-foreground">加载中...</div>
    <div v-else-if="items.length === 0" class="card p-8">
      <div class="rounded-card border border-dashed border-border py-10 text-center">
        <p class="text-sm font-medium text-foreground">暂无分组订阅记录</p>
        <p class="mt-1 text-xs text-muted-foreground">您可以通过管理员分配或使用订阅兑换码激活专属分组订阅</p>
      </div>
    </div>
    <div v-else class="grid grid-cols-1 gap-4 md:grid-cols-2">
      <div v-for="entry in items" :key="entry.subscription.id" class="card space-y-4 p-5">
        <div class="flex items-start justify-between gap-3">
          <div>
            <div class="text-base font-semibold text-foreground">
              {{ entry.subscription.group_name || `分组 #${entry.subscription.group_id}` }}
            </div>
            <div class="num mt-0.5 text-xs text-muted-foreground">
              有效期至：{{ formatDateTime(entry.subscription.expires_at) }}
            </div>
          </div>
          <StatusBadge :status="entry.subscription.status" />
        </div>

        <div class="space-y-3 text-xs">
          <div
            v-for="win in windowsFor(entry)"
            :key="win.label"
            class="space-y-1.5 rounded-control border border-border/70 bg-muted/25 p-3"
          >
            <div class="flex items-center justify-between gap-2">
              <span class="font-medium text-muted-foreground">{{ win.label }}</span>
              <span class="num font-mono text-foreground">
                {{ formatUSD(win.used) }}
                <span class="text-muted-foreground">
                  / {{ win.hasLimit ? formatUSD(win.limit) : '不限额度' }}
                </span>
              </span>
            </div>
            <!-- Only render a progress bar when a positive numeric cap exists -->
            <div v-if="win.hasLimit" class="h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <div
                class="h-full rounded-full transition-all"
                :class="win.pct >= 90 ? 'bg-destructive' : 'bg-primary'"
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
import { userApi } from '@/api/user'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
import { useToastStore } from '@/stores/toast'
import type { SubscriptionSummaryItem } from '@/types/api'
import { formatDateTime, formatUSD } from '@/utils/format'

const toast = useToastStore()
const loading = ref(false)
const items = ref<SubscriptionSummaryItem[]>([])

function windowsFor(item: SubscriptionSummaryItem) {
  const s = item.subscription
  const build = (label: string, used: number, limit: number | null) => {
    const hasLimit = limit != null && limit > 0
    return {
      label,
      used,
      limit,
      hasLimit,
      pct: hasLimit ? Math.min(100, (used / limit) * 100) : 0,
    }
  }
  return [
    build('今日用量', s.daily_usage_usd, item.daily_limit_usd),
    build('本周用量', s.weekly_usage_usd, item.weekly_limit_usd),
    build('本月用量', s.monthly_usage_usd, item.monthly_limit_usd),
  ]
}

async function load() {
  loading.value = true
  try {
    items.value = await userApi.getSubscriptionSummary()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载订阅信息失败')
  } finally {
    loading.value = false
  }
}

onMounted(() => void load())
</script>
