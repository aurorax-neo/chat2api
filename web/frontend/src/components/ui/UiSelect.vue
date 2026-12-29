<template>
  <div ref="rootRef" class="relative inline-block" :class="widthClass">
    <button
      ref="triggerRef"
      type="button"
      role="combobox"
      :aria-expanded="open"
      aria-haspopup="listbox"
      :disabled="disabled"
      class="ui-select-trigger flex w-full select-none items-center justify-between gap-2 rounded-control border border-input bg-card px-3 text-left text-foreground transition-colors hover:border-ring/60 focus-visible:border-ring focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/20 disabled:cursor-not-allowed disabled:bg-muted/60 disabled:text-muted-foreground disabled:opacity-60"
      :class="[sizeClass, open ? 'border-ring ring-2 ring-ring/20' : '']"
      @click="toggle"
      @keydown="onTriggerKeydown"
    >
      <span class="min-w-0 flex-1 truncate" :class="selectedOption ? 'text-foreground' : 'text-muted-foreground'">
        {{ selectedOption ? selectedOption.label : placeholder }}
      </span>
      <Icon
        name="chevronDown"
        size="xs"
        class="text-muted-foreground transition-transform duration-150"
        :class="open ? 'rotate-180 text-foreground' : ''"
      />
    </button>

    <Teleport to="body">
      <div
        v-if="open"
        ref="panelRef"
        role="listbox"
        :style="panelStyle"
        class="fixed z-[1700] flex flex-col overflow-hidden rounded-card border border-border bg-popover text-popover-foreground shadow-overlay"
      >
        <div v-if="showSearch" class="border-b border-border p-2">
          <div class="relative">
            <Icon
              name="search"
              size="xs"
              class="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-muted-foreground"
            />
            <input
              ref="searchInputRef"
              v-model="query"
              type="text"
              :placeholder="searchPlaceholder"
              class="h-8 w-full rounded-control border border-input bg-background pl-8 pr-2.5 text-xs text-foreground placeholder:text-muted-foreground focus:border-ring focus:outline-none"
              @keydown="onPanelKeydown"
            />
          </div>
        </div>

        <div class="max-h-64 overflow-y-auto p-1 [overscroll-behavior-y:contain]">
          <div v-if="filteredOptions.length === 0" class="px-3 py-4 text-center text-xs text-muted-foreground">
            无匹配选项
          </div>
          <button
            v-for="(opt, idx) in filteredOptions"
            :key="String(opt.value)"
            type="button"
            role="option"
            :data-opt-idx="idx"
            :aria-selected="isSelected(opt.value)"
            :disabled="opt.disabled"
            class="flex w-full select-none items-center justify-between gap-2 rounded-control px-2.5 py-2 text-left text-[13px] transition-colors disabled:cursor-not-allowed disabled:opacity-45"
            :class="[
              isSelected(opt.value)
                ? 'bg-accent font-medium text-accent-foreground'
                : idx === activeIdx
                  ? 'bg-muted/80 text-foreground'
                  : 'text-foreground hover:bg-muted/70',
            ]"
            @mouseenter="activeIdx = idx"
            @click="selectOption(opt)"
          >
            <div class="min-w-0 flex-1">
              <div class="truncate">{{ opt.label }}</div>
              <div v-if="opt.description" class="truncate text-[11px] text-muted-foreground">{{ opt.description }}</div>
            </div>
            <Icon v-if="isSelected(opt.value)" name="check" size="xs" class="text-primary" />
          </button>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch, type CSSProperties } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { isTopOverlay, popOverlay, pushOverlay } from '@/lib/overlayStack'

export interface UiSelectOption {
  label: string
  value: string | number
  description?: string
  disabled?: boolean
}

const props = withDefaults(
  defineProps<{
    modelValue: string | number
    options: UiSelectOption[]
    placeholder?: string
    disabled?: boolean
    searchable?: boolean
    searchPlaceholder?: string
    size?: 'sm' | 'md'
    widthClass?: string
  }>(),
  {
    placeholder: '请选择',
    disabled: false,
    searchable: false,
    searchPlaceholder: '搜索选项...',
    size: 'md',
    widthClass: 'w-full',
  },
)

const emit = defineEmits<{
  'update:modelValue': [value: string | number]
  search: [query: string]
}>()

const overlayId = Symbol('UiSelect')
const rootRef = ref<HTMLElement | null>(null)
const triggerRef = ref<HTMLButtonElement | null>(null)
const panelRef = ref<HTMLElement | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)

const open = ref(false)
const query = ref('')
const activeIdx = ref(-1)
const panelStyle = ref<CSSProperties>({})

const sizeClass = computed(() =>
  props.size === 'sm' ? 'h-8 text-xs' : 'h-10 text-sm max-sm:h-11',
)

const showSearch = computed(() => props.searchable || props.options.length >= 9)

const selectedOption = computed(() =>
  props.options.find((opt) => String(opt.value) === String(props.modelValue)),
)

const filteredOptions = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return props.options
  return props.options.filter(
    (opt) =>
      opt.label.toLowerCase().includes(q) ||
      (opt.description && opt.description.toLowerCase().includes(q)) ||
      String(opt.value).toLowerCase().includes(q),
  )
})

watch(query, (val) => {
  activeIdx.value = filteredOptions.value.length > 0 ? 0 : -1
  emit('search', val)
})

function isSelected(val: string | number): boolean {
  return String(val) === String(props.modelValue)
}

