<template>
  <div class="space-y-5">
    <PageHeader
      title="平台插件中心"
      description="对齐 CLIProxyAPI 插件化架构：即插即用安装外部上游平台（本地子进程 .zip / URL / CPA 插件商店 / 远程 HTTP），无需改动核心代码"
      :refreshing="loading"
      :show-refresh="true"
      @refresh="reloadCurrent"
    >
      <template #actions>
        <button type="button" class="btn-secondary h-9 px-3 text-xs" @click="openStoreSourceModal">
          <Icon name="globe" size="xs" /> 商店源配置
        </button>
        <button type="button" class="btn-primary h-9 px-3.5 text-xs" @click="openInstallModal">
          <Icon name="plus" size="xs" /> 安装外部插件
        </button>
      </template>
    </PageHeader>

    <div class="page-tab-bar sticky top-0 z-20">
      <button
        type="button"
        class="page-tab"
        :class="{ 'page-tab-active': tab === 'installed' }"
        @click="switchTab('installed')"
      >
        已安装插件
        <span class="num ml-1.5 rounded-full border border-border bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
          {{ plugins.length }}
        </span>
      </button>
      <button
        type="button"
        class="page-tab"
        :class="{ 'page-tab-active': tab === 'store' }"
        @click="switchTab('store')"
      >
        插件商店
        <span
          v-if="storeItems.length > 0"
          class="num ml-1.5 rounded-full border border-border bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground"
        >
          {{ storeItems.length }}
        </span>
      </button>
    </div>

    <!-- Installed Plugins Tab -->
    <div v-if="tab === 'installed'" class="space-y-4">
      <div v-if="loading && plugins.length === 0" class="grid gap-4 [grid-template-columns:repeat(auto-fill,minmax(min(100%,24rem),1fr))]">
        <div v-for="n in 3" :key="n" class="h-56 animate-pulse rounded-card border border-border bg-muted/45" />
      </div>

      <div v-else class="grid gap-4 [grid-template-columns:repeat(auto-fill,minmax(min(100%,24rem),1fr))]">
        <article
          v-for="p in plugins"
          :key="p.id"
          class="card flex flex-col justify-between p-5 transition-all"
          :class="pluginCardSurfaceClass(p)"
        >
          <div class="space-y-3.5">
            <!-- Top header -->
            <div class="flex items-start justify-between gap-3">
              <div class="flex min-w-0 items-start gap-3">
                <span
                  class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border text-sm font-semibold"
                  :class="
                    p.status === 'error'
                      ? 'border-destructive/30 bg-destructive/10 text-destructive'
                      : p.enabled && p.status === 'active'
                        ? 'border-primary/25 bg-primary/10 text-primary'
                        : 'border-border bg-muted text-muted-foreground'
                  "
                >
                  <Icon :name="p.built_in ? 'sparkles' : p.runtime === 'remote' ? 'globe' : 'layers'" size="sm" />
                </span>
                <div class="min-w-0">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <h2 class="truncate text-sm font-semibold text-foreground" :title="p.display_name">
                      {{ p.display_name }}
                    </h2>
                    <span class="rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
                      {{ p.kind }}
                    </span>
                    <span class="num rounded border border-border/80 bg-muted/50 px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                      {{ p.built_in ? '内置' : `v${p.version}` }}
                    </span>
                  </div>
                  <div class="mt-1 flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
                    <span>{{ runtimeLabel(p) }}</span>
                    <span v-if="p.author">· {{ p.author }}</span>
                  </div>
                </div>
              </div>

              <div class="flex shrink-0 items-center gap-2.5">
                <StatusBadge :status="p.status === 'disabled' ? 'inactive' : p.status" :text="statusLabel(p)" />
                <UiSwitch
                  :model-value="p.enabled"
                  :disabled="p.built_in || isBusy(p.id)"
                  :title="p.built_in ? '宿主内置平台常驻启用' : p.enabled ? '停用该插件' : '启用该插件'"
                  @update:model-value="(val) => togglePluginEnabled(p, val)"
                />
              </div>
            </div>

            <!-- Description -->
            <p class="text-xs leading-relaxed text-muted-foreground">
              {{ p.description || '标准 OpenAI Responses API 兼容平台插件' }}
            </p>

            <!-- Capabilities Badges -->
            <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
              <span
                v-if="p.capabilities?.responses"
                class="rounded-md border border-primary/20 bg-primary/10 px-2 py-0.5 font-medium text-primary"
              >
                Responses
              </span>
              <span
                v-if="p.capabilities?.chat"
                class="rounded-md border border-border bg-muted/65 px-2 py-0.5 text-foreground"
              >
                Chat 转换
              </span>
              <span
                v-if="p.capabilities?.streaming"
                class="rounded-md border border-emerald-500/25 bg-emerald-500/10 px-2 py-0.5 text-emerald-700 dark:text-emerald-300"
              >
                流式 SSE
              </span>
              <span
                v-if="p.capabilities?.tools"
                class="rounded-md border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 text-sky-700 dark:text-sky-300"
              >
                Tool Calling
              </span>
              <span
                v-if="p.capabilities?.models"
                class="rounded-md border border-border bg-muted/60 px-2 py-0.5 text-muted-foreground"
              >
                动态模型
              </span>
              <span
                v-if="p.capabilities?.refresh"
                class="rounded-md border border-amber-500/25 bg-amber-500/10 px-2 py-0.5 text-amber-700 dark:text-amber-300"
              >
                自动续期
              </span>
            </div>

            <!-- Stats strip -->
            <div class="num grid grid-cols-3 gap-2 rounded-control border border-border/70 bg-muted/30 px-3 py-2 text-[11px]">
              <div>
                <div class="text-muted-foreground">绑定分组</div>
                <div class="mt-0.5 font-mono font-medium text-foreground">{{ p.bound_groups }} 个</div>
              </div>
              <div>
                <div class="text-muted-foreground">绑定账号</div>
                <div class="mt-0.5 font-mono font-medium text-foreground">{{ p.bound_accounts }} 个</div>
              </div>
              <div>
                <div class="text-muted-foreground">{{ p.runtime === 'process' && p.pid ? '进程运行时长' : '接入来源' }}</div>
                <div class="mt-0.5 truncate font-mono font-medium text-foreground">
                  {{ p.runtime === 'process' && p.pid ? formatUptime(p.uptime_sec || 0) : sourceLabel(p.source) }}
                </div>
              </div>
            </div>

            <!-- Error message if crashed/unhealthy -->
            <div
              v-if="p.last_error"
              class="rounded-control border border-destructive/30 bg-destructive/10 px-3 py-2 font-mono text-[11px] leading-relaxed text-destructive"
            >
              {{ p.last_error }}
            </div>
          </div>

          <!-- Footer actions -->
          <div class="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-border/70 pt-3">
            <div class="text-[11px] text-muted-foreground">
              <template v-if="p.built_in">宿主内置核心引擎</template>
              <template v-else-if="p.endpoint_url">
                <span class="font-mono">{{ p.endpoint_url }}</span>
              </template>
              <template v-else>独立隔离进程 · HTTP+SSE</template>
            </div>

            <div class="flex flex-wrap items-center gap-1">
              <RouterLink
                v-if="p.enabled && p.status === 'active'"
                to="/admin/accounts"
                draggable="false"
                class="btn-ghost btn-xs"
              >
                管理账号
              </RouterLink>
              <template v-if="!p.built_in">
                <button
                  v-if="p.config_schema && p.config_schema.length > 0"
                  type="button"
                  class="btn-ghost btn-xs"
                  :disabled="isBusy(p.id)"
                  @click="openConfigModal(p)"
                >
                  <Icon name="sliders" size="xs" /> 配置
                </button>
                <button
                  type="button"
                  class="btn-ghost btn-xs"
                  @click="openLogsModal(p)"
                >
                  <Icon name="terminal" size="xs" /> 日志
                </button>
                <button
                  type="button"
                  class="btn-ghost btn-xs"
                  :disabled="isBusy(p.id)"
                  @click="reloadPlugin(p)"
                >
                  <Icon name="refresh" size="xs" /> 重启
                </button>
                <button
                  type="button"
                  class="btn-ghost btn-xs text-destructive"
                  :disabled="isBusy(p.id)"
                  @click="uninstallTarget = p"
                >
                  卸载
                </button>
              </template>
            </div>
          </div>
        </article>
      </div>
    </div>

    <!-- Plugin Store Tab -->
    <div v-else class="space-y-4">
      <div class="card overflow-hidden">
        <div class="toolbar border-b border-border bg-muted/25 px-4 py-3 sm:px-5">
          <div class="relative w-full sm:w-72">
            <Icon
              name="search"
              size="xs"
              class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground"
            />
            <input
              v-model.trim="storeSearch"
              type="text"
              placeholder="搜索商店插件名称、ID 或标签..."
              class="input pl-8"
            />
          </div>
          <div
            v-if="storeUrl"
            class="hidden max-w-md truncate rounded-control border border-border bg-card px-3 py-1.5 font-mono text-xs text-muted-foreground md:block"
            :title="storeUrl"
          >
            源：{{ storeUrl }}
          </div>

          <div class="ml-auto flex flex-wrap items-center gap-2">
            <button type="button" class="btn-secondary" @click="openStoreSourceModal">
              <Icon name="edit" size="xs" /> 修改商店源
            </button>
            <button
              v-if="storeUrl"
              type="button"
              class="btn-secondary"
              :disabled="storeLoading"
              @click="loadStore(true)"
            >
              <Icon name="refresh" size="xs" /> {{ storeLoading ? '同步中...' : '刷新索引' }}
            </button>
          </div>
        </div>

        <div v-if="!storeUrl && !storeLoading" class="p-8">
          <div class="rounded-card border border-dashed border-border py-12 text-center">
            <p class="text-sm font-medium text-foreground">尚未配置插件商店索引源（registry.json）</p>
            <p class="mx-auto mt-1.5 max-w-xl text-xs leading-relaxed text-muted-foreground">
              支持配置任意兼容 CLIProxyAPI Plugins Store 规范的 <code class="font-mono">registry.json</code> HTTP/HTTPS 地址实现一键在线安装与版本升级；也可直接点击右上角「安装外部插件」上传本地 <code class="font-mono">.zip</code> 插件包。
            </p>
            <div class="mt-4 flex items-center justify-center gap-2">
              <button type="button" class="btn-secondary btn-sm" @click="openStoreSourceModal">
                配置商店源 URL
              </button>
              <button type="button" class="btn-primary btn-sm" @click="openInstallModal">
                本地上传 .zip 安装
              </button>
            </div>
          </div>
        </div>

        <div v-else-if="storeLoading && storeItems.length === 0" class="p-6">
          <div class="grid gap-4 [grid-template-columns:repeat(auto-fill,minmax(min(100%,22rem),1fr))]">
            <div v-for="n in 3" :key="n" class="h-44 animate-pulse rounded-card border border-border bg-muted/45" />
          </div>
        </div>

        <div v-else-if="filteredStoreItems.length === 0" class="p-8 text-center text-xs text-muted-foreground">
          未找到匹配的商店插件
        </div>

        <div v-else class="grid gap-4 p-5 [grid-template-columns:repeat(auto-fill,minmax(min(100%,22rem),1fr))]">
          <article
            v-for="item in filteredStoreItems"
            :key="item.id"
            class="flex flex-col justify-between rounded-card border border-border bg-card p-4 transition-all hover:border-ring/45 hover:shadow-raised"
          >
            <div class="space-y-3">
              <div class="flex items-start justify-between gap-2">
                <div class="min-w-0">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <span class="truncate text-sm font-semibold text-foreground">{{ item.name }}</span>
                    <span class="rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                      {{ item.id }}
                    </span>
                  </div>
                  <div class="num mt-0.5 text-[11px] text-muted-foreground">
                    v{{ item.version }} <span v-if="item.author">· {{ item.author }}</span>
                  </div>
                </div>

                <StatusBadge
                  v-if="item.has_update"
                  status="rate_limited"
                  :text="`可升级 v${item.version}`"
                />
                <StatusBadge
                  v-else-if="item.installed"
                  status="active"
                  :text="`已装 v${item.installed_version || item.version}`"
                />
              </div>

              <p class="text-xs leading-relaxed text-muted-foreground">
                {{ item.description || '外部上游平台扩展插件' }}
              </p>

              <div v-if="item.tags?.length" class="flex flex-wrap gap-1">
                <span
                  v-for="tg in item.tags"
                  :key="tg"
                  class="rounded border border-border bg-muted/60 px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground"
                >
                  #{{ tg }}
                </span>
              </div>
            </div>

            <div class="mt-4 flex items-center justify-between gap-2 border-t border-border/70 pt-3">
              <a
                v-if="safeExternalUrl(item.repository || item.homepage)"
                :href="safeExternalUrl(item.repository || item.homepage)"
                target="_blank"
                rel="noopener noreferrer"
                class="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
              >
                源码仓库 <Icon name="externalLink" size="xs" />
              </a>
              <span v-else class="text-[11px] text-muted-foreground">{{ item.license || 'MIT' }}</span>

              <button
                type="button"
                :class="item.installed && !item.has_update ? 'btn-secondary btn-xs' : 'btn-primary btn-xs'"
                :disabled="!item.asset_available || isBusy(item.id)"
                @click="installFromStore(item)"
              >
                {{
                  isBusy(item.id)
                    ? '安装中...'
                    : !item.asset_available
                      ? '无当前架构包'
                      : item.has_update
                        ? '一键升级'
                        : item.installed
                          ? '重新安装'
                          : '一键安装'
                }}
              </button>
            </div>
          </article>
        </div>
      </div>
    </div>
  </div>

  <!-- Install External Plugin Modal -->
  <BaseModal
    :show="installOpen"
    title="安装外部平台插件"
    subtitle="支持上传 .zip 插件包、从直链 URL 拉取安装或接入远程插件 HTTP 服务"
    width="lg"
    @close="installOpen = false"
  >
    <form id="plugin-install-form" class="space-y-4" @submit.prevent="submitInstall">
      <SegmentedPillGroup
        v-model="installMode"
        :options="installModeOptions"
        aria-label="选择插件安装方式"
      />

      <!-- Mode 1: Upload .zip -->
      <template v-if="installMode === 'upload'">
        <div>
          <label class="input-label">选择插件压缩包 (.zip，内含 plugin.json 与可执行文件) *</label>
          <label
            class="flex cursor-pointer flex-col items-center justify-center gap-2 rounded-card border border-dashed px-4 py-7 text-center transition-colors"
            :class="
              uploadFile
                ? 'border-primary/50 bg-accent/45'
                : 'border-border bg-muted/20 hover:border-ring/50 hover:bg-muted/35'
            "
            @dragover.prevent
            @drop.prevent="onZipDrop"
          >
            <Icon name="upload" size="md" class="text-primary" />
            <div v-if="uploadFile" class="space-y-0.5">
              <div class="font-mono text-xs font-semibold text-foreground">{{ uploadFile.name }}</div>
              <div class="num text-[11px] text-muted-foreground">{{ formatBytes(uploadFile.size) }}</div>
            </div>
            <div v-else class="space-y-0.5">
              <div class="text-xs font-medium text-foreground">点击选择或将 .zip 插件包拖拽到此处</div>
              <div class="text-[11px] text-muted-foreground">单包上限 64 MB，自动校验架构与路径安全</div>
            </div>
            <input type="file" accept=".zip,application/zip" class="hidden" @change="onZipFileChange" />
          </label>
        </div>

        <div>
          <label class="input-label">期望 SHA-256 校验值（可选）</label>
          <input
            v-model.trim="installForm.sha256"
            type="text"
            placeholder="留空跳过比对；填写 64 位 hex 时严格校验包完整性"
            class="input font-mono text-xs"
          />
        </div>
      </template>

      <!-- Mode 2: Install from URL -->
      <template v-else-if="installMode === 'url'">
        <div>
          <label class="input-label">插件包下载地址 (.zip HTTP/HTTPS URL) *</label>
          <input
            v-model.trim="installForm.url"
            type="url"
            required
            placeholder="https://github.com/.../releases/download/v1.0.0/openai-compat_1.0.0_linux_amd64.zip"
            class="input font-mono text-xs"
          />
        </div>
        <div>
          <label class="input-label">期望 SHA-256 校验值（可选）</label>
          <input
            v-model.trim="installForm.sha256"
            type="text"
            placeholder="64 位 SHA-256 十六进制字符串（推荐生产环境填写）"
            class="input font-mono text-xs"
          />
        </div>
      </template>

      <!-- Mode 3: Remote HTTP Plugin -->
      <template v-else>
        <div>
          <label class="input-label">远程插件服务 Endpoint URL *</label>
          <input
            v-model.trim="installForm.endpoint_url"
            type="url"
            required
            placeholder="http://10.0.0.12:9100"
            class="input font-mono text-xs"
          />
          <p class="mt-1 text-[11px] text-muted-foreground">
            宿主将探测远端 <code class="font-mono">/v1/plugin/manifest</code> 与 <code class="font-mono">/v1/plugin/health</code>，支持任意语言（Python / Node / Rust / Go）编写的独立插件容器。
          </p>
        </div>
        <div>
          <label class="input-label">共享鉴权 Bearer Token（可选）</label>
          <input
            v-model.trim="installForm.auth_token"
            type="password"
            placeholder="对应远程服务启动参数 --token 或 CHAT2API_PLUGIN_TOKEN"
            class="input font-mono text-xs"
          />
        </div>
      </template>

      <div class="rounded-control border border-border bg-muted/20 p-3">
        <UiSwitch v-model="installForm.enable" label="安装完成后立即启动并注册为可用上游平台" />
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="installOpen = false">取消</button>
      <button type="submit" form="plugin-install-form" class="btn-primary btn-sm" :disabled="installing">
        {{ installing ? '正在安装...' : '确认安装' }}
      </button>
    </template>
  </BaseModal>

  <!-- Dynamic Schema Plugin Config Modal -->
  <BaseModal
    :show="!!configTarget"
    :title="`配置插件 · ${configTarget?.display_name || ''}`"
    subtitle="保存配置后若插件处于启用状态将自动热重启子进程生效"
    width="md"
    @close="configTarget = null"
  >
    <form id="plugin-config-form" class="space-y-4" @submit.prevent="savePluginConfig">
      <div v-for="field in configTarget?.config_schema || []" :key="field.key">
        <template v-if="field.type === 'boolean'">
          <div class="rounded-control border border-border bg-muted/20 p-3">
            <UiSwitch
              :model-value="Boolean(configForm[field.key])"
              :label="field.label"
              @update:model-value="(v) => (configForm[field.key] = v)"
            />
            <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
          </div>
        </template>

        <template v-else-if="field.type === 'select'">
          <label class="input-label">{{ field.label }} <span v-if="field.required" class="text-destructive">*</span></label>
          <UiSelect
            :model-value="String(configForm[field.key] ?? '')"
            :options="(field.options || []).map((o) => ({ label: o.label, value: o.value }))"
            @update:model-value="(v) => (configForm[field.key] = String(v))"
          />
          <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
        </template>

        <template v-else-if="field.type === 'textarea'">
          <label class="input-label">{{ field.label }} <span v-if="field.required" class="text-destructive">*</span></label>
          <textarea
            v-model="configForm[field.key] as string"
            rows="3"
            :required="Boolean(field.required)"
            :placeholder="field.placeholder || ''"
            class="input font-mono text-xs"
          />
          <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
        </template>

        <template v-else-if="field.type === 'number'">
          <label class="input-label">{{ field.label }} <span v-if="field.required" class="text-destructive">*</span></label>
          <input
            v-model.number="configForm[field.key]"
            type="number"
            :required="Boolean(field.required)"
            :placeholder="field.placeholder || ''"
            class="input num font-mono"
          />
          <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
        </template>

        <template v-else-if="field.type === 'password' || field.secret">
          <label class="input-label">
            {{ field.label }}
            <span v-if="field.required && !isConfigSecretSet(field.key)" class="text-destructive">*</span>
            <span
              v-if="isConfigSecretSet(field.key)"
              class="ml-1 text-emerald-600 dark:text-emerald-400"
            >
              (已配置，留空保持不变)
            </span>
          </label>
          <input
            v-model="configForm[field.key]"
            type="password"
            :required="Boolean(field.required && !isConfigSecretSet(field.key))"
            :placeholder="isConfigSecretSet(field.key) ? '留空保持已保存密文' : field.placeholder || ''"
            class="input font-mono text-xs"
          />
          <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
        </template>

        <template v-else>
          <label class="input-label">{{ field.label }} <span v-if="field.required" class="text-destructive">*</span></label>
          <input
            v-model="configForm[field.key]"
            :type="field.type === 'url' ? 'url' : 'text'"
            :required="Boolean(field.required)"
            :placeholder="field.placeholder || ''"
            class="input font-mono text-xs"
          />
          <p v-if="field.description" class="mt-1 text-[11px] text-muted-foreground">{{ field.description }}</p>
        </template>
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="configTarget = null">取消</button>
      <button type="submit" form="plugin-config-form" class="btn-primary btn-sm" :disabled="savingConfig">
        {{ savingConfig ? '保存并重启中...' : '保存配置' }}
      </button>
    </template>
  </BaseModal>

  <!-- Plugin Runtime Logs Modal -->
  <BaseModal
    :show="!!logsTarget"
    :title="`运行日志 · ${logsTarget?.display_name || ''}`"
    subtitle="受管插件子进程最近 200 行标准输出与错误日志"
    width="xl"
    @close="logsTarget = null"
  >
    <div class="space-y-3">
      <div class="flex items-center justify-between gap-2 text-xs text-muted-foreground">
        <span class="num font-mono">共 {{ logLines.length }} 行</span>
        <div class="flex items-center gap-1.5">
          <button type="button" class="btn-secondary btn-xs" :disabled="logsLoading" @click="refreshLogs">
            <Icon name="refresh" size="xs" /> 刷新
          </button>
          <button type="button" class="btn-secondary btn-xs" :disabled="logLines.length === 0" @click="copyLogs">
            <Icon name="copy" size="xs" /> 复制日志
          </button>
        </div>
      </div>

      <pre
        class="max-h-[58vh] overflow-auto rounded-control border border-border bg-muted/45 p-4 font-mono text-xs leading-relaxed text-foreground"
      >{{ logLines.length > 0 ? logLines.join('\n') : logsLoading ? '正在加载日志...' : '暂无日志输出' }}</pre>
    </div>

    <template #footer>
      <button type="button" class="btn-primary btn-sm" @click="logsTarget = null">关闭</button>
    </template>
  </BaseModal>

  <!-- Plugin Store Registry URL Modal -->
  <BaseModal
    :show="storeSourceOpen"
    title="插件商店源配置"
    subtitle="配置兼容 CLIProxyAPI Plugins Store 的 registry.json 索引地址"
    width="md"
    @close="storeSourceOpen = false"
  >
    <form id="plugin-store-url-form" class="space-y-4" @submit.prevent="saveStoreSourceUrl">
      <div>
        <label class="input-label">商店索引 URL (registry.json)</label>
        <input
          v-model.trim="storeUrlDraft"
          type="url"
          placeholder="https://example.com/plugins/registry.json（留空关闭在线商店）"
          class="input font-mono text-xs"
        />
        <p class="mt-1.5 text-[11px] leading-relaxed text-muted-foreground">
          索引支持按当前服务器架构自动匹配下载资产并核对 <code class="font-mono">sha256</code> / <code class="font-mono">checksums.txt</code>。
        </p>
      </div>
    </form>

    <template #footer>
      <button type="button" class="btn-secondary btn-sm" @click="storeSourceOpen = false">取消</button>
      <button type="submit" form="plugin-store-url-form" class="btn-primary btn-sm" :disabled="savingStoreUrl">
        {{ savingStoreUrl ? '保存中...' : '保存并同步' }}
      </button>
    </template>
  </BaseModal>

  <!-- Uninstall Confirm Dialog -->
  <ConfirmDialog
    :show="!!uninstallTarget"
    title="卸载外部平台插件"
    :message="uninstallConfirmMessage"
    confirm-text="确认卸载"
    @cancel="uninstallTarget = null"
    @confirm="confirmUninstall"
  />
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { adminApi } from '@/api/admin'
import BaseModal from '@/components/common/BaseModal.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import PageHeader from '@/components/ui/PageHeader.vue'
import SegmentedPillGroup from '@/components/ui/SegmentedPillGroup.vue'
import UiSelect from '@/components/ui/UiSelect.vue'
import UiSwitch from '@/components/ui/UiSwitch.vue'
import { useToastStore } from '@/stores/toast'
import type { PluginItem, StorePluginItem } from '@/types/api'
import { copyToClipboard } from '@/utils/format'

