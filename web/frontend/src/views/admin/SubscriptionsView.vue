<template>
  <TablePageLayout
    title="分组订阅管理"
    subtitle="为用户分配分组订阅、延期、重置周期用量或撤销恢复"
    :refreshing="loading"
    :show-refresh="true"
    @refresh="load()"
  >
    <template #actions>
      <button type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openAssign">
        <Icon name="plus" size="xs" /> 分配订阅
      </button>
    </template>

    <template #filters>
      <div class="relative w-full sm:w-64">
        <Icon name="search" size="xs" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
        <input
          v-model.trim="filters.search"
          type="text"
          placeholder="搜索用户邮箱、分组名或备注..."
          class="input pl-8"
          @keyup.enter="load(1)"
        />
      </div>
      <SegmentedPillGroup
        v-model="filters.status"
        :options="[
          { label: '全部', value: '' },
          { label: '生效中', value: 'active' },
          { label: '已过期', value: 'expired' },
          { label: '已撤销', value: 'revoked' },
        ]"
        aria-label="按订阅状态筛选"
        @update:model-value="load(1)"
      />
      <button type="button" class="btn-secondary" @click="load(1)">查询</button>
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
        <tr v-if="loading && items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-xs text-muted-foreground">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无分组订阅</td>
        </tr>
        <tr v-for="s in items" :key="s.id" class="table-row">
          <td class="px-5 py-3.5 text-xs">
            <div class="font-medium text-foreground">{{ s.user_email || `User #${s.user_id}` }}</div>
            <div v-if="s.notes" class="text-muted-foreground">{{ s.notes }}</div>
          </td>
          <td class="px-4 py-3.5">
            <span class="rounded-md border border-info/25 bg-info/10 px-2.5 py-0.5 text-xs font-medium text-info">
              {{ s.group_name || `#${s.group_id}` }}
            </span>
          </td>
          <td class="num px-4 py-3.5 font-mono text-xs text-foreground">
            {{ formatUSD(s.daily_usage_usd) }} / {{ formatUSD(s.weekly_usage_usd) }} / {{ formatUSD(s.monthly_usage_usd) }}
          </td>
          <td class="num whitespace-nowrap px-4 py-3.5 text-xs text-muted-foreground">{{ formatDateTime(s.expires_at) }}</td>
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
                class="btn-ghost btn-sm text-destructive"
                @click="revokeTarget = s"
              >
                撤销
              </button>
              <button
                v-else-if="s.status === 'revoked'"
                type="button"
                class="btn-ghost btn-sm text-emerald-600 dark:text-emerald-400"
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
      <Pagination :page="page" :pages="pages" :total="total" :page-size="pageSize" @change="load" @update:page-size="onPageSizeChange" />
    </template>
  </TablePageLayout>

  <BaseModal :show="assignOpen" title="分配分组订阅" width="md" @close="assignOpen = false">
    <form id="assign-sub-form" class="space-y-4" @submit.prevent="submitAssign">
      <div>
        <label class="input-label">选择用户 *</label>
        <UiSelect
          :model-value="form.user_id"
          :options="userOptions"
          :searchable="true"
          search-placeholder="输入邮箱或用户名远程检索..."
          placeholder="选择用户"
          @search="onUserSearch"
          @update:model-value="onSelectUser"
        />
      </div>
      <div>
        <label class="input-label">选择分组 *</label>
        <UiSelect
          :model-value="form.group_id"
          :options="groupOptions"
          placeholder="选择分组"
          @update:model-value="(v) => (form.group_id = Number(v))"
        />
      </div>
      <div>
        <label class="input-label">有效天数 *</label>
        <input v-model.number="form.validity_days" type="number" min="1" required class="input num" />
      </div>
      <div>
        <label class="input-label">备注</label>
        <input v-model.trim="form.notes" type="text" class="input" />
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="assignOpen = false">取消</button>
      <button type="submit" form="assign-sub-form" class="btn-primary btn-sm" :disabled="saving">确认分配</button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!revokeTarget"
    title="撤销分组订阅"
    :message="`确认撤销用户「${revokeTarget?.user_email}」的「${revokeTarget?.group_name}」订阅？撤销后可随时恢复。`"
    confirm-text="确认撤销"
    @cancel="revokeTarget = null"
    @confirm="confirmRevokeSub"
  />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { adminApi } from '@/api/admin'
