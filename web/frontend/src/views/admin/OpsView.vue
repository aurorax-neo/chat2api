<template>
  <div class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-xl font-bold text-gray-900 dark:text-white">渠道巡检、内容审核与审计日志</h1>
        <p class="mt-0.5 text-sm text-gray-500 dark:text-dark-400">运维监控、请求侧敏感词审核与管理员写操作留痕</p>
      </div>
      <div class="inline-flex rounded-xl bg-gray-100 p-1 text-xs dark:bg-dark-800">
        <button
          v-for="t in tabs"
          :key="t.key"
          type="button"
          class="rounded-lg px-3 py-1.5 font-medium"
          :class="tab === t.key ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500'"
          @click="tab = t.key"
        >
          {{ t.label }}
        </button>
      </div>
    </div>

    <!-- Monitors -->
    <div v-if="tab === 'monitors'" class="card overflow-hidden">
      <div class="flex items-center justify-between border-b border-gray-100 px-5 py-3.5 dark:border-dark-800">
        <span class="text-sm font-semibold">渠道健康巡检任务</span>
        <button type="button" class="btn-primary btn-sm" @click="monOpen = true">
          <Icon name="plus" size="xs" /> 新建巡检
        </button>
      </div>
      <div class="overflow-x-auto">
        <table class="min-w-full text-sm">
          <thead class="table-head">
            <tr>
              <th class="px-5 py-3">名称 / 平台</th>
              <th class="px-4 py-3">周期</th>
              <th class="px-4 py-3">最近结果</th>
              <th class="px-4 py-3">状态</th>
              <th class="px-5 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="monitors.length === 0">
              <td colspan="5" class="px-5 py-8 text-center text-gray-400">暂无监控项</td>
            </tr>
            <tr v-for="m in monitors" :key="m.id" class="table-row">
              <td class="px-5 py-3">
                <div class="font-medium">{{ m.name }}</div>
                <div class="font-mono text-xs text-gray-400">{{ m.platform }} · Group #{{ m.group_id || 'any' }}</div>
              </td>
              <td class="px-4 py-3 font-mono text-xs">{{ m.interval_sec }}s</td>
              <td class="px-4 py-3 font-mono text-xs">
                <span v-if="m.last_checked_at" :class="m.last_ok ? 'text-emerald-600' : 'text-rose-500'">
                  {{ m.last_ok ? `OK (${m.last_latency_ms}ms)` : m.last_error || 'FAIL' }}
                </span>
                <span v-else class="text-gray-400">未执行</span>
              </td>
              <td class="px-4 py-3"><StatusBadge :status="m.status" /></td>
              <td class="px-5 py-3 text-right">
                <button type="button" class="btn-ghost btn-sm" @click="checkMonitor(m)">立即检测</button>
                <button type="button" class="btn-ghost btn-sm text-rose-600" @click="delMonitor(m)">删除</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Moderation -->
    <div v-else-if="tab === 'moderation'" class="card overflow-hidden">
      <div class="flex items-center justify-between border-b border-gray-100 px-5 py-3.5 dark:border-dark-800">
        <div>
          <span class="text-sm font-semibold">请求侧内容审核规则</span>
          <span class="ml-2 text-xs text-gray-400">仅作用于请求侧，不影响流式 SSE 延迟</span>
        </div>
        <button type="button" class="btn-primary btn-sm" @click="modOpen = true">
          <Icon name="plus" size="xs" /> 新建规则
        </button>
      </div>
      <div class="overflow-x-auto">
        <table class="min-w-full text-sm">
          <thead class="table-head">
            <tr>
              <th class="px-5 py-3">规则名称</th>
              <th class="px-4 py-3">匹配模式</th>
              <th class="px-4 py-3">动作</th>
              <th class="px-4 py-3">状态</th>
              <th class="px-5 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="rules.length === 0">
              <td colspan="5" class="px-5 py-8 text-center text-gray-400">暂无审核规则</td>
            </tr>
            <tr v-for="r in rules" :key="r.id" class="table-row">
              <td class="px-5 py-3 font-medium">{{ r.name }}</td>
              <td class="px-4 py-3 font-mono text-xs">
                {{ r.pattern }}
                <span v-if="r.is_regex" class="ml-1 rounded bg-gray-100 px-1.5 py-0.5 text-[10px] dark:bg-dark-800">RegEx</span>
              </td>
              <td class="px-4 py-3 font-mono text-xs uppercase">{{ r.action }}</td>
              <td class="px-4 py-3"><StatusBadge :status="r.enabled ? 'active' : 'inactive'" /></td>
              <td class="px-5 py-3 text-right">
                <button type="button" class="btn-ghost btn-sm" @click="toggleRule(r)">{{ r.enabled ? '禁用' : '启用' }}</button>
                <button type="button" class="btn-ghost btn-sm text-rose-600" @click="delRule(r)">删除</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Audit Logs -->
    <div v-else class="card overflow-hidden">
      <div class="flex items-center gap-3 border-b border-gray-100 bg-gray-50/50 px-5 py-3.5 dark:border-dark-800 dark:bg-dark-800/30">
        <input v-model.trim="auditSearch" type="text" placeholder="搜索操作人、动作或目标..." class="input max-w-xs" @keyup.enter="loadAudits(1)" />
        <button type="button" class="btn-secondary btn-sm" @click="loadAudits(1)">查询</button>
      </div>
      <div class="overflow-x-auto">
        <table class="min-w-full text-sm">
          <thead class="table-head">
            <tr>
              <th class="px-5 py-3">时间</th>
              <th class="px-4 py-3">操作人</th>
              <th class="px-4 py-3">动作</th>
              <th class="px-4 py-3">目标</th>
              <th class="px-4 py-3">详情</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="audits.length === 0">
              <td colspan="5" class="px-5 py-8 text-center text-gray-400">暂无审计日志</td>
            </tr>
            <tr v-for="a in audits" :key="a.id" class="table-row">
              <td class="px-5 py-3 text-xs text-gray-500">{{ formatDateTime(a.time) }}</td>
              <td class="px-4 py-3 text-xs font-medium">{{ a.actor }}</td>
              <td class="px-4 py-3 font-mono text-xs text-primary-600 dark:text-primary-400">{{ a.action }}</td>
              <td class="px-4 py-3 font-mono text-xs">{{ a.target }}</td>
              <td class="px-4 py-3 text-xs text-gray-500">{{ a.detail || '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <Pagination :page="aPage" :pages="aPages" :total="aTotal" @change="loadAudits" />
    </div>
  </div>

  <!-- Create Monitor Modal -->
  <BaseModal :show="monOpen" title="新建巡检任务" width="sm" @close="monOpen = false">
    <form class="space-y-4" @submit.prevent="createMonitor">
      <div>
        <label class="input-label">名称 *</label>
        <input v-model.trim="monForm.name" type="text" required class="input" />
      </div>
      <div>
        <label class="input-label">关联分组（可选）</label>
        <select v-model.number="monForm.group_id" class="input">
          <option :value="0">全部 ChatGPT 分组</option>
          <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option>
        </select>
      </div>
      <div>
        <label class="input-label">检测间隔（秒）</label>
        <input v-model.number="monForm.interval_sec" type="number" min="30" class="input" />
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="monOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" @click="createMonitor">创建</button>
    </template>
  </BaseModal>

  <!-- Create Moderation Rule Modal -->
  <BaseModal :show="modOpen" title="新建请求侧审核规则" width="sm" @close="modOpen = false">
    <form class="space-y-4" @submit.prevent="createRule">
      <div>
        <label class="input-label">规则名称 *</label>
        <input v-model.trim="modForm.name" type="text" required class="input" />
      </div>
      <div>
        <label class="input-label">关键词或正则 *</label>
        <input v-model.trim="modForm.pattern" type="text" required class="input font-mono" />
      </div>
      <div class="grid grid-cols-2 gap-3">
        <div>
          <label class="input-label">处置动作</label>
          <select v-model="modForm.action" class="input">
            <option value="block">拦截 (block)</option>
            <option value="mask">脱敏替换为 *** (mask)</option>
            <option value="flag">仅标记 (flag)</option>
          </select>
        </div>
        <div class="flex items-end pb-2">
          <label class="inline-flex cursor-pointer items-center gap-2 text-xs">
            <input v-model="modForm.is_regex" type="checkbox" class="accent-primary-600" />
            <span>正则表达式</span>
          </label>
        </div>
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" @click="createRule">创建</button>
    </template>
  </BaseModal>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import BaseModal from '@/components/common/BaseModal.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import { adminApi } from '@/api/admin'
import { useToastStore } from '@/stores/toast'
import type { AuditLog, Group, ModerationRule, MonitorItem } from '@/types/api'
import { formatDateTime } from '@/utils/format'

const toast = useToastStore()
const tab = ref<'monitors' | 'moderation' | 'audits'>('monitors')
const tabs = [
  { key: 'monitors' as const, label: '渠道巡检' },
  { key: 'moderation' as const, label: '内容审核' },
  { key: 'audits' as const, label: '审计日志' },
]

const groups = ref<Group[]>([])
const monitors = ref<MonitorItem[]>([])
const rules = ref<ModerationRule[]>([])
const audits = ref<AuditLog[]>([])
const auditSearch = ref('')
const aPage = ref(1)
const aPages = ref(1)
const aTotal = ref(0)

const monOpen = ref(false)
const monForm = reactive({ name: '', platform: 'chatgpt', group_id: 0, interval_sec: 300 })

const modOpen = ref(false)
const modForm = reactive({ name: '', pattern: '', action: 'block', is_regex: false })

async function loadMonitors() {
  monitors.value = await adminApi.listMonitors()
}

async function loadRules() {
  rules.value = await adminApi.listModeration()
}

async function loadAudits(p = aPage.value) {
  const res = await adminApi.listAuditLogs({ page: p, page_size: 20, search: auditSearch.value || undefined })
  audits.value = res.items
  aPage.value = res.page
  aPages.value = res.pages
  aTotal.value = res.total
}

async function createMonitor() {
  try {
    await adminApi.createMonitor({ ...monForm })
    toast.success('巡检任务已创建')
    monOpen.value = false
    monForm.name = ''
    await loadMonitors()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '创建失败')
  }
}

async function checkMonitor(m: MonitorItem) {
  const res = await adminApi.checkMonitor(m.id)
  if (res.last_ok) toast.success(`巡检正常 (${res.last_latency_ms}ms)`)
  else toast.error(`巡检失败：${res.last_error}`)
  await loadMonitors()
}

async function delMonitor(m: MonitorItem) {
  await adminApi.deleteMonitor(m.id)
  toast.success('已删除')
  await loadMonitors()
}

async function createRule() {
  try {
    await adminApi.createModeration({ ...modForm, scope: 'request', enabled: true })
    toast.success('审核规则已创建')
    modOpen.value = false
    Object.assign(modForm, { name: '', pattern: '', action: 'block', is_regex: false })
    await loadRules()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '创建失败')
  }
}

async function toggleRule(r: ModerationRule) {
  await adminApi.updateModeration(r.id, { enabled: !r.enabled })
  toast.success('规则状态已更新')
  await loadRules()
}

async function delRule(r: ModerationRule) {
  await adminApi.deleteModeration(r.id)
  toast.success('规则已删除')
  await loadRules()
}

onMounted(async () => {
  const [g] = await Promise.all([adminApi.listAllGroups(), loadMonitors(), loadRules(), loadAudits(1)])
  groups.value = g
})
</script>
