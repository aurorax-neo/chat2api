<template>
  <!-- Mobile Floating Top Bar -->
  <header class="sticky top-0 z-30 bg-background/90 px-3 pb-1 pt-[max(0.625rem,env(safe-area-inset-top))] lg:hidden">
    <div class="flex h-12 items-center justify-between gap-2 rounded-card border border-border bg-card px-3 shadow-card">
      <div class="flex min-w-0 items-center gap-2">
        <img
          :src="appStore.safeLogoUrl"
          alt="Logo"
          class="h-7 w-7 shrink-0 rounded-md border border-border/70 bg-background object-contain p-0.5"
          @error="appStore.onLogoError"
        />
        <span class="truncate text-sm font-semibold text-foreground">
          {{ pageTitle }}
        </span>
      </div>
      <div class="flex shrink-0 items-center gap-1">
        <button
          type="button"
          class="btn-ghost h-8 w-8 rounded-control p-0"
          aria-label="打开命令面板"
          @click="appStore.commandPaletteOpen = true"
        >
          <Icon name="search" size="sm" />
        </button>
        <button
          type="button"
          class="btn-ghost h-8 w-8 rounded-control p-0"
          :aria-label="appStore.dark ? '切换到浅色模式' : '切换到深色模式'"
          @click="appStore.toggleTheme()"
        >
          <Icon :name="appStore.dark ? 'sun' : 'moon'" size="sm" />
        </button>
      </div>
    </div>
  </header>

  <!-- Mobile Floating Bottom Navigation Bar -->
  <nav
    aria-label="移动端主导航"
    class="fixed inset-x-0 bottom-0 z-30 border-t border-border bg-card px-2 pb-[max(0.5rem,env(safe-area-inset-bottom))] pt-1.5 shadow-raised lg:hidden"
  >
    <div class="mx-auto grid max-w-lg grid-cols-5 gap-1">
      <RouterLink
        v-for="tab in primaryTabs"
        :key="tab.to"
        :to="tab.to"
        draggable="false"
        class="flex flex-col items-center justify-center gap-0.5 rounded-control py-1 text-[11px] font-medium transition-colors"
        :class="isActive(tab.to) ? 'bg-accent text-primary' : 'text-muted-foreground hover:text-foreground'"
        @click="blurOnClick"
      >
        <Icon :name="tab.icon" size="sm" />
        <span class="truncate">{{ tab.shortLabel }}</span>
      </RouterLink>

      <button
        type="button"
        aria-label="打开全部导航菜单"
        class="flex flex-col items-center justify-center gap-0.5 rounded-control py-1 text-[11px] font-medium text-muted-foreground transition-colors hover:text-foreground"
        @click="moreModalOpen = true"
      >
        <Icon name="moreHorizontal" size="sm" />
        <span>更多</span>
      </button>
    </div>
  </nav>

  <!-- Centered Navigation Menu Modal (replaces any side drawer) -->
  <BaseModal :show="moreModalOpen" title="全部导航与账户" width="md" :close-on-backdrop="true" @close="moreModalOpen = false">
    <div class="space-y-5">
      <div class="flex items-center justify-between gap-3 rounded-card border border-border bg-muted/40 p-3">
        <div class="min-w-0">
          <div class="truncate text-sm font-semibold text-foreground">
            {{ authStore.user?.username || authStore.user?.email }}
          </div>
          <div class="num mt-0.5 text-xs text-muted-foreground">
            余额 {{ formatUSD(authStore.user?.balance) }} · {{ appStore.publicSettings.version || 'v2.0' }}
          </div>
        </div>
        <div class="flex shrink-0 items-center gap-1.5">
          <button
            type="button"
            class="btn-secondary btn-sm"
            @click="openVersionFromMore"
          >
            版本信息
          </button>
          <button
            type="button"
            class="btn-danger-soft btn-sm"
            @click="requestLogoutFromMore"
          >
            退出
          </button>
        </div>
      </div>

      <div v-for="group in navGroups" :key="group.title" class="space-y-2">
        <div class="text-xs font-medium text-muted-foreground">{{ group.title }}</div>
        <div class="grid grid-cols-2 gap-2">
          <RouterLink
            v-for="item in group.items"
            :key="item.to"
            :to="item.to"
            draggable="false"
            class="flex items-center gap-2 rounded-control border px-3 py-2.5 text-sm font-medium transition-colors"
            :class="
              isActive(item.to)
                ? 'border-primary/40 bg-accent text-foreground'
                : 'border-border bg-card text-muted-foreground hover:bg-muted/60 hover:text-foreground'
            "
            @click="moreModalOpen = false"
          >
            <Icon :name="item.icon" size="sm" :class="isActive(item.to) ? 'text-primary' : ''" />
            <span class="truncate">{{ item.label }}</span>
          </RouterLink>
        </div>
      </div>
    </div>
  </BaseModal>

  <ConfirmDialog
    :show="confirmLogout"
    title="退出登录"
    message="确定要退出当前账号吗？"
    confirm-text="退出登录"
    :danger="true"
    @cancel="confirmLogout = false"
    @confirm="doLogout"
  />
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import BaseModal from '@/components/common/BaseModal.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { getNavGroups } from '@/lib/navItems'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { formatUSD } from '@/utils/format'

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()

const moreModalOpen = ref(false)
const confirmLogout = ref(false)

watch(
  () => route.fullPath,
  () => {
    moreModalOpen.value = false
  },
)

const pageTitle = computed(() => String(route.meta.title || appStore.publicSettings.site_name || 'Chat2API'))
const navGroups = computed(() => getNavGroups(authStore.isAdmin))

const primaryTabs = computed(() =>
  authStore.isAdmin
    ? [
        { to: '/admin/dashboard', shortLabel: '仪表盘', icon: 'dashboard' },
        { to: '/admin/accounts', shortLabel: '账号', icon: 'server' },
        { to: '/admin/api-keys', shortLabel: 'Keys', icon: 'key' },
        { to: '/admin/settings', shortLabel: '设置', icon: 'settings' },
      ]
    : [
        { to: '/dashboard', shortLabel: '仪表盘', icon: 'dashboard' },
        { to: '/keys', shortLabel: 'Keys', icon: 'key' },
        { to: '/usage', shortLabel: '用量', icon: 'activity' },
        { to: '/profile', shortLabel: '个人', icon: 'user' },
      ],
)

function isActive(path: string): boolean {
  return route.path === path || route.path.startsWith(`${path}/`)
}

function blurOnClick(e: MouseEvent) {
  if (e.currentTarget instanceof HTMLElement) {
    e.currentTarget.blur()
  }
}

function openVersionFromMore() {
  moreModalOpen.value = false
  appStore.versionModalOpen = true
}

function requestLogoutFromMore() {
  moreModalOpen.value = false
  confirmLogout.value = true
}

async function doLogout() {
  confirmLogout.value = false
  await authStore.logout()
  await router.replace('/login')
}
</script>
