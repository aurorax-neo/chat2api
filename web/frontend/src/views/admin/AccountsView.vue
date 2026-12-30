<template>
  <div class="space-y-5">
    <PageHeader
      title="上游账号管理"
      description="管理多平台上游账号池、多分组归属、专属代理绑定与实时调度状态"
      :refreshing="loading"
      :show-refresh="true"
      @refresh="load()"
    >
      <template #actions>
        <template v-if="selectedIds.length > 0">
          <button type="button" class="btn-secondary h-9 px-3 text-xs" @click="openBatchModal">
            批量更新 ({{ selectedIds.length }})
          </button>
          <button type="button" class="btn-danger-soft h-9 px-3 text-xs" @click="batchDeleteConfirm = true">
            批量删除 ({{ selectedIds.length }})
          </button>
        </template>
        <button type="button" class="btn-secondary h-9 px-3 text-xs" @click="openImport">
          <Icon name="upload" size="xs" />
          导入 Session JSON
        </button>
        <button type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openCreate">
          <Icon name="plus" size="xs" />
          添加账号
        </button>
      </template>
    </PageHeader>

    <div class="card overflow-hidden">
      <!-- Equal-height 40px Toolbar -->
      <div class="toolbar border-b border-border bg-muted/25 px-4 py-3 sm:px-5">
        <div class="relative w-full sm:w-64">
          <Icon
            name="search"
            size="xs"
            class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground"
          />
          <input
            v-model.trim="filters.search"
            type="text"
            placeholder="搜索账号名、邮箱或备注..."
            class="input pl-8"
            @keyup.enter="load(1)"
          />
        </div>

        <UiSelect
          v-if="platforms.length > 1"
          :model-value="filters.platform"
          :options="platformFilterOptions"
          width-class="min-w-[8.5rem] flex-1 sm:w-40 sm:flex-none"
          @update:model-value="onPlatformFilterChange"
        />

        <UiSelect
          :model-value="filters.group_id"
          :options="groupFilterOptions"
          width-class="min-w-[8.5rem] flex-1 sm:w-44 sm:flex-none"
          @update:model-value="onGroupFilterChange"
        />

        <SegmentedPillGroup
          v-model="filters.status"
          :options="statusFilterOptions"
          aria-label="按账号状态筛选"
          @update:model-value="load(1)"
        />

        <button type="button" class="btn-secondary" @click="load(1)">查询</button>

        <SegmentedPillGroup
          v-model="viewMode"
          :options="viewModeOptions"
          aria-label="视图模式切换"
          class="ml-auto"
        />
      </div>

      <!-- Loading & Empty -->
      <div v-if="loading && items.length === 0" class="p-6">
        <div class="grid gap-4 [grid-template-columns:repeat(auto-fill,minmax(min(100%,21.5rem),1fr))]">
          <div v-for="n in 6" :key="n" class="h-44 animate-pulse rounded-card border border-border bg-muted/45" />
        </div>
      </div>

      <div v-else-if="items.length === 0" class="p-8">
        <div class="rounded-card border border-dashed border-border py-12 text-center">
          <p class="text-sm font-medium text-foreground">暂无上游账号</p>
          <p class="mt-1 text-xs text-muted-foreground">
            点击右上角「导入 Session JSON」粘贴 chatgpt.com/api/auth/session 响应一键导入，或手动添加账号
          </p>
          <div class="mt-4 flex items-center justify-center gap-2">
            <button type="button" class="btn-secondary btn-sm" @click="openImport">导入 Session JSON</button>
            <button type="button" class="btn-primary btn-sm" @click="openCreate">添加账号</button>
          </div>
        </div>
      </div>

      <!-- Cards View -->
      <div v-else-if="viewMode === 'cards'" class="p-4 sm:p-5">
        <div class="mb-3 flex items-center justify-between gap-2 text-xs text-muted-foreground">
          <label class="inline-flex cursor-pointer select-none items-center gap-2">
            <input
              type="checkbox"
              :checked="allSelected"
              class="h-4 w-4 rounded border-input accent-primary"
              @change="toggleAll"
            />
            <span>全选本页 ({{ items.length }} 项)</span>
          </label>
          <span v-if="selectedIds.length > 0" class="font-medium text-primary">
            已选中 {{ selectedIds.length }} 项
          </span>
        </div>

        <div class="grid gap-4 [grid-template-columns:repeat(auto-fill,minmax(min(100%,21.5rem),1fr))]">
          <article
            v-for="a in items"
            :key="a.id"
            class="flex flex-col justify-between rounded-card border p-4 transition-all"
            :class="cardSurfaceClass(a)"
          >
            <div class="space-y-3">
              <!-- Card Top Header -->
              <div class="flex items-start justify-between gap-2.5">
                <div class="flex min-w-0 items-start gap-2.5">
                  <input
                    v-model="selectedIds"
                    type="checkbox"
                    :value="a.id"
                    class="mt-1 h-4 w-4 shrink-0 rounded border-input accent-primary"
                  />
                  <div
                    class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg border text-xs font-semibold"
                    :class="avatarToneClass(a)"
                  >
                    {{ (a.name || a.email || 'A').slice(0, 1).toUpperCase() }}
                  </div>
                  <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <span class="truncate text-sm font-semibold text-foreground" :title="a.name">{{ a.name }}</span>
                      <span class="num rounded border border-border bg-muted/70 px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                        #{{ a.id }}
                      </span>
                      <span
                        v-if="platforms.length > 1 || a.platform !== 'chatgpt'"
                        class="rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[10px] font-medium text-foreground"
                      >
                        {{ a.platform }}
                      </span>
                      <span
                        v-if="a.extra?.plan_type"
                        class="rounded border border-info/25 bg-info/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase text-info"
                      >
                        {{ a.extra.plan_type }}
                      </span>
                    </div>
                    <div class="mt-0.5 truncate font-mono text-[11px] text-muted-foreground" :title="a.email || a.token_preview">
                      {{ a.email || a.token_preview || '—' }}
                    </div>
                  </div>
                </div>

                <div class="flex shrink-0 flex-col items-end gap-1">
                  <StatusBadge :status="isRateLimited(a) && a.status === 'active' ? 'rate_limited' : a.status" />
                  <button
                    type="button"
                    class="rounded-full border px-2 py-0.5 text-[10px] font-medium transition-colors"
                    :class="
                      a.schedulable
                        ? 'border-primary/25 bg-primary/10 text-primary hover:bg-primary/15'
                        : 'border-border bg-muted text-muted-foreground hover:text-foreground'
                    "
                    @click="toggleSchedulable(a)"
                  >
                    {{ a.schedulable ? '调度中' : '已暂停' }}
                  </button>
                </div>
              </div>

              <!-- Metadata Pills -->
              <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
                <span
                  v-for="(gn, idx) in a.group_names || []"
                  :key="idx"
                  class="rounded-md border border-primary/20 bg-primary/10 px-2 py-0.5 font-medium text-primary"
                >
                  {{ gn }}
                </span>
                <span v-if="!a.group_names?.length" class="rounded-md border border-border bg-muted/60 px-2 py-0.5 text-muted-foreground">
                  未分组
                </span>
                <span
                  v-if="a.proxy_id > 0"
                  class="rounded-md border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 font-medium text-sky-700 dark:text-sky-300"
                >
                  {{ a.proxy_name || `Proxy #${a.proxy_id}` }}
                </span>
                <span v-else class="rounded-md border border-border bg-muted/50 px-2 py-0.5 text-muted-foreground">
                  直连/全局代理
                </span>
                <span v-if="a.has_refresh_token" class="rounded-md border border-emerald-500/25 bg-emerald-500/10 px-2 py-0.5 text-emerald-700 dark:text-emerald-300">
                  OAuth 续期
                </span>
                <span v-else-if="a.has_session_token" class="rounded-md border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 text-sky-700 dark:text-sky-300">
                  Session 续期
                </span>
              </div>

              <!-- Stats row -->
              <div class="num grid grid-cols-3 gap-2 rounded-control border border-border/70 bg-muted/30 px-2.5 py-2 text-[11px]">
                <div>
                  <div class="text-muted-foreground">优先级/并发</div>
                  <div class="mt-0.5 font-mono font-medium text-foreground">P{{ a.priority }} · {{ a.concurrency }}</div>
                </div>
                <div>
                  <div class="text-muted-foreground">最近使用</div>
                  <div class="mt-0.5 truncate font-medium text-foreground">{{ formatRelativeTime(a.last_used_at) }}</div>
                </div>
                <div>
                  <div class="text-muted-foreground">Token 到期</div>
                  <div class="mt-0.5 truncate font-mono text-foreground">{{ a.expires_at ? formatDateTime(a.expires_at) : '—' }}</div>
                </div>
              </div>

              <!-- Alerts -->
              <div
                v-if="isRateLimited(a)"
                class="num rounded-control border border-amber-500/30 bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-700 dark:text-amber-300"
              >
                限流冷却至 {{ formatDateTime(a.rate_limited_until) }}
              </div>
              <div
                v-if="a.error_message"
                class="truncate rounded-control border border-destructive/30 bg-destructive/10 px-2.5 py-1.5 text-[11px] text-destructive"
                :title="a.error_message"
              >
                {{ a.error_message }}
              </div>
            </div>

            <!-- Action Strip -->
            <div class="mt-3.5 flex flex-wrap items-center justify-end gap-1 border-t border-border/70 pt-2.5">
              <button type="button" class="btn-ghost btn-xs" :disabled="isBusy(a.id)" @click="testAcc(a)">
                {{ isBusy(a.id) ? '处理中...' : '测活' }}
              </button>
              <button
                v-if="canRefreshAccount(a)"
                type="button"
                class="btn-ghost btn-xs"
                :disabled="isBusy(a.id)"
                @click="refreshAcc(a)"
              >
                刷新
              </button>
              <button v-if="a.status === 'error'" type="button" class="btn-ghost btn-xs text-emerald-600 dark:text-emerald-400" @click="clearErr(a)">
                清错
              </button>
              <button v-if="isRateLimited(a)" type="button" class="btn-ghost btn-xs text-amber-600 dark:text-amber-400" @click="clearRL(a)">
                解限
              </button>
              <button type="button" class="btn-ghost btn-xs" @click="openEdit(a)">编辑</button>
              <button type="button" class="btn-ghost btn-xs text-destructive" @click="deleteTarget = a">删除</button>
            </div>
          </article>
        </div>
      </div>

      <!-- Table View -->
      <div v-else class="overflow-x-auto">
        <table class="min-w-full text-sm">
          <thead class="table-head">
            <tr>
              <th class="w-10 px-4 py-3">
                <input type="checkbox" :checked="allSelected" class="h-4 w-4 rounded border-input accent-primary" @change="toggleAll" />
              </th>
              <th class="px-4 py-3">账号 / 凭证</th>
              <th class="px-4 py-3">绑定分组</th>
              <th class="px-4 py-3">绑定代理</th>
              <th class="px-4 py-3">优先级 / 并发</th>
              <th class="px-4 py-3">状态 / 调度</th>
              <th class="px-5 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="a in items" :key="a.id" class="table-row">
              <td class="px-4 py-3.5">
                <input v-model="selectedIds" type="checkbox" :value="a.id" class="h-4 w-4 rounded border-input accent-primary" />
              </td>
              <td class="px-4 py-3.5">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="font-semibold text-foreground">{{ a.name }}</span>
                  <span class="num rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                    #{{ a.id }}
                  </span>
                  <span
                    v-if="platforms.length > 1 || a.platform !== 'chatgpt'"
                    class="rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[10px] font-medium text-foreground"
                  >
                    {{ a.platform }}
                  </span>
                  <span
                    v-if="a.extra?.plan_type"
                    class="rounded border border-info/25 bg-info/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase text-info"
                  >
                    {{ a.extra.plan_type }}
                  </span>
                </div>
                <div class="num mt-0.5 flex flex-wrap items-center gap-2 font-mono text-[11px] text-muted-foreground">
                  <span v-if="a.email">{{ a.email }}</span>
                  <span v-if="a.token_preview">{{ a.token_preview }}</span>
                  <span v-if="a.has_refresh_token" class="text-emerald-600 dark:text-emerald-400">OAuth 可续期</span>
                  <span v-else-if="a.has_session_token" class="text-sky-600 dark:text-sky-400">Session 可续期</span>
                  <span v-if="a.expires_at">到期 {{ formatDateTime(a.expires_at) }}</span>
                </div>
                <div v-if="a.error_message" class="mt-1 max-w-xs truncate text-[11px] text-destructive" :title="a.error_message">
                  {{ a.error_message }}
                </div>
              </td>
              <td class="px-4 py-3.5">
                <div class="flex flex-wrap gap-1">
                  <span
                    v-for="(gn, idx) in a.group_names || []"
                    :key="idx"
                    class="rounded-md border border-primary/20 bg-primary/10 px-2 py-0.5 text-xs font-medium text-primary"
                  >
                    {{ gn }}
                  </span>
                  <span v-if="!a.group_names?.length" class="text-xs text-muted-foreground">未分组</span>
                </div>
              </td>
              <td class="px-4 py-3.5 text-xs">
                <span
                  v-if="a.proxy_id > 0"
                  class="rounded-md border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 font-medium text-sky-700 dark:text-sky-300"
                >
                  {{ a.proxy_name || `Proxy #${a.proxy_id}` }}
                </span>
                <span v-else class="text-muted-foreground">直连 / 全局代理</span>
              </td>
              <td class="num px-4 py-3.5 font-mono text-xs">
                <div class="text-foreground">P{{ a.priority }} · 并发 {{ a.concurrency }}</div>
                <div class="text-[11px] text-muted-foreground">最近：{{ formatRelativeTime(a.last_used_at) }}</div>
              </td>
              <td class="px-4 py-3.5">
                <div class="flex flex-col gap-1">
                  <div class="flex items-center gap-1.5">
                    <StatusBadge :status="isRateLimited(a) && a.status === 'active' ? 'rate_limited' : a.status" />
                    <button
                      type="button"
                      class="rounded-full border px-2 py-0.5 text-[11px] font-medium transition-colors"
                      :class="
                        a.schedulable
                          ? 'border-primary/25 bg-primary/10 text-primary'
                          : 'border-border bg-muted text-muted-foreground'
                      "
                      @click="toggleSchedulable(a)"
                    >
                      {{ a.schedulable ? '调度中' : '暂停调度' }}
                    </button>
                  </div>
                  <div v-if="isRateLimited(a)" class="num text-[11px] text-amber-600 dark:text-amber-400">
                    限流至 {{ formatDateTime(a.rate_limited_until) }}
                  </div>
                </div>
              </td>
              <td class="px-5 py-3.5 text-right">
                <div class="inline-flex flex-wrap justify-end gap-1">
                  <button type="button" class="btn-ghost btn-sm" :disabled="isBusy(a.id)" @click="testAcc(a)">测活</button>
                  <button
                    v-if="canRefreshAccount(a)"
                    type="button"
                    class="btn-ghost btn-sm"
                    :disabled="isBusy(a.id)"
                    @click="refreshAcc(a)"
                  >
                    刷新
                  </button>
                  <button v-if="a.status === 'error'" type="button" class="btn-ghost btn-sm text-emerald-600 dark:text-emerald-400" @click="clearErr(a)">
                    清错
                  </button>
                  <button v-if="isRateLimited(a)" type="button" class="btn-ghost btn-sm text-amber-600 dark:text-amber-400" @click="clearRL(a)">
                    解限
                  </button>
                  <button type="button" class="btn-ghost btn-sm" @click="openEdit(a)">编辑</button>
                  <button type="button" class="btn-ghost btn-sm text-destructive" @click="deleteTarget = a">删除</button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <Pagination
        :page="page"
        :pages="pages"
        :total="total"
        :page-size="pageSize"
        @change="load"
        @update:page-size="onPageSizeChange"
      />
    </div>
  </div>

  <!-- Import Session JSON Modal -->
  <BaseModal
    :show="importOpen"
    title="导入 ChatGPT Session JSON"
    subtitle="直接粘贴 https://chatgpt.com/api/auth/session 返回的 JSON（支持单条、JSON 数组、每行一条或 Codex auth.json）"
    width="lg"
    :dirty="Boolean(importForm.raw_json.trim())"
    @close="importOpen = false"
  >
    <div class="space-y-4">
      <div>
        <div class="mb-1.5 flex items-center justify-between">
          <label class="text-xs font-medium text-muted-foreground">Session JSON 内容 *</label>
          <label class="cursor-pointer text-xs font-medium text-primary hover:underline">
            从 .json 文件载入
            <input type="file" accept=".json,.txt,application/json" class="hidden" @change="onImportFileSelect" />
          </label>
        </div>
        <textarea
          v-model="importForm.raw_json"
          rows="7"
          placeholder='粘贴 https://chatgpt.com/api/auth/session 返回的完整 JSON，例如：{"accessToken":"eyJ...","account":{"id":"...","planType":"plus"},"user":{"email":"..."},"sessionToken":"..."}'
          class="input font-mono text-xs"
        />
      </div>

      <div
        v-if="importPreview.error"
        class="rounded-control border border-destructive/30 bg-destructive/10 px-3.5 py-2.5 text-xs text-destructive"
      >
        {{ importPreview.error }}
      </div>
      <div
        v-else-if="importPreview.items.length > 0"
        class="space-y-2 rounded-card border border-emerald-500/25 bg-emerald-500/10 p-3.5"
      >
        <div class="text-xs font-semibold text-emerald-700 dark:text-emerald-300">
          已自动识别 {{ importPreview.items.length }} 个 ChatGPT 账号
        </div>
        <div class="max-h-36 space-y-1.5 overflow-y-auto">
          <div
            v-for="(item, idx) in importPreview.items"
            :key="idx"
            class="flex flex-wrap items-center justify-between gap-2 rounded-control border border-border bg-card px-3 py-2 text-xs"
          >
            <div class="min-w-0">
              <span class="font-semibold text-foreground">{{ item.email || item.accountId || `账号 #${idx + 1}` }}</span>
              <span v-if="item.accountId" class="ml-2 font-mono text-[11px] text-muted-foreground">
                {{ item.accountId.slice(0, 12) }}...
              </span>
            </div>
            <div class="flex items-center gap-1.5 font-mono text-[11px]">
              <span
                v-if="item.planType"
                class="rounded border border-info/25 bg-info/10 px-1.5 py-0.5 uppercase text-info"
              >
                {{ item.planType }}
              </span>
              <span v-if="item.structure" class="rounded border border-border bg-muted px-1.5 py-0.5 text-muted-foreground">
                {{ item.structure }}
              </span>
              <span v-if="item.hasRefresh" class="text-emerald-600 dark:text-emerald-400">OAuth</span>
              <span v-else-if="item.hasSession" class="text-sky-600 dark:text-sky-400">Session</span>
            </div>
          </div>
        </div>
      </div>

      <div>
        <label class="input-label">绑定账号分组（仅显示 ChatGPT 平台分组）</label>
        <div
          v-if="chatgptGroups.length === 0"
          class="rounded-control border border-dashed border-border bg-muted/20 p-3 text-xs text-muted-foreground"
        >
          当前暂无 ChatGPT 平台分组，请先在「账号分组」创建。
        </div>
        <div v-else class="flex flex-wrap gap-2 rounded-control border border-border bg-muted/20 p-3">
          <label
            v-for="g in chatgptGroups"
            :key="g.id"
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-control border px-2.5 py-1 text-xs transition-colors"
            :class="
              importForm.group_ids.includes(g.id)
                ? 'border-primary bg-accent text-foreground font-medium'
                : 'border-border bg-card text-muted-foreground'
            "
          >
            <input v-model="importForm.group_ids" type="checkbox" :value="g.id" class="accent-primary" />
            <span>{{ g.name }}</span>
          </label>
        </div>
      </div>

      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-3">
        <div>
          <label class="input-label">绑定代理</label>
          <UiSelect
            :model-value="importForm.proxy_id"
            :options="proxySelectOptions"
            @update:model-value="(v) => (importForm.proxy_id = Number(v))"
          />
        </div>
        <div>
          <label class="input-label" title="数值越小越优先调度">优先级</label>
          <input v-model.number="importForm.priority" type="number" min="1" placeholder="越小越优先" class="input num" />
        </div>
        <div>
          <label class="input-label">并发槽位</label>
          <input v-model.number="importForm.concurrency" type="number" min="1" class="input num" />
        </div>
      </div>

      <UiSwitch
        v-model="importForm.update_existing"
        label="按 Account ID / 邮箱去重更新"
        description="若已存在相同账号，自动更新凭证而不重复创建"
      />
    </div>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="importOpen = false">取消</button>
      <button
        type="button"
        class="btn-primary btn-sm"
        :disabled="saving || !importForm.raw_json.trim() || !!importPreview.error"
        @click="submitImport"
      >
        {{ saving ? '导入中...' : `确认导入${importPreview.items.length > 0 ? ` (${importPreview.items.length})` : ''}` }}
      </button>
    </template>
  </BaseModal>

  <!-- Create / Edit Account Modal -->
  <BaseModal
    :show="modalOpen"
    :title="editingId ? '编辑上游账号' : `添加 ${selectedPlatformLabel} 账号`"
    width="lg"
    :dirty="isEditDirty"
    @close="modalOpen = false"
  >
    <form id="account-edit-form" class="space-y-4" @submit.prevent="saveAccount">
      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
        <div>
          <label class="input-label">账号名称</label>
          <input v-model.trim="form.name" type="text" placeholder="留空自动使用邮箱或随机名" class="input" />
        </div>
        <div>
          <label class="input-label">平台 *</label>
          <UiSelect
            :model-value="form.platform"
            :options="platformOptions"
            @update:model-value="onFormPlatformChange"
          />
        </div>
      </div>

      <div>
        <label class="input-label">所属账号分组（支持多选）</label>
        <div
          v-if="groupsForSelectedPlatform.length === 0"
          class="rounded-control border border-dashed border-border bg-muted/20 p-3 text-xs text-muted-foreground"
        >
          当前暂无归属平台 <code class="font-mono">{{ form.platform }}</code> 的账号分组，请先在「账号分组」创建该平台分组。
        </div>
        <div v-else class="flex flex-wrap gap-2 rounded-control border border-border bg-muted/20 p-3">
          <label
            v-for="g in groupsForSelectedPlatform"
            :key="g.id"
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-control border px-2.5 py-1 text-xs transition-colors"
            :class="
              form.group_ids.includes(g.id)
                ? 'border-primary bg-accent text-foreground font-medium'
                : 'border-border bg-card text-muted-foreground'
            "
          >
            <input v-model="form.group_ids" type="checkbox" :value="g.id" class="accent-primary" />
            <span>{{ g.name }}</span>
          </label>
        </div>
      </div>

      <!-- Built-in ChatGPT Credential Form -->
      <template v-if="form.platform === 'chatgpt'">
        <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
          <div>
            <label class="input-label">绑定代理</label>
            <UiSelect
              :model-value="form.proxy_id"
              :options="proxySelectOptions"
              @update:model-value="(v) => (form.proxy_id = Number(v))"
            />
          </div>
          <div>
            <label class="input-label">关联邮箱</label>
            <input v-model.trim="form.email" type="email" placeholder="account@example.com（可选）" class="input" />
          </div>
        </div>

        <div>
          <label class="input-label">
            {{ editingId ? 'Access Token（留空保持原凭证）' : 'Access Token *（也可直接粘贴 /api/auth/session JSON 自动解析）' }}
          </label>
          <textarea
            v-model.trim="form.access_token"
            rows="2"
            :required="!editingId"
            placeholder="eyJhbGci... 或直接粘贴 /api/auth/session JSON"
            class="input font-mono text-xs"
            @input="tryAutoParseSessionInAccessToken"
          />
        </div>

        <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
          <div>
            <label class="input-label">Refresh Token（可选，OAuth 自动续期）</label>
            <textarea v-model.trim="form.refresh_token" rows="2" placeholder="rt_..." class="input font-mono text-xs" />
          </div>
          <div>
            <label class="input-label">Session Token（可选，Session 自动续期）</label>
            <textarea v-model.trim="form.session_token" rows="2" placeholder="eyJhbGciOiJkaXIi..." class="input font-mono text-xs" />
          </div>
        </div>

        <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-3">
          <div>
            <label class="input-label">Team User ID</label>
            <input v-model.trim="form.team_user_id" type="text" placeholder="Chatgpt-Account-Id" class="input font-mono text-xs" />
          </div>
          <div>
            <label class="input-label">PUID Cookie</label>
            <input v-model.trim="form.puid" type="text" placeholder="_puid（可选）" class="input font-mono text-xs" />
          </div>
          <div>
            <label class="input-label">Account ID</label>
            <input v-model.trim="form.account_id" type="text" placeholder="UUID（可选）" class="input font-mono text-xs" />
          </div>
        </div>
      </template>

      <!-- External Plugin Dynamic Credential Schema Form -->
      <template v-else>
        <div>
          <label class="input-label">绑定代理</label>
          <UiSelect
            :model-value="form.proxy_id"
            :options="proxySelectOptions"
            @update:model-value="(v) => (form.proxy_id = Number(v))"
          />
        </div>

        <template v-if="activeCredentialSchema.length > 0">
          <div v-for="field in activeCredentialSchema" :key="field.key">
            <template v-if="field.type === 'boolean'">
              <div class="rounded-control border border-border bg-muted/20 p-3">
                <UiSwitch
                  :model-value="getSchemaFieldValue(field) === 'true' || getSchemaFieldValue(field) === '1'"
                  :label="field.label"
                  @update:model-value="(v) => setSchemaFieldValue(field, v ? 'true' : 'false')"
                />
                <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
              </div>
            </template>

            <template v-else-if="field.type === 'select'">
              <label class="input-label">
                {{ field.label }}
                <span v-if="field.required" class="text-destructive">*</span>
              </label>
              <UiSelect
                :model-value="getSchemaFieldValue(field)"
                :options="(field.options || []).map((o) => ({ label: o.label, value: o.value }))"
                @update:model-value="(v) => setSchemaFieldValue(field, String(v))"
              />
              <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
            </template>

            <template v-else-if="field.type === 'textarea'">
              <label class="input-label">
                {{ field.label }}
                <span v-if="field.required && !isAccountFieldSecretConfigured(field)" class="text-destructive">*</span>
                <span v-if="isAccountFieldSecretConfigured(field)" class="ml-1 text-emerald-600 dark:text-emerald-400">
                  (已配置，留空保持原凭证)
                </span>
              </label>
              <textarea
                :value="getSchemaFieldValue(field)"
                rows="2"
                :required="Boolean(field.required && !isAccountFieldSecretConfigured(field))"
                :placeholder="isAccountFieldSecretConfigured(field) ? '留空保持原值' : field.placeholder || ''"
                class="input font-mono text-xs"
                @input="(e) => setSchemaFieldValue(field, (e.target as HTMLTextAreaElement).value)"
              />
              <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
            </template>

            <template v-else-if="field.type === 'password' || field.secret">
              <label class="input-label">
                {{ field.label }}
                <span v-if="field.required && !isAccountFieldSecretConfigured(field)" class="text-destructive">*</span>
                <span v-if="isAccountFieldSecretConfigured(field)" class="ml-1 text-emerald-600 dark:text-emerald-400">
                  (已配置，留空保持原凭证)
                </span>
              </label>
              <input
                :value="getSchemaFieldValue(field)"
                type="password"
                :required="Boolean(field.required && !isAccountFieldSecretConfigured(field))"
                :placeholder="isAccountFieldSecretConfigured(field) ? '留空保持已保存凭证' : field.placeholder || ''"
                class="input font-mono text-xs"
                @input="(e) => setSchemaFieldValue(field, (e.target as HTMLInputElement).value)"
              />
              <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
            </template>

            <template v-else>
              <label class="input-label">
                {{ field.label }}
                <span v-if="field.required" class="text-destructive">*</span>
              </label>
              <input
                :value="getSchemaFieldValue(field)"
                :type="field.type === 'url' ? 'url' : field.type === 'number' ? 'number' : 'text'"
                :required="Boolean(field.required)"
                :placeholder="field.placeholder || ''"
                class="input font-mono text-xs"
                @input="(e) => setSchemaFieldValue(field, (e.target as HTMLInputElement).value)"
              />
              <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
            </template>
          </div>
        </template>

        <template v-else>
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label class="input-label">上游 Base URL</label>
              <input v-model.trim="form.base_url" type="url" placeholder="https://api.example.com/v1" class="input font-mono text-xs" />
            </div>
            <div>
              <label class="input-label">API Key / Access Token</label>
              <input v-model.trim="form.access_token" type="password" placeholder="sk-..." class="input font-mono text-xs" />
            </div>
          </div>
        </template>
      </template>

      <div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-4">
        <div>
          <label class="input-label">优先级</label>
          <input v-model.number="form.priority" type="number" min="1" placeholder="越小越优先" class="input num" />
        </div>
        <div>
          <label class="input-label">并发槽位</label>
          <input v-model.number="form.concurrency" type="number" min="1" class="input num" />
        </div>
        <div>
          <label class="input-label">状态</label>
          <UiSelect
            :model-value="form.status"
            :options="formStatusOptions"
            @update:model-value="(v) => (form.status = String(v))"
          />
        </div>
        <div class="flex h-10 items-center">
          <UiSwitch v-model="form.schedulable" label="允许调度" />
        </div>
      </div>

      <div>
        <label class="input-label">备注</label>
        <input v-model.trim="form.notes" type="text" class="input" />
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="modalOpen = false">取消</button>
      <button type="submit" form="account-edit-form" class="btn-primary btn-sm" :disabled="saving">
        {{ saving ? '保存中...' : '保存账号' }}
      </button>
    </template>
  </BaseModal>

  <!-- Batch Update Modal -->
  <BaseModal :show="batchModalOpen" :title="`批量更新 (${selectedIds.length} 个账号)`" width="md" @close="batchModalOpen = false">
    <div class="space-y-4">
      <div>
        <label class="input-label">批量绑定代理（可选）</label>
        <UiSelect
          :model-value="batchForm.proxy_id"
          :options="batchProxyOptions"
          @update:model-value="(v) => (batchForm.proxy_id = Number(v))"
        />
      </div>
      <div>
        <label class="input-label">批量重置分组（勾选后将覆盖所选账号的分组）</label>
        <div
          v-if="selectedBatchPlatform === null"
          class="rounded-control border border-dashed border-border bg-muted/20 p-3 text-xs text-muted-foreground"
        >
          所选账号包含多个不同平台，仅支持批量修改代理；如需批量重置分组，请先按单一平台筛选后勾选。
        </div>
        <div
          v-else-if="batchSelectableGroups.length === 0"
          class="rounded-control border border-dashed border-border bg-muted/20 p-3 text-xs text-muted-foreground"
        >
          当前平台 <code class="font-mono">{{ selectedBatchPlatform }}</code> 暂无可选账号分组。
        </div>
        <div v-else class="flex flex-wrap gap-2 rounded-control border border-border bg-muted/20 p-3">
          <label
            v-for="g in batchSelectableGroups"
            :key="g.id"
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-control border px-2.5 py-1 text-xs"
            :class="
              batchForm.group_ids.includes(g.id)
                ? 'border-primary bg-accent text-foreground font-medium'
                : 'border-border bg-card text-muted-foreground'
            "
          >
            <input v-model="batchForm.group_ids" type="checkbox" :value="g.id" class="accent-primary" />
            <span>{{ g.name }}</span>
          </label>
        </div>
      </div>
    </div>
    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="batchModalOpen = false">取消</button>
      <button type="button" class="btn-primary btn-sm" @click="submitBatchUpdate">应用更改</button>
    </template>
  </BaseModal>

  <ConfirmDialog
    :show="!!deleteTarget"
    title="删除上游账号"
    :message="`确认永久删除账号「${deleteTarget?.name}」？`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="deleteTarget = null"
    @confirm="confirmDelete"
  />

  <ConfirmDialog
    :show="batchDeleteConfirm"
    title="批量删除上游账号"
    :message="`确认永久删除已选中的 ${selectedIds.length} 个上游账号？此操作不可撤销。`"
    confirm-text="确认删除"
    :loading="saving"
    @cancel="batchDeleteConfirm = false"
    @confirm="batchDelete"
  />
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { adminApi } from '@/api/admin'
import BaseModal from '@/components/common/BaseModal.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
import SegmentedPillGroup from '@/components/ui/SegmentedPillGroup.vue'
import UiSelect from '@/components/ui/UiSelect.vue'
import UiSwitch from '@/components/ui/UiSwitch.vue'
import { useToastStore } from '@/stores/toast'
import type { Account, Group, PlatformDescriptor, ProxyItem, SchemaField } from '@/types/api'
import { formatDateTime, formatRelativeTime } from '@/utils/format'

