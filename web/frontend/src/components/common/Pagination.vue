<template>
  <div v-if="total > 0" class="flex flex-wrap items-center justify-between gap-3 border-t border-gray-100 px-5 py-3.5 text-xs text-gray-500 dark:border-dark-800 dark:text-dark-400">
    <div>
      共 <span class="font-semibold text-gray-800 dark:text-gray-200">{{ total }}</span> 条，第 {{ page }} / {{ pages }} 页
    </div>
    <div class="flex items-center gap-1.5">
      <button
        type="button"
        class="btn-secondary btn-sm"
        :disabled="page <= 1"
        @click="emit('change', page - 1)"
      >
        上一页
      </button>
      <button
        type="button"
        class="btn-secondary btn-sm"
        :disabled="page >= pages"
        @click="emit('change', page + 1)"
      >
        下一页
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  page: number
  pages: number
  total: number
}>()

const emit = defineEmits<{ change: [page: number] }>()
</script>
