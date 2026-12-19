<template>
  <el-drawer v-model="isOpen" direction="btt" size="600" destroy-on-close resizable :show-close="false"
    class="log-drawer">
    <template #header="{ close }">
      <div style="display: flex; align-items: center; justify-content: space-between; width: 100%;">
        <div style="display: flex; align-items: center; gap: 8px;">
          <el-icon :size="16" style="display: flex;">
            <Monitor />
          </el-icon>
          <span style="font-weight: 600;">{{ workflowName ? `${workflowName} Logs` : 'Workflow Logs' }}</span>
        </div>
        <div v-loading="loading" style="display: flex; align-items: center; gap: 8px;">
          <el-button link @click="copyAllLogs" :disabled="loading || !logs?.length">
            Copy
          </el-button>
          <el-button link @click="clearLogs" :disabled="loading">
            Clear
          </el-button>
          <el-button link @click="deleteLogs" :disabled="loading">
            Delete
          </el-button>
          <el-button link @click="close" style="margin-left: 8px;">
            <el-icon :size="20">
              <Close />
            </el-icon>
          </el-button>
        </div>
      </div>
    </template>
    <el-scrollbar ref="scrollbarRef" class="log-scrollbar">
      <div v-loading="loading" style="padding: 20px; min-height: 100%;">
        <div v-if="!loading && (!logs || logs.length === 0)"
          style="display: flex; align-items: center; justify-content: center; min-height: 400px; width: 100%;">
          <el-empty description="Empty" :image-size="80">
            <template #image>
              <el-icon color="var(--el-text-color-placeholder)" :size="64">
                <Monitor />
              </el-icon>
            </template>
          </el-empty>
        </div>
        <div v-else-if="!loading" class="log-container">
          <div v-for="(entry, index) in logs" :key="index" class="log-entry">
            <!-- Normal Text Log -->
            <div v-if="!entry.raw && !getMedia(entry)" class="text-log">
              <span class="log-time">{{ formatTime(entry.time) }}</span>
              <span class="log-level" :style="{ color: getLevelColor(entry.level) }">[{{ (entry.level ||
                'INFO').toUpperCase() }}]</span>
              <span class="log-msg">{{ entry.message }}</span>
            </div>

            <!-- Expandable Response Log -->
            <div v-else class="response-log-manual">
              <div class="collapse-header text-log" @click="toggleExpand(index, entry)">
                <span class="log-time">{{ formatTime(entry.time) }}</span>
                <span class="log-level" :style="{ color: getLevelColor(entry.level) }">[{{ (entry.level ||
                  'INFO').toUpperCase() }}]</span>
                <span class="log-msg">{{ entry.message }}</span>
                <el-tag v-if="getMedia(entry)" size="small" effect="plain" class="media-badge">
                  {{ getMedia(entry)!.kind.toUpperCase() }}
                </el-tag>
                <el-icon class="expand-icon" :class="{ 'is-active': expandedIndex === index }">
                  <ArrowRight />
                </el-icon>
              </div>
              <div v-if="expandedIndex === index" class="collapse-content-manual">
                <div class="response-toolbar">
                  <div class="response-toolbar-left">
                    <div v-if="getMedia(entry)" class="mode-toggle">
                      <button type="button" class="mode-btn" :class="{ active: getViewMode(index, entry) === 'render' }"
                        @click.stop="setViewMode(index, 'render', entry)">
                        Render
                      </button>
                      <button type="button" class="mode-btn" :class="{ active: getViewMode(index, entry) === 'raw' }"
                        @click.stop="setViewMode(index, 'raw', entry)">
                        Raw
                      </button>
                    </div>
                    <span v-if="getMedia(entry)?.name" class="media-caption" :title="getMedia(entry)?.path || getMedia(entry)?.name">
                      {{ getMedia(entry)?.name }}
                    </span>
                  </div>
                  <div class="response-toolbar-right">
                    <el-button v-if="getMedia(entry) && getViewMode(index, entry) === 'render' && canExpandMedia(getMedia(entry)!)"
                      :icon="FullScreen" size="small" link @click.stop="openLightbox(getMedia(entry)!)">
                      Expand
                    </el-button>
                    <el-button v-if="entry.raw && getViewMode(index, entry) === 'raw'" :icon="CopyDocument" size="small" link @click.stop="copyRaw(entry.raw)">
                      Copy
                    </el-button>
                  </div>
                </div>

                <!-- Rendered Media View -->
                <div v-if="getMedia(entry) && getViewMode(index, entry) === 'render'" class="media-render-box">
                  <template v-if="getMedia(entry)!.kind === 'image'">
                    <img :src="getMedia(entry)!.url" :alt="getMedia(entry)!.name || 'Preview image'"
                      class="media-image-thumb" @click="openLightbox(getMedia(entry)!)" />
                    <div class="media-hint">Click image to view full size</div>
                  </template>

                  <template v-else-if="getMedia(entry)!.kind === 'video'">
                    <video :src="getMedia(entry)!.url" controls preload="metadata" class="media-video" />
                  </template>

                  <template v-else-if="getMedia(entry)!.kind === 'audio'">
                    <audio :src="getMedia(entry)!.url" controls preload="metadata" class="media-audio" />
                  </template>

                  <template v-else-if="getMedia(entry)!.kind === 'pdf'">
                    <iframe :src="getMedia(entry)!.url" class="media-pdf" title="PDF Preview" />
                  </template>

                  <template v-else-if="getMedia(entry)!.kind === 'csv'">
                    <div v-if="csvLoading[getMedia(entry)!.url]" class="media-hint">Loading CSV...</div>
                    <div v-else-if="csvErrors[getMedia(entry)!.url]" class="media-error">
                      {{ csvErrors[getMedia(entry)!.url] }}
                    </div>
                    <div v-else-if="csvCache[getMedia(entry)!.url]?.length" class="csv-table-wrap">
                      <table class="csv-table">
                        <thead>
                          <tr>
                            <th v-for="(cell, ci) in csvCache[getMedia(entry)!.url][0]" :key="ci">{{ cell }}</th>
                          </tr>
                        </thead>
                        <tbody>
                          <tr v-for="(row, ri) in csvCache[getMedia(entry)!.url].slice(1, 31)" :key="ri">
                            <td v-for="(cell, ci) in row" :key="ci">{{ cell }}</td>
                          </tr>
                        </tbody>
                      </table>
                      <div v-if="csvCache[getMedia(entry)!.url].length > 31" class="media-hint">
                        Showing first 30 rows — click Expand to view more.
                      </div>
                    </div>
                  </template>
                </div>

                <!-- Raw JSON / Text View -->
                <pre v-else class="json-code"><code>{{ formatRaw(entry.raw) }}</code></pre>
              </div>
            </div>
          </div>
        </div>
      </div>
    </el-scrollbar>
  </el-drawer>

  <!-- Full-size Media Lightbox Modal -->
  <el-dialog v-model="lightboxVisible" width="85%" top="4vh" append-to-body destroy-on-close
    class="log-media-lightbox">
    <template #header>
      <div class="lightbox-header">
        <div class="lightbox-title-group">
          <span class="lightbox-title">{{ lightboxMedia?.name || 'Media Preview' }}</span>
          <span v-if="lightboxMedia?.path" class="lightbox-path">{{ lightboxMedia.path }}</span>
        </div>
        <a v-if="lightboxMedia?.url && !lightboxMedia.url.startsWith('data:')" :href="lightboxMedia.url"
          target="_blank" rel="noopener" class="lightbox-open-link">
          Open in new tab
        </a>
      </div>
    </template>

    <div v-if="lightboxMedia" class="lightbox-body">
      <img v-if="lightboxMedia.kind === 'image'" :src="lightboxMedia.url" :alt="lightboxMedia.name || 'Preview'"
        class="lightbox-image" />
      <video v-else-if="lightboxMedia.kind === 'video'" :src="lightboxMedia.url" controls autoplay
        class="lightbox-video" />
      <iframe v-else-if="lightboxMedia.kind === 'pdf'" :src="lightboxMedia.url" class="lightbox-pdf"
        title="PDF Full Preview" />
      <div v-else-if="lightboxMedia.kind === 'csv'" class="csv-table-wrap csv-table-wrap--full">
        <table v-if="csvCache[lightboxMedia.url]?.length" class="csv-table">
          <thead>
            <tr>
              <th v-for="(cell, ci) in csvCache[lightboxMedia.url][0]" :key="ci">{{ cell }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, ri) in csvCache[lightboxMedia.url].slice(1)" :key="ri">
              <td v-for="(cell, ci) in row" :key="ci">{{ cell }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, reactive, nextTick, watch } from 'vue'
