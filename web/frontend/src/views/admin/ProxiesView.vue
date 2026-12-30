<template>
  <TablePageLayout
    title="代理管理"
    subtitle="配置 HTTP/HTTPS/SOCKS5 代理池、一键测速检测出口 IP 与查看账号绑定"
    :refreshing="loading"
    :show-refresh="true"
    @refresh="load()"
  >
    <template #actions>
      <button
        v-if="selectedIds.length > 0"
        type="button"
        class="btn-danger-soft h-9 px-3 text-xs"
        @click="batchDeleteConfirm = true"
      >
        批量删除 ({{ selectedIds.length }})
      </button>
      <button type="button" class="btn-secondary h-9 px-3 text-xs" @click="batchOpen = true">批量导入</button>
      <button type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openCreate">
        <Icon name="plus" size="xs" /> 添加代理
      </button>
    </template>

    <template #filters>
      <div class="relative w-full sm:w-64">
        <Icon name="search" size="xs" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
        <input
          v-model.trim="filters.search"
          type="text"
          placeholder="搜索代理名称或主机..."
          class="input pl-8"
          @keyup.enter="load(1)"
        />
      </div>
      <UiSelect
        :model-value="filters.protocol"
        :options="protocolFilterOptions"
        width-class="w-full sm:w-36"
        @update:model-value="(v) => { filters.protocol = String(v); load(1) }"
      />
      <SegmentedPillGroup
        v-model="filters.status"
        :options="[
          { label: '全部', value: '' },
          { label: '正常', value: 'active' },
          { label: '停用', value: 'inactive' },
        ]"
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
          <th class="px-4 py-3">名称 / 地址</th>
          <th class="px-4 py-3">协议</th>
          <th class="px-4 py-3">绑定账号</th>
          <th class="px-4 py-3">最近测速 / 出口 IP</th>
          <th class="px-4 py-3">状态</th>
          <th class="px-5 py-3 text-right">操作</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading && items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-xs text-muted-foreground">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无代理配置</td>
        </tr>
        <tr v-for="p in items" :key="p.id" class="table-row">
          <td class="px-4 py-3.5">
            <input v-model="selectedIds" type="checkbox" :value="p.id" class="h-4 w-4 rounded border-input accent-primary" />
          </td>
          <td class="px-4 py-3.5">
            <div class="font-semibold text-foreground">{{ p.name }}</div>
            <div class="font-mono text-xs text-muted-foreground">
              {{ p.host }}:{{ p.port }}{{ p.username ? ` (${p.username})` : '' }}
            </div>
          </td>
          <td class="px-4 py-3.5">
            <span class="rounded border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 font-mono text-xs font-medium uppercase text-sky-700 dark:text-sky-300">
              {{ p.protocol }}
            </span>
          </td>
          <td class="px-4 py-3.5">
            <button
              type="button"
              class="num rounded-control border border-border bg-muted/60 px-2.5 py-1 font-mono text-xs font-medium text-foreground transition-colors hover:border-primary/40 hover:bg-accent hover:text-primary"
              @click="openBoundAccounts(p)"
            >
              {{ p.account_count ?? 0 }} 个账号
            </button>
          </td>
          <td class="num px-4 py-3.5 font-mono text-xs">
            <div v-if="p.last_check_at">
              <span :class="p.last_ok ? 'text-emerald-600 dark:text-emerald-400' : 'text-destructive'">
                {{ p.last_ok ? `${p.latency_ms}ms` : '失败' }}
              </span>
              <span v-if="p.exit_ip" class="ml-1.5 text-muted-foreground">
                {{ p.exit_ip }}{{ p.exit_country ? ` (${p.exit_country})` : '' }}
              </span>
              <div v-if="!p.last_ok && p.last_error" class="max-w-xs truncate text-[11px] text-destructive" :title="p.last_error">
                {{ p.last_error }}
              </div>
            </div>
            <span v-else class="text-muted-foreground">未测试</span>
          </td>
          <td class="px-4 py-3.5">
            <StatusBadge :status="p.status" />
          </td>
          <td class="px-5 py-3.5 text-right">
            <div class="inline-flex items-center gap-1">
              <button type="button" class="btn-ghost btn-sm" :disabled="testingIds.has(p.id)" @click="testProxy(p)">
                {{ testingIds.has(p.id) ? '测速中...' : '测速' }}
              </button>
              <button type="button" class="btn-ghost btn-sm" @click="openEdit(p)">编辑</button>
              <button type="button" class="btn-ghost btn-sm text-destructive" @click="deleteTarget = p">删除</button>
            </div>
          </td>
        </tr>
      </tbody>
    </table>

    <template #pagination>
      <Pagination :page="page" :pages="pages" :total="total" :page-size="pageSize" @change="load" @update:page-size="onPageSizeChange" />
    </template>
  </TablePageLayout>

  <!-- Create / Edit Proxy Modal -->
  <BaseModal :show="modalOpen" :title="editingId ? '编辑代理' : '添加代理'" width="md" :dirty="isFormDirty" @close="modalOpen = false">
    <form id="proxy-edit-form" class="space-y-4" @submit.prevent="saveProxy">
      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">代理名称</label>
          <input v-model.trim="form.name" type="text" placeholder="例如：日本住宅-01" class="input" />
        </div>
        <div>
          <label class="input-label">协议 *</label>
          <UiSelect
            :model-value="form.protocol"
            :options="protocolOptions"
            @update:model-value="(v) => (form.protocol = v as ProxyItem['protocol'])"
          />
        </div>
      </div>

      <div class="grid grid-cols-3 items-end gap-4">
        <div class="col-span-2">
          <label class="input-label">主机地址 *</label>
          <input v-model.trim="form.host" type="text" required placeholder="127.0.0.1 或 proxy.example.com" class="input font-mono" />
        </div>
        <div>
          <label class="input-label">端口 *</label>
          <input v-model.number="form.port" type="number" required min="1" max="65535" class="input num font-mono" />
        </div>
      </div>

      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">用户名</label>
          <input v-model.trim="form.username" type="text" placeholder="可选" class="input" />
        </div>
        <div>
          <label class="input-label">
            密码
            <span v-if="editingId && editingHasPassword && !form.clear_password" class="text-emerald-600 dark:text-emerald-400">
              (已配置，留空保持不变)
            </span>
          </label>
          <input
            v-model="form.password"
            type="password"
            :disabled="form.clear_password"
            :placeholder="editingId && editingHasPassword ? '留空保持原密码' : '可选'"
            class="input"
          />
        </div>
      </div>

      <div class="grid grid-cols-1 items-end gap-4" :class="editingId && editingHasPassword ? 'sm:grid-cols-2' : ''">
        <div>
          <label class="input-label">状态</label>
          <UiSelect
            :model-value="form.status"
            :options="[
              { label: '正常', value: 'active' },
              { label: '停用', value: 'inactive' },
            ]"
            @update:model-value="(v) => (form.status = String(v))"
          />
        </div>
        <div v-if="editingId && editingHasPassword" class="flex h-10 items-center">
          <UiSwitch v-model="form.clear_password" label="清空已保存密码" />
        </div>
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="submit" form="proxy-edit-form" class="btn-primary btn-sm" :disabled="saving">保存</button>
    </template>
  </BaseModal>

  <!-- Batch Import Modal -->
  <BaseModal
    :show="batchOpen"
    title="批量导入代理"
    subtitle="每行一条标准代理 URL，支持 http / https / socks5 / socks5h"
    width="md"
    @close="batchOpen = false"
  >
    <textarea
      v-model="batchText"
      rows="7"
      placeholder="http://user:pass@1.2.3.4:8080&#10;socks5://5.6.7.8:1080"
      class="input font-mono text-xs"
    />
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="batchOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="submitBatchImport">开始导入</button>
    </template>
  </BaseModal>

  <!-- Bound Accounts Modal -->
  <BaseModal
    :show="!!boundProxy"
    :title="boundProxy ? `绑定在「${boundProxy.name}」的账号` : ''"
    width="md"
    :close-on-backdrop="true"
    @close="boundProxy = null"
  >
    <div v-if="boundLoading" class="py-6 text-center text-xs text-muted-foreground">加载绑定账号中...</div>
    <div v-else-if="boundAccounts.length === 0" class="py-6 text-center text-xs text-muted-foreground">暂无账号绑定该代理</div>
    <div v-else class="space-y-2">
      <div
        v-for="a in boundAccounts"
        :key="a.id"
        class="flex items-center justify-between rounded-control border border-border bg-muted/20 px-3.5 py-2.5 text-xs"
      >
        <div>
          <div class="font-semibold text-foreground">{{ a.name }}</div>
          <div class="text-muted-foreground">{{ a.email || a.platform }}</div>
        </div>
        <StatusBadge :status="a.status" />
      </div>
    </div>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="boundProxy = null">关闭</button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除代理"
    :message="`确认删除代理「${deleteTarget?.name}」？已绑定该代理的账号将自动回退为全局代理/直连。`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="deleteTarget = null"
    @confirm="confirmDelete"
  />

  <ConfirmDialog
    :show="batchDeleteConfirm"
    title="批量删除代理"
    :message="`确认永久删除已选中的 ${selectedIds.length} 条代理？绑定账号将自动回退直连/全局代理。`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="batchDeleteConfirm = false"
    @confirm="batchDelete"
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
import UiSwitch from '@/components/ui/UiSwitch.vue'
import { useToastStore } from '@/stores/toast'
import type { Account, ProxyItem } from '@/types/api'

