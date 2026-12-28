<template>
  <TablePageLayout title="API Keys" subtitle="创建与管理用于调用 /v1/responses 和 /v1/chat/completions 的网关密钥">
    <template #actions>
      <button type="button" class="btn-secondary btn-sm" @click="showGuide = !showGuide">
        <Icon name="bolt" size="xs" /> {{ showGuide ? '收起接入示例' : '快速接入示例' }}
      </button>
      <button type="button" class="btn-primary btn-sm" @click="openCreate">
        <Icon name="plus" size="xs" /> 创建 API Key
      </button>
    </template>

    <template #stats>
      <div v-if="showGuide" class="card space-y-3 p-5">
        <div class="flex items-center justify-between">
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">标准 OpenAI Responses API &amp; Chat Completions 接入示例</h3>
          <span class="rounded-full bg-primary-50 px-2.5 py-0.5 font-mono text-[11px] font-medium text-primary-700 dark:bg-primary-500/15 dark:text-primary-300">
            Base URL: {{ apiBaseUrl }}/v1
          </span>
        </div>
        <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
          <div>
            <div class="mb-1 flex items-center justify-between text-xs text-gray-500 dark:text-dark-400">
              <span>POST /v1/responses（推荐标准格式）</span>
              <button type="button" class="text-primary-600 hover:underline dark:text-primary-400" @click="copySnippet(responsesCurl)">复制</button>
            </div>
            <pre class="overflow-x-auto rounded-xl bg-slate-950 p-3.5 font-mono text-xs text-teal-200">{{ responsesCurl }}</pre>
          </div>
          <div>
            <div class="mb-1 flex items-center justify-between text-xs text-gray-500 dark:text-dark-400">
              <span>POST /v1/chat/completions（兼容格式）</span>
              <button type="button" class="text-primary-600 hover:underline dark:text-primary-400" @click="copySnippet(chatCurl)">复制</button>
            </div>
            <pre class="overflow-x-auto rounded-xl bg-slate-950 p-3.5 font-mono text-xs text-sky-200">{{ chatCurl }}</pre>
          </div>
        </div>
      </div>
    </template>

    <template #filters>
      <input
        v-model.trim="filters.search"
        type="text"
        placeholder="搜索密钥名称或前缀..."
        class="input max-w-xs"
        @keyup.enter="load(1)"
      />
      <select v-model="filters.status" class="input w-36" @change="load(1)">
        <option value="">全部状态</option>
        <option value="active">正常</option>
        <option value="inactive">停用</option>
      </select>
      <select v-model.number="filters.group_id" class="input w-44" @change="load(1)">
        <option :value="0">全部分组</option>
        <option v-for="g in availableGroups" :key="g.id" :value="g.id">{{ g.name }}</option>
      </select>
      <button type="button" class="btn-secondary btn-sm" @click="load(1)">查询</button>
    </template>

    <table class="min-w-full text-sm">
      <thead class="table-head">
        <tr>
          <th class="px-5 py-3">名称 / Key</th>
          <th class="px-4 py-3">绑定分组</th>
          <th class="px-4 py-3">状态</th>
          <th class="px-4 py-3">用量 / 额度</th>
          <th class="px-4 py-3">最近使用</th>
          <th class="px-5 py-3 text-right">操作</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="loading">
          <td colspan="6" class="px-5 py-10 text-center text-gray-400">加载中...</td>
        </tr>
        <tr v-else-if="items.length === 0">
          <td colspan="6" class="px-5 py-10 text-center text-gray-400">暂无 API Key，点击右上角「创建 API Key」开始使用</td>
        </tr>
        <tr v-for="k in items" :key="k.id" class="table-row">
          <td class="px-5 py-3.5">
            <div class="font-medium text-gray-900 dark:text-white">{{ k.name }}</div>
            <div class="mt-0.5 flex items-center gap-1.5 font-mono text-xs text-gray-500 dark:text-dark-400">
              <span>{{ maskSecret(k.key) }}</span>
              <button type="button" class="text-primary-600 hover:text-primary-500 dark:text-primary-400" title="复制完整 Key" @click="copyKey(k.key)">
                <Icon name="copy" size="xs" />
              </button>
            </div>
          </td>
          <td class="px-4 py-3.5">
            <span class="rounded-lg bg-primary-50 px-2.5 py-1 text-xs font-medium text-primary-700 dark:bg-primary-500/15 dark:text-primary-300">
              {{ k.group_name || `#${k.group_id}` }}
            </span>
          </td>
          <td class="px-4 py-3.5">
            <StatusBadge :status="k.status" />
          </td>
          <td class="px-4 py-3.5 font-mono text-xs">
            <div class="text-gray-800 dark:text-gray-200">
              {{ formatUSD(k.quota_used) }}
              <span class="text-gray-400">/ {{ k.quota > 0 ? formatUSD(k.quota) : '不限' }}</span>
            </div>
            <div class="text-[11px] text-gray-500 dark:text-dark-400">
              Tokens: {{ formatTokens(k.used_tokens) }}
              <span v-if="k.quota_tokens > 0"> / {{ formatTokens(k.quota_tokens) }}</span>
            </div>
          </td>
          <td class="px-4 py-3.5 text-xs text-gray-500 dark:text-dark-400">
            <div>{{ formatRelativeTime(k.last_used_at) }}</div>
            <div v-if="k.expires_at" class="text-[11px] text-amber-600 dark:text-amber-400">
              到期：{{ formatDateTime(k.expires_at) }}
            </div>
          </td>
          <td class="px-5 py-3.5 text-right">
            <div class="inline-flex items-center gap-1">
              <button type="button" class="btn-ghost btn-sm" @click="toggleStatus(k)">
                {{ k.status === 'active' ? '停用' : '启用' }}
              </button>
              <button type="button" class="btn-ghost btn-sm" @click="openEdit(k)">编辑</button>
              <button type="button" class="btn-ghost btn-sm text-rose-600 hover:text-rose-700 dark:text-rose-400" @click="deleteTarget = k">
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

  <!-- Create / Edit Modal -->
  <BaseModal
    :show="modalOpen"
    :title="editingId ? '编辑 API Key' : '创建 API Key'"
    subtitle="每个 API Key 必须绑定一个可用账号分组"
    width="lg"
    @close="modalOpen = false"
  >
    <form class="space-y-4" @submit.prevent="saveKey">
      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">名称 *</label>
          <input v-model.trim="form.name" type="text" required placeholder="例如：Codex CLI / 生产服务" class="input" />
        </div>
        <div>
          <label class="input-label">绑定账号分组 *</label>
          <select v-model.number="form.group_id" required class="input">
            <option v-for="g in availableGroups" :key="g.id" :value="g.id">
              {{ g.name }} ({{ g.subscription_type === 'subscription' ? '订阅制' : `${g.rate_multiplier}x` }})
            </option>
          </select>
        </div>
      </div>

      <div v-if="!editingId">
        <label class="input-label">自定义 Key（可选，留空自动生成 sk-...）</label>
        <input v-model.trim="form.custom_key" type="text" placeholder="至少 16 位字符，留空自动生成" class="input font-mono" />
      </div>

      <div class="grid grid-cols-1 items-end gap-4" :class="editingId ? 'sm:grid-cols-2' : 'sm:grid-cols-3'">
        <div>
          <label class="input-label" title="0 表示不限制">美元总额度 (USD)</label>
          <input v-model.number="form.quota" type="number" step="0.01" min="0" placeholder="0 表示不限" class="input num" />
        </div>
        <div>
          <label class="input-label" title="0 表示不限制">Token 总额度</label>
          <input v-model.number="form.quota_tokens" type="number" min="0" placeholder="0 表示不限" class="input num" />
        </div>
        <div v-if="!editingId">
          <label class="input-label" title="0 表示永不过期">有效天数</label>
          <input v-model.number="form.expires_in_days" type="number" min="0" placeholder="0 表示永久" class="input num" />
        </div>
      </div>

      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-3">
        <div>
          <label class="input-label" title="0 表示不限制">5h 限额 (USD)</label>
          <input v-model.number="form.rate_limit_5h" type="number" step="0.01" min="0" placeholder="0 表示不限" class="input num" />
        </div>
        <div>
          <label class="input-label" title="0 表示不限制">24h 限额 (USD)</label>
          <input v-model.number="form.rate_limit_1d" type="number" step="0.01" min="0" placeholder="0 表示不限" class="input num" />
        </div>
        <div>
          <label class="input-label" title="0 表示不限制">7d 限额 (USD)</label>
          <input v-model.number="form.rate_limit_7d" type="number" step="0.01" min="0" placeholder="0 表示不限" class="input num" />
        </div>
      </div>

      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">IP 白名单（每行一个 IP 或 CIDR）</label>
          <textarea v-model="form.ip_whitelist_text" rows="2" placeholder="例如 10.0.0.0/8" class="input font-mono text-xs" />
        </div>
        <div>
          <label class="input-label">IP 黑名单（每行一个 IP 或 CIDR）</label>
          <textarea v-model="form.ip_blacklist_text" rows="2" placeholder="例如 192.168.1.5" class="input font-mono text-xs" />
        </div>
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="saveKey">
        {{ saving ? '保存中...' : editingId ? '保存修改' : '创建密钥' }}
      </button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除 API Key"
    :message="`确认永久删除密钥「${deleteTarget?.name}」？使用该密钥的客户端将立即失去访问权限。`"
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
import { userApi } from '@/api/user'
import { useAppStore } from '@/stores/app'
import { useToastStore } from '@/stores/toast'
import type { APIKey, Group } from '@/types/api'
import { copyToClipboard, formatDateTime, formatRelativeTime, formatTokens, formatUSD, maskSecret } from '@/utils/format'

