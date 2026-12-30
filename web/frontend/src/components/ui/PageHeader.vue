<template>
  <header class="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between">
    <div class="min-w-0 flex-1 sm:basis-[240px]">
      <div class="flex flex-wrap items-center gap-2.5">
        <h1 class="truncate text-[22px] font-semibold tracking-tight text-foreground">{{ title }}</h1>
        <slot name="title-adornment" />
      </div>
      <p v-if="description" class="mt-1 text-sm text-muted-foreground">{{ description }}</p>
    </div>

    <div v-if="$slots.actions || showRefresh" class="flex shrink-0 flex-wrap items-center gap-2">
      <slot name="actions" />
      <button
        v-if="showRefresh"
        type="button"
        class="btn-secondary h-9 w-9 p-0"
        :disabled="refreshing"
        title="刷新数据"
        aria-label="刷新数据"
        @click="emit('refresh')"
      >
        <Icon name="refresh" size="sm" :class="refreshing ? 'animate-spin' : ''" />
      </button>
    </div>
  </header>
</template>

<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'

withDefaults(
  defineProps<{
    title: string
    description?: string
    refreshing?: boolean
    showRefresh?: boolean
  }>(),
  { refreshing: false, showRefresh: false },
)

const emit = defineEmits<{ refresh: [] }>()
</script>
