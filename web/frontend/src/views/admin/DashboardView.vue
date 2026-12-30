<template>
  <div class="space-y-5">
    <PageHeader
      title="管理仪表盘"
      description="全站 ChatGPT 号池状态、24 小时网关可用性与多维消耗分析"
      :refreshing="loading"
      :show-refresh="true"
      @refresh="loadAll"
    >
      <template #title-adornment>
        <span
          v-if="realtime"
          class="num inline-flex items-center gap-1.5 rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:text-emerald-300"
        >
          <span class="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500" />
          可用号池 {{ realtime.pool_available }}/{{ realtime.pool_total }} · 在途 {{ realtime.in_flight_requests }}
        </span>
      </template>

      <template #actions>
        <SegmentedPillGroup
          v-model="days"
          :options="dayOptions"
          size="header"
          aria-label="统计周期"
        />
      </template>
    </PageHeader>

    <!-- Row 1: 4 Studio KPI Cards -->
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
      <KpiCard
        label="可用账号池"
        :value="`${healthyCount} / ${totalAccounts}`"
        icon="server"
        tone="emerald"
        to="/admin/accounts"
        :ring-percent="accountAvailabilityPct"
        :sub-items="[
          { label: '限流中', value: `${rateLimitedCount} 个`, tone: rateLimitedCount > 0 ? 'amber' : 'default' },
          { label: '异常 / 停用', value: `${errorCount} / ${inactiveCount}`, tone: errorCount > 0 ? 'destructive' : 'default' },
        ]"
      />

      <KpiCard
        label="今日请求"
        :value="(realtime?.today_requests ?? stats?.today_requests ?? 0).toLocaleString('en-US')"
        unit="次"
        icon="bolt"
        tone="primary"
        to="/admin/usage"
        :sparkline="requestSparkline"
        :sub-items="[
          { label: '累计请求', value: (stats?.total_requests ?? 0).toLocaleString('en-US') },
          { label: '24h 成功率', value: healthHasData ? `${(health?.success_rate ?? 100).toFixed(1)}%` : '--', tone: 'emerald' },
        ]"
      />

      <KpiCard
        label="今日 Token"
        :value="formatTokens(realtime?.today_tokens ?? stats?.today_tokens)"
        icon="chart"
        tone="sky"
        to="/admin/usage"
        :sparkline="tokenSparkline"
        :sub-items="[
          { label: '累计 Token', value: formatTokens(stats?.total_tokens) },
          { label: '今日 / 累计费用', value: `${formatUSD(realtime?.today_cost_usd ?? stats?.today_cost_usd)} / ${formatUSD(stats?.total_cost_usd)}` },
        ]"
      />

      <KpiCard
        label="平台资源"
        :value="stats?.total_users ?? 0"
        unit="用户"
        icon="users"
        tone="violet"
        to="/admin/users"
        :sub-items="[
          { label: '代理可用 / 总数', value: `${stats?.active_proxies ?? 0} / ${stats?.total_proxies ?? 0}` },
          { label: '分组 / Keys / 订阅', value: `${stats?.total_groups ?? 0} / ${stats?.total_api_keys ?? 0} / ${stats?.active_subscriptions ?? 0}` },
        ]"
      />
    </div>

    <!-- Row 2: 1.6fr Trend Card + 1fr Account Pool & Top Leaderboards -->
    <div class="grid grid-cols-1 gap-5 xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
      <!-- Primary Trend Card -->
      <section class="card flex flex-col justify-between p-5">
        <div>
          <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
            <div>
              <h3 class="text-sm font-semibold text-foreground">近 {{ days }} 日用量趋势</h3>
              <p class="mt-0.5 text-xs text-muted-foreground">按日统计全站 Tokens、请求量与账单费用</p>
            </div>
            <SegmentedPillGroup
              v-model="metric"
              :options="metricOptions"
              size="sm"
              aria-label="趋势指标"
            />
          </div>

          <!-- Summary Stats Strip -->
          <div class="mb-4 grid grid-cols-3 gap-2.5 rounded-control border border-border bg-muted/35 p-3">
            <div class="min-w-0">
              <div class="text-[11px] text-muted-foreground">周期总量</div>
              <div class="num mt-0.5 truncate text-sm font-semibold text-foreground">{{ trendSummary.total }}</div>
            </div>
            <div class="min-w-0 border-l border-border/70 pl-3">
              <div class="text-[11px] text-muted-foreground">日均</div>
              <div class="num mt-0.5 truncate text-sm font-semibold text-foreground">{{ trendSummary.avg }}</div>
            </div>
            <div class="min-w-0 border-l border-border/70 pl-3">
              <div class="text-[11px] text-muted-foreground">单日峰值</div>
              <div class="num mt-0.5 truncate text-sm font-semibold text-primary">{{ trendSummary.peak }}</div>
            </div>
          </div>
        </div>

        <TrendChart :points="trend" :metric="metric" />
      </section>

      <!-- Account Pool Mutual-Exclusion Health + Top 5 Leaderboard -->
      <section class="card flex flex-col justify-between gap-5 p-5">
        <!-- Pool Breakdown -->
        <div class="space-y-3">
          <div class="flex items-center justify-between gap-2">
            <div>
              <h3 class="text-sm font-semibold text-foreground">上游号池健康分布</h3>
              <p class="mt-0.5 text-[11px] text-muted-foreground">四态严格互斥统计（合计 {{ totalAccounts }} 个账号）</p>
            </div>
            <RouterLink to="/admin/accounts" draggable="false" class="btn-ghost btn-xs text-primary">
              管理账号
              <Icon name="arrowRight" size="xs" />
            </RouterLink>
          </div>

          <div class="flex h-2.5 w-full overflow-hidden rounded-full bg-muted">
            <div
              v-if="poolSegments.healthy > 0"
              class="h-full bg-emerald-500 transition-all"
              :style="{ width: `${poolSegments.healthy}%` }"
              title="健康可用"
            />
            <div
              v-if="poolSegments.rateLimited > 0"
              class="h-full bg-amber-500 transition-all"
              :style="{ width: `${poolSegments.rateLimited}%` }"
              title="限流冷却中"
            />
            <div
              v-if="poolSegments.error > 0"
              class="h-full bg-destructive transition-all"
              :style="{ width: `${poolSegments.error}%` }"
              title="异常不可用"
            />
            <div
              v-if="poolSegments.inactive > 0"
              class="h-full bg-muted-foreground/40 transition-all"
              :style="{ width: `${poolSegments.inactive}%` }"
              title="停用/未启用调度"
            />
          </div>

          <div class="grid grid-cols-2 gap-2 text-xs sm:grid-cols-4">
            <RouterLink
              to="/admin/accounts"
              draggable="false"
              class="rounded-control border border-border/70 bg-muted/30 px-2.5 py-2 transition-colors hover:border-ring/50"
            >
              <div class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                <span class="h-2 w-2 rounded-full bg-emerald-500" /> 健康
              </div>
              <div class="num mt-1 text-sm font-semibold text-foreground">{{ healthyCount }}</div>
            </RouterLink>
            <RouterLink
              to="/admin/accounts"
              draggable="false"
              class="rounded-control border border-border/70 bg-muted/30 px-2.5 py-2 transition-colors hover:border-ring/50"
            >
              <div class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                <span class="h-2 w-2 rounded-full bg-amber-500" /> 限流
              </div>
              <div class="num mt-1 text-sm font-semibold text-foreground">{{ rateLimitedCount }}</div>
            </RouterLink>
            <RouterLink
              to="/admin/accounts"
              draggable="false"
              class="rounded-control border border-border/70 bg-muted/30 px-2.5 py-2 transition-colors hover:border-ring/50"
            >
              <div class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                <span class="h-2 w-2 rounded-full bg-destructive" /> 异常
              </div>
              <div class="num mt-1 text-sm font-semibold text-foreground">{{ errorCount }}</div>
            </RouterLink>
            <RouterLink
              to="/admin/accounts"
              draggable="false"
              class="rounded-control border border-border/70 bg-muted/30 px-2.5 py-2 transition-colors hover:border-ring/50"
            >
              <div class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                <span class="h-2 w-2 rounded-full bg-muted-foreground/50" /> 停用
              </div>
              <div class="num mt-1 text-sm font-semibold text-foreground">{{ inactiveCount }}</div>
            </RouterLink>
          </div>
        </div>

        <!-- Top 5 Leaderboard -->
        <div class="flex-1 space-y-3 border-t border-border pt-4">
          <div class="flex items-center justify-between gap-2">
            <h4 class="text-xs font-semibold text-foreground">近 {{ days }} 日消耗排行 Top 5</h4>
            <SegmentedPillGroup
              v-model="rankTab"
              :options="[
                { label: '模型', value: 'models' },
                { label: '分组', value: 'groups' },
              ]"
              size="sm"
              aria-label="排行维度"
            />
          </div>

          <div v-if="rankTab === 'models'">
            <div v-if="models.length === 0" class="rounded-control border border-dashed border-border py-8 text-center text-xs text-muted-foreground">
              暂无模型调用数据
            </div>
            <div v-else class="space-y-2.5">
              <div v-for="m in models.slice(0, 5)" :key="m.model" class="space-y-1">
                <div class="flex items-center justify-between gap-2 text-xs">
                  <span class="truncate font-mono font-medium text-foreground">{{ m.model }}</span>
                  <span class="num shrink-0 font-mono text-muted-foreground">
                    {{ formatTokens(m.tokens) }} · {{ m.requests }}次
                  </span>
                </div>
                <div class="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                  <div
                    class="h-full rounded-full bg-primary"
                    :style="{ width: `${m.tokens > 0 ? Math.max(4, (m.tokens / maxModelTokens) * 100) : 0}%` }"
                  />
                </div>
              </div>
            </div>
          </div>

          <div v-else>
            <div v-if="groups.length === 0" class="rounded-control border border-dashed border-border py-8 text-center text-xs text-muted-foreground">
              暂无分组消耗数据
            </div>
            <div v-else class="space-y-2.5">
              <div v-for="g in groups.slice(0, 5)" :key="g.group_id" class="space-y-1">
                <div class="flex items-center justify-between gap-2 text-xs">
                  <span class="truncate font-medium text-foreground">{{ g.group_name }}</span>
                  <span class="num shrink-0 font-mono text-muted-foreground">
                    {{ formatTokens(g.tokens) }} · {{ formatUSD(g.cost_usd) }}
                  </span>
                </div>
                <div class="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                  <div
                    class="h-full rounded-full bg-primary"
                    :style="{ width: `${g.tokens > 0 ? Math.max(4, (g.tokens / maxGroupTokens) * 100) : 0}%` }"
                  />
                </div>
              </div>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Row 3: 24h Statuspage Health Bar -->
    <SystemHealthBar :health="health" :loading="loading" />

    <!-- Row 4: Recent 8 Gateway Requests -->
    <RecentRequestsCard
      title="全站近期请求"
      :items="recentLogs"
      :loading="loading"
      view-all-to="/admin/usage"
      :show-user="true"
      :show-account="true"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { adminApi } from '@/api/admin'