const VIEW_MODE_KEY = 'chat2api_accounts_view_mode'

const route = useRoute()
const router = useRouter()
const toast = useToastStore()

const loading = ref(false)
const saving = ref(false)
const busyIds = ref<Set<number>>(new Set())
const items = ref<Account[]>([])
const allGroups = ref<Group[]>([])
const allProxies = ref<ProxyItem[]>([])
const platforms = ref<PlatformDescriptor[]>([])
const page = ref(1)
const pageSize = ref(20)
const pages = ref(1)
const total = ref(0)
const selectedIds = ref<number[]>([])
const filters = reactive({ search: '', status: '', platform: '', group_id: 0 })

const savedMode = localStorage.getItem(VIEW_MODE_KEY)
const viewMode = ref<'cards' | 'table'>(savedMode === 'table' ? 'table' : 'cards')

watch(viewMode, (m) => {
  localStorage.setItem(VIEW_MODE_KEY, m)
})

// Clear hidden selections whenever filter criteria change (Review Focus #5)
watch([() => filters.group_id, () => filters.status, () => filters.platform], () => {
  selectedIds.value = []
})

const modalOpen = ref(false)
const editingId = ref<number | null>(null)
const editingAccount = ref<Account | null>(null)
const editSnapshot = ref('')
const deleteTarget = ref<Account | null>(null)
const batchDeleteConfirm = ref(false)

