<template>
  <TablePageLayout title="用户管理" subtitle="管理平台用户账户、余额调账、并发上限与专属分组授权">
    <template #actions>
      <button
        v-if="selectedIds.length > 0"
        type="button"
        class="btn-danger-soft btn-sm"
        @click="batchDisable"
      >
        批量禁用 ({{ selectedIds.length }})
      </button>
      <button type="button" class="btn-primary btn-sm" @click="openCreate">
        <Icon name="plus" size="xs" /> 新建用户
      </button>
    </template>

    <template #filters>
      <input
        v-model.trim="filters.search"
        type="text"
        placeholder="搜索邮箱、昵称或备注..."
        class="input max-w-xs"
        @keyup.enter="load(1)"
      />
      <select v-model="filters.role" class="input w-36" @change="load(1)">
        <option value="">全部角色</option>
        <option value="admin">管理员</option>
        <option value="user">普通用户</option>
      </select>
      <select v-model="filters.status" class="input w-36" @change="load(1)">
        <option value="">全部状态</option>
        <option value="active">正常</option>
        <option value="disabled">已禁用</option>
      </select>
      <button type="button" class="btn-secondary btn-sm" @click="load(1)">查询</button>
    </template>

    <table class="min-w-full text-sm">
      <thead class="table-head">
        <tr>
          <th class="w-10 px-4 py-3">
            <input type="checkbox" :checked="allSelected" @change="toggleAll" />
          </th>
          <th class="px-4 py-3">用户</th>
          <th class="px-4 py-3">角色 / 状态</th>
          <th class="px-4 py-3">余额 / 并发</th>
          <th class="px-4 py-3">已用 Token</th>
          <th class="px-4 py-3">注册时间</th>
          <th class="px-5 py-3 text-right">操作</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading">
          <td colspan="7" class="px-5 py-10 text-center text-gray-400">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-gray-400">暂无用户</td>
        </tr>
        <tr v-for="u in items" :key="u.id" class="table-row">
          <td class="px-4 py-3.5">
            <input v-model="selectedIds" type="checkbox" :value="u.id" :disabled="u.role === 'admin'" />
          </td>
          <td class="px-4 py-3.5">
            <div class="font-medium text-gray-900 dark:text-white">{{ u.username || u.email }}</div>
            <div class="text-xs text-gray-500 dark:text-dark-400">{{ u.email }}</div>
            <div v-if="u.notes" class="mt-0.5 text-[11px] text-gray-400">{{ u.notes }}</div>
          </td>
          <td class="px-4 py-3.5">
            <div class="flex flex-wrap gap-1.5">
              <StatusBadge :status="u.role" />
              <StatusBadge :status="u.status" />
            </div>
          </td>
          <td class="px-4 py-3.5 font-mono text-xs">
            <div class="font-semibold text-primary-600 dark:text-primary-400">{{ formatUSD(u.balance) }}</div>
            <div class="text-gray-400">并发 {{ u.concurrency }}</div>
          </td>
          <td class="px-4 py-3.5 font-mono text-xs text-gray-700 dark:text-gray-300">
            {{ formatTokens(u.used_tokens) }}
          </td>
          <td class="px-4 py-3.5 text-xs text-gray-500 dark:text-dark-400">{{ formatDateTime(u.created_at) }}</td>
          <td class="px-5 py-3.5 text-right">
            <div class="inline-flex items-center gap-1">
              <button type="button" class="btn-ghost btn-sm" @click="openBalance(u)">余额</button>
              <button type="button" class="btn-ghost btn-sm" @click="openDetail(u)">明细</button>
              <button type="button" class="btn-ghost btn-sm" @click="openEdit(u)">编辑</button>
              <button type="button" class="btn-ghost btn-sm text-rose-600 dark:text-rose-400" @click="deleteTarget = u">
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

  <!-- Create / Edit User Modal -->
  <BaseModal :show="modalOpen" :title="editingId ? '编辑用户' : '新建用户'" width="lg" @close="modalOpen = false">
    <form class="space-y-4" @submit.prevent="saveUser">
      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">邮箱 *</label>
          <input v-model.trim="form.email" type="email" required class="input" />
        </div>
        <div>
          <label class="input-label">昵称</label>
          <input v-model.trim="form.username" type="text" class="input" />
        </div>
      </div>

      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">{{ editingId ? '重置密码（留空不修改）' : '密码 *' }}</label>
          <input v-model="form.password" type="password" :required="!editingId" minlength="6" class="input" />
        </div>
        <div>
          <label class="input-label">并发上限</label>
          <input v-model.number="form.concurrency" type="number" min="0" class="input num" />
        </div>
      </div>

      <div class="grid grid-cols-1 items-end gap-4" :class="editingId ? 'sm:grid-cols-2' : 'sm:grid-cols-3'">
        <div>
          <label class="input-label">角色</label>
          <select v-model="form.role" class="input">
            <option value="user">普通用户</option>
            <option value="admin">管理员</option>
          </select>
        </div>
        <div>
          <label class="input-label">状态</label>
          <select v-model="form.status" class="input">
            <option value="active">正常</option>
            <option value="disabled">已禁用</option>
          </select>
        </div>
        <div v-if="!editingId">
          <label class="input-label">初始余额 (USD)</label>
          <input v-model.number="form.balance" type="number" step="0.01" min="0" class="input num" />
        </div>
      </div>

      <div>
        <label class="input-label">允许访问的独占分组</label>
        <div class="flex flex-wrap gap-2 rounded-xl border border-gray-200 p-3 dark:border-dark-700">
          <label
            v-for="g in allGroups"
            :key="g.id"
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs"
            :class="form.allowed_groups.includes(g.id) ? 'border-primary-500 bg-primary-50 text-primary-700 dark:bg-primary-500/15 dark:text-primary-300' : 'border-gray-200 dark:border-dark-700'"
          >
            <input v-model="form.allowed_groups" type="checkbox" :value="g.id" class="accent-primary-600" />
            <span>{{ g.name }}</span>
            <span v-if="g.is_exclusive" class="text-[10px] text-amber-500">独占</span>
          </label>
          <span v-if="allGroups.length === 0" class="text-xs text-gray-400">暂无分组</span>
        </div>
      </div>

      <div>
        <label class="input-label">备注</label>
        <input v-model.trim="form.notes" type="text" class="input" />
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="saveUser">
        {{ saving ? '保存中...' : '保存' }}
      </button>
    </template>
  </BaseModal>

  <!-- Adjust Balance Modal -->
  <BaseModal
    :show="!!balanceTarget"
    title="调整用户余额"
    :subtitle="balanceTarget ? `${balanceTarget.email} · 当前余额 ${formatUSD(balanceTarget.balance)}` : ''"
    width="sm"
    @close="balanceTarget = null"
  >
    <div class="space-y-4">
      <div>
        <label class="input-label">操作方式</label>
        <select v-model="balanceForm.mode" class="input">
          <option value="add">充值（增加余额）</option>
          <option value="subtract">扣减（减少余额）</option>
          <option value="set">直接设为指定余额</option>
        </select>
      </div>
      <div>
        <label class="input-label">金额 (USD)</label>
        <input v-model.number="balanceForm.amount" type="number" step="0.01" min="0" class="input font-mono" />
      </div>
      <div>
        <label class="input-label">备注（记入审计日志）</label>
        <input v-model.trim="balanceForm.notes" type="text" placeholder="例如：线下充值" class="input" />
      </div>
    </div>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="balanceTarget = null">取消</button>
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="submitBalance">确认调整</button>
    </template>
  </BaseModal>

  <!-- User Detail Modal (API Keys & Usage) -->
  <BaseModal
    :show="!!detailUser"
    :title="detailUser ? `用户详情 · ${detailUser.email}` : ''"
    width="xl"
    @close="detailUser = null"
  >
    <div class="space-y-5">
      <div>
        <h4 class="mb-2 text-xs font-semibold uppercase text-gray-500">API Keys ({{ detailKeys.length }})</h4>
        <div v-if="detailKeys.length === 0" class="rounded-xl bg-gray-50 p-4 text-xs text-gray-400 dark:bg-dark-800">暂无 API Key</div>
        <div v-else class="space-y-2">
          <div
            v-for="k in detailKeys"
            :key="k.id"
            class="flex items-center justify-between rounded-xl border border-gray-100 px-3.5 py-2.5 text-xs dark:border-dark-800"
          >
            <div>
              <span class="font-medium text-gray-900 dark:text-white">{{ k.name }}</span>
              <span class="ml-2 font-mono text-gray-400">{{ maskSecret(k.key) }}</span>
            </div>
            <div class="flex items-center gap-3 font-mono">
              <span class="text-primary-600 dark:text-primary-400">{{ k.group_name }}</span>
              <span>{{ formatTokens(k.used_tokens) }} tok</span>
              <StatusBadge :status="k.status" />
            </div>
          </div>
        </div>
      </div>

      <div>
        <h4 class="mb-2 text-xs font-semibold uppercase text-gray-500">最近调用日志 ({{ detailUsage.length }})</h4>
        <div v-if="detailUsage.length === 0" class="rounded-xl bg-gray-50 p-4 text-xs text-gray-400 dark:bg-dark-800">暂无调用记录</div>
        <div v-else class="overflow-x-auto rounded-xl border border-gray-100 dark:border-dark-800">
          <table class="min-w-full text-xs">
            <thead class="table-head">
              <tr>
                <th class="px-3 py-2">时间</th>
                <th class="px-3 py-2">模型</th>
                <th class="px-3 py-2">Tokens</th>
                <th class="px-3 py-2">费用</th>
                <th class="px-3 py-2">状态</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="l in detailUsage" :key="l.id" class="table-row">
                <td class="px-3 py-2 text-gray-500">{{ formatDateTime(l.created_at) }}</td>
                <td class="px-3 py-2 font-mono">{{ l.model }}</td>
                <td class="px-3 py-2 font-mono">{{ formatTokens(l.total_tokens) }}</td>
                <td class="px-3 py-2 font-mono text-primary-600">{{ formatUSD(l.cost_usd) }}</td>
                <td class="px-3 py-2 font-mono">{{ l.status_code }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  </BaseModal>

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除用户"
    :message="`确认永久删除用户 ${deleteTarget?.email} 及其所有 API Key 与订阅记录？`"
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
import type { APIKey, Group, UsageLog, User } from '@/types/api'
import { formatDateTime, formatTokens, formatUSD, maskSecret } from '@/utils/format'

const toast = useToastStore()
const loading = ref(false)
const saving = ref(false)
const items = ref<User[]>([])
const allGroups = ref<Group[]>([])
const page = ref(1)
const pages = ref(1)
const total = ref(0)
const selectedIds = ref<number[]>([])
const filters = reactive({ search: '', role: '', status: '' })

const modalOpen = ref(false)
const editingId = ref<number | null>(null)
const form = reactive({
  email: '',
  username: '',
  password: '',
  role: 'user' as 'admin' | 'user',
  status: 'active' as 'active' | 'disabled',
  balance: 0,
  concurrency: 5,
  allowed_groups: [] as number[],
  notes: '',
})

const balanceTarget = ref<User | null>(null)
const balanceForm = reactive({ mode: 'add' as 'add' | 'subtract' | 'set', amount: 10, notes: '' })
const deleteTarget = ref<User | null>(null)

const detailUser = ref<User | null>(null)
const detailKeys = ref<APIKey[]>([])
const detailUsage = ref<UsageLog[]>([])

const allSelected = computed(() => {
  const selectable = items.value.filter((u) => u.role !== 'admin')
  return selectable.length > 0 && selectable.every((u) => selectedIds.value.includes(u.id))
})

function toggleAll(e: Event) {
  const checked = (e.target as HTMLInputElement).checked
  selectedIds.value = checked ? items.value.filter((u) => u.role !== 'admin').map((u) => u.id) : []
}

async function load(p = page.value) {
  loading.value = true
  try {
    const res = await adminApi.listUsers({
      page: p,
      page_size: 20,
      search: filters.search || undefined,
      role: filters.role || undefined,
      status: filters.status || undefined,
    })
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
    selectedIds.value = []
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载用户失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editingId.value = null
  Object.assign(form, {
    email: '',
    username: '',
    password: '',
    role: 'user',
    status: 'active',
    balance: 0,
    concurrency: 5,
    allowed_groups: [],
    notes: '',
  })
  modalOpen.value = true
}

function openEdit(u: User) {
  editingId.value = u.id
  Object.assign(form, {
    email: u.email,
    username: u.username,
    password: '',
    role: u.role,
    status: u.status,
    balance: u.balance,
    concurrency: u.concurrency,
    allowed_groups: [...(u.allowed_groups || [])],
    notes: u.notes || '',
  })
  modalOpen.value = true
}

async function saveUser() {
  saving.value = true
  try {
    if (editingId.value) {
      await adminApi.updateUser(editingId.value, {
        email: form.email,
        username: form.username,
        password: form.password || undefined,
        role: form.role,
        status: form.status,
        concurrency: form.concurrency,
        allowed_groups: form.allowed_groups,
        notes: form.notes,
      })
      toast.success('用户已更新')
    } else {
      await adminApi.createUser({ ...form })
      toast.success('用户已创建')
    }
    modalOpen.value = false
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

function openBalance(u: User) {
  balanceTarget.value = u
  balanceForm.mode = 'add'
  balanceForm.amount = 10
  balanceForm.notes = ''
}

async function submitBalance() {
  if (!balanceTarget.value) return
  saving.value = true
  try {
    await adminApi.adjustUserBalance(balanceTarget.value.id, { ...balanceForm })
    toast.success('余额已调整')
    balanceTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '调账失败')
  } finally {
    saving.value = false
  }
}

async function openDetail(u: User) {
  detailUser.value = u
  detailKeys.value = []
  detailUsage.value = []
  try {
    const [k, l] = await Promise.all([
      adminApi.getUserApiKeys(u.id, { page: 1, page_size: 50 }),
      adminApi.getUserUsage(u.id, { page: 1, page_size: 20 }),
    ])
    detailKeys.value = k.items
    detailUsage.value = l.items
  } catch {
    // ignore
  }
}

async function batchDisable() {
  try {
    const res = await adminApi.batchDisableUsers(selectedIds.value)
    toast.success(`已禁用 ${res.affected} 个用户`)
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '操作失败')
  }
}

async function confirmDelete() {
  if (!deleteTarget.value) return
  try {
    await adminApi.deleteUser(deleteTarget.value.id)
    toast.success('用户已删除')
    deleteTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  }
}

onMounted(async () => {
  const [g] = await Promise.all([adminApi.listAllGroups(), load(1)])
  allGroups.value = g
})
</script>
