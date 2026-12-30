<template>
  <div v-if="points.length === 0" class="flex h-64 w-full items-center justify-center rounded-control border border-dashed border-border text-xs text-muted-foreground">
    当前时间段暂无趋势数据
  </div>
  <div v-else class="h-64 w-full">
    <Line :data="chartData" :options="chartOptions" />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { Line } from 'vue-chartjs'
import {
  CategoryScale,
  Chart as ChartJS,
  Filler,
  Legend,
  LineElement,
  LinearScale,
  PointElement,
  Title,
  Tooltip,
  type ChartOptions,
} from 'chart.js'
import type { TrendPoint } from '@/types/api'
import { useAppStore } from '@/stores/app'

ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, Title, Tooltip, Legend, Filler)

const props = defineProps<{
  points: TrendPoint[]
  metric?: 'tokens' | 'requests' | 'cost_usd'
}>()

const appStore = useAppStore()

const palette = ref({
  primary: '#2f6feb',
  primaryFill: 'rgba(47, 111, 235, 0.14)',
  card: '#ffffff',
  border: 'rgba(15, 23, 42, 0.08)',
  muted: '#64748b',
  popoverBg: '#ffffff',
  popoverText: '#1f2329',
})

function cssColorToRgba(cssColor: string, alpha: number, fallback: string): string {
  if (typeof document === 'undefined') return fallback
  try {
    const canvas = document.createElement('canvas')
    canvas.width = 1
    canvas.height = 1
    const ctx = canvas.getContext('2d')
    if (!ctx) return fallback
    ctx.clearRect(0, 0, 1, 1)
    ctx.fillStyle = cssColor
    ctx.fillRect(0, 0, 1, 1)
    const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data
    if (a === 0) return fallback
    const effectiveAlpha = Number(((a / 255) * alpha).toFixed(3))
    return `rgba(${r}, ${g}, ${b}, ${effectiveAlpha})`
  } catch {
    return fallback
  }
}

function readThemePalette() {
  if (typeof window === 'undefined') return
  const styles = getComputedStyle(document.documentElement)
  const rawPrimary = styles.getPropertyValue('--color-primary').trim() || '#2f6feb'
  const rawCard = styles.getPropertyValue('--color-card').trim() || '#ffffff'
  const rawBorder = styles.getPropertyValue('--color-border').trim() || '#e2e8f0'
  const rawMuted = styles.getPropertyValue('--color-muted-foreground').trim() || '#64748b'
  const rawPopover = styles.getPropertyValue('--color-popover').trim() || rawCard
  const rawFg = styles.getPropertyValue('--color-popover-foreground').trim() || '#1f2329'

  palette.value = {
    primary: cssColorToRgba(rawPrimary, 1, '#2f6feb'),
    primaryFill: cssColorToRgba(rawPrimary, appStore.dark ? 0.2 : 0.14, 'rgba(47, 111, 235, 0.14)'),
    card: cssColorToRgba(rawCard, 1, '#ffffff'),
    border: cssColorToRgba(rawBorder, appStore.dark ? 0.5 : 0.7, 'rgba(148, 163, 184, 0.15)'),
    muted: cssColorToRgba(rawMuted, 1, '#64748b'),
    popoverBg: cssColorToRgba(rawPopover, 0.96, '#ffffff'),
    popoverText: cssColorToRgba(rawFg, 1, '#1f2329'),
  }
}

onMounted(() => {
  readThemePalette()
})

watch(
  [() => appStore.dark, () => appStore.colorTheme],
  () => {
    void nextTick(readThemePalette)
  },
)

const chartData = computed(() => {
  const m = props.metric || 'tokens'
  const label = m === 'requests' ? '请求数' : m === 'cost_usd' ? '费用 (USD)' : 'Tokens'
  return {
    labels: props.points.map((p) => p.date.slice(5)),
    datasets: [
      {
        label,
        data: props.points.map((p) =>
          m === 'requests' ? p.requests : m === 'cost_usd' ? p.cost_usd : p.tokens,
        ),
        borderColor: palette.value.primary,
        backgroundColor: palette.value.primaryFill,
        pointBackgroundColor: palette.value.primary,
        pointBorderColor: palette.value.card,
        pointBorderWidth: 1.5,
        pointRadius: props.points.length > 15 ? 2 : 3.5,
        pointHoverRadius: 5,
        borderWidth: 2,
        tension: 0.36,
        fill: true,
      },
    ],
  }
})

const chartOptions = computed<ChartOptions<'line'>>(() => ({
  responsive: true,
  maintainAspectRatio: false,
  interaction: { mode: 'index', intersect: false },
  plugins: {
    legend: { display: false },
    tooltip: {
      backgroundColor: palette.value.popoverBg,
      titleColor: palette.value.popoverText,
      bodyColor: palette.value.popoverText,
      borderColor: palette.value.border,
      borderWidth: 1,
      padding: 10,
      cornerRadius: 8,
      displayColors: false,
      callbacks: {
        label(ctx) {
          const v = Number(ctx.parsed.y || 0)
          if (props.metric === 'cost_usd') return `费用: $${v >= 1 ? v.toFixed(2) : v.toFixed(4)}`
          return `${ctx.dataset.label}: ${v.toLocaleString('en-US')}`
        },
      },
    },
  },
  scales: {
    x: {
      grid: { display: false },
      border: { display: false },
      ticks: { color: palette.value.muted, font: { size: 11 }, maxRotation: 0, autoSkipPadding: 14 },
    },
    y: {
      beginAtZero: true,
      border: { display: false },
      grid: { color: palette.value.border },
      ticks: {
        color: palette.value.muted,
        font: { size: 11 },
        callback(value) {
          const n = Number(value)
          if (props.metric === 'cost_usd' && Number.isFinite(n)) {
            return `$${n >= 1 ? n.toFixed(2) : n === 0 ? '0' : n.toFixed(4)}`
          }
          return value
        },
      },
    },
  },
}))
</script>
