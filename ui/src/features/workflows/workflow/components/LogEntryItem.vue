<template>
  <div class="log-entry">
    <!-- Normal Text Log -->
    <div v-if="!entry.raw && !media" class="text-log">
      <span class="log-time">{{ formatTime(entry.time) }}</span>
      <span class="log-level" :style="{ color: getLevelColor(entry.level) }">[{{ (entry.level ||
        'INFO').toUpperCase() }}]</span>
      <span class="log-msg">{{ entry.message }}</span>
    </div>

    <!-- Expandable Response Log -->
    <div v-else class="response-log-manual">
      <div class="collapse-header text-log" @click="emit('toggle')">
        <span class="log-time">{{ formatTime(entry.time) }}</span>
        <span class="log-level" :style="{ color: getLevelColor(entry.level) }">[{{ (entry.level ||
          'INFO').toUpperCase() }}]</span>
        <span class="log-msg">{{ entry.message }}</span>
        <el-tag v-if="media" size="small" effect="plain" class="media-badge">
          {{ media.kind.toUpperCase() }}
        </el-tag>
        <el-icon class="expand-icon" :class="{ 'is-active': expanded }">
          <ArrowRight />
        </el-icon>
      </div>
      <div v-if="expanded" class="collapse-content-manual">
        <div class="response-toolbar">
          <div class="response-toolbar-left">
            <div v-if="media" class="mode-toggle">
              <button type="button" class="mode-btn" :class="{ active: mode === 'render' }"
                @click.stop="emit('mode', 'render')">
                Render
              </button>
              <button type="button" class="mode-btn" :class="{ active: mode === 'raw' }"
                @click.stop="emit('mode', 'raw')">
                Raw
              </button>
            </div>
            <span v-if="media?.name" class="media-caption" :title="media?.path || media?.name">
              {{ media?.name }}
            </span>
          </div>
          <div class="response-toolbar-right">
            <el-button v-if="media && mode === 'render' && canExpandMedia(media)"
              :icon="FullScreen" size="small" link @click.stop="emit('open', media)">
              Expand
            </el-button>
            <el-button v-if="entry.raw && mode === 'raw'" :icon="CopyDocument" size="small" link @click.stop="copyRaw(entry.raw)">
              Copy
            </el-button>
          </div>
        </div>

        <!-- Rendered Media View -->
        <MediaPreview v-if="media && mode === 'render'" :media="media"
          :csv-rows="csvRows" :csv-loading="csvLoading" :csv-error="csvError" @open="emit('open', $event)" />
        <pre v-else class="json-code"><code>{{ formatRaw(entry.raw) }}</code></pre>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ArrowRight, CopyDocument, FullScreen } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import type { LogEntry, LogMedia } from '../api'
import { formatTime, formatRaw } from '../utils/logMedia'
import MediaPreview from './MediaPreview.vue'

defineProps<{
  entry: LogEntry
  media: LogMedia | null
  expanded: boolean
  mode: 'render' | 'raw'
  csvRows?: string[][]
  csvLoading?: boolean
  csvError?: string
}>()
const emit = defineEmits<{
  toggle: []
  mode: [mode: 'render' | 'raw']
  open: [media: LogMedia]
}>()

function canExpandMedia(media: LogMedia): boolean {
  return media.kind === 'image' || media.kind === 'video' || media.kind === 'pdf' || media.kind === 'csv'
}

function getLevelColor(level: string): string {
  const l = level.toLowerCase()
  if (l === 'error') return 'var(--el-color-danger)'
  if (l === 'debug') return 'var(--el-color-primary)'
  return 'inherit'
}

function copyRaw(raw: string | undefined) {
  if (!raw) return
  navigator.clipboard.writeText(raw)
  ElMessage.success('Copied to clipboard')
}
</script>

<style scoped>
.text-log {
  font-size: 13px;
  line-height: 1.6;
  white-space: pre-wrap;
  display: flex;
  align-items: center;
}

.log-time {
  width: 110px;
  flex-shrink: 0;
}

.log-level {
  width: 90px;
  flex-shrink: 0;
}

.response-log-manual {
  display: flex;
  flex-direction: column;
}

.collapse-header {
  display: flex;
  align-items: center;
  width: 100%;
  cursor: pointer;
}

.media-badge {
  margin-left: 8px;
  font-size: 10px;
  height: 18px;
  line-height: 16px;
}

.expand-icon {
  margin-left: 6px;
  transition: transform 0.2s;
  font-size: 12px;
  color: var(--el-color-primary);
}

.expand-icon.is-active {
  transform: rotate(90deg);
}

.collapse-content-manual {
  padding: 8px 0 12px 110px;
  position: relative;
}

.response-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 8px;
}

.response-toolbar-left,
.response-toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.mode-toggle {
  display: inline-flex;
  border: 1px solid var(--el-border-color);
  border-radius: 4px;
  overflow: hidden;
  background-color: var(--el-bg-color-page);
}

.mode-btn {
  border: none;
  background: transparent;
  padding: 2px 10px;
  font-size: 12px;
  color: var(--el-text-color-regular);
  cursor: pointer;
  transition: background-color 0.15s, color 0.15s;
}

.mode-btn.active {
  background-color: var(--el-color-primary);
  color: #fff;
}

.media-caption {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  max-width: 360px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.log-msg {
  margin-left: 8px;
}

.json-code {
  background-color: var(--el-bg-color-page);
  padding: 12px;
  border-radius: 4px;
  font-size: 12px;
  overflow: auto;
  max-height: 360px;
  margin: 0;
}
</style>
