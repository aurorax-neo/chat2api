<template>
  <div class="space-y-5">
    <PageHeader
      title="系统设置"
      description="管理站点品牌、注册准入与安全校验、默认配额单价、SMTP 邮件与平台插件概览"
    >
      <template #title-adornment>
        <span
          v-if="dirtyCount > 0"
          class="num inline-flex items-center gap-1.5 rounded-full border border-amber-500/30 bg-amber-500/10 px-2.5 py-0.5 text-xs font-medium text-amber-700 dark:text-amber-300"
        >
          <span class="h-1.5 w-1.5 rounded-full bg-amber-500" />
          {{ dirtyCount }} 项未保存更改
        </span>
      </template>

      <template #actions>
        <template v-if="tab === 'platforms'">
          <RouterLink to="/admin/plugins" draggable="false" class="btn-primary h-9 px-3.5 text-xs">
            <Icon name="layers" size="xs" /> 前往平台插件中心
          </RouterLink>
        </template>
        <template v-else>
          <button type="button" class="btn-secondary h-9 px-3 text-xs" :disabled="saving" @click="load">
            <Icon name="refresh" size="xs" /> 重新加载
          </button>
          <button type="button" class="btn-primary h-9 px-3.5 text-xs" :disabled="saving" @click="save">
            {{ saving ? '保存中...' : '保存全部设置' }}
          </button>
        </template>
      </template>
    </PageHeader>

    <!-- Sticky single-row PageTabBar with URL ?tab= sync -->
    <div class="page-tab-bar sticky top-0 z-20">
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

    <!-- Site Tab -->
    <div v-if="tab === 'site'" class="grid grid-cols-1 items-start gap-5 xl:grid-cols-2">
      <section class="card space-y-4 p-6">
        <div class="flex items-start gap-3 border-b border-border pb-3.5">
          <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border bg-muted/60 text-foreground">
            <Icon name="sparkles" size="sm" />
          </span>
          <div>
            <h2 class="text-sm font-semibold text-foreground">站点品牌展示</h2>
            <p class="mt-0.5 text-xs text-muted-foreground">显示在登录页、浏览器标签页与控制台侧栏顶部</p>
          </div>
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
      </section>

      <section class="card space-y-4 p-6">
        <div class="flex items-start gap-3 border-b border-border pb-3.5">
          <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border bg-muted/60 text-foreground">
            <Icon name="globe" size="sm" />
          </span>
          <div>
            <h2 class="text-sm font-semibold text-foreground">对外网关与支持信息</h2>
            <p class="mt-0.5 text-xs text-muted-foreground">用于用户端 API Keys 页面生成快速接入示例与帮助入口</p>
          </div>
        </div>
        <div>
          <label class="input-label">对外 API Base URL</label>
          <input v-model.trim="form.api_base_url" type="text" placeholder="https://api.example.com（留空默认当前域名）" class="input font-mono text-xs" />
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
      </section>
    </div>

    <!-- Registration & Security Tab -->
    <div v-else-if="tab === 'security'" class="grid grid-cols-1 items-start gap-5 xl:grid-cols-2">
      <section class="card space-y-3 p-6">
        <div class="flex items-start gap-3 border-b border-border pb-3.5">
          <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border bg-muted/60 text-foreground">
            <Icon name="shieldCheck" size="sm" />
          </span>
          <div>
            <h2 class="text-sm font-semibold text-foreground">注册与账户准入开关</h2>
            <p class="mt-0.5 text-xs text-muted-foreground">控制公开注册、邀请码、优惠码与找回密码入口</p>
          </div>
        </div>

        <div class="flex items-center justify-between gap-4 rounded-control border border-border bg-muted/20 p-3.5">
          <div class="min-w-0">
            <div class="text-sm font-medium text-foreground">开放用户自助注册</div>
            <div class="text-xs text-muted-foreground">关闭时仅允许管理员后台创建账号（默认关闭）</div>
          </div>
          <UiSwitch :model-value="Boolean(form.registration_enabled)" @update:model-value="(v) => (form.registration_enabled = v)" />
        </div>

        <div class="flex items-center justify-between gap-4 rounded-control border border-border bg-muted/20 p-3.5">
          <div class="min-w-0">
            <div class="text-sm font-medium text-foreground">注册邮箱验证码</div>
            <div class="text-xs text-muted-foreground">需先在「邮件 SMTP」中配置发信服务</div>
          </div>
          <UiSwitch :model-value="Boolean(form.email_verify_enabled)" @update:model-value="(v) => (form.email_verify_enabled = v)" />
        </div>

        <div class="flex items-center justify-between gap-4 rounded-control border border-border bg-muted/20 p-3.5">
          <div class="min-w-0">
            <div class="text-sm font-medium text-foreground">强制注册邀请码</div>
            <div class="text-xs text-muted-foreground">开启后必须填写有效的 invitation 类型邀请码才可注册</div>
          </div>
          <UiSwitch :model-value="Boolean(form.invitation_code_enabled)" @update:model-value="(v) => (form.invitation_code_enabled = v)" />
        </div>

        <div class="flex items-center justify-between gap-4 rounded-control border border-border bg-muted/20 p-3.5">
          <div class="min-w-0">
            <div class="text-sm font-medium text-foreground">启用注册优惠码</div>
            <div class="text-xs text-muted-foreground">注册时填写优惠码可自动获赠初始余额</div>
          </div>
          <UiSwitch :model-value="Boolean(form.promo_code_enabled)" @update:model-value="(v) => (form.promo_code_enabled = v)" />
        </div>

        <div class="flex items-center justify-between gap-4 rounded-control border border-border bg-muted/20 p-3.5">
          <div class="min-w-0">
            <div class="text-sm font-medium text-foreground">启用自助找回密码</div>
            <div class="text-xs text-muted-foreground">允许用户通过注册邮箱验证码重设密码</div>
          </div>
          <UiSwitch :model-value="Boolean(form.password_reset_enabled)" @update:model-value="(v) => (form.password_reset_enabled = v)" />
        </div>
      </section>

      <section class="card space-y-5 p-6">
        <div class="flex items-start gap-3 border-b border-border pb-3.5">
          <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border bg-muted/60 text-foreground">
            <Icon name="lock" size="sm" />
          </span>
          <div>
            <h2 class="text-sm font-semibold text-foreground">域名白名单与人机防护</h2>
            <p class="mt-0.5 text-xs text-muted-foreground">限制可注册邮箱后缀，并按需接入 Cloudflare Turnstile</p>
          </div>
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

        <div class="space-y-4 border-t border-border pt-4">
          <div class="flex items-center justify-between gap-4 rounded-control border border-border bg-muted/20 p-3.5">
            <div class="min-w-0">
              <div class="text-sm font-medium text-foreground">Cloudflare Turnstile 人机验证</div>
              <div class="text-xs text-muted-foreground">作用于登录、注册、发送验证码与找回密码接口</div>
            </div>
            <UiSwitch :model-value="Boolean(form.turnstile_enabled)" @update:model-value="(v) => (form.turnstile_enabled = v)" />
          </div>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label class="input-label">Turnstile Site Key</label>
              <input v-model.trim="form.turnstile_site_key" type="text" class="input font-mono text-xs" />
            </div>
            <div>
              <label class="input-label">
                Turnstile Secret Key
                <span v-if="form.turnstile_secret_configured" class="text-emerald-600 dark:text-emerald-400">(已配置，留空不修改)</span>
              </label>
              <input v-model.trim="form.turnstile_secret_key" type="password" placeholder="留空不修改" class="input font-mono text-xs" />
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Quota & Pricing Tab -->
    <div v-else-if="tab === 'pricing'" class="space-y-5">
      <div class="rounded-card border border-primary/25 bg-accent/60 px-5 py-3.5 text-xs leading-relaxed text-foreground">
        默认单价为 0 时处于内部/团队免计费统计模式（记录全部 Token 与请求明细，不因余额拦截）；配置非零单价后立即对 standard 分组普通用户启用余额扣费与零余额拦截（管理员免拦截）。
      </div>

      <div class="grid grid-cols-1 items-start gap-5 xl:grid-cols-2">
        <section class="card space-y-4 p-6">
          <div class="flex items-start gap-3 border-b border-border pb-3.5">
            <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border bg-muted/60 text-foreground">
              <Icon name="users" size="sm" />
            </span>
            <div>
              <h2 class="text-sm font-semibold text-foreground">新用户默认配额</h2>
              <p class="mt-0.5 text-xs text-muted-foreground">新注册或新创建用户的默认初始余额与并发槽位</p>
            </div>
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
          <div class="flex items-start gap-3 border-b border-border pb-3.5">
            <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border bg-muted/60 text-foreground">
              <Icon name="sliders" size="sm" />
            </span>
            <div>
              <h2 class="text-sm font-semibold text-foreground">网关模型与生图单价</h2>
              <p class="mt-0.5 text-xs text-muted-foreground">最终费用会自动乘以请求所属分组的费率倍率</p>
            </div>
          </div>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
            <div>
              <label class="input-label">输入单价 (USD / 1M)</label>
              <input v-model.number="form.default_input_price_per_1m" type="number" step="0.01" min="0" class="input num font-mono" />
            </div>
            <div>
              <label class="input-label">输出单价 (USD / 1M)</label>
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

    <!-- SMTP Tab -->
    <div v-else-if="tab === 'smtp'" class="grid grid-cols-1 items-start gap-5 xl:grid-cols-3">
      <section class="card space-y-4 p-6 xl:col-span-2">
        <div class="flex items-start gap-3 border-b border-border pb-3.5">
          <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border bg-muted/60 text-foreground">
            <Icon name="mail" size="sm" />
          </span>
          <div>
            <h2 class="text-sm font-semibold text-foreground">SMTP 邮件服务器配置</h2>
            <p class="mt-0.5 text-xs text-muted-foreground">用于发送注册邮箱验证码与密码重置邮件</p>
          </div>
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
              <span v-if="form.smtp_password_configured" class="text-emerald-600 dark:text-emerald-400">(已配置，留空不修改)</span>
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
        <div class="pt-1">
          <UiSwitch
            :model-value="Boolean(form.smtp_use_tls)"
            label="启用 TLS / STARTTLS 加密传输"
            @update:model-value="(v) => (form.smtp_use_tls = v)"
          />
        </div>
      </section>

      <section class="card space-y-4 p-6">
        <div class="flex items-start gap-3 border-b border-border pb-3.5">
          <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border bg-muted/60 text-foreground">
            <Icon name="bolt" size="sm" />
          </span>
          <div>
            <h2 class="text-sm font-semibold text-foreground">连通性发信测试</h2>
            <p class="mt-0.5 text-xs text-muted-foreground">发送测试邮件以验证 SMTP 凭据与 TLS 握手</p>
          </div>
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

    <!-- Platforms Plugin Overview Tab -->
    <div v-else class="space-y-4">
      <div class="card flex flex-col justify-between gap-4 p-5 sm:flex-row sm:items-center">
        <div class="space-y-1">
          <div class="flex items-center gap-2 text-sm font-semibold text-foreground">
            <Icon name="layers" size="sm" class="text-primary" />
            <span>CLIProxyAPI 插件化上游平台架构</span>
          </div>
          <p class="text-xs leading-relaxed text-muted-foreground">
            新增 OpenAI / Claude / Gemini 或私有中转站无需修改核心代码，前往「平台插件中心」上传 <code class="font-mono">.zip</code> 插件包、配置 CPA 商店索引或接入远程 HTTP 插件即可即插即用。
          </p>
        </div>
        <RouterLink to="/admin/plugins" draggable="false" class="btn-primary btn-sm shrink-0">
          <Icon name="layers" size="xs" /> 管理平台插件
        </RouterLink>
      </div>

      <div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <div v-for="p in platforms" :key="p.kind" class="card flex flex-col justify-between p-6">
          <div>
            <div class="flex items-center justify-between gap-2">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-base font-semibold text-foreground">{{ p.display_name }}</span>
                <span class="rounded border border-border bg-muted px-2 py-0.5 font-mono text-xs text-muted-foreground">
                  {{ p.kind }}
                </span>
                <span class="num rounded border border-border/80 bg-muted/50 px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                  {{ p.built_in ? '内置引擎' : `插件 v${p.version || '1.0.0'}` }}
                </span>
              </div>
              <StatusBadge status="active" text="运行中" />
            </div>
            <p class="mt-3 text-xs leading-relaxed text-muted-foreground">{{ p.description }}</p>
          </div>
          <div class="mt-4 border-t border-border pt-3 font-mono text-[11px] text-muted-foreground">
            规范协议：CLIProxyAPI 双向转换层 → 标准 OpenAI Responses API (`openai-response`)
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { adminApi } from '@/api/admin'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
import UiSwitch from '@/components/ui/UiSwitch.vue'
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
  { key: 'platforms', label: '平台插件概览' },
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