import TrendChart from '@/components/common/TrendChart.vue'
import KpiCard from '@/components/dashboard/KpiCard.vue'
import RecentRequestsCard from '@/components/dashboard/RecentRequestsCard.vue'
import SystemHealthBar from '@/components/dashboard/SystemHealthBar.vue'
import Icon from '@/components/icons/Icon.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
import SegmentedPillGroup from '@/components/ui/SegmentedPillGroup.vue'
import { hasBlockingOverlay } from '@/lib/overlayStack'
import { useToastStore } from '@/stores/toast'
import type {
  AdminDashboardStats,
  AdminRealtimeStats,
  DashboardHealthSummary,
  GroupStat,
  ModelStat,
  TrendPoint,
  UsageLog,
} from '@/types/api'
import { formatTokens, formatUSD } from '@/utils/format'

const toast = useToastStore()
const loading = ref(false)
const days = ref<number>(7)
const metric = ref<'tokens' | 'requests' | 'cost_usd'>('tokens')
const rankTab = ref<'models' | 'groups'>('models')

const stats = ref<AdminDashboardStats | null>(null)
const realtime = ref<AdminRealtimeStats | null>(null)
const trend = ref<TrendPoint[]>([])
const models = ref<ModelStat[]>([])
const groups = ref<GroupStat[]>([])
const health = ref<DashboardHealthSummary | null>(null)
const recentLogs = ref<UsageLog[]>([])

