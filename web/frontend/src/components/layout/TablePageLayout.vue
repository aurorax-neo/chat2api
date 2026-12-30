<template>
  <div class="space-y-5">
    <PageHeader
      :title="title"
      :description="description || subtitle"
      :refreshing="refreshing"
      :show-refresh="showRefresh"
      @refresh="emit('refresh')"
    >
      <template v-if="$slots['title-adornment']" #title-adornment>
        <slot name="title-adornment" />
      </template>
      <template #actions>
        <slot name="actions" />
      </template>
    </PageHeader>

    <slot name="stats" />

    <div class="card overflow-hidden">
      <div
        v-if="$slots.filters"
        class="toolbar border-b border-border bg-muted/25 px-4 py-3 sm:px-5"
      >
        <slot name="filters" />
      </div>
      <div class="overflow-x-auto">
        <slot />
      </div>
      <slot name="pagination" />
    </div>
  </div>
</template>

<script setup lang="ts">
import PageHeader from '@/components/ui/PageHeader.vue'

withDefaults(
  defineProps<{
    title: string
    subtitle?: string
    description?: string
    refreshing?: boolean
    showRefresh?: boolean
  }>(),
  { refreshing: false, showRefresh: false },
)

const emit = defineEmits<{ refresh: [] }>()
</script>
