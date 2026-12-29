<template>
  <div class="space-y-5">
    <PageHeader
      title="巡检、内容审核与审计日志"
      description="渠道健康监控、请求侧敏感词审核规则与管理员写操作审计留痕"
      :refreshing="loading"
      :show-refresh="true"
      @refresh="reloadCurrent"
    >
      <template #actions>
        <button v-if="tab === 'monitors'" type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openMonitorCreate">
          <Icon name="plus" size="xs" /> 新建巡检
        </button>
        <button v-else-if="tab === 'moderation'" type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openRuleCreate">
          <Icon name="plus" size="xs" /> 新建规则
        </button>
      </template>
    </PageHeader>

    <div class="page-tab-bar">
      <button
        v-for="t in tabs"
        :key="t.key"
        type="button"
        class="page-tab"
        :class="{ 'page-tab-active': tab === t.key }"
        @click="tab = t.key"
      >
        {{ t.label }}
      </button>
    </div>

    <!-- Monitors -->
    <div v-if="tab === 'monitors'" class="card overflow-hidden">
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
              <td colspan="5" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无监控项</td>
            </tr>
            <tr v-for="m in monitors" :key="m.id" class="table-row">
              <td class="px-5 py-3.5">
                <div class="font-medium text-foreground">{{ m.name }}</div>
                <div class="font-mono text-xs text-muted-foreground">{{ m.platform }} · Group #{{ m.group_id || 'any' }}</div>
              </td>
              <td class="num px-4 py-3.5 font-mono text-xs text-foreground">{{ m.interval_sec }}s</td>
              <td class="num px-4 py-3.5 font-mono text-xs">
                <span v-if="m.last_checked_at" :class="m.last_ok ? 'text-emerald-600 dark:text-emerald-400' : 'text-destructive'">
                  {{ m.last_ok ? `OK (${m.last_latency_ms}ms)` : m.last_error || 'FAIL' }}
                </span>
                <span v-else class="text-muted-foreground">未执行</span>
              </td>
              <td class="px-4 py-3.5"><StatusBadge :status="m.status" /></td>
              <td class="px-5 py-3.5 text-right">
                <div class="inline-flex items-center gap-1">
                  <button
                    type="button"
                    class="btn-ghost btn-sm"
                    :disabled="checkingIds.has(m.id)"
                    @click="checkMonitor(m)"
                  >
                    {{ checkingIds.has(m.id) ? '检测中...' : '立即检测' }}
                  </button>
                  <button type="button" class="btn-ghost btn-sm text-destructive" @click="delMonitorTarget = m">
                    删除
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Moderation -->
    <div v-else-if="tab === 'moderation'" class="card overflow-hidden">
      <div class="border-b border-border bg-muted/25 px-5 py-3 text-xs text-muted-foreground">
        请求侧内容审核规则：仅作用于请求输入侧，不影响流式 SSE 首字延迟。
      </div>
      <div class="overflow-x-auto">
        <table class="min-w-full text-sm">
          <thead class="table-head">
            <tr>
              <th class="px-5 py-3">规则名称</th>
              <th class="px-4 py-3">匹配模式</th>
              <th class="px-4 py-3">动作</th>
              <th class="px-4 py-3">启用</th>
              <th class="px-5 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="rules.length === 0">
              <td colspan="5" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无审核规则</td>
            </tr>
            <tr v-for="r in rules" :key="r.id" class="table-row">
              <td class="px-5 py-3.5 font-medium text-foreground">{{ r.name }}</td>
              <td class="px-4 py-3.5 font-mono text-xs text-foreground">
                <span>{{ r.pattern }}</span>
                <span v-if="r.is_regex" class="ml-1.5 rounded border border-border bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                  RegEx
                </span>
              </td>
              <td class="px-4 py-3.5">
                <StatusBadge :status="r.action" />
              </td>
              <td class="px-4 py-3.5">
                <UiSwitch :model-value="r.enabled" @update:model-value="toggleRule(r)" />
              </td>
              <td class="px-5 py-3.5 text-right">
                <button type="button" class="btn-ghost btn-sm text-destructive" @click="delRuleTarget = r">删除</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Audit Logs -->
    <div v-else class="card overflow-hidden">
      <div class="toolbar border-b border-border bg-muted/25 px-4 py-3 sm:px-5">
        <div class="relative w-full sm:w-64">
          <Icon name="search" size="xs" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
          <input
            v-model.trim="auditSearch"
            type="text"
            placeholder="搜索操作人、动作或目标..."
            class="input pl-8"
            @keyup.enter="loadAudits(1)"
          />
        </div>
        <button type="button" class="btn-secondary" @click="loadAudits(1)">查询</button>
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
              <td colspan="5" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无审计日志</td>
            </tr>
            <tr v-for="a in audits" :key="a.id" class="table-row">
              <td class="num whitespace-nowrap px-5 py-3 text-xs text-muted-foreground">{{ formatDateTime(a.time) }}</td>
              <td class="px-4 py-3 text-xs font-medium text-foreground">{{ a.actor }}</td>
              <td class="px-4 py-3 font-mono text-xs text-primary">{{ a.action }}</td>
              <td class="px-4 py-3 font-mono text-xs text-foreground">{{ a.target }}</td>
              <td class="px-4 py-3 text-xs text-muted-foreground">{{ a.detail || '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <Pagination
        :page="aPage"
        :pages="aPages"
        :total="aTotal"
        :page-size="aPageSize"
        @change="loadAudits"
        @update:page-size="(s) => { aPageSize = s; loadAudits(1) }"
      />
    </div>
  </div>

  <!-- Create Monitor Modal -->
  <BaseModal :show="monOpen" title="新建巡检任务" width="sm" @close="monOpen = false">
    <form id="ops-monitor-form" class="space-y-4" @submit.prevent="createMonitor">
      <div>
        <label class="input-label">名称 *</label>
        <input v-model.trim="monForm.name" type="text" required placeholder="例如：ChatGPT 默认巡检" class="input" />
      </div>
      <div>
        <label class="input-label">目标平台 *</label>
        <UiSelect
          :model-value="monForm.platform"
          :options="platformOptions"
          @update:model-value="(v) => { monForm.platform = String(v); monForm.group_id = 0 }"
        />
      </div>
      <div>
        <label class="input-label">关联分组（可选）</label>
        <UiSelect
          :model-value="monForm.group_id"
          :options="groupSelectOptions"
          @update:model-value="(v) => (monForm.group_id = Number(v))"
        />
      </div>
      <div>
        <label class="input-label">检测间隔（秒）</label>
        <input v-model.number="monForm.interval_sec" type="number" min="30" class="input num" />
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="monOpen = false">取消</button>
      <button type="submit" form="ops-monitor-form" class="btn-primary btn-sm">创建</button>
    </template>
  </BaseModal>

  <!-- Create Moderation Rule Modal -->
  <BaseModal :show="modOpen" title="新建请求侧审核规则" width="sm" @close="modOpen = false">
    <form id="ops-moderation-form" class="space-y-4" @submit.prevent="createRule">
      <div>
        <label class="input-label">规则名称 *</label>
        <input v-model.trim="modForm.name" type="text" required class="input" />
      </div>
      <div>
        <label class="input-label">关键词或正则 *</label>
        <input v-model.trim="modForm.pattern" type="text" required class="input font-mono" />
      </div>
      <div class="grid grid-cols-1 items-end gap-3 sm:grid-cols-2">
        <div>
          <label class="input-label">处置动作</label>
          <UiSelect
            :model-value="modForm.action"
            :options="[
              { label: '拦截 (block)', value: 'block' },
              { label: '脱敏替换 *** (mask)', value: 'mask' },
              { label: '仅标记 (flag)', value: 'flag' },
            ]"
            @update:model-value="(v) => (modForm.action = String(v))"
          />
        </div>
        <div class="flex h-10 items-center">
          <UiSwitch v-model="modForm.is_regex" label="正则表达式" />
        </div>
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modOpen = false">取消</button>
      <button type="submit" form="ops-moderation-form" class="btn-primary btn-sm" :disabled="saving">创建</button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!delMonitorTarget"
    title="删除巡检任务"
    :message="`确认删除巡检任务「${delMonitorTarget?.name}」？`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="delMonitorTarget = null"
    @confirm="confirmDelMonitor"
  />

  <ConfirmDialog
    :show="!!delRuleTarget"
    title="删除审核规则"
    :message="`确认删除内容审核规则「${delRuleTarget?.name}」？`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="delRuleTarget = null"
    @confirm="confirmDelRule"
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
import PageHeader from '@/components/ui/PageHeader.vue'
import UiSelect from '@/components/ui/UiSelect.vue'
import UiSwitch from '@/components/ui/UiSwitch.vue'
import { useToastStore } from '@/stores/toast'
import type { AuditLog, Group, ModerationRule, MonitorItem, PlatformDescriptor } from '@/types/api'
import { formatDateTime } from '@/utils/format'

const toast = useToastStore()
const loading = ref(false)
const saving = ref(false)
const tab = ref<'monitors' | 'moderation' | 'audits'>('monitors')
const tabs = [
  { key: 'monitors' as const, label: '渠道巡检' },
  { key: 'moderation' as const, label: '内容审核' },
  { key: 'audits' as const, label: '审计日志' },
]

const groups = ref<Group[]>([])
const platforms = ref<PlatformDescriptor[]>([])
const monitors = ref<MonitorItem[]>([])
const rules = ref<ModerationRule[]>([])
const audits = ref<AuditLog[]>([])
const auditSearch = ref('')
const aPage = ref(1)
const aPageSize = ref(20)
const aPages = ref(1)
const aTotal = ref(0)

const checkingIds = ref<Set<number>>(new Set())
const delMonitorTarget = ref<MonitorItem | null>(null)
const delRuleTarget = ref<ModerationRule | null>(null)

const monOpen = ref(false)
const monForm = reactive({ name: '', platform: 'chatgpt', group_id: 0, interval_sec: 300 })

const modOpen = ref(false)
const modForm = reactive({ name: '', pattern: '', action: 'block', is_regex: false })

const platformOptions = computed(() =>
  platforms.value.length > 0
    ? platforms.value.map((p) => ({ label: p.display_name, value: p.kind }))
    : [{ label: 'ChatGPT (Web)', value: 'chatgpt' }],
)

const groupSelectOptions = computed(() => [
  { label: '该平台下全部分组', value: 0 },
  ...groups.value
    .filter((g) => (g.platform || 'chatgpt') === monForm.platform)
    .map((g) => ({ label: g.name, value: g.id })),
])

function setChecking(id: number, active: boolean) {
  const next = new Set(checkingIds.value)
  if (active) next.add(id)
  else next.delete(id)
  checkingIds.value = next
}

function openMonitorCreate() {
  Object.assign(monForm, { name: '', platform: platformOptions.value[0]?.value || 'chatgpt', group_id: 0, interval_sec: 300 })
  monOpen.value = true
}

function openRuleCreate() {
  Object.assign(modForm, { name: '', pattern: '', action: 'block', is_regex: false })
  modOpen.value = true
}

async function reloadCurrent() {
  loading.value = true
  try {
    if (tab.value === 'monitors') await loadMonitors()
    else if (tab.value === 'moderation') await loadRules()
    else await loadAudits()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '刷新运维数据失败')
  } finally {
    loading.value = false
  }
}

