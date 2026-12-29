<template>
  <TablePageLayout
    title="账号分组管理"
    subtitle="配置分组平台、费率倍率、独占隔离、订阅制限额与模型白名单"
    :refreshing="loading"
    :show-refresh="true"
    @refresh="load()"
  >
    <template #actions>
      <button type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openCreate">
        <Icon name="plus" size="xs" /> 新建分组
      </button>
    </template>

    <template #filters>
      <div class="relative w-full sm:w-64">
        <Icon name="search" size="xs" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
        <input
          v-model.trim="filters.search"
          type="text"
          placeholder="搜索分组名称或描述..."
          class="input pl-8"
          @keyup.enter="load(1)"
        />
      </div>
      <SegmentedPillGroup
        v-model="filters.status"
        :options="[
          { label: '全部', value: '' },
          { label: '正常', value: 'active' },
          { label: '停用', value: 'inactive' },
        ]"
        aria-label="按分组状态筛选"
        @update:model-value="load(1)"
      />
      <button type="button" class="btn-secondary" @click="load(1)">查询</button>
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
        <tr v-if="loading && items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-xs text-muted-foreground">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无分组</td>
        </tr>
        <tr v-for="g in items" :key="g.id" class="table-row">
          <td class="px-5 py-3.5">
            <div class="flex items-center gap-2">
              <span class="font-semibold text-foreground">{{ g.name }}</span>
              <span
                v-if="g.is_exclusive"
                class="rounded-md border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[10px] font-semibold text-amber-700 dark:text-amber-300"
              >
                独占
              </span>
            </div>
            <div v-if="g.description" class="mt-0.5 text-xs text-muted-foreground">{{ g.description }}</div>
          </td>
          <td class="px-4 py-3.5">
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="rounded-md border border-emerald-500/25 bg-emerald-500/10 px-2 py-0.5 font-mono text-xs font-medium text-emerald-700 dark:text-emerald-300">
                {{ g.platform }}
              </span>
              <StatusBadge :status="g.subscription_type" />
            </div>
          </td>
          <td class="num px-4 py-3.5 font-mono text-xs">
            <div class="text-foreground">{{ g.rate_multiplier }}x</div>
            <div class="text-muted-foreground">RPM: {{ g.rpm_limit > 0 ? g.rpm_limit : '不限' }}</div>
          </td>
          <td class="num px-4 py-3.5 font-mono text-xs">
            <div class="text-foreground">{{ g.active_account_count ?? 0 }} / {{ g.account_count ?? 0 }} 账号</div>
            <div class="text-muted-foreground">{{ g.key_count ?? 0 }} Keys</div>
          </td>
          <td class="num px-4 py-3.5 font-mono text-xs text-muted-foreground">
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
              <button type="button" class="btn-ghost btn-sm text-destructive" @click="deleteTarget = g">删除</button>
            </div>
          </td>
        </tr>
      </tbody>
    </table>

    <template #pagination>
      <Pagination :page="page" :pages="pages" :total="total" :page-size="pageSize" @change="load" @update:page-size="onPageSizeChange" />
    </template>
  </TablePageLayout>

  <!-- Create / Edit Group Modal -->
  <BaseModal :show="modalOpen" :title="editingId ? '编辑账号分组' : '新建账号分组'" width="lg" :dirty="isFormDirty" @close="modalOpen = false">
    <form id="group-edit-form" class="space-y-4" @submit.prevent="saveGroup">
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">分组名称 *</label>
          <input v-model.trim="form.name" type="text" required placeholder="例如：chatgpt-team" class="input" />
        </div>
        <div>
          <label class="input-label">目标平台 *</label>
          <UiSelect
            :model-value="form.platform"
            :options="platformOptions"
            @update:model-value="(v) => (form.platform = String(v))"
          />
        </div>
      </div>

      <div>
        <label class="input-label">分组说明</label>
        <input v-model.trim="form.description" type="text" placeholder="给用户或管理员看的分组用途说明" class="input" />
      </div>

      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-4">
        <div>
          <label class="input-label">费率倍率</label>
          <input v-model.number="form.rate_multiplier" type="number" step="0.1" min="0.1" class="input num" />
        </div>
        <div>
          <label class="input-label">RPM 限流</label>
          <input v-model.number="form.rpm_limit" type="number" min="0" placeholder="0 表示不限" class="input num" />
        </div>
        <div>
          <label class="input-label">排序值</label>
          <input v-model.number="form.sort_order" type="number" class="input num" />
        </div>
        <div>
          <label class="input-label">状态</label>
          <UiSelect
            :model-value="form.status"
            :options="[
              { label: '正常', value: 'active' },
              { label: '停用', value: 'inactive' },
            ]"
            @update:model-value="(v) => (form.status = v as 'active' | 'inactive')"
          />
        </div>
      </div>

      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">计费模式</label>
          <UiSelect
            :model-value="form.subscription_type"
            :options="[
              { label: 'standard（按用户余额扣费）', value: 'standard' },
              { label: 'subscription（仅限分组订阅制）', value: 'subscription' },
            ]"
            @update:model-value="(v) => (form.subscription_type = v as 'standard' | 'subscription')"
          />
        </div>
        <div class="flex h-10 items-center">
          <UiSwitch v-model="form.is_exclusive" label="设为独占分组" description="仅授权用户可见" />
        </div>
      </div>

      <div
        v-if="form.subscription_type === 'subscription'"
        class="grid grid-cols-1 gap-4 rounded-card border border-info/25 bg-info/10 p-4 sm:grid-cols-3"
      >
        <div>
          <label class="input-label">日限额 USD（留空不限）</label>
          <input v-model="form.daily_limit_str" type="number" step="0.01" min="0" placeholder="不限" class="input num" />
        </div>
        <div>
          <label class="input-label">周限额 USD（留空不限）</label>
          <input v-model="form.weekly_limit_str" type="number" step="0.01" min="0" placeholder="不限" class="input num" />
        </div>
        <div>
          <label class="input-label">月限额 USD（留空不限）</label>
          <input v-model="form.monthly_limit_str" type="number" step="0.01" min="0" placeholder="不限" class="input num" />
        </div>
      </div>

      <div>
        <label class="input-label">模型白名单（逗号或换行分隔，留空允许全部）</label>
        <textarea v-model="form.allowlist_text" rows="2" placeholder="例如：gpt-5, gpt-5-codex, gpt-4o" class="input font-mono text-xs" />
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="submit" form="group-edit-form" class="btn-primary btn-sm" :disabled="saving">
        {{ saving ? '保存中...' : '保存分组' }}
      </button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除分组"
    :message="`确认删除分组「${deleteTarget?.name}」？若分组下仍有绑定的 API Key 或活跃订阅，系统将阻止删除。`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="deleteTarget = null"
    @confirm="confirmDelete"
  />
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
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
import type { Group, PlatformDescriptor } from '@/types/api'

