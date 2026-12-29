<template>
  <TablePageLayout
    title="全站 API Keys"
    subtitle="统一管理全部用户的网关 API Key、绑定分组、限额与重置操作"
    :refreshing="loading"
    :show-refresh="true"
    @refresh="load()"
  >
    <template #actions>
      <button type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openCreate">
        <Icon name="plus" size="xs" /> 新建 API Key
      </button>
    </template>

    <template #filters>
      <div class="relative w-full sm:w-64">
        <Icon name="search" size="xs" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
        <input
          v-model.trim="filters.search"
          type="text"
          placeholder="搜索密钥名称、Key 或用户邮箱..."
          class="input pl-8"
          @keyup.enter="load(1)"
        />
      </div>
      <UiSelect
        :model-value="filters.group_id"
        :options="groupFilterOptions"
        width-class="w-full sm:w-44"
        @update:model-value="(v) => { filters.group_id = Number(v) || 0; load(1) }"
      />
      <SegmentedPillGroup
        v-model="filters.status"
        :options="[
          { label: '全部', value: '' },
          { label: '正常', value: 'active' },
          { label: '停用', value: 'inactive' },
        ]"
        aria-label="按密钥状态筛选"
        @update:model-value="load(1)"
      />
      <button type="button" class="btn-secondary" @click="load(1)">查询</button>
    </template>

    <table class="min-w-full text-sm">
      <thead class="table-head">
        <tr>
          <th class="px-5 py-3">名称 / Key</th>
          <th class="px-4 py-3">归属用户</th>
          <th class="px-4 py-3">绑定分组</th>
          <th class="px-4 py-3">额度 / Token</th>
          <th class="px-4 py-3">状态</th>
          <th class="px-5 py-3 text-right">操作</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading && items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-xs text-muted-foreground">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无 API Key</td>
        </tr>
        <tr v-for="k in items" :key="k.id" class="table-row">
          <td class="px-5 py-3.5">
            <div class="font-semibold text-foreground">{{ k.name }}</div>
            <div class="mt-0.5 flex items-center gap-1.5 font-mono text-xs text-muted-foreground">
              <span>{{ maskSecret(k.key) }}</span>
              <button type="button" class="text-primary hover:opacity-80" title="复制完整 Key" @click="copyKey(k.key)">
                <Icon name="copy" size="xs" />
              </button>
            </div>
          </td>
          <td class="px-4 py-3.5 text-xs text-foreground">
            {{ k.user_email || `User #${k.user_id}` }}
          </td>
          <td class="px-4 py-3.5">
            <span class="rounded-md border border-primary/20 bg-primary/10 px-2 py-0.5 text-xs font-medium text-primary">
              {{ k.group_name || `#${k.group_id}` }}
            </span>
          </td>
          <td class="num px-4 py-3.5 font-mono text-xs">
            <div class="text-foreground">{{ formatUSD(k.quota_used) }} / {{ k.quota > 0 ? formatUSD(k.quota) : '∞' }}</div>
            <div class="text-muted-foreground">{{ formatTokens(k.used_tokens) }} tok</div>
          </td>
          <td class="px-4 py-3.5">
            <StatusBadge :status="k.status" />
          </td>
          <td class="px-5 py-3.5 text-right">
            <div class="inline-flex items-center gap-1">
              <button type="button" class="btn-ghost btn-sm" @click="openEdit(k)">编辑</button>
              <button type="button" class="btn-ghost btn-sm" @click="resetTarget = k">重置 Key</button>
              <button type="button" class="btn-ghost btn-sm" @click="toggleStatus(k)">
                {{ k.status === 'active' ? '停用' : '启用' }}
              </button>
              <button type="button" class="btn-ghost btn-sm text-destructive" @click="deleteTarget = k">删除</button>
            </div>
          </td>
        </tr>
      </tbody>
    </table>

    <template #pagination>
      <Pagination :page="page" :pages="pages" :total="total" :page-size="pageSize" @change="load" @update:page-size="onPageSizeChange" />
    </template>
  </TablePageLayout>

  <BaseModal :show="modalOpen" title="为用户创建 API Key" width="md" @close="modalOpen = false">
    <form id="admin-apikey-form" class="space-y-4" @submit.prevent="createKey">
      <div>
        <label class="input-label">归属用户 *</label>
        <UiSelect
          :model-value="form.user_id"
          :options="userOptions"
          :searchable="true"
          search-placeholder="输入邮箱或用户名远程检索..."
          placeholder="选择归属用户"
          @search="onUserSearch"
          @update:model-value="onSelectUser"
        />
      </div>
      <div>
        <label class="input-label">绑定分组 *</label>
        <UiSelect
          :model-value="form.group_id"
          :options="groupOptions"
          placeholder="选择分组"
          @update:model-value="(v) => (form.group_id = Number(v))"
        />
      </div>
      <div>
        <label class="input-label">密钥名称 *</label>
        <input v-model.trim="form.name" type="text" required placeholder="例如：生产客户端密钥" class="input" />
      </div>
      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">USD 额度（0 表示不限）</label>
          <input v-model.number="form.quota" type="number" step="0.01" min="0" placeholder="0" class="input num" />
        </div>
        <div>
          <label class="input-label">有效天数（0 表示永久）</label>
          <input v-model.number="form.expires_in_days" type="number" min="0" placeholder="0" class="input num" />
        </div>
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="submit" form="admin-apikey-form" class="btn-primary btn-sm" :disabled="saving">创建</button>
    </template>
  </BaseModal>

  <BaseModal :show="editOpen" title="编辑 API Key 配额与策略" width="md" @close="editOpen = false">
    <form id="admin-apikey-edit-form" class="space-y-4" @submit.prevent="saveEditKey">
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">密钥名称 *</label>
          <input v-model.trim="editForm.name" type="text" required class="input" />
        </div>
        <div>
          <label class="input-label">绑定分组 *</label>
          <UiSelect
            :model-value="editForm.group_id"
            :options="groupOptions"
            @update:model-value="(v) => (editForm.group_id = Number(v))"
          />
        </div>
      </div>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">USD 总额度（0 表示不限）</label>
          <input v-model.number="editForm.quota" type="number" step="0.01" min="0" class="input num" />
        </div>
        <div>
          <label class="input-label">Token 总额度（0 表示不限）</label>
          <input v-model.number="editForm.quota_tokens" type="number" min="0" class="input num" />
        </div>
      </div>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <div>
          <label class="input-label">5h 限额 USD</label>
          <input v-model.number="editForm.rate_limit_5h" type="number" step="0.01" min="0" class="input num" />
        </div>
        <div>
          <label class="input-label">24h 限额 USD</label>
          <input v-model.number="editForm.rate_limit_1d" type="number" step="0.01" min="0" class="input num" />
        </div>
        <div>
          <label class="input-label">7d 限额 USD</label>
          <input v-model.number="editForm.rate_limit_7d" type="number" step="0.01" min="0" class="input num" />
        </div>
      </div>

      <div class="space-y-2 rounded-card border border-border bg-muted/35 p-3">
        <UiSwitch v-model="editForm.reset_quota" label="重置已消耗 USD 额度 (quota_used → 0)" />
        <UiSwitch v-model="editForm.reset_usage" label="重置累计调用次数与 Token 计数" />
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="editOpen = false">取消</button>
      <button type="submit" form="admin-apikey-edit-form" class="btn-primary btn-sm" :disabled="saving">
        {{ saving ? '保存中...' : '保存变更' }}
      </button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!resetTarget"
    title="重置 API Key"
    :message="`确认重置密钥「${resetTarget?.name}」？旧密钥将立即失效，新密钥将自动复制到剪贴板。`"
    confirm-text="确认重置"
    :loading="saving"
    @cancel="resetTarget = null"
    @confirm="confirmResetKey"
  />

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除 API Key"
    :message="`确认永久删除密钥「${deleteTarget?.name}」？`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="deleteTarget = null"
    @confirm="confirmDelete"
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
import UiSwitch from '@/components/ui/UiSwitch.vue'
import { useToastStore } from '@/stores/toast'
import type { APIKey, Group, User } from '@/types/api'
import { copyToClipboard, formatTokens, formatUSD, maskSecret } from '@/utils/format'

