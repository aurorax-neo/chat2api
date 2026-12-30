<template>
  <component
    :is="to ? RouterLink : 'div'"
    :to="to"
    :draggable="to ? 'false' : undefined"
    class="card group relative flex flex-col justify-between overflow-hidden p-4 transition-all duration-150 sm:p-5"
    :class="to ? 'hover:border-ring/45 hover:shadow-raised focus-inset' : ''"
    @click="to ? blurOnClick($event) : undefined"
  >
    <!-- Top subtle tonal wash -->
    <div
      class="pointer-events-none absolute inset-x-0 top-0 h-16 opacity-60"
      :style="{ background: `radial-gradient(ellipse 80% 100% at 12% 0%, ${accentTint}, transparent 70%)` }"
    />

    <div class="relative flex items-start justify-between gap-3">
      <div class="min-w-0 flex-1">
        <div class="flex items-center gap-2">
          <span
            class="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-lg border border-border/70 bg-muted/60"
            :class="iconToneClass"
          >
            <Icon :name="icon" size="xs" />
          </span>
          <span class="truncate text-xs font-medium text-muted-foreground">{{ label }}</span>
        </div>

        <div class="mt-3 flex items-baseline gap-1.5">
          <span class="num truncate text-[26px] font-semibold tracking-tight text-foreground sm:text-[28px]">
            {{ value }}
          </span>
          <span v-if="unit" class="num shrink-0 text-xs font-medium text-muted-foreground">{{ unit }}</span>
        </div>
      </div>

      <!-- Optional Availability Ring -->
      <div v-if="ringPercent !== undefined" class="relative flex h-12 w-12 shrink-0 items-center justify-center">
        <svg class="h-12 w-12 -rotate-90" viewBox="0 0 44 44" aria-hidden="true">
          <circle
            cx="22"
            cy="22"
            r="17"
            fill="none"
            stroke="currentColor"
            class="text-muted"
            stroke-width="4"
          />
          <circle
            cx="22"
            cy="22"
            r="17"
            fill="none"
            :stroke="ringColor"
            stroke-width="4"
            stroke-linecap="round"
            :stroke-dasharray="ringCircumference"
            :stroke-dashoffset="ringDashOffset"
          />
        </svg>
        <span class="num absolute text-[10px] font-semibold text-foreground">{{ Math.round(clampedRing) }}%</span>
      </div>

      <!-- Optional Smooth Sparkline -->
      <svg
        v-else-if="sparkline && sparkline.length >= 2"
        class="h-11 w-24 shrink-0 overflow-visible"
        viewBox="0 0 96 40"
        preserveAspectRatio="none"
        aria-hidden="true"
      >
        <defs>
          <linearGradient :id="gradId" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" :stop-color="strokeColor" stop-opacity="0.24" />
            <stop offset="100%" :stop-color="strokeColor" stop-opacity="0" />
          </linearGradient>
        </defs>
        <path :d="sparkAreaPath" :fill="`url(#${gradId})`" />
        <path :d="sparkLinePath" fill="none" :stroke="strokeColor" stroke-width="1.8" stroke-linecap="round" />
      </svg>
    </div>

    <!-- Bottom 2-column detail strip -->
    <div
      v-if="subItems && subItems.length > 0"
      class="relative mt-4 grid gap-2 border-t border-border/70 pt-3"
      :class="subItems.length >= 2 ? 'grid-cols-2 divide-x divide-border/70' : 'grid-cols-1'"
    >
      <div
        v-for="(item, idx) in subItems.slice(0, 2)"
        :key="idx"
        class="min-w-0"
        :class="idx === 1 ? 'pl-3' : ''"
      >
        <div class="truncate text-[11px] text-muted-foreground">{{ item.label }}</div>
        <div class="num mt-0.5 truncate text-xs font-semibold" :class="subToneClass(item.tone)">
          {{ item.value }}
        </div>
      </div>
    </div>
  </component>
</template>

<script setup lang="ts">
import { computed, useId } from 'vue'
import { RouterLink } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'

export interface KpiSubItem {
  label: string
  value: string
  tone?: 'default' | 'emerald' | 'amber' | 'destructive'
}