type TabKey = 'installed' | 'store'
type InstallMode = 'upload' | 'url' | 'remote'

const route = useRoute()
const router = useRouter()
const toast = useToastStore()

const tab = ref<TabKey>(route.query.tab === 'store' ? 'store' : 'installed')
const loading = ref(false)
const storeLoading = ref(false)
const plugins = ref<PluginItem[]>([])
const storeUrl = ref('')
const storeItems = ref<StorePluginItem[]>([])
const storeSearch = ref('')
const busyIds = ref<Set<string>>(new Set())

function switchTab(next: TabKey) {
  tab.value = next
  void router.replace({ query: { ...route.query, tab: next } })
  if (next === 'store' && storeItems.value.length === 0) {
    void loadStore(false)
  }
}

watch(
  () => route.query.tab,
  (val) => {
    tab.value = val === 'store' ? 'store' : 'installed'
  },
)

function setBusy(id: string, active: boolean) {
  const next = new Set(busyIds.value)
  if (active) next.add(id)
  else next.delete(id)
  busyIds.value = next
}

function isBusy(id: string): boolean {
  return busyIds.value.has(id)
}

function pluginCardSurfaceClass(p: PluginItem): string {
  if (p.status === 'error') return 'border-destructive/45 bg-destructive/[0.03]'
  if (!p.enabled) return 'border-border bg-muted/35'
  return 'border-border bg-card hover:border-ring/45 hover:shadow-raised'
}

