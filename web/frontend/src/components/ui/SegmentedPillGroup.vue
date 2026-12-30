<template>
  <div
    role="tablist"
    :aria-label="ariaLabel"
    class="segmented-pill-group inline-flex max-w-full items-center gap-0.5 overflow-x-auto rounded-control border border-border bg-muted/75 p-0.5"
    :class="size === 'sm' ? 'h-8' : size === 'header' ? 'h-9' : 'h-10 max-sm:h-11'"
  >
    <button
      v-for="opt in options"
      :key="String(opt.value)"
      type="button"
      role="tab"
      :aria-selected="String(modelValue) === String(opt.value)"
      :disabled="opt.disabled"
      class="inline-flex h-full select-none items-center justify-center gap-1.5 whitespace-nowrap rounded-[calc(var(--radius-control)-2px)] px-2.5 font-medium transition-all duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/35 disabled:cursor-not-allowed disabled:opacity-45"
      :class="[
        size === 'md' ? 'text-[13px]' : 'text-xs',
        String(modelValue) === String(opt.value)
          ? 'bg-card text-foreground shadow-sm ring-1 ring-border/70'
          : 'text-muted-foreground hover:text-foreground',
      ]"
      @click="emit('update:modelValue', opt.value)"
    >
      <Icon v-if="opt.icon" :name="opt.icon" size="xs" />
      <span>{{ opt.label }}</span>
      <span
        v-if="opt.count !== undefined"
        class="num rounded-full px-1.5 py-0.5 text-[10px] leading-none"
        :class="
          String(modelValue) === String(opt.value)
            ? 'bg-muted text-foreground'
            : 'bg-background/60 text-muted-foreground'
        "
      >
        {{ opt.count }}
      </span>
    </button>
  </div>
</template>

<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'

export interface SegmentedOption {
  label: string
  value: string | number
  icon?: string
  count?: number
  disabled?: boolean
}

withDefaults(
  defineProps<{
    modelValue: string | number
    options: SegmentedOption[]
    size?: 'sm' | 'header' | 'md'
    ariaLabel?: string
  }>(),
  { size: 'md', ariaLabel: '选项切换' },
)

const emit = defineEmits<{ 'update:modelValue': [value: string | number] }>()
</script>
