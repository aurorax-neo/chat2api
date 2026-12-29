<template>
  <section class="card p-4 sm:p-5">
    <div class="mb-3.5 flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-2.5">
        <span class="flex h-7 w-7 items-center justify-center rounded-lg border border-border/70 bg-primary/10 text-primary">
          <Icon name="activity" size="xs" />
        </span>
        <div>
          <h3 class="text-sm font-semibold leading-tight text-foreground">24 小时网关可用性</h3>
          <p class="mt-0.5 text-[11px] text-muted-foreground">
            每条柱代表 1 小时窗口（Asia/Shanghai）· 成功 {{ (health?.total_success ?? 0).toLocaleString('en-US') }} · 4xx
            {{ (health?.total_4xx ?? 0).toLocaleString('en-US') }} · 5xx {{ (health?.total_5xx ?? 0).toLocaleString('en-US') }}
          </p>
        </div>
      </div>

      <div class="flex items-center gap-3">
        <div class="hidden items-center gap-3 text-[11px] text-muted-foreground sm:flex">
          <span class="inline-flex items-center gap-1">
            <span class="h-2 w-2 rounded-sm bg-emerald-500" />
            正常
          </span>
          <span class="inline-flex items-center gap-1">
            <span class="h-2 w-2 rounded-sm bg-amber-500" />
            波动
          </span>
          <span class="inline-flex items-center gap-1">
            <span class="h-2 w-2 rounded-sm bg-rose-500" />
            故障
          </span>
          <span class="inline-flex items-center gap-1">
            <span class="h-2 w-2 rounded-sm bg-muted-foreground/30" />
            无请求
          </span>
        </div>

        <span
          class="num inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-semibold"
          :class="ratePillClass"
        >
          <span class="h-1.5 w-1.5 rounded-full" :class="rateDotClass" />
          {{ hasData ? `${(health?.success_rate ?? 100).toFixed(2)}%` : '暂无请求' }}
        </span>
      </div>
    </div>

    <div v-if="loading && buckets.length === 0" class="flex gap-1">
      <div
        v-for="n in 24"
        :key="n"
        class="h-8 flex-1 animate-pulse rounded bg-muted"
      />
    </div>

    <div v-else ref="containerRef" class="relative flex items-center gap-1">
      <div
        v-for="(bk, idx) in buckets"
        :key="bk.bucket_unix"
        role="button"
        tabindex="0"
        class="group relative flex-1 cursor-pointer rounded py-0.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/45"
        @mouseenter="activeIndex = idx"
        @mouseleave="activeIndex = null"
        @focus="activeIndex = idx"
        @blur="activeIndex = null"
        @click="activeIndex = activeIndex === idx ? null : idx"
        @keydown.enter.prevent="activeIndex = activeIndex === idx ? null : idx"
        @keydown.space.prevent="activeIndex = activeIndex === idx ? null : idx"
      >
        <div
          class="h-8 w-full rounded-[4px] transition-transform duration-150 group-hover:scale-y-110"
          :class="[
            bucketTotal(bk) === 0 ? 'bg-muted hover:bg-muted-foreground/25' : '',
            activeIndex === idx ? 'scale-y-110 ring-2 ring-ring/45 ring-offset-1 ring-offset-card' : '',
          ]"
          :style="bucketTotal(bk) > 0 ? { backgroundColor: rateToColor(bucketRate(bk)) } : undefined"
        />

        <!-- Tooltip -->
        <div
          v-if="activeIndex === idx"
          class="pointer-events-none absolute bottom-[calc(100%+8px)] z-30 whitespace-nowrap rounded-control border border-border bg-popover px-3 py-2 text-[11px] text-popover-foreground shadow-overlay"
          :class="tooltipPosClass(idx)"
        >
          <div class="num mb-1 font-mono text-[10px] text-muted-foreground">
            {{ formatHourLabel(bk.bucket_unix) }} – {{ formatHourLabel(bk.bucket_unix + 3600) }}
          </div>
          <div v-if="bucketTotal(bk) > 0" class="num flex items-center gap-2.5 font-mono">
            <span class="font-semibold text-emerald-600 dark:text-emerald-400">2xx {{ bk.success }}</span>
            <span class="font-semibold text-amber-600 dark:text-amber-400">4xx {{ bk.errors_4xx }}</span>
            <span class="font-semibold text-destructive">5xx {{ bk.errors_5xx }}</span>
            <span class="text-muted-foreground">({{ (bucketRate(bk) * 100).toFixed(1) }}%)</span>
          </div>
          <div v-else class="text-muted-foreground">该时段无网关请求</div>
        </div>
      </div>
    </div>

    <div class="num mt-2 flex items-center justify-between text-[11px] text-muted-foreground">
      <span>{{ startLabel }}</span>
      <span>24 小时滚动窗口</span>
      <span>{{ endLabel }}</span>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import type { DashboardHealthBucket, DashboardHealthSummary } from '@/types/api'
