<template>
  <div class="space-y-6">
    <PageHeader
      title="主题与外观"
      description="切换控制台配色主题与明暗模式，实时预览并自动保存在当前浏览器。"
    >
      <template #actions>
        <button type="button" class="btn-secondary h-9 px-3 text-xs" @click="handleReset">
          <Icon name="rotateCcw" size="sm" />
          恢复默认
        </button>
      </template>
    </PageHeader>

    <!-- Top Dual Workspace: Mode & Active Summary + Live Preview -->
    <div class="grid grid-cols-1 gap-5 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.25fr)]">
      <!-- Left: Appearance Mode + Active Preset Details -->
      <div class="card flex flex-col justify-between gap-5 p-5">
        <div class="space-y-4">
          <div class="flex items-start justify-between gap-3">
            <div>
              <div class="text-xs font-medium text-muted-foreground">当前配色主题</div>
              <div class="mt-1 flex flex-wrap items-center gap-2">
                <h2 class="text-lg font-semibold text-foreground">{{ activePreset.name }}</h2>
                <span class="rounded-full border border-border bg-muted px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
                  {{ activePreset.categoryLabel }}
                </span>
              </div>
              <p class="mt-1 text-xs leading-relaxed text-muted-foreground">{{ activePreset.tagline }}</p>
            </div>
            <div class="flex shrink-0 items-center gap-1.5 pt-1">
              <span
                class="h-4 w-4 rounded-full border border-border"
                :style="{ backgroundColor: activeSwatches.bg }"
                title="画布底色"
              />
              <span
                class="h-4 w-4 rounded-full border border-border"
                :style="{ backgroundColor: activeSwatches.card }"
                title="卡片底色"
              />
              <span
                class="h-4 w-4 rounded-full border border-border"
                :style="{ backgroundColor: activeSwatches.primary }"
                title="强调色"
              />
            </div>
          </div>

          <div class="border-t border-border pt-4">
            <div class="mb-2.5 text-xs font-medium text-muted-foreground">明暗外观模式</div>
            <div class="grid grid-cols-3 gap-2.5">
              <button
                v-for="m in modeCards"
                :key="m.id"
                type="button"
                class="group flex flex-col items-start gap-2 rounded-card border p-3 text-left transition-all"
                :class="
                  appStore.themeMode === m.id
                    ? 'border-primary bg-accent/60 ring-2 ring-primary/20'
                    : 'border-border bg-card hover:border-ring/50 hover:bg-muted/40'
                "
                @click="appStore.setThemeMode(m.id)"
              >
                <!-- Mini wireframe thumbnail -->
                <div class="flex h-11 w-full overflow-hidden rounded-md border border-border/80">
                  <div v-if="m.id === 'system'" class="flex h-full w-full">
                    <div class="flex-1 p-1.5" :style="{ backgroundColor: activePreset.light.bg }">
                      <div class="h-2 w-6 rounded-sm" :style="{ backgroundColor: activePreset.light.primary }" />
                      <div class="mt-1.5 h-3 rounded-sm border" :style="{ backgroundColor: activePreset.light.card, borderColor: activePreset.light.border }" />
                    </div>
                    <div class="flex-1 p-1.5" :style="{ backgroundColor: activePreset.dark.bg }">
                      <div class="h-2 w-6 rounded-sm" :style="{ backgroundColor: activePreset.dark.primary }" />
                      <div class="mt-1.5 h-3 rounded-sm border" :style="{ backgroundColor: activePreset.dark.card, borderColor: activePreset.dark.border }" />
                    </div>
                  </div>
                  <div
                    v-else
                    class="flex h-full w-full flex-col justify-between p-1.5"
                    :style="{ backgroundColor: m.id === 'dark' ? activePreset.dark.bg : activePreset.light.bg }"
                  >
                    <div class="flex items-center gap-1">
                      <span class="h-1.5 w-4 rounded-sm" :style="{ backgroundColor: m.id === 'dark' ? activePreset.dark.primary : activePreset.light.primary }" />
                      <span class="h-1.5 w-6 rounded-sm opacity-30" :style="{ backgroundColor: m.id === 'dark' ? activePreset.dark.text : activePreset.light.text }" />
                    </div>
                    <div
                      class="h-4 rounded-sm border"
                      :style="{
                        backgroundColor: m.id === 'dark' ? activePreset.dark.card : activePreset.light.card,
                        borderColor: m.id === 'dark' ? activePreset.dark.border : activePreset.light.border,
                      }"
                    />
                  </div>
                </div>

                <div class="flex w-full items-center justify-between gap-1">
                  <span class="flex items-center gap-1.5 text-xs font-medium text-foreground">
                    <Icon :name="m.icon" size="xs" />
                    {{ m.label }}
                  </span>
                  <Icon v-if="appStore.themeMode === m.id" name="check" size="xs" class="text-primary" />
                </div>
              </button>
            </div>
          </div>
        </div>

        <div class="flex items-center justify-between rounded-control border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
          <span>快捷切换提示</span>
          <span>随时按 <kbd class="rounded border border-border bg-card px-1.5 py-0.5 font-mono text-[10px] text-foreground">⌘K</kbd> 输入主题名即时切换</span>
        </div>
      </div>

      <!-- Right: Live Miniature Console Preview driven by real CSS vars -->
      <div class="card overflow-hidden p-5">
        <div class="mb-3 flex items-center justify-between gap-2">
          <div class="flex items-center gap-2 text-xs font-medium text-muted-foreground">
            <Icon name="sparkles" size="xs" class="text-primary" />
            <span>实时界面预览</span>
          </div>
          <span class="rounded-full border border-border bg-muted/70 px-2 py-0.5 text-[11px] text-muted-foreground">
            {{ appStore.dark ? 'Dark' : 'Light' }} · {{ activePreset.name }}
          </span>
        </div>

        <div class="overflow-hidden rounded-card border border-border bg-background shadow-card">
          <div class="grid min-h-[224px] grid-cols-[112px_minmax(0,1fr)]">
            <!-- Mini Sidebar -->
            <div class="border-r border-border bg-sidebar p-2.5">
              <div class="flex items-center gap-1.5 pb-2.5">
                <span class="h-4 w-4 rounded bg-primary" />
                <span class="h-2 w-12 rounded-full bg-foreground/80" />
              </div>
              <div class="space-y-1">
                <div class="flex items-center gap-1.5 rounded-md bg-accent px-2 py-1.5">
                  <span class="h-2.5 w-0.5 rounded-full bg-primary" />
                  <span class="h-2 w-14 rounded-full bg-foreground/85" />
                </div>
                <div class="flex items-center gap-1.5 rounded-md px-2 py-1.5">
                  <span class="h-2 w-12 rounded-full bg-muted-foreground/45" />
                </div>
                <div class="flex items-center gap-1.5 rounded-md px-2 py-1.5">
                  <span class="h-2 w-10 rounded-full bg-muted-foreground/35" />
                </div>
                <div class="flex items-center gap-1.5 rounded-md px-2 py-1.5">
                  <span class="h-2 w-14 rounded-full bg-muted-foreground/35" />
                </div>
              </div>
            </div>

            <!-- Mini Workspace -->
            <div class="space-y-3 p-3.5">
              <div class="flex items-center justify-between gap-2">
                <div>
                  <div class="text-xs font-semibold text-foreground">网关指挥中心</div>
                  <div class="text-[10px] text-muted-foreground">ChatGPT 号池实时状态</div>
                </div>
                <div class="flex items-center gap-1.5">
                  <span class="rounded-control border border-border bg-card px-2 py-1 text-[10px] font-medium text-foreground">
                    刷新
                  </span>
                  <span class="rounded-control bg-primary px-2 py-1 text-[10px] font-medium text-primary-foreground">
                    添加账号
                  </span>
                </div>
              </div>

              <div class="grid grid-cols-3 gap-2">
                <div class="rounded-lg border border-border bg-card p-2">
                  <div class="text-[10px] text-muted-foreground">可用率</div>
                  <div class="num mt-0.5 text-sm font-semibold text-foreground">99.4%</div>
                </div>
                <div class="rounded-lg border border-border bg-card p-2">
                  <div class="text-[10px] text-muted-foreground">今日请求</div>
                  <div class="num mt-0.5 text-sm font-semibold text-foreground">1,284</div>
                </div>
                <div class="rounded-lg border border-border bg-card p-2">
                  <div class="text-[10px] text-muted-foreground">24h 健康</div>
                  <div class="mt-1 flex items-center gap-1">
                    <StatusBadge status="active" text="运行正常" />
                  </div>
                </div>
              </div>

              <div class="rounded-lg border border-border bg-card p-2.5">
                <div class="mb-2 flex items-center justify-between text-[10px] text-muted-foreground">
                  <span>请求吞吐趋势</span>
                  <span class="num font-medium text-primary">+14.2%</span>
                </div>
                <div class="flex h-12 items-end gap-1.5">
                  <div
                    v-for="(h, i) in [35, 52, 46, 68, 60, 82, 74, 92, 78, 86, 65, 95]"
                    :key="i"
                    class="flex-1 rounded-t-sm transition-all"
                    :class="i >= 9 ? 'bg-primary' : 'bg-primary/35'"
                    :style="{ height: `${h}%` }"
                  />
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Bottom Theme Gallery -->
    <div class="card overflow-hidden">
      <div class="toolbar justify-between border-b border-border bg-muted/25 px-4 py-3 sm:px-5">
        <SegmentedPillGroup
          v-model="selectedCategory"
          :options="categoryOptions"
          aria-label="按风格筛选主题"
        />
        <div class="relative w-full sm:w-64">
          <Icon
            name="search"
            size="xs"
            class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground"
          />
          <input
            v-model="searchQuery"
            type="text"
            placeholder="搜索主题名称或描述..."
            class="input pl-8"
          />
        </div>
      </div>

      <div class="p-4 sm:p-5">
        <div
          v-if="filteredThemes.length === 0"
          class="rounded-card border border-dashed border-border py-12 text-center text-sm text-muted-foreground"
        >
          没有匹配的主题预设
        </div>

        <div v-else class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          <button
            v-for="preset in filteredThemes"
            :key="preset.id"
            type="button"
            class="group flex flex-col overflow-hidden rounded-card border text-left transition-all"
            :class="
              appStore.colorTheme === preset.id
                ? 'border-primary bg-accent/35 ring-2 ring-primary/20'
                : 'border-border bg-card hover:border-ring/55 hover:shadow-raised'
            "
            @click="selectTheme(preset.id)"
          >
            <!-- Miniature Split UI Thumbnail -->
            <div
              class="grid h-28 w-full grid-cols-[36px_minmax(0,1fr)] border-b p-2"
              :style="{
                backgroundColor: swatchOf(preset).bg,
                borderColor: swatchOf(preset).border,
              }"
            >
              <div
                class="flex flex-col gap-1.5 rounded-md border p-1.5"
                :style="{
                  backgroundColor: swatchOf(preset).sidebar,
                  borderColor: swatchOf(preset).border,
                }"
              >
                <span class="h-2.5 w-2.5 rounded-sm" :style="{ backgroundColor: swatchOf(preset).primary }" />
                <span class="h-1.5 w-full rounded-full opacity-70" :style="{ backgroundColor: swatchOf(preset).primary }" />
                <span class="h-1.5 w-4/5 rounded-full opacity-25" :style="{ backgroundColor: swatchOf(preset).text }" />
                <span class="h-1.5 w-3/4 rounded-full opacity-20" :style="{ backgroundColor: swatchOf(preset).text }" />
              </div>

              <div class="flex flex-col justify-between pl-2">
                <div class="flex items-center justify-between">
                  <span class="h-2 w-14 rounded-full opacity-70" :style="{ backgroundColor: swatchOf(preset).text }" />
                  <span class="h-3.5 w-9 rounded-sm" :style="{ backgroundColor: swatchOf(preset).primary }" />
                </div>
                <div class="grid grid-cols-2 gap-1.5">
                  <div
                    class="h-10 rounded-md border p-1.5"
                    :style="{
                      backgroundColor: swatchOf(preset).card,
                      borderColor: swatchOf(preset).border,
                    }"
                  >
                    <div class="h-1.5 w-6 rounded-full opacity-35" :style="{ backgroundColor: swatchOf(preset).text }" />
                    <div class="mt-2 h-2 w-10 rounded-full opacity-80" :style="{ backgroundColor: swatchOf(preset).primary }" />
                  </div>
                  <div
                    class="h-10 rounded-md border p-1.5"
                    :style="{
                      backgroundColor: swatchOf(preset).card,
                      borderColor: swatchOf(preset).border,
                    }"
                  >
                    <div class="h-1.5 w-7 rounded-full opacity-35" :style="{ backgroundColor: swatchOf(preset).text }" />
                    <div class="mt-2 h-2 w-8 rounded-full opacity-60" :style="{ backgroundColor: swatchOf(preset).text }" />
                  </div>
                </div>
                <div
                  class="h-4 rounded-md border"
                  :style="{
                    backgroundColor: swatchOf(preset).card,
                    borderColor: swatchOf(preset).border,
                  }"
                />
              </div>
            </div>

            <div class="flex flex-1 flex-col justify-between gap-2 p-3.5">
              <div>
                <div class="flex items-center justify-between gap-2">
                  <span class="truncate text-sm font-semibold text-foreground">{{ preset.name }}</span>
                  <span
                    v-if="appStore.colorTheme === preset.id"
                    class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-primary text-primary-foreground"
                  >
                    <Icon name="check" size="xs" />
                  </span>
                </div>
                <p class="mt-1 line-clamp-2 text-xs leading-relaxed text-muted-foreground">
                  {{ preset.tagline }}
                </p>
              </div>

              <div class="flex items-center justify-between pt-1">
                <span class="rounded-full border border-border bg-muted/60 px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
                  {{ preset.categoryLabel }}
                </span>
                <div class="flex items-center gap-1">
                  <span class="h-3 w-3 rounded-full border border-border" :style="{ backgroundColor: preset.light.primary }" />
                  <span class="h-3 w-3 rounded-full border border-border" :style="{ backgroundColor: preset.dark.bg }" />
                </div>
              </div>
            </div>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
