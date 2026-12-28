<template>
  <div class="space-y-6">
    <!-- Header -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-xl font-bold tracking-tight text-gray-900 dark:text-white">系统设置</h1>
        <p class="mt-0.5 text-sm text-gray-500 dark:text-dark-400">管理站点品牌、注册准入与安全校验、默认配额单价、SMTP 邮件与平台状态</p>
      </div>
      <div class="flex items-center gap-2">
        <button v-if="tab !== 'platforms'" type="button" class="btn-secondary btn-sm" :disabled="saving" @click="load">
          <Icon name="refresh" size="xs" /> 重新加载
        </button>
        <button v-if="tab !== 'platforms'" type="button" class="btn-primary btn-sm" :disabled="saving" @click="save">
          {{ saving ? '保存中...' : '保存全部设置' }}
        </button>
      </div>
    </div>

    <!-- Single-row PageTabBar with URL ?tab= sync -->
    <div class="page-tab-bar">
      <button
        v-for="t in tabs"
        :key="t.key"
        type="button"
        class="page-tab"
        :class="{ 'page-tab-active': tab === t.key }"
        @click="switchTab(t.key)"
      >
        {{ t.label }}
      </button>
    </div>

    <!-- Site Tab: full-width 2-column cards -->
    <div v-if="tab === 'site'" class="grid grid-cols-1 items-stretch gap-6 xl:grid-cols-2">
      <section class="card flex flex-col justify-between p-6">
        <div class="space-y-4">
          <div class="border-b border-gray-100 pb-3 dark:border-dark-800">
            <h2 class="text-sm font-semibold text-gray-900 dark:text-white">站点品牌展示</h2>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">显示在登录页、浏览器标签页与控制台左上角</p>
          </div>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label class="input-label">站点名称</label>
              <input v-model.trim="form.site_name" type="text" class="input" />
            </div>
            <div>
              <label class="input-label">站点 Logo URL</label>
              <input v-model.trim="form.site_logo" type="text" placeholder="留空使用默认 SVG Logo" class="input" />
            </div>
          </div>
          <div>
            <label class="input-label">站点副标题</label>
            <input v-model.trim="form.site_subtitle" type="text" class="input" />
          </div>
        </div>
      </section>

      <section class="card flex flex-col justify-between p-6">
        <div class="space-y-4">
          <div class="border-b border-gray-100 pb-3 dark:border-dark-800">
            <h2 class="text-sm font-semibold text-gray-900 dark:text-white">对外网关与支持信息</h2>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">用于用户端 API Keys 页面生成快速接入示例与帮助入口</p>
          </div>
          <div>
            <label class="input-label">对外 API Base URL</label>
            <input v-model.trim="form.api_base_url" type="text" placeholder="https://api.example.com（留空默认当前访问域名）" class="input font-mono text-xs" />
          </div>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label class="input-label">文档链接</label>
              <input v-model.trim="form.doc_url" type="text" placeholder="https://docs.example.com" class="input" />
            </div>
            <div>
              <label class="input-label">联系方式</label>
              <input v-model.trim="form.contact_info" type="text" placeholder="邮箱 / Telegram / 群链接" class="input" />
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Registration & Security Tab: full-width 2-column cards -->
    <div v-else-if="tab === 'security'" class="grid grid-cols-1 items-stretch gap-6 xl:grid-cols-2">
      <section class="card space-y-3 p-6">
        <div class="border-b border-gray-100 pb-3 dark:border-dark-800">
          <h2 class="text-sm font-semibold text-gray-900 dark:text-white">注册与账户准入开关</h2>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">控制公开注册、邀请码、优惠码与找回密码入口</p>
        </div>

        <label class="flex cursor-pointer items-center justify-between rounded-xl border border-gray-100 p-3.5 transition-colors hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/40">
          <div>
            <div class="text-sm font-medium text-gray-900 dark:text-white">开放用户自助注册</div>
            <div class="text-xs text-gray-400">关闭时仅允许管理员后台创建账号（默认关闭）</div>
          </div>
          <input v-model="form.registration_enabled" type="checkbox" class="h-4 w-4 accent-primary-600" />
        </label>

        <label class="flex cursor-pointer items-center justify-between rounded-xl border border-gray-100 p-3.5 transition-colors hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/40">
          <div>
            <div class="text-sm font-medium text-gray-900 dark:text-white">注册邮箱验证码</div>
            <div class="text-xs text-gray-400">需先在「邮件 SMTP」中配置发信服务</div>
          </div>
          <input v-model="form.email_verify_enabled" type="checkbox" class="h-4 w-4 accent-primary-600" />
        </label>

        <label class="flex cursor-pointer items-center justify-between rounded-xl border border-gray-100 p-3.5 transition-colors hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/40">
          <div>
            <div class="text-sm font-medium text-gray-900 dark:text-white">强制注册邀请码</div>
            <div class="text-xs text-gray-400">开启后必须填写有效的 invitation 类型邀请码才可注册</div>
          </div>
          <input v-model="form.invitation_code_enabled" type="checkbox" class="h-4 w-4 accent-primary-600" />
        </label>

        <label class="flex cursor-pointer items-center justify-between rounded-xl border border-gray-100 p-3.5 transition-colors hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/40">
          <div>
            <div class="text-sm font-medium text-gray-900 dark:text-white">启用注册优惠码</div>
            <div class="text-xs text-gray-400">注册时填写优惠码可自动获赠初始余额</div>
          </div>
          <input v-model="form.promo_code_enabled" type="checkbox" class="h-4 w-4 accent-primary-600" />
        </label>

        <label class="flex cursor-pointer items-center justify-between rounded-xl border border-gray-100 p-3.5 transition-colors hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/40">
          <div>
            <div class="text-sm font-medium text-gray-900 dark:text-white">启用自助找回密码</div>
            <div class="text-xs text-gray-400">允许用户通过注册邮箱验证码重设密码</div>
          </div>
          <input v-model="form.password_reset_enabled" type="checkbox" class="h-4 w-4 accent-primary-600" />
        </label>
      </section>

      <section class="card space-y-5 p-6">
        <div class="border-b border-gray-100 pb-3 dark:border-dark-800">
          <h2 class="text-sm font-semibold text-gray-900 dark:text-white">域名白名单与人机防护</h2>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">限制可注册邮箱后缀，并按需接入 Cloudflare Turnstile</p>
        </div>

        <div>
          <label class="input-label">允许注册的邮箱后缀白名单（逗号或换行分隔，留空不限制）</label>
          <textarea
            v-model="suffixWhitelistText"
            rows="3"
            placeholder="例如：example.com, company.org"
            class="input font-mono text-xs"
          />
        </div>

        <div class="space-y-4 border-t border-gray-100 pt-4 dark:border-dark-800">
          <label class="flex cursor-pointer items-center justify-between rounded-xl border border-gray-100 p-3.5 dark:border-dark-800">
            <div>
              <div class="text-sm font-medium text-gray-900 dark:text-white">Cloudflare Turnstile 人机验证</div>
              <div class="text-xs text-gray-400">作用于登录、注册、发送验证码与找回密码接口</div>
            </div>
            <input v-model="form.turnstile_enabled" type="checkbox" class="h-4 w-4 accent-primary-600" />
          </label>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label class="input-label">Turnstile Site Key</label>
              <input v-model.trim="form.turnstile_site_key" type="text" class="input font-mono text-xs" />
            </div>
            <div>
              <label class="input-label">
                Turnstile Secret Key
                <span v-if="form.turnstile_secret_configured" class="text-emerald-600">(已配置，留空保持不变)</span>
              </label>
              <input v-model.trim="form.turnstile_secret_key" type="password" placeholder="留空不修改" class="input font-mono text-xs" />
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Quota & Pricing Tab: full-width 2-column cards -->
    <div v-else-if="tab === 'pricing'" class="space-y-5">
      <div class="rounded-2xl border border-primary-200/70 bg-primary-50/60 px-5 py-3.5 text-xs leading-relaxed text-primary-900 dark:border-primary-500/20 dark:bg-primary-500/10 dark:text-primary-200">
        默认单价为 0 时处于内部/团队免计费统计模式（记录全部 Token 与请求明细，不因余额拦截）；配置非零单价后立即对 standard 分组普通用户启用余额扣费与零余额拦截（管理员免拦截）。
      </div>

      <div class="grid grid-cols-1 items-stretch gap-6 xl:grid-cols-2">
        <section class="card space-y-4 p-6">
          <div class="border-b border-gray-100 pb-3 dark:border-dark-800">
            <h2 class="text-sm font-semibold text-gray-900 dark:text-white">新用户默认配额</h2>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">新注册或新创建用户的默认初始余额与并发槽位</p>
          </div>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label class="input-label">新用户默认初始余额 (USD)</label>
              <input v-model.number="form.default_balance" type="number" step="0.01" min="0" class="input num font-mono" />
            </div>
            <div>
              <label class="input-label">新用户默认并发数</label>
              <input v-model.number="form.default_concurrency" type="number" min="1" class="input num font-mono" />
            </div>
          </div>
        </section>

        <section class="card space-y-4 p-6">
          <div class="border-b border-gray-100 pb-3 dark:border-dark-800">
            <h2 class="text-sm font-semibold text-gray-900 dark:text-white">网关模型与生图单价</h2>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">最终费用会自动乘以请求所属分组的费率倍率</p>
          </div>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
            <div>
              <label class="input-label">输入单价 (USD / 1M tok)</label>
              <input v-model.number="form.default_input_price_per_1m" type="number" step="0.01" min="0" class="input num font-mono" />
            </div>
            <div>
              <label class="input-label">输出单价 (USD / 1M tok)</label>
              <input v-model.number="form.default_output_price_per_1m" type="number" step="0.01" min="0" class="input num font-mono" />
            </div>
            <div>
              <label class="input-label">生图单价 (USD / 张)</label>
              <input v-model.number="form.image_price_usd" type="number" step="0.001" min="0" class="input num font-mono" />
            </div>
          </div>
        </section>
      </div>
    </div>

    <!-- SMTP Tab: full-width 3-column layout (2 cols config + 1 col test card) -->
    <div v-else-if="tab === 'smtp'" class="grid grid-cols-1 items-start gap-6 xl:grid-cols-3">
      <section class="card space-y-4 p-6 xl:col-span-2">
        <div class="border-b border-gray-100 pb-3 dark:border-dark-800">
          <h2 class="text-sm font-semibold text-gray-900 dark:text-white">SMTP 邮件服务器配置</h2>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">用于发送注册邮箱验证码与密码重置邮件</p>
        </div>

        <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div class="sm:col-span-2">
            <label class="input-label">SMTP 主机</label>
            <input v-model.trim="form.smtp_host" type="text" placeholder="smtp.example.com" class="input font-mono" />
          </div>
          <div>
            <label class="input-label">端口</label>
            <input v-model.number="form.smtp_port" type="number" class="input num font-mono" />
          </div>
        </div>
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label class="input-label">SMTP 用户名</label>
            <input v-model.trim="form.smtp_username" type="text" class="input" />
          </div>
          <div>
            <label class="input-label">
              SMTP 密码
              <span v-if="form.smtp_password_configured" class="text-emerald-600">(已配置，留空不修改)</span>
            </label>
            <input v-model="form.smtp_password" type="password" placeholder="留空保持不变" class="input" />
          </div>
        </div>
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label class="input-label">发件人邮箱</label>
            <input v-model.trim="form.smtp_from_email" type="email" class="input" />
          </div>
          <div>
            <label class="input-label">发件人名称</label>
            <input v-model.trim="form.smtp_from_name" type="text" class="input" />
          </div>
        </div>
        <label class="inline-flex cursor-pointer items-center gap-2 text-xs text-gray-700 dark:text-dark-200">
          <input v-model="form.smtp_use_tls" type="checkbox" class="h-4 w-4 accent-primary-600" />
          <span>启用 TLS / STARTTLS 加密传输</span>
        </label>
      </section>

      <section class="card space-y-4 p-6">
        <div class="border-b border-gray-100 pb-3 dark:border-dark-800">
          <h2 class="text-sm font-semibold text-gray-900 dark:text-white">连通性发信测试</h2>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">发送一封测试邮件以验证 SMTP 凭据与 TLS 握手</p>
        </div>
        <div>
          <label class="input-label">测试收件人邮箱</label>
          <input v-model.trim="testEmail" type="email" placeholder="you@example.com" class="input" />
        </div>
        <div class="flex justify-end pt-1">
          <button type="button" class="btn-secondary btn-sm" :disabled="testingSMTP" @click="sendTestEmail">
            <Icon name="mail" size="xs" /> {{ testingSMTP ? '发送中...' : '发送测试邮件' }}
          </button>
        </div>
      </section>
    </div>

    <!-- Platforms Tab -->
    <div v-else class="grid grid-cols-1 gap-5 lg:grid-cols-2">
      <div v-for="p in platforms" :key="p.kind" class="card flex flex-col justify-between p-6">
        <div>
          <div class="flex items-center justify-between">
            <div class="flex items-center gap-2">
              <span class="text-base font-bold text-gray-900 dark:text-white">{{ p.display_name }}</span>
              <span class="rounded bg-gray-100 px-2 py-0.5 font-mono text-xs text-gray-600 dark:bg-dark-800 dark:text-dark-300">
                {{ p.kind }}
              </span>
            </div>
            <StatusBadge status="active" text="已启用" />
          </div>
          <p class="mt-3 text-xs leading-relaxed text-gray-500 dark:text-dark-400">{{ p.description }}</p>
        </div>
        <div class="mt-4 border-t border-gray-100 pt-3 font-mono text-[11px] text-gray-400 dark:border-dark-800">
          规范协议：CLIProxyAPI 双向转换层 → 标准 OpenAI Responses API (`openai-response`)
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import { adminApi } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import { useToastStore } from '@/stores/toast'
import type { PlatformDescriptor, SystemSettings } from '@/types/api'

