<template>
  <div class="space-y-5">
    <PageHeader
      title="兑换码与注册优惠码"
      description="批量生成余额、并发、订阅与注册邀请码，以及注册赠送优惠码"
      :refreshing="loading"
      :show-refresh="true"
      @refresh="reloadCurrent"
    >
      <template #actions>
        <template v-if="tab === 'redeem'">
          <button type="button" class="btn-secondary h-9 px-3 text-xs" @click="exportCSV">
            <Icon name="download" size="xs" /> 导出 CSV
          </button>
          <button type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openGenerate">
            <Icon name="plus" size="xs" /> 批量生成
          </button>
        </template>
        <button v-else type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openPromoCreate">
          <Icon name="plus" size="xs" /> 新建优惠码
        </button>
      </template>
    </PageHeader>

    <div class="page-tab-bar">
      <button type="button" class="page-tab" :class="{ 'page-tab-active': tab === 'redeem' }" @click="tab = 'redeem'">
        兑换码 / 邀请码
      </button>
      <button type="button" class="page-tab" :class="{ 'page-tab-active': tab === 'promo' }" @click="tab = 'promo'">
        注册优惠码
      </button>
    </div>

    <!-- Redeem Codes Tab -->
    <template v-if="tab === 'redeem'">
      <div v-if="stats" class="grid grid-cols-2 gap-4 sm:grid-cols-4">
        <div class="card p-4">
          <div class="text-xs text-muted-foreground">兑换码总数</div>
          <div class="num mt-1.5 font-mono text-2xl font-semibold text-foreground">{{ stats.total }}</div>
        </div>
        <div class="card p-4">
          <div class="text-xs text-muted-foreground">未使用</div>
          <div class="num mt-1.5 font-mono text-2xl font-semibold text-primary">{{ stats.unused }}</div>
        </div>
        <div class="card p-4">
          <div class="text-xs text-muted-foreground">已使用</div>
          <div class="num mt-1.5 font-mono text-2xl font-semibold text-foreground">{{ stats.used }}</div>
        </div>
        <div class="card p-4">
          <div class="text-xs text-muted-foreground">余额码总面值</div>
          <div class="num mt-1.5 font-mono text-2xl font-semibold text-emerald-600 dark:text-emerald-400">
            {{ formatUSD(stats.total_value) }}
          </div>
        </div>
      </div>

      <div class="card overflow-hidden">
        <div class="toolbar border-b border-border bg-muted/25 px-4 py-3 sm:px-5">
          <div class="relative w-full sm:w-56">
            <Icon name="search" size="xs" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
            <input
              v-model.trim="rFilters.search"
              type="text"
              placeholder="搜索码或备注..."
              class="input pl-8"
              @keyup.enter="loadRedeem(1)"
            />
          </div>
          <UiSelect
            :model-value="rFilters.type"
            :options="typeFilterOptions"
            width-class="w-full sm:w-40"
            @update:model-value="(v) => { rFilters.type = String(v); loadRedeem(1) }"
          />
          <SegmentedPillGroup
            v-model="rFilters.status"
            :options="[
              { label: '全部', value: '' },
              { label: '未使用', value: 'unused' },
              { label: '已使用', value: 'used' },
              { label: '已过期', value: 'expired' },
            ]"
            aria-label="按兑换码状态筛选"
            @update:model-value="loadRedeem(1)"
          />
          <button type="button" class="btn-secondary" @click="loadRedeem(1)">查询</button>
        </div>

        <div class="overflow-x-auto">
          <table class="min-w-full text-sm">
            <thead class="table-head">
              <tr>
                <th class="px-5 py-3">兑换码</th>
                <th class="px-4 py-3">类型</th>
                <th class="px-4 py-3">面值 / 权益</th>
                <th class="px-4 py-3">状态 / 使用者</th>
                <th class="px-4 py-3">创建时间</th>
                <th class="px-5 py-3 text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="redeemItems.length === 0">
                <td colspan="6" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无兑换码</td>
              </tr>
              <tr v-for="rc in redeemItems" :key="rc.id" class="table-row">
                <td class="px-5 py-3 font-mono text-xs font-semibold text-foreground">
                  <div class="flex items-center gap-1.5">
                    <span>{{ rc.code }}</span>
                    <button type="button" class="text-primary hover:opacity-80" title="复制兑换码" @click="copyCode(rc.code)">
                      <Icon name="copy" size="xs" />
                    </button>
                  </div>
                </td>
                <td class="px-4 py-3 text-xs text-muted-foreground">{{ typeLabel(rc.type) }}</td>
                <td class="num px-4 py-3 font-mono text-xs text-foreground">
                  <span v-if="rc.type === 'balance'">{{ formatUSD(rc.value) }}</span>
                  <span v-else-if="rc.type === 'subscription'">{{ rc.group_name || `#${rc.group_id}` }} · {{ rc.validity_days }}天</span>
                  <span v-else-if="rc.type === 'concurrency'">+{{ rc.value }} 并发</span>
                  <span v-else>单次注册邀请</span>
                </td>
                <td class="px-4 py-3 text-xs">
                  <StatusBadge :status="rc.status" />
                  <div v-if="rc.used_by_email" class="mt-0.5 text-[11px] text-muted-foreground">{{ rc.used_by_email }}</div>
                </td>
                <td class="num whitespace-nowrap px-4 py-3 text-xs text-muted-foreground">{{ formatDateTime(rc.created_at) }}</td>
                <td class="px-5 py-3 text-right">
                  <div class="inline-flex items-center gap-1">
                    <button
                      v-if="rc.status === 'unused'"
                      type="button"
                      class="btn-ghost btn-sm text-amber-600 dark:text-amber-400"
                      @click="expireTarget = rc"
                    >
                      作废
                    </button>
                    <button type="button" class="btn-ghost btn-sm text-destructive" @click="deleteRedeemTarget = rc">
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <Pagination
          :page="rPage"
          :pages="rPages"
          :total="rTotal"
          :page-size="rPageSize"
          @change="loadRedeem"
          @update:page-size="(s) => { rPageSize = s; loadRedeem(1) }"
        />
      </div>
    </template>

    <!-- Promo Codes Tab -->
    <template v-else>
      <div class="card overflow-hidden">
        <div class="overflow-x-auto">
          <table class="min-w-full text-sm">
            <thead class="table-head">
              <tr>
                <th class="px-5 py-3">优惠码</th>
                <th class="px-4 py-3">赠送金额</th>
                <th class="px-4 py-3">使用次数 / 上限</th>
                <th class="px-4 py-3">状态</th>
                <th class="px-5 py-3 text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="promoItems.length === 0">
                <td colspan="5" class="px-5 py-10 text-center text-xs text-muted-foreground">暂无优惠码</td>
              </tr>
              <tr v-for="pc in promoItems" :key="pc.id" class="table-row">
                <td class="px-5 py-3 font-mono text-xs font-semibold text-foreground">{{ pc.code }}</td>
                <td class="num px-4 py-3 font-mono text-xs font-medium text-primary">{{ formatUSD(pc.bonus_amount) }}</td>
                <td class="num px-4 py-3 font-mono text-xs text-foreground">
                  {{ pc.used_count }} / {{ pc.max_uses > 0 ? pc.max_uses : '∞' }}
                </td>
                <td class="px-4 py-3"><StatusBadge :status="pc.status" /></td>
                <td class="px-5 py-3 text-right">
                  <div class="inline-flex items-center gap-1">
                    <button type="button" class="btn-ghost btn-sm" @click="togglePromo(pc)">
                      {{ pc.status === 'active' ? '停用' : '启用' }}
                    </button>
                    <button type="button" class="btn-ghost btn-sm text-destructive" @click="deletePromoTarget = pc">
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <Pagination
          :page="promoPage"
          :pages="promoPages"
          :total="promoTotal"
          :page-size="promoPageSize"
          @change="loadPromo"
          @update:page-size="(s) => { promoPageSize = s; loadPromo(1) }"
        />
      </div>
    </template>
  </div>

  <!-- Generate Redeem Modal -->
  <BaseModal :show="genOpen" title="批量生成兑换码" width="md" @close="genOpen = false">
    <form id="redeem-gen-form" class="space-y-4" @submit.prevent="submitGenerate">
      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">类型</label>
          <UiSelect
            :model-value="genForm.type"
            :options="typeOptions"
            @update:model-value="(v) => (genForm.type = String(v))"
          />
        </div>
        <div>
          <label class="input-label">生成数量（1-200）</label>
          <input v-model.number="genForm.count" type="number" min="1" max="200" class="input num" />
        </div>
      </div>

      <div v-if="genForm.type === 'balance' || genForm.type === 'concurrency'">
        <label class="input-label">{{ genForm.type === 'balance' ? '面值 (USD)' : '增加并发数' }}</label>
        <input
          v-model.number="genForm.value"
          type="number"
          :step="genForm.type === 'concurrency' ? '1' : '0.01'"
          :min="genForm.type === 'concurrency' ? '1' : '0.01'"
          required
          class="input num"
        />
      </div>

      <div v-if="genForm.type === 'subscription'" class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">绑定分组</label>
          <UiSelect
            :model-value="genForm.group_id"
            :options="groupOptions"
            @update:model-value="(v) => (genForm.group_id = Number(v))"
          />
        </div>
        <div>
          <label class="input-label">有效天数</label>
          <input v-model.number="genForm.validity_days" type="number" min="1" class="input num" />
        </div>
      </div>

      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">前缀</label>
          <input v-model.trim="genForm.prefix" type="text" placeholder="默认 RC / SUB / INV" class="input font-mono uppercase" />
        </div>
        <div>
          <label class="input-label">备注</label>
          <input v-model.trim="genForm.notes" type="text" class="input" />
        </div>
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="genOpen = false">取消</button>
      <button type="submit" form="redeem-gen-form" class="btn-primary btn-sm" :disabled="saving">生成</button>
    </template>
  </BaseModal>

  <!-- Create Promo Modal -->
  <BaseModal :show="promoOpen" title="新建注册优惠码" width="sm" @close="promoOpen = false">
    <form id="promo-create-form" class="space-y-4" @submit.prevent="submitPromo">
      <div>
        <label class="input-label">优惠码（留空自动生成）</label>
        <input v-model.trim="promoForm.code" type="text" placeholder="WELCOME10" class="input font-mono uppercase" />
      </div>
      <div>
        <label class="input-label">注册赠送金额 (USD)</label>
        <input v-model.number="promoForm.bonus_amount" type="number" step="0.01" min="0" class="input num" />
      </div>
      <div>
        <label class="input-label">最大使用次数（0=不限）</label>
        <input v-model.number="promoForm.max_uses" type="number" min="0" class="input num" />
      </div>
      <div>
        <label class="input-label">备注</label>
        <input v-model.trim="promoForm.notes" type="text" class="input" />
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="promoOpen = false">取消</button>
      <button type="submit" form="promo-create-form" class="btn-primary btn-sm" :disabled="saving">创建</button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!expireTarget"
    title="作废兑换码"
    :message="`确认作废兑换码「${expireTarget?.code}」？作废后将无法被兑换使用。`"
    confirm-text="确认作废"
    :loading="saving"
    @cancel="expireTarget = null"
    @confirm="confirmExpireCode"
  />

  <ConfirmDialog
    :show="!!deleteRedeemTarget"
    title="删除兑换码"
    :message="`确认永久删除兑换码「${deleteRedeemTarget?.code}」？`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="deleteRedeemTarget = null"
    @confirm="confirmDelCode"
  />

  <ConfirmDialog
    :show="!!deletePromoTarget"
    title="删除优惠码"
    :message="`确认永久删除优惠码「${deletePromoTarget?.code}」？`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="deletePromoTarget = null"
    @confirm="confirmDelPromo"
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
import SegmentedPillGroup from '@/components/ui/SegmentedPillGroup.vue'
import UiSelect from '@/components/ui/UiSelect.vue'
import { useToastStore } from '@/stores/toast'
import type { Group, PromoCode, RedeemCode, RedeemCodeStats } from '@/types/api'
import { copyToClipboard, formatDateTime, formatUSD } from '@/utils/format'