const toast = useToastStore()
const loading = ref(false)
const saving = ref(false)
const items = ref<Group[]>([])
const platforms = ref<PlatformDescriptor[]>([])
const page = ref(1)
const pageSize = ref(20)
const pages = ref(1)
const total = ref(0)
const filters = reactive({ search: '', status: '' })

const modalOpen = ref(false)
const editingId = ref<number | null>(null)
const deleteTarget = ref<Group | null>(null)

const platformOptions = computed(() =>
  platforms.value.length > 0
    ? platforms.value.map((p) => ({ label: p.display_name, value: p.kind }))
    : [{ label: 'ChatGPT (Web)', value: 'chatgpt' }],
)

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

const formSnapshot = ref('')
const isFormDirty = computed(() => modalOpen.value && formSnapshot.value !== '' && JSON.stringify(form) !== formSnapshot.value)

function parseOptionalLimit(val: unknown, label: string): { value: number | null; error?: string } {
  const s = String(val ?? '').trim()
  if (!s) return { value: null }
  const n = Number(s)
  if (!Number.isFinite(n) || n < 0) {
    return { value: null, error: `${label}必须为大于等于 0 的有效数字（留空表示不限）` }
  }
  return { value: n }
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
    const res = await adminApi.listGroups({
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
    toast.error(err instanceof Error ? err.message : '加载分组失败')
  } finally {
    if (seq === loadSeq) loading.value = false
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
  formSnapshot.value = JSON.stringify(form)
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
  formSnapshot.value = JSON.stringify(form)
  modalOpen.value = true
}

async function saveGroup() {
  const dailyRes = parseOptionalLimit(form.daily_limit_str, '日限额')
  const weeklyRes = parseOptionalLimit(form.weekly_limit_str, '周限额')
  const monthlyRes = parseOptionalLimit(form.monthly_limit_str, '月限额')
  const limitErr = dailyRes.error || weeklyRes.error || monthlyRes.error
  if (limitErr) {
    toast.warning(limitErr)
    return
  }
  const rateMultiplier = Number(form.rate_multiplier)
  if (!Number.isFinite(rateMultiplier) || rateMultiplier <= 0) {
    toast.warning('费率倍率必须大于 0')
    return
  }
  saving.value = true
  try {
    const daily = dailyRes.value
    const weekly = weeklyRes.value
    const monthly = monthlyRes.value
    const allowlist = form.allowlist_text
      .split(/[\n,]/)
      .map((s) => s.trim())
      .filter(Boolean)

    const payload: Record<string, unknown> = {
      name: form.name,
      description: form.description,
      platform: form.platform,
      rate_multiplier: rateMultiplier,
      is_exclusive: form.is_exclusive,
      subscription_type: form.subscription_type,
      daily_limit_usd: daily,
      clear_daily_limit: daily === null,
      weekly_limit_usd: weekly,
      clear_weekly_limit: weekly === null,
      monthly_limit_usd: monthly,
      clear_monthly_limit: monthly === null,
      model_allowlist: allowlist,
      rpm_limit: Math.max(0, Math.trunc(Number(form.rpm_limit) || 0)),
      status: form.status,
      sort_order: Math.trunc(Number(form.sort_order) || 0),
    }
    if (editingId.value) {
      await adminApi.updateGroup(editingId.value, payload)
      toast.success('分组已更新')
    } else {
      await adminApi.createGroup(payload)
      toast.success('分组已创建')
    }
    formSnapshot.value = JSON.stringify(form)
    modalOpen.value = false
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function confirmDelete() {
  if (!deleteTarget.value || saving.value) return
  saving.value = true
  try {
    await adminApi.deleteGroup(deleteTarget.value.id)
    toast.success('分组已删除')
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
    const [p] = await Promise.all([adminApi.getPlatforms(), load(1)])
    platforms.value = p.filter((item) => item.enabled)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '初始化分组页面失败')
  }
})
</script>