function updatePosition() {
  const trigger = triggerRef.value
  if (!trigger) return
  const rect = trigger.getBoundingClientRect()
  const vw = window.innerWidth
  const vh = window.innerHeight
  const minW = Math.max(rect.width, 160)
  const maxW = Math.min(Math.max(minW, 340), vw - 16)
  const left = Math.min(Math.max(8, rect.left), vw - minW - 8)
  const estHeight = Math.min(312, filteredOptions.value.length * 38 + (showSearch.value ? 52 : 12))
  const spaceBelow = vh - rect.bottom - 8
  const spaceAbove = rect.top - 8
  const openUpward = spaceBelow < Math.min(estHeight, 220) && spaceAbove > spaceBelow

  panelStyle.value = {
    left: `${left}px`,
    minWidth: `${minW}px`,
    maxWidth: `${maxW}px`,
    ...(openUpward
      ? { bottom: `${vh - rect.top + 4}px` }
      : { top: `${rect.bottom + 4}px` }),
  }
}

function openDropdown() {
  if (props.disabled || open.value) return
  open.value = true
  query.value = ''
  const selectedIdx = props.options.findIndex((opt) => isSelected(opt.value) && !opt.disabled)
  activeIdx.value = selectedIdx >= 0 ? selectedIdx : props.options.findIndex((opt) => !opt.disabled)
  pushOverlay(overlayId, 'menu')
  updatePosition()
  attachListeners()
  nextTick(() => {
    updatePosition()
    if (showSearch.value) {
      searchInputRef.value?.focus({ preventScroll: true })
    }
  })
}

function closeDropdown(restoreFocus = false) {
  if (!open.value) return
  open.value = false
  popOverlay(overlayId)
  detachListeners()
  if (restoreFocus) {
    triggerRef.value?.focus({ preventScroll: true })
  }
}

function toggle() {
  if (open.value) {
    closeDropdown(false)
  } else {
    openDropdown()
  }
}

function selectOption(opt: UiSelectOption) {
  if (opt.disabled) return
  emit('update:modelValue', opt.value)
  closeDropdown(true)
}

function scrollActiveIntoView() {
  nextTick(() => {
    if (!panelRef.value || activeIdx.value < 0) return
    const el = panelRef.value.querySelector<HTMLElement>(`[data-opt-idx="${activeIdx.value}"]`)
    el?.scrollIntoView?.({ block: 'nearest' })
  })
}

watch(
  () => filteredOptions.value.length,
  (len) => {
    if (len === 0) {
      activeIdx.value = -1
    } else if (activeIdx.value < 0 || activeIdx.value >= len) {
      activeIdx.value = filteredOptions.value.findIndex((o) => !o.disabled)
    }
  },
)

function moveActive(delta: number) {
  const list = filteredOptions.value
  if (list.length === 0) return
  let next = activeIdx.value
  if (next < 0 || next >= list.length) next = 0
  for (let i = 0; i < list.length; i++) {
    next = (next + delta + list.length) % list.length
    if (!list[next].disabled) {
      activeIdx.value = next
      scrollActiveIntoView()
      return
    }
  }
}

function onTriggerKeydown(e: KeyboardEvent) {
  if (props.disabled) return
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    if (!open.value) {
      openDropdown()
    } else {
      moveActive(e.key === 'ArrowDown' ? 1 : -1)
    }
  } else if (e.key === 'Enter' || e.key === ' ') {
    if (!open.value) {
      e.preventDefault()
      openDropdown()
    } else if (activeIdx.value >= 0 && filteredOptions.value[activeIdx.value]) {
      e.preventDefault()
      selectOption(filteredOptions.value[activeIdx.value])
    }
  }
}

function onPanelKeydown(e: KeyboardEvent) {
  if (e.isComposing) return
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    moveActive(1)
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    moveActive(-1)
  } else if (e.key === 'Home') {
    e.preventDefault()
    activeIdx.value = filteredOptions.value.findIndex((o) => !o.disabled)
    scrollActiveIntoView()
  } else if (e.key === 'End') {
    e.preventDefault()
    for (let i = filteredOptions.value.length - 1; i >= 0; i--) {
      if (!filteredOptions.value[i].disabled) {
        activeIdx.value = i
        scrollActiveIntoView()
        break
      }
    }
  } else if (e.key === 'Enter') {
    e.preventDefault()
    if (activeIdx.value >= 0 && filteredOptions.value[activeIdx.value]) {
      selectOption(filteredOptions.value[activeIdx.value])
    }
  }
}

function onWindowKeydown(e: KeyboardEvent) {
  if (!open.value) return
  if (e.key === 'Tab') {
    closeDropdown(showSearch.value)
    return
  }
  if (e.key === 'Escape' && isTopOverlay(overlayId)) {
    e.preventDefault()
    e.stopImmediatePropagation()
    closeDropdown(true)
    return
  }
  const searchFocused = showSearch.value && document.activeElement === searchInputRef.value
  if (!searchFocused && (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Home' || e.key === 'End' || e.key === 'Enter')) {
    e.stopPropagation()
    onPanelKeydown(e)
  }
}

function onOutsidePointer(e: MouseEvent) {
  const target = e.target as Node | null
  if (!target) return
  if (rootRef.value?.contains(target) || panelRef.value?.contains(target)) return
  closeDropdown(false)
}

function onReposition() {
  if (open.value) updatePosition()
}

function attachListeners() {
  window.addEventListener('keydown', onWindowKeydown, true)
  window.addEventListener('mousedown', onOutsidePointer, true)
  window.addEventListener('resize', onReposition, { passive: true })
  window.addEventListener('scroll', onReposition, true)
}

function detachListeners() {
  window.removeEventListener('keydown', onWindowKeydown, true)
  window.removeEventListener('mousedown', onOutsidePointer, true)
  window.removeEventListener('resize', onReposition)
  window.removeEventListener('scroll', onReposition, true)
}

onBeforeUnmount(() => {
  closeDropdown(false)
})
</script>