const toast = useToastStore()
const tab = ref<'redeem' | 'promo'>('redeem')
const redeemLoading = ref(false)
const promoLoading = ref(false)
const loading = computed(() => (tab.value === 'redeem' ? redeemLoading.value : promoLoading.value))
const saving = ref(false)
const groups = ref<Group[]>([])

const stats = ref<RedeemCodeStats | null>(null)
const redeemItems = ref<RedeemCode[]>([])
const rPage = ref(1)
const rPageSize = ref(20)
const rPages = ref(1)
const rTotal = ref(0)
const rFilters = reactive({ search: '', type: '', status: '' })

const genOpen = ref(false)
const genForm = reactive({ type: 'balance', value: 10, group_id: 0, validity_days: 30, count: 5, prefix: '', notes: '' })

const promoItems = ref<PromoCode[]>([])
const promoOpen = ref(false)
const promoForm = reactive({ code: '', bonus_amount: 5, max_uses: 100, notes: '' })

const expireTarget = ref<RedeemCode | null>(null)
const deleteRedeemTarget = ref<RedeemCode | null>(null)
const deletePromoTarget = ref<PromoCode | null>(null)

const typeOptions = [
  { label: '余额充值', value: 'balance' },
  { label: '分组订阅', value: 'subscription' },
  { label: '并发提升', value: 'concurrency' },
  { label: '注册邀请码', value: 'invitation' },
]

