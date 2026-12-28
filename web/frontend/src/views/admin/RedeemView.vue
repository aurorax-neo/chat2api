<template>
  <div class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-xl font-bold text-gray-900 dark:text-white">兑换码与注册优惠码</h1>
        <p class="mt-0.5 text-sm text-gray-500 dark:text-dark-400">批量生成余额、并发、订阅与注册邀请码，以及注册赠送优惠码</p>
      </div>
      <div class="inline-flex rounded-xl bg-gray-100 p-1 text-xs dark:bg-dark-800">
        <button
          type="button"
          class="rounded-lg px-3 py-1.5 font-medium"
          :class="tab === 'redeem' ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500'"
          @click="tab = 'redeem'"
        >
          兑换码 / 邀请码
        </button>
        <button
          type="button"
          class="rounded-lg px-3 py-1.5 font-medium"
          :class="tab === 'promo' ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500'"
          @click="tab = 'promo'"
        >
          注册优惠码
        </button>
      </div>
    </div>

    <!-- Redeem Codes Tab -->
    <template v-if="tab === 'redeem'">
      <div v-if="stats" class="grid grid-cols-2 gap-4 sm:grid-cols-4">
        <div class="card p-4">
          <div class="text-xs text-gray-400">总数</div>
          <div class="mt-1 font-mono text-xl font-bold">{{ stats.total }}</div>
        </div>
        <div class="card p-4">
          <div class="text-xs text-gray-400">未使用</div>
          <div class="mt-1 font-mono text-xl font-bold text-primary-600">{{ stats.unused }}</div>
        </div>
        <div class="card p-4">
          <div class="text-xs text-gray-400">已使用</div>
          <div class="mt-1 font-mono text-xl font-bold text-gray-700 dark:text-gray-300">{{ stats.used }}</div>
        </div>
        <div class="card p-4">
          <div class="text-xs text-gray-400">余额码总面值</div>
          <div class="mt-1 font-mono text-xl font-bold text-emerald-600">{{ formatUSD(stats.total_value) }}</div>
        </div>
      </div>

      <div class="card overflow-hidden">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 bg-gray-50/50 px-5 py-3.5 dark:border-dark-800 dark:bg-dark-800/30">
          <div class="flex flex-wrap items-center gap-2">
            <input v-model.trim="rFilters.search" type="text" placeholder="搜索码或备注..." class="input w-48" @keyup.enter="loadRedeem(1)" />
            <select v-model="rFilters.type" class="input w-36" @change="loadRedeem(1)">
              <option value="">全部类型</option>
              <option value="balance">余额充值</option>
              <option value="subscription">分组订阅</option>
              <option value="concurrency">并发提升</option>
              <option value="invitation">注册邀请码</option>
            </select>
            <select v-model="rFilters.status" class="input w-32" @change="loadRedeem(1)">
              <option value="">全部状态</option>
              <option value="unused">未使用</option>
              <option value="used">已使用</option>
              <option value="expired">已过期</option>
            </select>
          </div>
          <div class="flex items-center gap-2">
            <button type="button" class="btn-secondary btn-sm" @click="exportCSV">
              <Icon name="download" size="xs" /> 导出 CSV
            </button>
            <button type="button" class="btn-primary btn-sm" @click="genOpen = true">
              <Icon name="plus" size="xs" /> 批量生成
            </button>
          </div>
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
                <td colspan="6" class="px-5 py-10 text-center text-gray-400">暂无兑换码</td>
              </tr>
              <tr v-for="rc in redeemItems" :key="rc.id" class="table-row">
                <td class="px-5 py-3 font-mono text-xs font-semibold">
                  <div class="flex items-center gap-1.5">
                    <span>{{ rc.code }}</span>
                    <button type="button" class="text-primary-600" @click="copyCode(rc.code)">
                      <Icon name="copy" size="xs" />
                    </button>
                  </div>
                </td>
                <td class="px-4 py-3 text-xs">{{ rc.type }}</td>
                <td class="px-4 py-3 font-mono text-xs">
                  <span v-if="rc.type === 'balance'">{{ formatUSD(rc.value) }}</span>
                  <span v-else-if="rc.type === 'subscription'">{{ rc.group_name || `#${rc.group_id}` }} · {{ rc.validity_days }}天</span>
                  <span v-else-if="rc.type === 'concurrency'">+{{ rc.value }}</span>
                  <span v-else>单次注册邀请</span>
                </td>
                <td class="px-4 py-3 text-xs">
                  <StatusBadge :status="rc.status" />
                  <div v-if="rc.used_by_email" class="mt-0.5 text-[11px] text-gray-400">{{ rc.used_by_email }}</div>
                </td>
                <td class="px-4 py-3 text-xs text-gray-500">{{ formatDateTime(rc.created_at) }}</td>
                <td class="px-5 py-3 text-right">
                  <button v-if="rc.status === 'unused'" type="button" class="btn-ghost btn-sm text-amber-600" @click="expireCode(rc)">
                    作废
                  </button>
                  <button type="button" class="btn-ghost btn-sm text-rose-600" @click="delCode(rc)">删除</button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <Pagination :page="rPage" :pages="rPages" :total="rTotal" @change="loadRedeem" />
      </div>
    </template>

    <!-- Promo Codes Tab -->
    <template v-else>
      <div class="card overflow-hidden">
        <div class="flex items-center justify-between border-b border-gray-100 bg-gray-50/50 px-5 py-3.5 dark:border-dark-800 dark:bg-dark-800/30">
          <div class="text-sm font-medium text-gray-700 dark:text-dark-200">注册赠送优惠码</div>
          <button type="button" class="btn-primary btn-sm" @click="promoOpen = true">
            <Icon name="plus" size="xs" /> 新建优惠码
          </button>
        </div>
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
                <td colspan="5" class="px-5 py-10 text-center text-gray-400">暂无优惠码</td>
              </tr>
              <tr v-for="pc in promoItems" :key="pc.id" class="table-row">
                <td class="px-5 py-3 font-mono text-xs font-semibold">{{ pc.code }}</td>
                <td class="px-4 py-3 font-mono text-xs text-primary-600">{{ formatUSD(pc.bonus_amount) }}</td>
                <td class="px-4 py-3 font-mono text-xs">{{ pc.used_count }} / {{ pc.max_uses > 0 ? pc.max_uses : '∞' }}</td>
                <td class="px-4 py-3"><StatusBadge :status="pc.status" /></td>
                <td class="px-5 py-3 text-right">
                  <button type="button" class="btn-ghost btn-sm" @click="togglePromo(pc)">
                    {{ pc.status === 'active' ? '停用' : '启用' }}
                  </button>
                  <button type="button" class="btn-ghost btn-sm text-rose-600" @click="delPromo(pc)">删除</button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>
  </div>

  <!-- Generate Redeem Modal -->
  <BaseModal :show="genOpen" title="批量生成兑换码" width="md" @close="genOpen = false">
    <form class="space-y-4" @submit.prevent="submitGenerate">
      <div class="grid grid-cols-2 gap-4">
        <div>
          <label class="input-label">类型</label>
          <select v-model="genForm.type" class="input">
            <option value="balance">余额充值</option>
            <option value="subscription">分组订阅</option>
            <option value="concurrency">并发提升</option>
            <option value="invitation">注册邀请码</option>
          </select>
        </div>
        <div>
          <label class="input-label">生成数量（1-200）</label>
          <input v-model.number="genForm.count" type="number" min="1" max="200" class="input" />
        </div>
      </div>

      <div v-if="genForm.type === 'balance' || genForm.type === 'concurrency'">
        <label class="input-label">{{ genForm.type === 'balance' ? '面值 (USD)' : '增加并发数' }}</label>
        <input v-model.number="genForm.value" type="number" step="0.01" min="0.01" class="input" />
      </div>

      <div v-if="genForm.type === 'subscription'" class="grid grid-cols-2 gap-4">
        <div>
          <label class="input-label">绑定分组</label>
          <select v-model.number="genForm.group_id" class="input">
            <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option>
          </select>
        </div>
        <div>
          <label class="input-label">有效天数</label>
          <input v-model.number="genForm.validity_days" type="number" min="1" class="input" />
        </div>
      </div>

      <div class="grid grid-cols-2 gap-4">
        <div>
          <label class="input-label">前缀（可选）</label>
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
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="submitGenerate">生成</button>
    </template>
  </BaseModal>

  <!-- Create Promo Modal -->
  <BaseModal :show="promoOpen" title="新建注册优惠码" width="sm" @close="promoOpen = false">
    <form class="space-y-4" @submit.prevent="submitPromo">
      <div>
        <label class="input-label">优惠码（留空自动生成）</label>
        <input v-model.trim="promoForm.code" type="text" placeholder="WELCOME10" class="input font-mono uppercase" />
      </div>
      <div>
        <label class="input-label">注册赠送金额 (USD)</label>
        <input v-model.number="promoForm.bonus_amount" type="number" step="0.01" min="0" class="input" />
      </div>
      <div>
        <label class="input-label">最大使用次数（0=不限）</label>
        <input v-model.number="promoForm.max_uses" type="number" min="0" class="input" />
      </div>
      <div>
        <label class="input-label">备注</label>
        <input v-model.trim="promoForm.notes" type="text" class="input" />
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="promoOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" :disabled="saving" @click="submitPromo">创建</button>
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
import type { Group, PromoCode, RedeemCode, RedeemCodeStats } from '@/types/api'
import { copyToClipboard, formatDateTime, formatUSD } from '@/utils/format'