const form = reactive({
  name: '',
  notes: '',
  platform: 'chatgpt',
  group_ids: [] as number[],
  proxy_id: 0,
  email: '',
  base_url: '',
  access_token: '',
  refresh_token: '',
  session_token: '',
  account_id: '',
  team_user_id: '',
  puid: '',
  extra: {} as Record<string, string>,
  priority: 50,
  concurrency: 3,
  status: 'active',
  schedulable: true,
})

const isEditDirty = computed(() => modalOpen.value && JSON.stringify(form) !== editSnapshot.value)

watch(modalOpen, (open) => {
  if (!open) {
    form.access_token = ''
    form.refresh_token = ''
    form.session_token = ''
    form.puid = ''
    form.extra = {}
    editSnapshot.value = ''
  }
})

const importOpen = ref(false)
const importForm = reactive({
  raw_json: '',
  group_ids: [] as number[],
  proxy_id: 0,
  priority: 50,
  concurrency: 3,
  update_existing: true,
})

watch(importOpen, (open) => {
  if (!open) {
    importForm.raw_json = ''
  }
})

const statusFilterOptions = [
  { label: '全部', value: '' },
  { label: '正常', value: 'active' },
  { label: '异常', value: 'error' },
  { label: '停用', value: 'inactive' },
]