import BaseModal from '@/components/common/BaseModal.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import SegmentedPillGroup from '@/components/ui/SegmentedPillGroup.vue'
import UiSelect from '@/components/ui/UiSelect.vue'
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
const pageSize = ref(20)
const pages = ref(1)
const total = ref(0)
const filters = reactive({ search: '', status: '' })

const assignOpen = ref(false)
const revokeTarget = ref<Subscription | null>(null)
const pinnedUser = ref<User | null>(null)
const form = reactive({ user_id: 0, group_id: 0, validity_days: 30, notes: '' })

let searchTimer: ReturnType<typeof setTimeout> | null = null
let userSearchSeq = 0
let loadSeq = 0

const userOptions = computed(() => {
  const list = [...users.value]
  if (pinnedUser.value && !list.some((u) => u.id === pinnedUser.value?.id)) {
    list.unshift(pinnedUser.value)
  }
  return list.map((u) => ({
    label: u.email,
    value: u.id,
    description: u.username ? `${u.username} · #${u.id}` : `#${u.id}`,
  }))
})

const groupOptions = computed(() =>
  groups.value.map((g) => ({
    label: g.name,
    value: g.id,
    description: g.subscription_type === 'subscription' ? '订阅制分组' : '余额制分组',
  })),
)

function onSelectUser(v: string | number) {
  const uid = Number(v) || 0
  form.user_id = uid
  pinnedUser.value = users.value.find((u) => u.id === uid) || pinnedUser.value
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
      // ignore transient error
    }
  }, 220)
}

function onPageSizeChange(size: number) {
  pageSize.value = size
  void load(1)
}

async function load(p = page.value) {
  const seq = ++loadSeq
  loading.value = true
  try {
    const res = await adminApi.listSubscriptions({
      page: p,
      page_size: pageSize.value,
      search: filters.search || undefined,
      status: filters.status || undefined,
    })
    if (seq !== loadSeq) return
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
  } catch (err) {
    if (seq !== loadSeq) return
    toast.error(err instanceof Error ? err.message : '加载分组订阅失败')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function openAssign() {
  onUserSearch('')
  const firstUser = users.value[0] || null
  pinnedUser.value = firstUser
  Object.assign(form, {
    user_id: firstUser?.id || 0,
    group_id: groups.value[0]?.id || 0,
    validity_days: 30,
    notes: '',
  })
  assignOpen.value = true
}

async function submitAssign() {
  saving.value = true
  try {
    await adminApi.assignSubscription({
      ...form,
      validity_days: Math.max(1, Math.trunc(Number(form.validity_days) || 30)),
    })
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
  try {
    await adminApi.extendSubscription(s.id, 30)
    toast.success('已延期 30 天')
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '延期失败')
  }
}

async function resetQuota(s: Subscription) {
  try {
    await adminApi.resetSubscriptionQuota(s.id)
    toast.success('周期用量已重置')
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '重置用量失败')
  }
}

async function confirmRevokeSub() {
  if (!revokeTarget.value) return
  try {
    await adminApi.revokeSubscription(revokeTarget.value.id)
    toast.success('已撤销订阅')
    revokeTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '撤销失败')
  }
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
  try {
    const [u, g] = await Promise.all([
      adminApi.listUsers({ page: 1, page_size: 200 }),
      adminApi.listAllGroups(),
      load(1),
    ])
    users.value = u.items
    groups.value = g
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载订阅数据失败')
  }
})

onBeforeUnmount(() => {
  if (searchTimer) clearTimeout(searchTimer)
})
</script>
