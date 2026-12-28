<template>
  <TablePageLayout title="代理管理" subtitle="配置 HTTP/HTTPS/SOCKS5 代理池、一键测速检测出口 IP 与查看账号绑定">
    <template #actions>
      <button v-if="selectedIds.length > 0" type="button" class="btn-danger-soft btn-sm" @click="batchDelete">
        批量删除 ({{ selectedIds.length }})
      </button>
      <button type="button" class="btn-secondary btn-sm" @click="batchOpen = true">批量导入</button>
      <button type="button" class="btn-primary btn-sm" @click="openCreate">
        <Icon name="plus" size="xs" /> 添加代理
      </button>
    </template>

    <template #filters>
      <input
        v-model.trim="filters.search"
        type="text"
        placeholder="搜索代理名称或主机..."
        class="input max-w-xs"
        @keyup.enter="load(1)"
      />
      <select v-model="filters.protocol" class="input w-36" @change="load(1)">
        <option value="">全部协议</option>
        <option value="http">HTTP</option>
        <option value="https">HTTPS</option>
        <option value="socks5">SOCKS5</option>
        <option value="socks5h">SOCKS5H</option>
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
          <th class="w-10 px-4 py-3">
            <input type="checkbox" :checked="allSelected" @change="toggleAll" />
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
        <tr v-if="loading">
          <td colspan="7" class="px-5 py-10 text-center text-gray-400">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="7" class="px-5 py-10 text-center text-gray-400">暂无代理配置</td>
        </tr>
        <tr v-for="p in items" :key="p.id" class="table-row">
          <td class="px-4 py-3.5">
            <input v-model="selectedIds" type="checkbox" :value="p.id" />
          </td>
          <td class="px-4 py-3.5">
            <div class="font-semibold text-gray-900 dark:text-white">{{ p.name }}</div>
            <div class="font-mono text-xs text-gray-500 dark:text-dark-400">
              {{ p.host }}:{{ p.port }}{{ p.username ? ` (${p.username})` : '' }}
            </div>
          </td>
          <td class="px-4 py-3.5">
            <span class="rounded bg-sky-50 px-2 py-0.5 font-mono text-xs font-medium uppercase text-sky-700 dark:bg-sky-500/15 dark:text-sky-300">
              {{ p.protocol }}
            </span>
          </td>
          <td class="px-4 py-3.5">
            <button
              type="button"
              class="rounded-lg bg-gray-100 px-2.5 py-1 font-mono text-xs font-medium text-gray-700 hover:bg-primary-50 hover:text-primary-700 dark:bg-dark-800 dark:text-dark-200 dark:hover:bg-primary-500/15 dark:hover:text-primary-300"
              @click="openBoundAccounts(p)"
            >
              {{ p.account_count ?? 0 }} 个账号
            </button>
          </td>
          <td class="px-4 py-3.5 font-mono text-xs">
            <div v-if="p.last_check_at">
              <span :class="p.last_ok ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-500'">
                {{ p.last_ok ? `${p.latency_ms}ms` : '失败' }}
              </span>
              <span v-if="p.exit_ip" class="ml-1.5 text-gray-500">
                {{ p.exit_ip }}{{ p.exit_country ? ` (${p.exit_country})` : '' }}
              </span>
              <div v-if="!p.last_ok && p.last_error" class="max-w-xs truncate text-[11px] text-rose-400">
                {{ p.last_error }}
              </div>
            </div>
            <span v-else class="text-gray-400">未测试</span>
          </td>
          <td class="px-4 py-3.5">
            <StatusBadge :status="p.status" />
          </td>
          <td class="px-5 py-3.5 text-right">
            <div class="inline-flex items-center gap-1">
              <button type="button" class="btn-ghost btn-sm" :disabled="testingId === p.id" @click="testProxy(p)">
                {{ testingId === p.id ? '测速中...' : '测速' }}
              </button>
              <button type="button" class="btn-ghost btn-sm" @click="openEdit(p)">编辑</button>
              <button type="button" class="btn-ghost btn-sm text-rose-600 dark:text-rose-400" @click="deleteTarget = p">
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

  <!-- Create / Edit Proxy Modal -->
  <BaseModal :show="modalOpen" :title="editingId ? '编辑代理' : '添加代理'" width="md" @close="modalOpen = false">
    <form class="space-y-4" @submit.prevent="saveProxy">
      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">代理名称</label>
          <input v-model.trim="form.name" type="text" placeholder="例如：日本住宅-01" class="input" />
        </div>
        <div>
          <label class="input-label">协议 *</label>
          <select v-model="form.protocol" class="input">
            <option value="http">HTTP</option>
            <option value="https">HTTPS</option>
            <option value="socks5">SOCKS5</option>
            <option value="socks5h">SOCKS5H</option>
          </select>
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
          <label class="input-label">密码</label>
          <input v-model="form.password" type="password" placeholder="可选" class="input" />
        </div>
      </div>

      <div>
        <label class="input-label">状态</label>
        <select v-model="form.status" class="input">
          <option value="active">正常</option>
          <option value="inactive">停用</option>
        </select>
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="saveProxy">保存</button>
    </template>
  </BaseModal>

  <!-- Batch Import Modal -->
  <BaseModal :show="batchOpen" title="批量导入代理" subtitle="每行一条标准代理 URL，支持 http / https / socks5 / socks5h" width="md" @close="batchOpen = false">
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
    @close="boundProxy = null"
  >
    <div v-if="boundAccounts.length === 0" class="py-6 text-center text-xs text-gray-400">暂无账号绑定该代理</div>
    <div v-else class="space-y-2">
      <div
        v-for="a in boundAccounts"
        :key="a.id"
        class="flex items-center justify-between rounded-xl border border-gray-100 px-3.5 py-2.5 text-xs dark:border-dark-800"
      >
        <div>
          <div class="font-semibold text-gray-900 dark:text-white">{{ a.name }}</div>
          <div class="text-gray-400">{{ a.email || a.platform }}</div>
        </div>
        <StatusBadge :status="a.status" />
      </div>
    </div>
  </BaseModal>

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除代理"
    :message="`确认删除代理「${deleteTarget?.name}」？已绑定该代理的账号将自动回退为全局代理/直连。`"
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
import type { Account, ProxyItem } from '@/types/api'