const typeFilterOptions = [{ label: '全部类型', value: '' }, ...typeOptions]
const groupOptions = computed(() => groups.value.map((g) => ({ label: g.name, value: g.id })))

function typeLabel(t: string): string {
  return typeOptions.find((x) => x.value === t)?.label || t
}

async function reloadCurrent() {
  if (tab.value === 'redeem') await loadRedeem()
  else await loadPromo()
}

let loadSeq = 0
let promoLoadSeq = 0

async function loadRedeem(p = rPage.value) {
  const seq = ++loadSeq
  redeemLoading.value = true
  try {
    const [res, st] = await Promise.all([
      adminApi.listRedeemCodes({
        page: p,
        page_size: rPageSize.value,
        search: rFilters.search || undefined,
        type: rFilters.type || undefined,
        status: rFilters.status || undefined,
      }),
      adminApi.getRedeemCodeStats(),
    ])
    if (seq !== loadSeq) return
    redeemItems.value = res.items
    rPage.value = res.page
    rPages.value = res.pages
    rTotal.value = res.total
    stats.value = st
  } catch (err) {
    if (seq !== loadSeq) return
    toast.error(err instanceof Error ? err.message : '加载兑换码失败')
  } finally {
    if (seq === loadSeq) redeemLoading.value = false
  }
}