function statusLabel(p: PluginItem): string {
  if (p.status === 'error') return '运行异常'
  if (!p.enabled || p.status === 'disabled') return '已停用'
  return '运行中'
}

function runtimeLabel(p: PluginItem): string {
  if (p.built_in || p.runtime === 'builtin') return '内置引擎'
  if (p.runtime === 'remote') return '远程 HTTP 服务'
  return p.pid ? `本地子进程 · PID ${p.pid}` : '本地子进程'
}

function sourceLabel(source: string): string {
  const map: Record<string, string> = {
    builtin: '系统内置',
    upload: '本地上传',
    url: 'URL 直链',
    store: '插件商店',
    remote: '远程接入',
  }
  return map[source] || source || '外部包'
}

function formatUptime(sec: number): string {
  if (sec < 60) return `${sec}s`
  if (sec < 3600) return `${Math.floor(sec / 60)}m ${sec % 60}s`
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  return `${h}h ${m}m`
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

function safeExternalUrl(raw?: string): string {
  const val = (raw || '').trim()
  if (!val) return ''
  try {
    const parsed = new URL(val)
    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
      return parsed.toString()
    }
  } catch {
    // ignore malformed URL
  }
  return ''
}

const filteredStoreItems = computed(() => {
  const q = storeSearch.value.trim().toLowerCase()
  if (!q) return storeItems.value
  return storeItems.value.filter(
    (it) =>
      it.name.toLowerCase().includes(q) ||
      it.id.toLowerCase().includes(q) ||
      it.description.toLowerCase().includes(q) ||
      (it.tags || []).some((t) => t.toLowerCase().includes(q)),
  )
})

