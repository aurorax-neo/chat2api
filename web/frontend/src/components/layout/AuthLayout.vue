<template>
  <div class="relative flex min-h-screen items-center justify-center overflow-hidden bg-gradient-to-br from-slate-50 via-teal-50/40 to-cyan-50/60 p-4 dark:from-dark-950 dark:via-dark-900 dark:to-dark-950">
    <!-- 64px subtle teal grid -->
    <div class="auth-mesh-grid pointer-events-none absolute inset-0" />

    <!-- Three translucent teal blur orbs (sub2api signature aesthetic) -->
    <div class="pointer-events-none absolute -left-24 -top-24 h-96 w-96 animate-pulse-slow rounded-full bg-primary-400/20 blur-3xl dark:bg-primary-500/15" />
    <div class="pointer-events-none absolute -bottom-28 -right-24 h-96 w-96 animate-pulse-slow rounded-full bg-cyan-400/20 blur-3xl dark:bg-teal-500/15" />
    <div class="pointer-events-none absolute left-1/2 top-1/2 h-80 w-80 -translate-x-1/2 -translate-y-1/2 rounded-full bg-primary-300/15 blur-3xl dark:bg-primary-600/10" />

    <!-- Theme toggle top-right -->
    <button
      type="button"
      class="btn-secondary fixed right-5 top-5 z-20 rounded-xl p-2"
      :title="appStore.dark ? '切换到浅色模式' : '切换到深色模式'"
      @click="appStore.toggleTheme()"
    >
      <Icon :name="appStore.dark ? 'sun' : 'moon'" size="sm" />
    </button>

    <div class="relative z-10 w-full max-w-md">
      <!-- Brand Header -->
      <div class="mb-7 text-center">
        <div class="mx-auto mb-4 flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-primary-500 to-primary-700 shadow-glow">
          <img
            v-if="appStore.publicSettings.site_logo"
            :src="appStore.publicSettings.site_logo"
            alt="Logo"
            class="h-10 w-10 rounded-xl object-contain"
          />
          <img v-else src="/logo.svg" alt="Logo" class="h-11 w-11" />
        </div>
        <h1 class="text-2xl font-bold tracking-tight text-gray-900 dark:text-white">
          {{ appStore.publicSettings.site_name || 'Chat2API' }}
        </h1>
        <p class="mt-1.5 text-sm text-gray-500 dark:text-dark-400">
          {{ appStore.publicSettings.site_subtitle || 'AI Subscription to Standard Responses API Gateway' }}
        </p>
      </div>

      <!-- Glass Card -->
      <div class="card-glass rounded-2xl p-8">
        <slot />
      </div>

      <!-- Footer -->
      <div v-if="$slots.footer" class="mt-6 text-center text-sm text-gray-600 dark:text-dark-400">
        <slot name="footer" />
      </div>
      <p class="mt-6 text-center text-xs text-gray-400 dark:text-dark-500">
        {{ appStore.publicSettings.site_name || 'Chat2API' }} · {{ appStore.publicSettings.version || 'v2.0' }}
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'

const appStore = useAppStore()
</script>
