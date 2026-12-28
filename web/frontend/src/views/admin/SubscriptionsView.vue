<template>
  <TablePageLayout title="分组订阅管理" subtitle="为用户分配分组订阅、延期、重置周期用量或撤销恢复">
    <template #actions>
      <button type="button" class="btn-primary btn-sm" @click="openAssign">
        <Icon name="plus" size="xs" /> 分配订阅
      </button>
    </template>

    <template #filters>
      <input
        v-model.trim="filters.search"
        type="text"
        placeholder="搜索用户邮箱、分组名或备注..."
        class="input max-w-xs"
        @keyup.enter="load(1)"
      />
      <select v-model="filters.status" class="input w-36" @change="load(1)">
        <option value="">全部状态</option>
        <option value="active">生效中</option>
        <option value="expired">已过期</option>
        <option value="revoked">已撤销</option>
      </select>
      <button type="button" class="btn-secondary btn-sm" @click="load(1)">查询</button>
    </template>

    <table class="min-w-full text-sm">
      <thead class="table-head">
        <tr>
          <th class="px-5 py-3">用户</th>
          <th class="px-4 py-3">订阅分组</th>
          <th class="px-4 py-3">窗口用量 (日/周/月)</th>
          <th class="px-4 py-3">有效期至</th>
          <th class="px-4 py-3">状态</th>
          <th class="px-5 py-3 text-right">操作</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading">
          <td colspan="6" class="px-5 py-10 text-center text-gray-400">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-gray-400">暂无分组订阅</td>
        </tr>
        <tr v-for="s in items" :key="s.id" class="table-row">
          <td class="px-5 py-3.5 text-xs">
            <div class="font-medium text-gray-900 dark:text-white">{{ s.user_email || `User #${s.user_id}` }}</div>
            <div v-if="s.notes" class="text-gray-400">{{ s.notes }}</div>
          </td>
          <td class="px-4 py-3.5">
            <span class="rounded-md bg-indigo-50 px-2.5 py-0.5 text-xs font-medium text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300">
              {{ s.group_name || `#${s.group_id}` }}
            </span>
          </td>
          <td class="px-4 py-3.5 font-mono text-xs text-gray-700 dark:text-gray-300">
            {{ formatUSD(s.daily_usage_usd) }} / {{ formatUSD(s.weekly_usage_usd) }} / {{ formatUSD(s.monthly_usage_usd) }}
          </td>
          <td class="px-4 py-3.5 text-xs text-gray-500 dark:text-dark-400">{{ formatDateTime(s.expires_at) }}</td>
          <td class="px-4 py-3.5">
            <StatusBadge :status="s.status" />
          </td>
          <td class="px-5 py-3.5 text-right">
            <div class="inline-flex items-center gap-1">
              <button type="button" class="btn-ghost btn-sm" @click="extendSub(s)">延期+30天</button>
              <button type="button" class="btn-ghost btn-sm" @click="resetQuota(s)">重置用量</button>
              <button
                v-if="s.status === 'active'"
                type="button"
                class="btn-ghost btn-sm text-rose-600"
                @click="revokeSub(s)"
              >
                撤销
              </button>
              <button
                v-else-if="s.status === 'revoked'"
                type="button"
                class="btn-ghost btn-sm text-emerald-600"
                @click="restoreSub(s)"
              >
                恢复
              </button>
            </div>
          </td>
        </tr>
      </tbody>
    </table>

    <template #pagination>
      <Pagination :page="page" :pages="pages" :total="total" @change="load" />
    </template>
  </TablePageLayout>

  <BaseModal :show="assignOpen" title="分配分组订阅" width="md" @close="assignOpen = false">
    <form class="space-y-4" @submit.prevent="submitAssign">
      <div>
        <label class="input-label">选择用户 *</label>
        <select v-model.number="form.user_id" required class="input">
          <option v-for="u in users" :key="u.id" :value="u.id">{{ u.email }} ({{ u.username }})</option>
        </select>
      </div>
      <div>
        <label class="input-label">选择分组 *</label>
        <select v-model.number="form.group_id" required class="input">
          <option v-for="g in groups" :key="g.id" :value="g.id">
            {{ g.name }} ({{ g.subscription_type }})
          </option>
        </select>
      </div>
      <div>
        <label class="input-label">有效天数 *</label>
        <input v-model.number="form.validity_days" type="number" min="1" required class="input" />
      </div>
      <div>
        <label class="input-label">备注</label>
        <input v-model.trim="form.notes" type="text" class="input" />
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="assignOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="submitAssign">确认分配</button>
    </template>
  </BaseModal>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import BaseModal from '@/components/common/BaseModal.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import { adminApi } from '@/api/admin'
import { useToastStore } from '@/stores/toast'
import type { Group, Subscription, User } from '@/types/api'
import { formatDateTime, formatUSD } from '@/utils/format'

const toast = useToastStore()
const loading = ref(false)
const saving = ref(false)
const items = ref<Subscription[]>([])
const users = ref<User[]>([])
const groups = ref<Group[]>([])
const page = ref(1)
const pages = ref(1)
const total = ref(0)
const filters = reactive({ search: '', status: '' })

const assignOpen = ref(false)
const form = reactive({ user_id: 0, group_id: 0, validity_days: 30, notes: '' })

async function load(p = page.value) {
  loading.value = true
  try {
    const res = await adminApi.listSubscriptions({
      page: p,
      page_size: 20,
      search: filters.search || undefined,
      status: filters.status || undefined,
    })
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
  } finally {
    loading.value = false
  }
}

function openAssign() {
  Object.assign(form, {
    user_id: users.value[0]?.id || 0,
    group_id: groups.value[0]?.id || 0,
    validity_days: 30,
    notes: '',
  })
  assignOpen.value = true
}

async function submitAssign() {
  saving.value = true
  try {
    await adminApi.assignSubscription({ ...form })
    toast.success('已分配订阅')
    assignOpen.value = false
    await load(1)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '分配失败')
  } finally {
    saving.value = false
  }
}

async function extendSub(s: Subscription) {
  await adminApi.extendSubscription(s.id, 30)
  toast.success('已延期 30 天')
  await load()
}

async function resetQuota(s: Subscription) {
  await adminApi.resetSubscriptionQuota(s.id)
  toast.success('周期用量已重置')
  await load()
}

async function revokeSub(s: Subscription) {
  await adminApi.revokeSubscription(s.id)
  toast.success('已撤销订阅')
  await load()
}

async function restoreSub(s: Subscription) {
  try {
    await adminApi.restoreSubscription(s.id)
    toast.success('已恢复订阅')
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '恢复失败')
  }
}

onMounted(async () => {
  const [u, g] = await Promise.all([adminApi.listUsers({ page: 1, page_size: 100 }), adminApi.listAllGroups(), load(1)])
  users.value = u.items
  groups.value = g
})
</script>
