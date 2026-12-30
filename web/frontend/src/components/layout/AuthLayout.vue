<template>
  <div class="relative flex min-h-dvh items-start justify-center bg-background px-4 pt-[clamp(3rem,9svh,5.5rem)] pb-10 text-foreground sm:items-center sm:py-10">
    <!-- Subtle single-hue studio ambient halo -->
    <div
      class="pointer-events-none fixed inset-x-0 top-0 h-80 opacity-65"
      style="background: radial-gradient(ellipse 65% 100% at 50% 0%, color-mix(in oklab, var(--color-primary) 11%, transparent), transparent 72%)"
    />

    <!-- Top-right theme switcher -->
    <button
      type="button"
      class="btn-secondary fixed right-4 top-4 z-20 h-9 w-9 p-0"
      :title="appStore.dark ? '切换到浅色模式' : '切换到深色模式'"
      :aria-label="appStore.dark ? '切换到浅色模式' : '切换到深色模式'"
      @click="appStore.toggleTheme()"
    >
      <Icon :name="appStore.dark ? 'sun' : 'moon'" size="sm" />
    </button>

    <div class="relative z-10 w-full max-w-[420px]">
      <!-- Brand Header -->
      <div class="mb-6 text-center">
        <div class="mx-auto mb-3.5 flex h-12 w-12 items-center justify-center rounded-card border border-border bg-card shadow-card">
          <img
            :src="appStore.safeLogoUrl"
            alt="Logo"
            class="h-8 w-8 rounded-md object-contain"
            @error="appStore.onLogoError"
          />
        </div>
        <h1 class="text-xl font-semibold tracking-tight text-foreground">
          {{ appStore.publicSettings.site_name || 'Chat2API' }}
        </h1>
        <p class="mt-1 text-xs text-muted-foreground">
          {{ appStore.publicSettings.site_subtitle || 'AI Subscription to Standard Responses API Gateway' }}
        </p>
      </div>

      <!-- Studio Card -->
      <div class="card p-6 shadow-raised sm:p-7">
        <slot />
      </div>

      <div v-if="$slots.footer" class="mt-5 text-center text-sm text-muted-foreground">
        <slot name="footer" />
      </div>

      <p class="num mt-5 text-center text-xs text-muted-foreground/75">
        {{ appStore.publicSettings.site_name || 'Chat2API' }} · {{ appStore.publicSettings.version || 'v2.0' }}
        <template v-if="appStore.safeDocUrl">
          ·
          <a :href="appStore.safeDocUrl" target="_blank" rel="noopener noreferrer" class="hover:text-foreground hover:underline">
            使用文档
          </a>
        </template>
        <template v-if="appStore.publicSettings.contact_info">
          · {{ appStore.publicSettings.contact_info }}
        </template>
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'

const appStore = useAppStore()
</script>
