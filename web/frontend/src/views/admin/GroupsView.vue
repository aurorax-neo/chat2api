<template>
  <TablePageLayout title="账号分组管理" subtitle="配置分组平台、费率倍率、独占隔离、订阅制限额与模型白名单">
    <template #actions>
      <button type="button" class="btn-primary btn-sm" @click="openCreate">
        <Icon name="plus" size="xs" /> 新建分组
      </button>
    </template>

    <template #filters>
      <input
        v-model.trim="filters.search"
        type="text"
        placeholder="搜索分组名称或描述..."
        class="input max-w-xs"
        @keyup.enter="load(1)"
      />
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
          <th class="px-5 py-3">分组名称</th>
          <th class="px-4 py-3">平台 / 模式</th>
          <th class="px-4 py-3">倍率 / RPM</th>
          <th class="px-4 py-3">账号 / API Key</th>
          <th class="px-4 py-3">订阅限额 (日/周/月)</th>
          <th class="px-4 py-3">状态</th>
          <th class="px-5 py-3 text-right">操作</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading">
          <td colspan="7" class="px-5 py-10 text-center text-gray-400">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-gray-400">暂无分组</td>
        </tr>
        <tr v-for="g in items" :key="g.id" class="table-row">
          <td class="px-5 py-3.5">
            <div class="flex items-center gap-2">
              <span class="font-semibold text-gray-900 dark:text-white">{{ g.name }}</span>
              <span
                v-if="g.is_exclusive"
                class="rounded-md bg-amber-50 px-1.5 py-0.5 text-[10px] font-semibold text-amber-700 dark:bg-amber-500/15 dark:text-amber-300"
              >
                独占
              </span>
            </div>
            <div v-if="g.description" class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">{{ g.description }}</div>
          </td>
          <td class="px-4 py-3.5">
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="rounded-md bg-teal-50 px-2 py-0.5 font-mono text-xs font-medium text-teal-700 dark:bg-teal-500/15 dark:text-teal-300">
                {{ g.platform }}
              </span>
              <StatusBadge :status="g.subscription_type" />
            </div>
          </td>
          <td class="px-4 py-3.5 font-mono text-xs">
            <div>{{ g.rate_multiplier }}x</div>
            <div class="text-gray-400">RPM: {{ g.rpm_limit > 0 ? g.rpm_limit : '不限' }}</div>
          </td>
          <td class="px-4 py-3.5 font-mono text-xs">
            <div class="text-gray-800 dark:text-gray-200">{{ g.active_account_count ?? 0 }} / {{ g.account_count ?? 0 }} 账号</div>
            <div class="text-gray-400">{{ g.key_count ?? 0 }} Keys</div>
          </td>
          <td class="px-4 py-3.5 font-mono text-xs text-gray-500 dark:text-dark-400">
            <span v-if="g.subscription_type === 'subscription'">
              {{ g.daily_limit_usd ?? '∞' }} / {{ g.weekly_limit_usd ?? '∞' }} / {{ g.monthly_limit_usd ?? '∞' }}
            </span>
            <span v-else>按余额计费</span>
          </td>
          <td class="px-4 py-3.5">
            <StatusBadge :status="g.status" />
          </td>
          <td class="px-5 py-3.5 text-right">
            <div class="inline-flex items-center gap-1">
              <button type="button" class="btn-ghost btn-sm" @click="openEdit(g)">编辑</button>
              <button type="button" class="btn-ghost btn-sm text-rose-600 dark:text-rose-400" @click="deleteTarget = g">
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

  <!-- Create / Edit Group Modal -->
  <BaseModal :show="modalOpen" :title="editingId ? '编辑账号分组' : '新建账号分组'" width="lg" @close="modalOpen = false">
    <form class="space-y-4" @submit.prevent="saveGroup">
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">分组名称 *</label>
          <input v-model.trim="form.name" type="text" required placeholder="例如：chatgpt-team" class="input" />
        </div>
        <div>
          <label class="input-label">目标平台 *</label>
          <select v-model="form.platform" class="input">
            <option
              v-for="p in platforms"
              :key="p.kind"
              :value="p.kind"
              :disabled="!p.enabled"
            >
              {{ p.display_name }}{{ p.enabled ? '（已启用）' : ' — 预留扩展口子（即将支持）' }}
            </option>
          </select>
        </div>
      </div>

      <div>
        <label class="input-label">分组说明</label>
        <input v-model.trim="form.description" type="text" placeholder="给用户或管理员看的分组用途说明" class="input" />
      </div>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-4">
        <div>
          <label class="input-label">费率倍率</label>
          <input v-model.number="form.rate_multiplier" type="number" step="0.1" min="0.1" class="input" />
        </div>
        <div>
          <label class="input-label">RPM 限流（0=不限）</label>
          <input v-model.number="form.rpm_limit" type="number" min="0" class="input" />
        </div>
        <div>
          <label class="input-label">排序值</label>
          <input v-model.number="form.sort_order" type="number" class="input" />
        </div>
        <div>
          <label class="input-label">状态</label>
          <select v-model="form.status" class="input">
            <option value="active">正常</option>
            <option value="inactive">停用</option>
          </select>
        </div>
      </div>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">计费模式</label>
          <select v-model="form.subscription_type" class="input">
            <option value="standard">standard（按用户余额扣费）</option>
            <option value="subscription">subscription（仅限分组订阅制）</option>
          </select>
        </div>
        <div class="flex items-end pb-2">
          <label class="inline-flex cursor-pointer items-center gap-2 text-sm text-gray-700 dark:text-dark-200">
            <input v-model="form.is_exclusive" type="checkbox" class="h-4 w-4 accent-primary-600" />
            <span>设为独占分组（仅明确授权的用户可见）</span>
          </label>
        </div>
      </div>

      <div v-if="form.subscription_type === 'subscription'" class="grid grid-cols-1 gap-4 rounded-xl bg-indigo-50/60 p-4 dark:bg-indigo-500/10 sm:grid-cols-3">
        <div>
          <label class="input-label">日限额 USD（留空不限）</label>
          <input v-model="form.daily_limit_str" type="number" step="0.01" min="0" placeholder="不限" class="input" />
        </div>
        <div>
          <label class="input-label">周限额 USD（留空不限）</label>
          <input v-model="form.weekly_limit_str" type="number" step="0.01" min="0" placeholder="不限" class="input" />
        </div>
        <div>
          <label class="input-label">月限额 USD（留空不限）</label>
          <input v-model="form.monthly_limit_str" type="number" step="0.01" min="0" placeholder="不限" class="input" />
        </div>
      </div>

      <div>
        <label class="input-label">模型白名单（逗号或换行分隔，留空允许全部）</label>
        <textarea v-model="form.allowlist_text" rows="2" placeholder="例如：gpt-5, gpt-5-codex, gpt-4o" class="input font-mono text-xs" />
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="saveGroup">
        {{ saving ? '保存中...' : '保存分组' }}
      </button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除分组"
    :message="`确认删除分组「${deleteTarget?.name}」？若分组下仍有绑定的 API Key 或活跃订阅，系统将阻止删除。`"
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
import type { Group, PlatformDescriptor } from '@/types/api'