const viewModeOptions = [
  { label: '卡片', value: 'cards', icon: 'layoutGrid' },
  { label: '列表', value: 'table', icon: 'list' },
]

const groupFilterOptions = computed(() => [
  { label: '全部分组', value: 0 },
  ...allGroups.value.map((g) => ({ label: g.name, value: g.id })),
])

const proxySelectOptions = computed(() => [
  { label: '不绑定（全局 / 直连）', value: 0 },
  ...allProxies.value.map((p) => ({
    label: `${p.name}${p.status !== 'active' ? ' [已停用]' : ''}`,
    value: p.id,
    description: `${p.protocol}://${p.host}:${p.port}`,
  })),
])

const batchProxyOptions = computed(() => [
  { label: '保持不变', value: -1 },
  { label: '解除代理绑定', value: 0 },
  ...allProxies.value.map((p) => ({
    label: p.name,
    value: p.id,
    description: `${p.protocol}://${p.host}:${p.port}`,
  })),
])

const platformOptions = computed(() =>
  platforms.value.length > 0
    ? platforms.value.map((p) => ({ label: p.display_name, value: p.kind }))
    : [{ label: 'ChatGPT (Web)', value: 'chatgpt' }],
)

const platformFilterOptions = computed(() => [
  { label: '全部平台', value: '' },
  ...platformOptions.value,
])

