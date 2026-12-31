<template>
  <div class="plugin-card">
    <!-- Header -->
    <div class="plugin-card__header">
      <div class="plugin-card__icon">
        <img v-if="item.icon" :src="item.icon" :alt="item.name" />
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

      <div v-if="item.tags.length" class="plugin-card__tags">
        <span v-for="tag in item.tags" :key="tag" class="plugin-tag">{{ tag }}</span>
      </div>

      <div v-if="item.actions.length" class="plugin-card__actions">
        <div v-for="action in item.actions" :key="action.type" class="plugin-action-row">
          <code class="plugin-action-code">{{ action.type }}</code>
          <span v-if="action.description" class="plugin-action-desc">{{ action.description }}</span>
        </div>
      </div>
    </div>

    <!-- Install Progress -->
    <div v-if="task" class="plugin-card__progress">
      <el-progress
        :percentage="progress.percentage"
        :status="progress.status"
        :stroke-width="4"
        :show-text="false"
      />
      <span v-if="task.error || statusError" class="plugin-card__error">
        {{ task.error || statusError }}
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
        <span v-else-if="!item.is_compatible" class="compat-warning" :title="item.incompatibility_reason">
          <el-icon><Warning /></el-icon>
          Incompatible
        </span>
        <span v-else class="status-available">Available</span>
      </div>

      <div class="plugin-card__cta">
        <el-button
          v-if="installing"
          :loading="busy"
          type="warning"
          size="small"
          @click="emit('stop')"
        >
          Stop
        </el-button>
        <el-button
          v-else-if="item.is_installed"
          type="danger"
          plain
          size="small"
          @click="emit('uninstall')"
        >
          Uninstall
        </el-button>
        <el-button
          v-else
          type="primary"
          size="small"
          :disabled="!item.is_compatible"
          :loading="busy"
          @click="emit('install')"
        >
          Install
        </el-button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Connection, Link, Warning } from '@element-plus/icons-vue'
import { computed } from 'vue'
import type { InstallTask, RegistryPluginSummary } from '@plugins/api'
import { getInstallProgress } from '../composables/usePluginInstalls'
import type { RegistryPluginCard } from '../utils/registryPlugin'

const props = defineProps<{
  item: RegistryPluginCard
  task?: InstallTask
  installing: boolean
  statusError?: string
  busy: boolean
}>()
const progress = computed(() => getInstallProgress(props.task))
const emit = defineEmits<{ install: []; stop: []; uninstall: [] }>()

function statusLabel(row: RegistryPluginSummary) {
  const task = props.task
  if (task) return task.status
  if (row.is_installed) return row.is_enabled ? 'enabled' : row.status || 'installed'
  return ''
}

function statusTag(row: RegistryPluginSummary): 'success' | 'danger' | 'warning' | 'info' {
  const task = props.task
  if (task?.status === 'failed') return 'danger'
  if (task?.status === 'canceled') return 'warning'
  if (task && props.installing) return 'warning'
  if (row.is_installed) {
    if (row.status === 'error') return 'danger'
    if (row.is_enabled) return 'success'
    return 'info'
  }
  return 'info'
}

function shouldShowStatus(row: RegistryPluginSummary) {
  return Boolean(props.task || row.is_installed)
}

function openExternal(url: string) {
  window.open(url, '_blank', 'noopener,noreferrer')
}
</script>

<style scoped>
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