async function loadInstalled() {
  loading.value = true
  try {
    plugins.value = await adminApi.listPlugins()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载插件列表失败')
  } finally {
    loading.value = false
  }
}

async function loadStore(forceRefresh = false) {
  storeLoading.value = true
  try {
    const res = await adminApi.listPluginStore(forceRefresh)
    storeUrl.value = res.store_url || ''
    storeItems.value = res.items || []
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '加载插件商店失败')
  } finally {
    storeLoading.value = false
  }
}

async function reloadCurrent() {
  if (tab.value === 'store') {
    await loadStore(true)
  } else {
    await loadInstalled()
  }
}

async function togglePluginEnabled(p: PluginItem, nextEnabled: boolean) {
  if (p.built_in) return
  setBusy(p.id, true)
  try {
    if (nextEnabled) {
      await adminApi.enablePlugin(p.id)
      toast.success(`已启用插件「${p.display_name}」`)
    } else {
      await adminApi.disablePlugin(p.id)
      toast.success(`已停用插件「${p.display_name}」`)
    }
    await loadInstalled()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '切换插件状态失败')
    await loadInstalled()
  } finally {
    setBusy(p.id, false)
  }
}

async function reloadPlugin(p: PluginItem) {
  setBusy(p.id, true)
  try {
    await adminApi.reloadPlugin(p.id)
    toast.success(`插件「${p.display_name}」已重启`)
    await loadInstalled()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '重启插件失败')
    await loadInstalled()
  } finally {
    setBusy(p.id, false)
  }
}

