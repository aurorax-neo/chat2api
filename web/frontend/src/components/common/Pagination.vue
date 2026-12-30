<template>
  <div
    v-if="total > 0"
    class="pagination-bar flex flex-wrap items-center justify-between gap-3 border-t border-border bg-muted/20 px-4 py-3 text-xs text-muted-foreground sm:px-5"
  >
    <div class="flex flex-wrap items-center gap-3">
      <span class="num whitespace-nowrap">
        共 <strong class="font-semibold text-foreground">{{ total.toLocaleString('en-US') }}</strong> 条，第
        <strong class="font-semibold text-foreground">{{ page }}</strong> / {{ Math.max(pages, 1) }} 页
      </span>
      <div v-if="pageSize !== undefined" class="flex items-center gap-1.5 whitespace-nowrap">
        <span>每页</span>
        <UiSelect
          :model-value="pageSize"
          :options="sizeOptions"
          size="sm"
          width-class="w-[84px]"
          @update:model-value="onSizeChange"
        />
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-1.5">
      <button
        type="button"
        class="btn-secondary h-8 w-8 p-0"
        :disabled="page <= 1"
        aria-label="上一页"
        @click="emit('change', page - 1)"
      >
        <Icon name="chevronLeft" size="xs" />
      </button>

      <template v-for="(item, idx) in pageItems" :key="`${item}-${idx}`">
        <span v-if="item === '...'" class="px-1.5 text-muted-foreground">…</span>
        <button
          v-else
          type="button"
          class="num inline-flex h-8 min-w-[2rem] items-center justify-center rounded-control border px-2 text-xs font-medium transition-colors"
          :class="
            item === page
              ? 'border-primary bg-primary text-primary-foreground'
              : 'border-border bg-card text-foreground hover:bg-muted/70'
          "
          @click="item !== page && emit('change', item)"
        >
          {{ item }}
        </button>
      </template>

      <button
        type="button"
        class="btn-secondary h-8 w-8 p-0"
        :disabled="page >= pages"
        aria-label="下一页"
        @click="emit('change', page + 1)"
      >
        <Icon name="chevronRight" size="xs" />
      </button>

      <form
        v-if="pages > 1"
        class="ml-1 flex shrink-0 items-center gap-1.5 whitespace-nowrap"
        @submit.prevent="submitJump"
      >
        <span>跳至</span>
        <input
          v-model="jumpInput"
          type="number"
          min="1"
          :max="pages"
          aria-label="跳转页码"
          class="input pagination-jump"
        />
        <span>页</span>
        <button type="submit" class="btn-secondary h-8 px-2 text-xs">跳转</button>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import UiSelect from '@/components/ui/UiSelect.vue'

const props = withDefaults(
  defineProps<{
    page: number
    pages: number
    total: number
    pageSize?: number
    pageSizeOptions?: number[]
  }>(),
  {
    pageSizeOptions: () => [10, 20, 50, 100],
  },
)

const emit = defineEmits<{
  change: [page: number]
  'update:pageSize': [size: number]
}>()

const jumpInput = ref(String(props.page))

watch(
  () => props.page,
  (val) => {
    jumpInput.value = String(val)
  },
)

const sizeOptions = computed(() =>
  props.pageSizeOptions.map((n) => ({ label: `${n} 条`, value: n })),
)

const pageItems = computed<Array<number | '...'>>(() => {
  const totalPages = Math.max(props.pages, 1)
  const cur = Math.min(Math.max(props.page, 1), totalPages)
  if (totalPages <= 7) {
    return Array.from({ length: totalPages }, (_, i) => i + 1)
  }
  const set = new Set<number>([1, totalPages, cur, cur - 1, cur + 1])
  if (cur <= 3) {
    set.add(2)
    set.add(3)
    set.add(4)
  }
  if (cur >= totalPages - 2) {
    set.add(totalPages - 1)
    set.add(totalPages - 2)
    set.add(totalPages - 3)
  }
  const sorted = Array.from(set)
    .filter((n) => n >= 1 && n <= totalPages)
    .sort((a, b) => a - b)

  const out: Array<number | '...'> = []
  for (let i = 0; i < sorted.length; i++) {
    if (i > 0 && sorted[i] - sorted[i - 1] > 1) {
      out.push('...')
    }
    out.push(sorted[i])
  }
  return out
})

function onSizeChange(val: string | number) {
  const n = Number(val)
  if (Number.isFinite(n) && n > 0) {
    emit('update:pageSize', n)
  }
}

function submitJump() {
  const target = Math.floor(Number(jumpInput.value))
  if (!Number.isFinite(target) || target < 1) return
  const clamped = Math.min(Math.max(target, 1), Math.max(props.pages, 1))
  jumpInput.value = String(clamped)
  if (clamped !== props.page) {
    emit('change', clamped)
  }
}
</script>