import { Monitor, CopyDocument, Close, ArrowRight, FullScreen } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { workflowApi as api, type LogEntry, type LogMedia } from '@workflows/workflow/api'
import { resolveEntryMedia, parseCsvRows } from '@workflows/workflow/utils/logMedia'

export type { LogEntry, LogMedia }

const props = defineProps<{
  show: boolean
  workflowId: string
  workflowName?: string
  logs: LogEntry[]
  refreshLogs: () => Promise<void>
}>()

const emit = defineEmits<{
  (e: 'update:show', val: boolean): void
  (e: 'clear'): void
}>()

const loading = ref(false)
const scrollbarRef = ref()
const expandedIndex = ref<number | null>(null)
const viewModes = reactive<Record<number, 'render' | 'raw'>>({})
const csvCache = reactive<Record<string, string[][]>>({})
const csvLoading = reactive<Record<string, boolean>>({})
const csvErrors = reactive<Record<string, string>>({})

const lightboxVisible = ref(false)
const lightboxMedia = ref<LogMedia | null>(null)

function getMedia(entry: LogEntry): LogMedia | null {
  return resolveEntryMedia(entry)
}

function getViewMode(index: number, entry: LogEntry): 'render' | 'raw' {
  if (viewModes[index]) return viewModes[index]
  return getMedia(entry) ? 'render' : 'raw'
}