const toast = useToastStore()
const loading = ref(false)
const saving = ref(false)
const testingId = ref<number | null>(null)
const items = ref<ProxyItem[]>([])
const page = ref(1)
const pages = ref(1)
const total = ref(0)
const selectedIds = ref<number[]>([])
const filters = reactive({ search: '', status: '', protocol: '' })

const modalOpen = ref(false)
const editingId = ref<number | null>(null)
const form = reactive({
  name: '',
  protocol: 'http' as ProxyItem['protocol'],
  host: '',
  port: 8080,
  username: '',
  password: '',
  status: 'active',
})

const batchOpen = ref(false)
const batchText = ref('')
const boundProxy = ref<ProxyItem | null>(null)
const boundAccounts = ref<Account[]>([])
const deleteTarget = ref<ProxyItem | null>(null)

const allSelected = computed(() => items.value.length > 0 && items.value.every((p) => selectedIds.value.includes(p.id)))

function toggleAll(e: Event) {
  selectedIds.value = (e.target as HTMLInputElement).checked ? items.value.map((p) => p.id) : []
}

async function load(p = page.value) {
  loading.value = true
  try {
    const res = await adminApi.listProxies({
      page: p,
      page_size: 20,
      search: filters.search || undefined,
      status: filters.status || undefined,
      protocol: filters.protocol || undefined,
    })
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
    selectedIds.value = []
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载代理失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editingId.value = null
  Object.assign(form, { name: '', protocol: 'http', host: '', port: 8080, username: '', password: '', status: 'active' })
  modalOpen.value = true
}

function openEdit(p: ProxyItem) {
  editingId.value = p.id
  Object.assign(form, {
    name: p.name,
    protocol: p.protocol,
    host: p.host,
    port: p.port,
    username: p.username || '',
    password: p.password || '',
    status: p.status,
  })
  modalOpen.value = true
}

async function saveProxy() {
  saving.value = true
  try {
    if (editingId.value) {
      await adminApi.updateProxy(editingId.value, { ...form })
      toast.success('代理已更新')
    } else {
      await adminApi.createProxy({ ...form })
      toast.success('代理已添加')
    }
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
    toast.success(`成功导入 ${res.count} 条代理${res.errors?.length ? `，失败 ${res.errors.length} 条` : ''}`)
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
  testingId.value = p.id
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
    testingId.value = null
  }
}

async function openBoundAccounts(p: ProxyItem) {
  boundProxy.value = p
  boundAccounts.value = await adminApi.getProxyAccounts(p.id)
}

async function batchDelete() {
  const res = await adminApi.batchDeleteProxies(selectedIds.value)
  toast.success(`已删除 ${res.deleted} 条代理`)
  await load()
}

async function confirmDelete() {
  if (!deleteTarget.value) return
  try {
    await adminApi.deleteProxy(deleteTarget.value.id)
    toast.success('代理已删除')
    deleteTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  }
}

onMounted(() => void load(1))
</script>
