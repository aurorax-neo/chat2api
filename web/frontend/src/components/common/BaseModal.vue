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
        class="fixed inset-0 z-[1200] flex items-center justify-center bg-black/45 p-4 sm:p-6 dark:bg-black/65"
        @click.self="onBackdropClick"
      >
        <div
          ref="dialogRef"
          role="dialog"
          aria-modal="true"
          :aria-label="title"
          tabindex="-1"
          class="flex max-h-[88dvh] w-full flex-col overflow-hidden rounded-card border border-border bg-card text-card-foreground shadow-overlay focus:outline-none"
          :class="widthClass"
        >
          <div class="flex items-center justify-between border-b border-border px-5 py-4 sm:px-6">
            <div class="min-w-0 pr-3">
              <h3 class="truncate text-[16px] font-semibold text-foreground">{{ title }}</h3>
              <p v-if="subtitle" class="mt-0.5 text-xs text-muted-foreground">{{ subtitle }}</p>
            </div>
            <button
              type="button"
              class="btn-ghost h-8 w-8 shrink-0 rounded-control p-0"
              aria-label="关闭窗口"
              @click="requestClose"
            >
              <Icon name="x" size="sm" />
            </button>
          </div>

          <div class="flex-1 overflow-y-auto px-5 py-5 sm:px-6 [overscroll-behavior-y:contain] [scrollbar-gutter:stable]">
            <slot />
          </div>

          <div
            v-if="confirmDiscardVisible"
            class="flex flex-wrap items-center justify-between gap-2 border-t border-amber-500/30 bg-amber-500/10 px-5 py-2.5 text-xs sm:px-6"
          >
            <span class="font-medium text-amber-700 dark:text-amber-300">存在未保存的修改，确定放弃并关闭吗？</span>
            <div class="flex items-center gap-2">
              <button type="button" class="btn-secondary btn-xs" @click="confirmDiscardVisible = false">继续编辑</button>
              <button type="button" class="btn-danger btn-xs" @click="forceClose">放弃更改</button>
            </div>
          </div>

          <div
            v-if="$slots.footer"
            class="flex items-center justify-end gap-2 border-t border-border bg-muted/35 px-5 py-3.5 sm:px-6"
          >
            <slot name="footer" />
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { isTopOverlay, popOverlay, pushOverlay } from '@/lib/overlayStack'

const FOCUSABLE_SELECTOR =
  'a[href], button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])'

const modalId = Symbol('BaseModal')
const dialogRef = ref<HTMLElement | null>(null)
const confirmDiscardVisible = ref(false)
let previouslyFocused: HTMLElement | null = null

const props = withDefaults(
  defineProps<{
    show: boolean
    title: string
    subtitle?: string
    width?: 'sm' | 'md' | 'lg' | 'xl'
    closeOnBackdrop?: boolean
    dirty?: boolean
  }>(),
  { width: 'md', closeOnBackdrop: false, dirty: false },
)

const emit = defineEmits<{ close: [] }>()

const widthClass = computed(() => {
  const map = {
    sm: 'max-w-[460px]',
    md: 'max-w-[620px]',
    lg: 'max-w-[760px]',
    xl: 'max-w-[min(92vw,960px)]',
  }
  return map[props.width]
})

function requestClose() {
  if (props.dirty && !confirmDiscardVisible.value) {
    confirmDiscardVisible.value = true
    return
  }
  forceClose()
}

function forceClose() {
  confirmDiscardVisible.value = false
  emit('close')
}

function onBackdropClick() {
  if (props.closeOnBackdrop) {
    requestClose()
  }
}

function trapTab(e: KeyboardEvent) {
  const container = dialogRef.value
  if (!container) return
  const focusables = Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(
    (el) => el.offsetParent !== null,
  )
  if (focusables.length === 0) {
    e.preventDefault()
    container.focus()
    return
  }
  const first = focusables[0]
  const last = focusables[focusables.length - 1]
  const active = document.activeElement as HTMLElement | null
  if (e.shiftKey) {
    if (!active || active === first || !container.contains(active)) {
      e.preventDefault()
      last.focus()
    }
  } else if (!active || active === last || !container.contains(active)) {
    e.preventDefault()
    first.focus()
  }
}

function onKeydown(e: KeyboardEvent) {
  if (!props.show || !isTopOverlay(modalId)) return
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopImmediatePropagation()
    requestClose()
  } else if (e.key === 'Tab') {
    trapTab(e)
  }
}

function openModal() {
  confirmDiscardVisible.value = false
  previouslyFocused = document.activeElement instanceof HTMLElement ? document.activeElement : null
  pushOverlay(modalId, 'modal')
  window.addEventListener('keydown', onKeydown)
  nextTick(() => {
    const container = dialogRef.value
    if (!container) return
    const first = container.querySelector<HTMLElement>(FOCUSABLE_SELECTOR)
    if (first) {
      first.focus({ preventScroll: true })
    } else {
      container.focus({ preventScroll: true })
    }
  })
}

function closeModal() {
  window.removeEventListener('keydown', onKeydown)
  popOverlay(modalId)
  confirmDiscardVisible.value = false
  if (previouslyFocused && document.contains(previouslyFocused)) {
    previouslyFocused.focus({ preventScroll: true })
  }
  previouslyFocused = null
}

watch(
  () => props.show,
  (open) => {
    if (open) {
      openModal()
    } else {
      closeModal()
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  closeModal()
})
</script>