// ─── Install Modal ───────────────────────────────────────────────────────────

const installOpen = ref(false)
const installing = ref(false)
const installMode = ref<InstallMode>('upload')
const uploadFile = ref<File | null>(null)
const installForm = reactive({
  url: '',
  sha256: '',
  endpoint_url: '',
  auth_token: '',
  enable: true,
})

watch(installOpen, (open) => {
  if (!open) {
    installForm.auth_token = ''
  }
})

const installModeOptions = [
  { label: '上传 .zip 包', value: 'upload', icon: 'upload' },
  { label: '从 URL 安装', value: 'url', icon: 'download' },
  { label: '接入远程服务', value: 'remote', icon: 'globe' },
]

function openInstallModal() {
  installMode.value = 'upload'
  uploadFile.value = null
  Object.assign(installForm, {
    url: '',
    sha256: '',
    endpoint_url: '',
    auth_token: '',
    enable: true,
  })
  installOpen.value = true
}

function onZipFileChange(e: Event) {
  const input = e.target as HTMLInputElement
  uploadFile.value = input.files?.[0] || null
  input.value = ''
}

function onZipDrop(e: DragEvent) {
  const f = e.dataTransfer?.files?.[0]
  if (f) {
    uploadFile.value = f
  }
}

async function submitInstall() {
  installing.value = true
  try {
    let installed: PluginItem
    if (installMode.value === 'upload') {
      if (!uploadFile.value) {
        toast.warning('请先选择要上传的 .zip 插件包')
        installing.value = false
        return
      }
      const fd = new FormData()
      fd.append('file', uploadFile.value)
      if (installForm.sha256) fd.append('sha256', installForm.sha256)
      fd.append('enable', installForm.enable ? 'true' : 'false')
      installed = await adminApi.installPluginUpload(fd)
    } else if (installMode.value === 'url') {
      installed = await adminApi.installPluginUrl({
        url: installForm.url,
        sha256: installForm.sha256 || undefined,
        enable: installForm.enable,
      })
    } else {
      installed = await adminApi.installPluginRemote({
        endpoint_url: installForm.endpoint_url,
        auth_token: installForm.auth_token || undefined,
        enable: installForm.enable,
      })
    }
    toast.success(`插件「${installed.display_name}」(${installed.version}) 安装成功`)
    installOpen.value = false
    switchTab('installed')
    await loadInstalled()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '安装插件失败')
    await loadInstalled()
  } finally {
    installing.value = false
  }
}

