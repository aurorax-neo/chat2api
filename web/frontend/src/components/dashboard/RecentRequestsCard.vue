<template>
  <section class="card overflow-hidden">
    <div class="flex items-center justify-between gap-3 border-b border-border px-4 py-3.5 sm:px-5">
      <div class="flex items-center gap-2.5">
        <span class="flex h-7 w-7 items-center justify-center rounded-lg border border-border/70 bg-muted/60 text-foreground">
          <Icon name="clock" size="xs" />
        </span>
        <div>
          <h3 class="text-sm font-semibold text-foreground">{{ title }}</h3>
          <p class="text-[11px] text-muted-foreground">最近 8 条网关请求实时记录</p>
        </div>
      </div>

      <RouterLink
        :to="viewAllTo"
        draggable="false"
        class="btn-ghost btn-sm text-xs text-primary"
      >
        查看全部
        <Icon name="arrowRight" size="xs" />
      </RouterLink>
    </div>

    <div v-if="loading && items.length === 0" class="space-y-2 p-5">
      <div v-for="n in 4" :key="n" class="h-9 animate-pulse rounded-control bg-muted/60" />
    </div>

    <div v-else-if="items.length === 0" class="p-6">
      <div class="rounded-card border border-dashed border-border py-8 text-center text-xs text-muted-foreground">
        暂无网关调用记录
      </div>
    </div>

    <div v-else class="overflow-x-auto">
      <table class="min-w-full text-sm">
        <thead class="table-head">
          <tr>
            <th class="px-4 py-2.5">时间</th>
            <th class="px-4 py-2.5">模型 / 端点</th>
            <th v-if="showUser" class="px-4 py-2.5">用户 / Key</th>
            <th v-if="showAccount" class="px-4 py-2.5">账号</th>
            <th class="px-4 py-2.5">状态</th>
            <th class="px-4 py-2.5">耗时</th>
            <th class="px-4 py-2.5">Tokens</th>
            <th class="px-4 py-2.5">费用</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in items" :key="row.id" class="table-row text-xs">
            <td class="num whitespace-nowrap px-4 py-2.5 font-mono text-muted-foreground" :title="formatDateTime(row.created_at)">
              {{ formatDateTime(row.created_at) }}
            </td>
            <td class="px-4 py-2.5">
              <div class="flex items-center gap-1.5">
                <span class="max-w-[180px] truncate font-mono font-medium text-foreground">{{ row.model || '—' }}</span>
                <span v-if="row.stream" class="rounded bg-muted px-1 py-0.5 text-[10px] text-muted-foreground">SSE</span>
              </div>
              <div class="truncate font-mono text-[11px] text-muted-foreground">{{ row.request_path || '/v1/responses' }}</div>
            </td>
            <td v-if="showUser" class="px-4 py-2.5">
              <div class="max-w-[160px] truncate text-foreground">{{ row.user_email || `#${row.user_id}` }}</div>
              <div class="max-w-[160px] truncate text-[11px] text-muted-foreground">{{ row.api_key_name || '—' }}</div>
            </td>
            <td v-if="showAccount" class="num whitespace-nowrap px-4 py-2.5 font-mono text-muted-foreground">
              {{ row.account_id ? `#${row.account_id}` : '—' }}
            </td>
            <td class="whitespace-nowrap px-4 py-2.5">
              <span
                class="num inline-flex items-center rounded-full border px-2 py-0.5 font-mono text-[11px] font-medium"
                :class="statusClass(row.status_code)"
              >
                {{ row.status_code > 0 ? row.status_code : '—' }}
              </span>
            </td>
            <td class="num whitespace-nowrap px-4 py-2.5 font-mono text-muted-foreground">
              {{ row.duration_ms ? `${row.duration_ms}ms` : '—' }}
            </td>
            <td class="num whitespace-nowrap px-4 py-2.5 font-mono text-foreground">
              {{ formatTokens(row.total_tokens) }}
            </td>
            <td class="num whitespace-nowrap px-4 py-2.5 font-mono font-medium text-foreground">
              {{ formatUSD(row.cost_usd) }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<script setup lang="ts">
import { RouterLink } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import type { UsageLog } from '@/types/api'
import { formatDateTime, formatTokens, formatUSD } from '@/utils/format'

withDefaults(
  defineProps<{
    title?: string
    items: UsageLog[]
    loading?: boolean
    viewAllTo: string
    showUser?: boolean
    showAccount?: boolean
  }>(),
  {
    title: '近期请求流',
    loading: false,
    showUser: true,
    showAccount: true,
  },
)

function statusClass(code: number): string {
  if (!code || code <= 0) return 'border-border bg-muted text-muted-foreground'
  if (code < 400) return 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
  if (code < 500) return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
  return 'border-destructive/30 bg-destructive/10 text-destructive'
}
</script>
