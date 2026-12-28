<template>
  <TablePageLayout title="上游账号管理" subtitle="管理 ChatGPT 账号池、多分组归属、专属代理绑定与调度状态">
    <template #actions>
      <template v-if="selectedIds.length > 0">
        <button type="button" class="btn-secondary btn-sm" @click="batchModalOpen = true">
          批量绑定分组/代理 ({{ selectedIds.length }})
        </button>
        <button type="button" class="btn-danger-soft btn-sm" @click="batchDelete">
          批量删除
        </button>
      </template>
      <button type="button" class="btn-primary btn-sm" @click="openCreate">
        <Icon name="plus" size="xs" /> 添加账号
      </button>
    </template>

    <template #filters>
      <input
        v-model.trim="filters.search"
        type="text"
        placeholder="搜索账号名、邮箱或备注..."
        class="input max-w-xs"
        @keyup.enter="load(1)"
      />
      <select v-model.number="filters.group_id" class="input w-44" @change="load(1)">
        <option :value="0">全部分组</option>
        <option v-for="g in allGroups" :key="g.id" :value="g.id">{{ g.name }}</option>
      </select>
      <select v-model="filters.status" class="input w-36" @change="load(1)">
        <option value="">全部状态</option>
        <option value="active">正常</option>
        <option value="error">异常</option>
        <option value="inactive">停用</option>
      </select>
      <button type="button" class="btn-secondary btn-sm" @click="load(1)">查询</button>
    </template>

    <table class="min-w-full text-sm">
      <thead class="table-head">
        <tr>
          <th class="w-10 px-4 py-3">
            <input type="checkbox" :checked="allSelected" @change="toggleAll" />
          </th>
          <th class="px-4 py-3">账号 / 凭证</th>
          <th class="px-4 py-3">绑定分组</th>
          <th class="px-4 py-3">绑定代理</th>
          <th class="px-4 py-3">优先级 / 并发</th>
          <th class="px-4 py-3">状态 / 调度</th>
          <th class="px-5 py-3 text-right">操作</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading">
          <td colspan="7" class="px-5 py-10 text-center text-gray-400">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-gray-400">暂无上游账号，点击右上角「添加账号」导入 ChatGPT 凭证</td>
        </tr>
        <tr v-for="a in items" :key="a.id" class="table-row">
          <td class="px-4 py-3.5">
            <input v-model="selectedIds" type="checkbox" :value="a.id" />
          </td>
          <td class="px-4 py-3.5">
            <div class="flex items-center gap-2">
              <span class="font-semibold text-gray-900 dark:text-white">{{ a.name }}</span>
              <span class="rounded bg-teal-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-teal-700 dark:bg-teal-500/15 dark:text-teal-300">
                {{ a.platform }}
              </span>
            </div>
            <div class="mt-0.5 flex flex-wrap items-center gap-2 font-mono text-[11px] text-gray-400">
              <span v-if="a.email">{{ a.email }}</span>
              <span v-if="a.token_preview">{{ a.token_preview }}</span>
              <span v-if="a.has_refresh_token" class="text-emerald-600 dark:text-emerald-400">可自动续期</span>
            </div>
            <div v-if="a.error_message" class="mt-1 max-w-xs truncate text-[11px] text-rose-500" :title="a.error_message">
              {{ a.error_message }}
            </div>
          </td>
          <td class="px-4 py-3.5">
            <div class="flex flex-wrap gap-1">
              <span
                v-for="(gn, idx) in a.group_names || []"
                :key="idx"
                class="rounded-md bg-primary-50 px-2 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-500/15 dark:text-primary-300"
              >
                {{ gn }}
              </span>
              <span v-if="!a.group_names?.length" class="text-xs text-gray-400">未分组</span>
            </div>
          </td>
          <td class="px-4 py-3.5 text-xs">
            <span v-if="a.proxy_id > 0" class="rounded-md bg-sky-50 px-2 py-0.5 font-medium text-sky-700 dark:bg-sky-500/15 dark:text-sky-300">
              {{ a.proxy_name || `Proxy #${a.proxy_id}` }}
            </span>
            <span v-else class="text-gray-400">直连 / 全局代理</span>
          </td>
          <td class="px-4 py-3.5 font-mono text-xs">
            <div>P{{ a.priority }} · 并发 {{ a.concurrency }}</div>
            <div class="text-[11px] text-gray-400">最近：{{ formatRelativeTime(a.last_used_at) }}</div>
          </td>
          <td class="px-4 py-3.5">
            <div class="flex flex-col gap-1">
              <div class="flex items-center gap-1.5">
                <StatusBadge :status="a.status" />
                <button
                  type="button"
                  class="rounded-full px-2 py-0.5 text-[11px] font-medium transition-colors"
                  :class="a.schedulable ? 'bg-primary-50 text-primary-700 dark:bg-primary-500/15 dark:text-primary-300' : 'bg-gray-100 text-gray-500 dark:bg-dark-800 dark:text-dark-400'"
                  @click="toggleSchedulable(a)"
                >
                  {{ a.schedulable ? '调度中' : '暂停调度' }}
                </button>
              </div>
              <div v-if="isRateLimited(a)" class="text-[11px] text-amber-600 dark:text-amber-400">
                限流至 {{ formatDateTime(a.rate_limited_until) }}
              </div>
            </div>
          </td>
          <td class="px-5 py-3.5 text-right">
            <div class="inline-flex flex-wrap justify-end gap-1">
              <button type="button" class="btn-ghost btn-sm" :disabled="busyId === a.id" @click="testAcc(a)">测活</button>
              <button
                v-if="a.has_refresh_token"
                type="button"
                class="btn-ghost btn-sm"
                :disabled="busyId === a.id"
                @click="refreshAcc(a)"
              >
                刷新
              </button>
              <button v-if="a.status === 'error'" type="button" class="btn-ghost btn-sm text-emerald-600" @click="clearErr(a)">
                清错
              </button>
              <button v-if="isRateLimited(a)" type="button" class="btn-ghost btn-sm text-amber-600" @click="clearRL(a)">
                解限
              </button>
              <button type="button" class="btn-ghost btn-sm" @click="openEdit(a)">编辑</button>
              <button type="button" class="btn-ghost btn-sm text-rose-600 dark:text-rose-400" @click="deleteTarget = a">
                删除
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

  <!-- Create / Edit Account Modal -->
  <BaseModal :show="modalOpen" :title="editingId ? '编辑上游账号' : '添加 ChatGPT 账号'" width="lg" @close="modalOpen = false">
    <form class="space-y-4" @submit.prevent="saveAccount">
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">账号名称</label>
          <input v-model.trim="form.name" type="text" placeholder="留空自动使用邮箱或随机名" class="input" />
        </div>
        <div>
          <label class="input-label">平台 *</label>
          <select v-model="form.platform" class="input">
            <option v-for="p in platforms" :key="p.kind" :value="p.kind" :disabled="!p.enabled">
              {{ p.display_name }}{{ p.enabled ? '' : '（预留禁用）' }}
            </option>
          </select>
        </div>
      </div>

      <div>
        <label class="input-label">所属账号分组（支持多选）</label>
        <div class="flex flex-wrap gap-2 rounded-xl border border-gray-200 p-3 dark:border-dark-700">
          <label
            v-for="g in allGroups"
            :key="g.id"
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs"
            :class="form.group_ids.includes(g.id) ? 'border-primary-500 bg-primary-50 text-primary-700 dark:bg-primary-500/15 dark:text-primary-300' : 'border-gray-200 dark:border-dark-700'"
          >
            <input v-model="form.group_ids" type="checkbox" :value="g.id" class="accent-primary-600" />
            <span>{{ g.name }}</span>
          </label>
        </div>
      </div>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">绑定代理</label>
          <select v-model.number="form.proxy_id" class="input">
            <option :value="0">不绑定（使用直连或全局代理）</option>
            <option v-for="p in allProxies" :key="p.id" :value="p.id">
              {{ p.name }} ({{ p.protocol }}://{{ p.host }}:{{ p.port }}){{ p.status !== 'active' ? ' [已停用]' : '' }}
            </option>
          </select>
        </div>
        <div>
          <label class="input-label">关联邮箱（可选）</label>
          <input v-model.trim="form.email" type="email" placeholder="account@example.com" class="input" />
        </div>
      </div>

      <div>
        <label class="input-label">{{ editingId ? 'Access Token（留空保持原凭证）' : 'Access Token *' }}</label>
        <textarea
          v-model.trim="form.access_token"
          rows="2"
          :required="!editingId"
          placeholder="eyJhbGci..."
          class="input font-mono text-xs"
        />
      </div>

      <div>
        <label class="input-label">Refresh Token（可选，用于自动续期）</label>
        <textarea v-model.trim="form.refresh_token" rows="2" placeholder="rt_..." class="input font-mono text-xs" />
      </div>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <div>
          <label class="input-label">Team User ID (Chatgpt-Account-Id)</label>
          <input v-model.trim="form.team_user_id" type="text" class="input font-mono text-xs" />
        </div>
        <div>
          <label class="input-label">PUID Cookie</label>
          <input v-model.trim="form.puid" type="text" class="input font-mono text-xs" />
        </div>
        <div>
          <label class="input-label">Account ID</label>
          <input v-model.trim="form.account_id" type="text" class="input font-mono text-xs" />
        </div>
      </div>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-4">
        <div>
          <label class="input-label">优先级（越小越优先）</label>
          <input v-model.number="form.priority" type="number" min="1" class="input" />
        </div>
        <div>
          <label class="input-label">并发槽位</label>
          <input v-model.number="form.concurrency" type="number" min="1" class="input" />
        </div>
        <div>
          <label class="input-label">状态</label>
          <select v-model="form.status" class="input">
            <option value="active">正常</option>
            <option value="inactive">停用</option>
          </select>
        </div>
        <div class="flex items-end pb-2">
          <label class="inline-flex cursor-pointer items-center gap-2 text-xs">
            <input v-model="form.schedulable" type="checkbox" class="h-4 w-4 accent-primary-600" />
            <span>允许调度</span>
          </label>
        </div>
      </div>

      <div>
        <label class="input-label">备注</label>
        <input v-model.trim="form.notes" type="text" class="input" />
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="saveAccount">
        {{ saving ? '保存中...' : '保存账号' }}
      </button>
    </template>
  </BaseModal>

  <!-- Batch Update Modal -->
  <BaseModal :show="batchModalOpen" :title="`批量更新 (${selectedIds.length} 个账号)`" width="md" @close="batchModalOpen = false">
    <div class="space-y-4">
      <div>
        <label class="input-label">批量绑定代理（可选）</label>
        <select v-model.number="batchForm.proxy_id" class="input">
          <option :value="-1">保持不变</option>
          <option :value="0">解除代理绑定</option>
          <option v-for="p in allProxies" :key="p.id" :value="p.id">{{ p.name }}</option>
        </select>
      </div>
      <div>
        <label class="input-label">批量重置分组（勾选后将覆盖所选账号的分组）</label>
        <div class="flex flex-wrap gap-2 rounded-xl border border-gray-200 p-3 dark:border-dark-700">
          <label v-for="g in allGroups" :key="g.id" class="inline-flex cursor-pointer items-center gap-1.5 text-xs">
            <input v-model="batchForm.group_ids" type="checkbox" :value="g.id" class="accent-primary-600" />
            <span>{{ g.name }}</span>
          </label>
        </div>
      </div>
    </div>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="batchModalOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" @click="submitBatchUpdate">应用更改</button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除上游账号"
    :message="`确认永久删除账号「${deleteTarget?.name}」？`"
    confirm-text="确认删除"
    @cancel="deleteTarget = null"
    @confirm="confirmDelete"
  />
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import BaseModal from '@/components/common/BaseModal.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import { adminApi } from '@/api/admin'
import { useToastStore } from '@/stores/toast'
import type { Account, Group, PlatformDescriptor, ProxyItem } from '@/types/api'
import { formatDateTime, formatRelativeTime } from '@/utils/format'

const toast = useToastStore()
const loading = ref(false)
const saving = ref(false)
const busyId = ref<number | null>(null)
const items = ref<Account[]>([])
const allGroups = ref<Group[]>([])
const allProxies = ref<ProxyItem[]>([])
const platforms = ref<PlatformDescriptor[]>([])
const page = ref(1)
const pages = ref(1)
const total = ref(0)
const selectedIds = ref<number[]>([])
const filters = reactive({ search: '', status: '', group_id: 0 })

const modalOpen = ref(false)
const editingId = ref<number | null>(null)
const deleteTarget = ref<Account | null>(null)

const form = reactive({
  name: '',
  notes: '',
  platform: 'chatgpt',
  group_ids: [] as number[],
  proxy_id: 0,
  email: '',
  access_token: '',
  refresh_token: '',
  account_id: '',
  team_user_id: '',
  puid: '',
  priority: 50,
  concurrency: 3,
  status: 'active',
  schedulable: true,
})

const batchModalOpen = ref(false)
const batchForm = reactive({ proxy_id: -1, group_ids: [] as number[] })

const allSelected = computed(() => items.value.length > 0 && items.value.every((a) => selectedIds.value.includes(a.id)))

function toggleAll(e: Event) {
  selectedIds.value = (e.target as HTMLInputElement).checked ? items.value.map((a) => a.id) : []
}

function isRateLimited(a: Account): boolean {
  return !!a.rate_limited_until && a.rate_limited_until > Math.floor(Date.now() / 1000)
}

async function load(p = page.value) {
  loading.value = true
  try {
    const res = await adminApi.listAccounts({
      page: p,
      page_size: 20,
      search: filters.search || undefined,
      status: filters.status || undefined,
      group_id: filters.group_id || undefined,
    })
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
    selectedIds.value = []
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载账号失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editingId.value = null
  Object.assign(form, {
    name: '',
    notes: '',
    platform: 'chatgpt',
    group_ids: allGroups.value[0] ? [allGroups.value[0].id] : [],
    proxy_id: 0,
    email: '',
    access_token: '',
    refresh_token: '',
    account_id: '',
    team_user_id: '',
    puid: '',
    priority: 50,
    concurrency: 3,
    status: 'active',
    schedulable: true,
  })
  modalOpen.value = true
}

function openEdit(a: Account) {
  editingId.value = a.id
  Object.assign(form, {
    name: a.name,
    notes: a.notes || '',
    platform: a.platform || 'chatgpt',
    group_ids: [...(a.group_ids || [])],
    proxy_id: a.proxy_id || 0,
    email: a.email || '',
    access_token: '',
    refresh_token: '',
    account_id: a.account_id || '',
    team_user_id: a.team_user_id || '',
    puid: a.puid || '',
    priority: a.priority || 50,
    concurrency: a.concurrency || 3,
    status: a.status === 'error' ? 'active' : a.status,
    schedulable: a.schedulable,
  })
  modalOpen.value = true
}

async function saveAccount() {
  saving.value = true
  try {
    const payload: Record<string, unknown> = {
      name: form.name,
      notes: form.notes,
      platform: form.platform,
      group_ids: form.group_ids,
      proxy_id: form.proxy_id,
      email: form.email,
      account_id: form.account_id,
      team_user_id: form.team_user_id,
      puid: form.puid,
      priority: form.priority,
      concurrency: form.concurrency,
      status: form.status,
      schedulable: form.schedulable,
    }
    if (form.access_token) payload.access_token = form.access_token
    if (form.refresh_token) payload.refresh_token = form.refresh_token

    if (editingId.value) {
      await adminApi.updateAccount(editingId.value, payload)
      toast.success('账号已更新')
    } else {
      await adminApi.createAccount(payload)
      toast.success('账号已添加')
    }
    modalOpen.value = false
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function testAcc(a: Account) {
  busyId.value = a.id
  try {
    const res = await adminApi.testAccount(a.id)
    if (res.ok) {
      toast.success(`账号「${a.name}」测活正常 (${res.latency_ms}ms)`)
    } else {
      toast.error(`账号「${a.name}」测活失败：${res.error}`)
    }
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '测活请求失败')
  } finally {
    busyId.value = null
  }
}

async function refreshAcc(a: Account) {
  busyId.value = a.id
  try {
    await adminApi.refreshAccount(a.id)
    toast.success(`账号「${a.name}」Token 已刷新`)
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '刷新失败')
  } finally {
    busyId.value = null
  }
}

async function clearErr(a: Account) {
  await adminApi.clearAccountError(a.id)
  toast.success('已清除异常状态')
  await load()
}

async function clearRL(a: Account) {
  await adminApi.clearAccountRateLimit(a.id)
  toast.success('已解除限流冷却')
  await load()
}

async function toggleSchedulable(a: Account) {
  await adminApi.setAccountSchedulable(a.id, !a.schedulable)
  toast.success(a.schedulable ? '已暂停调度' : '已恢复调度')
  await load()
}

async function submitBatchUpdate() {
  const payload: Record<string, unknown> = { ids: selectedIds.value }
  if (batchForm.proxy_id >= 0) payload.proxy_id = batchForm.proxy_id
  if (batchForm.group_ids.length > 0) payload.group_ids = batchForm.group_ids
  try {
    const res = await adminApi.batchUpdateAccounts(payload)
    toast.success(`已批量更新 ${res.updated} 个账号`)
    batchModalOpen.value = false
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '批量更新失败')
  }
}

async function batchDelete() {
  try {
    const res = await adminApi.batchDeleteAccounts(selectedIds.value)
    toast.success(`已删除 ${res.deleted} 个账号`)
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '批量删除失败')
  }
}

async function confirmDelete() {
  if (!deleteTarget.value) return
  try {
    await adminApi.deleteAccount(deleteTarget.value.id)
    toast.success('账号已删除')
    deleteTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  }
}

onMounted(async () => {
  const [g, pr, pl] = await Promise.all([
    adminApi.listAllGroups(),
    adminApi.listAllProxies(),
    adminApi.getPlatforms(),
    load(1),
  ])
  allGroups.value = g
  allProxies.value = pr
  platforms.value = pl
})
</script>