function platformByKind(kind: string): PlatformDescriptor | undefined {
  return platforms.value.find((p) => p.kind === kind)
}

const selectedPlatformDescriptor = computed(() => platformByKind(form.platform))
const selectedPlatformLabel = computed(() => selectedPlatformDescriptor.value?.display_name || form.platform)
const activeCredentialSchema = computed<SchemaField[]>(() => selectedPlatformDescriptor.value?.credential_schema || [])

const groupsForSelectedPlatform = computed(() =>
  allGroups.value.filter((g) => (g.platform || 'chatgpt') === form.platform),
)

const chatgptGroups = computed(() =>
  allGroups.value.filter((g) => (g.platform || 'chatgpt') === 'chatgpt'),
)

const selectedBatchPlatform = computed<string | null>(() => {
  const selectedAccounts = items.value.filter((a) => selectedIds.value.includes(a.id))
  if (selectedAccounts.length === 0) return ''
  const firstPlat = selectedAccounts[0]?.platform || 'chatgpt'
  for (const a of selectedAccounts) {
    if ((a.platform || 'chatgpt') !== firstPlat) return null
  }
  return firstPlat
})

const batchSelectableGroups = computed(() => {
  if (!selectedBatchPlatform.value) return []
  return allGroups.value.filter((g) => (g.platform || 'chatgpt') === selectedBatchPlatform.value)
})