const dayOptions = [
  { label: '7天', value: 7 },
  { label: '14天', value: 14 },
  { label: '30天', value: 30 },
]

const metricOptions = [
  { label: 'Tokens', value: 'tokens' },
  { label: '请求数', value: 'requests' },
  { label: '费用', value: 'cost_usd' },
]

const totalAccounts = computed(() => realtime.value?.total_accounts ?? stats.value?.total_accounts ?? 0)
const healthyCount = computed(() => realtime.value?.healthy_accounts ?? stats.value?.healthy_accounts ?? 0)
const rateLimitedCount = computed(() => realtime.value?.rate_limited_accounts ?? stats.value?.rate_limited_accounts ?? 0)
const errorCount = computed(() => realtime.value?.error_accounts ?? stats.value?.error_accounts ?? 0)
const inactiveCount = computed(() => realtime.value?.inactive_accounts ?? stats.value?.inactive_accounts ?? 0)

const accountAvailabilityPct = computed(() => {
  if (totalAccounts.value <= 0) return 0
  return (healthyCount.value / totalAccounts.value) * 100
})

const poolSegments = computed(() => {
  const total = Math.max(1, totalAccounts.value)
  return {
    healthy: (healthyCount.value / total) * 100,
    rateLimited: (rateLimitedCount.value / total) * 100,
    error: (errorCount.value / total) * 100,
    inactive: (inactiveCount.value / total) * 100,
  }
})

