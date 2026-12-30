<template>
  <Teleport to="body">
    <Transition
      enter-active-class="transition duration-150 ease-out"
      enter-from-class="opacity-0"
      enter-to-class="opacity-100"
      leave-active-class="transition duration-100 ease-in"
      leave-from-class="opacity-100"
      leave-to-class="opacity-0"
    >
      <div
        v-if="appStore.commandPaletteOpen"
        class="fixed inset-0 z-[1300] flex items-start justify-center bg-black/45 px-4 pt-[12vh] dark:bg-black/65"
        @click.self="close"
      >
        <div
          ref="dialogRef"
          role="dialog"
          aria-modal="true"
          aria-label="命令面板"
          class="flex max-h-[72dvh] w-full max-w-xl flex-col overflow-hidden rounded-card border border-border bg-popover text-popover-foreground shadow-overlay"
          @keydown.tab.prevent="inputRef?.focus()"
        >
          <div class="flex items-center gap-2.5 border-b border-border px-4 py-3">
            <Icon name="search" size="sm" class="text-muted-foreground" />
            <input
              ref="inputRef"
              v-model="query"
              type="text"
              placeholder="搜索页面、导入账号或切换主题..."
              class="h-7 flex-1 bg-transparent text-sm text-foreground placeholder:text-muted-foreground focus:outline-none"
              @keydown="onInputKeydown"
            />
            <kbd class="rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
              ESC
            </kbd>
          </div>

          <div class="flex-1 overflow-y-auto p-2 [overscroll-behavior-y:contain]">
            <div v-if="flatCommands.length === 0" class="py-10 text-center text-sm text-muted-foreground">
              未找到匹配的页面或命令
            </div>

            <div v-for="section in groupedCommands" :key="section.group" class="mb-3 last:mb-0">
              <div class="px-2.5 py-1 text-[11px] font-medium text-muted-foreground">
                {{ section.group }}
              </div>
              <button
                v-for="cmd in section.items"
                :key="cmd.id"
                type="button"
                :data-cmd-idx="cmd.flatIndex"
                class="flex w-full select-none items-center justify-between gap-3 rounded-control px-2.5 py-2 text-left text-sm transition-colors"
                :class="
                  cmd.flatIndex === activeIndex
                    ? 'bg-accent text-accent-foreground'
                    : 'text-foreground hover:bg-muted/70'
                "
                @mouseenter="activeIndex = cmd.flatIndex"
                @click="execute(cmd)"
              >
                <span class="flex min-w-0 items-center gap-2.5">
                  <span
                    v-if="cmd.swatch"
                    class="h-3.5 w-3.5 shrink-0 rounded-full border border-border"
                    :style="{ backgroundColor: cmd.swatch }"
                  />
                  <Icon v-else :name="cmd.icon" size="sm" class="text-muted-foreground" />
                  <span class="truncate font-medium">{{ cmd.label }}</span>
                </span>
                <span v-if="cmd.hint" class="shrink-0 text-xs text-muted-foreground">{{ cmd.hint }}</span>
              </button>
            </div>
          </div>

          <div class="flex items-center justify-between border-t border-border bg-muted/30 px-4 py-2 text-[11px] text-muted-foreground">
            <span>↑↓ 选择 · Enter 执行</span>
            <span>⌘K / Ctrl+K 打开</span>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { getNavGroups } from '@/lib/navItems'
import { hasAnyOverlay, hasBlockingOverlay, isTopOverlay, popOverlay, pushOverlay } from '@/lib/overlayStack'
import { COLOR_THEMES } from '@/lib/themeCatalog'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useToastStore } from '@/stores/toast'

interface CommandEntry {
  id: string
  group: string
  label: string
  hint?: string
  icon: string
  swatch?: string
  keywords: string
  run: () => void
}

const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()
const toast = useToastStore()

const paletteId = Symbol('CommandPalette')
const dialogRef = ref<HTMLElement | null>(null)
const inputRef = ref<HTMLInputElement | null>(null)
const query = ref('')
const activeIndex = ref(0)
let previouslyFocused: HTMLElement | null = null

