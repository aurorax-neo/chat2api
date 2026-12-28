<template>
  <span class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium" :class="badgeClass">
    <span class="h-1.5 w-1.5 rounded-full" :class="dotClass" />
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
    bg: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300',
    dot: 'bg-emerald-500',
  },
  unused: {
    label: '未使用',
    bg: 'bg-teal-50 text-teal-700 dark:bg-teal-500/15 dark:text-teal-300',
    dot: 'bg-teal-500',
  },
  used: {
    label: '已使用',
    bg: 'bg-slate-100 text-slate-600 dark:bg-dark-800 dark:text-dark-300',
    dot: 'bg-slate-400',
  },
  inactive: {
    label: '停用',
    bg: 'bg-gray-100 text-gray-600 dark:bg-dark-800 dark:text-dark-400',
    dot: 'bg-gray-400',
  },
  disabled: {
    label: '已禁用',
    bg: 'bg-gray-100 text-gray-600 dark:bg-dark-800 dark:text-dark-400',
    dot: 'bg-gray-400',
  },
  error: {
    label: '异常',
    bg: 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300',
    dot: 'bg-rose-500',
  },
  revoked: {
    label: '已撤销',
    bg: 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300',
    dot: 'bg-rose-500',
  },
  expired: {
    label: '已过期',
    bg: 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300',
    dot: 'bg-amber-500',
  },
  planned: {
    label: '预留接口',
    bg: 'bg-slate-100 text-slate-600 dark:bg-dark-800 dark:text-dark-400',
    dot: 'bg-slate-400',
  },
  admin: {
    label: '管理员',
    bg: 'bg-primary-50 text-primary-700 dark:bg-primary-500/15 dark:text-primary-300',
    dot: 'bg-primary-500',
  },
  user: {
    label: '普通用户',
    bg: 'bg-slate-100 text-slate-700 dark:bg-dark-800 dark:text-dark-300',
    dot: 'bg-slate-400',
  },
  subscription: {
    label: '订阅制',
    bg: 'bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300',
    dot: 'bg-indigo-500',
  },
  standard: {
    label: '余额制',
    bg: 'bg-primary-50 text-primary-700 dark:bg-primary-500/15 dark:text-primary-300',
    dot: 'bg-primary-500',
  },
}

const info = computed(
  () =>
    MAP[props.status?.toLowerCase()] || {
      label: props.status || '未知',
      bg: 'bg-gray-100 text-gray-700 dark:bg-dark-800 dark:text-dark-300',
      dot: 'bg-gray-400',
    },
)
const label = computed(() => props.text || info.value.label)
const badgeClass = computed(() => info.value.bg)
const dotClass = computed(() => info.value.dot)
</script>
