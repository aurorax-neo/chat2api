<template>
  <div class="space-y-5">
    <!-- Top title & actions -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-xl font-bold tracking-tight text-gray-900 dark:text-white">{{ title }}</h1>
        <p v-if="subtitle" class="mt-0.5 text-sm text-gray-500 dark:text-dark-400">{{ subtitle }}</p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <slot name="actions" />
      </div>
    </div>

    <!-- Optional stats slot -->
    <slot name="stats" />

    <!-- Main card -->
    <div class="card overflow-hidden">
      <div
        v-if="$slots.filters"
        class="filter-bar flex flex-wrap items-center gap-3 border-b border-gray-100 bg-gray-50/50 px-5 py-3.5 dark:border-dark-800 dark:bg-dark-800/30"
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
defineProps<{
  title: string
  subtitle?: string
}>()
</script>
