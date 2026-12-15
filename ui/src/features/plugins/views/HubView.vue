<template>
  <AppPage title="Plugin Hub" subtitle="Browse registry plugins and manage remote installs." scrollable>
    <template #header-extra>
      <el-button @click="$router.push({ name: 'plugins' })">Back to Plugins</el-button>
    </template>

    <div class="hub-container">
      <el-alert
        v-if="registry?.message"
        :title="registry.message"
        type="info"
        :closable="false"
        show-icon
        class="hub-banner"
      />

      <el-alert
        v-if="error"
        :title="error"
        type="error"
        :closable="false"
        show-icon
        class="hub-banner"
      />

      <div class="hub-toolbar">
        <el-input
          v-model="searchQuery"
          placeholder="Search plugins by name, tag, or id..."
          clearable
          class="hub-search"
        >
          <template #prefix>
            <el-icon><Search /></el-icon>
          </template>
        </el-input>
        <el-select v-model="kindFilter" placeholder="All Kinds" clearable class="hub-filter">
          <el-option label="All Kinds" value="" />
          <el-option label="Node" value="node" />
        </el-select>
      </div>

      <div v-loading="loading" class="hub-content">
        <el-empty
          v-if="initialized && !loading && filteredPlugins.length === 0"
          description="No plugins found matching your criteria."
        />

        <div v-else class="plugin-grid">
          <div
            v-for="item in filteredPlugins"
            :key="item.id"
            class="plugin-card"
          >
            <!-- Header -->
            <div class="plugin-card__header">
              <div class="plugin-card__icon">
                <img v-if="kindIcon(item)" :src="kindIcon(item)" :alt="item.name" />
                <el-icon v-else :size="20"><Connection /></el-icon>
              </div>
              <div class="plugin-card__title-wrap">
                <div class="plugin-card__title-row">
                  <el-tooltip :content="item.name" placement="top" :disabled="item.name.length < 22">
                    <span class="plugin-card__name">{{ item.name }}</span>
                  </el-tooltip>
                  <div class="plugin-card__header-actions">
                    <el-tag size="small" type="info" effect="plain" round disable-transitions>{{ item.kind }}</el-tag>
                    <el-tooltip v-if="item.repo?.url" content="Open repository" placement="top">
                      <el-button :icon="Link" link class="repo-link-btn" @click="openExternal(item.repo.url)" />
                    </el-tooltip>
                  </div>
                </div>
                <div class="plugin-card__meta">
                  <span>v{{ item.version || '0.0.0' }}</span>
                  <template v-if="item.repo?.author">
                    <span class="meta-dot">·</span>
                    <span>{{ item.repo.author }}</span>
                  </template>
                </div>
              </div>
            </div>

            <!-- Body -->
            <div class="plugin-card__body">
              <p class="plugin-card__desc" :class="{ 'is-empty': !item.description }">
                {{ item.description || 'No description provided for this plugin.' }}
              </p>

              <div v-if="kindTags(item).length" class="plugin-card__tags">
                <span v-for="tag in kindTags(item)" :key="tag" class="plugin-tag">{{ tag }}</span>
              </div>

              <div v-if="kindActions(item).length" class="plugin-card__actions">
                <div v-for="action in kindActions(item)" :key="action.type" class="plugin-action-row">
                  <code class="plugin-action-code">{{ action.type }}</code>
                  <span v-if="action.description" class="plugin-action-desc">{{ action.description }}</span>
                </div>
              </div>
            </div>

            <!-- Install Progress -->
            <div v-if="installTasks[item.id]" class="plugin-card__progress">
              <el-progress
                :percentage="progressPercent(installTasks[item.id])"
                :status="progressStatus(installTasks[item.id])"
                :stroke-width="4"
                :show-text="false"
              />
              <span v-if="installTasks[item.id]?.error" class="plugin-card__error">
                {{ installTasks[item.id].error }}
              </span>
            </div>

            <!-- Footer -->
            <div class="plugin-card__footer">
              <div class="plugin-card__status">
                <el-tag
                  v-if="shouldShowStatus(item)"
                  :type="statusTag(item)"
                  effect="light"
                  size="small"
                  round
                  disable-transitions
                >
                  {{ statusLabel(item) }}
                </el-tag>
                <span v-else-if="!hasCompatibleArtifact(item)" class="compat-warning">
                  <el-icon><Warning /></el-icon>
                  Incompatible
                </span>
                <span v-else class="status-available">Available</span>
              </div>

              <div class="plugin-card__cta">
                <el-button
                  v-if="isInstalling(item.id)"
                  type="warning"
                  size="small"
                  @click="stopInstall(item.id)"
                >
                  Stop
                </el-button>
                <el-button
                  v-else-if="item.is_installed"
                  type="danger"
                  plain
                  size="small"
                  @click="uninstallPlugin(item.id)"
                >
                  Uninstall
                </el-button>
                <el-button
                  v-else
                  type="primary"
                  size="small"
                  :disabled="!hasCompatibleArtifact(item)"
                  @click="installPlugin(item.id)"
                >
                  Install
                </el-button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </AppPage>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Connection, Link, Search, Warning } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { pluginsApi as api } from '@plugins/api'
