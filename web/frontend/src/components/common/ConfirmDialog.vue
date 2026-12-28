<template>
  <BaseModal :show="show" :title="title" width="sm" @close="emit('cancel')">
    <p class="text-sm leading-relaxed text-gray-600 dark:text-dark-300">{{ message }}</p>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="emit('cancel')">取消</button>
      <button
        type="button"
        class="btn-sm"
        :class="danger ? 'btn-danger' : 'btn-primary'"
        :disabled="loading"
        @click="emit('confirm')"
      >
        {{ loading ? '处理中...' : confirmText }}
      </button>
    </template>
  </BaseModal>
</template>

<script setup lang="ts">
import BaseModal from './BaseModal.vue'

withDefaults(
  defineProps<{
    show: boolean
    title: string
    message: string
    confirmText?: string
    danger?: boolean
    loading?: boolean
  }>(),
  { confirmText: '确认', danger: true, loading: false },
)

const emit = defineEmits<{ confirm: []; cancel: [] }>()
</script>
