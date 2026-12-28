<template>
  <div class="h-64 w-full">
    <Line :data="chartData" :options="chartOptions" />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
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

const chartData = computed(() => {
  const m = props.metric || 'tokens'
  const label = m === 'requests' ? '请求数' : m === 'cost_usd' ? '费用 (USD)' : 'Tokens'
  return {
    labels: props.points.map((p) => p.date.slice(5)),
    datasets: [
      {
        label,
        data: props.points.map((p) => (m === 'requests' ? p.requests : m === 'cost_usd' ? p.cost_usd : p.tokens)),
        borderColor: '#14b8a6',
        backgroundColor: 'rgba(20, 184, 166, 0.14)',
        pointBackgroundColor: '#0d9488',
        pointBorderColor: '#ffffff',
        pointRadius: 3.5,
        pointHoverRadius: 5,
        borderWidth: 2,
        tension: 0.35,
        fill: true,
      },
    ],
  }
})

const chartOptions = computed<ChartOptions<'line'>>(() => {
  const gridColor = appStore.dark ? 'rgba(148, 163, 184, 0.12)' : 'rgba(15, 23, 42, 0.06)'
  const tickColor = appStore.dark ? '#94a3b8' : '#64748b'
  return {
    responsive: true,
    maintainAspectRatio: false,
    interaction: { mode: 'index', intersect: false },
    plugins: {
      legend: { display: false },
    },
    scales: {
      x: {
        grid: { display: false },
        ticks: { color: tickColor, font: { size: 11 } },
      },
      y: {
        beginAtZero: true,
        grid: { color: gridColor },
        ticks: { color: tickColor, font: { size: 11 } },
      },
    },
  }
})
</script>
