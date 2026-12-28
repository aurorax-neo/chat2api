<template>
  <Teleport to="body">
    <Transition
      enter-active-class="transition duration-150 ease-out"
      enter-from-class="opacity-0"
      enter-to-class="opacity-100"
      leave-active-class="transition duration-100 ease-in"
      leave-from-class="opacity-100"
      leave-to-class="opacity-0"
    >
      <div
        v-if="show"
        role="dialog"
        aria-modal="true"
        class="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/55 p-6 backdrop-blur-sm sm:p-8"
        @click.self="onBackdropClick"
      >
        <div
          class="flex max-h-[88vh] w-full flex-col overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-2xl dark:border-dark-700 dark:bg-dark-900"
          :class="widthClass"
        >
          <div class="flex items-center justify-between border-b border-gray-100 px-6 py-4 dark:border-dark-800">
            <div class="min-w-0 pr-3">
              <h3 class="truncate text-base font-semibold text-gray-900 dark:text-white">{{ title }}</h3>
              <p v-if="subtitle" class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">{{ subtitle }}</p>
            </div>
            <button type="button" class="btn-ghost rounded-lg p-1.5" @click="emit('close')">
              <Icon name="x" size="sm" />
            </button>
          </div>
          <div class="flex-1 overflow-y-auto px-6 py-5 [overscroll-behavior-y:contain] [scrollbar-gutter:stable]">
            <slot />
          </div>
          <div
            v-if="$slots.footer"
            class="flex items-center justify-end gap-2.5 border-t border-gray-100 bg-gray-50/70 px-6 py-3.5 dark:border-dark-800 dark:bg-dark-800/40"
          >
            <slot name="footer" />
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'

const props = withDefaults(
  defineProps<{
    show: boolean
    title: string
    subtitle?: string
    width?: 'sm' | 'md' | 'lg' | 'xl'
    closeOnBackdrop?: boolean
  }>(),
  { width: 'md', closeOnBackdrop: false },
)

const emit = defineEmits<{ close: [] }>()

const widthClass = computed(() => {
  const map = {
    sm: 'max-w-[480px]',
    md: 'max-w-[640px]',
    lg: 'max-w-[760px]',
    xl: 'max-w-[min(92vw,960px)]',
  }
  return map[props.width]
})

function onBackdropClick() {
  if (props.closeOnBackdrop) {
    emit('close')
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.show) {
    emit('close')
  }
}

watch(
  () => props.show,
  (open) => {
    document.body.style.overflow = open ? 'hidden' : ''
    if (open) {
      window.addEventListener('keydown', onKeydown)
    } else {
      window.removeEventListener('keydown', onKeydown)
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  document.body.style.overflow = ''
  window.removeEventListener('keydown', onKeydown)
})
</script>
