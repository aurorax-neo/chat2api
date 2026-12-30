<template>
  <span
    class="inline-flex items-center gap-1.5 whitespace-nowrap rounded-full border px-2 py-0.5 text-[11px] font-medium leading-4"
    :class="badgeClass"
  >
    <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="dotClass" />
    <slot>{{ label }}</slot>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{
  status: string
  text?: string
}>()

const MAP: Record<string, { label: string; bg: string; dot: string }> = {
  active: {
    label: '正常',
    bg: 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
    dot: 'bg-emerald-500',
  },
  healthy: {
    label: '健康',
    bg: 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
    dot: 'bg-emerald-500',
  },
  ok: {
    label: '正常',
    bg: 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
    dot: 'bg-emerald-500',
  },
  unused: {
    label: '未使用',
    bg: 'border-sky-500/25 bg-sky-500/10 text-sky-700 dark:text-sky-300',
    dot: 'bg-sky-500',
  },
  used: {
    label: '已使用',
    bg: 'border-border bg-muted text-muted-foreground',
    dot: 'bg-muted-foreground',
  },
  inactive: {
    label: '停用',
    bg: 'border-border bg-muted text-muted-foreground',
    dot: 'bg-muted-foreground/70',
  },
  disabled: {
    label: '已禁用',
    bg: 'border-border bg-muted text-muted-foreground',
    dot: 'bg-muted-foreground/70',
  },
  error: {
    label: '异常',
    bg: 'border-destructive/30 bg-destructive/10 text-destructive',
    dot: 'bg-destructive',
  },
  failed: {
    label: '失败',
    bg: 'border-destructive/30 bg-destructive/10 text-destructive',
    dot: 'bg-destructive',
  },
  revoked: {
    label: '已撤销',
    bg: 'border-destructive/30 bg-destructive/10 text-destructive',
    dot: 'bg-destructive',
  },
  block: {
    label: '拦截',
    bg: 'border-destructive/30 bg-destructive/10 text-destructive',
    dot: 'bg-destructive',
  },
  expired: {
    label: '已过期',
    bg: 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300',
    dot: 'bg-amber-500',
  },
  rate_limited: {
    label: '限流中',
    bg: 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300',
    dot: 'bg-amber-500',
  },
  mask: {
    label: '脱敏',
    bg: 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300',
    dot: 'bg-amber-500',
  },
  flag: {
    label: '标记',
    bg: 'border-sky-500/25 bg-sky-500/10 text-sky-700 dark:text-sky-300',
    dot: 'bg-sky-500',
  },
  planned: {
    label: '预留接口',
    bg: 'border-border bg-muted text-muted-foreground',
    dot: 'bg-muted-foreground/70',
  },
  admin: {
    label: '管理员',
    bg: 'border-primary/25 bg-primary/10 text-primary',
    dot: 'bg-primary',
  },
  user: {
    label: '普通用户',
    bg: 'border-border bg-muted text-muted-foreground',
    dot: 'bg-muted-foreground',
  },
  subscription: {
    label: '订阅制',
    bg: 'border-info/25 bg-info/10 text-info',
    dot: 'bg-info',
  },
  standard: {
    label: '余额制',
    bg: 'border-primary/25 bg-primary/10 text-primary',
    dot: 'bg-primary',
  },
}

const info = computed(
  () =>
    MAP[props.status?.toLowerCase()] || {
      label: props.status || '未知',
      bg: 'border-border bg-muted text-muted-foreground',
      dot: 'bg-muted-foreground',
    },
)
const label = computed(() => props.text || info.value.label)
const badgeClass = computed(() => info.value.bg)
const dotClass = computed(() => info.value.dot)
</script>