const promoPage = ref(1)
const promoPageSize = ref(20)
const promoPages = ref(1)
const promoTotal = ref(0)

function openGenerate() {
  Object.assign(genForm, {
    type: 'balance',
    value: 10,
    count: 10,
    group_id: groups.value[0]?.id || 0,
    validity_days: 30,
    prefix: '',
    notes: '',
  })
  genOpen.value = true
}

function openPromoCreate() {
  Object.assign(promoForm, { code: '', bonus_amount: 5, max_uses: 100, notes: '' })
  promoOpen.value = true
}

async function loadPromo(p = promoPage.value) {
  const seq = ++promoLoadSeq
  promoLoading.value = true
  try {
    const res = await adminApi.listPromoCodes({ page: p, page_size: promoPageSize.value })
    if (seq !== promoLoadSeq) return
    promoItems.value = res.items
    promoPage.value = res.page
    promoPages.value = res.pages
    promoTotal.value = res.total
  } catch (err) {
    if (seq !== promoLoadSeq) return
    toast.error(err instanceof Error ? err.message : '加载优惠码失败')
  } finally {
    if (seq === promoLoadSeq) promoLoading.value = false
  }
}

async function submitGenerate() {
  saving.value = true
  try {
    const count = Math.min(200, Math.max(1, Math.trunc(Number(genForm.count) || 1)))
    const rawVal = Number(genForm.value) || 0
    const val =
      genForm.type === 'subscription' || genForm.type === 'invitation'
        ? 0
        : genForm.type === 'concurrency'
          ? Math.max(1, Math.trunc(rawVal || 1))
          : Math.max(0.01, rawVal || 1)
    const list = await adminApi.generateRedeemCodes({
      ...genForm,
      count,
      value: val,
      validity_days: Math.max(1, Math.trunc(Number(genForm.validity_days) || 30)),
    })
    const copied = await copyToClipboard(list.map((x) => x.code).join('\n'))
    toast.success(copied ? `已生成 ${list.length} 个兑换码并复制到剪贴板` : `已生成 ${list.length} 个兑换码`)
    genOpen.value = false
    await loadRedeem(1)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '生成失败')
  } finally {
    saving.value = false
  }
}