const toast = useToastStore()
const loading = ref(false)
const saving = ref(false)
const testingIds = ref<Set<number>>(new Set())
const items = ref<ProxyItem[]>([])
const page = ref(1)
const pageSize = ref(20)
const pages = ref(1)
const total = ref(0)
const selectedIds = ref<number[]>([])
const filters = reactive({ search: '', status: '', protocol: '' })

watch([() => filters.status, () => filters.protocol], () => {
  selectedIds.value = []
})

const protocolOptions = [
  { label: 'HTTP', value: 'http' },
  { label: 'HTTPS', value: 'https' },
  { label: 'SOCKS5', value: 'socks5' },
  { label: 'SOCKS5H', value: 'socks5h' },
]

const protocolFilterOptions = [{ label: '全部协议', value: '' }, ...protocolOptions]

const modalOpen = ref(false)
const editingId = ref<number | null>(null)
const editingHasPassword = ref(false)
const form = reactive({
  name: '',
  protocol: 'http' as ProxyItem['protocol'],
  host: '',
  port: 8080,
  username: '',
  password: '',
  clear_password: false,
  status: 'active',
})

const batchOpen = ref(false)
const batchText = ref('')
const boundProxy = ref<ProxyItem | null>(null)
const boundAccounts = ref<Account[]>([])
const deleteTarget = ref<ProxyItem | null>(null)
const batchDeleteConfirm = ref(false)