function setViewMode(index: number, mode: 'render' | 'raw', entry: LogEntry) {
  viewModes[index] = mode
  if (mode === 'render') {
    const media = getMedia(entry)
    if (media?.kind === 'csv') {
      ensureCsvLoaded(media.url)
    }
  }
}

function canExpandMedia(media: LogMedia): boolean {
  return media.kind === 'image' || media.kind === 'video' || media.kind === 'pdf' || media.kind === 'csv'
}

function openLightbox(media: LogMedia) {
  lightboxMedia.value = media
  lightboxVisible.value = true
  if (media.kind === 'csv') {
    ensureCsvLoaded(media.url, 500)
  }
}

async function ensureCsvLoaded(url: string, maxRows = 200) {
  if (csvLoading[url]) return
  if (csvCache[url] && csvCache[url].length > 0 && maxRows <= 200) return
  csvLoading[url] = true
  delete csvErrors[url]
  try {
    const resp = await fetch(url)
    if (!resp.ok) {
      throw new Error(`HTTP ${resp.status}`)
    }
    const text = await resp.text()
    csvCache[url] = parseCsvRows(text, maxRows)
  } catch (err: any) {
    csvErrors[url] = `Failed to load CSV: ${err?.message || 'unknown error'}`
  } finally {
    csvLoading[url] = false
  }
}

function toggleExpand(index: number, entry: LogEntry) {
  if (expandedIndex.value === index) {
    expandedIndex.value = null
  } else {
    expandedIndex.value = index
    const media = getMedia(entry)
    if (media?.kind === 'csv' && getViewMode(index, entry) === 'render') {
      ensureCsvLoaded(media.url)
    }
  }
}

const isOpen = computed({
  get: () => props.show,
  set: (val) => emit('update:show', val)
})

async function deleteLogs() {
  try {
    await ElMessageBox.confirm('Are you sure you want to delete all logs?', 'Delete Logs', { type: 'warning' })
    await api.deleteWorkflowLogs(props.workflowId)
    emit('clear')
    expandedIndex.value = null
    ElMessage.success('Logs deleted')
  } catch (err: any) { }
}

async function fetchLogs() {
  if (!props.workflowId) return
  loading.value = true
  try {
    await props.refreshLogs()
  } finally {
    loading.value = false
    scrollToBottom()
  }
}