import type { InstallTask, RegistryPluginSummary, RegistryResponse } from '@plugins/api'
import { useAppSettingsStore } from '@shared/stores/useAppSettingsStore'
import AppPage from '@shared/components/AppPage.vue'

const settingsStore = useAppSettingsStore()
const loading = ref(false)
const initialized = ref(false)
const error = ref('')
const registry = ref<RegistryResponse | null>(null)
const installTasks = ref<Record<string, InstallTask>>({})
const searchQuery = ref('')
const kindFilter = ref('')
let pollTimer: number | undefined

const plugins = computed(() => registry.value?.plugins ?? [])

const filteredPlugins = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return plugins.value.filter(plugin => {
    const matchesSearch = !q
      || plugin.name.toLowerCase().includes(q)
      || plugin.id.toLowerCase().includes(q)
      || kindTags(plugin).some(tag => tag.toLowerCase().includes(q))
    const matchesKind = kindFilter.value ? plugin.kind === kindFilter.value : true
    return matchesSearch && matchesKind
  })
})

async function fetchRegistry() {
  loading.value = true
  error.value = ''
  try {
    registry.value = await api.getRegistry()
  } catch (err: any) {
    error.value = err.message || 'Failed to load registry'
  } finally {
    loading.value = false
    initialized.value = true
  }
}

async function installPlugin(id: string) {
  try {
    const task = await api.installPlugin(id)
    installTasks.value = { ...installTasks.value, [id]: task }
    ElMessage.success(`Install started: ${id}`)
    startPolling()
  } catch (err: any) {
    ElMessage.error(err.message || 'Failed to start install')
  }
}

async function stopInstall(id: string) {
  try {
    const task = await api.stopInstall(id)
    installTasks.value = { ...installTasks.value, [id]: task }
    ElMessage.success(`Install stopped: ${id}`)
    await fetchRegistry()
  } catch (err: any) {
    ElMessage.error(err.message || 'Failed to stop install')
  }
}

async function uninstallPlugin(id: string) {
  try {
    await ElMessageBox.confirm('Uninstall this plugin?', 'Uninstall', { type: 'warning' })
    await api.uninstallPlugin(id)
    ElMessage.success(`Plugin uninstalled: ${id}`)
    await fetchRegistry()
  } catch (err: any) {
    if (err === 'cancel') return
    ElMessage.error(err.message || 'Failed to uninstall plugin')
  }
}

async function pollInstallTasks() {
  const ids = Object.keys(installTasks.value).filter(id => isInstalling(id))
  if (ids.length === 0) {
    stopPolling()
    return
  }

  await Promise.all(ids.map(async id => {
    try {
      const task = await api.getInstallStatus(id)
      installTasks.value = { ...installTasks.value, [id]: task }
      if (task.status === 'completed') {
        ElMessage.success(`Plugin installed: ${id}`)
        await fetchRegistry()
      } else if (task.status === 'failed') {
        ElMessage.error(task.error || `Install failed: ${id}`)
      }
    } catch {
      stopPolling()
    }
  }))
}

function startPolling() {
  if (pollTimer) return
  pollTimer = window.setInterval(() => {
    pollInstallTasks()
  }, 1000)
}

function stopPolling() {
  if (!pollTimer) return
  window.clearInterval(pollTimer)
  pollTimer = undefined
}

function isInstalling(id: string) {
  const status = installTasks.value[id]?.status
  return status === 'queued'
    || status === 'downloading'
    || status === 'verifying'
    || status === 'extracting'
    || status === 'installing'
}

function hasCompatibleArtifact(row: RegistryPluginSummary) {
  const device = settingsStore.deviceInfo
  if (!row.artifacts?.length || !device.os || !device.arch) return false
  return row.artifacts.some(artifact => {
    const osMatch = artifact.os === 'any' || artifact.os === device.os
    const archMatch = artifact.arch === 'any' || artifact.arch === device.arch
    return osMatch && archMatch
  })
}

function statusLabel(row: RegistryPluginSummary) {
  const task = installTasks.value[row.id]
  if (task) return task.status
  if (row.is_installed) return row.is_enabled ? 'enabled' : row.status || 'installed'
  return ''
}

function statusTag(row: RegistryPluginSummary): 'success' | 'danger' | 'warning' | 'info' {
  const task = installTasks.value[row.id]
  if (task?.status === 'failed') return 'danger'
  if (task?.status === 'canceled') return 'warning'
  if (task && isInstalling(row.id)) return 'warning'
  if (row.is_installed) {
    if (row.status === 'error') return 'danger'
    if (row.is_enabled) return 'success'
    return 'info'
  }
  return 'info'
}