function canRefreshAccount(a: Account): boolean {
  if (!a.platform || a.platform === 'chatgpt') {
    return Boolean(a.has_refresh_token || a.has_session_token)
  }
  return Boolean(platformByKind(a.platform)?.capabilities?.refresh)
}

function applyCredentialSchemaDefaults(kind: string) {
  const nextExtra: Record<string, string> = {}
  const desc = platformByKind(kind)
  for (const field of desc?.credential_schema || []) {
    const target = (field.target || 'extra').toLowerCase()
    if (target === 'extra' && field.default !== undefined && field.default !== null) {
      nextExtra[field.key] = String(field.default)
    }
  }
  form.extra = nextExtra
}

function onFormPlatformChange(val: string | number) {
  const nextPlat = String(val)
  if (nextPlat === form.platform) return
  form.platform = nextPlat
  const matchedGroups = allGroups.value.filter((g) => (g.platform || 'chatgpt') === nextPlat)
  const validGroupIds = new Set(matchedGroups.map((g) => g.id))
  const kept = form.group_ids.filter((gid) => validGroupIds.has(gid))
  if (!editingId.value) {
    applyCredentialSchemaDefaults(nextPlat)
    form.group_ids = kept.length > 0 ? kept : matchedGroups[0] ? [matchedGroups[0].id] : []
  } else {
    form.group_ids = kept
  }
}

function getSchemaFieldValue(field: SchemaField): string {
  const target = (field.target || 'extra').toLowerCase()
  switch (target) {
    case 'access_token':
      return form.access_token
    case 'refresh_token':
      return form.refresh_token
    case 'session_token':
      return form.session_token
    case 'base_url':
      return form.base_url
    case 'email':
      return form.email
    case 'account_id':
      return form.account_id
    case 'team_user_id':
      return form.team_user_id
    default:
      return form.extra[field.key] ?? ''
  }
}

function setSchemaFieldValue(field: SchemaField, rawVal: string) {
  const target = (field.target || 'extra').toLowerCase()
  switch (target) {
    case 'access_token':
      form.access_token = rawVal
      break
    case 'refresh_token':
      form.refresh_token = rawVal
      break
    case 'session_token':
      form.session_token = rawVal
      break
    case 'base_url':
      form.base_url = rawVal
      break
    case 'email':
      form.email = rawVal
      break
    case 'account_id':
      form.account_id = rawVal
      break
    case 'team_user_id':
      form.team_user_id = rawVal
      break
    default:
      form.extra = { ...form.extra, [field.key]: rawVal }
      break
  }
}

function isAccountFieldSecretConfigured(field: SchemaField): boolean {
  if (!editingId.value || !editingAccount.value || (!field.secret && field.type !== 'password')) {
    return false
  }
  const target = (field.target || 'extra').toLowerCase()
  if (target === 'access_token') return Boolean(editingAccount.value.has_access_token)
  if (target === 'refresh_token') return Boolean(editingAccount.value.has_refresh_token)
  if (target === 'session_token') return Boolean(editingAccount.value.has_session_token)
  return Boolean(editingAccount.value.secret_extra_configured?.includes(field.key))
}

function setBusy(id: number, busy: boolean) {
  const next = new Set(busyIds.value)
  if (busy) next.add(id)
  else next.delete(id)
  busyIds.value = next
}

function isBusy(id: number): boolean {
  return busyIds.value.has(id)
}

function isRateLimited(a: Account): boolean {
  return !!a.rate_limited_until && a.rate_limited_until > Math.floor(Date.now() / 1000)
}

