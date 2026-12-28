<template>
  <div class="pointer-events-none fixed right-4 top-4 z-[60] flex w-full max-w-sm flex-col gap-2">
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
        class="pointer-events-auto flex items-start gap-3 rounded-xl border px-4 py-3 text-sm shadow-lg backdrop-blur-md"
        :class="toastClass(item.type)"
      >
        <span class="mt-0.5 flex-1 font-medium">{{ item.message }}</span>
        <button type="button" class="opacity-60 hover:opacity-100" @click="toastStore.remove(item.id)">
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

function toastClass(type: ToastItem['type']): string {
  switch (type) {
    case 'success':
      return 'border-emerald-200 bg-emerald-50/95 text-emerald-800 dark:border-emerald-500/30 dark:bg-emerald-950/90 dark:text-emerald-200'
    case 'error':
      return 'border-rose-200 bg-rose-50/95 text-rose-800 dark:border-rose-500/30 dark:bg-rose-950/90 dark:text-rose-200'
    case 'warning':
      return 'border-amber-200 bg-amber-50/95 text-amber-800 dark:border-amber-500/30 dark:bg-amber-950/90 dark:text-amber-200'
    default:
      return 'border-primary-200 bg-primary-50/95 text-primary-800 dark:border-primary-500/30 dark:bg-dark-900/95 dark:text-primary-200'
  }
}
</script>
