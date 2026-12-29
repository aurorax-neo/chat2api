<template>
  <aside
    data-slot="admin-sidebar"
    class="sidebar-surface sticky top-0 hidden h-dvh flex-col overflow-hidden lg:flex"
  >
    <!-- 1. Brand & Unique Version Pill -->
    <div
      class="flex h-14 shrink-0 items-center border-b border-border/80 px-3"
      :class="collapsed ? 'justify-center' : 'justify-between gap-2'"
    >
      <RouterLink
        :to="authStore.isAdmin ? '/admin/dashboard' : '/dashboard'"
        draggable="false"
        class="focus-inset flex min-w-0 items-center gap-2.5 rounded-control py-1 pr-1"
        @click="blurOnClick"
      >
        <img
          :src="appStore.safeLogoUrl"
          alt="Logo"
          class="h-8 w-8 shrink-0 rounded-lg border border-border/70 bg-card object-contain p-0.5 shadow-sm"
          @error="appStore.onLogoError"
        />
        <div v-if="!collapsed" class="min-w-0">
          <div class="truncate text-[14px] font-semibold tracking-tight text-foreground">
            {{ appStore.publicSettings.site_name || 'Chat2API' }}
          </div>
          <div class="truncate text-[11px] text-muted-foreground">
            {{ authStore.isAdmin ? 'Admin Studio' : 'User Workspace' }}
          </div>
        </div>
      </RouterLink>

      <button
        v-if="!collapsed"
        type="button"
        class="num shrink-0 rounded-full border border-border bg-muted/70 px-2 py-0.5 text-[11px] font-medium text-muted-foreground transition-colors hover:border-ring/50 hover:text-foreground"
        title="查看系统与网关信息"
        @click="appStore.versionModalOpen = true"
      >
        {{ appStore.publicSettings.version || 'v2.0' }}
      </button>
    </div>

    <!-- 2. Quick Command Search & Collapse Toggle -->
    <div class="shrink-0 border-b border-border/70 px-2.5 py-2.5">
      <div v-if="!collapsed" class="flex items-center gap-1.5">
        <button
          type="button"
          class="focus-inset flex h-9 min-w-0 flex-1 items-center justify-between gap-2 rounded-control border border-border bg-card/85 px-2.5 text-xs text-muted-foreground transition-colors hover:border-ring/50 hover:text-foreground"
          @click="appStore.commandPaletteOpen = true"
        >
          <span class="flex min-w-0 items-center gap-2 truncate">
            <Icon name="search" size="xs" />
            <span class="truncate">搜索页面或命令...</span>
          </span>
          <kbd class="shrink-0 rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
            ⌘K
          </kbd>
        </button>
        <button
          type="button"
          class="btn-ghost h-9 w-9 shrink-0 rounded-control p-0"
          title="收起侧栏"
          aria-label="收起侧栏"
          @click="appStore.toggleSidebar()"
        >
          <Icon name="panelLeftClose" size="sm" />
        </button>
      </div>

      <div v-else class="flex flex-col items-center gap-1.5">
        <button
          type="button"
          class="btn-ghost h-9 w-9 rounded-control p-0"
          title="命令面板 (⌘K)"
          aria-label="命令面板"
          @click="appStore.commandPaletteOpen = true"
        >
          <Icon name="search" size="sm" />
        </button>
        <button
          type="button"
          class="btn-ghost h-9 w-9 rounded-control p-0"
          title="展开侧栏"
          aria-label="展开侧栏"
          @click="appStore.toggleSidebar()"
        >
          <Icon name="panelLeftOpen" size="sm" />
        </button>
      </div>
    </div>

    <!-- 3. Grouped Navigation -->
    <nav class="flex-1 space-y-4 overflow-y-auto px-2.5 py-3 [overscroll-behavior-y:contain]">
      <div v-for="(group, gIdx) in navGroups" :key="group.title">
        <div
          v-if="!collapsed"
          class="mb-1.5 px-2.5 text-[11px] font-medium tracking-wider text-muted-foreground/80"
        >
          {{ group.title }}
        </div>
        <div v-else-if="gIdx > 0" class="mx-2 mb-2 border-t border-border/70" />

        <div class="space-y-0.5">
          <RouterLink
            v-for="item in group.items"
            :key="item.to"
            :to="item.to"
            draggable="false"
            class="sidebar-link"
            :class="[
              isActive(item.to) ? 'sidebar-link-active' : '',
              collapsed ? 'justify-center px-0' : '',
            ]"
            :title="collapsed ? item.label : ''"
            @click="blurOnClick"
          >
            <Icon :name="item.icon" size="sm" :class="isActive(item.to) ? 'text-primary' : ''" />
            <span v-if="!collapsed" class="truncate">{{ item.label }}</span>
          </RouterLink>
        </div>
      </div>
    </nav>

    <!-- 4. Bottom User Profile & Theme / Logout Controls -->
    <div class="shrink-0 border-t border-border/80 p-2.5">
      <div v-if="!collapsed" class="space-y-2">
        <RouterLink
          to="/profile"
          draggable="false"
          class="focus-inset flex items-center gap-2.5 rounded-control px-2 py-1.5 transition-colors hover:bg-muted/80"
          @click="blurOnClick"
        >
          <div class="relative flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-primary/15 text-xs font-semibold text-primary">
            {{ userInitial }}
            <span class="absolute -bottom-0.5 -right-0.5 h-2.5 w-2.5 rounded-full border-2 border-sidebar bg-emerald-500" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="truncate text-xs font-medium text-foreground">
              {{ authStore.user?.username || authStore.user?.email }}
            </div>
            <div class="num truncate text-[11px] text-muted-foreground">
              余额 {{ formatUSD(authStore.user?.balance) }}
            </div>
          </div>
        </RouterLink>

        <div class="flex items-center gap-1">
          <button
            type="button"
            class="btn-ghost h-8 flex-1 justify-center rounded-control px-2 text-xs"
            :title="appStore.dark ? '切换到浅色模式' : '切换到深色模式'"
            @click="appStore.toggleTheme()"
          >
            <Icon :name="appStore.dark ? 'sun' : 'moon'" size="xs" />
            <span>{{ appStore.dark ? '浅色' : '深色' }}</span>
          </button>
          <RouterLink
            to="/theme"
            draggable="false"
            class="btn-ghost h-8 w-8 shrink-0 rounded-control p-0"
            title="主题外观工坊"
            @click="blurOnClick"
          >
            <Icon name="palette" size="xs" />
          </RouterLink>
          <button
            type="button"
            class="btn-ghost h-8 w-8 shrink-0 rounded-control p-0 text-muted-foreground hover:text-destructive"
            title="退出登录"
            aria-label="退出登录"
            @click="confirmLogout = true"
          >
            <Icon name="logout" size="xs" />
          </button>
        </div>
      </div>

      <div v-else class="flex flex-col items-center gap-1.5">
        <button
          type="button"
          class="btn-ghost h-9 w-9 rounded-control p-0"
          :title="appStore.dark ? '切换到浅色模式' : '切换到深色模式'"
          @click="appStore.toggleTheme()"
        >
          <Icon :name="appStore.dark ? 'sun' : 'moon'" size="sm" />
        </button>
        <RouterLink
          to="/profile"
          draggable="false"
          class="focus-inset flex h-8 w-8 items-center justify-center rounded-full bg-primary/15 text-xs font-semibold text-primary"
          :title="`${authStore.user?.email || ''} · 余额 ${formatUSD(authStore.user?.balance)}`"
          @click="blurOnClick"
        >
          {{ userInitial }}
        </RouterLink>
        <button
          type="button"
          class="btn-ghost h-8 w-8 rounded-control p-0 text-muted-foreground hover:text-destructive"
          title="退出登录"
          aria-label="退出登录"
          @click="confirmLogout = true"
        >
          <Icon name="logout" size="xs" />
        </button>
      </div>
    </div>

    <ConfirmDialog
      :show="confirmLogout"
      title="退出登录"
      message="确定要退出当前账号吗？退出后需要重新输入邮箱和密码登录。"
      confirm-text="退出登录"
      :danger="true"
      @cancel="confirmLogout = false"
      @confirm="doLogout"
    />
  </aside>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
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

const confirmLogout = ref(false)
const collapsed = computed(() => appStore.sidebarCollapsed)
const navGroups = computed(() => getNavGroups(authStore.isAdmin))
const userInitial = computed(() =>
  (authStore.user?.username || authStore.user?.email || 'U').slice(0, 1).toUpperCase(),
)

function isActive(path: string): boolean {
  return route.path === path || route.path.startsWith(`${path}/`)
}

function blurOnClick(e: MouseEvent) {
  if (e.currentTarget instanceof HTMLElement) {
    e.currentTarget.blur()
  }
}

async function doLogout() {
  confirmLogout.value = false
  await authStore.logout()
  await router.replace('/login')
}
</script>