const toast = useToastStore()
const tab = ref<'redeem' | 'promo'>('redeem')
const saving = ref(false)
const groups = ref<Group[]>([])

const stats = ref<RedeemCodeStats | null>(null)
const redeemItems = ref<RedeemCode[]>([])
const rPage = ref(1)
const rPages = ref(1)
const rTotal = ref(0)
const rFilters = reactive({ search: '', type: '', status: '' })

const genOpen = ref(false)
const genForm = reactive({ type: 'balance', value: 10, group_id: 0, validity_days: 30, count: 5, prefix: '', notes: '' })

const promoItems = ref<PromoCode[]>([])
const promoOpen = ref(false)
const promoForm = reactive({ code: '', bonus_amount: 5, max_uses: 100, notes: '' })

async function loadRedeem(p = rPage.value) {
  const [res, st] = await Promise.all([
    adminApi.listRedeemCodes({
      page: p,
      page_size: 20,
      search: rFilters.search || undefined,
      type: rFilters.type || undefined,
      status: rFilters.status || undefined,
    }),
    adminApi.getRedeemCodeStats(),
  ])
  redeemItems.value = res.items
  rPage.value = res.page
  rPages.value = res.pages
  rTotal.value = res.total
  stats.value = st
}

async function loadPromo() {
  const res = await adminApi.listPromoCodes({ page: 1, page_size: 100 })
  promoItems.value = res.items
}

