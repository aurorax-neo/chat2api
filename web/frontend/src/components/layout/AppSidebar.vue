<template>
  <!-- Mobile Backdrop -->
  <div
    v-if="appStore.mobileMenuOpen"
    class="fixed inset-0 z-40 bg-slate-950/50 backdrop-blur-sm lg:hidden"
    @click="appStore.mobileMenuOpen = false"
  />

  <aside
    class="sidebar fixed inset-y-0 left-0 z-50 flex flex-col transition-all duration-200 lg:static lg:translate-x-0"
    :class="[
      appStore.sidebarCollapsed ? 'w-[72px]' : 'w-64',
      appStore.mobileMenuOpen ? 'translate-x-0' : '-translate-x-full lg:translate-x-0',
    ]"
  >
    <!-- Brand -->
    <div class="flex h-16 items-center gap-3 border-b border-gray-100 px-4 dark:border-dark-800">
      <img
        :src="appStore.publicSettings.site_logo || '/logo.svg'"
        alt="Logo"
        class="h-9 w-9 shrink-0 rounded-xl object-contain shadow-sm"
      />
      <div v-if="!appStore.sidebarCollapsed" class="min-w-0 flex-1">
        <div class="truncate text-sm font-bold text-gray-900 dark:text-white">
          {{ appStore.publicSettings.site_name || 'Chat2API' }}
        </div>
        <div class="truncate text-[11px] text-primary-600 dark:text-primary-400">
          {{ authStore.isAdmin ? 'Admin Console' : 'User Portal' }}
        </div>
      </div>
    </div>

    <!-- Navigation -->
    <nav class="flex-1 space-y-5 overflow-y-auto px-3 py-4">
      <!-- Admin Section FIRST for admins (aligned 1:1 with sub2api) -->
      <div v-if="authStore.isAdmin">
        <div
          v-if="!appStore.sidebarCollapsed"
          class="mb-2 px-3 text-[11px] font-semibold uppercase tracking-wider text-gray-400 dark:text-dark-500"
        >
          系统管理
        </div>
        <div class="space-y-1">
          <RouterLink
            v-for="item in adminNav"
            :key="item.to"
            :to="item.to"
            class="sidebar-link"
            :class="{ 'sidebar-link-active': isActive(item.to), 'justify-center px-2': appStore.sidebarCollapsed }"
            :title="appStore.sidebarCollapsed ? item.label : ''"
            @click="appStore.mobileMenuOpen = false"
          >
            <Icon :name="item.icon" size="sm" />
            <span v-if="!appStore.sidebarCollapsed" class="truncate">{{ item.label }}</span>
          </RouterLink>
        </div>
      </div>

      <!-- Personal / User Section -->
      <div>
        <div
          v-if="!appStore.sidebarCollapsed"
          class="mb-2 px-3 text-[11px] font-semibold uppercase tracking-wider text-gray-400 dark:text-dark-500"
        >
          我的账户
        </div>
        <div class="space-y-1">
          <RouterLink
            v-for="item in userNav"
            :key="item.to"
            :to="item.to"
            class="sidebar-link"
            :class="{ 'sidebar-link-active': isActive(item.to), 'justify-center px-2': appStore.sidebarCollapsed }"
            :title="appStore.sidebarCollapsed ? item.label : ''"
            @click="appStore.mobileMenuOpen = false"
          >
            <Icon :name="item.icon" size="sm" />
            <span v-if="!appStore.sidebarCollapsed" class="truncate">{{ item.label }}</span>
          </RouterLink>
        </div>
      </div>
    </nav>

    <!-- Bottom Controls -->
    <div class="border-t border-gray-100 p-3 dark:border-dark-800">
      <div class="flex items-center gap-1.5" :class="appStore.sidebarCollapsed ? 'flex-col' : 'justify-between'">
        <button
          type="button"
          class="btn-ghost flex-1 justify-center rounded-xl px-2.5 py-2 text-xs"
          :title="appStore.dark ? '浅色模式' : '深色模式'"
          @click="appStore.toggleTheme()"
        >
          <Icon :name="appStore.dark ? 'sun' : 'moon'" size="sm" />
          <span v-if="!appStore.sidebarCollapsed">{{ appStore.dark ? '浅色' : '深色' }}</span>
        </button>
        <button
          type="button"
          class="btn-ghost hidden rounded-xl p-2 lg:inline-flex"
          :title="appStore.sidebarCollapsed ? '展开侧栏' : '收起侧栏'"
          @click="appStore.toggleSidebar()"
        >
          <Icon :name="appStore.sidebarCollapsed ? 'chevronRight' : 'chevronLeft'" size="sm" />
        </button>
      </div>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { RouterLink, useRoute } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'

const route = useRoute()
const appStore = useAppStore()
const authStore = useAuthStore()

const adminNav = [
  { to: '/admin/dashboard', label: '管理仪表盘', icon: 'dashboard' },
  { to: '/admin/users', label: '用户管理', icon: 'users' },
  { to: '/admin/groups', label: '账号分组', icon: 'groups' },
  { to: '/admin/accounts', label: '上游账号', icon: 'server' },
  { to: '/admin/proxies', label: '代理管理', icon: 'globe' },
  { to: '/admin/api-keys', label: 'API Keys', icon: 'key' },
  { to: '/admin/subscriptions', label: '分组订阅', icon: 'creditCard' },
  { to: '/admin/redeem', label: '兑换与优惠码', icon: 'gift' },
  { to: '/admin/usage', label: '全站用量', icon: 'chart' },
  { to: '/admin/ops', label: '巡检与审计', icon: 'shield' },
  { to: '/admin/settings', label: '系统设置', icon: 'settings' },
]

const userNav = [
  { to: '/dashboard', label: '我的仪表盘', icon: 'chart' },
  { to: '/keys', label: 'API Keys', icon: 'key' },
  { to: '/usage', label: '用量记录', icon: 'activity' },
  { to: '/subscriptions', label: '我的订阅', icon: 'creditCard' },
  { to: '/redeem', label: '卡密兑换', icon: 'gift' },
  { to: '/profile', label: '个人设置', icon: 'user' },
]

function isActive(path: string): boolean {
  return route.path === path || route.path.startsWith(`${path}/`)
}
</script>