function cardSurfaceClass(a: Account): string {
  if (a.status === 'error') return 'border-destructive/45 bg-destructive/[0.03]'
  if (isRateLimited(a)) return 'border-amber-500/45 bg-amber-500/[0.03]'
  if (a.status === 'inactive' || !a.schedulable) return 'border-border bg-muted/35'
  return 'border-border bg-card hover:border-ring/45 hover:shadow-raised'
}

function avatarToneClass(a: Account): string {
  if (a.status === 'error') return 'border-destructive/30 bg-destructive/10 text-destructive'
  if (isRateLimited(a)) return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
  if (a.status === 'inactive' || !a.schedulable) return 'border-border bg-muted text-muted-foreground'
  return 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
}

interface PreviewItem {
  email: string
  accountId: string
  planType: string
  structure: string
  hasRefresh: boolean
  hasSession: boolean
}

function parsePreviewEntry(obj: Record<string, unknown>): PreviewItem | null {
  const tokens = (obj.tokens || {}) as Record<string, unknown>
  const access = String(obj.accessToken || obj.access_token || tokens.access_token || '').trim()
  if (!access) return null
  const acc = (obj.account || {}) as Record<string, unknown>
  const usr = (obj.user || {}) as Record<string, unknown>
  return {
    email: String(usr.email || obj.email || '').trim(),
    accountId: String(acc.id || obj.account_id || tokens.account_id || '').trim(),
    planType: String(acc.planType || '').trim(),
    structure: String(acc.structure || '').trim(),
    hasRefresh: Boolean(obj.refreshToken || obj.refresh_token || tokens.refresh_token),
    hasSession: Boolean(obj.sessionToken || obj.session_token),
  }
}

const importPreview = computed<{ items: PreviewItem[]; error: string }>(() => {
  const raw = importForm.raw_json.trim()
  if (!raw) return { items: [], error: '' }
  try {
    let objs: Record<string, unknown>[] = []
    if (raw.startsWith('[')) {
      const arr = JSON.parse(raw)
      if (!Array.isArray(arr)) return { items: [], error: 'JSON 数组格式不正确' }
      objs = arr
    } else {
      try {
        objs = [JSON.parse(raw)]
      } catch {
        objs = raw
          .split('\n')
          .map((l) => l.trim())
          .filter(Boolean)
          .map((l) => JSON.parse(l))
      }
    }
    const parsed: PreviewItem[] = []
    for (let i = 0; i < objs.length; i++) {
      const p = parsePreviewEntry(objs[i] || {})
      if (!p) return { items: [], error: `第 ${i + 1} 条缺少 accessToken / access_token 字段` }
      parsed.push(p)
    }
    return { items: parsed, error: parsed.length === 0 ? '未找到有效账号对象' : '' }
  } catch {
    return { items: [], error: 'JSON 语法无效，请粘贴完整的 /api/auth/session 响应内容' }
  }
})

function tryAutoParseSessionInAccessToken() {
  const raw = form.access_token.trim()
  if (!raw.startsWith('{') || !raw.endsWith('}')) return
  try {
    const obj = JSON.parse(raw) as Record<string, unknown>
    const tokens = (obj.tokens || {}) as Record<string, unknown>
    const access = String(obj.accessToken || obj.access_token || tokens.access_token || '').trim()
    if (!access) return
    const acc = (obj.account || {}) as Record<string, unknown>
    const usr = (obj.user || {}) as Record<string, unknown>
    form.access_token = access
    const rt = String(obj.refreshToken || obj.refresh_token || tokens.refresh_token || '').trim()
    if (rt) form.refresh_token = rt
    const st = String(obj.sessionToken || obj.session_token || '').trim()
    if (st) form.session_token = st
    const email = String(usr.email || obj.email || '').trim()
    if (email) {
      form.email = email
      if (!form.name) form.name = email
    }
    const accId = String(acc.id || obj.account_id || tokens.account_id || '').trim()
    if (accId) {
      form.account_id = accId
      const structure = String(acc.structure || '').toLowerCase()
      const planType = String(acc.planType || '').toLowerCase()
      if (structure === 'workspace' || planType === 'team' || planType === 'enterprise' || planType === 'business') {
        form.team_user_id = accId
      }
    }
    const plan = String(acc.planType || '').trim()
    const struct = String(acc.structure || '').trim()
    if (!form.notes && plan) {
      form.notes = struct ? `${plan} · ${struct}` : plan
    }
    toast.success('已自动识别并填充 ChatGPT Session 凭证')
  } catch {
    // ignore incomplete JSON while typing
  }
}

function openImport() {
  Object.assign(importForm, {
    raw_json: '',
    group_ids: chatgptGroups.value[0] ? [chatgptGroups.value[0].id] : [],
    proxy_id: 0,
    priority: 50,
    concurrency: 3,
    update_existing: true,
  })
  importOpen.value = true
}

function onImportFileSelect(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  const reader = new FileReader()
  reader.onload = () => {
    if (typeof reader.result === 'string') {
      importForm.raw_json = reader.result
    }
  }
  reader.readAsText(file)
  input.value = ''
}

async function submitImport() {
  if (!importForm.raw_json.trim() || importPreview.value.error) return
  saving.value = true
  try {
    const res = await adminApi.importAccounts({
      raw_json: importForm.raw_json,
      group_ids: importForm.group_ids,
      proxy_id: Number(importForm.proxy_id) || 0,
      priority: Math.max(1, Math.trunc(Number(importForm.priority) || 50)),
      concurrency: Math.max(1, Math.trunc(Number(importForm.concurrency) || 3)),
      update_existing: importForm.update_existing,
    })
    const parts: string[] = []
    if (res.created > 0) parts.push(`新增 ${res.created} 个`)
    if (res.updated > 0) parts.push(`更新 ${res.updated} 个`)
    if (res.errors?.length) parts.push(`失败 ${res.errors.length} 个`)
    if (res.errors?.length) {
      toast.warning(`导入部分失败（${parts.join('，')}）：${res.errors.slice(0, 3).join('；')}`)
    } else {
      toast.success(`导入完成：${parts.join('，') || '已完成'}`)
    }
    importOpen.value = false
    await load(1)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '导入失败')
  } finally {
    saving.value = false
  }
}

const batchModalOpen = ref(false)
const batchForm = reactive({ proxy_id: -1, group_ids: [] as number[] })

function openBatchModal() {
  Object.assign(batchForm, { proxy_id: -1, group_ids: [] })
  batchModalOpen.value = true
}

const allSelected = computed(() => items.value.length > 0 && items.value.every((a) => selectedIds.value.includes(a.id)))

function toggleAll(e: Event) {
  selectedIds.value = (e.target as HTMLInputElement).checked ? items.value.map((a) => a.id) : []
}

function onPlatformFilterChange(val: string | number) {
  filters.platform = String(val || '')
  void load(1)
}

function onGroupFilterChange(val: string | number) {
  filters.group_id = Number(val) || 0
  void load(1)
}

function onPageSizeChange(size: number) {
  pageSize.value = size
  void load(1)
}

let loadSeq = 0