const props = withDefaults(
  defineProps<{
    label: string
    value: string | number
    unit?: string
    icon: string
    tone?: 'primary' | 'emerald' | 'amber' | 'sky' | 'violet'
    to?: string
    sparkline?: number[]
    ringPercent?: number
    subItems?: KpiSubItem[]
  }>(),
  { tone: 'primary' },
)

const gradId = `kpi-grad-${useId()}`

const toneConfig = computed(() => {
  switch (props.tone) {
    case 'emerald':
      return {
        icon: 'text-emerald-600 dark:text-emerald-400',
        stroke: '#10b981',
        tint: 'rgba(16, 185, 129, 0.14)',
      }
    case 'amber':
      return {
        icon: 'text-amber-600 dark:text-amber-400',
        stroke: '#f59e0b',
        tint: 'rgba(245, 158, 11, 0.14)',
      }
    case 'sky':
      return {
        icon: 'text-sky-600 dark:text-sky-400',
        stroke: '#0ea5e9',
        tint: 'rgba(14, 165, 233, 0.14)',
      }
    case 'violet':
      return {
        icon: 'text-info',
        stroke: 'var(--color-info)',
        tint: 'color-mix(in oklab, var(--color-info) 14%, transparent)',
      }
    default:
      return {
        icon: 'text-primary',
        stroke: 'var(--color-primary)',
        tint: 'color-mix(in oklab, var(--color-primary) 16%, transparent)',
      }
  }
})

const iconToneClass = computed(() => toneConfig.value.icon)
const strokeColor = computed(() => toneConfig.value.stroke)
const accentTint = computed(() => toneConfig.value.tint)

const clampedRing = computed(() => {
  const n = Number(props.ringPercent ?? 0)
  return Number.isFinite(n) ? Math.min(100, Math.max(0, n)) : 0
})
const ringCircumference = 2 * Math.PI * 17
const ringDashOffset = computed(() => ringCircumference * (1 - clampedRing.value / 100))
const ringColor = computed(() => {
  if (clampedRing.value >= 80) return '#10b981'
  if (clampedRing.value >= 50) return '#f59e0b'
  return '#ef4444'
})

const sparkCoords = computed(() => {
  const arr = (props.sparkline || []).map((v) => (Number.isFinite(v) ? v : 0))
  if (arr.length < 2) return []
  const min = Math.min(...arr)
  const max = Math.max(...arr)
  const span = max - min
  return arr.map((v, i) => {
    const x = (i / (arr.length - 1)) * 92 + 2
    const y = span === 0 ? 22 : 34 - ((v - min) / span) * 28
    return { x, y }
  })
})

const sparkLinePath = computed(() => {
  const pts = sparkCoords.value
  if (pts.length < 2) return ''
  let d = `M ${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`
  for (let i = 1; i < pts.length; i++) {
    const prev = pts[i - 1]
    const cur = pts[i]
    const cx = ((prev.x + cur.x) / 2).toFixed(1)
    d += ` Q ${prev.x.toFixed(1)} ${prev.y.toFixed(1)}, ${cx} ${((prev.y + cur.y) / 2).toFixed(1)}`
  }
  const last = pts[pts.length - 1]
  d += ` T ${last.x.toFixed(1)} ${last.y.toFixed(1)}`
  return d
})

const sparkAreaPath = computed(() => {
  const pts = sparkCoords.value
  if (pts.length < 2) return ''
  const first = pts[0]
  const last = pts[pts.length - 1]
  return `${sparkLinePath.value} L ${last.x.toFixed(1)} 38 L ${first.x.toFixed(1)} 38 Z`
})

function subToneClass(tone?: KpiSubItem['tone']): string {
  switch (tone) {
    case 'emerald':
      return 'text-emerald-600 dark:text-emerald-400'
    case 'amber':
      return 'text-amber-600 dark:text-amber-400'
    case 'destructive':
      return 'text-destructive'
    default:
      return 'text-foreground'
  }
}

function blurOnClick(e: MouseEvent) {
  if (e.currentTarget instanceof HTMLElement) {
    e.currentTarget.blur()
  }
}
</script>