const appStore = useAppStore()
const toast = useToastStore()

const loading = ref(false)
const saving = ref(false)
const showGuide = ref(false)
const items = ref<APIKey[]>([])
const availableGroups = ref<Group[]>([])
const page = ref(1)
const pages = ref(1)
const total = ref(0)

const filters = reactive({ search: '', status: '', group_id: 0 })
const modalOpen = ref(false)
const editingId = ref<number | null>(null)
const deleteTarget = ref<APIKey | null>(null)

const form = reactive({
  name: '',
  group_id: 0,
  custom_key: '',
  quota: 0,
  quota_tokens: 0,
  expires_in_days: 0,
  rate_limit_5h: 0,
  rate_limit_1d: 0,
  rate_limit_7d: 0,
  ip_whitelist_text: '',
  ip_blacklist_text: '',
})

const apiBaseUrl = computed(() => appStore.publicSettings.api_base_url || window.location.origin)
const sampleKey = computed(() => items.value[0]?.key || 'sk-your-api-key')

const responsesCurl = computed(
  () => `curl ${apiBaseUrl.value}/v1/responses \\
  -H "Authorization: Bearer ${sampleKey.value}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "gpt-5",
    "input": "Hello from standard Responses API",
    "stream": true
  }'`,
)

const chatCurl = computed(
  () => `curl ${apiBaseUrl.value}/v1/chat/completions \\
  -H "Authorization: Bearer ${sampleKey.value}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "gpt-5",
    "messages": [{"role": "user", "content": "Hello!"}],
    "stream": true
  }'`,
)

