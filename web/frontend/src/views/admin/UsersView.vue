<template>
  <TablePageLayout
    title="用户管理"
    subtitle="管理平台用户账户、余额调账、并发上限与专属分组授权"
    :refreshing="loading"
    :show-refresh="true"
    @refresh="load()"
  >
    <template #actions>
      <button
        v-if="selectedIds.length > 0"
        type="button"
        class="btn-danger-soft h-9 px-3 text-xs"
        @click="batchDisableConfirm = true"
      >
        批量禁用 ({{ selectedIds.length }})
      </button>
      <button type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openCreate">
        <Icon name="plus" size="xs" /> 新建用户
      </button>
    </template>

    <template #filters>
      <div class="relative w-full sm:w-64">
        <Icon name="search" size="xs" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
        <input
          v-model.trim="filters.search"
          type="text"
          placeholder="搜索邮箱、昵称或备注..."
          class="input pl-8"
          @keyup.enter="load(1)"
        />
      </div>
      <UiSelect
        :model-value="filters.role"
        :options="roleFilterOptions"
        width-class="w-full sm:w-36"
        @update:model-value="(v) => { filters.role = String(v); load(1) }"
      />
      <SegmentedPillGroup
        v-model="filters.status"
        :options="statusFilterOptions"
        aria-label="按状态筛选"
        @update:model-value="load(1)"
      />
      <button type="button" class="btn-secondary" @click="load(1)">查询</button>
    </template>

    <table class="min-w-full text-sm">
      <thead class="table-head">
        <tr>
          <th class="w-10 px-4 py-3">
            <input type="checkbox" :checked="allSelected" class="h-4 w-4 rounded border-input accent-primary" @change="toggleAll" />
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
        <tr v-if="loading && items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-xs text-muted-foreground">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无用户</td>
        </tr>
        <tr v-for="u in items" :key="u.id" class="table-row">
          <td class="px-4 py-3.5">
            <input
              v-model="selectedIds"
              type="checkbox"
              :value="u.id"
              :disabled="u.role === 'admin'"
              class="h-4 w-4 rounded border-input accent-primary"
            />
          </td>
          <td class="px-4 py-3.5">
            <div class="font-medium text-foreground">{{ u.username || u.email }}</div>
            <div class="text-xs text-muted-foreground">{{ u.email }}</div>
            <div v-if="u.notes" class="mt-0.5 text-[11px] text-muted-foreground/80">{{ u.notes }}</div>
          </td>
          <td class="px-4 py-3.5">
            <div class="flex flex-wrap gap-1.5">
              <StatusBadge :status="u.role" />
              <StatusBadge :status="u.status" />
            </div>
          </td>
          <td class="num px-4 py-3.5 font-mono text-xs">
            <div class="font-semibold text-primary">{{ formatUSD(u.balance) }}</div>
            <div class="text-muted-foreground">并发 {{ u.concurrency }}</div>
          </td>
          <td class="num px-4 py-3.5 font-mono text-xs text-foreground">
            {{ formatTokens(u.used_tokens) }}
          </td>
          <td class="num whitespace-nowrap px-4 py-3.5 text-xs text-muted-foreground">{{ formatDateTime(u.created_at) }}</td>
          <td class="px-5 py-3.5 text-right">
            <div class="inline-flex items-center gap-1">
              <button type="button" class="btn-ghost btn-sm" @click="openBalance(u)">余额</button>
              <button type="button" class="btn-ghost btn-sm" @click="openDetail(u)">明细</button>
              <button type="button" class="btn-ghost btn-sm" @click="openEdit(u)">编辑</button>
              <button type="button" class="btn-ghost btn-sm text-destructive" @click="deleteTarget = u">删除</button>
            </div>
          </td>
        </tr>
      </tbody>
    </table>

    <template #pagination>
      <Pagination :page="page" :pages="pages" :total="total" :page-size="pageSize" @change="load" @update:page-size="onPageSizeChange" />
    </template>
  </TablePageLayout>

  <!-- Create / Edit User Modal -->
  <BaseModal :show="modalOpen" :title="editingId ? '编辑用户' : '新建用户'" width="lg" :dirty="isFormDirty" @close="modalOpen = false">
    <form id="user-edit-form" class="space-y-4" @submit.prevent="saveUser">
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
          <UiSelect
            :model-value="form.role"
            :options="[
              { label: '普通用户', value: 'user' },
              { label: '管理员', value: 'admin' },
            ]"
            @update:model-value="(v) => (form.role = v as 'admin' | 'user')"
          />
        </div>
        <div>
          <label class="input-label">状态</label>
          <UiSelect
            :model-value="form.status"
            :options="[
              { label: '正常', value: 'active' },
              { label: '已禁用', value: 'disabled' },
            ]"
            @update:model-value="(v) => (form.status = v as 'active' | 'disabled')"
          />
        </div>
        <div v-if="!editingId">
          <label class="input-label">初始余额 (USD)</label>
          <input v-model.number="form.balance" type="number" step="0.01" min="0" class="input num" />
        </div>
      </div>

      <div>
        <label class="input-label">允许访问的独占分组</label>
        <div class="flex flex-wrap gap-2 rounded-control border border-border bg-muted/20 p-3">
          <label
            v-for="g in allGroups"
            :key="g.id"
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-control border px-2.5 py-1 text-xs transition-colors"
            :class="
              form.allowed_groups.includes(g.id)
                ? 'border-primary bg-accent font-medium text-foreground'
                : 'border-border bg-card text-muted-foreground'
            "
          >
            <input v-model="form.allowed_groups" type="checkbox" :value="g.id" class="accent-primary" />
            <span>{{ g.name }}</span>
            <span v-if="g.is_exclusive" class="text-[10px] text-amber-600 dark:text-amber-400">独占</span>
          </label>
          <span v-if="allGroups.length === 0" class="text-xs text-muted-foreground">暂无分组</span>
        </div>
      </div>

      <div>
        <label class="input-label">备注</label>
        <input v-model.trim="form.notes" type="text" class="input" />
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="submit" form="user-edit-form" class="btn-primary btn-sm" :disabled="saving">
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
    <form id="user-balance-form" class="space-y-4" @submit.prevent="submitBalance">
      <div>
        <label class="input-label">操作方式</label>
        <UiSelect
          :model-value="balanceForm.mode"
          :options="[
            { label: '充值（增加余额）', value: 'add' },
            { label: '扣减（减少余额）', value: 'subtract' },
            { label: '直接设为指定余额', value: 'set' },
          ]"
          @update:model-value="(v) => (balanceForm.mode = v as 'add' | 'subtract' | 'set')"
        />
      </div>
      <div>
        <label class="input-label">金额 (USD)</label>
        <input v-model.number="balanceForm.amount" type="number" step="0.01" min="0" required class="input num font-mono" />
      </div>
      <div>
        <label class="input-label">备注（记入审计日志）</label>
        <input v-model.trim="balanceForm.notes" type="text" placeholder="例如：线下充值" class="input" />
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="balanceTarget = null">取消</button>
      <button type="submit" form="user-balance-form" class="btn-primary btn-sm" :disabled="saving">确认调整</button>
    </template>
  </BaseModal>

  <!-- User Detail Modal -->
  <BaseModal
    :show="!!detailUser"
    :title="detailUser ? `用户详情 · ${detailUser.email}` : ''"
    width="xl"
    :close-on-backdrop="true"
    @close="detailUser = null"
  >
    <div v-if="detailLoading" class="py-8 text-center text-xs text-muted-foreground">加载用户详情中...</div>
    <div v-else class="space-y-5">
      <div>
        <h4 class="mb-2 text-xs font-semibold text-muted-foreground">API Keys ({{ detailKeys.length }})</h4>
        <div v-if="detailKeys.length === 0" class="rounded-control border border-dashed border-border p-4 text-center text-xs text-muted-foreground">
          暂无 API Key
        </div>
        <div v-else class="space-y-2">
          <div
            v-for="k in detailKeys"
            :key="k.id"
            class="flex flex-wrap items-center justify-between gap-2 rounded-control border border-border bg-muted/20 px-3.5 py-2.5 text-xs"
          >
            <div>
              <span class="font-medium text-foreground">{{ k.name }}</span>
              <span class="ml-2 font-mono text-muted-foreground">{{ maskSecret(k.key) }}</span>
            </div>
            <div class="num flex items-center gap-3 font-mono">
              <span class="text-primary">{{ k.group_name }}</span>
              <span class="text-muted-foreground">{{ formatTokens(k.used_tokens) }} tok</span>
              <StatusBadge :status="k.status" />
            </div>
          </div>
        </div>
      </div>

      <div>
        <h4 class="mb-2 text-xs font-semibold text-muted-foreground">最近调用日志 ({{ detailUsage.length }})</h4>
        <div v-if="detailUsage.length === 0" class="rounded-control border border-dashed border-border p-4 text-center text-xs text-muted-foreground">
          暂无调用记录
        </div>
        <div v-else class="overflow-x-auto rounded-control border border-border">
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
                <td class="num px-3 py-2 text-muted-foreground">{{ formatDateTime(l.created_at) }}</td>
                <td class="px-3 py-2 font-mono text-foreground">{{ l.model }}</td>
                <td class="num px-3 py-2 font-mono text-foreground">{{ formatTokens(l.total_tokens) }}</td>
                <td class="num px-3 py-2 font-mono text-primary">{{ formatUSD(l.cost_usd) }}</td>
                <td class="num px-3 py-2 font-mono text-muted-foreground">{{ l.status_code }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="detailUser = null">关闭</button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除用户"
    :message="`确认永久删除用户 ${deleteTarget?.email} 及其所有 API Key 与订阅记录？`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="deleteTarget = null"
    @confirm="confirmDelete"
  />

  <ConfirmDialog
    :show="batchDisableConfirm"
    title="批量禁用用户"
    :message="`确认禁用已选中的 ${selectedIds.length} 个用户？禁用后其所有 API Key 将无法调用网关。`"
    confirm-text="确认禁用"
    :loading="saving"
    @cancel="batchDisableConfirm = false"
    @confirm="batchDisable"
  />
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { adminApi } from '@/api/admin'
import BaseModal from '@/components/common/BaseModal.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import SegmentedPillGroup from '@/components/ui/SegmentedPillGroup.vue'
import UiSelect from '@/components/ui/UiSelect.vue'
import { useAuthStore } from '@/stores/auth'
import { useToastStore } from '@/stores/toast'
import type { APIKey, Group, UsageLog, User } from '@/types/api'
import { formatDateTime, formatTokens, formatUSD, maskSecret } from '@/utils/format'

const authStore = useAuthStore()
const toast = useToastStore()
const loading = ref(false)
const saving = ref(false)
const items = ref<User[]>([])
const allGroups = ref<Group[]>([])
const page = ref(1)
const pageSize = ref(20)
const pages = ref(1)
const total = ref(0)
const selectedIds = ref<number[]>([])
const filters = reactive({ search: '', role: '', status: '' })

watch([() => filters.role, () => filters.status], () => {
  selectedIds.value = []
})

const roleFilterOptions = [
  { label: '全部角色', value: '' },
  { label: '管理员', value: 'admin' },
  { label: '普通用户', value: 'user' },
]

const statusFilterOptions = [
  { label: '全部', value: '' },
  { label: '正常', value: 'active' },
  { label: '已禁用', value: 'disabled' },
]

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
const batchDisableConfirm = ref(false)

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

function onPageSizeChange(size: number) {
  pageSize.value = size
  void load(1)
}

let loadSeq = 0

async function load(p = page.value) {
  const seq = ++loadSeq
  loading.value = true
  try {
    const res = await adminApi.listUsers({
      page: p,
      page_size: pageSize.value,
      search: filters.search || undefined,
      role: filters.role || undefined,
      status: filters.status || undefined,
    })
    if (seq !== loadSeq) return
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
    selectedIds.value = []
  } catch (err) {
    if (seq !== loadSeq) return
    toast.error(err instanceof Error ? err.message : '加载用户失败')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

const formSnapshot = ref('')
const isFormDirty = computed(() => modalOpen.value && formSnapshot.value !== '' && JSON.stringify(form) !== formSnapshot.value)

watch(modalOpen, (open) => {
  if (!open) {
    form.password = ''
    formSnapshot.value = ''
  }
})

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
  formSnapshot.value = JSON.stringify(form)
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
  formSnapshot.value = JSON.stringify(form)
  modalOpen.value = true
}

async function saveUser() {
  saving.value = true
  try {
    const concurrency = Math.max(0, Math.trunc(Number(form.concurrency) || 0))
    const balance = Math.max(0, Number(form.balance) || 0)
    if (editingId.value) {
      await adminApi.updateUser(editingId.value, {
        email: form.email,
        username: form.username,
        password: form.password || undefined,
        role: form.role,
        status: form.status,
        concurrency,
        allowed_groups: form.allowed_groups,
        notes: form.notes,
      })
      toast.success('用户已更新')
      if (authStore.user?.id === editingId.value) {
        void authStore.refreshUser()
      }
    } else {
      await adminApi.createUser({ ...form, balance, concurrency })
      toast.success('用户已创建')
    }
    form.password = ''
    formSnapshot.value = ''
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
  const amount = Number(balanceForm.amount)
  if (!Number.isFinite(amount) || amount < 0) {
    toast.warning('请输入大于等于 0 的有效金额')
    return
  }
  saving.value = true
  try {
    const targetId = balanceTarget.value.id
    await adminApi.adjustUserBalance(targetId, { ...balanceForm, amount })
    toast.success('余额已调整')
    if (authStore.user?.id === targetId) {
      void authStore.refreshUser()
    }
    balanceTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '调账失败')
  } finally {
    saving.value = false
  }
}

let detailSeq = 0
const detailLoading = ref(false)

async function openDetail(u: User) {
  const seq = ++detailSeq
  detailUser.value = u
  detailKeys.value = []
  detailUsage.value = []
  detailLoading.value = true
  try {
    const [k, l] = await Promise.all([
      adminApi.getUserApiKeys(u.id, { page: 1, page_size: 50 }),
      adminApi.getUserUsage(u.id, { page: 1, page_size: 20 }),
    ])
    if (seq !== detailSeq) return
    detailKeys.value = k.items
    detailUsage.value = l.items
  } catch (err) {
    if (seq !== detailSeq) return
    toast.error(err instanceof Error ? err.message : '加载用户详情失败')
  } finally {
    if (seq === detailSeq) detailLoading.value = false
  }
}

async function batchDisable() {
  if (saving.value) return
  saving.value = true
  try {
    const res = await adminApi.batchDisableUsers(selectedIds.value)
    toast.success(`已禁用 ${res.affected} 个用户`)
    batchDisableConfirm.value = false
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '操作失败')
  } finally {
    saving.value = false
  }
}

async function confirmDelete() {
  if (!deleteTarget.value || saving.value) return
  saving.value = true
  try {
    await adminApi.deleteUser(deleteTarget.value.id)
    toast.success('用户已删除')
    deleteTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  } finally {
    saving.value = false
  }
}

onMounted(async () => {
  try {
    const [g] = await Promise.all([adminApi.listAllGroups(), load(1)])
    allGroups.value = g
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '初始化用户列表失败')
  }
})
</script>