async function installFromStore(item: StorePluginItem) {
  setBusy(item.id, true)
  try {
    const installed = await adminApi.installStorePlugin(item.id)
    toast.success(`商店插件「${installed.display_name}」v${installed.version} 已就绪`)
    await Promise.all([loadInstalled(), loadStore(false)])
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '从商店安装失败')
  } finally {
    setBusy(item.id, false)
  }
}

// ─── Dynamic Config Modal ────────────────────────────────────────────────────

const configTarget = ref<PluginItem | null>(null)
const savingConfig = ref(false)
const configForm = reactive<Record<string, unknown>>({})

watch(configTarget, (next) => {
  if (!next) {
    for (const k of Object.keys(configForm)) {
      delete configForm[k]
    }
  }
})

function isConfigSecretSet(key: string): boolean {
  return Boolean(configTarget.value?.secret_fields_configured?.includes(key))
}

function openConfigModal(p: PluginItem) {
  for (const k of Object.keys(configForm)) {
    delete configForm[k]
  }
  for (const f of p.config_schema || []) {
    if (f.secret || f.type === 'password') {
      configForm[f.key] = ''
    } else if (p.config && f.key in p.config) {
      configForm[f.key] = p.config[f.key]
    } else if (f.default !== undefined) {
      configForm[f.key] = f.default
    } else {
      configForm[f.key] = f.type === 'boolean' ? false : f.type === 'number' ? 0 : ''
    }
  }
  configTarget.value = p
}

