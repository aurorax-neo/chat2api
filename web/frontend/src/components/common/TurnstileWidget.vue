<template>
  <div v-if="siteKey" class="my-1">
    <div ref="containerRef" class="flex justify-center" />
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps<{ siteKey: string }>()
const emit = defineEmits<{ verify: [token: string]; expire: [] }>()

const containerRef = ref<HTMLElement | null>(null)
let widgetId: string | null = null

declare global {
  interface Window {
    turnstile?: {
      render: (el: HTMLElement, opts: Record<string, unknown>) => string
      remove: (id: string) => void
      reset: (id: string) => void
    }
  }
}

function loadScript(): Promise<void> {
  if (window.turnstile) return Promise.resolve()
  return new Promise((resolve, reject) => {
    const existing = document.querySelector<HTMLScriptElement>('script[data-turnstile="1"]')
    if (existing) {
      if (existing.dataset.loaded === '1') {
        resolve()
        return
      }
      existing.addEventListener('load', () => resolve(), { once: true })
      existing.addEventListener('error', () => reject(new Error('Failed to load Turnstile')), { once: true })
      return
    }
    const script = document.createElement('script')
    script.src = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
    script.async = true
    script.defer = true
    script.dataset.turnstile = '1'
    script.onload = () => {
      script.dataset.loaded = '1'
      resolve()
    }
    script.onerror = () => {
      script.remove()
      reject(new Error('Failed to load Turnstile'))
    }
    document.head.appendChild(script)
  })
}

async function renderWidget() {
  if (!props.siteKey || !containerRef.value) return
  try {
    await loadScript()
    if (!window.turnstile || !containerRef.value) return
    if (widgetId) {
      window.turnstile.remove(widgetId)
      widgetId = null
    }
    widgetId = window.turnstile.render(containerRef.value, {
      sitekey: props.siteKey,
      callback: (token: string) => emit('verify', token),
      'expired-callback': () => emit('expire'),
    })
  } catch {
    // ignore offline script failure
  }
}

function reset() {
  if (widgetId && window.turnstile) {
    window.turnstile.reset(widgetId)
  }
}

defineExpose({ reset })

onMounted(() => void renderWidget())
watch(() => props.siteKey, () => void renderWidget())
onBeforeUnmount(() => {
  if (widgetId && window.turnstile) {
    window.turnstile.remove(widgetId)
  }
})
</script>