const savedSnapshot = ref<Record<string, unknown>>({})

const TRACKED_KEYS: Array<keyof SystemSettings> = [
  'site_name',
  'site_subtitle',
  'site_logo',
  'api_base_url',
  'contact_info',
  'doc_url',
  'registration_enabled',
  'email_verify_enabled',
  'invitation_code_enabled',
  'promo_code_enabled',
  'password_reset_enabled',
  'turnstile_enabled',
  'turnstile_site_key',
  'turnstile_secret_key',
  'default_balance',
  'default_concurrency',
  'default_input_price_per_1m',
  'default_output_price_per_1m',
  'image_price_usd',
  'smtp_host',
  'smtp_port',
  'smtp_username',
  'smtp_password',
  'smtp_from_email',
  'smtp_from_name',
  'smtp_use_tls',
]

function captureSnapshot() {
  const snap: Record<string, unknown> = { __whitelist: suffixWhitelistText.value }
  for (const k of TRACKED_KEYS) {
    snap[k] = form[k]
  }
  savedSnapshot.value = snap
}

const dirtyCount = computed(() => {
  if (!('__whitelist' in savedSnapshot.value)) return 0
  let count = 0
  if (savedSnapshot.value.__whitelist !== suffixWhitelistText.value) count++
  for (const k of TRACKED_KEYS) {
    if (savedSnapshot.value[k] !== form[k]) count++
  }
  return count
})

async function load() {
  try {
    const [cfg, plats] = await Promise.all([adminApi.getSettings(), adminApi.getPlatforms()])
    Object.assign(form, cfg)
    form.smtp_password = ''
    form.turnstile_secret_key = ''
    suffixWhitelistText.value = (cfg.registration_email_suffix_whitelist || []).join(', ')
    platforms.value = plats.filter((item) => item.enabled)
    captureSnapshot()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载设置失败')
  }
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
      default_balance: Math.max(0, Number(form.default_balance) || 0),
      default_concurrency: Math.max(1, Math.trunc(Number(form.default_concurrency) || 5)),
      default_input_price_per_1m: Math.max(0, Number(form.default_input_price_per_1m) || 0),
      default_output_price_per_1m: Math.max(0, Number(form.default_output_price_per_1m) || 0),
      image_price_usd: Math.max(0, Number(form.image_price_usd) || 0),
      smtp_port: Math.min(65535, Math.max(1, Math.trunc(Number(form.smtp_port) || 587))),
      registration_email_suffix_whitelist: whitelist,
    })
    Object.assign(form, updated)
    form.smtp_password = ''
    form.turnstile_secret_key = ''
    captureSnapshot()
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