async function savePluginConfig() {
  if (!configTarget.value) return
  savingConfig.value = true
  try {
    const payload: Record<string, unknown> = {}
    for (const f of configTarget.value.config_schema || []) {
      const val = configForm[f.key]
      if (f.type === 'number') {
        if (!f.required && (val === '' || val === null || val === undefined)) {
          continue
        }
        payload[f.key] = Number(val) || 0
      } else {
        payload[f.key] = val
      }
    }
    await adminApi.updatePluginConfig(configTarget.value.id, payload)
    toast.success(`插件「${configTarget.value.display_name}」配置已保存`)
    configTarget.value = null
    await loadInstalled()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存插件配置失败')
  } finally {
    savingConfig.value = false
  }
}

// ─── Logs Modal ──────────────────────────────────────────────────────────────

const logsTarget = ref<PluginItem | null>(null)
const logsLoading = ref(false)
const logLines = ref<string[]>([])
let loadSeq = 0

async function openLogsModal(p: PluginItem) {
  logsTarget.value = p
  logLines.value = []
  await refreshLogs()
}

async function refreshLogs() {
  if (!logsTarget.value) return
  const targetId = logsTarget.value.id
  const seq = ++loadSeq
  logsLoading.value = true
  try {
    const res = await adminApi.getPluginLogs(targetId)
    if (seq !== loadSeq || logsTarget.value?.id !== targetId) return
    logLines.value = res.lines || []
  } catch (err) {
    if (seq !== loadSeq) return
    toast.error(err instanceof Error ? err.message : '读取插件日志失败')
  } finally {
    if (seq === loadSeq) logsLoading.value = false
  }
}