const toast = useToastStore()
const loading = ref(false)
const saving = ref(false)
const items = ref<APIKey[]>([])
const allGroups = ref<Group[]>([])
const users = ref<User[]>([])
const page = ref(1)
const pageSize = ref(20)
const pages = ref(1)
const total = ref(0)
const filters = reactive({ search: '', status: '', group_id: 0 })

const modalOpen = ref(false)
const editOpen = ref(false)
const editingKey = ref<APIKey | null>(null)
const resetTarget = ref<APIKey | null>(null)
const deleteTarget = ref<APIKey | null>(null)
const pinnedUser = ref<User | null>(null)
const form = reactive({ user_id: 0, group_id: 0, name: '', quota: 0, expires_in_days: 0 })
const editForm = reactive({
  name: '',
  group_id: 0,
  quota: 0,
  quota_tokens: 0,
  rate_limit_5h: 0,
  rate_limit_1d: 0,
  rate_limit_7d: 0,
  reset_quota: false,
  reset_usage: false,
})

let searchTimer: ReturnType<typeof setTimeout> | null = null
let userSearchSeq = 0
let loadSeq = 0

const groupFilterOptions = computed(() => [
  { label: '全部分组', value: 0 },
  ...allGroups.value.map((g) => ({ label: g.name, value: g.id })),
])

