<template>
  <label
    v-if="label || description"
    class="inline-flex select-none items-center gap-2.5"
    :class="disabled ? 'cursor-not-allowed opacity-55' : 'cursor-pointer'"
  >
    <button
      type="button"
      role="switch"
      :aria-checked="modelValue"
      :aria-label="label"
      :disabled="disabled"
      class="relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
      :class="modelValue ? 'border-primary bg-primary' : 'border-border bg-muted'"
      @click="toggle"
    >
      <span
        class="pointer-events-none block h-3.5 w-3.5 rounded-full shadow-sm transition-transform duration-150"
        :class="modelValue ? 'translate-x-[17px] bg-primary-foreground' : 'translate-x-[2px] bg-background ring-1 ring-border'"
      />
    </button>
    <span class="min-w-0">
      <span v-if="label" class="block text-sm font-medium leading-tight text-foreground">{{ label }}</span>
      <span v-if="description" class="mt-0.5 block text-xs text-muted-foreground">{{ description }}</span>
    </span>
  </label>

  <button
    v-else
    type="button"
    role="switch"
    :aria-checked="modelValue"
    :disabled="disabled"
    class="relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-55"
    :class="modelValue ? 'border-primary bg-primary' : 'border-border bg-muted'"
    @click="toggle"
  >
    <span
      class="pointer-events-none block h-3.5 w-3.5 rounded-full shadow-sm transition-transform duration-150"
      :class="modelValue ? 'translate-x-[17px] bg-primary-foreground' : 'translate-x-[2px] bg-background ring-1 ring-border'"
    />
  </button>
</template>

<script setup lang="ts">
const props = withDefaults(
  defineProps<{
    modelValue: boolean
    disabled?: boolean
    label?: string
    description?: string
  }>(),
  { disabled: false },
)

const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

function toggle() {
  if (props.disabled) return
  emit('update:modelValue', !props.modelValue)
}
</script>