async function loadMonitors() {
  monitors.value = await adminApi.listMonitors()
}

async function loadRules() {
  rules.value = await adminApi.listModeration()
}

let loadSeq = 0

async function loadAudits(p = aPage.value) {
  const seq = ++loadSeq
  try {
    const res = await adminApi.listAuditLogs({
      page: p,
      page_size: aPageSize.value,
      search: auditSearch.value || undefined,
    })
    if (seq !== loadSeq) return
    audits.value = res.items
    aPage.value = res.page
    aPages.value = res.pages
    aTotal.value = res.total
  } catch (err) {
    if (seq !== loadSeq) return
    toast.error(err instanceof Error ? err.message : '加载审计日志失败')
  }
}

async function createMonitor() {
  if (saving.value) return
  saving.value = true
  try {
    await adminApi.createMonitor({
      ...monForm,
      interval_sec: Math.max(30, Math.trunc(Number(monForm.interval_sec) || 300)),
    })
    toast.success('巡检任务已创建')
    monOpen.value = false
    monForm.name = ''
    await loadMonitors()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '创建失败')
  } finally {
    saving.value = false
  }
}

async function checkMonitor(m: MonitorItem) {
  setChecking(m.id, true)
  try {
    const res = await adminApi.checkMonitor(m.id)
    if (res.last_ok) toast.success(`巡检正常 (${res.last_latency_ms}ms)`)
    else toast.error(`巡检失败：${res.last_error}`)
    await loadMonitors()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '检测失败')
  } finally {
    setChecking(m.id, false)
  }
}