const allCommands = computed<CommandEntry[]>(() => {
  const list: CommandEntry[] = []

  // Navigation
  for (const grp of getNavGroups(authStore.isAdmin)) {
    for (const item of grp.items) {
      list.push({
        id: `nav:${item.to}`,
        group: '页面导航',
        label: item.label,
        hint: grp.title,
        icon: item.icon,
        keywords: `${item.label} ${item.to} ${grp.title} ${(item.keywords || []).join(' ')}`.toLowerCase(),
        run: () => {
          void router.push(item.to)
        },
      })
    }
  }

  // Quick actions
  if (authStore.isAdmin) {
    list.push({
      id: 'action:import-session',
      group: '快捷操作',
      label: '导入 ChatGPT Session JSON',
      hint: '上游账号',
      icon: 'upload',
      keywords: 'import session json 导入 账号 chatgpt'.toLowerCase(),
      run: () => {
        void router.push({ path: '/admin/accounts', query: { action: 'import' } })
      },
    })
  }
  list.push({
    id: 'action:toggle-mode',
    group: '快捷操作',
    label: appStore.dark ? '切换到浅色模式' : '切换到深色模式',
    hint: '明暗模式',
    icon: appStore.dark ? 'sun' : 'moon',
    keywords: 'dark light theme mode 浅色 深色 暗色 切换'.toLowerCase(),
    run: () => {
      appStore.toggleTheme()
      toast.info(appStore.dark ? '已切换至深色模式' : '已切换至浅色模式')
    },
  })
  list.push({
    id: 'action:reset-theme',
    group: '快捷操作',
    label: '恢复默认主题 (Beautiful Studio)',
    hint: '重置外观',
    icon: 'rotateCcw',
    keywords: 'reset default theme studio 恢复 默认 主题'.toLowerCase(),
    run: () => {
      appStore.resetTheme()
      toast.success('已恢复默认 Studio 主题')
    },
  })

  // Themes
  for (const preset of COLOR_THEMES) {
    const swatches = appStore.dark ? preset.dark : preset.light
    list.push({
      id: `theme:${preset.id}`,
      group: '切换配色主题',
      label: preset.name,
      hint: appStore.colorTheme === preset.id ? '当前使用' : preset.categoryLabel,
      icon: 'palette',
      swatch: swatches.primary,
      keywords: `theme ${preset.id} ${preset.name} ${preset.tagline} ${preset.categoryLabel}`.toLowerCase(),
      run: () => {
        appStore.setColorTheme(preset.id)
        toast.success(`已切换主题：${preset.name}`)
      },
    })
  }

  return list
})

const flatCommands = computed(() => {
  const q = query.value.trim().toLowerCase()
  const filtered = q ? allCommands.value.filter((c) => c.keywords.includes(q)) : allCommands.value
  return filtered.map((item, idx) => ({ ...item, flatIndex: idx }))
})

const groupedCommands = computed(() => {
  const map = new Map<string, Array<CommandEntry & { flatIndex: number }>>()
  for (const item of flatCommands.value) {
    const arr = map.get(item.group) || []
    arr.push(item)
    map.set(item.group, arr)
  }
  return Array.from(map.entries()).map(([group, items]) => ({ group, items }))
})

watch(query, () => {
  activeIndex.value = 0
})

watch(activeIndex, (idx) => {
  nextTick(() => {
    const el = dialogRef.value?.querySelector<HTMLElement>(`[data-cmd-idx="${idx}"]`)
    el?.scrollIntoView?.({ block: 'nearest' })
  })
})

function close() {
  appStore.commandPaletteOpen = false
}

function execute(cmd: CommandEntry) {
  close()
  cmd.run()
}

function onInputKeydown(e: KeyboardEvent) {
  if (e.isComposing) return
  const total = flatCommands.value.length
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    if (total > 0) activeIndex.value = (activeIndex.value + 1) % total
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    if (total > 0) activeIndex.value = (activeIndex.value - 1 + total) % total
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const target = flatCommands.value[activeIndex.value]
    if (target) execute(target)
  } else if (e.key === 'Tab') {
    // Keep keyboard focus anchored inside command input
    e.preventDefault()
  }
}

function onGlobalKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    if (appStore.commandPaletteOpen) {
      if (isTopOverlay(paletteId)) {
        e.preventDefault()
        close()
      }
      return
    }
    if (hasBlockingOverlay() || hasAnyOverlay()) return
    e.preventDefault()
    appStore.commandPaletteOpen = true
    return
  }
  if (e.key === 'Escape' && appStore.commandPaletteOpen && isTopOverlay(paletteId)) {
    e.preventDefault()
    e.stopImmediatePropagation()
    close()
  }
}

watch(
  () => appStore.commandPaletteOpen,
  (open) => {
    if (open) {
      previouslyFocused = document.activeElement instanceof HTMLElement ? document.activeElement : null
      query.value = ''
      activeIndex.value = 0
      pushOverlay(paletteId, 'command')
      nextTick(() => {
        inputRef.value?.focus({ preventScroll: true })
      })
    } else {
      popOverlay(paletteId)
      const toRestore = previouslyFocused
      previouslyFocused = null
      nextTick(() => {
        if (toRestore && document.contains(toRestore)) {
          toRestore.focus({ preventScroll: true })
        }
      })
    }
  },
)

onMounted(() => {
  window.addEventListener('keydown', onGlobalKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
  popOverlay(paletteId)
})
</script>
