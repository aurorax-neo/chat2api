<template>
  <TablePageLayout title="全站用量明细" subtitle="按用户、分组与模型检索所有 API 请求 Token 与费用日志">
    <template #actions>
      <button type="button" class="btn-secondary btn-sm" @click="load(1)">
        <Icon name="refresh" size="xs" /> 刷新
      </button>
    </template>

    <template #filters>
      <input
        v-model.trim="filters.model"
        type="text"
        placeholder="按模型筛选..."
        class="input w-48"
        @keyup.enter="load(1)"
      />
      <select v-model.number="filters.group_id" class="input w-44" @change="load(1)">
        <option :value="0">全部分组</option>
        <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option>
      </select>
      <button type="button" class="btn-secondary btn-sm" @click="load(1)">查询</button>
    </template>

    <table class="min-w-full text-sm">
      <thead class="table-head">
        <tr>
          <th class="px-5 py-3">时间</th>
          <th class="px-4 py-3">用户 / Key</th>
          <th class="px-4 py-3">分组 / 账号</th>
          <th class="px-4 py-3">模型 / 接口</th>
          <th class="px-4 py-3">Tokens</th>
          <th class="px-4 py-3">费用 / 延迟</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading">
          <td colspan="6" class="px-5 py-10 text-center text-gray-400">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-gray-400">暂无用量记录</td>
        </tr>
        <tr v-for="l in items" :key="l.id" class="table-row">
          <td class="px-5 py-3 text-xs text-gray-500">{{ formatDateTime(l.created_at) }}</td>
          <td class="px-4 py-3 text-xs">
            <div class="text-gray-900 dark:text-white">{{ l.user_email || `User #${l.user_id}` }}</div>
            <div class="text-gray-400">{{ l.api_key_name || `Key #${l.api_key_id}` }}</div>
          </td>
          <td class="px-4 py-3 text-xs">
            <div>{{ l.group_name || `#${l.group_id}` }}</div>
            <div class="font-mono text-[11px] text-gray-400">Acc #{{ l.account_id }}</div>
          </td>
          <td class="px-4 py-3 font-mono text-xs">
            <div class="font-semibold text-gray-900 dark:text-white">{{ l.model || '—' }}</div>
            <div class="text-[11px] text-gray-400">{{ l.request_path }}</div>
          </td>
          <td class="px-4 py-3 font-mono text-xs">
            <div>{{ formatTokens(l.total_tokens) }}</div>
            <div class="text-[11px] text-gray-400">{{ l.input_tokens }} / {{ l.output_tokens }}</div>
          </td>
          <td class="px-4 py-3 font-mono text-xs">
            <div class="text-primary-600 dark:text-primary-400">{{ formatUSD(l.cost_usd) }}</div>
            <div class="text-[11px] text-gray-400">{{ l.status_code }} · {{ l.duration_ms }}ms</div>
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
import { adminApi } from '@/api/admin'
import type { Group, UsageLog } from '@/types/api'
import { formatDateTime, formatTokens, formatUSD } from '@/utils/format'

const loading = ref(false)
const items = ref<UsageLog[]>([])
const groups = ref<Group[]>([])
const page = ref(1)
const pages = ref(1)
const total = ref(0)
const filters = reactive({ model: '', group_id: 0 })

async function load(p = page.value) {
  loading.value = true
  try {
    const res = await adminApi.listUsage({
      page: p,
      page_size: 20,
      model: filters.model || undefined,
      group_id: filters.group_id || undefined,
    })
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
  } finally {
    loading.value = false
  }
}

onMounted(async () => {
  const [g] = await Promise.all([adminApi.listAllGroups(), load(1)])
  groups.value = g
})
</script>
