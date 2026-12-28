<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-xl font-bold text-gray-900 dark:text-white">我的仪表盘</h1>
        <p class="mt-0.5 text-sm text-gray-500 dark:text-dark-400">查看账户余额、额度消耗与近 7 日调用趋势</p>
      </div>
      <div class="flex items-center gap-2">
        <RouterLink to="/keys" class="btn-primary btn-sm">
          <Icon name="key" size="xs" /> 管理 API Keys
        </RouterLink>
        <button type="button" class="btn-secondary btn-sm" :disabled="loading" @click="load">
          <Icon name="refresh" size="xs" /> 刷新
        </button>
      </div>
    </div>

    <!-- KPI Grid -->
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
      <div class="card p-5">
        <div class="flex items-center justify-between text-xs font-medium text-gray-500 dark:text-dark-400">
          <span>账户余额</span>
          <span class="rounded-lg bg-primary-50 p-1.5 text-primary-600 dark:bg-primary-500/15 dark:text-primary-400">
            <Icon name="creditCard" size="xs" />
          </span>
        </div>
        <div class="mt-3 font-mono text-2xl font-bold text-gray-900 dark:text-white">
          {{ formatUSD(stats?.balance) }}
        </div>
        <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">
          最大并发 {{ stats?.concurrency ?? 0 }} · 活跃订阅 {{ stats?.active_subscriptions ?? 0 }}
        </div>
      </div>

      <div class="card p-5">
        <div class="flex items-center justify-between text-xs font-medium text-gray-500 dark:text-dark-400">
          <span>今日请求 / Token</span>
          <span class="rounded-lg bg-emerald-50 p-1.5 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-400">
            <Icon name="bolt" size="xs" />
          </span>
        </div>
        <div class="mt-3 font-mono text-2xl font-bold text-gray-900 dark:text-white">
          {{ (stats?.today_requests ?? 0).toLocaleString() }}
        </div>
        <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">
          Tokens: {{ formatTokens(stats?.today_tokens) }} · 费用 {{ formatUSD(stats?.today_cost_usd) }}
        </div>
      </div>

      <div class="card p-5">
        <div class="flex items-center justify-between text-xs font-medium text-gray-500 dark:text-dark-400">
          <span>累计调用</span>
          <span class="rounded-lg bg-sky-50 p-1.5 text-sky-600 dark:bg-sky-500/15 dark:text-sky-400">
            <Icon name="activity" size="xs" />
          </span>
        </div>
        <div class="mt-3 font-mono text-2xl font-bold text-gray-900 dark:text-white">
          {{ (stats?.total_requests ?? 0).toLocaleString() }}
        </div>
        <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">
          累计 Token {{ formatTokens(stats?.total_tokens) }}
        </div>
      </div>

      <div class="card p-5">
        <div class="flex items-center justify-between text-xs font-medium text-gray-500 dark:text-dark-400">
          <span>API Keys</span>
          <span class="rounded-lg bg-violet-50 p-1.5 text-violet-600 dark:bg-violet-500/15 dark:text-violet-400">
            <Icon name="key" size="xs" />
          </span>
        </div>
        <div class="mt-3 font-mono text-2xl font-bold text-gray-900 dark:text-white">
          {{ stats?.api_key_count ?? 0 }}
        </div>
        <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">
          累计消耗 {{ formatUSD(stats?.total_cost_usd) }}
        </div>
      </div>
    </div>

    <!-- Chart + Model breakdown -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-3">
      <div class="card p-5 lg:col-span-2">
        <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 class="text-sm font-semibold text-gray-900 dark:text-white">近 7 天调用趋势</h3>
            <p class="text-xs text-gray-500 dark:text-dark-400">按日汇总 Tokens、请求数与费用</p>
          </div>
          <div class="inline-flex rounded-xl bg-gray-100 p-1 text-xs dark:bg-dark-800">
            <button
              v-for="m in metrics"
              :key="m.key"
              type="button"
              class="rounded-lg px-2.5 py-1 font-medium transition-colors"
              :class="metric === m.key ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500 dark:text-dark-400'"
              @click="metric = m.key"
            >
              {{ m.label }}
            </button>
          </div>
        </div>
        <TrendChart :points="trend" :metric="metric" />
      </div>

      <div class="card p-5">
        <h3 class="mb-4 text-sm font-semibold text-gray-900 dark:text-white">近 7 天模型分布</h3>
        <div v-if="models.length === 0" class="py-12 text-center text-xs text-gray-400 dark:text-dark-500">
          暂无调用数据
        </div>
        <div v-else class="space-y-3">
          <div v-for="m in models" :key="m.model" class="space-y-1">
            <div class="flex items-center justify-between text-xs">
              <span class="truncate font-mono font-medium text-gray-800 dark:text-gray-200">{{ m.model }}</span>
              <span class="shrink-0 text-gray-500 dark:text-dark-400">{{ formatTokens(m.tokens) }}</span>
            </div>
            <div class="h-1.5 w-full overflow-hidden rounded-full bg-gray-100 dark:bg-dark-800">
              <div
                class="h-full rounded-full bg-gradient-to-r from-primary-500 to-teal-400"
                :style="{ width: `${Math.max(4, (m.tokens / maxModelTokens) * 100)}%` }"
              />
            </div>
            <div class="flex justify-between text-[11px] text-gray-400 dark:text-dark-500">
              <span>{{ m.requests }} 次请求</span>
              <span>{{ formatUSD(m.cost_usd) }}</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import TrendChart from '@/components/common/TrendChart.vue'
import { userApi } from '@/api/user'
import type { ModelStat, TrendPoint, UserDashboardStats } from '@/types/api'
import { formatTokens, formatUSD } from '@/utils/format'

const loading = ref(false)
const stats = ref<UserDashboardStats | null>(null)
const trend = ref<TrendPoint[]>([])
const models = ref<ModelStat[]>([])
const metric = ref<'tokens' | 'requests' | 'cost_usd'>('tokens')

const metrics = [
  { key: 'tokens' as const, label: 'Tokens' },
  { key: 'requests' as const, label: '请求数' },
  { key: 'cost_usd' as const, label: '费用' },
]

const maxModelTokens = computed(() => Math.max(1, ...models.value.map((m) => m.tokens)))

async function load() {
  loading.value = true
  try {
    const [s, t, m] = await Promise.all([
      userApi.getDashboardStats(),
      userApi.getDashboardTrend(7),
      userApi.getDashboardModels(7),
    ])
    stats.value = s
    trend.value = t
    models.value = m
  } finally {
    loading.value = false
  }
}

onMounted(() => void load())
</script>