function splitLines(txt: string): string[] {
  return txt
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter(Boolean)
}

async function load(p = page.value) {
  loading.value = true
  try {
    const res = await userApi.listKeys({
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
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载失败')
  } finally {
    loading.value = false
  }
}

async function loadGroups() {
  try {
    availableGroups.value = await userApi.listAvailableGroups()
  } catch {
    availableGroups.value = []
  }
}

function openCreate() {
  editingId.value = null
  Object.assign(form, {
    name: '',
    group_id: availableGroups.value[0]?.id || 0,
    custom_key: '',
    quota: 0,
    quota_tokens: 0,
    expires_in_days: 0,
    rate_limit_5h: 0,
    rate_limit_1d: 0,
    rate_limit_7d: 0,
    ip_whitelist_text: '',
    ip_blacklist_text: '',
  })
  modalOpen.value = true
}

function openEdit(k: APIKey) {
  editingId.value = k.id
  Object.assign(form, {
    name: k.name,
    group_id: k.group_id,
    custom_key: '',
    quota: k.quota,
    quota_tokens: k.quota_tokens,
    expires_in_days: 0,
    rate_limit_5h: k.rate_limit_5h,
    rate_limit_1d: k.rate_limit_1d,
    rate_limit_7d: k.rate_limit_7d,
    ip_whitelist_text: (k.ip_whitelist || []).join('\n'),
    ip_blacklist_text: (k.ip_blacklist || []).join('\n'),
  })
  modalOpen.value = true
}

async function saveKey() {
  if (!form.name.trim()) {
    toast.warning('请填写密钥名称')
    return
  }
  if (!form.group_id) {
    toast.warning('请选择可用分组')
    return
  }
  saving.value = true
  try {
    const payload = {
      name: form.name,
      group_id: form.group_id,
      custom_key: editingId.value ? undefined : form.custom_key || undefined,
      quota: form.quota,
      quota_tokens: form.quota_tokens,
      expires_in_days: editingId.value ? undefined : form.expires_in_days,
      rate_limit_5h: form.rate_limit_5h,
      rate_limit_1d: form.rate_limit_1d,
      rate_limit_7d: form.rate_limit_7d,
      ip_whitelist: splitLines(form.ip_whitelist_text),
      ip_blacklist: splitLines(form.ip_blacklist_text),
    }
    if (editingId.value) {
      await userApi.updateKey(editingId.value, payload)
      toast.success('API Key 已更新')
    } else {
      const created = await userApi.createKey(payload)
      await copyToClipboard(created.key)
      toast.success('API Key 已创建并复制到剪贴板')
    }
    modalOpen.value = false
    await load(1)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function toggleStatus(k: APIKey) {
  try {
    const next = k.status === 'active' ? 'inactive' : 'active'
    await userApi.updateKey(k.id, { status: next })
    toast.success(next === 'active' ? '已启用' : '已停用')
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '操作失败')
  }
}

async function confirmDelete() {
  if (!deleteTarget.value) return
  try {
    await userApi.deleteKey(deleteTarget.value.id)
    toast.success('已删除 API Key')
    deleteTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  }
}

async function copyKey(val: string) {
  const ok = await copyToClipboard(val)
  if (ok) toast.success('已复制完整 API Key')
}

async function copySnippet(val: string) {
  const ok = await copyToClipboard(val)
  if (ok) toast.success('已复制命令')
}

onMounted(async () => {
  await Promise.all([loadGroups(), load(1)])
})
</script>
