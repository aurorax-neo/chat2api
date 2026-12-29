<template>
  <TablePageLayout
    title="全站用量明细"
    subtitle="按用户、分组与模型检索所有 API 请求 Token、状态码与费用日志"
    :refreshing="loading"
    :show-refresh="true"
    @refresh="load()"
  >
    <template #filters>
      <div class="relative w-full sm:w-56">
        <Icon name="search" size="xs" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
        <input
          v-model.trim="filters.model"
          type="text"
          placeholder="按模型筛选..."
          class="input pl-8"
          @keyup.enter="load(1)"
        />
      </div>
      <UiSelect
        :model-value="filters.user_id"
        :options="userFilterOptions"
        :searchable="true"
        search-placeholder="输入邮箱远程检索用户..."
        width-class="w-full sm:w-52"
        @search="onUserSearch"
        @update:model-value="onSelectUser"
      />
      <UiSelect
        :model-value="filters.group_id"
        :options="groupFilterOptions"
        width-class="w-full sm:w-44"
        @update:model-value="(v) => { filters.group_id = Number(v) || 0; load(1) }"
      />
      <button type="button" class="btn-secondary" @click="load(1)">查询</button>
    </template>

    <table class="min-w-full text-sm">
      <thead class="table-head">
        <tr>
          <th class="px-5 py-3">时间</th>
          <th class="px-4 py-3">用户 / Key</th>
          <th class="px-4 py-3">分组 / 账号</th>
          <th class="px-4 py-3">模型 / 接口</th>
          <th class="px-4 py-3">Tokens</th>
          <th class="px-4 py-3">状态 / 延迟</th>
          <th class="px-5 py-3 text-right">费用</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading && items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-xs text-muted-foreground">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无用量记录</td>
        </tr>
        <tr v-for="l in items" :key="l.id" class="table-row">
          <td class="num whitespace-nowrap px-5 py-3 text-xs text-muted-foreground">{{ formatDateTime(l.created_at) }}</td>
          <td class="px-4 py-3 text-xs">
            <div class="text-foreground">{{ l.user_email || `User #${l.user_id}` }}</div>
            <div class="text-muted-foreground">{{ l.api_key_name || `Key #${l.api_key_id}` }}</div>
          </td>
          <td class="px-4 py-3 text-xs">
            <div class="text-foreground">{{ l.group_name || `#${l.group_id}` }}</div>
            <div class="num font-mono text-[11px] text-muted-foreground">Acc #{{ l.account_id }}</div>
          </td>
          <td class="px-4 py-3 font-mono text-xs">
            <div class="font-semibold text-foreground">{{ l.model || '—' }}</div>
            <div class="text-[11px] text-muted-foreground">{{ l.request_path }}</div>
          </td>
          <td class="num px-4 py-3 font-mono text-xs">
            <div class="text-foreground">{{ formatTokens(l.total_tokens) }}</div>
            <div class="text-[11px] text-muted-foreground">{{ l.input_tokens }} / {{ l.output_tokens }}</div>
          </td>
          <td class="num px-4 py-3 font-mono text-xs">
            <span
              class="inline-flex rounded-full border px-2 py-0.5 text-[11px] font-medium"
              :class="statusClass(l.status_code)"
            >
              {{ l.status_code > 0 ? l.status_code : '—' }}
            </span>
            <span class="ml-1.5 text-muted-foreground">{{ l.duration_ms }}ms</span>
          </td>
          <td class="num px-5 py-3 text-right font-mono text-xs font-medium text-primary">
            {{ formatUSD(l.cost_usd) }}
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
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { adminApi } from '@/api/admin'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import UiSelect from '@/components/ui/UiSelect.vue'
import { useToastStore } from '@/stores/toast'
import type { Group, UsageLog, User } from '@/types/api'
import { formatDateTime, formatTokens, formatUSD } from '@/utils/format'

const toast = useToastStore()
const loading = ref(false)
const items = ref<UsageLog[]>([])
const groups = ref<Group[]>([])
const users = ref<User[]>([])
const pinnedUser = ref<User | null>(null)
const page = ref(1)
const pageSize = ref(20)
const pages = ref(1)
const total = ref(0)
const filters = reactive({ model: '', group_id: 0, user_id: 0 })

let searchTimer: ReturnType<typeof setTimeout> | null = null
let userSearchSeq = 0
let loadSeq = 0

const groupFilterOptions = computed(() => [
  { label: '全部分组', value: 0 },
  ...groups.value.map((g) => ({ label: g.name, value: g.id })),
])

const userFilterOptions = computed(() => {
  const list = [...users.value]
  if (pinnedUser.value && !list.some((u) => u.id === pinnedUser.value?.id)) {
    list.unshift(pinnedUser.value)
  }
  return [
    { label: '全部用户', value: 0 },
    ...list.map((u) => ({
      label: u.email,
      value: u.id,
      description: u.username ? `${u.username} · #${u.id}` : `#${u.id}`,
    })),
  ]
})

function onSelectUser(v: string | number) {
  const uid = Number(v) || 0
  filters.user_id = uid
  pinnedUser.value = uid > 0 ? users.value.find((u) => u.id === uid) || pinnedUser.value : null
  void load(1)
}

function onUserSearch(q: string) {
  if (searchTimer) clearTimeout(searchTimer)
  const seq = ++userSearchSeq
  searchTimer = setTimeout(async () => {
    try {
      const res = await adminApi.listUsers({ page: 1, page_size: 200, search: q.trim() || undefined })
      if (seq === userSearchSeq) {
        users.value = res.items
      }
    } catch {
      // ignore transient search failure
    }
  }, 220)
}

function statusClass(code: number): string {
  if (!code || code <= 0) return 'border-border bg-muted text-muted-foreground'
  if (code < 400) return 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
  if (code < 500) return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
  return 'border-destructive/30 bg-destructive/10 text-destructive'
}

async function load(p = page.value) {
  const seq = ++loadSeq
  loading.value = true
  try {
    const res = await adminApi.listUsage({
      page: p,
      page_size: pageSize.value,
      model: filters.model || undefined,
      group_id: filters.group_id || undefined,
      user_id: filters.user_id || undefined,
    })
    if (seq !== loadSeq) return
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
  } catch (err) {
    if (seq !== loadSeq) return
    toast.error(err instanceof Error ? err.message : '加载全站用量失败')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

onMounted(async () => {
  try {
    const [g, u] = await Promise.all([
      adminApi.listAllGroups(),
      adminApi.listUsers({ page: 1, page_size: 200 }),
      load(1),
    ])
    groups.value = g
    users.value = u.items
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载分组列表失败')
  }
})

onBeforeUnmount(() => {
  if (searchTimer) clearTimeout(searchTimer)
})
</script>