function clearLogs() {
  emit('clear')
  expandedIndex.value = null
}

function copyAllLogs() {
  if (!props.logs) return
  const content = props.logs.map(entry => {
    const time = formatTime(entry.time)
    const level = (entry.level || 'INFO').toUpperCase()
    const message = entry.message || ''
    let logLine = `${time} [${level}] ${message}`

    // Include raw JSON data if available
    if (entry.raw) {
      logLine += `\n${formatRaw(entry.raw)}`
    }
    return logLine
  }).join('\n')

  navigator.clipboard.writeText(content)
  ElMessage.success('All logs (including responses) copied')
}

function scrollToBottom() {
  nextTick(() => {
    if (scrollbarRef.value) {
      const wrapRef = scrollbarRef.value.wrapRef
      if (wrapRef) {
        wrapRef.scrollTop = wrapRef.scrollHeight
      }
    }
  })
}

watch(isOpen, (val) => {
  if (val) {
    fetchLogs()
  }
})

watch(() => props.logs, () => {
  scrollToBottom()
}, { deep: true })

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

function formatTime(timeStr: string) {
  try {
    const date = new Date(timeStr)
    return date.toLocaleTimeString('en-GB', {
      hour12: false,
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      fractionalSecondDigits: 3
    })
  } catch (e) {
    return timeStr
  }
}

function formatRaw(raw: string | undefined) {
  if (!raw) return ''
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch (e) {
    return raw
  }
}
</script>
<style>
.log-drawer .el-drawer__header {
  margin-bottom: 0 !important;
  padding-bottom: 12px !important;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.log-drawer .el-drawer__body {
  padding: 0;
  overflow: hidden;
}

.log-scrollbar {
  height: 100%;
}

.log-container {
  display: flex;
  flex-direction: column;
}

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

.media-render-box {
  background-color: var(--el-bg-color-page);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  padding: 12px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 6px;
}

.media-image-thumb {
  max-width: 100%;
  max-height: 280px;
  object-fit: contain;
  border-radius: 4px;
  cursor: zoom-in;
  border: 1px solid var(--el-border-color-lighter);
  background: repeating-conic-gradient(var(--el-fill-color-light) 0% 25%, transparent 0% 50%) 50% / 16px 16px;
}

.media-video {
  max-width: 100%;
  max-height: 320px;
  border-radius: 4px;
  background: #000;
}

.media-audio {
  width: 100%;
  max-width: 480px;
}

.media-pdf {
  width: 100%;
  height: 360px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
  background: #fff;
}

.media-hint {
  font-size: 11px;
  color: var(--el-text-color-secondary);
}

.media-error {
  font-size: 12px;
  color: var(--el-color-danger);
}

.csv-table-wrap {
  width: 100%;
  max-height: 280px;
  overflow: auto;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
}

.csv-table-wrap--full {
  max-height: 75vh;
}

.csv-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}

.csv-table th,
.csv-table td {
  padding: 6px 10px;
  border-bottom: 1px solid var(--el-border-color-lighter);
  border-right: 1px solid var(--el-border-color-lighter);
  text-align: left;
  white-space: nowrap;
}

.csv-table th {
  position: sticky;
  top: 0;
  background-color: var(--el-fill-color-light);
  font-weight: 600;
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

.lightbox-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding-right: 24px;
}

.lightbox-title-group {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.lightbox-title {
  font-weight: 600;
  font-size: 15px;
}

.lightbox-path {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  word-break: break-all;
}

.lightbox-open-link {
  font-size: 13px;
  color: var(--el-color-primary);
  text-decoration: none;
  flex-shrink: 0;
}

.lightbox-open-link:hover {
  text-decoration: underline;
}

.lightbox-body {
  display: flex;
  justify-content: center;
  align-items: center;
  min-height: 200px;
}

.lightbox-image {
  max-width: 100%;
  max-height: 78vh;
  object-fit: contain;
  border-radius: 4px;
}

.lightbox-video {
  max-width: 100%;
  max-height: 78vh;
  background: #000;
  border-radius: 4px;
}

.lightbox-pdf {
  width: 100%;
  height: 78vh;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
  background: #fff;
}
</style>
