<template>
  <div class="space-y-5">
    <PageHeader
      title="我的仪表盘"
      description="查看账户余额、近期调用吞吐与模型使用分布"
      :refreshing="loading"
      :show-refresh="true"
      @refresh="load"
    >
      <template #actions>
        <SegmentedPillGroup
          v-model="days"
          :options="dayOptions"
          size="header"
          aria-label="统计周期"
        />
        <RouterLink to="/keys" draggable="false" class="btn-primary h-9 px-3.5 text-xs">
          <Icon name="key" size="xs" />
          管理 API Keys
        </RouterLink>
      </template>
    </PageHeader>

    <!-- KPI Grid -->
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
      <KpiCard
        label="账户余额"
        :value="formatUSD(stats?.balance)"
        icon="creditCard"
        tone="primary"
        to="/redeem"
        :sub-items="[
          { label: '最大并发', value: `${stats?.concurrency ?? 0} 路` },
          { label: '有效订阅', value: `${stats?.active_subscriptions ?? 0} 项` },
        ]"
      />

      <KpiCard
        label="今日请求"
        :value="(stats?.today_requests ?? 0).toLocaleString('en-US')"
        unit="次"
        icon="bolt"
        tone="emerald"
        to="/usage"
        :sparkline="requestSparkline"
        :sub-items="[
          { label: '今日 Token', value: formatTokens(stats?.today_tokens) },
          { label: '今日费用', value: formatUSD(stats?.today_cost_usd) },
        ]"
      />

      <KpiCard
        label="累计 Token"
        :value="formatTokens(stats?.total_tokens)"
        icon="activity"
        tone="sky"
        to="/usage"
        :sparkline="tokenSparkline"
        :sub-items="[
          { label: '累计请求', value: (stats?.total_requests ?? 0).toLocaleString('en-US') },
          { label: '累计费用', value: formatUSD(stats?.total_cost_usd) },
        ]"
      />

      <KpiCard
        label="API Keys"
        :value="stats?.api_key_count ?? 0"
        unit="个"
        icon="key"
        tone="violet"
        to="/keys"
        :sub-items="[
          { label: '当前并发上限', value: `${stats?.concurrency ?? 0}` },
          { label: '快捷入口', value: '查看密钥配置' },
        ]"
      />
    </div>

    <!-- Trend + Models -->
    <div class="grid grid-cols-1 gap-5 xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
      <section class="card flex flex-col justify-between p-5">
        <div>
          <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
            <div>
              <h3 class="text-sm font-semibold text-foreground">近 {{ days }} 天调用趋势</h3>
              <p class="mt-0.5 text-xs text-muted-foreground">按日汇总个人 Tokens、请求数与费用</p>
            </div>
            <SegmentedPillGroup
              v-model="metric"
              :options="metricOptions"
              size="sm"
              aria-label="趋势指标"
            />
          </div>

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

      <section class="card p-5">
        <h3 class="text-sm font-semibold text-foreground">近 {{ days }} 天模型分布</h3>
        <p class="mt-0.5 text-xs text-muted-foreground">按 Token 消耗排序</p>

        <div
          v-if="models.length === 0"
          class="mt-5 rounded-control border border-dashed border-border py-12 text-center text-xs text-muted-foreground"
        >
          暂无调用数据
        </div>
        <div v-else class="mt-4 space-y-3">
          <div v-for="m in models.slice(0, 6)" :key="m.model" class="space-y-1.5">
            <div class="flex items-center justify-between gap-2 text-xs">
              <span class="truncate font-mono font-medium text-foreground">{{ m.model }}</span>
              <span class="num shrink-0 font-mono text-muted-foreground">{{ formatTokens(m.tokens) }}</span>
            </div>
            <div class="h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <div
                class="h-full rounded-full bg-primary"
                :style="{ width: `${m.tokens > 0 ? Math.max(4, (m.tokens / maxModelTokens) * 100) : 0}%` }"
              />
            </div>
            <div class="num flex justify-between text-[11px] text-muted-foreground">
              <span>{{ m.requests }} 次请求</span>
              <span>{{ formatUSD(m.cost_usd) }}</span>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Recent personal requests -->
    <RecentRequestsCard
      title="近期调用记录"
      :items="recentLogs"
      :loading="loading"
      view-all-to="/usage"
      :show-user="false"
      :show-account="false"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { userApi } from '@/api/user'
import TrendChart from '@/components/common/TrendChart.vue'
import KpiCard from '@/components/dashboard/KpiCard.vue'
import RecentRequestsCard from '@/components/dashboard/RecentRequestsCard.vue'
import Icon from '@/components/icons/Icon.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
import SegmentedPillGroup from '@/components/ui/SegmentedPillGroup.vue'
import { useToastStore } from '@/stores/toast'
import type { ModelStat, TrendPoint, UsageLog, UserDashboardStats } from '@/types/api'
import { formatTokens, formatUSD } from '@/utils/format'

const toast = useToastStore()
const loading = ref(false)
const days = ref<number>(7)
const metric = ref<'tokens' | 'requests' | 'cost_usd'>('tokens')
const stats = ref<UserDashboardStats | null>(null)
const trend = ref<TrendPoint[]>([])
const models = ref<ModelStat[]>([])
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

const maxModelTokens = computed(() => Math.max(1, ...models.value.map((m) => m.tokens)))
const requestSparkline = computed(() => trend.value.map((p) => p.requests))
const tokenSparkline = computed(() => trend.value.map((p) => p.tokens))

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

let loadAbort: AbortController | null = null

async function load() {
  loadAbort?.abort()
  loadAbort = new AbortController()
  const signal = loadAbort.signal
  loading.value = true
  try {
    const [s, t, m, u] = await Promise.all([
      userApi.getDashboardStats(signal),
      userApi.getDashboardTrend(days.value, signal),
      userApi.getDashboardModels(days.value, signal),
      userApi.listUsage({ page: 1, page_size: 8 }, signal),
    ])
    if (signal.aborted) return
    stats.value = s
    trend.value = t
    models.value = m
    recentLogs.value = u.items || []
  } catch (err) {
    if (!(err instanceof DOMException && err.name === 'AbortError')) {
      toast.error(err instanceof Error ? err.message : '加载仪表盘失败')
    }
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

watch(days, () => {
  void load()
})

onMounted(() => void load())
onBeforeUnmount(() => loadAbort?.abort())
</script>