const toast = useToastStore()
const loading = ref(false)
const saving = ref(false)
const items = ref<Group[]>([])
const platforms = ref<PlatformDescriptor[]>([])
const page = ref(1)
const pages = ref(1)
const total = ref(0)
const filters = reactive({ search: '', status: '' })

const modalOpen = ref(false)
const editingId = ref<number | null>(null)
const deleteTarget = ref<Group | null>(null)

const form = reactive({
  name: '',
  description: '',
  platform: 'chatgpt',
  rate_multiplier: 1.0,
  is_exclusive: false,
  subscription_type: 'standard' as 'standard' | 'subscription',
  daily_limit_str: '',
  weekly_limit_str: '',
  monthly_limit_str: '',
  allowlist_text: '',
  rpm_limit: 0,
  status: 'active' as 'active' | 'inactive',
  sort_order: 0,
})

function parseOptionalNum(val: string): number | null {
  const s = String(val ?? '').trim()
  if (!s) return null
  const n = Number(s)
  return Number.isFinite(n) && n >= 0 ? n : null
}

async function load(p = page.value) {
  loading.value = true
  try {
    const res = await adminApi.listGroups({
      page: p,
      page_size: 20,
      search: filters.search || undefined,
      status: filters.status || undefined,
    })
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载分组失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editingId.value = null
  Object.assign(form, {
    name: '',
    description: '',
    platform: 'chatgpt',
    rate_multiplier: 1.0,
    is_exclusive: false,
    subscription_type: 'standard',
    daily_limit_str: '',
    weekly_limit_str: '',
    monthly_limit_str: '',
    allowlist_text: '',
    rpm_limit: 0,
    status: 'active',
    sort_order: 0,
  })
  modalOpen.value = true
}

function openEdit(g: Group) {
  editingId.value = g.id
  Object.assign(form, {
    name: g.name,
    description: g.description || '',
    platform: g.platform || 'chatgpt',
    rate_multiplier: g.rate_multiplier || 1.0,
    is_exclusive: g.is_exclusive,
    subscription_type: g.subscription_type,
    daily_limit_str: g.daily_limit_usd != null ? String(g.daily_limit_usd) : '',
    weekly_limit_str: g.weekly_limit_usd != null ? String(g.weekly_limit_usd) : '',
    monthly_limit_str: g.monthly_limit_usd != null ? String(g.monthly_limit_usd) : '',
    allowlist_text: (g.model_allowlist || []).join(', '),
    rpm_limit: g.rpm_limit || 0,
    status: g.status,
    sort_order: g.sort_order || 0,
  })
  modalOpen.value = true
}

async function saveGroup() {
  saving.value = true
  try {
    const daily = parseOptionalNum(form.daily_limit_str)
    const weekly = parseOptionalNum(form.weekly_limit_str)
    const monthly = parseOptionalNum(form.monthly_limit_str)
    const allowlist = form.allowlist_text
      .split(/[\n,]/)
      .map((s) => s.trim())
      .filter(Boolean)

    const payload: Record<string, unknown> = {
      name: form.name,
      description: form.description,
      platform: form.platform,
      rate_multiplier: form.rate_multiplier,
      is_exclusive: form.is_exclusive,
      subscription_type: form.subscription_type,
      daily_limit_usd: daily,
      clear_daily_limit: daily === null,
      weekly_limit_usd: weekly,
      clear_weekly_limit: weekly === null,
      monthly_limit_usd: monthly,
      clear_monthly_limit: monthly === null,
      model_allowlist: allowlist,
      rpm_limit: form.rpm_limit,
      status: form.status,
      sort_order: form.sort_order,
    }
    if (editingId.value) {
      await adminApi.updateGroup(editingId.value, payload)
      toast.success('分组已更新')
    } else {
      await adminApi.createGroup(payload)
      toast.success('分组已创建')
    }
    modalOpen.value = false
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function confirmDelete() {
  if (!deleteTarget.value) return
  try {
    await adminApi.deleteGroup(deleteTarget.value.id)
    toast.success('分组已删除')
    deleteTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  }
}

onMounted(async () => {
  const [p] = await Promise.all([adminApi.getPlatforms(), load(1)])
  platforms.value = p
})
</script>