async function exportCSV() {
  try {
    const csv = await adminApi.exportRedeemCodes({
      search: rFilters.search || undefined,
      status: rFilters.status || undefined,
      type: rFilters.type || undefined,
    })
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'redeem_codes.csv'
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '导出失败')
  }
}

async function confirmExpireCode() {
  if (!expireTarget.value || saving.value) return
  saving.value = true
  try {
    await adminApi.expireRedeemCode(expireTarget.value.id)
    toast.success('已作废')
    expireTarget.value = null
    await loadRedeem()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '作废失败')
  } finally {
    saving.value = false
  }
}

async function confirmDelCode() {
  if (!deleteRedeemTarget.value || saving.value) return
  saving.value = true
  try {
    await adminApi.deleteRedeemCode(deleteRedeemTarget.value.id)
    toast.success('已删除')
    deleteRedeemTarget.value = null
    await loadRedeem()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  } finally {
    saving.value = false
  }
}

async function submitPromo() {
  saving.value = true
  try {
    await adminApi.createPromoCode({
      ...promoForm,
      bonus_amount: Math.max(0, Number(promoForm.bonus_amount) || 0),
      max_uses: Math.max(0, Math.trunc(Number(promoForm.max_uses) || 0)),
    })
    toast.success('优惠码已创建')
    promoOpen.value = false
    Object.assign(promoForm, { code: '', bonus_amount: 5, max_uses: 100, notes: '' })
    await loadPromo()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '创建失败')
  } finally {
    saving.value = false
  }
}

async function togglePromo(pc: PromoCode) {
  try {
    await adminApi.updatePromoCode(pc.id, { status: pc.status === 'active' ? 'disabled' : 'active' })
    toast.success('状态已更新')
    await loadPromo()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '更新状态失败')
  }
}

async function confirmDelPromo() {
  if (!deletePromoTarget.value || saving.value) return
  saving.value = true
  try {
    await adminApi.deletePromoCode(deletePromoTarget.value.id)
    toast.success('已删除')
    deletePromoTarget.value = null
    await loadPromo()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  } finally {
    saving.value = false
  }
}

async function copyCode(c: string) {
  if (await copyToClipboard(c)) toast.success('已复制')
  else toast.warning('复制失败，请手动复制')
}

onMounted(async () => {
  try {
    const [g] = await Promise.all([adminApi.listAllGroups(), loadRedeem(1), loadPromo(1)])
    groups.value = g
    if (g[0]) genForm.group_id = g[0].id
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载兑换码数据失败')
  }
})
</script>