const groupOptions = computed(() => allGroups.value.map((g) => ({ label: g.name, value: g.id })))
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
    const res = await adminApi.listApiKeys({
      page: p,
      page_size: pageSize.value,
      search: filters.search || undefined,
      status: filters.status || undefined,
      group_id: filters.group_id || undefined,
    })
    if (seq !== loadSeq) return
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
  } catch (err) {
    if (seq !== loadSeq) return
    toast.error(err instanceof Error ? err.message : '加载 API Keys 失败')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function openCreate() {
  onUserSearch('')
  const firstUser = users.value[0] || null
  pinnedUser.value = firstUser
  Object.assign(form, {
    user_id: firstUser?.id || 0,
    group_id: allGroups.value[0]?.id || 0,
    name: '',
    quota: 0,
    expires_in_days: 0,
  })
  modalOpen.value = true
}

async function createKey() {
  saving.value = true
  try {
    const k = await adminApi.createApiKey({
      ...form,
      quota: Math.max(0, Number(form.quota) || 0),
      expires_in_days: Math.max(0, Math.trunc(Number(form.expires_in_days) || 0)),
    })
    const copied = await copyToClipboard(k.key)
    toast.success(copied ? '密钥已创建并复制' : '密钥已创建（请手动复制）')
    modalOpen.value = false
    await load(1)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '创建失败')
  } finally {
    saving.value = false
  }
}

function openEdit(k: APIKey) {
  editingKey.value = k
  Object.assign(editForm, {
    name: k.name,
    group_id: k.group_id,
    quota: k.quota || 0,
    quota_tokens: k.quota_tokens || 0,
    rate_limit_5h: k.rate_limit_5h || 0,
    rate_limit_1d: k.rate_limit_1d || 0,
    rate_limit_7d: k.rate_limit_7d || 0,
    reset_quota: false,
    reset_usage: false,
  })
  editOpen.value = true
}

async function saveEditKey() {
  if (!editingKey.value || saving.value) return
  saving.value = true
  try {
    await adminApi.updateApiKey(editingKey.value.id, {
      name: editForm.name,
      group_id: editForm.group_id,
      quota: Math.max(0, Number(editForm.quota) || 0),
      quota_tokens: Math.max(0, Math.trunc(Number(editForm.quota_tokens) || 0)),
      rate_limit_5h: Math.max(0, Number(editForm.rate_limit_5h) || 0),
      rate_limit_1d: Math.max(0, Number(editForm.rate_limit_1d) || 0),
      rate_limit_7d: Math.max(0, Number(editForm.rate_limit_7d) || 0),
      reset_quota: editForm.reset_quota,
      reset_usage: editForm.reset_usage,
    })
    toast.success('API Key 已更新')
    editOpen.value = false
    editingKey.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '更新失败')
  } finally {
    saving.value = false
  }
}

async function confirmResetKey() {
  if (!resetTarget.value || saving.value) return
  saving.value = true
  try {
    const updated = await adminApi.resetApiKey(resetTarget.value.id)
    const copied = await copyToClipboard(updated.key)
    toast.success(copied ? '密钥已重置并复制到剪贴板' : '密钥已重置（请手动复制）')
    resetTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '重置失败')
  } finally {
    saving.value = false
  }
}

async function toggleStatus(k: APIKey) {
  try {
    await adminApi.updateApiKey(k.id, { status: k.status === 'active' ? 'inactive' : 'active' })
    toast.success('状态已更新')
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '状态更新失败')
  }
}

async function confirmDelete() {
  if (!deleteTarget.value || saving.value) return
  saving.value = true
  try {
    await adminApi.deleteApiKey(deleteTarget.value.id)
    toast.success('已删除')
    deleteTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  } finally {
    saving.value = false
  }
}

async function copyKey(val: string) {
  if (await copyToClipboard(val)) toast.success('已复制完整 Key')
}

onMounted(async () => {
  try {
    const [g, u] = await Promise.all([
      adminApi.listAllGroups(),
      adminApi.listUsers({ page: 1, page_size: 200 }),
      load(1),
    ])
    allGroups.value = g
    users.value = u.items
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载密钥列表失败')
  }
})

onBeforeUnmount(() => {
  if (searchTimer) clearTimeout(searchTimer)
})
</script>