type TabKey = 'site' | 'security' | 'pricing' | 'smtp' | 'platforms'

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const toast = useToastStore()

const tabs: { key: TabKey; label: string }[] = [
  { key: 'site', label: '基本站点信息' },
  { key: 'security', label: '注册与安全' },
  { key: 'pricing', label: '默认配额与单价' },
  { key: 'smtp', label: '邮件 SMTP' },
  { key: 'platforms', label: '已启用平台' },
]

function normalizeTab(raw: unknown): TabKey {
  const s = typeof raw === 'string' ? raw : ''
  return tabs.some((t) => t.key === s) ? (s as TabKey) : 'site'
}

const tab = ref<TabKey>(normalizeTab(route.query.tab))

function switchTab(next: TabKey) {
  tab.value = next
  void router.replace({ query: { ...route.query, tab: next } })
}

watch(
  () => route.query.tab,
  (val) => {
    tab.value = normalizeTab(val)
  },
)

const saving = ref(false)
const testingSMTP = ref(false)
const testEmail = ref('')
const suffixWhitelistText = ref('')
const platforms = ref<PlatformDescriptor[]>([])

const form = reactive<Partial<SystemSettings>>({
  site_name: 'Chat2API',
  site_subtitle: '',
  site_logo: '',
  api_base_url: '',
  contact_info: '',
  doc_url: '',
  registration_enabled: false,
  email_verify_enabled: false,
  invitation_code_enabled: false,
  promo_code_enabled: false,
  password_reset_enabled: false,
  turnstile_enabled: false,
  turnstile_site_key: '',
  turnstile_secret_key: '',
  default_balance: 0,
  default_concurrency: 5,
  default_input_price_per_1m: 0,
  default_output_price_per_1m: 0,
  image_price_usd: 0,
  smtp_host: '',
  smtp_port: 587,
  smtp_username: '',
  smtp_password: '',
  smtp_from_email: '',
  smtp_from_name: 'Chat2API',
  smtp_use_tls: true,
})