async function submitGenerate() {
  saving.value = true
  try {
    const list = await adminApi.generateRedeemCodes({ ...genForm })
    await copyToClipboard(list.map((x) => x.code).join('\n'))
    toast.success(`已生成 ${list.length} 个兑换码并复制到剪贴板`)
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
      status: rFilters.status || undefined,
      type: rFilters.type || undefined,
    })
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'redeem_codes.csv'
    a.click()
    URL.revokeObjectURL(url)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '导出失败')
  }
}

async function expireCode(rc: RedeemCode) {
  await adminApi.expireRedeemCode(rc.id)
  toast.success('已作废')
  await loadRedeem()
}

async function delCode(rc: RedeemCode) {
  await adminApi.deleteRedeemCode(rc.id)
  toast.success('已删除')
  await loadRedeem()
}

async function submitPromo() {
  saving.value = true
  try {
    await adminApi.createPromoCode({ ...promoForm })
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
  await adminApi.updatePromoCode(pc.id, { status: pc.status === 'active' ? 'disabled' : 'active' })
  toast.success('状态已更新')
  await loadPromo()
}

async function delPromo(pc: PromoCode) {
  await adminApi.deletePromoCode(pc.id)
  toast.success('已删除')
  await loadPromo()
}

async function copyCode(c: string) {
  if (await copyToClipboard(c)) toast.success('已复制')
}

onMounted(async () => {
  const [g] = await Promise.all([adminApi.listAllGroups(), loadRedeem(1), loadPromo()])
  groups.value = g
  if (g[0]) genForm.group_id = g[0].id
})
</script>
