<template>
  <div
    class="min-h-dvh bg-background text-foreground lg:grid lg:grid-cols-[var(--admin-layout-columns)] lg:transition-[grid-template-columns] lg:duration-[380ms] lg:ease-[cubic-bezier(0.32,0.72,0,1)]"
    :style="{ '--admin-layout-columns': appStore.sidebarCollapsed ? '64px minmax(0, 1fr)' : '264px minmax(0, 1fr)' }"
  >
    <AppSidebar />

    <div class="flex min-w-0 flex-col">
      <MobileNavBar />
      <main class="flex-1 overflow-x-clip px-4 py-4 pb-24 sm:px-6 lg:px-8 lg:py-7 lg:pb-8">
        <div class="mx-auto w-full max-w-[1920px]">
          <RouterView />
        </div>
      </main>
    </div>

    <CommandPalette />

    <!-- Unique Version & Gateway Info Modal -->
    <BaseModal
      :show="appStore.versionModalOpen"
      title="系统与网关信息"
      subtitle="当前站点运行版本与已启用上游平台"
      width="sm"
      :close-on-backdrop="true"
      @close="appStore.versionModalOpen = false"
    >
      <div class="space-y-4 text-sm">
        <div class="grid grid-cols-2 gap-3">
          <div class="rounded-control border border-border bg-muted/40 p-3">
            <div class="text-xs text-muted-foreground">站点名称</div>
            <div class="mt-1 truncate font-medium text-foreground">
              {{ appStore.publicSettings.site_name || 'Chat2API' }}
            </div>
          </div>
          <div class="rounded-control border border-border bg-muted/40 p-3">
            <div class="text-xs text-muted-foreground">服务版本</div>
            <div class="num mt-1 font-mono font-medium text-foreground">
              {{ appStore.publicSettings.version || 'v2.0' }}
            </div>
          </div>
        </div>

        <div class="rounded-control border border-border bg-muted/40 p-3">
          <div class="text-xs text-muted-foreground">上游平台引擎</div>
          <div class="mt-1.5 flex flex-wrap items-center gap-2">
            <StatusBadge status="active" text="ChatGPT (内置)" />
            <span class="text-xs text-muted-foreground">+ CPA 外部插件扩展 → 标准 Responses API</span>
          </div>
        </div>

        <div class="rounded-control border border-border bg-muted/40 p-3">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs text-muted-foreground">API Base URL (SDK)</span>
            <button type="button" class="btn-ghost btn-xs" @click="copyGatewayUrl">
              <Icon name="copy" size="xs" /> 复制
            </button>
          </div>
          <div class="mt-1 break-all font-mono text-xs text-foreground">
            {{ gatewayBaseUrl }}
          </div>
        </div>

        <div
          v-if="appStore.safeDocUrl || appStore.publicSettings.contact_info"
          class="space-y-1.5 rounded-control border border-border bg-muted/40 p-3 text-xs"
        >
          <div v-if="appStore.safeDocUrl" class="flex items-center justify-between gap-2">
            <span class="text-muted-foreground">接入文档</span>
            <a
              :href="appStore.safeDocUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="truncate font-medium text-primary hover:underline"
            >
              打开文档
            </a>
          </div>
          <div v-if="appStore.publicSettings.contact_info" class="flex items-center justify-between gap-2">
            <span class="text-muted-foreground">联系方式</span>
            <span class="truncate font-medium text-foreground">{{ appStore.publicSettings.contact_info }}</span>
          </div>
        </div>
      </div>

      <template #footer>
        <button type="button" class="btn-primary btn-sm" @click="appStore.versionModalOpen = false">
          知道了
        </button>
      </template>
    </BaseModal>
  </div>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue'
import { RouterView, useRoute } from 'vue-router'
import BaseModal from '@/components/common/BaseModal.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import AppSidebar from './AppSidebar.vue'
import CommandPalette from './CommandPalette.vue'
import MobileNavBar from './MobileNavBar.vue'
import { useAppStore } from '@/stores/app'
import { useToastStore } from '@/stores/toast'
import { copyToClipboard, resolveGatewayV1Base } from '@/utils/format'

const route = useRoute()
const appStore = useAppStore()
const toast = useToastStore()

watch(
  () => route.fullPath,
  () => {
    appStore.commandPaletteOpen = false
    appStore.versionModalOpen = false
  },
)

const gatewayBaseUrl = computed(() => resolveGatewayV1Base(appStore.publicSettings.api_base_url))

async function copyGatewayUrl() {
  const ok = await copyToClipboard(gatewayBaseUrl.value)
  if (ok) toast.success('已复制网关 Base URL')
  else toast.warning('复制失败，请手动复制')
}
</script>