async function load() {
  const [cfg, plats] = await Promise.all([adminApi.getSettings(), adminApi.getPlatforms()])
  Object.assign(form, cfg)
  suffixWhitelistText.value = (cfg.registration_email_suffix_whitelist || []).join(', ')
  platforms.value = plats.filter((item) => item.enabled)
}

async function save() {
  saving.value = true
  try {
    const whitelist = suffixWhitelistText.value
      .split(/[\n,]/)
      .map((s) => s.trim())
      .filter(Boolean)
    const updated = await adminApi.updateSettings({
      ...form,
      registration_email_suffix_whitelist: whitelist,
    })
    Object.assign(form, updated)
    await appStore.fetchPublicSettings(true)
    toast.success('系统设置已保存')
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function sendTestEmail() {
  if (!testEmail.value) {
    toast.warning('请输入测试收件邮箱')
    return
  }
  testingSMTP.value = true
  try {
    await adminApi.testSMTP({
      to: testEmail.value,
      smtp_host: form.smtp_host,
      smtp_port: form.smtp_port,
      smtp_username: form.smtp_username,
      smtp_password: form.smtp_password,
      smtp_from_email: form.smtp_from_email,
      smtp_from_name: form.smtp_from_name,
      smtp_use_tls: form.smtp_use_tls,
    })
    toast.success(`测试邮件已发送至 ${testEmail.value}`)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '发送失败')
  } finally {
    testingSMTP.value = false
  }
}

onMounted(() => void load())
</script>