import { formatHourLabel } from '@/utils/format'

const props = withDefaults(
  defineProps<{
    health: DashboardHealthSummary | null
    loading?: boolean
  }>(),
  { loading: false },
)

const activeIndex = ref<number | null>(null)
const containerRef = ref<HTMLElement | null>(null)

const buckets = computed(() => props.health?.buckets || [])

const grandTotal = computed(
  () => (props.health?.total_success ?? 0) + (props.health?.total_4xx ?? 0) + (props.health?.total_5xx ?? 0),
)
const hasData = computed(() => grandTotal.value > 0)

const ratePillClass = computed(() => {
  if (!hasData.value) return 'border-border bg-muted text-muted-foreground'
  const r = props.health?.success_rate ?? 100
  if (r >= 95) return 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
  if (r >= 80) return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
  return 'border-destructive/30 bg-destructive/10 text-destructive'
})

const rateDotClass = computed(() => {
  if (!hasData.value) return 'bg-muted-foreground/60'
  const r = props.health?.success_rate ?? 100
  if (r >= 95) return 'bg-emerald-500'
  if (r >= 80) return 'bg-amber-500'
  return 'bg-destructive'
})

const startLabel = computed(() =>
  buckets.value.length > 0 ? formatHourLabel(buckets.value[0].bucket_unix) : '24h 前',
)
const endLabel = computed(() =>
  buckets.value.length > 0
    ? formatHourLabel(buckets.value[buckets.value.length - 1].bucket_unix + 3600)
    : '现在',
)

function bucketTotal(bk: DashboardHealthBucket): number {
  return bk.success + bk.errors_4xx + bk.errors_5xx
}

function bucketRate(bk: DashboardHealthBucket): number {
  const total = bucketTotal(bk)
  return total > 0 ? bk.success / total : 1
}

const STOPS = [
  { r: 239, g: 68, b: 68 },
  { r: 245, g: 158, b: 11 },
  { r: 16, g: 185, b: 129 },
] as const

function rateToColor(rate: number): string {
  const t = Math.max(0, Math.min(1, rate))
  const seg = t < 0.5 ? 0 : 1
  const localT = seg === 0 ? t * 2 : (t - 0.5) * 2
  const from = STOPS[seg]
  const to = STOPS[seg + 1]
  const r = Math.round(from.r + (to.r - from.r) * localT)
  const g = Math.round(from.g + (to.g - from.g) * localT)
  const b = Math.round(from.b + (to.b - from.b) * localT)
  return `rgb(${r}, ${g}, ${b})`
}

function tooltipPosClass(idx: number): string {
  if (idx <= 3) return 'left-0'
  if (idx >= buckets.value.length - 4) return 'right-0'
  return 'left-1/2 -translate-x-1/2'
}

function onOutsideDown(e: MouseEvent) {
  if (activeIndex.value === null) return
  if (containerRef.value && !containerRef.value.contains(e.target as Node)) {
    activeIndex.value = null
  }
}

onMounted(() => document.addEventListener('mousedown', onOutsideDown))
onBeforeUnmount(() => document.removeEventListener('mousedown', onOutsideDown))
</script>