import SegmentedPillGroup from '@/components/ui/SegmentedPillGroup.vue'
import { COLOR_THEMES, type ColorThemeId, type ColorThemePreset, type ThemeMode } from '@/lib/themeCatalog'
import { useAppStore } from '@/stores/app'
import { useToastStore } from '@/stores/toast'

const appStore = useAppStore()
const toast = useToastStore()

const selectedCategory = ref<string>('all')
const searchQuery = ref('')

const modeCards: Array<{ id: ThemeMode; label: string; icon: string }> = [
  { id: 'system', label: '跟随系统', icon: 'monitor' },
  { id: 'light', label: '浅色模式', icon: 'sun' },
  { id: 'dark', label: '深色模式', icon: 'moon' },
]

const categoryOptions = computed(() => [
  { label: '全部', value: 'all', count: COLOR_THEMES.length },
  { label: '工作台', value: 'studio' },
  { label: '开发者', value: 'developer' },
  { label: '极简', value: 'minimal' },
  { label: '品牌', value: 'brand' },
])

const activePreset = computed(
  () => COLOR_THEMES.find((t) => t.id === appStore.colorTheme) || COLOR_THEMES[0],
)

const activeSwatches = computed(() =>
  appStore.dark ? activePreset.value.dark : activePreset.value.light,
)

const filteredThemes = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return COLOR_THEMES.filter((t) => {
    if (selectedCategory.value !== 'all' && t.category !== selectedCategory.value) return false
    if (!q) return true
    return (
      t.name.toLowerCase().includes(q) ||
      t.tagline.toLowerCase().includes(q) ||
      t.categoryLabel.toLowerCase().includes(q)
    )
  })
})

function swatchOf(preset: ColorThemePreset) {
  return appStore.dark ? preset.dark : preset.light
}

function selectTheme(id: ColorThemeId) {
  appStore.setColorTheme(id)
}

function handleReset() {
  appStore.resetTheme()
  toast.success('已恢复默认 Beautiful Studio 主题')
}
</script>