const healthHasData = computed(
  () => ((health.value?.total_success ?? 0) + (health.value?.total_4xx ?? 0) + (health.value?.total_5xx ?? 0)) > 0,
)

const requestSparkline = computed(() => trend.value.map((p) => p.requests))
const tokenSparkline = computed(() => trend.value.map((p) => p.tokens))
const maxModelTokens = computed(() => Math.max(1, ...models.value.map((m) => m.tokens)))
const maxGroupTokens = computed(() => Math.max(1, ...groups.value.map((g) => g.tokens)))

const trendSummary = computed(() => {
  const pts = trend.value
  const m = metric.value
  const vals = pts.map((p) => (m === 'requests' ? p.requests : m === 'cost_usd' ? p.cost_usd : p.tokens))
  const total = vals.reduce((a, b) => a + b, 0)
  const avg = vals.length > 0 ? total / vals.length : 0
  const peak = vals.length > 0 ? Math.max(...vals) : 0
  const fmt = (v: number) =>
    m === 'requests'
      ? Math.round(v).toLocaleString('en-US')
      : m === 'cost_usd'
        ? formatUSD(v)
        : formatTokens(Math.round(v))
  return { total: fmt(total), avg: fmt(avg), peak: fmt(peak) }
})

let pollTimer: number | null = null
let pollAbort: AbortController | null = null
let periodAbort: AbortController | null = null

function isAbortError(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError'
}

async function loadAll() {
  periodAbort?.abort()
  periodAbort = new AbortController()
  const signal = periodAbort.signal
  loading.value = true
  try {
    const [s, r, t, m, g, h, u] = await Promise.all([
      adminApi.getDashboardStats(signal),
      adminApi.getDashboardRealtime(signal),
      adminApi.getDashboardTrend(days.value, signal),
      adminApi.getDashboardModels(days.value, signal),
      adminApi.getDashboardGroups(days.value, signal),
      adminApi.getDashboardHealth(24, signal),
      adminApi.listUsage({ page: 1, page_size: 8 }, signal),
    ])
    if (signal.aborted) return
    stats.value = s
    realtime.value = r
    trend.value = t
    models.value = m
    groups.value = g
    health.value = h
    recentLogs.value = u.items || []
  } catch (err) {
    if (!isAbortError(err)) {
      toast.error(err instanceof Error ? err.message : '加载仪表盘数据失败')
    }
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

async function loadPeriodData() {
  periodAbort?.abort()
  periodAbort = new AbortController()
  const signal = periodAbort.signal
  try {
    const [t, m, g] = await Promise.all([
      adminApi.getDashboardTrend(days.value, signal),
      adminApi.getDashboardModels(days.value, signal),
      adminApi.getDashboardGroups(days.value, signal),
    ])
    if (signal.aborted) return
    trend.value = t
    models.value = m
    groups.value = g
  } catch (err) {
    if (!isAbortError(err)) {
      toast.error(err instanceof Error ? err.message : '切换周期加载失败')
    }
  }
}

async function pollRealtime() {
  if (document.visibilityState !== 'visible' || hasBlockingOverlay()) return
  pollAbort?.abort()
  pollAbort = new AbortController()
  try {
    realtime.value = await adminApi.getDashboardRealtime(pollAbort.signal)
  } catch {
    // ignore transient poll/abort errors
  }
}

watch(days, () => {
  void loadPeriodData()
})

onMounted(() => {
  void loadAll()
  pollTimer = window.setInterval(() => {
    void pollRealtime()
  }, 15000)
})

onBeforeUnmount(() => {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
  pollAbort?.abort()
  periodAbort?.abort()
})
</script>
