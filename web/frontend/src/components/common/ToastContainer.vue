<template>
  <div
    class="pointer-events-none fixed right-4 top-4 z-[2000] flex w-[min(calc(100vw-2rem),24rem)] flex-col gap-2"
    aria-live="polite"
  >
    <TransitionGroup
      enter-active-class="transition duration-200 ease-out"
      enter-from-class="translate-x-4 opacity-0"
      enter-to-class="translate-x-0 opacity-100"
      leave-active-class="transition duration-150 ease-in"
      leave-from-class="opacity-100"
      leave-to-class="translate-x-4 opacity-0"
    >
      <div
        v-for="item in toastStore.items"
        :key="item.id"
        class="pointer-events-auto flex items-start gap-2.5 rounded-card border px-3.5 py-3 text-sm shadow-overlay"
        :class="toastClass(item.type)"
      >
        <Icon :name="toastIcon(item.type)" size="sm" class="mt-0.5 shrink-0" :class="iconClass(item.type)" />
        <span class="min-w-0 flex-1 break-words text-[13px] font-medium leading-relaxed line-clamp-4">
          {{ item.message }}
        </span>
        <button
          type="button"
          class="shrink-0 rounded-md p-0.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
          aria-label="关闭通知"
          @click="toastStore.remove(item.id)"
        >
          <Icon name="x" size="xs" />
        </button>
      </div>
    </TransitionGroup>
  </div>
</template>

<script setup lang="ts">
import { useToastStore, type ToastItem } from '@/stores/toast'
import Icon from '@/components/icons/Icon.vue'

const toastStore = useToastStore()

function toastIcon(type: ToastItem['type']): string {
  switch (type) {
    case 'success':
      return 'checkCircle'
    case 'error':
    case 'warning':
      return 'alertTriangle'
    default:
      return 'info'
  }
}

function iconClass(type: ToastItem['type']): string {
  switch (type) {
    case 'success':
      return 'text-emerald-600 dark:text-emerald-400'
    case 'error':
      return 'text-destructive'
    case 'warning':
      return 'text-amber-600 dark:text-amber-400'
    default:
      return 'text-primary'
  }
}

function toastClass(type: ToastItem['type']): string {
  switch (type) {
    case 'success':
      return 'border-emerald-500/30 bg-popover text-popover-foreground'
    case 'error':
      return 'border-destructive/35 bg-popover text-popover-foreground'
    case 'warning':
      return 'border-amber-500/35 bg-popover text-popover-foreground'
    default:
      return 'border-border bg-popover text-popover-foreground'
  }
}
</script>
