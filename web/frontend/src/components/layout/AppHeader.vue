<template>
  <header class="sticky top-0 z-30 flex h-16 items-center justify-between border-b border-gray-200/80 bg-white/85 px-4 backdrop-blur-md dark:border-dark-800 dark:bg-dark-900/85 lg:px-6">
    <div class="flex items-center gap-3">
      <button
        type="button"
        class="btn-ghost rounded-xl p-2 lg:hidden"
        @click="appStore.mobileMenuOpen = !appStore.mobileMenuOpen"
      >
        <Icon name="menu" size="md" />
      </button>
      <div>
        <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ pageTitle }}</h2>
      </div>
    </div>

    <div class="flex items-center gap-3">
      <!-- Balance pill -->
      <div
        v-if="authStore.user"
        class="hidden items-center gap-2 rounded-xl border border-gray-200/80 bg-gray-50 px-3 py-1.5 text-xs dark:border-dark-700 dark:bg-dark-800 sm:flex"
      >
        <span class="text-gray-500 dark:text-dark-400">余额</span>
        <span class="font-mono font-semibold text-primary-600 dark:text-primary-400">
          {{ formatUSD(authStore.user.balance) }}
        </span>
      </div>

      <!-- User info & logout -->
      <div v-if="authStore.user" class="flex items-center gap-2.5">
        <RouterLink
          to="/profile"
          class="flex items-center gap-2 rounded-xl px-2.5 py-1.5 transition-colors hover:bg-gray-100 dark:hover:bg-dark-800"
        >
          <div class="flex h-8 w-8 items-center justify-center rounded-full bg-gradient-to-br from-primary-500 to-teal-700 text-xs font-bold text-white">
            {{ avatarLetter }}
          </div>
          <div class="hidden text-left md:block">
            <div class="text-xs font-semibold text-gray-900 dark:text-white">
              {{ authStore.user.username || authStore.user.email }}
            </div>
            <div class="text-[11px] text-gray-500 dark:text-dark-400">
              {{ authStore.user.email }}
            </div>
          </div>
        </RouterLink>
        <button
          type="button"
          class="btn-ghost rounded-xl p-2 text-gray-500 hover:text-rose-600 dark:hover:text-rose-400"
          title="退出登录"
          @click="handleLogout"
        >
          <Icon name="logout" size="sm" />
        </button>
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useToastStore } from '@/stores/toast'
import { formatUSD } from '@/utils/format'

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()
const toast = useToastStore()

const pageTitle = computed(() => (route.meta.title as string) || '控制台')
const avatarLetter = computed(() => {
  const s = authStore.user?.username || authStore.user?.email || 'U'
  return s.slice(0, 1).toUpperCase()
})

async function handleLogout() {
  await authStore.logout()
  toast.success('已退出登录')
  void router.push('/login')
}
</script>