async function confirmDelMonitor() {
  if (!delMonitorTarget.value || saving.value) return
  saving.value = true
  try {
    await adminApi.deleteMonitor(delMonitorTarget.value.id)
    toast.success('已删除')
    delMonitorTarget.value = null
    await loadMonitors()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  } finally {
    saving.value = false
  }
}

async function createRule() {
  if (saving.value) return
  saving.value = true
  try {
    await adminApi.createModeration({ ...modForm, scope: 'request', enabled: true })
    toast.success('审核规则已创建')
    modOpen.value = false
    Object.assign(modForm, { name: '', pattern: '', action: 'block', is_regex: false })
    await loadRules()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '创建失败')
  } finally {
    saving.value = false
  }
}

async function toggleRule(r: ModerationRule) {
  try {
    await adminApi.updateModeration(r.id, {
      name: r.name,
      pattern: r.pattern,
      is_regex: r.is_regex,
      action: r.action,
      enabled: !r.enabled,
    })
    toast.success('规则状态已更新')
    await loadRules()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '更新规则失败')
  }
}

async function confirmDelRule() {
  if (!delRuleTarget.value || saving.value) return
  saving.value = true
  try {
    await adminApi.deleteModeration(delRuleTarget.value.id)
    toast.success('规则已删除')
    delRuleTarget.value = null
    await loadRules()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除规则失败')
  } finally {
    saving.value = false
  }
}

onMounted(async () => {
  try {
    const [g, plats] = await Promise.all([
      adminApi.listAllGroups(),
      adminApi.getPlatforms(),
      loadMonitors(),
      loadRules(),
      loadAudits(1),
    ])
    groups.value = g
    platforms.value = plats.filter((item) => item.enabled)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载运维数据失败')
  }
})
</script>
