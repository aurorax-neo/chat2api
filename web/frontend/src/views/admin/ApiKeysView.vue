<template>
  <TablePageLayout title="全站 API Keys" subtitle="统一管理全部用户的网关 API Key、绑定分组、限额与重置操作">
    <template #actions>
      <button type="button" class="btn-primary btn-sm" @click="openCreate">
        <Icon name="plus" size="xs" /> 新建 API Key
      </button>
    </template>

    <template #filters>
      <input
        v-model.trim="filters.search"
        type="text"
        placeholder="搜索密钥名称、Key 或用户邮箱..."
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
        <option value="inactive">停用</option>
      </select>
      <button type="button" class="btn-secondary btn-sm" @click="load(1)">查询</button>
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
        <tr v-if="loading">
          <td colspan="6" class="px-5 py-10 text-center text-gray-400">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-gray-400">暂无 API Key</td>
        </tr>
        <tr v-for="k in items" :key="k.id" class="table-row">
          <td class="px-5 py-3.5">
            <div class="font-semibold text-gray-900 dark:text-white">{{ k.name }}</div>
            <div class="flex items-center gap-1.5 font-mono text-xs text-gray-500">
              <span>{{ maskSecret(k.key) }}</span>
              <button type="button" class="text-primary-600" @click="copyKey(k.key)">
                <Icon name="copy" size="xs" />
              </button>
            </div>
          </td>
          <td class="px-4 py-3.5 text-xs">
            <div class="text-gray-800 dark:text-gray-200">{{ k.user_email || `User #${k.user_id}` }}</div>
          </td>
          <td class="px-4 py-3.5">
            <span class="rounded-md bg-primary-50 px-2 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-500/15 dark:text-primary-300">
              {{ k.group_name || `#${k.group_id}` }}
            </span>
          </td>
          <td class="px-4 py-3.5 font-mono text-xs">
            <div>{{ formatUSD(k.quota_used) }} / {{ k.quota > 0 ? formatUSD(k.quota) : '∞' }}</div>
            <div class="text-gray-400">{{ formatTokens(k.used_tokens) }} tok</div>
          </td>
          <td class="px-4 py-3.5">
            <StatusBadge :status="k.status" />
          </td>
          <td class="px-5 py-3.5 text-right">
            <div class="inline-flex items-center gap-1">
              <button type="button" class="btn-ghost btn-sm" @click="resetKey(k)">重置 Key</button>
              <button type="button" class="btn-ghost btn-sm" @click="toggleStatus(k)">
                {{ k.status === 'active' ? '停用' : '启用' }}
              </button>
              <button type="button" class="btn-ghost btn-sm text-rose-600 dark:text-rose-400" @click="deleteTarget = k">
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

  <BaseModal :show="modalOpen" title="为用户创建 API Key" width="md" @close="modalOpen = false">
    <form class="space-y-4" @submit.prevent="createKey">
      <div>
        <label class="input-label">归属用户 *</label>
        <select v-model.number="form.user_id" required class="input">
          <option v-for="u in users" :key="u.id" :value="u.id">{{ u.email }} ({{ u.username }})</option>
        </select>
      </div>
      <div>
        <label class="input-label">绑定分组 *</label>
        <select v-model.number="form.group_id" required class="input">
          <option v-for="g in allGroups" :key="g.id" :value="g.id">{{ g.name }}</option>
        </select>
      </div>
      <div>
        <label class="input-label">密钥名称 *</label>
        <input v-model.trim="form.name" type="text" required class="input" />
      </div>
      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label" title="0 表示不限制">USD 额度</label>
          <input v-model.number="form.quota" type="number" step="0.01" min="0" placeholder="0 表示不限" class="input num" />
        </div>
        <div>
          <label class="input-label" title="0 表示永久有效">有效天数</label>
          <input v-model.number="form.expires_in_days" type="number" min="0" placeholder="0 表示永久" class="input num" />
        </div>
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="createKey">创建</button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除 API Key"
    :message="`确认永久删除密钥「${deleteTarget?.name}」？`"
    confirm-text="确认删除"
    @cancel="deleteTarget = null"
    @confirm="confirmDelete"
  />
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import BaseModal from '@/components/common/BaseModal.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import { adminApi } from '@/api/admin'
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
const pages = ref(1)
const total = ref(0)
const filters = reactive({ search: '', status: '', group_id: 0 })

const modalOpen = ref(false)
const deleteTarget = ref<APIKey | null>(null)
const form = reactive({ user_id: 0, group_id: 0, name: '', quota: 0, expires_in_days: 0 })

async function load(p = page.value) {
  loading.value = true
  try {
    const res = await adminApi.listApiKeys({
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
  } finally {
    loading.value = false
  }
}

function openCreate() {
  Object.assign(form, {
    user_id: users.value[0]?.id || 0,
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
    const k = await adminApi.createApiKey({ ...form })
    await copyToClipboard(k.key)
    toast.success('密钥已创建并复制')
    modalOpen.value = false
    await load(1)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '创建失败')
  } finally {
    saving.value = false
  }
}

async function resetKey(k: APIKey) {
  const updated = await adminApi.resetApiKey(k.id)
  await copyToClipboard(updated.key)
  toast.success('密钥已重置并复制到剪贴板')
  await load()
}

async function toggleStatus(k: APIKey) {
  await adminApi.updateApiKey(k.id, { status: k.status === 'active' ? 'inactive' : 'active' })
  toast.success('状态已更新')
  await load()
}

async function confirmDelete() {
  if (!deleteTarget.value) return
  await adminApi.deleteApiKey(deleteTarget.value.id)
  toast.success('已删除')
  deleteTarget.value = null
  await load()
}

async function copyKey(val: string) {
  if (await copyToClipboard(val)) toast.success('已复制完整 Key')
}

onMounted(async () => {
  const [g, u] = await Promise.all([adminApi.listAllGroups(), adminApi.listUsers({ page: 1, page_size: 100 }), load(1)])
  allGroups.value = g
  users.value = u.items
})
</script>