const allSelected = computed(() => items.value.length > 0 && items.value.every((p) => selectedIds.value.includes(p.id)))

function toggleAll(e: Event) {
  selectedIds.value = (e.target as HTMLInputElement).checked ? items.value.map((p) => p.id) : []
}

function setTesting(id: number, active: boolean) {
  const next = new Set(testingIds.value)
  if (active) next.add(id)
  else next.delete(id)
  testingIds.value = next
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
    const res = await adminApi.listProxies({
      page: p,
      page_size: pageSize.value,
      search: filters.search || undefined,
      status: filters.status || undefined,
      protocol: filters.protocol || undefined,
    })
    if (seq !== loadSeq) return
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
    selectedIds.value = []
  } catch (err) {
    if (seq !== loadSeq) return
    toast.error(err instanceof Error ? err.message : '加载代理失败')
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

watch(batchOpen, (open) => {
  if (!open) {
    batchText.value = ''
  }
})

function openCreate() {
  editingId.value = null
  editingHasPassword.value = false
  Object.assign(form, {
    name: '',
    protocol: 'http',
    host: '',
    port: 8080,
    username: '',
    password: '',
    clear_password: false,
    status: 'active',
  })
  formSnapshot.value = JSON.stringify(form)
  modalOpen.value = true
}

function openEdit(p: ProxyItem) {
  editingId.value = p.id
  editingHasPassword.value = Boolean(p.has_password)
  Object.assign(form, {
    name: p.name,
    protocol: p.protocol,
    host: p.host,
    port: p.port,
    username: p.username || '',
    password: '',
    clear_password: false,
    status: p.status,
  })
  formSnapshot.value = JSON.stringify(form)
  modalOpen.value = true
}

async function saveProxy() {
  const port = Math.trunc(Number(form.port) || 0)
  if (port < 1 || port > 65535) {
    toast.warning('代理端口必须在 1 ~ 65535 之间')
    return
  }
  saving.value = true
  try {
    const payload = { ...form, port }
    if (editingId.value) {
      await adminApi.updateProxy(editingId.value, payload)
      toast.success('代理已更新')
    } else {
      await adminApi.createProxy(payload)
      toast.success('代理已添加')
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

async function submitBatchImport() {
  if (!batchText.value.trim()) return
  saving.value = true
  try {
    const res = await adminApi.batchCreateProxies({ text: batchText.value })
    if (res.errors?.length) {
      toast.warning(`导入 ${res.count} 条代理，失败 ${res.errors.length} 条：${res.errors.slice(0, 3).join('；')}`)
    } else {
      toast.success(`成功导入 ${res.count} 条代理`)
    }
    batchOpen.value = false
    batchText.value = ''
    await load(1)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '批量导入失败')
  } finally {
    saving.value = false
  }
}

async function testProxy(p: ProxyItem) {
  setTesting(p.id, true)
  try {
    const res = await adminApi.testProxy(p.id)
    if (res.result.ok) {
      toast.success(`代理可用：${res.result.latency_ms}ms · ${res.result.exit_ip || ''}`)
    } else {
      toast.error(`代理不可用：${res.result.error || '超时'}`)
    }
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '测速失败')
  } finally {
    setTesting(p.id, false)
  }
}

let boundSeq = 0
const boundLoading = ref(false)

async function openBoundAccounts(p: ProxyItem) {
  const seq = ++boundSeq
  boundProxy.value = p
  boundAccounts.value = []
  boundLoading.value = true
  try {
    const res = await adminApi.getProxyAccounts(p.id)
    if (seq !== boundSeq) return
    boundAccounts.value = res
  } catch (err) {
    if (seq !== boundSeq) return
    toast.error(err instanceof Error ? err.message : '加载绑定账号失败')
  } finally {
    if (seq === boundSeq) boundLoading.value = false
  }
}

async function batchDelete() {
  if (saving.value) return
  saving.value = true
  try {
    const res = await adminApi.batchDeleteProxies(selectedIds.value)
    toast.success(`已删除 ${res.deleted} 条代理`)
    batchDeleteConfirm.value = false
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '批量删除失败')
  } finally {
    saving.value = false
  }
}

async function confirmDelete() {
  if (!deleteTarget.value || saving.value) return
  saving.value = true
  try {
    await adminApi.deleteProxy(deleteTarget.value.id)
    toast.success('代理已删除')
    deleteTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  } finally {
    saving.value = false
  }
}

onMounted(() => void load(1))
</script>