function progressPercent(task?: InstallTask) {
  if (!task) return 0
  if (task.status === 'completed') return 100
  return Math.round((task.progress || 0) * 100)
}

function progressStatus(task?: InstallTask) {
  if (task?.status === 'failed') return 'exception'
  if (task?.status === 'completed') return 'success'
  if (task?.status === 'canceled') return 'warning'
  return undefined
}

function shouldShowStatus(row: RegistryPluginSummary) {
  return Boolean(installTasks.value[row.id] || row.is_installed)
}

function kindIcon(row: RegistryPluginSummary) {
  const icon = row.kind_meta?.icon
  return typeof icon === 'string' && icon.trim() ? icon : ''
}

function kindTags(row: RegistryPluginSummary): string[] {
  const tags = row.kind_meta?.tags
  if (!Array.isArray(tags)) return []
  return tags.filter((t): t is string => typeof t === 'string' && t.trim().length > 0)
}

function kindActions(row: RegistryPluginSummary) {
  const actions = row.kind_meta?.actions
  if (!Array.isArray(actions)) return []
  return actions
    .filter((action): action is { type: string; description?: string } => {
      return typeof action === 'object' && action !== null && typeof (action as any).type === 'string'
    })
    .map(action => ({
      type: action.type,
      description: typeof action.description === 'string' ? action.description : '',
    }))
}

function openExternal(url: string) {
  window.open(url, '_blank', 'noopener,noreferrer')
}

onMounted(() => {
  if (!settingsStore.deviceInfo.os || !settingsStore.deviceInfo.arch) {
    settingsStore.startPolling()
  }
  fetchRegistry()
})

onBeforeUnmount(() => {
  stopPolling()
})
</script>

<style scoped>
.hub-banner {
  margin-bottom: 16px;
  border-radius: 10px;
}

.hub-toolbar {
  display: flex;
  gap: 12px;
  margin-bottom: 20px;
}

.hub-search {
  flex: 1;
}

.hub-filter {
  width: 180px;
}

.hub-content {
  min-height: 280px;
}

.plugin-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: 16px;
}

.plugin-card {
  display: flex;
  flex-direction: column;
  background-color: var(--el-bg-color-overlay);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 12px;
  padding: 18px;
  transition: border-color 0.2s, box-shadow 0.2s;
}

.plugin-card:hover {
  border-color: var(--el-border-color);
  box-shadow: var(--el-box-shadow-lighter);
}

.plugin-card__header {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 14px;
}

.plugin-card__icon {
  width: 44px;
  height: 44px;
  border-radius: 10px;
  background-color: var(--el-fill-color-light);
  border: 1px solid var(--el-border-color-lighter);
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  color: var(--el-text-color-secondary);
}

.plugin-card__icon img {
  width: 26px;
  height: 26px;
  object-fit: contain;
}

.plugin-card__title-wrap {
  flex: 1;
  min-width: 0;
}

.plugin-card__title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.plugin-card__name {
  font-size: 15px;
  font-weight: 600;
  color: var(--el-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.plugin-card__header-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.repo-link-btn {
  padding: 0;
  height: auto;
  color: var(--el-text-color-secondary);
}

.plugin-card__meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 2px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.meta-dot {
  opacity: 0.5;
}

.plugin-card__body {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-bottom: 16px;
}

.plugin-card__desc {
  margin: 0;
  font-size: 13px;
  line-height: 1.5;
  color: var(--el-text-color-regular);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  min-height: 3em;
}

.plugin-card__desc.is-empty {
  color: var(--el-text-color-placeholder);
  font-style: italic;
}

.plugin-card__tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.plugin-tag {
  font-size: 11px;
  font-weight: 500;
  color: var(--el-text-color-secondary);
  background-color: var(--el-fill-color-light);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  padding: 1px 8px;
}

.plugin-card__actions {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.plugin-action-row {
  display: flex;
  align-items: baseline;
  gap: 6px;
  font-size: 12px;
  min-width: 0;
}

.plugin-action-code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 11px;
  color: var(--el-color-primary);
  background-color: var(--el-color-primary-light-9);
  padding: 1px 6px;
  border-radius: 4px;
  flex-shrink: 0;
}

.plugin-action-desc {
  color: var(--el-text-color-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.plugin-card__progress {
  margin-bottom: 10px;
}

.plugin-card__error {
  display: block;
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-color-danger);
}

.plugin-card__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-top: 12px;
  border-top: 1px solid var(--el-border-color-lighter);
  margin-top: auto;
}

.plugin-card__status {
  display: flex;
  align-items: center;
}

.status-available {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}

.compat-warning {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: var(--el-color-warning);
}

.plugin-card__cta {
  display: flex;
  align-items: center;
  gap: 8px;
}
</style>