async function load(p = page.value) {
  const seq = ++loadSeq
  loading.value = true
  try {
    const res = await adminApi.listAccounts({
      page: p,
      page_size: pageSize.value,
      search: filters.search || undefined,
      status: filters.status || undefined,
      platform: filters.platform || undefined,
      group_id: filters.group_id || undefined,
    })
    if (seq !== loadSeq) return
    items.value = res.items
    page.value = res.page
    pages.value = res.pages
    total.value = res.total
    selectedIds.value = []
  } catch (err) {
    if (seq !== loadSeq) return
    toast.error(err instanceof Error ? err.message : '加载账号失败')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function openCreate() {
  editingId.value = null
  editingAccount.value = null
  const defaultPlat = filters.platform || 'chatgpt'
  const matchedGroups = allGroups.value.filter((g) => (g.platform || 'chatgpt') === defaultPlat)
  Object.assign(form, {
    name: '',
    notes: '',
    platform: defaultPlat,
    group_ids: matchedGroups[0] ? [matchedGroups[0].id] : [],
    proxy_id: 0,
    email: '',
    base_url: '',
    access_token: '',
    refresh_token: '',
    session_token: '',
    account_id: '',
    team_user_id: '',
    puid: '',
    extra: {},
    priority: 50,
    concurrency: 3,
    status: 'active',
    schedulable: true,
  })
  applyCredentialSchemaDefaults(defaultPlat)
  editSnapshot.value = JSON.stringify(form)
  modalOpen.value = true
}

const formStatusOptions = computed(() => {
  const opts = [
    { label: '正常', value: 'active' },
    { label: '停用', value: 'inactive' },
  ]
  if (editingId.value && (form.status === 'error' || editingOriginalStatus.value === 'error')) {
    opts.push({ label: '异常（保留诊断与冷却）', value: 'error' })
  }
  return opts
})
const editingOriginalStatus = ref('')

function openEdit(a: Account) {
  editingId.value = a.id
  editingAccount.value = a
  editingOriginalStatus.value = a.status
  Object.assign(form, {
    name: a.name,
    notes: a.notes || '',
    platform: a.platform || 'chatgpt',
    group_ids: [...(a.group_ids || [])],
    proxy_id: a.proxy_id || 0,
    email: a.email || '',
    base_url: a.base_url || '',
    access_token: '',
    refresh_token: '',
    session_token: '',
    account_id: a.account_id || '',
    team_user_id: a.team_user_id || '',
    puid: a.puid || '',
    extra: { ...(a.extra || {}) },
    priority: a.priority || 50,
    concurrency: a.concurrency || 3,
    status: a.status,
    schedulable: a.schedulable,
  })
  editSnapshot.value = JSON.stringify(form)
  modalOpen.value = true
}

async function saveAccount() {
  saving.value = true
  try {
    const priority = Math.max(1, Math.trunc(Number(form.priority) || 50))
    const concurrency = Math.max(1, Math.trunc(Number(form.concurrency) || 3))
    const payload: Record<string, unknown> = {
      name: form.name,
      notes: form.notes,
      platform: form.platform,
      group_ids: form.group_ids,
      proxy_id: Number(form.proxy_id) || 0,
      email: form.email,
      base_url: form.base_url,
      account_id: form.account_id,
      team_user_id: form.team_user_id,
      puid: form.puid,
      priority,
      concurrency,
      schedulable: form.schedulable,
    }
    if (!editingId.value || form.status !== 'error') {
      payload.status = form.status
    }
    if (form.access_token) payload.access_token = form.access_token
    if (form.refresh_token) payload.refresh_token = form.refresh_token
    if (form.session_token) payload.session_token = form.session_token
    if (form.platform !== 'chatgpt') {
      payload.extra = { ...form.extra }
    }

    if (editingId.value) {
      await adminApi.updateAccount(editingId.value, payload)
      toast.success('账号已更新')
    } else {
      await adminApi.createAccount(payload)
      toast.success('账号已添加')
    }
    editSnapshot.value = JSON.stringify(form)
    modalOpen.value = false
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function testAcc(a: Account) {
  setBusy(a.id, true)
  try {
    const res = await adminApi.testAccount(a.id)
    if (res.ok) {
      toast.success(
        res.refreshed
          ? `账号「${a.name}」已自动续期且测活正常 (${res.latency_ms}ms)`
          : `账号「${a.name}」测活正常 (${res.latency_ms}ms)`,
      )
    } else {
      toast.error(`账号「${a.name}」测活失败：${res.error}`)
    }
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '测活请求失败')
  } finally {
    setBusy(a.id, false)
  }
}

async function refreshAcc(a: Account) {
  setBusy(a.id, true)
  try {
    await adminApi.refreshAccount(a.id)
    toast.success(`账号「${a.name}」Token 已刷新`)
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '刷新失败')
  } finally {
    setBusy(a.id, false)
  }
}

async function clearErr(a: Account) {
  try {
    await adminApi.clearAccountError(a.id)
    toast.success('已清除异常状态')
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '操作失败')
  }
}

async function clearRL(a: Account) {
  try {
    await adminApi.clearAccountRateLimit(a.id)
    toast.success('已解除限流冷却')
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '操作失败')
  }
}

async function toggleSchedulable(a: Account) {
  try {
    await adminApi.setAccountSchedulable(a.id, !a.schedulable)
    toast.success(a.schedulable ? '已暂停调度' : '已恢复调度')
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '操作失败')
  }
}

async function submitBatchUpdate() {
  if (saving.value) return
  if (batchForm.proxy_id < 0 && batchForm.group_ids.length === 0) {
    toast.warning('请至少选择要批量修改的代理或分组')
    return
  }
  const payload: Record<string, unknown> = { ids: selectedIds.value }
  if (batchForm.proxy_id >= 0) payload.proxy_id = batchForm.proxy_id
  if (batchForm.group_ids.length > 0) payload.group_ids = batchForm.group_ids
  saving.value = true
  try {
    const res = await adminApi.batchUpdateAccounts(payload)
    toast.success(`已批量更新 ${res.updated} 个账号`)
    batchModalOpen.value = false
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '批量更新失败')
  } finally {
    saving.value = false
  }
}

async function batchDelete() {
  if (saving.value) return
  saving.value = true
  try {
    const res = await adminApi.batchDeleteAccounts(selectedIds.value)
    toast.success(`已删除 ${res.deleted} 个账号`)
    batchDeleteConfirm.value = false
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '批量删除失败')
  } finally {
    saving.value = false
  }
}

async function confirmDelete() {
  if (!deleteTarget.value || saving.value) return
  saving.value = true
  try {
    await adminApi.deleteAccount(deleteTarget.value.id)
    toast.success('账号已删除')
    deleteTarget.value = null
    await load()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败')
  } finally {
    saving.value = false
  }
}

onMounted(async () => {
  try {
    const [g, pr, pl] = await Promise.all([
      adminApi.listAllGroups(),
      adminApi.listAllProxies(),
      adminApi.getPlatforms(),
      load(1),
    ])
    allGroups.value = g
    allProxies.value = pr
    platforms.value = pl.filter((item) => item.enabled)
    if (route.query.action === 'import') {
      openImport()
      void router.replace({ query: {} })
    }
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载初始化数据失败')
  }
})
</script>