async function copyLogs() {
  const ok = await copyToClipboard(logLines.value.join('\n'))
  if (ok) toast.success('已复制日志内容')
  else toast.warning('复制失败，请手动选中复制')
}

// ─── Store Source URL Modal ──────────────────────────────────────────────────

const storeSourceOpen = ref(false)
const savingStoreUrl = ref(false)
const storeUrlDraft = ref('')

async function openStoreSourceModal() {
  try {
    const cfg = await adminApi.getSettings()
    storeUrlDraft.value = cfg.plugin_store_url || storeUrl.value || ''
  } catch {
    storeUrlDraft.value = storeUrl.value
  }
  storeSourceOpen.value = true
}

async function saveStoreSourceUrl() {
  savingStoreUrl.value = true
  try {
    await adminApi.updateSettings({ plugin_store_url: storeUrlDraft.value })
    storeUrl.value = storeUrlDraft.value
    storeSourceOpen.value = false
    toast.success('插件商店源已更新')
    if (storeUrl.value) {
      switchTab('store')
      await loadStore(true)
    } else {
      storeItems.value = []
    }
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存商店源失败')
  } finally {
    savingStoreUrl.value = false
  }
}

// ─── Uninstall ───────────────────────────────────────────────────────────────

const uninstallTarget = ref<PluginItem | null>(null)
const uninstallConfirmMessage = computed(() => {
  const p = uninstallTarget.value
  if (!p) return ''
  if (p.bound_groups > 0 || p.bound_accounts > 0) {
    return `插件「${p.display_name}」当前仍被 ${p.bound_groups} 个分组与 ${p.bound_accounts} 个账号引用，请先迁移或删除关联分组和账号后再卸载。`
  }
  return `确认停止并永久卸载外部插件「${p.display_name}」(${p.kind})？卸载后其二进制目录与配置将被移除。`
})

async function confirmUninstall() {
  if (!uninstallTarget.value) return
  const target = uninstallTarget.value
  setBusy(target.id, true)
  try {
    await adminApi.uninstallPlugin(target.id)
    toast.success(`已卸载插件「${target.display_name}」`)
    uninstallTarget.value = null
    await loadInstalled()
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '卸载插件失败')
  } finally {
    setBusy(target.id, false)
  }
}

onMounted(async () => {
  await loadInstalled()
  if (tab.value === 'store') {
    await loadStore(false)
  }
})
</script>
