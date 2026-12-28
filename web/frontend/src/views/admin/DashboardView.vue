<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-xl font-bold text-gray-900 dark:text-white">管理仪表盘</h1>
        <p class="mt-0.5 text-sm text-gray-500 dark:text-dark-400">全站账号池实时状态、资源总览与用量分析</p>
      </div>
      <div class="flex items-center gap-2">
        <span
          v-if="realtime"
          class="inline-flex items-center gap-1.5 rounded-xl border border-emerald-200 bg-emerald-50 px-3 py-1.5 text-xs font-medium text-emerald-700 dark:border-emerald-500/30 dark:bg-emerald-500/15 dark:text-emerald-300"
        >
          <span class="h-2 w-2 animate-pulse rounded-full bg-emerald-500" />
          可用账号池 {{ realtime.pool_available }}/{{ realtime.pool_total }} · 在途请求 {{ realtime.in_flight_requests }}
        </span>
        <button type="button" class="btn-secondary btn-sm" :disabled="loading" @click="load">
          <Icon name="refresh" size="xs" /> 刷新
        </button>
      </div>
    </div>

    <!-- KPI Cards -->
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
      <RouterLink to="/admin/users" class="card p-5 transition-colors hover:border-primary-300 dark:hover:border-primary-500/40">
        <div class="flex items-center justify-between text-xs text-gray-500 dark:text-dark-400">
          <span>注册用户</span>
          <Icon name="users" size="sm" class="text-primary-500" />
        </div>
        <div class="mt-3 font-mono text-2xl font-bold text-gray-900 dark:text-white">
          {{ stats?.total_users ?? 0 }}
        </div>
        <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">
          活跃 {{ stats?.active_users ?? 0 }} · 有效订阅 {{ stats?.active_subscriptions ?? 0 }}
        </div>
      </RouterLink>

      <RouterLink to="/admin/accounts" class="card p-5 transition-colors hover:border-primary-300 dark:hover:border-primary-500/40">
        <div class="flex items-center justify-between text-xs text-gray-500 dark:text-dark-400">
          <span>上游账号池</span>
          <Icon name="server" size="sm" class="text-emerald-500" />
        </div>
        <div class="mt-3 font-mono text-2xl font-bold text-gray-900 dark:text-white">
          {{ stats?.active_accounts ?? 0 }}
          <span class="text-sm font-normal text-gray-400">/ {{ stats?.total_accounts ?? 0 }}</span>
        </div>
        <div class="mt-1 text-xs">
          <span class="text-rose-500">异常 {{ stats?.error_accounts ?? 0 }}</span>
          <span class="mx-1.5 text-gray-300 dark:text-dark-600">·</span>
          <span class="text-amber-500">限流 {{ stats?.rate_limited_accounts ?? 0 }}</span>
        </div>
      </RouterLink>

      <RouterLink to="/admin/proxies" class="card p-5 transition-colors hover:border-primary-300 dark:hover:border-primary-500/40">
        <div class="flex items-center justify-between text-xs text-gray-500 dark:text-dark-400">
          <span>代理 / 分组 / 密钥</span>
          <Icon name="globe" size="sm" class="text-sky-500" />
        </div>
        <div class="mt-3 font-mono text-2xl font-bold text-gray-900 dark:text-white">
          {{ stats?.active_proxies ?? 0 }}
          <span class="text-sm font-normal text-gray-400">/ {{ stats?.total_proxies ?? 0 }} 代理</span>
        </div>
        <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">
          {{ stats?.total_groups ?? 0 }} 分组 · {{ stats?.total_api_keys ?? 0 }} API Keys
        </div>
      </RouterLink>

      <RouterLink to="/admin/usage" class="card p-5 transition-colors hover:border-primary-300 dark:hover:border-primary-500/40">
        <div class="flex items-center justify-between text-xs text-gray-500 dark:text-dark-400">
          <span>今日 / 累计请求</span>
          <Icon name="bolt" size="sm" class="text-violet-500" />
        </div>
        <div class="mt-3 font-mono text-2xl font-bold text-gray-900 dark:text-white">
          {{ (stats?.today_requests ?? 0).toLocaleString() }}
          <span class="text-sm font-normal text-gray-400">/ {{ (stats?.total_requests ?? 0).toLocaleString() }}</span>
        </div>
        <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">
          今日 {{ formatTokens(stats?.today_tokens) }} · 累计 {{ formatUSD(stats?.total_cost_usd) }}
        </div>
      </RouterLink>
    </div>

    <!-- Trend + Leaderboards -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-3">
      <div class="card p-5 lg:col-span-2">
        <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 class="text-sm font-semibold text-gray-900 dark:text-white">全站 7 日用量趋势</h3>
            <p class="text-xs text-gray-500 dark:text-dark-400">总 Token：{{ formatTokens(stats?.total_tokens) }}</p>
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

      <div class="space-y-5">
        <div class="card p-5">
          <h3 class="mb-3 text-sm font-semibold text-gray-900 dark:text-white">热门模型（7日）</h3>
          <div v-if="models.length === 0" class="py-6 text-center text-xs text-gray-400">暂无数据</div>
          <div v-else class="space-y-2.5">
            <div v-for="m in models.slice(0, 6)" :key="m.model" class="flex items-center justify-between text-xs">
              <span class="truncate font-mono text-gray-800 dark:text-gray-200">{{ m.model }}</span>
              <span class="shrink-0 font-mono text-gray-500 dark:text-dark-400">
                {{ formatTokens(m.tokens) }} ({{ m.requests }})
              </span>
            </div>
          </div>
        </div>

        <div class="card p-5">
          <h3 class="mb-3 text-sm font-semibold text-gray-900 dark:text-white">分组消耗排行（7日）</h3>
          <div v-if="groups.length === 0" class="py-6 text-center text-xs text-gray-400">暂无数据</div>
          <div v-else class="space-y-2.5">
            <div v-for="g in groups.slice(0, 6)" :key="g.group_id" class="flex items-center justify-between text-xs">
              <span class="truncate font-medium text-gray-800 dark:text-gray-200">{{ g.group_name }}</span>
              <span class="shrink-0 font-mono text-primary-600 dark:text-primary-400">
                {{ formatTokens(g.tokens) }} · {{ formatUSD(g.cost_usd) }}
              </span>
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
import TrendChart from '@/components/common/TrendChart.vue'
import { adminApi } from '@/api/admin'
import type { AdminDashboardStats, AdminRealtimeStats, GroupStat, ModelStat, TrendPoint } from '@/types/api'
import { formatTokens, formatUSD } from '@/utils/format'

const loading = ref(false)
const stats = ref<AdminDashboardStats | null>(null)
const realtime = ref<AdminRealtimeStats | null>(null)
const trend = ref<TrendPoint[]>([])
const models = ref<ModelStat[]>([])
const groups = ref<GroupStat[]>([])
const metric = ref<'tokens' | 'requests' | 'cost_usd'>('tokens')

const metrics = [
  { key: 'tokens' as const, label: 'Tokens' },
  { key: 'requests' as const, label: '请求数' },
  { key: 'cost_usd' as const, label: '费用' },
]

async function load() {
  loading.value = true
  try {
    const [s, r, t, m, g] = await Promise.all([
      adminApi.getDashboardStats(),
      adminApi.getDashboardRealtime(),
      adminApi.getDashboardTrend(7),
      adminApi.getDashboardModels(7),
      adminApi.getDashboardGroups(7),
    ])
    stats.value = s
    realtime.value = r
    trend.value = t
    models.value = m
    groups.value = g
  } finally {
    loading.value = false
  }
}

onMounted(() => void load())
</script>
