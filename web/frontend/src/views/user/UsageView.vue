<template>
  <TablePageLayout
    title="用量记录"
    subtitle="查看个人 API 调用明细、Token 消耗与延迟"
    :refreshing="loading"
    :show-refresh="true"
    @refresh="load()"
  >
    <template #filters>
      <div class="relative w-full sm:w-64">
        <Icon name="search" size="xs" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
        <input
          v-model.trim="filters.model"
          type="text"
          placeholder="按模型名筛选（如 gpt-5）..."
          class="input pl-8"
          @keyup.enter="load(1)"
        />
      </div>
      <button type="button" class="btn-secondary" @click="load(1)">筛选</button>
    </template>

    <table class="min-w-full text-sm">
      <thead class="table-head">
        <tr>
          <th class="px-5 py-3">时间</th>
          <th class="px-4 py-3">模型 / 接口</th>
          <th class="px-4 py-3">API Key / 分组</th>
          <th class="px-4 py-3">Tokens (入/出)</th>
          <th class="px-4 py-3">费用</th>
          <th class="px-4 py-3">状态 / 耗时</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading && items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-xs text-muted-foreground">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无调用记录</td>
        </tr>
        <tr v-for="log in items" :key="log.id" class="table-row">
          <td class="num whitespace-nowrap px-5 py-3 text-xs text-muted-foreground">{{ formatDateTime(log.created_at) }}</td>
          <td class="px-4 py-3">
            <div class="font-mono text-xs font-semibold text-foreground">{{ log.model || '—' }}</div>
            <div class="font-mono text-[11px] text-muted-foreground">{{ log.request_path }} {{ log.stream ? '· SSE' : '' }}</div>
          </td>
          <td class="px-4 py-3 text-xs">
            <div class="text-foreground">{{ log.api_key_name || `#${log.api_key_id}` }}</div>
            <div class="text-[11px] text-muted-foreground">{{ log.group_name || `Group #${log.group_id}` }}</div>
          </td>
          <td class="num px-4 py-3 font-mono text-xs">
            <div class="font-semibold text-foreground">{{ formatTokens(log.total_tokens) }}</div>
            <div class="text-[11px] text-muted-foreground">{{ log.input_tokens }} / {{ log.output_tokens }}</div>
          </td>
          <td class="num px-4 py-3 font-mono text-xs font-medium text-primary">
            {{ formatUSD(log.cost_usd) }}
          </td>
          <td class="num px-4 py-3 font-mono text-xs">
            <span
              class="inline-flex rounded-full border px-2 py-0.5 text-[11px] font-medium"
              :class="statusClass(log.status_code)"
            >
              {{ log.status_code > 0 ? log.status_code : '—' }}
            </span>
            <span class="ml-1.5 text-muted-foreground">{{ log.duration_ms }}ms</span>
          </td>
        </tr>
      </tbody>
    </table>

    <template #pagination>
      <Pagination
        :page="page"
        :pages="pages"
        :total="total"
        :page-size="pageSize"
        @change="load"
        @update:page-size="(s) => { pageSize = s; load(1) }"
      />
    </template>
  </TablePageLayout>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { userApi } from '@/api/user'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import { useToastStore } from '@/stores/toast'
import type { UsageLog } from '@/types/api'
import { formatDateTime, formatTokens, formatUSD } from '@/utils/format'

const toast = useToastStore()
const loading = ref(false)
const items = ref<UsageLog[]>([])
const page = ref(1)
const pageSize = ref(20)
const pages = ref(1)
const total = ref(0)
const filters = reactive({ model: '' })

function statusClass(code: number): string {
  if (!code || code <= 0) return 'border-border bg-muted text-muted-foreground'
  if (code < 400) return 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
  if (code < 500) return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
  return 'border-destructive/30 bg-destructive/10 text-destructive'
}

let loadSeq = 0

async function load(p = page.value) {
  const seq = ++loadSeq
  loading.value = true
  try {
    const res = await userApi.listUsage({
      page: p,
      page_size: pageSize.value,
      model: filters.model || undefined,
    })
    if (seq !== loadSeq) return
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
  } catch (err) {
    if (seq !== loadSeq) return
    toast.error(err instanceof Error ? err.message : '加载用量记录失败')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

onMounted(() => void load(1))
</script>
