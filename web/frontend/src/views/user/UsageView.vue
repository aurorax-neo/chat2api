<template>
  <TablePageLayout title="用量记录" subtitle="查看个人 API 调用明细、Token 消耗与延迟">
    <template #actions>
      <button type="button" class="btn-secondary btn-sm" @click="load(1)">
        <Icon name="refresh" size="xs" /> 刷新
      </button>
    </template>

    <template #filters>
      <input
        v-model.trim="filters.model"
        type="text"
        placeholder="按模型名筛选（如 gpt-5）..."
        class="input max-w-xs"
        @keyup.enter="load(1)"
      />
      <button type="button" class="btn-secondary btn-sm" @click="load(1)">筛选</button>
    </template>

    <table class="min-w-full text-sm">
      <thead class="table-head">
        <tr>
          <th class="px-5 py-3">时间</th>
          <th class="px-4 py-3">模型 / 接口</th>
          <th class="px-4 py-3">API Key / 分组</th>
          <th class="px-4 py-3">Tokens (入/出)</th>
          <th class="px-4 py-3">费用</th>
          <th class="px-4 py-3">耗时 / 状态</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading">
          <td colspan="6" class="px-5 py-10 text-center text-gray-400">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-gray-400">暂无调用记录</td>
        </tr>
        <tr v-for="log in items" :key="log.id" class="table-row">
          <td class="px-5 py-3 text-xs text-gray-500 dark:text-dark-400">{{ formatDateTime(log.created_at) }}</td>
          <td class="px-4 py-3">
            <div class="font-mono text-xs font-semibold text-gray-900 dark:text-white">{{ log.model || '—' }}</div>
            <div class="font-mono text-[11px] text-gray-400">{{ log.request_path }} {{ log.stream ? '· SSE' : '' }}</div>
          </td>
          <td class="px-4 py-3 text-xs">
            <div class="text-gray-800 dark:text-gray-200">{{ log.api_key_name || `#${log.api_key_id}` }}</div>
            <div class="text-[11px] text-gray-400">{{ log.group_name || `Group #${log.group_id}` }}</div>
          </td>
          <td class="px-4 py-3 font-mono text-xs">
            <div class="font-semibold text-gray-900 dark:text-white">{{ formatTokens(log.total_tokens) }}</div>
            <div class="text-[11px] text-gray-400">{{ log.input_tokens }} / {{ log.output_tokens }}</div>
          </td>
          <td class="px-4 py-3 font-mono text-xs text-primary-600 dark:text-primary-400">
            {{ formatUSD(log.cost_usd) }}
          </td>
          <td class="px-4 py-3 font-mono text-xs">
            <span :class="log.status_code < 400 ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-500'">
              {{ log.status_code }}
            </span>
            <span class="ml-1.5 text-gray-400">{{ log.duration_ms }}ms</span>
          </td>
        </tr>
      </tbody>
    </table>

    <template #pagination>
      <Pagination :page="page" :pages="pages" :total="total" @change="load" />
    </template>
  </TablePageLayout>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import { userApi } from '@/api/user'
import type { UsageLog } from '@/types/api'
import { formatDateTime, formatTokens, formatUSD } from '@/utils/format'

const loading = ref(false)
const items = ref<UsageLog[]>([])
const page = ref(1)
const pages = ref(1)
const total = ref(0)
const filters = reactive({ model: '' })

async function load(p = page.value) {
  loading.value = true
  try {
    const res = await userApi.listUsage({
      page: p,
      page_size: 20,
      model: filters.model || undefined,
    })
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
  } finally {
    loading.value = false
  }
}

onMounted(() => void load(1))
</script>
